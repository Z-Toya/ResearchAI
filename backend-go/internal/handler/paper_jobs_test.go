package handler

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"researchai/internal/model"
	"researchai/internal/service"
	"researchai/internal/worker"
)

type paperRAG struct {
	parse  func(context.Context, int) (service.Parsed, error)
	delete func() error
	search func(map[string]int) ([]service.Hit, error)
}

func (r paperRAG) Parse(ctx context.Context, _, _, _, _ string, v int) (service.Parsed, error) {
	if r.parse != nil {
		return r.parse(ctx, v)
	}
	return parsedPaper(v), nil
}
func (r paperRAG) Delete(context.Context, string, string, string) error {
	if r.delete != nil {
		return r.delete()
	}
	return nil
}
func (r paperRAG) Search(_ context.Context, _, _, _ string, v map[string]int) ([]service.Hit, error) {
	if r.search != nil {
		return r.search(v)
	}
	return []service.Hit{}, nil
}
func parsedPaper(v int) service.Parsed {
	return service.Parsed{Count: 1, Version: v, Chunks: 1, Pages: []service.Page{{No: 1, Text: fmt.Sprintf("version %d evidence", v)}}}
}

func uploadForJob(t *testing.T, f paperFixture) string {
	t.Helper()
	var accepted acceptedPaper
	paperEnvelope(t, f.serve(paperMultipart(t, "proj-a", "worker.pdf", "application/pdf", samplePDF("worker"), nil, 1), "student"), 202, 0, &accepted)
	return accepted.PaperID
}
func loadPaper(t *testing.T, f paperFixture, id string) model.Paper {
	t.Helper()
	var record model.Paper
	if err := f.api.DB.Where("id=?", id).Take(&record).Error; err != nil {
		t.Fatal(err)
	}
	return record
}
func runPaperJob(t *testing.T, w *worker.Worker) {
	t.Helper()
	worked, err := w.RunOnce(context.Background())
	if err != nil || !worked {
		t.Fatalf("job: worked=%v err=%v", worked, err)
	}
}

func TestPaperLifecycleAndReparse(t *testing.T) {
	f := newPaperFixture(t)
	id := uploadForJob(t, f)
	w := worker.New(f.api.DB, paperRAG{}, f.api.Library, time.Second)
	runPaperJob(t, w)
	record := loadPaper(t, f, id)
	if record.ParseStatus != "ready" || record.IndexVersion != 1 || record.PageCount == nil || *record.PageCount != 1 {
		t.Fatalf("not published: %+v", record)
	}
	var pages service.PaperPages
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/"+id+"/pages", "student"), 200, 0, &pages)
	if len(pages.Pages) != 1 || pages.Pages[0].Content != "version 1 evidence" {
		t.Fatal(pages)
	}
	var reparse service.PaperItem
	paperEnvelope(t, f.call("POST", "/projects/proj-a/papers/"+id+"/reparse", "student"), 202, 0, &reparse)
	if reparse.IndexVersion != 1 || reparse.ParseStatus != "pending" {
		t.Fatal(reparse)
	}
	versions, err := f.api.Library.PublishedVersions(context.Background(), "proj-a", nil)
	if err != nil || versions[id] != 1 {
		t.Fatalf("old version disappeared: %v %v", versions, err)
	}
	runPaperJob(t, w)
	record = loadPaper(t, f, id)
	if record.IndexVersion != 2 || record.ParseStatus != "ready" {
		t.Fatal(record)
	}
	if err := f.api.DB.Model(&model.Paper{}).Where("id=?", id).Update("parse_status", "processing").Error; err != nil {
		t.Fatal(err)
	}
	paperEnvelope(t, f.call("POST", "/projects/proj-a/papers/"+id+"/reparse", "student"), 409, 40901, nil)
}

func TestPaperLateClaimCannotOverwritePublishedVersion(t *testing.T) {
	f := newPaperFixture(t)
	id := uploadForJob(t, f)
	started := make(chan struct{})
	release := make(chan struct{})
	oldRAG := paperRAG{parse: func(ctx context.Context, v int) (service.Parsed, error) {
		close(started)
		select {
		case <-release:
			return parsedPaper(v), nil
		case <-ctx.Done():
			return service.Parsed{}, ctx.Err()
		}
	}}
	w1 := worker.New(f.api.DB, oldRAG, f.api.Library, 5*time.Second)
	done := make(chan error, 1)
	go func() { _, err := w1.RunOnce(context.Background()); done <- err }()
	<-started
	if err := f.api.DB.Model(&model.Paper{}).Where("id=?", id).Update("lease_until", time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)).Error; err != nil {
		t.Fatal(err)
	}
	w2 := worker.New(f.api.DB, paperRAG{}, f.api.Library, time.Second)
	runPaperJob(t, w2)
	close(release)
	if err := <-done; !errors.Is(err, worker.ErrLeaseLost) {
		t.Fatalf("late worker published: %v", err)
	}
	record := loadPaper(t, f, id)
	if record.IndexVersion != 2 || record.ParseVersion != 2 {
		t.Fatal(record)
	}
	var page model.PaperPage
	if err := f.api.DB.Where("paper_id=?", id).Take(&page).Error; err != nil {
		t.Fatal(err)
	}
	if page.Content != "version 2 evidence" {
		t.Fatal(page)
	}
}

func TestPaperFailedParseAndDeleteRecovery(t *testing.T) {
	f := newPaperFixture(t)
	id := uploadForJob(t, f)
	w := worker.New(f.api.DB, paperRAG{parse: func(context.Context, int) (service.Parsed, error) {
		return service.Parsed{}, errors.New("PDF contains no extractable text")
	}}, f.api.Library, time.Second)
	if _, err := w.RunOnce(context.Background()); err == nil {
		t.Fatal("expected parse failure")
	}
	if record := loadPaper(t, f, id); record.ParseStatus != "failed" || !strings.Contains(record.LastError, "extractable") {
		t.Fatal(record)
	}
	paperEnvelope(t, f.call("POST", "/projects/proj-a/papers/"+id+"/reparse", "student"), 202, 0, nil)
	w.RAG = paperRAG{}
	runPaperJob(t, w)
	if err := f.api.DB.Create(&model.Annotation{ID: "historic", ProjectID: "proj-a", PaperID: id, PageNo: 1, Quote: "retained evidence"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.api.DB.Create(&model.ChapterCache{ProjectID: "proj-a", CacheKey: "cache", PaperID: id, IndexVersion: 2, SummaryText: "evidence", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339Nano)}).Error; err != nil {
		t.Fatal(err)
	}
	paperEnvelope(t, f.call("DELETE", "/projects/proj-a/papers/"+id, "student"), 202, 0, nil)
	paperEnvelope(t, f.call("DELETE", "/projects/proj-a/papers/"+id, "student"), 202, 0, nil)
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/"+id+"/file", "student"), 404, 40401, nil)
	var cached int64
	f.api.DB.Table("chapter_caches").Where("paper_id=?", id).Count(&cached)
	if cached != 0 {
		t.Fatal("deleted paper cache still visible")
	}
	w.RAG = paperRAG{delete: func() error { return errors.New("RAG offline") }}
	if _, err := w.RunOnce(context.Background()); err == nil {
		t.Fatal("expected delete failure")
	}
	if record := loadPaper(t, f, id); record.ParseStatus != "deleting" || record.LastError == "" {
		t.Fatal(record)
	}
	f.api.DB.Model(&model.Paper{}).Where("id=?", id).Update("lease_until", nil)
	w.RAG = paperRAG{}
	runPaperJob(t, w)
	if record := loadPaper(t, f, id); record.ParseStatus != "deleted" {
		t.Fatal(record)
	}
	if files := paperFileCount(t, f.api.Cfg.Server.Upload); files != 0 {
		t.Fatal("original not removed")
	}
	var count int64
	f.api.DB.Table("paper_pages").Where("paper_id=?", id).Count(&count)
	if count != 0 {
		t.Fatal("pages not removed")
	}
	f.api.DB.Table("annotations").Where("id='historic'").Count(&count)
	if count != 1 {
		t.Fatal("historical annotation not preserved after paper deletion")
	}
	paperEnvelope(t, f.call("DELETE", "/projects/proj-a/papers/"+id, "student"), 202, 0, nil)
}

func TestPaperDeletionFencesRunningParser(t *testing.T) {
	f := newPaperFixture(t)
	id := uploadForJob(t, f)
	rag := paperRAG{parse: func(_ context.Context, v int) (service.Parsed, error) {
		_, err := f.api.Library.MarkDeleting(context.Background(), "proj-a", id)
		return parsedPaper(v), err
	}}
	w := worker.New(f.api.DB, rag, f.api.Library, time.Second)
	if _, err := w.RunOnce(context.Background()); !errors.Is(err, worker.ErrLeaseLost) {
		t.Fatalf("deleted paper published: %v", err)
	}
	if record := loadPaper(t, f, id); record.ParseStatus != "deleting" || record.IndexVersion != 0 {
		t.Fatal(record)
	}
	w.RAG = paperRAG{}
	runPaperJob(t, w)
}

func TestPaperSearchLayersAndIsolation(t *testing.T) {
	f := newPaperFixture(t)
	id := uploadForJob(t, f)
	w := worker.New(f.api.DB, paperRAG{}, f.api.Library, time.Second)
	runPaperJob(t, w)
	for _, record := range []model.Note{{ID: "mine", ProjectID: "proj-a", NoteType: "reading", Title: "evidence note", Observation: "my evidence", IsPrivate: true}, {ID: "foreign", ProjectID: "proj-b", NoteType: "reading", Title: "evidence note", Observation: "foreign secret", IsPrivate: true}} {
		if err := f.api.DB.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := f.api.DB.Create(&model.Annotation{ID: "annotation", ProjectID: "proj-a", PaperID: id, PageNo: 1, Quote: "evidence", Comment: "my comment"}).Error; err != nil {
		t.Fatal(err)
	}
	f.api.Search.Backend = paperRAG{search: func(versions map[string]int) ([]service.Hit, error) {
		if len(versions) != 1 || versions[id] != 1 {
			t.Errorf("wrong whitelist: %v", versions)
		}
		return []service.Hit{{PaperID: id, PaperCode: "论文", PageNo: 1, Version: 1, Excerpt: "evidence"}, {PaperID: id, PageNo: 1, Version: 99, Excerpt: "evidence"}, {PaperID: "foreign", PageNo: 1, Version: 1, Excerpt: "foreign secret"}}, nil
	}}
	var result service.SearchResult
	paperEnvelope(t, f.call("GET", "/projects/proj-a/search?q=evidence", "student"), 200, 0, &result)
	if len(result.Hits) != 3 {
		t.Fatalf("expected all three layers: %+v", result)
	}
	for _, hit := range result.Hits {
		if strings.Contains(hit.Excerpt, "foreign") {
			t.Fatal("cross-project leak")
		}
	}
	paperEnvelope(t, f.call("GET", "/projects/proj-a/search?q=evidence&layers=note", "student"), 200, 0, &result)
	if len(result.Hits) != 1 || result.Hits[0].Layer != "note" {
		t.Fatal(result)
	}
	paperEnvelope(t, f.call("GET", "/projects/proj-a/search?q=evidence&layers=note", "mentor"), 403, 40302, nil)
	paperEnvelope(t, f.call("GET", "/projects/proj-a/search?q=evidence&layers=invalid", "student"), 400, 40001, nil)
	paperEnvelope(t, f.call("GET", "/projects/proj-a/search?q=", "student"), 400, 40001, nil)
	f.api.Search.Backend = paperRAG{search: func(map[string]int) ([]service.Hit, error) { return nil, errors.New("connection refused") }}
	paperEnvelope(t, f.call("GET", "/projects/proj-a/search?q=evidence", "student"), 502, 50201, nil)
	paperEnvelope(t, f.call("GET", "/projects/proj-a/search?q=evidence&layers=note", "student"), 200, 0, nil)
	paperEnvelope(t, f.call("GET", "/projects/proj-a/search?q=evidence&layers=", "student"), 200, 0, &result)
	if len(result.Hits) != 0 {
		t.Fatal("explicit empty layers were ignored")
	}
}

func TestPaperSearchRechecksConcurrentDeletion(t *testing.T) {
	f := newPaperFixture(t)
	id := uploadForJob(t, f)
	w := worker.New(f.api.DB, paperRAG{}, f.api.Library, time.Second)
	runPaperJob(t, w)
	f.api.Search.Backend = paperRAG{search: func(map[string]int) ([]service.Hit, error) {
		_, err := f.api.Library.MarkDeleting(context.Background(), "proj-a", id)
		return []service.Hit{{PaperID: id, PageNo: 1, Version: 1, Excerpt: "evidence"}}, err
	}}
	var result service.SearchResult
	paperEnvelope(t, f.call("GET", "/projects/proj-a/search?q=evidence&layers=paper", "student"), 200, 0, &result)
	if len(result.Hits) != 0 {
		t.Fatal("search returned a concurrently deleted source")
	}
}

func TestPaperPlaceholderAndNoOriginal(t *testing.T) {
	f := newPaperFixture(t)
	one, err := f.api.Library.CreatePlaceholder(context.Background(), "proj-a", "Recommended paper", "rec-1")
	if err != nil {
		t.Fatal(err)
	}
	two, err := f.api.Library.CreatePlaceholder(context.Background(), "proj-a", "Recommended paper", "rec-1")
	if err != nil || one.ID != two.ID || two.HasFile {
		t.Fatal(two, err)
	}
	w := worker.New(f.api.DB, paperRAG{}, f.api.Library, time.Second)
	worked, err := w.RunOnce(context.Background())
	if worked || err != nil {
		t.Fatal("placeholder was parsed", err)
	}
	paperEnvelope(t, f.call("POST", "/projects/proj-a/papers/"+one.ID+"/reparse", "student"), 400, 40001, nil)
	paperEnvelope(t, f.call("POST", "/projects/proj-b/papers/"+one.ID+"/reparse", "student"), 404, 40401, nil)
}

func TestPaperOrphanCleanupPreservesTrackedAndRecentFiles(t *testing.T) {
	f := newPaperFixture(t)
	id := uploadForJob(t, f)
	folder := filepath.Join(f.api.Cfg.Server.Upload, "proj-a")
	old := time.Now().Add(-3 * time.Hour)
	tracked := filepath.Join(folder, id+".pdf")
	if err := os.Chtimes(tracked, old, old); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"orphan.pdf", ".upload-old.tmp", "recent.pdf", "keep.txt"} {
		filename := filepath.Join(folder, name)
		if err := os.WriteFile(filename, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		if name != "recent.pdf" {
			if err := os.Chtimes(filename, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := f.api.Library.CleanupOrphans(context.Background(), time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{id + ".pdf", "recent.pdf", "keep.txt"} {
		if _, err := os.Stat(filepath.Join(folder, name)); err != nil {
			t.Fatalf("preserved file missing: %s %v", name, err)
		}
	}
	for _, name := range []string{"orphan.pdf", ".upload-old.tmp"} {
		if _, err := os.Stat(filepath.Join(folder, name)); !os.IsNotExist(err) {
			t.Fatalf("old orphan was not removed: %s %v", name, err)
		}
	}
}

func TestPaperPublishRollbackRetainsReadableVersion(t *testing.T) {
	f := newPaperFixture(t)
	id := uploadForJob(t, f)
	w := worker.New(f.api.DB, paperRAG{}, f.api.Library, time.Second)
	runPaperJob(t, w)
	paperEnvelope(t, f.call("POST", "/projects/proj-a/papers/"+id+"/reparse", "student"), 202, 0, nil)
	if err := f.api.DB.Exec("CREATE TRIGGER reject_pages BEFORE INSERT ON paper_pages BEGIN SELECT RAISE(ABORT, 'publication failed'); END").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := w.RunOnce(context.Background()); err == nil {
		t.Fatal("expected publication failure")
	}
	record := loadPaper(t, f, id)
	if record.IndexVersion != 1 || record.ParseVersion != 2 || record.ParseStatus != "failed" {
		t.Fatalf("partial version was published: %+v", record)
	}
	var page model.PaperPage
	if err := f.api.DB.Where("paper_id=?", id).Take(&page).Error; err != nil || page.Content != "version 1 evidence" {
		t.Fatalf("old pages lost: %+v %v", page, err)
	}
	versions, err := f.api.Library.PublishedVersions(context.Background(), "proj-a", nil)
	if err != nil || versions[id] != 1 {
		t.Fatalf("old readable version lost: %v %v", versions, err)
	}
}

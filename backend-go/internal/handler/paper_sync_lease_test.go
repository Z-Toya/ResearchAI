package handler

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"researchai/internal/model"
	"researchai/internal/service"
	"researchai/internal/worker"
)

func TestSynchronousUploadLeaseExcludesQueue(t *testing.T) {
	f := newPaperFixture(t)
	started, release := make(chan struct{}), make(chan struct{})
	f.api.PaperSvc.Papers = paperRAG{parse: func(ctx context.Context, v int) (service.Parsed, error) {
		close(started)
		select {
		case <-release:
			return parsedPaper(v), nil
		case <-ctx.Done():
			return service.Parsed{}, ctx.Err()
		}
	}}
	req := paperMultipart(t, "proj-a", "sync.pdf", "application/pdf", samplePDF("sync lease"), nil, 1)
	req.URL.RawQuery = "sync=true"
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- f.serve(req, "student") }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("synchronous parser did not start")
	}
	var record model.Paper
	if err := f.api.DB.Where("parse_status=?", "processing").Take(&record).Error; err != nil {
		t.Fatal(err)
	}
	if record.LeaseUntil == nil || record.ParseVersion != 1 || record.IndexVersion != 0 {
		t.Fatalf("sync upload did not reserve an unpublished version: %+v", record)
	}
	w := worker.New(f.api.DB, paperRAG{parse: func(context.Context, int) (service.Parsed, error) {
		t.Error("queue parsed a live synchronous job")
		return service.Parsed{}, errors.New("duplicate parse")
	}}, f.api.Library, time.Second)
	if worked, err := w.RunOnce(context.Background()); err != nil || worked {
		t.Fatalf("queue stole live lease: worked=%v err=%v", worked, err)
	}
	paperEnvelope(t, f.call("POST", "/projects/proj-a/papers/"+record.ID+"/reparse?sync=true", "student"), 409, 40901, nil)
	close(release)
	paperEnvelope(t, <-done, 202, 0, nil)
}

func TestSynchronousReparseCannotOverwriteRecoveredJob(t *testing.T) {
	for _, lateFailure := range []bool{false, true} {
		t.Run(map[bool]string{false: "late-success", true: "late-failure"}[lateFailure], func(t *testing.T) {
			f := newPaperFixture(t)
			id := uploadForJob(t, f)
			w := worker.New(f.api.DB, paperRAG{}, f.api.Library, time.Second)
			runPaperJob(t, w)
			started, release := make(chan struct{}), make(chan struct{})
			f.api.PaperSvc.Papers = paperRAG{parse: func(ctx context.Context, v int) (service.Parsed, error) {
				close(started)
				select {
				case <-release:
					if lateFailure {
						return service.Parsed{}, errors.New("rag HTTP 422")
					}
					return parsedPaper(v), nil
				case <-ctx.Done():
					return service.Parsed{}, ctx.Err()
				}
			}}
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() { done <- f.call("POST", "/projects/proj-a/papers/"+id+"/reparse?sync=true", "student") }()
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("synchronous reparse did not start")
			}
			current := loadPaper(t, f, id)
			if current.IndexVersion != 1 || current.ParseVersion != 2 || current.LeaseUntil == nil {
				t.Fatalf("reparse changed the published index before completion: %+v", current)
			}
			if worked, err := w.RunOnce(context.Background()); err != nil || worked {
				t.Fatalf("queue stole active reparse: worked=%v err=%v", worked, err)
			}
			if err := f.api.DB.Model(&model.Paper{}).Where("id=?", id).Update("lease_until", service.PaperJobStamp(time.Now().Add(-time.Minute))).Error; err != nil {
				t.Fatal(err)
			}
			runPaperJob(t, w)
			close(release)
			paperEnvelope(t, <-done, 409, 40901, nil)
			current = loadPaper(t, f, id)
			if current.ParseStatus != "ready" || current.IndexVersion != 3 || current.LastError != "" {
				t.Fatalf("late sync result overwrote recovery: %+v", current)
			}
			var page model.PaperPage
			if err := f.api.DB.Where("paper_id=?", id).Take(&page).Error; err != nil || !strings.Contains(page.Content, "version 3") {
				t.Fatalf("late sync pages overwrote recovery: %+v err=%v", page, err)
			}
		})
	}
}

func TestDefaultUploadPublishesPlanningMetadata(t *testing.T) {
	f := newPaperFixture(t)
	id := uploadForJob(t, f)
	w := worker.New(f.api.DB, paperRAG{parse: func(_ context.Context, v int) (service.Parsed, error) {
		return service.Parsed{Count: 2, Chunks: 2, Version: v, Pages: []service.Page{
			{No: 1, Text: "We propose a retrieval framework. Our dataset is MS MARCO benchmark. Experiments use a single RTX 4090 GPU."},
			{No: 2, Text: "Limitation: high compute overhead affects latency."},
		}}, nil
	}}, f.api.Library, time.Second)
	runPaperJob(t, w)
	var bundle service.PlanningMaterialBundle
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/planning-materials?paper_ids="+id, "student"), 200, 0, &bundle)
	if len(bundle.Materials) != 1 {
		t.Fatalf("default upload absent from planning: %+v", bundle)
	}
	paper := bundle.Materials[0].Paper
	if !strings.Contains(paper.Focus, "propose") || !strings.Contains(paper.DatasetInfo, "MS MARCO") ||
		!strings.Contains(paper.ComputeInfo, "RTX 4090") || !strings.Contains(paper.Limitation, "overhead") ||
		paper.Category == "" || !paper.TagsReady || paper.IndexVersion != 1 {
		t.Fatalf("default upload lost planning metadata: %+v", paper)
	}
	var page model.PaperPage
	if err := f.api.DB.Where("paper_id=? AND page_no=1", id).Take(&page).Error; err != nil || !strings.Contains(page.KeyPointsJSON, "dataset") {
		t.Fatalf("per-page extraction missing: %+v err=%v", page, err)
	}
}

type pruneTrackingRAG struct {
	paperRAG
	kept []int
}

func (r *pruneTrackingRAG) Prune(_ context.Context, _, _, _ string, keep int) error {
	r.kept = append(r.kept, keep)
	return nil
}

func TestSyncReparseFailureKeepsSearchablePublishedVersion(t *testing.T) {
	f := newPaperFixture(t)
	id := uploadForJob(t, f)
	rag := &pruneTrackingRAG{}
	w := worker.New(f.api.DB, rag, f.api.Library, time.Second)
	runPaperJob(t, w)
	before := loadPaper(t, f, id)
	var oldPages []model.PaperPage
	if err := f.api.DB.Where("paper_id=?", id).Find(&oldPages).Error; err != nil {
		t.Fatal(err)
	}
	f.api.PaperSvc.Papers = paperRAG{parse: func(context.Context, int) (service.Parsed, error) {
		return service.Parsed{}, errors.New("RAG unavailable")
	}}
	paperEnvelope(t, f.call("POST", "/projects/proj-a/papers/"+id+"/reparse?sync=true", "student"), 200, 0, nil)
	current := loadPaper(t, f, id)
	if current.ParseStatus != "failed" || current.IndexVersion != before.IndexVersion || current.ParseVersion != 2 {
		t.Fatalf("unbuilt index was published: %+v", current)
	}
	var pages []model.PaperPage
	if err := f.api.DB.Where("paper_id=?", id).Find(&pages).Error; err != nil || len(pages) != len(oldPages) || pages[0].ID != oldPages[0].ID {
		t.Fatalf("failed reparse replaced published pages: %+v err=%v", pages, err)
	}
	if err := w.Prune(context.Background()); err != nil || rag.kept[len(rag.kept)-1] != 1 {
		t.Fatalf("cleanup did not retain old index: kept=%v err=%v", rag.kept, err)
	}
	f.api.Search.Backend = paperRAG{search: func(versions map[string]int) ([]service.Hit, error) {
		if versions[id] != 1 {
			t.Fatalf("search no longer selects the old index: %v", versions)
		}
		return []service.Hit{{PaperID: id, PageNo: 1, Version: 1, Excerpt: "version 1 evidence"}}, nil
	}}
	var result service.SearchResult
	paperEnvelope(t, f.call("GET", "/projects/proj-a/search?q=evidence&layers=paper", "student"), 200, 0, &result)
	if len(result.Hits) != 1 || result.Hits[0].PageNo != 1 {
		t.Fatalf("old page anchor lost after recovery: %+v", result)
	}
	f.api.PaperSvc.Papers = rag
	paperEnvelope(t, f.call("POST", "/projects/proj-a/papers/"+id+"/reparse?sync=true", "student"), 200, 0, nil)
	if current = loadPaper(t, f, id); current.ParseStatus != "ready" || current.IndexVersion != 3 {
		t.Fatalf("successful retry did not publish the confirmed index: %+v", current)
	}
}

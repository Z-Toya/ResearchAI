package handler

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"syscall"
	"testing"
	"time"

	"researchai/internal/service"
	"researchai/internal/worker"
)

type recoverableRAG struct {
	paperRAG
	pruned []int
}

func (r *recoverableRAG) Prune(_ context.Context, _, _, _ string, keep int) error {
	r.pruned = append(r.pruned, keep)
	return nil
}

func TestLocalPDFSearchSurvivesRAGRecovery(t *testing.T) {
	f := newPaperFixture(t)
	ctx := context.Background()
	const project = "proj-a"
	const text = "Unique second page retrieval evidence"
	var accepted acceptedPaper
	pdf := buildTestPDFBytes([]string{"An independent introductory page", text}, false)
	paperEnvelope(t, f.serve(paperMultipart(t, project, "two-pages.pdf", "application/pdf", pdf, nil, 1), "student"), 202, 0, &accepted)
	id := accepted.PaperID

	online, buildFails := true, false
	remoteVersion := 0
	remotePages := []service.Page{{No: 1, Text: "An independent introductory page"}, {No: 2, Text: text}}
	remote := &recoverableRAG{paperRAG: paperRAG{
		parse: func(_ context.Context, version int) (service.Parsed, error) {
			if !online {
				return service.Parsed{}, syscall.ECONNREFUSED
			}
			if buildFails {
				return service.Parsed{}, errors.New("temporary index builder failure")
			}
			remoteVersion = version
			return service.Parsed{Count: 2, Version: version, Chunks: 2, Pages: remotePages}, nil
		},
		search: func(versions map[string]int) ([]service.Hit, error) {
			if !online {
				return nil, syscall.ECONNREFUSED
			}
			if versions[id] != remoteVersion {
				return []service.Hit{}, nil
			}
			return []service.Hit{{PaperID: id, PageNo: 2, Version: remoteVersion, Excerpt: text, Score: 1}}, nil
		},
	}}
	fallback := service.NewLocalFallbackRAG(remote, f.api.Library)
	w := worker.New(f.api.DB, fallback, f.api.Library, time.Second)
	now := time.Now()
	w.Now = func() time.Time { return now }
	f.api.Search.Backend = fallback

	runPaperJob(t, w)
	first := loadPaper(t, f, id).IndexVersion
	if first == 0 || remoteVersion != first {
		t.Fatalf("first publish: remote=%d, stored=%d", remoteVersion, first)
	}
	remote.pruned = nil

	online = false
	paperEnvelope(t, f.call("POST", "/projects/"+project+"/papers/"+id+"/reparse", "student"), 202, 0, nil)
	runPaperJob(t, w)
	local := loadPaper(t, f, id)
	if local.IndexVersion != first || local.LocalIndexVersion <= first || local.ParseStatus != "ready" {
		t.Fatalf("local fallback changed remote publication or lost local text: %+v", local)
	}
	assertSearch := func(wantVersion int) {
		t.Helper()
		hits, err := f.api.Search.Search(ctx, "local-recovery", project, "retrieval evidence", nil)
		if err != nil || len(hits) != 1 || hits[0].PageNo != 2 || hits[0].Version != wantVersion || hits[0].Excerpt != text {
			t.Fatalf("expected second page at version %d: %+v, %v", wantVersion, hits, err)
		}
	}
	assertSearch(local.LocalIndexVersion)
	if err := w.Prune(ctx); err != nil || len(remote.pruned) != 0 {
		t.Fatalf("pruned before a rebuild: %v %v", remote.pruned, err)
	}

	online, buildFails = true, true
	assertSearch(local.LocalIndexVersion)
	now = now.Add(service.LocalPaperRetryDelay + time.Second)
	worked, err := w.RunOnce(ctx)
	if !worked || err == nil {
		t.Fatalf("expected recovery to fail safely: %v %v", worked, err)
	}
	during := loadPaper(t, f, id)
	if during.IndexVersion != first || during.LocalIndexVersion != local.LocalIndexVersion || during.ParseStatus != "ready" || len(remote.pruned) != 0 {
		t.Fatalf("failed recovery modified availability: %+v, prunes %v", during, remote.pruned)
	}
	assertSearch(local.LocalIndexVersion)

	buildFails = false
	now = now.Add(service.LocalPaperRetryDelay + time.Second)
	runPaperJob(t, w)
	recovered := loadPaper(t, f, id)
	if recovered.IndexVersion != remoteVersion || recovered.IndexVersion <= local.LocalIndexVersion ||
		recovered.LocalIndexVersion != 0 || recovered.ParseStatus != "ready" ||
		!reflect.DeepEqual(remote.pruned, []int{remoteVersion}) {
		t.Fatalf("new index not published/pruned correctly: %+v, prunes %v", recovered, remote.pruned)
	}
	assertSearch(recovered.IndexVersion)
}

func TestLocalPDFWithoutExtractedTextIsNotReady(t *testing.T) {
	f := newPaperFixture(t)
	var accepted acceptedPaper
	const project = "proj-a"
	pdf := []byte("%PDF-1.4\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj\n3 0 obj << /Type /Page /Parent 2 0 R >> endobj\n%%EOF\n")
	paperEnvelope(t, f.serve(paperMultipart(t, project, "no-text.pdf", "application/pdf", pdf, nil, 1), "student"), 202, 0, &accepted)
	remote := &recoverableRAG{paperRAG: paperRAG{parse: func(context.Context, int) (service.Parsed, error) {
		return service.Parsed{}, fmt.Errorf("%w", syscall.ECONNREFUSED)
	}}}
	w := worker.New(f.api.DB, service.NewLocalFallbackRAG(remote, f.api.Library), f.api.Library, time.Second)
	worked, err := w.RunOnce(context.Background())
	paper := loadPaper(t, f, accepted.PaperID)
	if !worked || err == nil || paper.ParseStatus != "failed" || paper.IndexVersion != 0 ||
		paper.LocalIndexVersion != 0 || paper.PageCount != nil || len(remote.pruned) != 0 {
		t.Fatalf("textless PDF should not publish searchable evidence: %+v, %v %v, prunes %v", paper, worked, err, remote.pruned)
	}
}

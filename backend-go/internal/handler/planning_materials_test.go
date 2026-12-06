package handler

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"researchai/internal/model"
	"researchai/internal/service"
)

func seedPlanningMaterial(t *testing.T, f paperFixture, id, project, code, status string, version int, sample bool) {
	t.Helper()
	count := 3
	relative := project + "/" + id + ".pdf"
	paper := model.Paper{ID: id, ProjectID: project, Code: code, Title: "Literature " + id, Authors: "Alice", Year: "2026", Venue: "Test", Category: "NLP", FilePath: &relative, PageCount: &count,
		Focus: "research question", DatasetInfo: "paper dataset", ComputeInfo: "paper GPU requirements", Limitation: "reported limitation", ParseStatus: status, IndexVersion: version, ParseVersion: version + 10, IsSample: sample}
	if err := f.api.DB.Create(&paper).Error; err != nil {
		t.Fatal(err)
	}
	for number := 1; number <= 3; number++ {
		text := "source " + id
		if number == 1 {
			text = strings.Repeat("研", service.MaxMaterialExcerptChars+1)
		}
		if err := f.api.DB.Create(&model.PaperPage{ID: model.ID(), ProjectID: project, PaperID: id, PageNo: number, Content: text, KeyPointsJSON: "[]"}).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestPlanningMaterialsPublishedSourcesAndEvidence(t *testing.T) {
	f := newPaperFixture(t)
	for _, entry := range []struct {
		id, project, code, status string
		version                   int
		sample                    bool
	}{
		{"ready-a", "proj-a", "A", "ready", 1, false}, {"ready-b", "proj-a", "B", "ready", 2, false},
		{"processing-old", "proj-a", "C", "processing", 4, false}, {"failed-old", "proj-a", "D", "failed", 3, false},
		{"pending", "proj-a", "E", "pending", 0, false}, {"removed", "proj-a", "F", "deleted", 5, false},
		{"removing", "proj-a", "G", "deleting", 5, false}, {"sample", "proj-a", "H", "ready", 1, true},
		{"foreign", "proj-b", "A", "ready", 1, false},
	} {
		seedPlanningMaterial(t, f, entry.id, entry.project, entry.code, entry.status, entry.version, entry.sample)
	}
	var bundle service.PlanningMaterialBundle
	rr := f.call("GET", "/projects/proj-a/papers/planning-materials?limit=2&pages_per_paper=1", "student")
	paperEnvelope(t, rr, 200, 0, &bundle)
	if bundle.ProjectID != "proj-a" || bundle.Total != 4 || bundle.Limit != 2 || len(bundle.Materials) != 2 || bundle.Materials[0].Paper.ID != "ready-a" {
		t.Fatalf("wrong materials: %+v", bundle)
	}
	material := bundle.Materials[0]
	if len(material.Pages) != 1 || material.Pages[0].PageNo != 1 || material.Pages[0].IndexVersion != 1 || !material.Pages[0].Truncated || utf8.RuneCountInString(material.Pages[0].Excerpt) != service.MaxMaterialExcerptChars {
		t.Fatalf("wrong excerpt: %+v", material)
	}
	if material.Paper.Focus == "" || material.Paper.ComputeInfo == "" || material.Paper.Limitation == "" {
		t.Fatal("planning metadata omitted")
	}
	if strings.Contains(rr.Body.String(), "file_path") || strings.Contains(rr.Body.String(), "file_sha256") || strings.Contains(rr.Body.String(), "parse_version") {
		t.Fatal("private storage or claim details leaked")
	}
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/planning-materials?offset=2&limit=2&pages_per_paper=2", "student"), 200, 0, &bundle)
	if bundle.Total != 4 || len(bundle.Materials) != 2 || bundle.Materials[0].Paper.ID != "processing-old" || bundle.Materials[0].Pages[0].IndexVersion != 4 || len(bundle.Materials[0].Pages) != 2 {
		t.Fatalf("published version lost during reparse: %+v", bundle)
	}
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/planning-materials?paper_ids=ready-a,ready-a", "student"), 200, 0, &bundle)
	if bundle.Total != 1 || len(bundle.Materials) != 1 {
		t.Fatal("duplicate IDs were not normalized")
	}
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/planning-materials?paper_ids=pending", "student"), 200, 0, &bundle)
	if bundle.Total != 0 || bundle.Materials == nil || len(bundle.Materials) != 0 {
		t.Fatal("unpublished material was included")
	}
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/planning-materials?paper_ids=", "student"), 200, 0, &bundle)
	if bundle.Total != 0 || len(bundle.Materials) != 0 {
		t.Fatal("explicit empty selection should return no material")
	}
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/planning-materials?offset=100", "student"), 200, 0, &bundle)
	if bundle.Total != 4 || len(bundle.Materials) != 0 {
		t.Fatal("pagination total is wrong")
	}
	var provider service.PlanningMaterialService = f.api.Library
	direct, err := provider.GetPlanningMaterials(context.Background(), "proj-a", service.PlanningMaterialOptions{PaperIDs: []string{"ready-b"}})
	if err != nil || direct.Limit != service.DefaultMaterialLimit || len(direct.Materials) != 1 || len(direct.Materials[0].Pages) != service.DefaultMaterialPages {
		t.Fatal(direct, err)
	}
}

func TestPlanningMaterialAuthorizationAndValidation(t *testing.T) {
	f := newPaperFixture(t)
	seedPlanningMaterial(t, f, "mine", "proj-a", "A", "ready", 1, false)
	seedPlanningMaterial(t, f, "foreign", "proj-b", "B", "ready", 1, false)
	path := "/projects/proj-a/papers/planning-materials"
	for _, test := range []struct {
		user         string
		status, code int
	}{{"", 401, 40101}, {"other", 403, 40301}, {"mentor", 403, 40302}} {
		paperEnvelope(t, f.call("GET", path, test.user), test.status, test.code, nil)
	}
	req := httptest.NewRequest("GET", "/api/v1"+path, nil)
	req.Header.Set("X-Project-ID", "proj-b")
	paperEnvelope(t, f.serve(req, "student"), 403, 40301, nil)
	for _, query := range []string{"?paper_ids=foreign", "?paper_ids=missing", "?paper_ids=mine,foreign"} {
		paperEnvelope(t, f.call("GET", path+query, "student"), 403, 40301, nil)
	}
	for _, query := range []string{"?limit=0", "?limit=101", "?limit=", "?limit=1&limit=2", "?offset=-1", "?offset=bad", "?pages_per_paper=0", "?pages_per_paper=11", "?paper_ids=mine,", "?paper_ids=../private", "?paper_ids=" + strings.Repeat("mine,", 100) + "mine"} {
		paperEnvelope(t, f.call("GET", path+query, "student"), 400, 40001, nil)
	}
	if _, err := f.api.Library.GetPlanningMaterials(context.Background(), "proj-a", service.PlanningMaterialOptions{Limit: -1}); err != service.ErrInvalidMaterialOptions {
		t.Fatal(err)
	}
	if err := f.api.DB.Model(&model.Paper{}).Where("id='mine'").Update("parse_status", "deleting").Error; err != nil {
		t.Fatal(err)
	}
	paperEnvelope(t, f.call("GET", path+"?paper_ids=mine", "student"), 403, 40301, nil)
	// The static collection route must coexist with the existing paper-detail parameter route.
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/foreign", "student"), 404, 40401, nil)
}

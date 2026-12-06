package handler

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"testing"
	"time"

	"researchai/internal/model"
	"researchai/internal/service"
	"researchai/internal/worker"
)

func TestPaperTagsPublishReparseAndPrivateSearch(t *testing.T) {
	f := newPaperFixture(t)
	id := uploadForJob(t, f)
	rag := paperRAG{parse: func(_ context.Context, v int) (service.Parsed, error) {
		text := "关键词：图嵌入；数据溯源\n图神经网络通过向量检索组织证据。"
		if v > 1 {
			text = "关键词：医学影像；小样本学习\n本文进行医学影像的图像分割。"
		}
		return service.Parsed{Count: 1, Chunks: 1, Version: v, Pages: []service.Page{{No: 1, Text: text}}}, nil
	}}
	w := worker.New(f.api.DB, rag, f.api.Library, time.Second)
	runPaperJob(t, w)
	var detail service.PaperItem
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/"+id, "student"), 200, 0, &detail)
	if !detail.TagsReady || !slices.Contains(detail.Tags, "图嵌入") {
		t.Fatalf("tags not published: %+v", detail)
	}
	for _, record := range []model.Paper{
		{ID: "foreign-tags", ProjectID: "proj-b", Code: "B", Title: "Foreign", ParseStatus: "ready", TagsJSON: `["图嵌入"]`, TagsVersion: 1},
		{ID: "removed-tags", ProjectID: "proj-a", Code: "D", Title: "Removed", ParseStatus: "deleting", TagsJSON: `["图嵌入"]`, TagsVersion: 1},
		{ID: "title-only", ProjectID: "proj-a", Code: "T", Title: "图嵌入", ParseStatus: "pending", TagsJSON: `[]`, TagsVersion: 1},
	} {
		if err := f.api.DB.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Tag search must work even when the external RAG service is unavailable.
	f.api.Search.Backend = paperRAG{search: func(map[string]int) ([]service.Hit, error) {
		t.Error("tag search called RAG")
		return nil, errors.New("offline")
	}}
	var result service.SearchResult
	endpoint := "/projects/proj-a/search?layers=tag&q=" + url.QueryEscape("图嵌")
	paperEnvelope(t, f.call("GET", endpoint, "student"), 200, 0, &result)
	if len(result.Hits) != 1 || result.Hits[0].TargetID != id || result.Hits[0].Layer != "tag" || !slices.Contains(result.Hits[0].Tags, "图嵌入") {
		t.Fatalf("wrong tag matches: %+v", result)
	}
	paperEnvelope(t, f.call("GET", endpoint, "mentor"), 403, 40302, nil)
	for _, query := range []string{"%", "_"} {
		paperEnvelope(t, f.call("GET", "/projects/proj-a/search?layers=tag&q="+url.QueryEscape(query), "student"), 200, 0, &result)
		if len(result.Hits) != 0 {
			t.Fatal("wildcard expanded", result)
		}
	}
	var bundle service.PlanningMaterialBundle
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/planning-materials?paper_ids="+id, "student"), 200, 0, &bundle)
	if len(bundle.Materials) != 1 || !slices.Contains(bundle.Materials[0].Paper.Tags, "图嵌入") {
		t.Fatalf("planning tags missing: %+v", bundle)
	}
	paperEnvelope(t, f.call("POST", "/projects/proj-a/papers/"+id+"/reparse", "student"), 202, 0, nil)
	// Ignore the deletion fixture when running the next parse job.
	if err := f.api.DB.Model(&model.Paper{}).Where("id=?", "removed-tags").Update("parse_status", "deleted").Error; err != nil {
		t.Fatal(err)
	}
	runPaperJob(t, w)
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/"+id, "student"), 200, 0, &detail)
	if !slices.Contains(detail.Tags, "医学影像") || slices.Contains(detail.Tags, "图嵌入") {
		t.Fatalf("tags did not follow new publication: %+v", detail)
	}
	paperEnvelope(t, f.call("POST", "/projects/proj-a/papers/"+id+"/reparse", "student"), 202, 0, nil)
	w.RAG = paperRAG{parse: func(context.Context, int) (service.Parsed, error) {
		return service.Parsed{}, errors.New("parser offline")
	}}
	if _, err := w.RunOnce(context.Background()); err == nil {
		t.Fatal("expected parse failure")
	}
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/"+id, "student"), 200, 0, &detail)
	if !slices.Contains(detail.Tags, "医学影像") || detail.IndexVersion != 2 {
		t.Fatalf("failed reparse lost published tags: %+v", detail)
	}
}

func TestPaperTagsBackfillWithoutReindexing(t *testing.T) {
	f := newPaperFixture(t)
	paper := model.Paper{ID: "legacy", ProjectID: "proj-a", Code: "A", Title: "Old paper", ParseStatus: "ready", IndexVersion: 7, ParseVersion: 7}
	if err := f.api.DB.Create(&paper).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.api.DB.Create(&model.PaperPage{ID: "old-page", ProjectID: "proj-a", PaperID: "legacy", PageNo: 1, Content: "Keywords: knowledge graph; multimodal\nA knowledge graph study."}).Error; err != nil {
		t.Fatal(err)
	}
	worked, err := f.api.Library.BackfillTags(context.Background())
	if err != nil || !worked {
		t.Fatal(worked, err)
	}
	record := loadPaper(t, f, "legacy")
	if record.IndexVersion != 7 || record.ParseVersion != 7 || record.ParseStatus != "ready" || !slices.Contains(service.DecodePaperTags(record.TagsJSON), "知识图谱") {
		t.Fatalf("bad backfill: %+v", record)
	}
	worked, err = f.api.Library.BackfillTags(context.Background())
	if err != nil || worked {
		t.Fatal("backfill not idempotent", worked, err)
	}
	var detail service.PaperItem
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/legacy", "student"), 200, 0, &detail)
	if !detail.TagsReady || len(detail.Tags) == 0 {
		t.Fatal(detail)
	}
}

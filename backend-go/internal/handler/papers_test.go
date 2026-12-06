package handler

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	auth "researchai/internal/pkg/jwt"
	"researchai/internal/service"
	"researchai/internal/worker"
)

// Contract fake for the hand-built PDF fixtures below; real index publication is
// covered by the Go/FastAPI acceptance tests, without a production local fallback.
type extractedPaperRAG struct{ root string }

func (r extractedPaperRAG) Parse(ctx context.Context, _, project, paper, _ string, v int) (service.Parsed, error) {
	if err := ctx.Err(); err != nil {
		return service.Parsed{}, err
	}
	raw, err := os.ReadFile(filepath.Join(r.root, project, paper+".pdf"))
	if err != nil {
		return service.Parsed{}, err
	}
	pages, err := service.ExtractPDFPages(raw, "fixture")
	return service.Parsed{Count: len(pages), Pages: pages, Chunks: len(pages), Version: v}, err
}

func (extractedPaperRAG) Delete(context.Context, string, string, string) error { return nil }

// buildTestPDFBytes constructs a valid multi-page PDF 1.4 binary with optional FlateDecode streams.
func buildTestPDFBytes(pages []string, compressed bool) []byte {
	var objs []string
	// 1: Catalog, 2: Pages root, then pairs of (Page, Content) starting at obj 3
	var kidRefs []string
	for i := range pages {
		pageObjNum := 3 + i*2
		kidRefs = append(kidRefs, fmt.Sprintf("%d 0 R", pageObjNum))
	}
	objs = append(objs, "1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	objs = append(objs, fmt.Sprintf("2 0 obj\n<< /Type /Pages /Kids [%s] /Count %d >>\nendobj\n", strings.Join(kidRefs, " "), len(pages)))

	for i, text := range pages {
		pageObjNum := 3 + i*2
		contentObjNum := pageObjNum + 1
		objs = append(objs, fmt.Sprintf("%d 0 obj\n<< /Type /Page /Parent 2 0 R /Contents %d 0 R >>\nendobj\n", pageObjNum, contentObjNum))

		esc := strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace(text)
		lines := strings.Split(esc, "\n")
		var streamBuf strings.Builder
		streamBuf.WriteString("BT\n/F1 12 Tf\n72 720 Td\n")
		for idx, ln := range lines {
			if idx > 0 {
				streamBuf.WriteString("0 -18 Td\n")
			}
			streamBuf.WriteString("(" + ln + ") Tj\n")
		}
		streamBuf.WriteString("ET\n")
		rawStream := []byte(streamBuf.String())

		if compressed {
			var z bytes.Buffer
			zw := zlib.NewWriter(&z)
			_, _ = zw.Write(rawStream)
			_ = zw.Close()
			zBytes := z.Bytes()
			objs = append(objs, fmt.Sprintf("%d 0 obj\n<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream\nendobj\n",
				contentObjNum, len(zBytes), string(zBytes)))
		} else {
			objs = append(objs, fmt.Sprintf("%d 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n",
				contentObjNum, len(rawStream), string(rawStream)))
		}
	}

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	for _, o := range objs {
		pdf.WriteString(o)
	}
	pdf.WriteString("%%EOF\n")
	return pdf.Bytes()
}

func TestPaperUploadLifecycleAndPlanningIntegration(t *testing.T) {
	api, call, student, mentor := setupPlanningAPI(t)
	uploadDir := filepath.Join(t.TempDir(), "uploads")
	if err := os.Symlink(t.TempDir(), uploadDir); err != nil {
		// Windows may deny symlink creation without Developer Mode. Still exercise the full lifecycle.
		if !os.IsPermission(err) && !errors.Is(err, syscall.Errno(1314)) {
			t.Fatal(err)
		}
		t.Log("symlink privilege unavailable; exercising lifecycle with a regular upload directory")
		if err := os.MkdirAll(uploadDir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	api.Cfg.Server.Upload = uploadDir
	api.PaperSvc.UploadDir = uploadDir
	api.PaperSvc.Papers = extractedPaperRAG{root: uploadDir}
	srv := api.Routes()

	otherStudent, err := auth.Issue("stu-zhang", api.Cfg.Auth.Secret)
	if err != nil {
		t.Fatalf("issue token for other student: %v", err)
	}

	// Create a clean project without seeded sample papers.
	createProjRes := call("POST", "/projects", jsonText(map[string]any{
		"name":              "文献驱动多模态检索优化",
		"field":             "计算机科学 · 信息检索",
		"gpu_spec":          "RTX 4090 (24GB) × 1",
		"career_goal":       "算法工程就业",
		"mentor_mode":       "open",
		"degree_req":        "可复现实验与开题报告",
		"research_question": "如何在单卡 RTX 4090 上加速多模态重排序并降低延迟？",
	}), student, "")
	if createProjRes.Code != 201 {
		t.Fatalf("create project failed: %d %s", createProjRes.Code, createProjRes.Body)
	}
	_, createdProj := decodeEnvelope[struct {
		ID string `json:"id"`
	}](t, createProjRes)
	projectID := createdProj.ID

	uploadPDF := func(path string, token, scope, filename, title string, raw []byte) *httptest.ResponseRecorder {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		part, err := w.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write(raw)
		_ = w.WriteField("filename", filename)
		if title != "" {
			_ = w.WriteField("title", title)
		}
		_ = w.Close()

		req := httptest.NewRequest("POST", "/api/v1"+path, &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if scope != "" {
			req.Header.Set("X-Project-ID", scope)
		}
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		return rr
	}

	pdf1 := buildTestPDFBytes([]string{
		"We propose a lightweight cross-encoder reranking method on MS MARCO dataset.\nIt runs on 8x A100 GPUs.",
		"Limitation: However, high compute overhead makes latency exceed 320ms on a single RTX 4090 GPU.",
	}, true)
	pdf2 := buildTestPDFBytes([]string{
		"Dynamic early-exit distillation framework for passage retrieval benchmark.\nEvaluated on single RTX 4090 GPU with 24GB VRAM.",
		"Limitation: Drawback is accuracy degradation on multi-hop retrieval queries.",
	}, false)

	// Access control checks on paper upload.
	if res := uploadPDF("/projects/"+projectID+"/papers?sync=true", mentor, projectID, "p1.pdf", "Paper 1", pdf1); res.Code != 403 {
		t.Fatalf("mentor must not upload paper: %d %s", res.Code, res.Body)
	}
	if res := uploadPDF("/projects/"+projectID+"/papers?sync=true", student, "proj-a", "p1.pdf", "Paper 1", pdf1); res.Code != 403 {
		t.Fatalf("mismatched X-Project-ID expected 403: %d %s", res.Code, res.Body)
	}
	if res := uploadPDF("/projects/"+projectID+"/papers?sync=true", otherStudent, projectID, "p1.pdf", "Paper 1", pdf1); res.Code != 403 {
		t.Fatalf("non-member student expected 403: %d %s", res.Code, res.Body)
	}

	// Keep synchronous compatibility for Paper 1 and exercise the durable async worker for Paper 2.
	up1 := uploadPDF("/projects/"+projectID+"/papers?sync=true", student, projectID, "lightweight_rerank.pdf", "Lightweight Cross-Encoder Reranking", pdf1)
	if up1.Code != 202 {
		t.Fatalf("upload paper 1 failed: %d %s", up1.Code, up1.Body)
	}
	_, up1Data := decodeEnvelope[service.UploadPaperResult](t, up1)
	if up1Data.Paper.ParseStatus != "ready" || up1Data.Paper.PageCount == nil || *up1Data.Paper.PageCount != 2 || !up1Data.Paper.HasFile {
		t.Fatalf("unexpected paper 1 upload state: %+v", up1Data)
	}

	// Duplicate SHA-256 upload must be blocked with 409 / code 40011.
	dupRes := uploadPDF("/projects/"+projectID+"/papers?sync=true", student, projectID, "copy.pdf", "Duplicate Copy", pdf1)
	if dupRes.Code != 409 {
		t.Fatalf("expected 409 duplicate conflict, got %d %s", dupRes.Code, dupRes.Body)
	}
	var dupEnv struct {
		Code int `json:"code"`
		Data struct {
			PaperID string `json:"paper_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(dupRes.Body.Bytes(), &dupEnv); err != nil || dupEnv.Code != 40011 || dupEnv.Data.PaperID != up1Data.PaperID {
		t.Fatalf("unexpected duplicate error body: %s", dupRes.Body.String())
	}

	up2 := uploadPDF("/projects/"+projectID+"/papers", student, projectID, "early_exit_rag.pdf", "Dynamic Early-Exit Distillation for Retrieval", pdf2)
	if up2.Code != 202 {
		t.Fatalf("upload paper 2 failed: %d %s", up2.Code, up2.Body)
	}
	_, up2Data := decodeEnvelope[service.UploadPaperResult](t, up2)
	extracted, err := service.ExtractPDFPages(pdf2, "Dynamic Early-Exit Distillation for Retrieval")
	if err != nil {
		t.Fatal(err)
	}
	job := worker.New(api.DB, paperRAG{parse: func(_ context.Context, version int) (service.Parsed, error) {
		return service.Parsed{Count: len(extracted), Version: version, Chunks: len(extracted), Pages: extracted}, nil
	}}, api.Library, time.Second)
	runPaperJob(t, job)

	// Verify PDF download, extracted pages, keypoints, and reparse.
	fileRes := call("GET", "/projects/"+projectID+"/papers/"+up1Data.PaperID+"/file", "", student, projectID)
	if fileRes.Code != 200 || !bytes.HasPrefix(fileRes.Body.Bytes(), []byte("%PDF-")) {
		t.Fatalf("download paper 1 file failed: %d", fileRes.Code)
	}
	pagesRes := call("GET", "/projects/"+projectID+"/papers/"+up2Data.PaperID+"/pages", "", student, projectID)
	if pagesRes.Code != 200 || !strings.Contains(pagesRes.Body.String(), "Dynamic early-exit distillation framework") {
		t.Fatalf("paper 2 extracted pages missing content: %d %s", pagesRes.Code, pagesRes.Body)
	}
	kpRes := call("GET", "/projects/"+projectID+"/papers/"+up1Data.PaperID+"/keypoints", "", student, projectID)
	if kpRes.Code != 200 {
		t.Fatalf("keypoints failed: %d %s", kpRes.Code, kpRes.Body)
	}
	_, kpData := decodeEnvelope[service.PaperKeypointsResult](t, kpRes)
	if len(kpData.Items) < 3 {
		t.Fatalf("expected >=3 extracted keypoints, got %+v", kpData.Items)
	}

	repRes := call("POST", "/projects/"+projectID+"/papers/"+up1Data.PaperID+"/reparse?sync=true", `{}`, student, projectID)
	if repRes.Code != 200 {
		t.Fatalf("reparse failed: %d %s", repRes.Code, repRes.Body)
	}
	_, repPaper := decodeEnvelope[service.PaperDetailDTO](t, repRes)
	if repPaper.IndexVersion != 2 || repPaper.ParseStatus != "ready" {
		t.Fatalf("expected index_version 2 ready after reparse, got %+v", repPaper)
	}

	// Verify paper compare matches verbatim extracted pages.
	cmpRes := call("POST", "/projects/"+projectID+"/papers/compare", jsonText(map[string]any{
		"paper_ids": []string{up1Data.PaperID, up2Data.PaperID},
	}), student, projectID)
	if cmpRes.Code != 200 {
		t.Fatalf("compare failed: %d %s", cmpRes.Code, cmpRes.Body)
	}
	_, cmpData := decodeEnvelope[service.PaperCompareResponse](t, cmpRes)
	if len(cmpData.Rows) == 0 || !cmpData.Rows[0].Cells[0].Verified {
		t.Fatalf("expected verified comparison cell against extracted PDF pages, got %+v", cmpData)
	}

	// Run Planning (candidates generate -> select) and Scheduling (stages generate -> confirm) backed by uploaded PDFs.
	candRes := call("POST", "/projects/"+projectID+"/planning/candidates/generate", jsonText(map[string]any{
		"prompt": "结合刚导入的两篇文献，围绕单卡低延迟检索重排序设计可行研究方向",
		"count":  2,
		"mode":   "job",
	}), student, projectID)
	if candRes.Code != 201 {
		t.Fatalf("generate candidates failed: %d %s", candRes.Code, candRes.Body)
	}
	_, candData := decodeEnvelope[service.GenerateCandidatesResult](t, candRes)
	if candData.Meta.LiteratureGuard == nil || candData.Meta.LiteratureGuard.LibraryPaperCount != 2 || candData.Meta.LiteratureGuard.LibraryPagesReadCount != 4 {
		t.Fatalf("expected guard to read 2 uploaded papers (4 pages), got %+v", candData.Meta.LiteratureGuard)
	}
	if len(candData.Items) == 0 || candData.Items[0].WhatToResearch == "" || candData.Items[0].HowToResearch == "" || candData.Items[0].QuickCheckHint == "" {
		t.Fatalf("expected full research synthesis fields on generated candidate: %+v", candData.Items)
	}

	selRes := call("POST", "/projects/"+projectID+"/planning/candidates/"+candData.Items[0].ID+"/select", `{}`, student, projectID)
	if selRes.Code != 200 {
		t.Fatalf("select candidate failed: %d %s", selRes.Code, selRes.Body)
	}

	stageGen := call("POST", "/projects/"+projectID+"/planning/stages/generate", jsonText(map[string]any{
		"force_regenerate": true,
		"stage_count":      4,
		"total_weeks":      10,
	}), student, projectID)
	if stageGen.Code != 200 {
		t.Fatalf("generate stages failed: %d %s", stageGen.Code, stageGen.Body)
	}
	_, drafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, stageGen)
	if len(drafts) != 4 || drafts[0].PlanningBasis == "" || drafts[0].QuickValidation == "" || len(drafts[0].WorkMilestones) < 3 || drafts[0].DetailedWork == "" {
		t.Fatalf("expected detailed schedule drafts grounded in planning: %+v", drafts)
	}

	confRes := call("POST", "/projects/"+projectID+"/planning/stages/confirm", jsonText(map[string]any{
		"base_version":   drafts[0].BaseVersion,
		"replace_stages": true,
		"stages":         drafts,
	}), student, projectID)
	if confRes.Code != 200 {
		t.Fatalf("confirm stages failed: %d %s", confRes.Code, confRes.Body)
	}

	schedRes := call("GET", "/projects/"+projectID+"/schedule", "", student, projectID)
	if schedRes.Code != 200 {
		t.Fatalf("get schedule failed: %d %s", schedRes.Code, schedRes.Body)
	}
	_, sched := decodeEnvelope[service.ScheduleResponseDTO](t, schedRes)
	if len(sched.Stages) != 4 || sched.Stages[0].QuickValidation == "" || len(sched.Stages[0].WorkMilestones) < 3 {
		t.Fatalf("expected persisted detailed work & quick validation on schedule: %+v", sched.Stages)
	}

	// Delete paper 2, confirm list shrinks, and allow re-upload afterward.
	delRes := call("DELETE", "/projects/"+projectID+"/papers/"+up2Data.PaperID, "", student, projectID)
	if delRes.Code != 202 {
		t.Fatalf("delete paper 2 failed: %d %s", delRes.Code, delRes.Body)
	}
	runPaperJob(t, job)
	listRes := call("GET", "/projects/"+projectID+"/papers", "", student, projectID)
	_, list := decodeEnvelope[[]struct {
		ID string `json:"id"`
	}](t, listRes)
	if len(list) != 1 || list[0].ID != up1Data.PaperID {
		t.Fatalf("expected 1 remaining paper after delete, got %+v", list)
	}
	reup := uploadPDF("/projects/"+projectID+"/papers?sync=true", student, projectID, "early_exit_rag.pdf", "Reuploaded Paper", pdf2)
	if reup.Code != 202 {
		t.Fatalf("expected deleted paper SHA to be re-uploadable: %d %s", reup.Code, reup.Body)
	}

	// Empty-text PDF should transition cleanly to failed with actionable error message.
	emptyPDF := []byte("%PDF-1.4\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj\n3 0 obj << /Type /Page /Parent 2 0 R >> endobj\n%%EOF\n")
	emptyUp := uploadPDF("/projects/"+projectID+"/papers?sync=true", student, projectID, "scanned_only.pdf", "Scanned Paper", emptyPDF)
	if emptyUp.Code != 202 {
		t.Fatalf("expected 202 on scanned pdf upload, got %d %s", emptyUp.Code, emptyUp.Body)
	}
	_, emptyData := decodeEnvelope[service.UploadPaperResult](t, emptyUp)
	if emptyData.Paper.ParseStatus != "failed" || emptyData.Paper.LastError == "" {
		t.Fatalf("expected failed parse status on empty pdf, got %+v", emptyData)
	}
}

func TestLegacyWindowsPDFOriginalPathAndProjectDeleteDiskCleanup(t *testing.T) {
	api, call, student, _ := setupPlanningAPI(t)
	uploadDir := t.TempDir()
	api.Cfg.Server.Upload = uploadDir
	api.PaperSvc.UploadDir = uploadDir
	api.PaperSvc.Papers = extractedPaperRAG{root: uploadDir}
	api.Schedule.UploadDir = uploadDir
	srv := api.Routes()

	uploadFile := func(urlPath, token, projScope, fieldName, filename string, extraFields map[string]string, data []byte) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for k, v := range extraFields {
			_ = w.WriteField(k, v)
		}
		part, err := w.CreateFormFile(fieldName, filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatal(err)
		}
		_ = w.Close()
		req := httptest.NewRequest("POST", "/api/v1"+urlPath, &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token)
		if projScope != "" {
			req.Header.Set("X-Project-ID", projScope)
		}
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		return rr
	}

	// Create a dedicated project and upload both a PDF and a stage deliverable file, plus a sibling sentinel in proj-a.
	createRes := call("POST", "/projects", `{"name":"磁盘清理回归测试课题","field":"NLP"}`, student, "")
	if createRes.Code != 201 {
		t.Fatalf("POST /projects failed: %d %s", createRes.Code, createRes.Body)
	}
	_, proj := decodeEnvelope[struct {
		ID string `json:"id"`
	}](t, createRes)

	// Confirm stages so the project has a stage to attach a deliverable to.
	genRes := call("POST", "/projects/"+proj.ID+"/planning/stages/generate", `{}`, student, proj.ID)
	if genRes.Code != 200 {
		t.Fatalf("generate stages failed: %d %s", genRes.Code, genRes.Body)
	}
	_, drafts := decodeEnvelope[[]service.PlanningStageDraftDTO](t, genRes)
	confRes := call("POST", "/projects/"+proj.ID+"/planning/stages/confirm", jsonText(map[string]any{
		"base_version": drafts[0].BaseVersion,
		"stages":       drafts,
	}), student, proj.ID)
	if confRes.Code != 200 {
		t.Fatalf("confirm stages failed: %d %s", confRes.Code, confRes.Body)
	}
	_, sched := decodeEnvelope[service.ScheduleResponseDTO](t, call("GET", "/projects/"+proj.ID+"/schedule", "", student, proj.ID))
	if len(sched.Stages) == 0 {
		t.Fatalf("expected stages on new project")
	}

	pdfBytes := buildTestPDFBytes([]string{"Windows legacy path verification content on RTX 4090."}, false)
	upPDF := uploadFile("/projects/"+proj.ID+"/papers?sync=true", student, proj.ID, "file", "legacy_win.pdf", map[string]string{
		"title": "Legacy Windows Path Paper",
	}, pdfBytes)
	if upPDF.Code != 202 {
		t.Fatalf("upload PDF failed: %d %s", upPDF.Code, upPDF.Body)
	}
	_, paperRes := decodeEnvelope[service.UploadPaperResult](t, upPDF)

	// 1. Overwrite file_path with Windows backslash historical format -> GET /file must still return 200 OK.
	winPath := proj.ID + `\` + paperRes.PaperID + ".pdf"
	if err := api.DB.Table("papers").Where("project_id = ? AND id = ?", proj.ID, paperRes.PaperID).Update("file_path", winPath).Error; err != nil {
		t.Fatal(err)
	}
	fileRes := call("GET", "/projects/"+proj.ID+"/papers/"+paperRes.PaperID+"/file", "", student, proj.ID)
	if fileRes.Code != 200 || !bytes.Equal(fileRes.Body.Bytes(), pdfBytes) {
		t.Fatalf("expected 200 with exact PDF bytes for Windows legacy path %q, got %d (%d bytes)", winPath, fileRes.Code, fileRes.Body.Len())
	}

	// Also verify .\proj\paper.pdf variant works, while traversal/wrong-project paths still return 404.
	dotWinPath := `.\` + winPath
	if err := api.DB.Table("papers").Where("project_id = ? AND id = ?", proj.ID, paperRes.PaperID).Update("file_path", dotWinPath).Error; err != nil {
		t.Fatal(err)
	}
	if r := call("GET", "/projects/"+proj.ID+"/papers/"+paperRes.PaperID+"/file", "", student, proj.ID); r.Code != 200 {
		t.Fatalf("expected 200 for .\\ Windows legacy path %q, got %d", dotWinPath, r.Code)
	}
	for _, badPath := range []string{`..\proj-a\` + paperRes.PaperID + ".pdf", `C:\` + winPath, `proj-a\` + paperRes.PaperID + ".pdf"} {
		if err := api.DB.Table("papers").Where("project_id = ? AND id = ?", proj.ID, paperRes.PaperID).Update("file_path", badPath).Error; err != nil {
			t.Fatal(err)
		}
		if r := call("GET", "/projects/"+proj.ID+"/papers/"+paperRes.PaperID+"/file", "", student, proj.ID); r.Code != 404 {
			t.Fatalf("expected 404 for unsafe legacy path %q, got %d", badPath, r.Code)
		}
	}

	// 2. Upload a stage deliverable file on the project and place a sibling sentinel file under proj-a.
	upDeliv := uploadFile(
		"/projects/"+proj.ID+"/stages/"+sched.Stages[0].ID+"/deliverables",
		student, proj.ID, "file", "stage_result.md",
		map[string]string{"note": "阶段成果测试文件"},
		[]byte("# Stage Result\nRecall@10 = 86.1%"),
	)
	if upDeliv.Code != 201 {
		t.Fatalf("upload stage deliverable failed: %d %s", upDeliv.Code, upDeliv.Body)
	}

	// Also upload a #9 stage_files attachment (which holds a REFERENCES projects(id) foreign key).
	upStageFile := uploadFile(
		"/projects/"+proj.ID+"/schedule/stages/"+sched.Stages[0].ID+"/files",
		student, proj.ID, "file", "stage_attachment.csv",
		map[string]string{"note": "阶段外键附件测试"},
		[]byte("group,recall\nours,86.1\n"),
	)
	if upStageFile.Code != 201 {
		t.Fatalf("upload stage_file failed: %d %s", upStageFile.Code, upStageFile.Body)
	}

	pdfDir := filepath.Join(uploadDir, proj.ID)
	stageFilesDir := filepath.Join(uploadDir, proj.ID, "stage-files", sched.Stages[0].ID)
	delivDir := filepath.Join(uploadDir, "deliverables", proj.ID)
	if _, err := os.Stat(filepath.Join(pdfDir, paperRes.PaperID+".pdf")); err != nil {
		t.Fatalf("expected PDF on disk before project deletion: %v", err)
	}
	if entries, err := os.ReadDir(stageFilesDir); err != nil || len(entries) == 0 {
		t.Fatalf("expected stage_files attachment on disk before project deletion: entries=%v err=%v", entries, err)
	}
	if entries, err := os.ReadDir(delivDir); err != nil || len(entries) == 0 {
		t.Fatalf("expected deliverable files on disk before project deletion: entries=%v err=%v", entries, err)
	}

	siblingSentinel := filepath.Join(uploadDir, "proj-a", "keep.pdf")
	if err := os.MkdirAll(filepath.Dir(siblingSentinel), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(siblingSentinel, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}

	// Delete the project -> stage_files FK must not block deletion, and BOTH PDF/stage-files dir and deliverables dir must be removed from disk!
	delRes := call("DELETE", "/projects/"+proj.ID, "", student, proj.ID)
	if delRes.Code != 200 {
		t.Fatalf("DELETE /projects/%s failed: %d %s", proj.ID, delRes.Code, delRes.Body)
	}
	var leftoverStageFiles int64
	if err := api.DB.Table("stage_files").Where("project_id = ?", proj.ID).Count(&leftoverStageFiles).Error; err != nil || leftoverStageFiles != 0 {
		t.Fatalf("expected 0 stage_files rows after project delete, got count=%d err=%v", leftoverStageFiles, err)
	}
	if _, err := os.Stat(pdfDir); !os.IsNotExist(err) {
		t.Fatalf("expected PDF upload dir %s removed after project delete, stat err=%v", pdfDir, err)
	}
	if _, err := os.Stat(delivDir); !os.IsNotExist(err) {
		t.Fatalf("expected stage deliverables dir %s removed after project delete, stat err=%v", delivDir, err)
	}
	if _, err := os.Stat(siblingSentinel); err != nil {
		t.Fatalf("expected sibling project file %s untouched, err=%v", siblingSentinel, err)
	}
}

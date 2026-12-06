package handler

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"researchai/internal/service"
)

func (e *testEnv) uploadStageFile(path, name, note, tok string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", name)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err = fw.Write([]byte("stage result content")); err != nil {
		e.t.Fatal(err)
	}
	if err = w.WriteField("note", note); err != nil {
		e.t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		e.t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/v1"+path, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	rr := httptest.NewRecorder()
	e.srv.ServeHTTP(rr, req)
	return rr
}

func TestSchedule_ReadVersionsAndRevise(t *testing.T) {
	env := newM4TestEnv(t)

	rr := env.call("GET", "/projects/proj-a/schedule", "", env.stuTok, "")
	if rr.Code != 200 {
		t.Fatal(rr.Code, rr.Body.String())
	}
	_, schedule := decodeEnvelope[service.ScheduleResponseDTO](t, rr)
	if schedule.CurrentVersion != "v2.0" || len(schedule.Stages) != 4 {
		t.Fatalf("schedule: %s %d stages", schedule.CurrentVersion, len(schedule.Stages))
	}
	var codes []string
	for _, s := range schedule.Stages {
		codes = append(codes, s.TaskCode)
	}
	if got := strings.Join(codes, ","); got != "E01,E02,E03,T04" {
		t.Fatalf("stage order %q", got)
	}
	if schedule.Stages[2].StartSlot != 2 || schedule.Stages[2].SpanSlots != 2 || schedule.Stages[0].StartSlot != 0 {
		t.Fatalf("timeline slots: %+v", schedule.Stages)
	}

	rr = env.call("GET", "/projects/proj-a/schedule/versions", "", env.stuTok, "")
	if rr.Code != 200 {
		t.Fatal(rr.Code, rr.Body.String())
	}
	_, versions := decodeEnvelope[[]service.PlanVersionDTO](t, rr)
	if len(versions) != 2 || versions[0].VersionTag != "v2.0" || len(versions[0].SnapshotTasks) != 4 {
		t.Fatalf("versions: %+v", versions)
	}

	// A revision based on a stale version must be rejected instead of overwriting newer work.
	stale := `{"base_version":"v1.0","change_summary":"stale","stages":[{"id":"st-e02","task_code":"E02","title":"E02","week_range":"第3—4周","status":"pending"}]}`
	if rr = env.call("PUT", "/projects/proj-a/schedule", stale, env.stuTok, ""); rr.Code != 409 {
		t.Fatalf("stale revision: %d %s", rr.Code, rr.Body.String())
	}
	badStatus := `{"base_version":"v2.0","stages":[{"id":"st-e02","task_code":"E02","title":"E02","week_range":"第3—4周","status":"finished"}]}`
	if rr = env.call("PUT", "/projects/proj-a/schedule", badStatus, env.stuTok, ""); rr.Code != 400 {
		t.Fatalf("invalid status: %d %s", rr.Code, rr.Body.String())
	}

	// Tampering with a completed stage without unlocking is rejected.
	tamperedDone := `{"base_version":"v2.0","change_summary":"tamper","stages":[{"id":"st-e01","task_code":"E01","title":"tampered","week_range":"第9—10周","status":"pending","deliverable":"x"}]}`
	if rr = env.call("PUT", "/projects/proj-a/schedule", tamperedDone, env.stuTok, ""); rr.Code != 400 {
		t.Fatalf("tampered done stage should be rejected: %d %s", rr.Code, rr.Body.String())
	}

	e01 := schedule.Stages[0]
	var draft strings.Builder
	draft.WriteString(`{"base_version":"v2.0","change_summary":"E02 完成","stages":[`)
	draft.WriteString(jsonText(e01) + `,`)
	draft.WriteString(`{"id":"st-e02","task_code":"E02","title":"E02 轻量重排复现测试","week_range":"第3—4周","status":"done","progress_note":"验证通过"},`)
	draft.WriteString(`{"id":"st-e03","task_code":"E03","title":"E03 单变量对照实验","week_range":"第5—7周","status":"in_progress"},`)
	draft.WriteString(`{"id":"st-t04","task_code":"T04","title":"T04 开题报告与论文初稿","week_range":"第8—10周","status":"pending"}]}`)
	rr = env.call("PUT", "/projects/proj-a/schedule", draft.String(), env.stuTok, "")
	if rr.Code != 200 {
		t.Fatalf("revision: %d %s", rr.Code, rr.Body.String())
	}
	_, revised := decodeEnvelope[service.ScheduleResponseDTO](t, rr)
	if revised.CurrentVersion != "v3.0" || len(revised.Stages) != 4 {
		t.Fatalf("revised: %s %d", revised.CurrentVersion, len(revised.Stages))
	}
	if revised.Stages[0].Title != "E01 统一评测集与基线" || revised.Stages[0].Status != "done" || revised.Stages[0].WeekRange != "第1—2周" {
		t.Fatalf("done stage was rewritten: %+v", revised.Stages[0])
	}
	if revised.Stages[1].Status != "done" || revised.Stages[1].ProgressNote != "验证通过" {
		t.Fatalf("E02 not updated: %+v", revised.Stages[1])
	}
	for _, s := range revised.Stages {
		if s.PlanVersion != "v3.0" {
			t.Fatalf("%s still on %s", s.TaskCode, s.PlanVersion)
		}
	}
	var versionsCount int64
	env.db.Table("plan_versions").Where("project_id='proj-a'").Count(&versionsCount)
	if versionsCount != 3 {
		t.Fatal("plan version snapshot not written:", versionsCount)
	}
}

func TestStageFiles_UploadListDownloadDelete(t *testing.T) {
	env := newM4TestEnv(t)
	base := "/projects/proj-a/schedule/stages/st-e03/files"

	if rr := env.uploadStageFile(base, "results.pdf", "单变量对照表", env.menTok); rr.Code != 403 {
		t.Fatalf("mentor upload must be refused: %d %s", rr.Code, rr.Body.String())
	}
	if rr := env.uploadStageFile("/projects/proj-a/schedule/stages/st-m01/files", "results.pdf", "", env.stuTok); rr.Code != 404 {
		t.Fatalf("stage of another project must not be found: %d %s", rr.Code, rr.Body.String())
	}
	if rr := env.uploadStageFile(base, "run.exe", "", env.stuTok); rr.Code != 400 {
		t.Fatalf("disallowed extension: %d %s", rr.Code, rr.Body.String())
	}

	if rr := env.call("GET", base, "", env.stuTok, ""); rr.Code != 200 || !strings.Contains(rr.Body.String(), `"data":[]`) {
		t.Fatalf("empty list: %d %s", rr.Code, rr.Body.String())
	}

	rr := env.uploadStageFile(base, "../../对照结果.xlsx", "消融实验结果", env.stuTok)
	if rr.Code != 201 {
		t.Fatalf("upload: %d %s", rr.Code, rr.Body.String())
	}
	_, file := decodeEnvelope[struct {
		ID       string `json:"id"`
		FileName string `json:"file_name"`
		Note     string `json:"note"`
		Size     int64  `json:"size_bytes"`
		Path     string `json:"stored_path"`
	}](t, rr)
	if file.ID == "" || file.FileName != "对照结果.xlsx" || file.Note != "消融实验结果" || file.Size != 20 {
		t.Fatalf("uploaded row: %+v", file)
	}
	if file.Path != "" {
		t.Fatal("stored_path must not be exposed")
	}
	if _, err := os.Stat(filepath.Join(env.cfg.Server.Upload, "proj-a", "stage-files", "st-e03", file.ID+"-对照结果.xlsx")); err != nil {
		t.Fatal("file not stored:", err)
	}

	// Before student explicitly uploads stage_files to mentor, mentor list is empty and download returns 404.
	rr = env.call("GET", base, "", env.menTok, "")
	if rr.Code != 200 || strings.Contains(rr.Body.String(), "对照结果.xlsx") {
		t.Fatalf("unsynced stage_file must NOT appear in mentor list before explicit sync: %d %s", rr.Code, rr.Body.String())
	}
	path := base + "/" + file.ID
	if rr = env.call("GET", path, "", env.menTok, ""); rr.Code != 404 {
		t.Fatalf("unsynced stage_file download must be 404 for mentor: %d", rr.Code)
	}

	// Student explicitly selects and uploads this stage_file to mentor.
	if rr = env.call("POST", "/projects/proj-a/mentor-sync", `{"stage_file_ids":["`+file.ID+`"]}`, env.stuTok, "proj-a"); rr.Code != 200 {
		t.Fatalf("mentor-sync failed: %d %s", rr.Code, rr.Body.String())
	}

	rr = env.call("GET", base, "", env.menTok, "")
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "对照结果.xlsx") {
		t.Fatalf("mentor list after explicit sync: %d %s", rr.Code, rr.Body.String())
	}

	rr = env.call("GET", path, "", env.menTok, "")
	if rr.Code != 200 || rr.Body.String() != "stage result content" {
		t.Fatalf("download: %d %q", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/octet-stream") {
		t.Fatalf("spreadsheet must download as attachment, got %q", got)
	}
	if got := rr.Header().Get("Content-Disposition"); !strings.Contains(got, "attachment") {
		t.Fatalf("Content-Disposition %q", got)
	}
	if rr = env.call("GET", base+"/missing", "", env.stuTok, ""); rr.Code != 404 {
		t.Fatalf("unknown file: %d", rr.Code)
	}
	// A file of the same project under a different stage is not reachable through this path.
	if rr = env.call("GET", "/projects/proj-a/schedule/stages/st-e02/files/"+file.ID, "", env.stuTok, ""); rr.Code != 404 {
		t.Fatalf("cross-stage access: %d", rr.Code)
	}
	if rr = env.call("DELETE", path, "", env.menTok, ""); rr.Code != 403 {
		t.Fatalf("mentor delete must be refused: %d", rr.Code)
	}
	if rr = env.call("DELETE", path, "", env.stuTok, ""); rr.Code != 204 {
		t.Fatalf("delete: %d %s", rr.Code, rr.Body.String())
	}
	if _, err := os.Stat(filepath.Join(env.cfg.Server.Upload, "proj-a", "stage-files", "st-e03", file.ID+"-对照结果.xlsx")); !os.IsNotExist(err) {
		t.Fatalf("file still on disk: %v", err)
	}
	if rr = env.call("DELETE", path, "", env.stuTok, ""); rr.Code != 404 {
		t.Fatalf("second delete: %d", rr.Code)
	}

	// Regression 1: arbitrarily long academic PDF filenames (> 280 chars) keep 100% of their original name with zero character truncation, upload >= 40MB cleanly, and download/delete properly.
	ultraLongPDFName := strings.Repeat("Deep Reinforcement Learning-Empowered Dynamic Scheduling in Cyber Physical Systems ", 3) + "Case Study on Distributed Generation Systems.pdf"
	var bigBuf bytes.Buffer
	mw := multipart.NewWriter(&bigBuf)
	fw, err := mw.CreateFormFile("file", ultraLongPDFName)
	if err != nil {
		t.Fatal(err)
	}
	pdfPayload := append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("A"), 40<<20)...)
	if _, err = fw.Write(pdfPayload); err != nil {
		t.Fatal(err)
	}
	longNote := strings.Repeat("详细实验成果说明无字符限制验证；", 40)
	_ = mw.WriteField("note", longNote)
	_ = mw.Close()
	bigReq := httptest.NewRequest("POST", "/api/v1"+base, &bigBuf)
	bigReq.Header.Set("Content-Type", mw.FormDataContentType())
	bigReq.Header.Set("Authorization", "Bearer "+env.stuTok)
	rrBig := httptest.NewRecorder()
	env.srv.ServeHTTP(rrBig, bigReq)
	if rrBig.Code != 201 {
		t.Fatalf("expected 201 uploading 40MB ultra-long-filename PDF, got %d %s", rrBig.Code, rrBig.Body.String())
	}
	_, bigFile := decodeEnvelope[struct {
		ID       string `json:"id"`
		FileName string `json:"file_name"`
		Note     string `json:"note"`
		Size     int64  `json:"size_bytes"`
	}](t, rrBig)
	if bigFile.FileName != ultraLongPDFName || bigFile.Note != longNote || bigFile.Size != int64(len(pdfPayload)) {
		t.Fatalf("expected full untruncated filename & note and exact size, got %+v", bigFile)
	}
	if rrDl := env.call("GET", base+"/"+bigFile.ID, "", env.stuTok, ""); rrDl.Code != 200 || rrDl.Body.Len() != len(pdfPayload) {
		t.Fatalf("expected 200 downloading compact-path ultra-long PDF, got %d len=%d", rrDl.Code, rrDl.Body.Len())
	}

	// Regression 2: multi-file batch upload via 'files' field (<= 10 files, <= 100MB total) & >10 files rejection.
	buildStageBatchReq := func(count int) *httptest.ResponseRecorder {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		for i := 0; i < count; i++ {
			part, pErr := w.CreateFormFile("files", "batch_item_"+strings.Repeat("x", 150)+"_"+string(rune('a'+i))+".pdf")
			if pErr != nil {
				t.Fatal(pErr)
			}
			_, _ = part.Write([]byte("%PDF-1.4\nbatch content"))
		}
		_ = w.WriteField("note", "批量导入阶段成果")
		_ = w.Close()
		r := httptest.NewRequest("POST", "/api/v1"+base, &b)
		r.Header.Set("Content-Type", w.FormDataContentType())
		r.Header.Set("Authorization", "Bearer "+env.stuTok)
		rec := httptest.NewRecorder()
		env.srv.ServeHTTP(rec, r)
		return rec
	}
	if rrTooMany := buildStageBatchReq(11); rrTooMany.Code != 400 {
		t.Fatalf("expected 400 when batch importing >10 stage files, got %d %s", rrTooMany.Code, rrTooMany.Body.String())
	}
	rrBatchOK := buildStageBatchReq(3)
	if rrBatchOK.Code != 201 {
		t.Fatalf("expected 201 on 3-file batch import, got %d %s", rrBatchOK.Code, rrBatchOK.Body.String())
	}
	_, batchData := decodeEnvelope[struct {
		UploadedCount int `json:"uploaded_count"`
		Files         []struct {
			ID       string `json:"id"`
			FileName string `json:"file_name"`
		} `json:"files"`
	}](t, rrBatchOK)
	if batchData.UploadedCount != 3 || len(batchData.Files) != 3 || !strings.HasSuffix(batchData.Files[0].FileName, ".pdf") {
		t.Fatalf("unexpected batch upload response: %+v", batchData)
	}
}

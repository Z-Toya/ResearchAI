package handler

import (
	"encoding/json"
	"strings"
	"testing"

	"researchai/internal/service"
)

func (e *testEnv) stageIDFor(projectID, taskCode string) string {
	e.t.Helper()
	var stageIDs []string
	if err := e.db.Raw("SELECT id FROM plan_stages WHERE project_id = ? AND task_code = ?", projectID, taskCode).Scan(&stageIDs).Error; err != nil {
		e.t.Fatal(err)
	}
	if len(stageIDs) != 1 {
		e.t.Fatalf("expected one %s stage, got %v", taskCode, stageIDs)
	}
	return stageIDs[0]
}

// 一份报告绑定一个排期阶段后，正文可以引用该阶段归档的文件，生成草稿只汇总该阶段的实验版本。
func TestReports_BindStageAndCiteStageFiles(t *testing.T) {
	env := newM4TestEnv(t)
	stageID := env.stageIDFor("proj-a", "E02")

	rr := env.uploadStageFile("/projects/proj-a/schedule/stages/"+stageID+"/files", "对照结果.csv", "消融实验", env.stuTok)
	if rr.Code != 201 {
		t.Fatal(rr.Code, rr.Body.String())
	}
	var createdFile struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &createdFile); err != nil {
		t.Fatal(err)
	}
	fileID := createdFile.Data.ID

	// 手动新建：阶段必须属于当前课题。
	rr = env.call("POST", "/projects/proj-a/reports", `{"stage_id":"`+stageID+`","title":"E02 阶段报告"}`, env.stuTok, "proj-a")
	if rr.Code != 201 {
		t.Fatal(rr.Code, rr.Body.String())
	}
	_, created := decodeEnvelope[service.StageReportDTO](t, rr)
	if created.StageID != stageID {
		t.Fatalf("stage_id = %q, want %q", created.StageID, stageID)
	}
	rr = env.call("POST", "/projects/proj-a/reports", `{"stage_id":"st-other-project","title":"越界阶段"}`, env.stuTok, "proj-a")
	if rr.Code != 400 {
		t.Fatalf("foreign stage: got %d %s", rr.Code, rr.Body.String())
	}

	// 正文中的阶段文件锚点随保存一起核验。
	rr = env.call("PUT", "/projects/proj-a/reports/"+created.ID,
		`{"results_md":"消融结果见 [[file:`+fileID+`|对照结果.csv]] 与 [[file:sf-missing|已删除文件]]。"}`,
		env.stuTok, "proj-a")
	if rr.Code != 200 {
		t.Fatal(rr.Code, rr.Body.String())
	}
	_, saved := decodeEnvelope[service.StageReportDTO](t, rr)
	verified, missing := 0, 0
	for _, c := range saved.Citations {
		switch c.Kind {
		case "stage_file":
			if c.Verified {
				verified++
			} else {
				missing++
			}
		}
	}
	if verified != 1 || missing != 1 {
		t.Fatalf("stage_file citations: %d verified, %d missing; %+v", verified, missing, saved.Citations)
	}

	// 自动生成：未指定实验版本时只纳入 E02 的版本，并列出该阶段的归档文件。
	rr = env.call("POST", "/projects/proj-a/reports/generate", `{"stage_id":"`+stageID+`"}`, env.stuTok, "proj-a")
	if rr.Code != 201 {
		t.Fatal(rr.Code, rr.Body.String())
	}
	_, generated := decodeEnvelope[service.StageReportDTO](t, rr)
	if !strings.HasPrefix(generated.Title, "E02 阶段报告：") {
		t.Fatalf("title %q should start with the stage code", generated.Title)
	}
	if !strings.Contains(generated.ResultsMd, "实验 E02 v2.1") || strings.Contains(generated.ResultsMd, "E01 v1.0") {
		t.Fatalf("results should only cite E02 experiments: %q", generated.ResultsMd)
	}
	if !strings.Contains(generated.ResultsMd, "[[file:"+fileID+"|对照结果.csv]]") {
		t.Fatalf("results should list the archived stage file: %q", generated.ResultsMd)
	}
	for _, bound := range generated.BoundExpVersions {
		if !strings.HasPrefix(bound, "E02 ") {
			t.Fatalf("bound experiments leaked another stage: %v", generated.BoundExpVersions)
		}
	}

	// 文件被删除后，历史引用保留文字但标记为待核实。
	rr = env.call("DELETE", "/projects/proj-a/schedule/stages/"+stageID+"/files/"+fileID, "", env.stuTok, "proj-a")
	if rr.Code != 204 {
		t.Fatal(rr.Code, rr.Body.String())
	}
	rr = env.call("GET", "/projects/proj-a/reports", "", env.stuTok, "proj-a")
	if rr.Code != 200 {
		t.Fatal(rr.Code, rr.Body.String())
	}
	_, listed := decodeEnvelope[[]service.StageReportDTO](t, rr)
	found := false
	for _, rep := range listed {
		if rep.ID != created.ID {
			continue
		}
		found = true
		for _, c := range rep.Citations {
			if c.Kind == "stage_file" && c.TargetID == fileID && c.Verified {
				t.Fatalf("deleted file should no longer verify: %+v", c)
			}
		}
	}
	if !found {
		t.Fatal("saved report missing from listing")
	}
}

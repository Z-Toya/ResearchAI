package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"researchai/internal/config"
	"researchai/internal/model"
)

type stubModelRouter struct {
	reply string
	calls int
}

func (s *stubModelRouter) Stream(_ context.Context, _, _, _ string, delta func(string) error) (*Usage, error) {
	s.calls++
	if err := delta(s.reply); err != nil {
		return nil, err
	}
	return &Usage{In: 120, Out: 45}, nil
}

func setupTestDB(t *testing.T) (*ScheduleManager, *PlanningManager) {
	t.Helper()
	db, err := model.Open("sqlite", filepath.Join(t.TempDir(), "svc.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := model.Seed(db, "demo"); err != nil {
		t.Fatal(err)
	}
	var cfg config.Config
	cfg.Router.Mode = "mock"
	cfg.Router.Prices = "test-v1"
	return NewScheduleManager(db), NewPlanningManager(db, cfg, nil)
}

func TestBlankProjectStartsWithWorkInProgress(t *testing.T) {
	schedule, planning := setupTestDB(t)
	ctx := context.Background()

	for _, tc := range []struct {
		name      string
		model     ModelRouter
		input     GenerateStagesInput
		wantCount int
	}{
		{name: "template without a model", wantCount: 4},
		{
			name:      "model returns an unsupported completion",
			model:     &stubModelRouter{reply: `[{"title":"准备基线","status":"done"},{"title":"验证结果","status":"in_progress"}]`},
			input:     GenerateStagesInput{ForceRegenerate: true},
			wantCount: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projectID := model.ID()
			err := planning.DB.Exec(
				"INSERT INTO projects(id, code, student_id, mentor_id, name) SELECT ?, 'NEW', student_id, mentor_id, '空白课题' FROM projects WHERE id='proj-a'",
				projectID,
			).Error
			if err != nil {
				t.Fatal(err)
			}
			cfg := planning.Cfg
			cfg.Router.Mode = "live"
			manager := NewPlanningManager(planning.DB, cfg, tc.model)
			drafts, err := manager.GenerateStageDrafts(ctx, projectID, "blank-plan", tc.input)
			if err != nil || len(drafts) != tc.wantCount {
				t.Fatalf("generate blank schedule: %+v, %v", drafts, err)
			}
			for i, draft := range drafts {
				want := "pending"
				if i == 0 {
					want = "in_progress"
				}
				if draft.Status != want {
					t.Fatalf("draft %d status = %q, want %q", i+1, draft.Status, want)
				}
			}
			if _, err := manager.ConfirmStages(ctx, projectID, ConfirmStagesInput{
				BaseVersion: drafts[0].BaseVersion, Stages: drafts,
			}); err != nil {
				t.Fatal(err)
			}
			saved, err := schedule.GetSchedule(ctx, projectID)
			if err != nil || len(saved.Stages) != len(drafts) {
				t.Fatalf("read saved schedule: %+v, %v", saved, err)
			}
			for i, stage := range saved.Stages {
				if stage.Status != drafts[i].Status {
					t.Fatalf("saved stage %d status = %q, want %q", i+1, stage.Status, drafts[i].Status)
				}
			}
		})
	}
}

func TestComputeCompositeScore(t *testing.T) {
	m, i, f := 4.5, 4.0, 4.8
	job := ComputeCompositeScore("ready", &m, &i, &f, "job")
	if job == nil || *job != 4.53 {
		t.Fatalf("expected job score 4.53, got %v", job)
	}
	acad := ComputeCompositeScore("ready", &m, &i, &f, "academic")
	if acad == nil || *acad != 4.38 {
		t.Fatalf("expected academic score 4.38, got %v", acad)
	}
	if blocked := ComputeCompositeScore("data_pending", &m, &i, &f, "job"); blocked != nil {
		t.Fatalf("expected nil composite score for data_pending, got %v", *blocked)
	}
	if blocked := ComputeCompositeScore("over_budget", &m, &i, &f, "academic"); blocked != nil {
		t.Fatalf("expected nil composite score for over_budget, got %v", *blocked)
	}
	if missingFeas := ComputeCompositeScore("ready", &m, &i, nil, "job"); missingFeas != nil {
		t.Fatalf("expected nil composite score when feasibility is nil, got %v", *missingFeas)
	}
}

func TestDeriveSlotsAndWeekRange(t *testing.T) {
	cases := []struct {
		weekRange string
		start     int
		span      int
	}{
		{"第1—2周", 0, 1},
		{"第3—4周", 1, 1},
		{"第5—7周", 2, 2},
		{"第8—10周", 4, 2},
		{"第7周", 3, 1},
		{"第9—10周·开题节点", 4, 2},
		{"开题节点", 5, 1},
	}
	for _, tc := range cases {
		s, sp := DeriveSlots(tc.weekRange)
		if s != tc.start || sp != tc.span {
			t.Fatalf("DeriveSlots(%q) = (%d,%d), want (%d,%d)", tc.weekRange, s, sp, tc.start, tc.span)
		}
	}
	// Verify round-trip for canonical slot ranges.
	for start := 0; start <= 5; start++ {
		for span := 1; span <= 6-start; span++ {
			wr := SlotsToWeekRange(start, span)
			gotS, gotSpan := DeriveSlots(wr)
			if gotS != start || gotSpan != span {
				t.Fatalf("round-trip (%d,%d) -> %q -> (%d,%d)", start, span, wr, gotS, gotSpan)
			}
		}
	}
}

func TestCreateTaskFromSourceIdempotent(t *testing.T) {
	sched, _ := setupTestDB(t)
	ctx := context.Background()

	id1, err := sched.CreateTaskFromSource(ctx, "proj-a", `{"source_ref":"qa:msg-99","title":"验证分差门控延迟","deliverable":"消融实验表"}`)
	if err != nil {
		t.Fatal(err)
	}
	if id1 == "" {
		t.Fatal("expected non-empty task id")
	}

	// Second call with the same source_ref must return the same ID without duplicating tasks or versions.
	versionsBefore, err := sched.ListVersions(ctx, "proj-a")
	if err != nil {
		t.Fatal(err)
	}
	id2, err := sched.CreateTaskFromSource(ctx, "proj-a", `{"source_ref":"qa:msg-99","title":"重复调用不应新建"}`)
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 {
		t.Fatalf("expected identical task ID, got %s vs %s", id1, id2)
	}
	versionsAfter, err := sched.ListVersions(ctx, "proj-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(versionsAfter) != len(versionsBefore) {
		t.Fatalf("idempotent call should not create extra version: %d vs %d", len(versionsAfter), len(versionsBefore))
	}

	// Same source_ref on another project creates an isolated task in proj-b.
	idB, err := sched.CreateTaskFromSource(ctx, "proj-b", `{"source_ref":"qa:msg-99","title":"课题B关联任务"}`)
	if err != nil {
		t.Fatal(err)
	}
	if idB == id1 {
		t.Fatal("expected distinct task IDs across projects")
	}
}

func TestConfigReevaluatesUnselectedCandidateGates(t *testing.T) {
	_, plan := setupTestDB(t)
	ctx := context.Background()

	// Approve hospital dataset -> c3 should unlock from data_pending to ready.
	readyDatasets := []DatasetItem{
		{Name: "公开评测集（中文检索 v1.2）", Status: "ready"},
		{Name: "合作医院私有病历语料", Status: "ready"},
	}
	if _, err := plan.UpdateConfig(ctx, "proj-a", UpdatePlanningConfigInput{Datasets: &readyDatasets}); err != nil {
		t.Fatal(err)
	}
	cands, err := plan.ListCandidates(ctx, "proj-a", "job")
	if err != nil {
		t.Fatal(err)
	}
	var c3 CandidateTopicDTO
	for _, c := range cands {
		if c.ID == "c3" {
			c3 = c
		}
	}
	if c3.GateStatus != "ready" || !c3.Selectable || c3.CompositeScore == nil {
		t.Fatalf("expected c3 unlocked after dataset ready, got %+v", c3)
	}

	// Upgrade GPU to 8xA100 -> c4 should unlock from over_budget to ready.
	gpu := "8×A100 (80GB)"
	if _, err := plan.UpdateConfig(ctx, "proj-a", UpdatePlanningConfigInput{GPUSpec: &gpu}); err != nil {
		t.Fatal(err)
	}
	cands, err = plan.ListCandidates(ctx, "proj-a", "job")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cands {
		if c.ID == "c4" && (c.GateStatus != "ready" || !c.Selectable || c.ScoreFeasibility == nil || *c.ScoreFeasibility <= 1.5) {
			t.Fatalf("expected c4 unlocked with recomputed feasibility, got %+v", c)
		}
	}
}

func TestCreateFromCompareAndLiveModelLog(t *testing.T) {
	_, plan := setupTestDB(t)
	plan.Cfg.Router.Mode = "live"
	plan.Cfg.Router.Tiers = map[string]config.Pair{
		"reasoning": {
			Primary: config.Endpoint{Provider: "openai_compat", Model: "deepseek-reasoner", InputPrice: 4, OutputPrice: 16},
		},
	}
	stub := &stubModelRouter{reply: `{"score_meaning":4.7,"score_innovation":4.6,"reason":"单卡条件下改进明显"}`}
	plan.Model = stub

	cid, err := plan.CreateFromCompare(context.Background(), "proj-a", "低算力自适应候选裁剪重排")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cid, "c-") {
		t.Fatalf("unexpected candidate id: %s", cid)
	}
	if stub.calls != 1 {
		t.Fatalf("expected 1 model call, got %d", stub.calls)
	}
	var logCount int64
	if err := plan.DB.Table("model_call_logs").Where("project_id = ? AND scene = ?", "proj-a", "planning_score").Count(&logCount).Error; err != nil {
		t.Fatal(err)
	}
	if logCount != 1 {
		t.Fatalf("expected 1 model_call_logs row, got %d", logCount)
	}
}

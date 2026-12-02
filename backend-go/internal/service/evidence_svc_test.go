package service

import (
	"context"
	"path/filepath"
	"testing"

	"gorm.io/gorm"
	"researchai/internal/model"
)

func openSeededServiceDB(t *testing.T) *gorm.DB {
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
	return db
}

func TestEvidenceService_VerifyPageAndExcerpt(t *testing.T) {
	db := openSeededServiceDB(t)
	svc := NewEvidenceService(db)
	ctx := context.Background()

	// 插入一篇真实解析 PDF（带 index_version=2）用于验证版本号与换行归一化匹配
	pageCount := 3
	realPaper := model.Paper{
		ID:           "p-real-1",
		ProjectID:    "proj-a",
		Code:         "论文R1",
		Title:        "Real PDF Paper",
		ParseStatus:  "ready",
		PageCount:    &pageCount,
		IndexVersion: 2,
		IsSample:     false,
	}
	if err := db.Create(&realPaper).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.PaperPage{
		ID:        "p-real-1-p2",
		ProjectID: "proj-a",
		PaperID:   "p-real-1",
		PageNo:    2,
		Content:   "We evaluate hybrid\n\tretrieval on   500k passages with 62ms latency.",
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 精确与空白归一化匹配均通过
	ok, err := svc.VerifyPage(ctx, "proj-a", Hit{
		PaperID: "p-real-1",
		PageNo:  2,
		Excerpt: "hybrid retrieval on 500k passages",
		Version: 2,
	})
	if err != nil || !ok {
		t.Fatalf("expected verified=true for normalized excerpt, got ok=%v err=%v", ok, err)
	}

	// 2. index_version 不匹配被拒绝
	ok, err = svc.VerifyPage(ctx, "proj-a", Hit{
		PaperID: "p-real-1",
		PageNo:  2,
		Excerpt: "hybrid retrieval",
		Version: 1,
	})
	if err != nil || ok {
		t.Fatalf("expected index_version mismatch rejected, got ok=%v err=%v", ok, err)
	}

	// 3. 越界页码返回 verified=false, sourceRemoved=false
	verified, removed, err := svc.VerifyPaperExcerpt(ctx, "proj-a", "pA", 99, "")
	if err != nil || verified || removed {
		t.Fatalf("expected out-of-range page verified=false removed=false, got verified=%v removed=%v err=%v", verified, removed, err)
	}

	// 4. 摘录不在页文本内返回 verified=false
	verified, removed, err = svc.VerifyPaperExcerpt(ctx, "proj-a", "pA", 4, "完全不存在的编造数字999ms")
	if err != nil || verified || removed {
		t.Fatalf("expected mismatched excerpt verified=false, got verified=%v removed=%v err=%v", verified, removed, err)
	}

	// 5. 跨课题访问 proj-b 的论文 pM1 必须拒绝
	verified, _, err = svc.VerifyPaperExcerpt(ctx, "proj-a", "pM1", 5, "")
	if err != nil || verified {
		t.Fatalf("expected cross-project paper rejected, got verified=%v err=%v", verified, err)
	}

	// 6. 已删除文献返回 sourceRemoved=true
	if err := db.Model(&model.Paper{}).Where("project_id=? AND id=?", "proj-a", "pD").Update("parse_status", "deleted").Error; err != nil {
		t.Fatal(err)
	}
	verified, removed, err = svc.VerifyPaperExcerpt(ctx, "proj-a", "pD", 1, "")
	if err != nil || verified || !removed {
		t.Fatalf("expected deleted paper verified=false removed=true, got verified=%v removed=%v err=%v", verified, removed, err)
	}
}

func TestEvidenceService_VerifyExperimentNoteAndAnchors(t *testing.T) {
	db := openSeededServiceDB(t)
	svc := NewEvidenceService(db)
	ctx := context.Background()

	// 实验按 ID 和按 expCode+versionTag 核验
	ok, err := svc.VerifyExperiment(ctx, "proj-a", "exp-e02-v21", "v2.1")
	if err != nil || !ok {
		t.Fatalf("expected exp-e02-v21 verified, got ok=%v err=%v", ok, err)
	}
	ok, err = svc.VerifyExperiment(ctx, "proj-a", "E02", "v2.1")
	if err != nil || !ok {
		t.Fatalf("expected E02 v2.1 verified, got ok=%v err=%v", ok, err)
	}
	// 跨课题实验拒绝
	ok, err = svc.VerifyExperiment(ctx, "proj-a", "exp-m01-v04", "v0.4")
	if err != nil || ok {
		t.Fatalf("expected cross-project experiment rejected, got ok=%v err=%v", ok, err)
	}

	// 指标组核验
	ok, err = svc.VerifyExperimentMetric(ctx, "proj-a", "exp-e02-v21", "轻量查询重写＋缩至15条（本课题）")
	if err != nil || !ok {
		t.Fatalf("expected metric verified, got ok=%v err=%v", ok, err)
	}

	// 笔记核验与跨课题隔离
	ok, err = svc.VerifyNote(ctx, "proj-a", "n-exp-1")
	if err != nil || !ok {
		t.Fatalf("expected note verified, got ok=%v err=%v", ok, err)
	}
	ok, err = svc.VerifyNote(ctx, "proj-a", "nm1")
	if err != nil || ok {
		t.Fatalf("expected cross-project note rejected, got ok=%v err=%v", ok, err)
	}

	// 将 pC 标记为已删，测试混合锚点核验（含转义锚点、重复去重、越界页码、跨课题、已删文献）
	if err := db.Model(&model.Paper{}).Where("project_id=? AND id=?", "proj-a", "pC").Update("parse_status", "deleted").Error; err != nil {
		t.Fatal(err)
	}
	text := `忽略转义 \[[paper:pA:4|转义不应解析]]；有效文献 [[paper:pA:4|论文A p.4]] 与重复 [[paper:pA:4|重复]]，` +
		`越界 [[paper:pA:99|论文A p.99]]，已删 [[paper:pC:1|论文C p.1]]，跨课题 [[paper:pM1:5|论文M1 p.5]]，` +
		`有效实验 [[exp:exp-e02-v21:v2.1|实验 E02 v2.1]]，跨课题实验 [[exp:exp-m01-v04:v0.4|实验 M01]]，` +
		`有效笔记 [[note:n-exp-1|实验笔记]]。`

	refs, err := svc.VerifyAnchors(ctx, "proj-a", text)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 7 {
		t.Fatalf("expected 7 deduplicated anchors, got %d: %+v", len(refs), refs)
	}
	// pA:4 -> verified=true
	if !refs[0].Verified || refs[0].SourceRemoved || refs[0].PageNo != 4 || refs[0].Excerpt == "" {
		t.Fatalf("unexpected ref[0] pA:4: %+v", refs[0])
	}
	// pA:99 -> verified=false, sourceRemoved=false
	if refs[1].Verified || refs[1].SourceRemoved || refs[1].PageNo != 99 {
		t.Fatalf("unexpected ref[1] pA:99: %+v", refs[1])
	}
	// pC:1 -> verified=false, sourceRemoved=true
	if refs[2].Verified || !refs[2].SourceRemoved || refs[2].Excerpt != "来源已移除" {
		t.Fatalf("unexpected ref[2] pC:1: %+v", refs[2])
	}
	// pM1:5 -> verified=false
	if refs[3].Verified {
		t.Fatalf("expected cross-project ref[3] verified=false: %+v", refs[3])
	}
	// exp-e02-v21 -> verified=true
	if refs[4].Kind != "experiment" || !refs[4].Verified || refs[4].VersionTag != "v2.1" {
		t.Fatalf("unexpected ref[4] exp-e02-v21: %+v", refs[4])
	}
	// exp-m01-v04 -> verified=false
	if refs[5].Kind != "experiment" || refs[5].Verified {
		t.Fatalf("expected cross-project exp ref[5] verified=false: %+v", refs[5])
	}
	// n-exp-1 -> verified=true
	if refs[6].Kind != "note" || !refs[6].Verified || refs[6].Excerpt == "" {
		t.Fatalf("unexpected ref[6] n-exp-1: %+v", refs[6])
	}
}

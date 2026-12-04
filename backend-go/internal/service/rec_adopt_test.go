package service

import (
	"context"
	"errors"
	"path/filepath"
	"researchai/internal/model"
	"sync/atomic"
	"testing"
)

type blockingPaperCreator struct {
	entered chan struct{}
	release chan struct{}
	fail    atomic.Bool
	calls   atomic.Int32
}

func (b *blockingPaperCreator) CreatePlaceholder(_ context.Context, _ string, _ model.Recommendation) (string, error) {
	n := b.calls.Add(1)
	if n == 1 {
		close(b.entered)
		<-b.release
	}
	if b.fail.Load() {
		return "", errors.New("simulated downstream literature failure")
	}
	return "p-created-ok", nil
}

func TestRecommendationService_AdoptConcurrentDownstreamFailureNeverReportsCompleted(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rec_adopt_race.db")
	db, err := model.Open("sqlite", dbPath, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, e := db.DB(); e == nil {
			_ = sqlDB.Close()
		}
	})
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := model.Seed(db, "demo"); err != nil {
		t.Fatal(err)
	}

	stub := &blockingPaperCreator{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	stub.fail.Store(true)

	svc := RecommendationService{
		DB:        db,
		Papers:    stub,
		AdoptGate: NewAdoptGate(),
	}

	type adoptResult struct {
		view RecommendationView
		err  error
	}
	req1Ch := make(chan adoptResult, 1)
	go func() {
		v, e := svc.Adopt(context.Background(), "proj-a", "r1", "literature")
		req1Ch <- adoptResult{view: v, err: e}
	}()

	// Pause until request 1 is actively running downstream creation.
	<-stub.entered

	// Verify DB has NOT prematurely flipped adopted=TRUE while request 1 is in progress.
	var persisted model.Recommendation
	if err := db.Table("recommendations").Where("project_id=? AND id=?", "proj-a", "r1").Take(&persisted).Error; err != nil {
		t.Fatal(err)
	}
	if persisted.Adopted {
		t.Fatalf("expected DB adopted=FALSE while downstream is still running")
	}

	// Request 2 arrives concurrently while request 1 is paused in downstream.
	v2, err2 := svc.Adopt(context.Background(), "proj-a", "r1", "literature")
	if !errors.Is(err2, ErrAdoptInProgress) {
		t.Fatalf("expected concurrent request 2 to receive ErrAdoptInProgress, got view=%+v err=%v", v2, err2)
	}
	if v2.Adopted {
		t.Fatalf("request 2 must never report adopted=true while request 1 is still processing")
	}

	// Concurrent Delete on the same in-flight item must also receive ErrAdoptInProgress.
	if errDel := svc.Delete(context.Background(), "proj-a", "r1"); !errors.Is(errDel, ErrAdoptInProgress) {
		t.Fatalf("expected concurrent Delete while Adopt is in progress to fail with ErrAdoptInProgress, got %v", errDel)
	}

	// Release request 1 with simulated downstream failure.
	close(stub.release)
	res1 := <-req1Ch
	if res1.err == nil {
		t.Fatalf("expected request 1 to fail on downstream error, got view=%+v", res1.view)
	}
	if res1.view.Adopted {
		t.Fatalf("request 1 must not report adopted=true on downstream failure")
	}

	// Confirm DB remains adopted=FALSE after failure.
	if err := db.Table("recommendations").Where("project_id=? AND id=?", "proj-a", "r1").Take(&persisted).Error; err != nil {
		t.Fatal(err)
	}
	if persisted.Adopted {
		t.Fatalf("expected DB adopted=FALSE after failed adoption")
	}

	// Retry once downstream recovers -> succeeds and subsequent repeat call is idempotent without re-running downstream.
	stub.fail.Store(false)
	v3, err3 := svc.Adopt(context.Background(), "proj-a", "r1", "literature")
	if err3 != nil || !v3.Adopted {
		t.Fatalf("expected retry after recovery to succeed, got view=%+v err=%v", v3, err3)
	}
	callsAfterSuccess := stub.calls.Load()

	v4, err4 := svc.Adopt(context.Background(), "proj-a", "r1", "literature")
	if err4 != nil || !v4.Adopted {
		t.Fatalf("expected idempotent repeat after completion to succeed, got view=%+v err=%v", v4, err4)
	}
	if stub.calls.Load() != callsAfterSuccess {
		t.Fatalf("expected completed recommendation not to invoke downstream again (calls %d -> %d)", callsAfterSuccess, stub.calls.Load())
	}
}

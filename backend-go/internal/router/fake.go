package router

import (
	"context"
	"researchai/internal/service"
	"sync"
)

// FakeBehavior configures deterministic behaviors for Member 2/4 integration and unit testing.
type FakeBehavior struct {
	Chunks                []string
	Usage                 *service.Usage
	FailPrimaryBeforeBody bool
	FailPrimaryAfterBody  bool
	FailBackup            bool
	BackupChunks          []string
	BackupUsage           *service.Usage
}

// FakeRouter is the Day 2 ModelRouter test double shared with Member 2 and Member 4.
type FakeRouter struct {
	mu        sync.Mutex
	Behavior  FakeBehavior
	Calls     []FakeCall
}

type FakeCall struct {
	Tier   string
	Side   string
	Prompt string
}

func NewFakeRouter(b FakeBehavior) *FakeRouter {
	return &FakeRouter{Behavior: b}
}

func (f *FakeRouter) CallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.Calls)
}

func (f *FakeRouter) SnapshotCalls() []FakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]FakeCall, len(f.Calls))
	copy(out, f.Calls)
	return out
}

func (f *FakeRouter) Stream(ctx context.Context, tier, side, prompt string, delta func(string) error) (*service.Usage, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	f.mu.Lock()
	f.Calls = append(f.Calls, FakeCall{Tier: tier, Side: side, Prompt: prompt})
	b := f.Behavior
	f.mu.Unlock()

	if side == "primary" {
		if b.FailPrimaryBeforeBody {
			return nil, ErrTemporary
		}
		if b.FailPrimaryAfterBody {
			chunks := b.Chunks
			if len(chunks) == 0 {
				chunks = []string{"partial"}
			}
			if err := delta(chunks[0]); err != nil {
				return nil, err
			}
			return nil, ErrTemporary
		}
		chunks := b.Chunks
		if len(chunks) == 0 {
			chunks = []string{"【替身模型输出】", "基于当前课题证据整理完成。"}
		}
		for _, c := range chunks {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err := delta(c); err != nil {
				return nil, err
			}
		}
		return b.Usage, nil
	}

	// backup side
	if b.FailBackup {
		return nil, ErrTemporary
	}
	chunks := b.BackupChunks
	if len(chunks) == 0 {
		chunks = []string{"【备用通道输出】已通过同级备用模型完成分析。"}
	}
	for _, c := range chunks {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err := delta(c); err != nil {
			return nil, err
		}
	}
	return b.BackupUsage, nil
}

func (f *FakeRouter) Complete(ctx context.Context, tier, side, _, prompt string) (string, *service.Usage, error) {
	out := ""
	usage, err := f.Stream(ctx, tier, side, prompt, func(s string) error {
		out += s
		return nil
	})
	return out, usage, err
}

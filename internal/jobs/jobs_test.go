package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

func TestQueueRetries(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		failTimes  int32
		permanent  bool
		wantCalls  int32
		wantFinal  bool
		wantFailed int
	}{
		{"succeeds first time", 0, false, 1, false, 0},
		{"succeeds after retry", 2, false, 3, false, 0},
		{"exhausts attempts", 10, false, 3, true, 1},
		{"permanent error", 10, true, 1, true, 1},
	}
	failedSoFar := 0
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), 2)
			q.poll = 10 * time.Millisecond
			q.SetBackoff(func(int) time.Duration { return 0 })

			var calls atomic.Int32
			done := make(chan struct{})
			var once sync.Once
			var final atomic.Bool
			q.Register("t", func(ctx context.Context, j *store.Job) error {
				n := calls.Add(1)
				if n <= tc.failTimes {
					if tc.permanent {
						return Permanent(errors.New("nope"))
					}
					return errors.New("boom")
				}
				once.Do(func() { close(done) })
				return nil
			})
			q.OnFailure(func(ctx context.Context, j *store.Job, err error, isFinal bool) {
				if isFinal {
					final.Store(true)
					once.Do(func() { close(done) })
				}
			})
			runCtx, cancel := context.WithCancel(ctx)
			stopped := make(chan struct{})
			go func() { q.Run(runCtx); close(stopped) }()
			if _, err := q.Enqueue(ctx, "t", nil, map[string]int{"n": 1}); err != nil {
				t.Fatal(err)
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("timed out")
			}
			cancel()
			<-stopped

			if got := calls.Load(); got != tc.wantCalls {
				t.Fatalf("calls = %d, want %d", got, tc.wantCalls)
			}
			if final.Load() != tc.wantFinal {
				t.Fatalf("final = %v", final.Load())
			}
			failedSoFar += tc.wantFailed
			qc, _ := st.QueueCounts(ctx)
			if qc.Failed != failedSoFar || qc.Pending != 0 || qc.Running != 0 {
				t.Fatalf("queue counts = %+v", qc)
			}
		})
	}
}

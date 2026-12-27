package journal

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDrainBatchReschedulesOnlyAfterFullProgress(t *testing.T) {
	failure := errors.New("transaction failed")
	for _, tc := range []struct {
		name    string
		pending int
		fail    error
		calls   int
		delay   time.Duration
	}{
		{"idle", 0, nil, 1, time.Second},
		{"last empty", 63, nil, 64, time.Second},
		{"full", 64, nil, 64, 0},
		{"backlog", 65, nil, 64, 0},
		{"commit failed", 63, failure, 64, time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			delay, err := drainBatch(t.Context(), func(context.Context) (bool, error) {
				calls++
				if calls <= tc.pending {
					return true, nil
				}
				// A claimed receipt can still fail to commit.
				return tc.fail != nil, tc.fail
			})
			if calls != tc.calls || delay != tc.delay || !errors.Is(err, tc.fail) {
				t.Fatalf("calls=%d delay=%s err=%v", calls, delay, err)
			}
		})
	}
}

func TestDrainBatchObservesCancellationBetweenReceipts(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	_, err := drainBatch(ctx, func(context.Context) (bool, error) {
		calls++
		cancel()
		return true, nil
	})
	if calls != 1 || err != nil {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

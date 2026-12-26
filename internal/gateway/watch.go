package gateway

import (
	"context"
	"slices"
	"sync"
	"time"
)

// flights tracks only cancellation handles, never request content. Durable
// cancellation is authoritative, including when another replica receives it.
type flights struct {
	mu       sync.Mutex
	requests map[string]context.CancelFunc
}

func (f *flights) track(id string, cancel context.CancelFunc) func() {
	f.mu.Lock()
	if f.requests == nil {
		f.requests = make(map[string]context.CancelFunc)
	}
	f.requests[id] = cancel
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		delete(f.requests, id)
		f.mu.Unlock()
	}
}

func (f *flights) ids() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := make([]string, 0, len(f.requests))
	for id := range f.requests {
		ids = append(ids, id)
	}
	return ids
}

func (f *flights) stop(ids []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, cancel := range f.requests {
		if slices.Contains(ids, id) {
			cancel()
		}
	}
}

func (h *Handler) watch(ctx context.Context) {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			ids := h.active.ids()
			if len(ids) == 0 {
				continue
			}
			check, cancel := context.WithTimeout(ctx, time.Second)
			revoked, err := h.store.Revoked(check, ids)
			cancel()
			if err != nil {
				revoked = ids
			}
			h.active.stop(revoked)
		}
	}
}

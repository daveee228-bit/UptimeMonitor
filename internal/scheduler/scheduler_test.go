package scheduler

import (
	"context"
	"sync"
	"testing"
	"time"

	"uptime-monitor/internal/domain"
	"uptime-monitor/internal/worker"
)

func TestDue(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

	never := domain.Site{IntervalSeconds: 60}
	if !Due(never, now) {
		t.Fatal("never checked site must be due")
	}

	checked := now.Add(-30 * time.Second)
	fresh := domain.Site{IntervalSeconds: 60, LastCheckedAt: &checked}
	if Due(fresh, now) {
		t.Fatal("site checked 30s ago with 60s interval must not be due")
	}

	old := now.Add(-60 * time.Second)
	stale := domain.Site{IntervalSeconds: 60, LastCheckedAt: &old}
	if !Due(stale, now) {
		t.Fatal("site checked 60s ago with 60s interval must be due")
	}
}

type fakeLister struct {
	sites []domain.Site
}

func (f fakeLister) ListSites(ctx context.Context) ([]domain.Site, error) {
	return f.sites, nil
}

func TestEnqueueRespectsIntervalAndInFlight(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	recent := now.Add(-10 * time.Second)

	var mu sync.Mutex
	var submitted []int64

	s := New(fakeLister{sites: []domain.Site{
		{ID: 1, IntervalSeconds: 60},
		{ID: 2, IntervalSeconds: 60, LastCheckedAt: &recent},
	}}, func(job worker.Job) bool {
		mu.Lock()
		submitted = append(submitted, job.SiteID)
		mu.Unlock()
		return true
	}, time.Hour)
	s.now = func() time.Time { return now }

	s.enqueueDue(context.Background())
	s.enqueueDue(context.Background()) // второй тик: site 1 уже in-flight

	mu.Lock()
	if len(submitted) != 1 || submitted[0] != 1 {
		mu.Unlock()
		t.Fatalf("submitted = %v, want [1]", submitted)
	}
	mu.Unlock()

	s.MarkDone(1)
	s.enqueueDue(context.Background())

	mu.Lock()
	defer mu.Unlock()
	if len(submitted) != 2 {
		t.Fatalf("after MarkDone submitted = %v, want two jobs", submitted)
	}
}

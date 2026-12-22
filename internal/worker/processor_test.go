package worker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"uptime-monitor/internal/checker"
	"uptime-monitor/internal/domain"
	"uptime-monitor/internal/store"
)

type memStore struct {
	mu     sync.Mutex
	site   domain.Site
	checks []domain.CheckResult
}

func (m *memStore) GetSite(ctx context.Context, id int64) (*domain.Site, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.site.ID != id {
		return nil, store.ErrNotFound
	}
	cp := m.site
	return &cp, nil
}

func (m *memStore) InsertCheck(ctx context.Context, siteID int64, statusCode *int, latencyMs int64, success bool, checkErr *string) (*domain.CheckResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := domain.CheckResult{
		ID:         int64(len(m.checks) + 1),
		SiteID:     siteID,
		StatusCode: statusCode,
		LatencyMs:  latencyMs,
		Success:    success,
		Error:      checkErr,
		CheckedAt:  time.Now().UTC(),
	}
	m.checks = append(m.checks, c)
	return &c, nil
}

func (m *memStore) UpdateSiteStatus(ctx context.Context, siteID int64, status domain.Status, lastCheckedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.site.CurrentStatus = status
	t := lastCheckedAt
	m.site.LastCheckedAt = &t
	return nil
}

type captureAlerter struct {
	mu     sync.Mutex
	events []domain.AlertEvent
}

func (c *captureAlerter) Notify(ctx context.Context, event domain.AlertEvent) error {
	c.mu.Lock()
	c.events = append(c.events, event)
	c.mu.Unlock()
	return nil
}

func TestProcessorUpdatesStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	st := &memStore{site: domain.Site{ID: 7, URL: srv.URL, IntervalSeconds: 60, CurrentStatus: domain.StatusUnknown}}
	done := make(chan int64, 1)
	p := &CheckProcessor{
		Store:   st,
		Checker: checker.New(2 * time.Second),
		OnDone:  func(id int64) { done <- id },
	}

	p.Process(context.Background(), Job{SiteID: 7})

	select {
	case id := <-done:
		if id != 7 {
			t.Fatalf("OnDone id = %d", id)
		}
	default:
		t.Fatal("OnDone not called")
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	if st.site.CurrentStatus != domain.StatusUp {
		t.Fatalf("status = %s, want up", st.site.CurrentStatus)
	}
	if len(st.checks) != 1 || !st.checks[0].Success {
		t.Fatalf("checks = %+v", st.checks)
	}
}

type memCache struct {
	mu            sync.Mutex
	invalidations int
}

func (c *memCache) GetSites(ctx context.Context) ([]domain.Site, bool, error) {
	return nil, false, nil
}
func (c *memCache) SetSites(ctx context.Context, sites []domain.Site) error { return nil }
func (c *memCache) InvalidateSites(ctx context.Context) error {
	c.mu.Lock()
	c.invalidations++
	c.mu.Unlock()
	return nil
}
func (c *memCache) Ping(ctx context.Context) error { return nil }
func (c *memCache) Close() error                   { return nil }

func TestProcessorInvalidatesCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	st := &memStore{site: domain.Site{ID: 3, URL: srv.URL, IntervalSeconds: 60, CurrentStatus: domain.StatusUnknown}}
	c := &memCache{}
	p := &CheckProcessor{
		Store:   st,
		Checker: checker.New(2 * time.Second),
		Cache:   c,
	}
	p.Process(context.Background(), Job{SiteID: 3})

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.invalidations != 1 {
		t.Fatalf("invalidations = %d, want 1", c.invalidations)
	}
}

func TestProcessorAlertsOnTransition(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	st := &memStore{site: domain.Site{ID: 1, URL: srv.URL, IntervalSeconds: 60, CurrentStatus: domain.StatusUp}}
	al := &captureAlerter{}
	p := &CheckProcessor{
		Store:   st,
		Checker: checker.New(2 * time.Second),
		Alerter: al,
	}

	p.Process(context.Background(), Job{SiteID: 1})
	p.Process(context.Background(), Job{SiteID: 1}) // второй DOWN — без алерта

	al.mu.Lock()
	defer al.mu.Unlock()
	if len(al.events) != 1 {
		t.Fatalf("alerts = %d, want 1", len(al.events))
	}
	if al.events[0].From != domain.StatusUp || al.events[0].To != domain.StatusDown {
		t.Fatalf("event = %+v", al.events[0])
	}
}

func TestPoolProcessesJobs(t *testing.T) {
	var mu sync.Mutex
	seen := map[int64]int{}
	proc := processorFunc(func(ctx context.Context, job Job) {
		mu.Lock()
		seen[job.SiteID]++
		mu.Unlock()
	})

	pool := New(2, 8, proc)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool.Start(ctx)

	for i := int64(1); i <= 5; i++ {
		if !pool.TrySubmit(Job{SiteID: i}) {
			t.Fatalf("submit %d failed", i)
		}
	}
	pool.Stop()

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 5 {
		t.Fatalf("seen = %v, want 5 jobs", seen)
	}
}

type processorFunc func(ctx context.Context, job Job)

func (f processorFunc) Process(ctx context.Context, job Job) { f(ctx, job) }

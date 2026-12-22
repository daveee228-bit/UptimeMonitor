package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"uptime-monitor/internal/domain"
	"uptime-monitor/internal/store"

	_ "uptime-monitor/docs"
)

type memStore struct {
	mu        sync.Mutex
	nextID    int64
	sites     map[int64]domain.Site
	checks    map[int64][]domain.CheckResult
	pingOK    bool
	listCalls int
}

func newMemStore() *memStore {
	return &memStore{
		nextID: 1,
		sites:  make(map[int64]domain.Site),
		checks: make(map[int64][]domain.CheckResult),
		pingOK: true,
	}
}

func (m *memStore) CreateSite(ctx context.Context, url string, intervalSeconds int) (*domain.Site, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	site := domain.Site{
		ID:              m.nextID,
		URL:             url,
		IntervalSeconds: intervalSeconds,
		CurrentStatus:   domain.StatusUnknown,
		CreatedAt:       time.Now().UTC(),
	}
	m.nextID++
	m.sites[site.ID] = site
	return &site, nil
}

func (m *memStore) ListSites(ctx context.Context) ([]domain.Site, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listCalls++
	out := make([]domain.Site, 0, len(m.sites))
	for _, s := range m.sites {
		out = append(out, s)
	}
	return out, nil
}

func (m *memStore) GetSite(ctx context.Context, id int64) (*domain.Site, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sites[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	return &s, nil
}

func (m *memStore) DeleteSite(ctx context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sites[id]; !ok {
		return store.ErrNotFound
	}
	delete(m.sites, id)
	delete(m.checks, id)
	return nil
}

func (m *memStore) ListChecks(ctx context.Context, siteID int64, limit int) ([]domain.CheckResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := m.checks[siteID]
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	out := make([]domain.CheckResult, len(all))
	copy(out, all)
	return out, nil
}

func (m *memStore) Ping(ctx context.Context) error {
	if !m.pingOK {
		return context.DeadlineExceeded
	}
	return nil
}

func TestCreateListDeleteAndChecks(t *testing.T) {
	st := newMemStore()
	srv := httptest.NewServer(New(st).Handler())
	defer srv.Close()

	body := `{"url":"https://example.com","interval_seconds":30}`
	res, err := http.Post(srv.URL+"/api/sites", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d", res.StatusCode)
	}
	var created domain.Site
	if err := json.NewDecoder(res.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 || created.CurrentStatus != domain.StatusUnknown {
		t.Fatalf("created = %+v", created)
	}

	res, err = http.Get(srv.URL + "/api/sites")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var sites []domain.Site
	if err := json.NewDecoder(res.Body).Decode(&sites); err != nil {
		t.Fatal(err)
	}
	if len(sites) != 1 {
		t.Fatalf("sites = %d", len(sites))
	}

	st.mu.Lock()
	st.checks[created.ID] = []domain.CheckResult{{ID: 1, SiteID: created.ID, Success: true, LatencyMs: 12}}
	st.mu.Unlock()

	res, err = http.Get(srv.URL + "/api/sites/1/checks")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("checks status = %d", res.StatusCode)
	}
	var checks []domain.CheckResult
	if err := json.NewDecoder(res.Body).Decode(&checks); err != nil {
		t.Fatal(err)
	}
	if len(checks) != 1 {
		t.Fatalf("checks = %d", len(checks))
	}

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/sites/1", nil)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status = %d", res.StatusCode)
	}
}

func TestCreateSiteValidation(t *testing.T) {
	srv := httptest.NewServer(New(newMemStore()).Handler())
	defer srv.Close()

	res, err := http.Post(srv.URL+"/api/sites", "application/json", bytes.NewBufferString(`{"url":"ftp://x","interval_seconds":10}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", res.StatusCode)
	}
}

func TestMissingSite(t *testing.T) {
	srv := httptest.NewServer(New(newMemStore()).Handler())
	defer srv.Close()

	res, err := http.Get(srv.URL + "/api/sites/99/checks")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", res.StatusCode)
	}
}

func TestHealthz(t *testing.T) {
	st := newMemStore()
	srv := httptest.NewServer(New(st).Handler())
	defer srv.Close()

	res, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("healthz = %d", res.StatusCode)
	}

	st.pingOK = false
	res, err = http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("unhealthy = %d", res.StatusCode)
	}
}

func TestDashboard(t *testing.T) {
	srv := httptest.NewServer(New(newMemStore()).Handler())
	defer srv.Close()

	res, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("dashboard status = %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); ct == "" || ct[:9] != "text/html" {
		t.Fatalf("content-type = %q", ct)
	}

	css, err := http.Get(srv.URL + "/static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	defer css.Body.Close()
	if css.StatusCode != http.StatusOK {
		t.Fatalf("css status = %d", css.StatusCode)
	}
}

type memCache struct {
	mu     sync.Mutex
	sites  []domain.Site
	hit    bool
	pingOK bool
}

func (c *memCache) GetSites(ctx context.Context) ([]domain.Site, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.hit {
		return nil, false, nil
	}
	out := make([]domain.Site, len(c.sites))
	copy(out, c.sites)
	return out, true, nil
}

func (c *memCache) SetSites(ctx context.Context, sites []domain.Site) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sites = append([]domain.Site(nil), sites...)
	c.hit = true
	return nil
}

func (c *memCache) InvalidateSites(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sites = nil
	c.hit = false
	return nil
}

func (c *memCache) Ping(ctx context.Context) error {
	if !c.pingOK {
		return context.DeadlineExceeded
	}
	return nil
}

func (c *memCache) Close() error { return nil }

func TestListSitesUsesCache(t *testing.T) {
	st := newMemStore()
	if _, err := st.CreateSite(context.Background(), "https://db.example", 30); err != nil {
		t.Fatal(err)
	}
	st.listCalls = 0

	c := &memCache{
		hit:    true,
		pingOK: true,
		sites:  []domain.Site{{ID: 99, URL: "https://cached.example", CurrentStatus: domain.StatusUp}},
	}
	srv := httptest.NewServer(NewWithCache(st, c).Handler())
	defer srv.Close()

	res, err := http.Get(srv.URL + "/api/sites")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var sites []domain.Site
	if err := json.NewDecoder(res.Body).Decode(&sites); err != nil {
		t.Fatal(err)
	}
	if len(sites) != 1 || sites[0].ID != 99 {
		t.Fatalf("sites = %+v, want cached snapshot", sites)
	}
	st.mu.Lock()
	calls := st.listCalls
	st.mu.Unlock()
	if calls != 0 {
		t.Fatalf("listCalls = %d, want cache hit without DB", calls)
	}

	if err := c.InvalidateSites(context.Background()); err != nil {
		t.Fatal(err)
	}
	res, err = http.Get(srv.URL + "/api/sites")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(&sites); err != nil {
		t.Fatal(err)
	}
	if len(sites) != 1 || sites[0].URL != "https://db.example" {
		t.Fatalf("after miss sites = %+v", sites)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.listCalls != 1 {
		t.Fatalf("listCalls = %d, want 1 after cache miss", st.listCalls)
	}
}

func TestCreateSiteInvalidatesCache(t *testing.T) {
	c := &memCache{hit: true, pingOK: true, sites: []domain.Site{{ID: 1}}}
	srv := httptest.NewServer(NewWithCache(newMemStore(), c).Handler())
	defer srv.Close()

	res, err := http.Post(srv.URL+"/api/sites", "application/json", bytes.NewBufferString(`{"url":"https://example.com","interval_seconds":30}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d", res.StatusCode)
	}
	if _, hit, _ := c.GetSites(context.Background()); hit {
		t.Fatal("cache still hit after create")
	}
}

func TestHealthzCacheDown(t *testing.T) {
	c := &memCache{pingOK: false}
	srv := httptest.NewServer(NewWithCache(newMemStore(), c).Handler())
	defer srv.Close()

	res, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("healthz = %d, want 503", res.StatusCode)
	}
}

func TestSwaggerUIAndSpec(t *testing.T) {
	srv := httptest.NewServer(New(newMemStore()).Handler())
	defer srv.Close()

	ui, err := http.Get(srv.URL + "/swagger/index.html")
	if err != nil {
		t.Fatal(err)
	}
	defer ui.Body.Close()
	if ui.StatusCode != http.StatusOK {
		t.Fatalf("swagger ui = %d", ui.StatusCode)
	}

	spec, err := http.Get(srv.URL + "/swagger/doc.json")
	if err != nil {
		t.Fatal(err)
	}
	defer spec.Body.Close()
	if spec.StatusCode != http.StatusOK {
		t.Fatalf("swagger spec = %d", spec.StatusCode)
	}
	var doc map[string]any
	if err := json.NewDecoder(spec.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	paths, _ := doc["paths"].(map[string]any)
	if _, ok := paths["/api/sites"]; !ok {
		t.Fatalf("spec paths = %v, want /api/sites", paths)
	}
}

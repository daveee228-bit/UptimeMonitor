package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"uptime-monitor/internal/cache"
	"uptime-monitor/internal/domain"
	"uptime-monitor/internal/store"
	"uptime-monitor/internal/web"

	httpSwagger "github.com/swaggo/http-swagger/v2"
)

const defaultChecksLimit = 100

// SiteStore — операции, которые нужны REST API.
type SiteStore interface {
	CreateSite(ctx context.Context, url string, intervalSeconds int) (*domain.Site, error)
	ListSites(ctx context.Context) ([]domain.Site, error)
	GetSite(ctx context.Context, id int64) (*domain.Site, error)
	DeleteSite(ctx context.Context, id int64) error
	ListChecks(ctx context.Context, siteID int64, limit int) ([]domain.CheckResult, error)
	Ping(ctx context.Context) error
}

// ErrorResponse — тело ошибки REST API.
type ErrorResponse struct {
	Error string `json:"error" example:"site not found"`
}

// HealthResponse — ответ /healthz.
type HealthResponse struct {
	Status string `json:"status" example:"ok"`
}

// Server — HTTP handlers на stdlib ServeMux.
type Server struct {
	store SiteStore
	cache cache.SiteList
}

func New(st SiteStore) *Server {
	return NewWithCache(st, nil)
}

// NewWithCache подключает Redis-кэш списка сайтов. cache == nil отключает кэш.
func NewWithCache(st SiteStore, c cache.SiteList) *Server {
	return &Server{store: st, cache: c}
}

// Handler регистрирует маршруты MVP, OpenAPI JSON и Swagger UI.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("POST /api/sites", s.createSite)
	mux.HandleFunc("GET /api/sites", s.listSites)
	mux.HandleFunc("GET /api/sites/{id}/checks", s.listChecks)
	mux.HandleFunc("DELETE /api/sites/{id}", s.deleteSite)
	mux.HandleFunc("GET /swagger", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/swagger/index.html", http.StatusFound)
	})
	mux.Handle("/swagger/", httpSwagger.Handler(
		httpSwagger.URL("/swagger/doc.json"),
	))
	mux.Handle("/", web.Handler())
	return mux
}

// healthz проверяет Postgres и Redis.
//
//	@Summary		Health check
//	@Description	200, если доступны база и кэш
//	@Tags			system
//	@Produce		json
//	@Success		200	{object}	HealthResponse
//	@Failure		503	{object}	ErrorResponse
//	@Router			/healthz [get]
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	if s.cache != nil {
		if err := s.cache.Ping(ctx); err != nil {
			writeError(w, http.StatusServiceUnavailable, "cache unavailable")
			return
		}
	}
	writeJSON(w, http.StatusOK, HealthResponse{Status: "ok"})
}

// CreateSiteRequest — тело POST /api/sites.
type CreateSiteRequest struct {
	URL             string `json:"url" example:"https://example.com"`
	IntervalSeconds int    `json:"interval_seconds" example:"30"`
}

// createSite добавляет сайт в мониторинг.
//
//	@Summary		Create site
//	@Description	Добавляет URL и интервал проверки. Статус сразу unknown.
//	@Tags			sites
//	@Accept			json
//	@Produce		json
//	@Param			body	body		CreateSiteRequest	true	"URL и интервал"
//	@Success		201		{object}	domain.Site
//	@Failure		400		{object}	ErrorResponse
//	@Failure		500		{object}	ErrorResponse
//	@Router			/api/sites [post]
func (s *Server) createSite(w http.ResponseWriter, r *http.Request) {
	var req CreateSiteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	if err := domain.ValidateURL(req.URL); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.IntervalSeconds <= 0 {
		writeError(w, http.StatusBadRequest, "interval_seconds must be > 0")
		return
	}

	site, err := s.store.CreateSite(r.Context(), req.URL, req.IntervalSeconds)
	if err != nil {
		log.Printf("api: create site: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.invalidateSites(r.Context())
	writeJSON(w, http.StatusCreated, site)
}

// listSites возвращает сайты и последние статусы.
//
//	@Summary		List sites
//	@Description	Текущие статусы. При живом снимке ответ берётся из Redis.
//	@Tags			sites
//	@Produce		json
//	@Success		200	{array}		domain.Site
//	@Failure		500	{object}	ErrorResponse
//	@Router			/api/sites [get]
func (s *Server) listSites(w http.ResponseWriter, r *http.Request) {
	if sites, ok := s.cachedSites(r.Context()); ok {
		writeJSON(w, http.StatusOK, sites)
		return
	}

	sites, err := s.store.ListSites(r.Context())
	if err != nil {
		log.Printf("api: list sites: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if sites == nil {
		sites = []domain.Site{}
	}
	s.storeSites(r.Context(), sites)
	writeJSON(w, http.StatusOK, sites)
}

// listChecks возвращает историю проверок сайта.
//
//	@Summary		List site checks
//	@Tags			sites
//	@Produce		json
//	@Param			id		path		int	true	"Site ID"
//	@Param			limit	query		int	false	"Max rows, default 100"
//	@Success		200		{array}		domain.CheckResult
//	@Failure		400		{object}	ErrorResponse
//	@Failure		404		{object}	ErrorResponse
//	@Failure		500		{object}	ErrorResponse
//	@Router			/api/sites/{id}/checks [get]
func (s *Server) listChecks(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	if _, err := s.store.GetSite(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "site not found")
			return
		}
		log.Printf("api: get site: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	limit := defaultChecksLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		limit = n
	}

	checks, err := s.store.ListChecks(r.Context(), id, limit)
	if err != nil {
		log.Printf("api: list checks: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if checks == nil {
		checks = []domain.CheckResult{}
	}
	writeJSON(w, http.StatusOK, checks)
}

// deleteSite удаляет сайт и историю проверок.
//
//	@Summary		Delete site
//	@Tags			sites
//	@Param			id	path	int	true	"Site ID"
//	@Success		204	"No Content"
//	@Failure		400	{object}	ErrorResponse
//	@Failure		404	{object}	ErrorResponse
//	@Failure		500	{object}	ErrorResponse
//	@Router			/api/sites/{id} [delete]
func (s *Server) deleteSite(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := s.store.DeleteSite(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "site not found")
			return
		}
		log.Printf("api: delete site: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.invalidateSites(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) cachedSites(ctx context.Context) ([]domain.Site, bool) {
	if s.cache == nil {
		return nil, false
	}
	sites, hit, err := s.cache.GetSites(ctx)
	if err != nil {
		log.Printf("api: get sites cache: %v", err)
		return nil, false
	}
	return sites, hit
}

func (s *Server) storeSites(ctx context.Context, sites []domain.Site) {
	if s.cache == nil {
		return
	}
	if err := s.cache.SetSites(ctx, sites); err != nil {
		log.Printf("api: set sites cache: %v", err)
	}
}

func (s *Server) invalidateSites(ctx context.Context) {
	if s.cache == nil {
		return
	}
	if err := s.cache.InvalidateSites(ctx); err != nil {
		log.Printf("api: invalidate sites cache: %v", err)
	}
}

func parseID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("api: encode json: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, ErrorResponse{Error: msg})
}

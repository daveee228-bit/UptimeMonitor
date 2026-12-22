package worker

import (
	"context"
	"errors"
	"log"
	"time"

	"uptime-monitor/internal/cache"
	"uptime-monitor/internal/checker"
	"uptime-monitor/internal/domain"
	"uptime-monitor/internal/store"
)

// CheckStore — то, что воркеру нужно от хранилища.
type CheckStore interface {
	GetSite(ctx context.Context, id int64) (*domain.Site, error)
	InsertCheck(ctx context.Context, siteID int64, statusCode *int, latencyMs int64, success bool, checkErr *string) (*domain.CheckResult, error)
	UpdateSiteStatus(ctx context.Context, siteID int64, status domain.Status, lastCheckedAt time.Time) error
}

// Notifier — алерт после проверки. nil = алерты выключены (этап 3).
type Notifier interface {
	Notify(ctx context.Context, event domain.AlertEvent) error
}

// CheckProcessor делает HTTP-пробу, пишет результат и при смене UP↔DOWN зовёт alerter.
type CheckProcessor struct {
	Store   CheckStore
	Checker *checker.Checker
	Alerter Notifier
	Cache   cache.SiteList
	// OnDone снимает пометку in-flight у scheduler, даже если проверка упала.
	OnDone func(siteID int64)
}

// Process — один цикл воркера: прочитать сайт → проверить → сохранить → алерт.
func (p *CheckProcessor) Process(ctx context.Context, job Job) {
	if p.OnDone != nil {
		defer p.OnDone(job.SiteID)
	}

	site, err := p.Store.GetSite(ctx, job.SiteID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			log.Printf("worker: site %d gone, skip", job.SiteID)
			return
		}
		log.Printf("worker: get site %d: %v", job.SiteID, err)
		return
	}

	prev := site.CurrentStatus
	res := p.Checker.Check(ctx, site.URL)
	now := time.Now().UTC()

	if _, err := p.Store.InsertCheck(ctx, site.ID, res.StatusCode, res.LatencyMs, res.Success, res.Error); err != nil {
		log.Printf("worker: insert check site %d: %v", site.ID, err)
		return
	}

	status := res.Status()
	if err := p.Store.UpdateSiteStatus(ctx, site.ID, status, now); err != nil {
		log.Printf("worker: update status site %d: %v", site.ID, err)
		return
	}
	if p.Cache != nil {
		if err := p.Cache.InvalidateSites(ctx); err != nil {
			log.Printf("worker: invalidate sites cache: %v", err)
		}
	}

	log.Printf("check site=%d url=%s status=%s code=%v latency=%dms",
		site.ID, site.URL, status, derefCode(res.StatusCode), res.LatencyMs)

	if p.Alerter == nil || !domain.ShouldAlert(prev, status) {
		return
	}

	event := domain.AlertEvent{
		SiteID:     site.ID,
		URL:        site.URL,
		From:       prev,
		To:         status,
		StatusCode: res.StatusCode,
		Error:      res.Error,
		CheckedAt:  now,
	}
	if err := p.Alerter.Notify(ctx, event); err != nil {
		log.Printf("worker: alert site %d: %v", site.ID, err)
	}
}

func derefCode(code *int) any {
	if code == nil {
		return nil
	}
	return *code
}

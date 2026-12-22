package scheduler

import (
	"context"
	"log"
	"sync"
	"time"

	"uptime-monitor/internal/domain"
	"uptime-monitor/internal/worker"
)

// SiteLister читает сайты, которые нужно проверять.
type SiteLister interface {
	ListSites(ctx context.Context) ([]domain.Site, error)
}

// Scheduler периодически смотрит сайты и ставит в очередь только те,
// у которых истёк interval_seconds. Не долбит все URL каждую секунду.
type Scheduler struct {
	store    SiteLister
	submit   func(worker.Job) bool
	tick     time.Duration
	now      func() time.Time
	inFlight map[int64]struct{}
	mu       sync.Mutex
}

// New создаёт scheduler. tick — как часто сканировать таблицу sites (обычно 1s).
func New(store SiteLister, submit func(worker.Job) bool, tick time.Duration) *Scheduler {
	if tick <= 0 {
		tick = time.Second
	}
	return &Scheduler{
		store:    store,
		submit:   submit,
		tick:     tick,
		now:      time.Now,
		inFlight: make(map[int64]struct{}),
	}
}

// Due — пора ли проверять сайт: ещё не было проверки или прошёл interval.
func Due(site domain.Site, now time.Time) bool {
	if site.IntervalSeconds <= 0 {
		return false
	}
	if site.LastCheckedAt == nil {
		return true
	}
	interval := time.Duration(site.IntervalSeconds) * time.Second
	return !now.Before(site.LastCheckedAt.Add(interval))
}

// Run крутит тикер, пока ctx не отменят (graceful shutdown).
func (s *Scheduler) Run(ctx context.Context) {
	s.enqueueDue(ctx)

	ticker := time.NewTicker(s.tick)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("scheduler stopped")
			return
		case <-ticker.C:
			s.enqueueDue(ctx)
		}
	}
}

// MarkDone вызывается воркером после проверки (успех или нет).
func (s *Scheduler) MarkDone(siteID int64) {
	s.mu.Lock()
	delete(s.inFlight, siteID)
	s.mu.Unlock()
}

func (s *Scheduler) enqueueDue(ctx context.Context) {
	sites, err := s.store.ListSites(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		log.Printf("scheduler: list sites: %v", err)
		return
	}

	now := s.now()
	for _, site := range sites {
		if !Due(site, now) {
			continue
		}
		if !s.tryMark(site.ID) {
			continue // уже в очереди или проверяется
		}
		if !s.submit(worker.Job{SiteID: site.ID}) {
			s.MarkDone(site.ID) // очередь полна — попробуем в следующий тик
		}
	}
}

func (s *Scheduler) tryMark(siteID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, busy := s.inFlight[siteID]; busy {
		return false
	}
	s.inFlight[siteID] = struct{}{}
	return true
}

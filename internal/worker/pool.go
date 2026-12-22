package worker

import (
	"context"
	"sync"
)

// Job — задача на одну проверку. URL и интервал воркер возьмёт из БД,
// чтобы не работать по устаревшему снимку сайта.
type Job struct {
	SiteID int64
}

// Processor обрабатывает одну задачу проверки.
type Processor interface {
	Process(ctx context.Context, job Job)
}

// Pool — фиксированный набор воркеров и буфер задач.
// Канал — это очередь: scheduler кладёт Job, свободный воркер забирает.
type Pool struct {
	jobs    chan Job
	proc    Processor
	workers int
	wg      sync.WaitGroup
}

// New создаёт пул. queue — размер буфера канала задач.
func New(workers, queue int, proc Processor) *Pool {
	if workers <= 0 {
		workers = 1
	}
	if queue <= 0 {
		queue = workers
	}
	return &Pool{
		jobs:    make(chan Job, queue),
		proc:    proc,
		workers: workers,
	}
}

// Start запускает N воркеров. Они живут, пока не вызовут Stop.
// Отмена ctx прерывает текущую HTTP-проверку, но цикл воркера
// заканчивается только после закрытия канала в Stop.
func (p *Pool) Start(ctx context.Context) {
	for i := 0; i < p.workers; i++ {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			for job := range p.jobs {
				p.proc.Process(ctx, job)
			}
		}()
	}
}

// TrySubmit кладёт задачу в очередь без ожидания.
// false — очередь полна: scheduler повторит на следующем тике.
func (p *Pool) TrySubmit(job Job) bool {
	select {
	case p.jobs <- job:
		return true
	default:
		return false
	}
}

// Stop закрывает очередь и ждёт, пока воркеры доделают уже взятые задачи.
func (p *Pool) Stop() {
	close(p.jobs)
	p.wg.Wait()
}

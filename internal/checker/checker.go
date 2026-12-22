package checker

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"time"

	"uptime-monitor/internal/domain"
)

// maxBodyBytes — сколько тела ответа читаем перед закрытием.
// Нам нужен только статус, но тело всё равно надо дочитать/закрыть,
// иначе соединение не вернётся в пул keep-alive.
const maxBodyBytes = 64 << 10

// Result — итог одной HTTP-пробы. Это ещё не строка в БД:
// нет id/site_id/checked_at — их добавит store на следующих этапах.
type Result struct {
	StatusCode *int // nil, если ответа не было (сеть, таймаут, кривой URL)
	LatencyMs  int64
	Success    bool    // true только при HTTP 200–299 → сайт UP
	Error      *string // текст ошибки или "unexpected status N"
}

// Status переводит Success в доменный статус сайта.
// После реальной проверки unknown больше не бывает: либо up, либо down.
func (r Result) Status() domain.Status {
	if r.Success {
		return domain.StatusUp
	}
	return domain.StatusDown
}

// Checker делает GET по URL с общим таймаутом на запрос.
type Checker struct {
	client *http.Client
}

// New создаёт checker. timeout <= 0 → 10s (как HTTP_TIMEOUT по умолчанию).
func New(timeout time.Duration) *Checker {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	// Jar нужен сайтам вроде Ozon: они ставят cookie и редиректят на ?__rr=1.
	// Без cookie клиент снова получает редирект и упирается в лимит Go (10).
	jar, err := cookiejar.New(nil)
	if err != nil {
		jar = nil
	}
	return &Checker{
		client: &http.Client{
			Timeout: timeout,
			Jar:     jar,
			// Редиректы оставляем стандартными: клиент сам ходит по Location,
			// а Success смотрим уже по финальному коду.
		},
	}
}

// Check выполняет GET и возвращает latency / код / success.
// Ошибка проверки — это Result.Success=false, а не Go error:
// «сайт лежит» — нормальный исход монитора, а не сбой программы.
func (c *Checker) Check(ctx context.Context, rawURL string) Result {
	start := time.Now()
	latencyMs := func() int64 {
		return time.Since(start).Milliseconds()
	}
	fail := func(msg string) Result {
		return Result{
			LatencyMs: latencyMs(),
			Success:   false,
			Error:     &msg,
		}
	}

	if err := domain.ValidateURL(rawURL); err != nil {
		return fail(err.Error())
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fail(err.Error())
	}
	// Некоторые сайты режут пустой User-Agent.
	req.Header.Set("User-Agent", "UptimeMonitor/1.0")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")

	resp, err := c.client.Do(req)
	if err != nil {
		// Сюда попадают DNS, connection refused, TLS и Client.Timeout / отмена ctx.
		return fail(err.Error())
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))

	code := resp.StatusCode
	success := isSuccessStatus(code)
	res := Result{
		StatusCode: &code,
		LatencyMs:  latencyMs(),
		Success:    success,
	}
	if !success {
		msg := fmt.Sprintf("unexpected status %d", code)
		res.Error = &msg
	}
	return res
}

// isSuccessStatus — правило MVP: UP только при HTTP 2xx.
// 3xx без следования редиректу, 4xx и 5xx считаем неуспехом (DOWN).
func isSuccessStatus(code int) bool {
	return code >= 200 && code <= 299
}

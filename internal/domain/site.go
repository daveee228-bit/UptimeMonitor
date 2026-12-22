package domain

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Status — текущее состояние сайта с точки зрения монитора.
// unknown: ещё ни разу не проверяли; up/down — результат последней успешной смены статуса.
type Status string

const (
	StatusUnknown Status = "unknown"
	StatusUp      Status = "up"
	StatusDown    Status = "down"
)

// Site — сайт, который мы периодически проверяем.
type Site struct {
	ID              int64      `json:"id"`
	URL             string     `json:"url"`
	IntervalSeconds int        `json:"interval_seconds"`
	CurrentStatus   Status     `json:"current_status"`
	LastCheckedAt   *time.Time `json:"last_checked_at"` // nil, пока не было ни одной проверки
	CreatedAt       time.Time  `json:"created_at"`
}

// CheckResult — одна попытка HTTP-проверки (строка в таблице checks).
type CheckResult struct {
	ID         int64     `json:"id"`
	SiteID     int64     `json:"site_id"`
	StatusCode *int      `json:"status_code"` // nil при сетевой ошибке / таймауте (запроса не было)
	LatencyMs  int64     `json:"latency_ms"`
	Success    bool      `json:"success"` // true = HTTP 2xx → считаем UP
	Error      *string   `json:"error"`
	CheckedAt  time.Time `json:"checked_at"`
}

// AlertEvent — смена статуса, о которой нужно уведомить.
type AlertEvent struct {
	SiteID     int64     `json:"site_id"`
	URL        string    `json:"url"`
	From       Status    `json:"from"`
	To         Status    `json:"to"`
	StatusCode *int      `json:"status_code"`
	Error      *string   `json:"error"`
	CheckedAt  time.Time `json:"checked_at"`
}

// ShouldAlert — алерт только на смене UP↔DOWN, не на каждый failed check
// и не при первом переходе из unknown (ещё не было «известного» статуса).
func ShouldAlert(from, to Status) bool {
	if from == to {
		return false
	}
	return (from == StatusUp && to == StatusDown) || (from == StatusDown && to == StatusUp)
}

// ValidateURL проверяет, что строка — http(s) URL с хостом.
func ValidateURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid url: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("invalid url: scheme must be http or https")
	}
	if u.Host == "" {
		return fmt.Errorf("invalid url: host is required")
	}
	return nil
}

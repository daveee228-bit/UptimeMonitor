package alerter

import (
	"context"
	"fmt"
	"log"
	"strings"

	"uptime-monitor/internal/domain"
)

// Alerter — единый контракт уведомлений. Webhook, Telegram и fan-out
// реализуют один метод, воркер не знает деталей канала.
type Alerter interface {
	Notify(ctx context.Context, event domain.AlertEvent) error
}

// Multi шлёт одно событие во все зарегистрированные каналы.
// Ошибка одного не отменяет остальные.
type Multi struct {
	targets []Alerter
}

// NewMulti собирает fan-out. Пустой список = no-op.
func NewMulti(targets ...Alerter) *Multi {
	filtered := make([]Alerter, 0, len(targets))
	for _, t := range targets {
		if t != nil {
			filtered = append(filtered, t)
		}
	}
	return &Multi{targets: filtered}
}

func (m *Multi) Notify(ctx context.Context, event domain.AlertEvent) error {
	if m == nil || len(m.targets) == 0 {
		return nil
	}
	var errs []string
	for _, t := range m.targets {
		if err := t.Notify(ctx, event); err != nil {
			log.Printf("alerter: %v", err)
			errs = append(errs, err.Error())
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("alert: %s", strings.Join(errs, "; "))
}

func formatMessage(event domain.AlertEvent) string {
	msg := fmt.Sprintf("UptimeMonitor: site %d %s %s → %s", event.SiteID, event.URL, event.From, event.To)
	if event.StatusCode != nil {
		msg += fmt.Sprintf(" (HTTP %d)", *event.StatusCode)
	}
	if event.Error != nil && *event.Error != "" {
		msg += ": " + *event.Error
	}
	return msg
}

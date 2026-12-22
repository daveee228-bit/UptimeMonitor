package alerter

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"uptime-monitor/internal/domain"
)

// Telegram шлёт текст через Bot API sendMessage.
type Telegram struct {
	token  string
	chatID string
	client *http.Client
	apiURL string // можно подменить в тестах
}

// NewTelegram создаёт telegram-alerter. Пустой token или chat_id = nil.
func NewTelegram(token, chatID string, timeout time.Duration) *Telegram {
	if token == "" || chatID == "" {
		return nil
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Telegram{
		token:  token,
		chatID: chatID,
		client: &http.Client{Timeout: timeout},
		apiURL: "https://api.telegram.org",
	}
}

func (t *Telegram) Notify(ctx context.Context, event domain.AlertEvent) error {
	endpoint := strings.TrimRight(t.apiURL, "/") + "/bot" + t.token + "/sendMessage"
	form := url.Values{}
	form.Set("chat_id", t.chatID)
	form.Set("text", formatMessage(event))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("telegram request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := t.client.Do(req)
	if err != nil {
		return fmt.Errorf("telegram post: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("telegram status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil && !parsed.OK {
		return fmt.Errorf("telegram ok=false: %s", strings.TrimSpace(string(body)))
	}
	return nil
}

package alerter

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"uptime-monitor/internal/domain"
)

func TestWebhookPostsJSON(t *testing.T) {
	var got domain.AlertEvent
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("content-type = %s", ct)
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &got); err != nil {
			t.Errorf("json: %v", err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	a := NewWebhook(srv.URL, time.Second)
	event := domain.AlertEvent{SiteID: 3, URL: "https://example.com", From: domain.StatusUp, To: domain.StatusDown}
	if err := a.Notify(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if got.SiteID != 3 || got.To != domain.StatusDown {
		t.Fatalf("got %+v", got)
	}
}

func TestTelegramSendMessage(t *testing.T) {
	var chatID, text string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("form: %v", err)
		}
		chatID = r.Form.Get("chat_id")
		text = r.Form.Get("text")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	tg := NewTelegram("token123", "42", time.Second)
	tg.apiURL = srv.URL

	event := domain.AlertEvent{SiteID: 1, URL: "https://example.com", From: domain.StatusDown, To: domain.StatusUp}
	if err := tg.Notify(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if chatID != "42" {
		t.Fatalf("chat_id = %s", chatID)
	}
	if text == "" {
		t.Fatal("empty text")
	}
}

func TestNewDisabledWhenEmpty(t *testing.T) {
	if NewWebhook("", time.Second) != nil {
		t.Fatal("empty webhook must be nil")
	}
	if NewTelegram("", "1", time.Second) != nil {
		t.Fatal("empty telegram token must be nil")
	}
	if NewTelegram("tok", "", time.Second) != nil {
		t.Fatal("empty chat id must be nil")
	}
}

func TestMultiContinuesOnError(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer ok.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer bad.Close()

	m := NewMulti(NewWebhook(bad.URL, time.Second), NewWebhook(ok.URL, time.Second))
	err := m.Notify(context.Background(), domain.AlertEvent{SiteID: 1, From: domain.StatusUp, To: domain.StatusDown})
	if err == nil {
		t.Fatal("want combined error from failed webhook")
	}
}

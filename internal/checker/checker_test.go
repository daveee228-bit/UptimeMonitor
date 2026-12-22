package checker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"uptime-monitor/internal/domain"
)

func TestCheckSuccess2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if ua := r.Header.Get("User-Agent"); ua != "UptimeMonitor/1.0" {
			t.Errorf("User-Agent = %q", ua)
		}
		w.WriteHeader(http.StatusNoContent) // 204 тоже 2xx → UP
	}))
	defer srv.Close()

	res := New(2*time.Second).Check(context.Background(), srv.URL)
	if !res.Success {
		t.Fatalf("Success = false, error = %v", deref(res.Error))
	}
	if res.Status() != domain.StatusUp {
		t.Fatalf("Status = %s, want up", res.Status())
	}
	if res.StatusCode == nil || *res.StatusCode != http.StatusNoContent {
		t.Fatalf("StatusCode = %v, want 204", res.StatusCode)
	}
	if res.Error != nil {
		t.Fatalf("Error = %q, want nil", *res.Error)
	}
	if res.LatencyMs < 0 {
		t.Fatalf("LatencyMs = %d", res.LatencyMs)
	}
}

func TestCheckNon2xxIsDown(t *testing.T) {
	cases := []int{
		http.StatusMovedPermanently, // 301 без Location остаётся не-2xx
		http.StatusNotFound,         // 4xx
		http.StatusInternalServerError,
	}

	for _, code := range cases {
		t.Run(http.StatusText(code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
			}))
			defer srv.Close()

			res := New(2*time.Second).Check(context.Background(), srv.URL)
			if res.Success {
				t.Fatal("Success = true, want false")
			}
			if res.Status() != domain.StatusDown {
				t.Fatalf("Status = %s, want down", res.Status())
			}
			if res.StatusCode == nil || *res.StatusCode != code {
				t.Fatalf("StatusCode = %v, want %d", res.StatusCode, code)
			}
			if res.Error == nil || !strings.Contains(*res.Error, "unexpected status") {
				t.Fatalf("Error = %v", res.Error)
			}
		})
	}
}

func TestCheckTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	res := New(50*time.Millisecond).Check(context.Background(), srv.URL)
	if res.Success {
		t.Fatal("timeout must be DOWN")
	}
	if res.StatusCode != nil {
		t.Fatalf("StatusCode = %v, want nil on timeout", *res.StatusCode)
	}
	if res.Error == nil {
		t.Fatal("Error = nil, want timeout text")
	}
	if res.LatencyMs < 0 {
		t.Fatalf("LatencyMs = %d", res.LatencyMs)
	}
}

func TestCheckConnectionRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // порт больше никто не слушает

	res := New(2*time.Second).Check(context.Background(), url)
	if res.Success {
		t.Fatal("connection error must be DOWN")
	}
	if res.StatusCode != nil {
		t.Fatalf("StatusCode = %v, want nil", *res.StatusCode)
	}
	if res.Error == nil {
		t.Fatal("Error = nil")
	}
}

func TestCheckInvalidURL(t *testing.T) {
	chk := New(time.Second)
	for _, raw := range []string{"", "not-a-url", "ftp://example.com", "http://"} {
		res := chk.Check(context.Background(), raw)
		if res.Success {
			t.Errorf("%q: Success = true", raw)
		}
		if res.StatusCode != nil {
			t.Errorf("%q: StatusCode = %v, want nil", raw, *res.StatusCode)
		}
		if res.Error == nil {
			t.Errorf("%q: Error = nil", raw)
		}
	}
}

func TestCheckFollowsRedirectWithCookie(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ready") == "1" {
			if c, err := r.Cookie("gate"); err != nil || c.Value != "1" {
				http.Redirect(w, r, "/?ready=1", http.StatusTemporaryRedirect)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "gate", Value: "1", Path: "/"})
		http.Redirect(w, r, "/?ready=1", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()

	res := New(2*time.Second).Check(context.Background(), srv.URL)
	if !res.Success {
		t.Fatalf("Success = false, error = %v", deref(res.Error))
	}
	if res.StatusCode == nil || *res.StatusCode != http.StatusOK {
		t.Fatalf("StatusCode = %v, want 200", res.StatusCode)
	}
}

func TestCheckContextCanceled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()

	res := New(5*time.Second).Check(ctx, srv.URL)
	if res.Success {
		t.Fatal("canceled context must be DOWN")
	}
	if res.Error == nil {
		t.Fatal("Error = nil")
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

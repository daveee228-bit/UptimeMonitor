package cache

import (
	"context"
	"testing"
	"time"

	"uptime-monitor/internal/domain"

	"github.com/alicebob/miniredis/v2"
)

func TestRedisSetGetInvalidate(t *testing.T) {
	mr := miniredis.RunT(t)
	c, err := Open("redis://"+mr.Addr(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })

	ctx := context.Background()
	if _, hit, err := c.GetSites(ctx); err != nil || hit {
		t.Fatalf("empty cache: hit=%v err=%v", hit, err)
	}

	want := []domain.Site{{ID: 1, URL: "https://example.com", CurrentStatus: domain.StatusUp}}
	if err := c.SetSites(ctx, want); err != nil {
		t.Fatal(err)
	}

	got, hit, err := c.GetSites(ctx)
	if err != nil || !hit {
		t.Fatalf("hit=%v err=%v", hit, err)
	}
	if len(got) != 1 || got[0].ID != 1 || got[0].CurrentStatus != domain.StatusUp {
		t.Fatalf("got %+v", got)
	}

	if err := c.InvalidateSites(ctx); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := c.GetSites(ctx); err != nil || hit {
		t.Fatalf("after invalidate: hit=%v err=%v", hit, err)
	}
}

func TestRedisTTL(t *testing.T) {
	mr := miniredis.RunT(t)
	c, err := Open("redis://"+mr.Addr(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })

	ctx := context.Background()
	if err := c.SetSites(ctx, []domain.Site{{ID: 2, CurrentStatus: domain.StatusDown}}); err != nil {
		t.Fatal(err)
	}
	mr.FastForward(2 * time.Second)

	if _, hit, err := c.GetSites(ctx); err != nil || hit {
		t.Fatalf("expired cache: hit=%v err=%v", hit, err)
	}
}

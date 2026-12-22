package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"uptime-monitor/internal/domain"

	"github.com/redis/go-redis/v9"
)

const sitesKey = "uptime:sites:list"

// SiteList — кэш последних статусов сайтов для GET /api/sites.
// Miss возвращается как hit=false без ошибки; сбой Redis — как err, чтобы API ушёл в Postgres.
type SiteList interface {
	GetSites(ctx context.Context) (sites []domain.Site, hit bool, err error)
	SetSites(ctx context.Context, sites []domain.Site) error
	InvalidateSites(ctx context.Context) error
	Ping(ctx context.Context) error
	Close() error
}

// Redis хранит JSON-снимок списка сайтов с TTL.
type Redis struct {
	client *redis.Client
	ttl    time.Duration
}

// Open подключается к Redis по URL вида redis://localhost:6379/0.
func Open(redisURL string, ttl time.Duration) (*Redis, error) {
	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("parse redis url: %w", err)
	}
	client := redis.NewClient(opt)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("ping redis: %w", err)
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	return &Redis{client: client, ttl: ttl}, nil
}

func (r *Redis) GetSites(ctx context.Context) ([]domain.Site, bool, error) {
	raw, err := r.client.Get(ctx, sitesKey).Bytes()
	if err == redis.Nil {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get sites cache: %w", err)
	}
	var sites []domain.Site
	if err := json.Unmarshal(raw, &sites); err != nil {
		return nil, false, fmt.Errorf("decode sites cache: %w", err)
	}
	if sites == nil {
		sites = []domain.Site{}
	}
	return sites, true, nil
}

func (r *Redis) SetSites(ctx context.Context, sites []domain.Site) error {
	if sites == nil {
		sites = []domain.Site{}
	}
	raw, err := json.Marshal(sites)
	if err != nil {
		return fmt.Errorf("encode sites cache: %w", err)
	}
	if err := r.client.Set(ctx, sitesKey, raw, r.ttl).Err(); err != nil {
		return fmt.Errorf("set sites cache: %w", err)
	}
	return nil
}

func (r *Redis) InvalidateSites(ctx context.Context) error {
	if err := r.client.Del(ctx, sitesKey).Err(); err != nil {
		return fmt.Errorf("invalidate sites cache: %w", err)
	}
	return nil
}

func (r *Redis) Ping(ctx context.Context) error {
	if err := r.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("ping redis: %w", err)
	}
	return nil
}

func (r *Redis) Close() error {
	return r.client.Close()
}

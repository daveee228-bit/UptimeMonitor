package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config — все настройки сервиса из переменных окружения.
type Config struct {
	HTTPAddr         string
	DatabaseURL      string
	RedisURL         string
	CacheTTL         time.Duration
	WorkerCount      int
	HTTPTimeout      time.Duration
	MigrationsPath   string
	AlertWebhookURL  string
	TelegramBotToken string
	TelegramChatID   string
}

// Load читает env. Пустые значения подменяются безопасными дефолтами.
func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:         getenv("HTTP_ADDR", ":8080"),
		DatabaseURL:      getenv("DATABASE_URL", "postgres://uptime:uptime@localhost:5432/uptime?sslmode=disable"),
		RedisURL:         getenv("REDIS_URL", "redis://localhost:6379/0"),
		MigrationsPath:   getenv("MIGRATIONS_PATH", "migrations/001_init.sql"),
		AlertWebhookURL:  os.Getenv("ALERT_WEBHOOK_URL"),
		TelegramBotToken: os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramChatID:   os.Getenv("TELEGRAM_CHAT_ID"),
	}

	workers, err := parsePositiveInt(os.Getenv("WORKER_COUNT"), 4)
	if err != nil {
		return Config{}, fmt.Errorf("WORKER_COUNT: %w", err)
	}
	cfg.WorkerCount = workers

	timeout, err := parseDuration(os.Getenv("HTTP_TIMEOUT"), 10*time.Second)
	if err != nil {
		return Config{}, fmt.Errorf("HTTP_TIMEOUT: %w", err)
	}
	cfg.HTTPTimeout = timeout

	ttl, err := parseDuration(os.Getenv("CACHE_TTL"), 30*time.Second)
	if err != nil {
		return Config{}, fmt.Errorf("CACHE_TTL: %w", err)
	}
	cfg.CacheTTL = ttl

	return cfg, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parsePositiveInt(raw string, fallback int) (int, error) {
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, err
	}
	if n <= 0 {
		return 0, fmt.Errorf("must be > 0")
	}
	return n, nil
}

func parseDuration(raw string, fallback time.Duration) (time.Duration, error) {
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, err
	}
	if d <= 0 {
		return 0, fmt.Errorf("must be > 0")
	}
	return d, nil
}

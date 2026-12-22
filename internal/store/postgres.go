package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"time"

	"uptime-monitor/internal/domain"

	_ "github.com/jackc/pgx/v5/stdlib" // регистрирует драйвер "pgx" для database/sql
)

// ErrNotFound — сайт с таким id не существует.
var ErrNotFound = errors.New("not found")

// Store — доступ к PostgreSQL для API, scheduler и воркеров.
type Store struct {
	db *sql.DB
}

// Open подключается к Postgres по DATABASE_URL (postgres://...).
func Open(databaseURL string) (*Store, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	// Ping проверяет, что сервер реально доступен (Open сам по себе ленивый).
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping db: %w", err)
	}
	return &Store{db: db}, nil
}

// Close закрывает пул соединений.
func (s *Store) Close() error {
	return s.db.Close()
}

// Ping проверяет живость соединения (для /healthz).
func (s *Store) Ping(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping db: %w", err)
	}
	return nil
}

// Migrate выполняет SQL из файла миграций (для MVP достаточно одного скрипта).
func (s *Store) Migrate(path string) error {
	sqlBytes, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read migration %s: %w", path, err)
	}
	if _, err := s.db.Exec(string(sqlBytes)); err != nil {
		return fmt.Errorf("exec migration %s: %w", path, err)
	}
	return nil
}

// CreateSite добавляет сайт со статусом unknown.
func (s *Store) CreateSite(ctx context.Context, url string, intervalSeconds int) (*domain.Site, error) {
	const q = `
		INSERT INTO sites (url, interval_seconds)
		VALUES ($1, $2)
		RETURNING id, url, interval_seconds, current_status, last_checked_at, created_at`

	site, err := scanSite(s.db.QueryRowContext(ctx, q, url, intervalSeconds))
	if err != nil {
		return nil, fmt.Errorf("create site: %w", err)
	}
	return site, nil
}

// ListSites возвращает все сайты (порядок — от новых к старым).
func (s *Store) ListSites(ctx context.Context) ([]domain.Site, error) {
	const q = `
		SELECT id, url, interval_seconds, current_status, last_checked_at, created_at
		FROM sites
		ORDER BY id DESC`

	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("list sites: %w", err)
	}
	defer rows.Close()

	var sites []domain.Site
	for rows.Next() {
		site, err := scanSite(rows)
		if err != nil {
			return nil, fmt.Errorf("list sites scan: %w", err)
		}
		sites = append(sites, *site)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list sites rows: %w", err)
	}
	return sites, nil
}

// GetSite возвращает сайт по id или ErrNotFound.
func (s *Store) GetSite(ctx context.Context, id int64) (*domain.Site, error) {
	const q = `
		SELECT id, url, interval_seconds, current_status, last_checked_at, created_at
		FROM sites
		WHERE id = $1`

	site, err := scanSite(s.db.QueryRowContext(ctx, q, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get site: %w", err)
	}
	return site, nil
}

// DeleteSite удаляет сайт; checks уйдут каскадом (ON DELETE CASCADE).
func (s *Store) DeleteSite(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sites WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete site: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete site rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// InsertCheck сохраняет результат одной проверки.
func (s *Store) InsertCheck(ctx context.Context, siteID int64, statusCode *int, latencyMs int64, success bool, checkErr *string) (*domain.CheckResult, error) {
	const q = `
		INSERT INTO checks (site_id, status_code, latency_ms, success, error)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, site_id, status_code, latency_ms, success, error, checked_at`

	c, err := scanCheck(s.db.QueryRowContext(ctx, q, siteID, statusCode, latencyMs, success, checkErr))
	if err != nil {
		return nil, fmt.Errorf("insert check: %w", err)
	}
	return c, nil
}

// ListChecks — история проверок сайта, свежие первыми. limit <= 0 → без лимита (осторожно).
func (s *Store) ListChecks(ctx context.Context, siteID int64, limit int) ([]domain.CheckResult, error) {
	q := `
		SELECT id, site_id, status_code, latency_ms, success, error, checked_at
		FROM checks
		WHERE site_id = $1
		ORDER BY checked_at DESC`
	args := []any{siteID}
	if limit > 0 {
		q += ` LIMIT $2`
		args = append(args, limit)
	}

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list checks: %w", err)
	}
	defer rows.Close()

	var checks []domain.CheckResult
	for rows.Next() {
		c, err := scanCheck(rows)
		if err != nil {
			return nil, fmt.Errorf("list checks scan: %w", err)
		}
		checks = append(checks, *c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list checks rows: %w", err)
	}
	return checks, nil
}

// UpdateSiteStatus обновляет текущий статус и время последней проверки.
func (s *Store) UpdateSiteStatus(ctx context.Context, siteID int64, status domain.Status, lastCheckedAt time.Time) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE sites
		SET current_status = $2, last_checked_at = $3
		WHERE id = $1`, siteID, status, lastCheckedAt)
	if err != nil {
		return fmt.Errorf("update site status: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update site status rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// rowScanner — общий интерфейс для sql.Row и sql.Rows (и у того, и у другого есть Scan).
type rowScanner interface {
	Scan(dest ...any) error
}

func scanSite(row rowScanner) (*domain.Site, error) {
	var (
		site          domain.Site
		status        string
		lastCheckedAt sql.NullTime
	)
	if err := row.Scan(
		&site.ID,
		&site.URL,
		&site.IntervalSeconds,
		&status,
		&lastCheckedAt,
		&site.CreatedAt,
	); err != nil {
		return nil, err
	}
	site.CurrentStatus = domain.Status(status)
	if lastCheckedAt.Valid {
		t := lastCheckedAt.Time
		site.LastCheckedAt = &t
	}
	return &site, nil
}

func scanCheck(row rowScanner) (*domain.CheckResult, error) {
	var (
		c          domain.CheckResult
		statusCode sql.NullInt64
		errText    sql.NullString
	)
	if err := row.Scan(
		&c.ID,
		&c.SiteID,
		&statusCode,
		&c.LatencyMs,
		&c.Success,
		&errText,
		&c.CheckedAt,
	); err != nil {
		return nil, err
	}
	if statusCode.Valid {
		code := int(statusCode.Int64)
		c.StatusCode = &code
	}
	if errText.Valid {
		s := errText.String
		c.Error = &s
	}
	return &c, nil
}

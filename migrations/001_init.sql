-- sites: что мониторим и какой статус сейчас
CREATE TABLE IF NOT EXISTS sites (
    id                BIGSERIAL PRIMARY KEY,
    url               TEXT        NOT NULL,
    interval_seconds  INT         NOT NULL CHECK (interval_seconds > 0),
    current_status    TEXT        NOT NULL DEFAULT 'unknown'
                          CHECK (current_status IN ('unknown', 'up', 'down')),
    last_checked_at   TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- checks: история каждой пробы (для GET /api/sites/{id}/checks)
CREATE TABLE IF NOT EXISTS checks (
    id           BIGSERIAL PRIMARY KEY,
    site_id      BIGINT      NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    status_code  INT,
    latency_ms   BIGINT      NOT NULL,
    success      BOOLEAN     NOT NULL,
    error        TEXT,
    checked_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Быстрый выбор истории по сайту «сначала свежие»
CREATE INDEX IF NOT EXISTS checks_site_id_checked_at_desc_idx
    ON checks (site_id, checked_at DESC);

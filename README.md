# Uptime Monitor

Сервис мониторинга доступности сайтов: периодически выполняет HTTP-проверки, хранит историю в PostgreSQL и шлёт алерт при смене статуса.

Стек: **Go**, **PostgreSQL**, **Redis**, **Docker Compose**. Веб-дашборд и REST API работают на одном HTTP-сервере.

## Что умеет

- Добавлять URL в мониторинг с интервалом проверки
- Показывать текущий статус: `unknown`, `up` или `down`
- Хранить историю каждой проверки (код ответа, задержка, ошибка)
- Уведомлять webhook и Telegram при переходе **UP → DOWN** и **DOWN → UP**
- Отдавать список сайтов из Redis, пока снимок не истёк

## Архитектура

Приложение — один процесс. HTTP-сервер принимает запросы, а фоновые компоненты проверяют сайты.

```
                 ┌─────────────┐     ┌─────────────┐
  браузер / curl │  HTTP :8080 │────▶│  REST API   │──▶ PostgreSQL
                 │  дашборд UI │     │  /api/*     │──▶ Redis (кэш списка)
                 └─────────────┘     └─────────────┘
                                          │
                                          │ create/delete сайта
                                          ▼
                 ┌─────────────┐     ┌─────────────┐     ┌─────────────┐
  каждые 1 с     │  Scheduler  │────▶│ Worker pool │────▶│   Checker   │
  смотрит сайты  │  due jobs   │     │  очередь    │     │  HTTP GET   │
                 └─────────────┘     └──────┬──────┘     └─────────────┘
                                            │
                         пишет check + статус в PostgreSQL
                         сбрасывает кэш Redis
                         при смене UP↔DOWN зовёт Alerter
                                            │
                                   ┌────────┴────────┐
                                   ▼                 ▼
                              Webhook POST      Telegram Bot
```

### Поток проверки

1. Сайт добавляют через дашборд или `POST /api/sites`. Статус сразу `unknown`.
2. **Scheduler** раз в секунду читает список сайтов и ставит в очередь те, у которых ещё не было проверки или истёк `interval_seconds`. Один сайт в очереди только один раз (`in-flight`).
3. Свободный **воркер** читает сайт из PostgreSQL, делает GET и пишет результат в таблицу `checks`. Статус сайта становится `up` или `down`.
4. Кэш списка в Redis сбрасывается, чтобы следующий `GET /api/sites` увидел свежий статус.
5. Если предыдущий статус был `up` или `down` и он изменился, **Alerter** шлёт событие во все включённые каналы.

### Пакеты

| Путь | Роль |
|------|------|
| `cmd/uptime-monitor` | Точка входа: конфиг, соединения, запуск scheduler, воркеров и HTTP |
| `internal/config` | Настройки из переменных окружения |
| `internal/api` | REST: сайты, история проверок, `/healthz`, Swagger |
| `internal/web` | HTML-дашборд и статика |
| `internal/scheduler` | Планировщик: какие сайты пора проверить |
| `internal/worker` | Пул воркеров и обработка одной задачи |
| `internal/checker` | HTTP GET с таймаутом, cookie jar и следованием редиректам |
| `internal/store` | PostgreSQL: сайты и история |
| `internal/cache` | Redis-снимок `GET /api/sites` с TTL |
| `internal/alerter` | Webhook, Telegram и рассылка во все каналы |
| `internal/domain` | Модели сайта, проверки, алерта и правила статуса |
| `migrations/` | SQL-схема |

### Данные

- **PostgreSQL** — источник истины. Таблицы `sites` и `checks`. Удаление сайта каскадно удаляет историю.
- **Redis** — кэш ответа списка сайтов. Ключ `uptime:sites:list`, TTL задаёт `CACHE_TTL`. После проверки, создания или удаления сайта кэш сбрасывается. При промахе API читает PostgreSQL и кладёт снимок заново.

### Правило статуса и алертов

- **UP** — финальный HTTP-код 200–299 (редиректы checker проходит сам)
- **DOWN** — любой другой код, сеть или таймаут
- Алерт только на смене **UP ↔ DOWN**. Первый переход из `unknown` и повторные неуспешные проверки алерт не вызывают

## Запуск через Docker Compose

Нужны Docker и Docker Compose. В корне репозитория:

```bash
docker-compose up --build
```

На новых установках Docker CLI та же команда выглядит так:

```bash
docker compose up --build
```

Compose поднимает три сервиса:

| Сервис | Порт | Назначение |
|--------|------|------------|
| `app` | `8080` | Uptime Monitor |
| `postgres` | `5432` | PostgreSQL 16 |
| `redis` | `6379` | Redis 7 |

Приложение ждёт готовности Postgres и Redis, применяет `migrations/001_init.sql` и стартует scheduler с пулом воркеров.

После запуска:

- Дашборд: http://localhost:8080
- Swagger UI: http://localhost:8080/swagger/index.html
- OpenAPI: http://localhost:8080/swagger/doc.json
- Health: http://localhost:8080/healthz

Остановка:

```bash
docker-compose down
```

Данные Postgres сохраняются в volume `pgdata`. Чтобы удалить их вместе с контейнерами:

```bash
docker-compose down -v
```

Алерты в Compose выключены, пока не заданы переменные. Для webhook / Telegram:

```bash
# bash
export ALERT_WEBHOOK_URL=https://example.com/hooks/uptime
export TELEGRAM_BOT_TOKEN=...
export TELEGRAM_CHAT_ID=...
docker-compose up --build
```

```powershell
# PowerShell
$env:ALERT_WEBHOOK_URL = "https://example.com/hooks/uptime"
$env:TELEGRAM_BOT_TOKEN = "..."
$env:TELEGRAM_CHAT_ID = "..."
docker-compose up --build
```

## Примеры curl

Ниже команды для bash. В PowerShell `curl` — это алиас `Invoke-WebRequest`; используйте `curl.exe`.

### Health

```bash
curl http://localhost:8080/healthz
```

```json
{"status":"ok"}
```

Если Postgres или Redis недоступны, ответ `503`.

### Добавить сайт

```bash
curl -X POST http://localhost:8080/api/sites \
  -H "Content-Type: application/json" \
  -d '{"url":"https://example.com","interval_seconds":30}'
```

```json
{
  "id": 1,
  "url": "https://example.com",
  "interval_seconds": 30,
  "current_status": "unknown",
  "last_checked_at": null,
  "created_at": "2026-12-22T11:00:00Z"
}
```

`url` должен быть `http` или `https` с хостом. `interval_seconds` — целое больше нуля. Иначе API вернёт `400`.

### Список сайтов и текущий статус

```bash
curl http://localhost:8080/api/sites
```

```json
[
  {
    "id": 1,
    "url": "https://example.com",
    "interval_seconds": 30,
    "current_status": "up",
    "last_checked_at": "2026-12-22T11:00:05Z",
    "created_at": "2026-12-22T11:00:00Z"
  }
]
```

Через несколько секунд после `POST` scheduler поставит первую проверку. Статус сменится с `unknown` на `up` или `down`.

### История проверок

По умолчанию отдаётся до 100 последних записей. Параметр `limit` сужает выборку.

```bash
curl "http://localhost:8080/api/sites/1/checks?limit=20"
```

```json
[
  {
    "id": 2,
    "site_id": 1,
    "status_code": 200,
    "latency_ms": 84,
    "success": true,
    "error": null,
    "checked_at": "2026-12-22T11:00:35Z"
  }
]
```

`status_code` равен `null`, если запрос не дошёл: DNS, соединение или таймаут. Для несуществующего сайта — `404`.

### Удалить сайт

```bash
curl -X DELETE http://localhost:8080/api/sites/1
```

Успех — `204 No Content`. История проверок удаляется вместе с сайтом.

### PowerShell

```powershell
curl.exe http://localhost:8080/healthz

curl.exe -X POST http://localhost:8080/api/sites `
  -H "Content-Type: application/json" `
  -d "{\"url\":\"https://example.com\",\"interval_seconds\":30}"

curl.exe http://localhost:8080/api/sites

curl.exe "http://localhost:8080/api/sites/1/checks?limit=20"

curl.exe -X DELETE http://localhost:8080/api/sites/1
```

## Локальный запуск без контейнера приложения

База и кэш остаются в Docker, Go-процесс запускается на хосте.

```bash
docker-compose up -d postgres redis
```

```powershell
$env:DATABASE_URL = "postgres://uptime:uptime@localhost:5432/uptime?sslmode=disable"
$env:REDIS_URL = "redis://localhost:6379/0"
go run ./cmd/uptime-monitor
```

Остановка: Ctrl+C. HTTP-сервер, scheduler и воркеры завершаются через `context`.

## Переменные окружения

Полный список — в [.env.example](.env.example). Compose уже задаёт значения для контейнера `app`.

| Переменная | Назначение | По умолчанию |
|------------|------------|--------------|
| `HTTP_ADDR` | Адрес HTTP | `:8080` |
| `DATABASE_URL` | Postgres | `postgres://uptime:uptime@localhost:5432/uptime?sslmode=disable` |
| `REDIS_URL` | Redis | `redis://localhost:6379/0` |
| `CACHE_TTL` | TTL снимка статусов | `30s` |
| `WORKER_COUNT` | Число воркеров | `4` |
| `HTTP_TIMEOUT` | Таймаут одной пробы | `10s` |
| `MIGRATIONS_PATH` | SQL-миграция | `migrations/001_init.sql` |
| `ALERT_WEBHOOK_URL` | Webhook, POST JSON события | выкл. |
| `TELEGRAM_BOT_TOKEN` | Токен бота | выкл. |
| `TELEGRAM_CHAT_ID` | Чат для алертов | выкл. |

Пустой URL webhook или пустые Telegram-реквизиты отключают соответствующий канал.

Webhook получает тело `AlertEvent`:

```json
{
  "site_id": 1,
  "url": "https://example.com",
  "from": "up",
  "to": "down",
  "status_code": 503,
  "error": "unexpected status 503",
  "checked_at": "2026-12-22T11:05:00Z"
}
```

## Тесты

```bash
go test ./...
```

Тесты checker, scheduler, worker, alerter, api и cache работают без живой БД и Redis.

## Swagger

Спека генерируется из аннотаций в `internal/api`:

```bash
go run github.com/swaggo/swag/cmd/swag@v1.16.6 init -g cmd/uptime-monitor/main.go -o docs --parseInternal
```

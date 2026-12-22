# Uptime Monitor

Периодически проверяет сайты по HTTP, хранит историю в PostgreSQL и шлёт алерт при смене статуса.

Проект разработан в рамках обучения языку Go.

## Архитектура

Один Go-процесс: HTTP API и дашборд на `:8080`, фоновый scheduler и пул воркеров.

1. Сайт добавляют через UI или `POST /api/sites`. Статус сразу `unknown`.
2. Scheduler раз в секунду ставит в очередь сайты, у которых истёк `interval_seconds`.
3. Воркер делает GET, пишет результат в PostgreSQL и обновляет статус: `up` (HTTP 200–299) или `down`.
4. `GET /api/sites` отдаёт список из Redis, если снимок ещё жив. После проверки, создания или удаления сайта кэш сбрасывается.
5. Алерт уходит в webhook и/или Telegram только при смене **UP ↔ DOWN**.

## Запуск

```bash
docker-compose up --build
```

- Дашборд: http://localhost:8080
- Swagger: http://localhost:8080/swagger/index.html

Остановка: `docker-compose down`.

## curl

```bash
curl http://localhost:8080/healthz

curl -X POST http://localhost:8080/api/sites \
  -H "Content-Type: application/json" \
  -d '{"url":"https://example.com","interval_seconds":30}'

curl http://localhost:8080/api/sites

curl "http://localhost:8080/api/sites/1/checks?limit=20"

curl -X DELETE http://localhost:8080/api/sites/1
```

Через несколько секунд после `POST` статус в `GET /api/sites` сменится с `unknown` на `up` или `down`.

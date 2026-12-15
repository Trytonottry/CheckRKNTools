# CheckRKNTools: аудит архитектуры (PHASE 0)

Основа: `master`, коммит 0107157. Код не менялся.

## Компоненты

| Компонент | Где | Что делает |
|---|---|---|
| Control Plane | `server/` | HTTP API, регистрация агентов, очередь заданий, расписание, метрики, CLI |
| Agent | `agent/` | enrollment, heartbeat, получение задания, запуск `ip_checker`, spool |
| Scanner | `ip_checker.go`, `diagnose.go` | TCP, TLS, HTTP-заглушка, скорость, rDNS, GeoIP, whois |
| Бот | `bot/` | локальный список IP, запуск `ip_checker`, отчёты, `/compare` |
| Хранилище | `pkg/db/` | PostgreSQL + TimescaleDB |
| Модели и API | `pkg/models/` | JSON-структуры, проверка заданий и результатов |

## Поток задания

`scan_jobs(queued)` → агент `GET /api/v1/agents/jobs` (leased) → `/start` (running) →
`ip_checker` → файл в spool → `/complete` → одна транзакция: `scans` + `results` → `completed`.
Повтор и защита от устаревшей попытки: `attempt_count`, lease 2 мин до старта и 60 мин после.

## Протокол

Enrollment по одноразовому токену, дальше Bearer-токен агента. Пути: `enroll`, `heartbeat`, `jobs`,
`jobs/{id}/start|complete|fail`, плюс `POST /api/v1/report`, которым штатный агент не пользуется.
Сервер отклоняет неизвестные поля JSON, поэтому новый агент несовместим со старым сервером.

## База данных

- Базовые `scans` и `results` создаются кодом (`initSchema`), остальное миграциями 001–003.
- Гипертаблицы: `results`, `agent_network_observations`. Retention и сжатия нет.
- Связь результата: `scan_jobs.scan_id` → `scans.agent_id` → `results.scan_id`.
- `results.time` — время приёма сервером, одно на весь отчёт.
- Разбор миграций делит SQL по `;`, процедурные блоки не поддерживаются.

## Тесты и CI

GitHub Actions: `gofmt`, `vet`, `test -race` с TimescaleDB, сборка, образ бота, обучение модели,
сквозной сценарий (ручное и плановое задания, один агент), запуск compose.
Workflows Forgejo остаются; `deploy.yml` не доставляет `ip_checker`.

Не проверено: несколько агентов одновременно, обрыв связи и повторная отправка из spool
в сквозном сценарии, настоящий Telegram, настоящие блокировки.

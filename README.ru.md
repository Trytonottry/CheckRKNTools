# CheckRKNTools 🛡

[English](README.md) · [Русский](README.ru.md)

**Распределённая платформа сетевых измерений и диагностики для исследования аномалий доступности, сетевой фильтрации и возможного вмешательства DPI.**

Простого результата «доступно / недоступно» часто недостаточно. CheckRKNTools помогает определить этап, на котором нарушается соединение, и сопоставить измерения из независимых сетей. Один неудачный замер не доказывает намеренную блокировку: выводы требуют подтверждения наблюдениями с нескольких точек.

[![CI](https://github.com/Trytonottry/CheckRKNTools/actions/workflows/ci.yml/badge.svg)](https://github.com/Trytonottry/CheckRKNTools/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-PolyForm--Noncommercial-1.0.0-orange.svg)](LICENSE)

## Возможности

- TCP-, TLS- и HTTP-измерения, включая сравнение `crypto/tls` и uTLS с профилем Chrome 120.
- Вердикты по результатам повторных попыток рукопожатия.
- Контролируемые замеры пропускной способности для выявления возможного throttling.
- Сетевой контекст: reverse DNS, GeoIP, WHOIS и ASN.
- Распределённые измерения через центральный сервер и агентов в независимых сетях.
- PostgreSQL + TimescaleDB, сравнение точек наблюдения (`vantage_comparison`), Prometheus и Grafana.
- Telegram-бот для локальных проверок, отчётов и сравнения точек (`/compare`).
- Экспериментальный экспорт датасета и обучение модели.

## Архитектура

```text
ip_checker.go, diagnose.go, journal.go   сканер: пробы, вердикты, JSONL-журнал
server/                                  Control Plane: API, агенты, очередь, scheduler, метрики
agent/                                   агент: получение и выполнение заданий, отправка результатов
bot/                                     Telegram-бот с локальным запуском сканера
pkg/models, pkg/db                       модели, PostgreSQL и TimescaleDB
deploy/                                  Docker Compose, мониторинг, systemd units
scripts/                                 интеграционные и e2e-тесты
docs/                                    архитектура, ограничения и план развития
```

### Поток измерений

1. Control Plane создаёт задание.
2. Агент получает его по исходящему соединению, используя lease и номер попытки.
3. Сканер записывает прогресс и результаты в локальный JSONL journal/spool.
4. Агент отправляет отчёт серверу.
5. Сервер сохраняет данные и завершает задание в одной транзакции.

Каждый подходящий активный агент независимо проверяет полный назначенный набор целей. Это позволяет сравнивать результаты разных сетей. Агентам не нужны входящие публичные порты.

## Быстрый старт: сборка

Требуется версия Go из `go.mod`. Для серверной и распределённой функциональности также нужны PostgreSQL с TimescaleDB.

```bash
git clone https://github.com/Trytonottry/CheckRKNTools.git
cd CheckRKNTools

go mod download
go mod verify

go build -mod=readonly -o ip_checker .
go build -mod=readonly -o rkn_bot ./bot
go build -mod=readonly -o checkrkn-server ./server
go build -mod=readonly -o checkrkn-agent ./agent
```

Для воспроизводимой сборки используйте прямые команды Go. Цели Makefile, зависящие от `deps`, запускают `go mod tidy` и могут изменять `go.mod` и `go.sum`.

Проверка справки сканера:

```bash
./ip_checker -h
```

## Control Plane и агенты

Создайте конфигурацию сервера:

```bash
cp config.example.yaml config.yaml
chmod 600 config.yaml
```

Укажите как минимум `database.url`. Для удалённых агентов задайте `server.public_url` — HTTPS-адрес reverse proxy. API рекомендуется оставить на localhost за Caddy, Nginx или другим TLS reverse proxy.

Запуск сервера:

```bash
./checkrkn-server -config config.yaml
```

Создание одноразового токена регистрации:

```bash
./checkrkn-server enroll create --config config.yaml --name network-node-01 --ttl 30m
```

Настройте агент на основе `deploy/agent-config.example.yaml`: задайте URL сервера, имя агента, пути к token/state/spool и абсолютный путь к `ip_checker`.

```bash
./checkrkn-agent -config /etc/checkrkntools-agent/agent.yaml
```

Для установки через systemd, управления учётными данными и регистрации см. [руководство по реестру агентов](docs/AGENT_REGISTRY.md).

### Создание заданий

Подготовьте файл с IP-целями, которые разрешено измерять. Политика заданий — default-deny: перед созданием задания добавьте allowlist-правила для всех IP/доменов, которые должны быть разрешены. Пример синтаксиса (замените значение на реальный диапазон, на измерение которого у вас есть разрешение):

```bash
./checkrkn-server allowlist add --config config.yaml \
  --kind cidr --value YOUR_AUTHORIZED_CIDR --action allow \
  --list lab --by operator --provenance "authorized lab range"
./checkrkn-server allowlist list --config config.yaml
```

Импорт датасета не создаёт разрешения на сканирование. Чтобы создать отдельное задание для каждого подходящего активного агента:

```bash
./checkrkn-server jobs create --config config.yaml \
  --file ips.txt --profile standard --ports 443 --domain youtube.com
```

Для одного конкретного агента добавьте `--agent-id AGENT_UUID`. Для назначения одному произвольному подходящему агенту используйте `--any`.

Просмотр заданий:

```bash
./checkrkn-server jobs list --config config.yaml --limit 50
```

Подробнее: [Distributed Scan Jobs](docs/DISTRIBUTED_JOBS.md).

## Docker Compose

Стек Compose включает TimescaleDB и сервисы мониторинга:

```bash
cd deploy
cp env.example .env
# Укажите секреты в .env
docker compose up -d
```

Необязательный профиль Telegram-бота:

```bash
docker compose --profile bot up -d --build
```

Grafana по умолчанию доступна на `http://127.0.0.1:3000`. Адрес метрик сервера задаётся через `server.metrics_listen_addr`.

## Вердикты

| Вердикт | Наблюдаемое условие |
|---|---|
| `OK` | Аномалия не обнаружена |
| `UNREACHABLE` / `PORT_CLOSED` | TCP-соединение не установлено / порт явно отказал |
| `SNI_BLOCK_SUSPECTED` | С целевым SNI соединение не проходит, а с контрольным значением проходит |
| `TLS_FINGERPRINT_SUSPECTED` | Результаты отличаются для проверенных ClientHello-профилей |
| `TLS_BLOCK_SUSPECTED` | TCP доступен, но проверенные TLS-рукопожатия не завершились |
| `TLS_UNAVAILABLE` | Сервер отвечает, но TLS-согласование не завершено |
| `HTTP_BLOCKPAGE` | Получен HTTP 451 или распознана страница блокировки |
| `UNSTABLE` | Наблюдаются потери пакетов или высокий TCP jitter |

Вердикты `*_SUSPECTED` являются эвристическими. Сопоставляйте данные нескольких агентов через `/compare` в боте, `checkrkn-server analyze vantage` или Grafana.

## Сырые наблюдения и методика

Для результатов сохраняются время измерения на агенте (`observed_at`), версия методики (`methodology_version`) и JSONB `observations` с отдельными деталями некоторых проб, включая исходы TLS-попыток, HTTP-статус и параметры замера скорости. Это пока не универсальная схема для всех будущих протоколов.

## Пропускная способность

Для замера задаются `speed_url` (тестовый файл через целевой домен) и `speed_control_url` (контрольный endpoint). Текущая эвристика помечает результат, если скорость ниже 25% контрольного значения и одновременно ниже 10 Мбит/с. Используется лучший из трёх замеров. Проверка выполняется один раз на запуск сканера, а не для каждого IP.

## Датасеты и экспериментальная ML-модель

Импорт датасетов реализован: поддерживаются pinned upstream adapters, нормализация IP/CIDR/domain, provenance manifest, PostgreSQL snapshots, автоматическое обновление и diff между версиями. Подробности и примеры импорта: `docs/AI/DATASET-PERSISTENCE.md` и `README.md`.

Обучение ML-модели остаётся экспериментальным:

```bash
pip install -r requirements-ml.txt
python train_model.py reports/ml_dataset.csv
```

Метки формируются на основе вердиктов самого CheckRKNTools и не являются независимой эталонной разметкой. Корреляция датасетов с измерениями (Stage 7) ещё не реализована.

## Безопасность и ответственное использование

- Telegram-бот отвечает только пользователям из `telegram.admins`.
- Сканер запускает дочерние процессы через аргументы, без формирования shell-команд.
- Не помещайте `config.yaml` в Git; ограничивайте права доступа и не раскрывайте токены.
- Ограничивайте объём измерений, параллелизм и таймауты.
- Проверяйте только системы и сети, на измерения которых у вас есть разрешение.

## Тестирование и CI

GitHub Actions выполняет проверку форматирования, `go vet`, race-enabled Go tests, сборку, проверку Compose, сборку образа бота, smoke test обучения модели, два E2E-сценария и проверку готовности сервисов мониторинга.

- `scripts/e2e.sh` — сервер, агент, сканер, ручные и плановые задания, метрики.
- `scripts/e2e_resume.sh` — два агента, перезапуск сервера и сценарии восстановления через локальный журнал.

Локальные команды:

```bash
go test -mod=readonly ./...
go test -mod=readonly -race ./...
go vet -mod=readonly ./...
```

## Состояние проекта и ограничения

Распределённая основа — реестр агентов, очередь заданий, lease/fencing, JSONL journal/spool, повторная отправка и восстановление — реализована и покрыта CI. Типизированные TCP- и HTTP-наблюдения формируются сканером, валидируются и сохраняются в `results.observations` рядом с legacy-полями. Метаданные TLS handshake (версия, cipher suite, ALPN) пока не выделяются в отдельное typed observation.

Остаются следующие ограничения:

- Telegram-бот запускает сканер локально и не использует распределённую очередь.
- В Linux агент запускает сканер в отдельной process group и использует parent-death signal: при завершении или принудительном убийстве агента дочерний сканер также завершается. На non-Linux используется стандартная отмена дочернего процесса без эквивалентной гарантии для всей process group.
- Allowlist поддерживает IP, CIDR и доменные правила; политика default-deny применяется на сервере при создании задания и повторно агентом перед запуском. Domain rule разрешает hostname; отдельное разрешение каждого IP за CDN не требуется.
- Capability negotiation реализован: агенты объявляют поддерживаемые типы проб, сервер фильтрует выдачу заданий. Сейчас зарегистрирован только `tcp_tls`.
- Typed TCP/HTTP observations сохраняются; typed TLS handshake metadata пока не реализованы.
- DNS-, UDP- и QUIC/HTTP3-пробы как распределённые типы заданий ещё не реализованы.
- Dataset ingestion, provenance, PostgreSQL snapshots, automatic refresh и diff реализованы; корреляция датасетов с измерениями (Stage 7) ещё не реализована.
- Обучение ML-модели остаётся экспериментальным; метки, полученные из собственных вердиктов сканера, не являются независимой ground truth.

Target allowlist: `docs/INSTALL.md` и `docs/RELEASE-READINESS.md`. Подробности архитектуры и статуса: [Architecture status](docs/ARCHITECTURE_AUDIT.md), [Module gap analysis](docs/MODULE_GAP_ANALYSIS.md), [Implementation plan](docs/IMPLEMENTATION_PLAN.md).

## Участие в разработке

Приветствуются изменения кода, методологии измерений, тестов, инфраструктуры и документации. Перед pull request прочитайте [CONTRIBUTING.md](CONTRIBUTING.md).

## Лицензия

PolyForm Noncommercial License 1.0.0. Коммерческое использование запрещено без отдельной письменной коммерческой лицензии от правообладателя. Лицензия отдельно разрешает определённые виды использования благотворительными, образовательными, публичными исследовательскими, организациями общественной безопасности или здравоохранения, экологическими и государственными учреждениями. Это лицензия на доступный исходный код (source-available), а не одобренная OSI open-source-лицензия. Полный текст: [LICENSE](LICENSE).

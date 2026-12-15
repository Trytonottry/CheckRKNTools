# CheckRKNTools 🛡

**Инструмент для диагностики сетевых блокировок и мониторинга доступности с нескольких точек наблюдения.**

Простого «доступно/недоступно» недостаточно: провайдеры сочетают ТСПУ, белые списки, DPI по SNI и анализ отпечатков TLS. Инструмент помогает увидеть, **на каком слое** обрывается соединение, и сравнить результаты разных сетей. Выводы об источнике блокировки делаются только при сопоставлении наблюдений нескольких точек, а не по одному замеру.

[![CI](https://github.com/Trytonottry/CheckRKNTools/actions/workflows/ci.yml/badge.svg)](https://github.com/Trytonottry/CheckRKNTools/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

## Возможности

- Проверка TCP, TLS (стандартный `crypto/tls` и uTLS Chrome 120), HTTP-заглушек блокировки.
- Вердикт по каждой цели (таблица ниже), три попытки рукопожатия и большинство голосов.
- Замер скорости с контролем: выявление искусственного замедления.
- OSINT: reverse DNS, GeoIP, whois, ASN.
- Распределённая работа: сервер, агенты в разных сетях, задания, расписание.
- Хранение в TimescaleDB, сравнение точек наблюдения (`vantage_comparison`), Grafana и Prometheus.
- Telegram-бот: проверки, отчёты, `/compare`.
- Экспорт датасета для обучения модели (экспериментально).

## Архитектура

```text
ip_checker.go, diagnose.go, journal.go   сканер: пробы, вердикты, журнал JSONL
server/                                  Control Plane: API, реестр агентов, задания, планировщик, метрики
agent/                                   агент: получает задания, запускает сканер, доставляет результат
bot/                                     Telegram-бот
pkg/models, pkg/db                       модели и работа с PostgreSQL/TimescaleDB, миграции
deploy/                                  docker-compose, Grafana, Prometheus, systemd-юниты
scripts/                                 e2e-проверки
docs/                                    документация и план развития
```

Поток данных: сервер ставит задание → агент забирает его (аренда, номер попытки) → сканер пишет результаты построчно в `<spool>/<job>.partial.jsonl` → готовый отчёт сохраняется в локальный spool → отправка на сервер → одна транзакция записывает `scans`, `results` и закрывает задание. Каждый активный агент проверяет весь набор целей сам, поэтому сети можно сравнивать.

## Быстрый старт

Нужны Go (версия из `go.mod`) и PostgreSQL с TimescaleDB.

```bash
git clone https://github.com/Trytonottry/CheckRKNTools
cd CheckRKNTools
make deps && make build-all
cp config.example.yaml config.yaml && chmod 600 config.yaml   # задайте database.url, telegram.token, telegram.admins
```

Быстрая проверка в терминале без базы и сервера: `make run-quick`. Бот: `make bot`; затем в Telegram `/start`, `/add 8.8.8.8`, `/check`.

### Сервер и агенты

```bash
./checkrkn-server -config config.yaml                        # сервер
./checkrkn-server enroll create --name my-agent              # одноразовый токен для агента
./agent -config deploy/agent-config.yaml                     # агент (после настройки enrollment)
./checkrkn-server jobs create --file ips.txt --profile standard --domain youtube.com
./checkrkn-server jobs list
```

- `jobs create` без `--agent-id` создаёт **по заданию на каждого активного агента**, который выходил на связь за последние 24 часа. Для одного произвольного агента добавьте `--any`; для конкретного — `--agent-id`.
- Если агент или его сеть упали посреди задания, после перезапуска он получает то же задание и дорабатывает только неизмеренные цели.
- Сервер принимает отчёты с неизвестными полями, поэтому новый агент работает со старым сервером; всё равно обновляйте сервер первым.
- Подробности: [`docs/AGENT_REGISTRY.md`](docs/AGENT_REGISTRY.md), [`docs/DISTRIBUTED_JOBS.md`](docs/DISTRIBUTED_JOBS.md).

### Docker

```bash
cd deploy && cp env.example .env     # задайте пароли
docker compose up -d                 # TimescaleDB, Grafana, Prometheus
docker compose --profile bot up -d --build
```

Grafana: http://127.0.0.1:3000, дашборд CheckRKNTools. Метрики сервера включаются `server.metrics_listen_addr`.

## Вердикты

| Вердикт | Что наблюдалось |
|---|---|
| `OK` | аномалий нет |
| `UNREACHABLE` / `PORT_CLOSED` | TCP не устанавливается / порт отвечает отказом |
| `SNI_BLOCK_SUSPECTED` | с целевым SNI соединение обрывается, без него или с контрольным проходит |
| `TLS_FINGERPRINT_SUSPECTED` | обрывается только один из двух ClientHello (Go или Chrome 120) |
| `TLS_BLOCK_SUSPECTED` | TCP открыт, все варианты TLS обрываются |
| `TLS_UNAVAILABLE` | сервер отвечает, но TLS не устанавливается |
| `HTTP_BLOCKPAGE` | HTTP 451 или известная страница блокировки |
| `UNSTABLE` | потери или большой jitter TCP-соединения |

`*_SUSPECTED` — эвристика по одной сети. Подтверждайте сравнением агентов: `/compare` в боте, `checkrkn-server analyze vantage` или Grafana. SNI-проверки идут только на порту 443, проверка HTTP-заглушки — на портах 80 и 443.

### Сырые наблюдения и методика

В `results` рядом с вердиктом хранятся время измерения на агенте (`observed_at`), версия методики (`methodology_version`) и JSONB `observations` с исходами каждой TLS-попытки, HTTP-статусом и данными замера. Вердикт можно пересчитать заново, когда правила изменятся.

## Замедление по скорости

Задайте `speed_url` (файл через проверяемый домен) и `speed_control_url` (контроль). Замедлением считается скорость меньше 25% от контрольной и ниже 10 Мбит/с; берётся лучший из трёх замеров. Замер один на запуск, не на каждый IP. Адреса частных сетей запрещены.

## Датасет и модель (экспериментально)

```bash
pip install -r requirements-ml.txt && python train_model.py reports/ml_dataset.csv
```

Метки — вердикты самого чекера, а не независимое доказательство блокировки. Выделенный модуль конвертации данных из БД в обучающие датасеты запланирован (см. дорожную карту).

## Безопасность

- Бот отвечает только администраторам из `telegram.admins`.
- Сканер запускается через `exec.Command` с массивом аргументов, без оболочки.
- `config.yaml` в `.gitignore`; права `0600`. Токены не попадают в логи и ошибки Telegram.
- Целями могут быть только публичные IP; нагрузка ограничена пулом воркеров и таймаутами.
- Не проверяйте чужие сети и большие списки без согласия владельца агента.

## Проверка качества

CI (GitHub Actions) запускает gofmt, vet, тесты с TimescaleDB, сборку, два e2e-сценария и поднимает compose-стек:

- `scripts/e2e.sh` — сервер, агент, сканер, ручное и плановое задание, метрики;
- `scripts/e2e_resume.sh` — два агента, перезапуск сервера посреди задания, `kill -9` агента с продолжением по журналу. Целями служат адреса TEST-NET-3 (RFC 5737), на которых никто не отвечает.

## Состояние и дорожная карта

Этап 1 (клиент-сервер, агенты, TimescaleDB, журнал JSONL) реализован. Дальше по [`docs/IMPLEMENTATION_PLAN.md`](docs/IMPLEMENTATION_PLAN.md): единая модель наблюдений, импорт датасетов (01), пробы DNS/UDP/QUIC (02, 05), анализ протоколов (03), потоковый замер на собственном endpoint (04), allowlist (06), аналитика (07), затем этап 3 — локализация места блокировки по traceroute. Аудит и разрыв с замыслом: [`docs/ARCHITECTURE_AUDIT.md`](docs/ARCHITECTURE_AUDIT.md), [`docs/MODULE_GAP_ANALYSIS.md`](docs/MODULE_GAP_ANALYSIS.md).

Известные ограничения: бот пока проверяет в обход агентов; при `kill -9` агента дочерний процесс сканера может остаться и дописывать журнал до завершения; DNS-, UDP- и QUIC-проб ещё нет.

## Лицензия

MIT, см. LICENSE. Инструмент создан для понимания сетевой безопасности, а не для её нарушения.

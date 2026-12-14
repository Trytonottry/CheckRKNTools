# CheckRKNTools 🛡

**SOC-инструмент для реверс-инжиниринга механизмов сетевых блокировок, DPI-анализа и мониторинга доступности.**

> В условиях, когда провайдеры комбинируют ТСПУ, «белые списки», DPI по SNI и ИИ-детекцию отпечатков TLS (JA3/JA4), простого факта «доступно/недоступно» уже недостаточно. Этот инструмент отвечает на вопрос: **какой именно слой работает против вас, и как под него подстроиться.**

[![Go Version](https://img.shields.io/badge/Go-1.21+-00ADD8?logo=go)](https://go.dev/)
[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

---

## 🎯 Назначение

Инструмент создан для **исследования, мониторинга и анализа** актуальных механизмов блокировок:
- 🔍 Определение уровня блокировки (L3/L4, L7 SNI, JA3/JA4 fingerprint, HTTP-подмена).
- 📉 Выявление искусственного замедления (шейпинг, джиттер, потери пакетов).
- 🛡 Тестирование уязвимости к фингерпринтингу (сравнение `crypto/tls` vs `uTLS` Chrome 120).
- 🌍 Сбор OSINT-данных (Reverse DNS, GeoIP, Whois, ASN).
- 🗄 Сохранение временных рядов в **TimescaleDB** для долгосрочной аналитики и ML.
- 🤖 Интерактивный Telegram-бот с автоматической рассылкой отчётов.

---

## 🏗 Архитектура проекта

Проект имеет модульную структуру, готовую к масштабированию от локального монитора до распределённой системы с агентами-щупами:

```text
├── ip_checker.go              # Ядро: многопоточный чекер с uTLS и OSINT
├── pkg/
│   ├── models/                # Общие структуры данных (Report, ProbeResult)
│   └── db/                    # Работа с TimescaleDB и определение Source IP
├── bot/                       # Telegram-бот (демон, CLI-команды, планировщик)
├── server/                    # (Опционально) Центральный сервер для приёма отчётов
├── agent/                     # (Опционально) Легковесный щуп для запуска на разных провайдерах
├── .forgejo/workflows/        # CI/CD пайплайн для автоматической сборки
└── Makefile                   # Автоматизация сборки и запуска
```
## 🚀 Быстрый старт
### 1. Клонирование и зависимости
```bash
git clone https://git.alastor.lol/EVA_LCL/CheckRKNTools
cd CheckRKNTools
make deps
```
### 2. Настройка

```bash
cp config.example.yaml config.yaml
chmod 600 config.yaml
nano config.yaml
```

Укажите `telegram.token` (токен от @BotFather) и `telegram.admins` (числовые Telegram user ID). Параметры проверки, каталоги, расписание и подключение к TimescaleDB также задаются в этом файле. Реальный `config.yaml` игнорируется Git.

### 3. Сборка
```bash
make build-all
```

### 4. Запуск
#### Вариант А: Быстрый тест чекера в терминале
```bash
make run-quick
```

#### Вариант А: Быстрый тест чекера в терминале
```bash
make bot
```

После запуска напишите боту /start, добавьте IP через /add 8.8.8.8 и запустите проверку командой /check.

## 📊 Аналитика и Машинное обучение
Инструмент сохраняет все замеры в TimescaleDB (гипертаблица results), что позволяет:

Строить дашборды в Grafana (тренды задержек, карты блокировок по ASN).
Экспортировать размеченный датасет (ml_dataset.csv) для обучения моделей классификации типов блокировок (Random Forest, XGBoost) на основе признаков: latency, jitter, packet_loss, asn.

## 🔒 Безопасность
Whitelist: Бот отвечает только на команды из списка TG_ADMINS.
Безопасный exec: Запуск чекера осуществляется через exec.Command с массивом аргументов, что исключает Shell Injection.
Атомарная запись: Файл ips.txt обновляется атомарно (через временный файл и rename), что предотвращает повреждение данных при параллельных записях.
Конфиденциальность: реальный config.yaml добавлен в .gitignore; ограничьте доступ к нему правами 0600. В репозитории хранится только config.example.yaml без секретов.

## 📄 Лицензия
MIT License. См. файл LICENSE.

<div align="center">

Сделано для понимания сетевой безопасности, а не для её нарушения. 🕊
</div>

## Distributed agents and scan jobs

The project includes a Control Plane, Agent Registry, enrollment, heartbeat, and distributed scan
job execution. See [`docs/AGENT_REGISTRY.md`](docs/AGENT_REGISTRY.md) for agent registration and
[`docs/DISTRIBUTED_JOBS.md`](docs/DISTRIBUTED_JOBS.md) for job creation, execution, retry/lease
semantics, scheduled runs, and the local result spool.

Create a manual job from the server host:

```bash
./checkrkn-server jobs create \
  --config config.yaml \
  --file ips.txt \
  --profile standard \
  --ports 443 \
  --domain youtube.com

./checkrkn-server jobs list --config config.yaml
```

The agent polls for jobs, runs the existing `ip_checker` binary with an argument array (without a
shell), persists the completed report in a private local spool, then submits it to the server. The
server writes the scan and its measurements to TimescaleDB in one transaction. Completion requests
are idempotent and fenced by the job attempt number.

The optional server-side scheduler is disabled by default. Enable `job_scheduler.enabled` in
`config.yaml` to enqueue jobs for recently seen active agents at the configured UTC times.

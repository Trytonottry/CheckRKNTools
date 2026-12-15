#!/usr/bin/env bash
set -euo pipefail

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$PROJECT_DIR"
CONFIG_FILE="${1:-config.yaml}"

if [[ ! -r "$CONFIG_FILE" ]]; then
  echo "[$(date -Is)] Config not found or unreadable: $CONFIG_FILE" >&2
  exit 1
fi

mkdir -p reports logs

# Защита от параллельных запусков
exec 9>/tmp/checkrkntools.lock
if ! flock -n 9; then
  echo "[$(date -Is)] Уже выполняется, выходим"
  exit 0
fi

echo "[$(date -Is)] === Старт проверки ==="
# Собираем, если бинарников нет или исходники новее
if [[ ! -x ./ip_checker || ip_checker.go -nt ./ip_checker || diagnose.go -nt ./ip_checker ]]; then
  go build -ldflags="-s -w" -o ip_checker .
fi
if [[ ! -x ./rkn_bot || -n "$(find bot -name '*.go' -newer ./rkn_bot 2>/dev/null)" ]]; then
  go build -ldflags="-s -w" -o rkn_bot ./bot
fi

# Проверка + рассылка; интервалом управляет cron/systemd timer.
./rkn_bot -config "$CONFIG_FILE" -notify -interval 0
# Ротация: удаляем отчёты старше 30 дней
find reports -name 'report-*.json' -mtime +30 -delete 2>/dev/null || true

# Ротация лога чекера (оставляем последние 2000 строк)
if [[ -f reports/checker.log ]]; then
  tail -n 2000 reports/checker.log > reports/checker.log.tmp && mv reports/checker.log.tmp reports/checker.log
fi

echo "[$(date -Is)] === Готово ==="


BINARY_NAME=ip_checker
BOT_NAME=rkn_bot
SERVER_NAME=checkrkn-server
AGENT_NAME=checkrkn-agent
GO_FILES=ip_checker.go

.PHONY: all build deps build-bot build-server build-agent build-all run-full run-quick bot server agent notify install-cron install-systemd clean help

all: build

# 1. Зависимости
deps:
	@echo "📦 Установка Go-зависимостей..."
	@go mod tidy

# 2. Сборка чекера
build: deps
	@echo "🔨 Сборка $(BINARY_NAME)..."
	@go build -ldflags="-s -w" -o $(BINARY_NAME) $(GO_FILES)
	@echo "✅ Собрано"

# 3. Сборка бота
build-bot: deps
	@echo "🤖 Сборка $(BOT_NAME)..."
	@go build -ldflags="-s -w" -o $(BOT_NAME) ./bot
	@echo "✅ Собрано"

# 4. Сборка центрального сервера и клиентского агента
build-server: deps
	@echo "🖥️  Сборка $(SERVER_NAME)..."
	@go build -ldflags="-s -w" -o $(SERVER_NAME) ./server
	@echo "✅ Собрано"

build-agent: deps
	@echo "📡 Сборка $(AGENT_NAME)..."
	@go build -ldflags="-s -w" -o $(AGENT_NAME) ./agent
	@echo "✅ Собрано"

# 5. Сборка всего
build-all: build build-bot build-server build-agent

# 5. Запуски чекера
run-full: build
	@./$(BINARY_NAME) -file ips.txt -ports 443 -dpi -domain "youtube.com" -throttle -whois -o report.json

run-quick: build
	@./$(BINARY_NAME) -file ips.txt -ports 443 -dpi -domain "youtube.com" -throttle

# 6. Управление приложениями
bot: build-bot
	@./$(BOT_NAME) -config config.yaml

server: build-server
	@./$(SERVER_NAME) -config config.yaml

agent: build-agent
	@./$(AGENT_NAME) -config deploy/agent-config.yaml

notify: build-all
	@./scripts/check_and_notify.sh

# 7. Установка расписания
install-cron: build-all
	@( crontab -l 2>/dev/null | grep -v check_and_notify.sh; \
	   echo "0 */12 * * * cd $$(pwd) && ./scripts/check_and_notify.sh >> logs/cron.log 2>&1" ) | crontab -
	@echo "✅ Cron установлен"; crontab -l | tail -3

install-systemd: build-all
	@sudo cp deploy/checkrkn-*.service deploy/checkrkn-*.timer /etc/systemd/system/ 2>/dev/null || true
	@sudo systemctl daemon-reload
	@sudo systemctl enable --now checkrkn-bot.service checkrkn-check.timer 2>/dev/null || true
	@if [ -f /etc/checkrkntools/config.yaml ]; then sudo systemctl enable --now checkrkn-server.service; fi
	@systemctl list-timers 'checkrkn-*' 2>/dev/null || true

# 8. Очистка и помощь
clean:
	@echo "🧹 Очистка..."
	@rm -f $(BINARY_NAME) $(BOT_NAME) $(SERVER_NAME) $(AGENT_NAME) report.json
	@echo "✅ Очищено"

help:
	@echo "Доступные команды:"
	@echo "  make build         - собрать чекер"
	@echo "  make build-bot     - собрать Telegram-бота"
	@echo "  make build-server  - собрать API-сервер"
	@echo "  make build-agent   - собрать клиентский агент"
	@echo "  make build-all     - собрать всё"
	@echo "  make run-full      - полный анализ с сохранением в report.json"
	@echo "  make run-quick     - быстрый анализ"
	@echo "  make bot           - запустить Telegram-бота"
	@echo "  make server        - запустить API-сервер"
	@echo "  make agent         - запустить клиентский агент"
	@echo "  make notify        - разовый запуск проверки и рассылки"
	@echo "  make install-cron  - установить задачу в crontab"
	@echo "  make clean         - удалить бинарники"

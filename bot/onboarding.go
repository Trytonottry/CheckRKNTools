package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ip_checker/pkg/db"
)

const (
	publicEnrollmentTTL = 30 * time.Minute
	publicAgentLimit    = 3
)

const onboardingHelpText = `🛡 <b>CheckRKNTools — подключение компьютера или сервера</b>

<b>1. Создайте подключение</b>
Отправьте боту команду, заменив имя на удобное:
<code>/connect my-home-server</code>

Бот пришлёт одноразовый код и готовую команду установки.

<b>2. Установите агент на Linux</b>
Поддерживаются Linux amd64 (обычные ПК/серверы) и arm64 (например, Raspberry Pi и Orange Pi). Нужны systemd и пакеты curl, tar, sha256sum, Python 3.

Скопируйте команду из ответа бота в терминал. Установщик скачает последнюю версию, проверит контрольную сумму, создаст отдельного системного пользователя и настроит автозапуск. Когда появится запрос, вставьте одноразовый код — ввод скрыт.

<b>3. Проверьте подключение</b>
Отправьте боту /agents. У нового узла появится статус и время последнего подключения.

<b>Управление</b>
/agents — список ваших узлов
<code>/agent-revoke AGENT_ID</code> — отключить узел

На один аккаунт можно подключить до 3 узлов. Код действует 30 минут и используется один раз. Не публикуйте его и не отправляйте другим людям.`

func (b *Bot) handleAgentCommand(ctx context.Context, m *Message, command string, args []string) {
	if b.db == nil {
		b.reply(ctx, m, "Регистрация агентов временно недоступна: серверная БД не настроена.")
		return
	}
	switch command {
	case "connect":
		b.cmdConnectAgent(ctx, m, args)
	case "agents":
		b.cmdOwnedAgents(ctx, m)
	case "agent-revoke":
		b.cmdRevokeOwnedAgent(ctx, m, args)
	}
}

func (b *Bot) cmdConnectAgent(ctx context.Context, m *Message, args []string) {
	if len(args) != 1 || len(args[0]) > 63 {
		b.reply(ctx, m, "Использование: <code>/connect my-home-server</code>\nИмя: 1–63 символа, латиница, цифры, точка, дефис или подчёркивание.")
		return
	}
	token, err := b.db.CreateEnrollmentTokenForOwner(ctx, args[0], m.From.ID, publicEnrollmentTTL)
	if err != nil {
		switch {
		case err == db.ErrAgentLimitReached:
			b.reply(ctx, m, fmt.Sprintf("Достигнут лимит: не более %d активных или ожидающих регистрации агентов на аккаунт.", publicAgentLimit))
		case err == db.ErrAgentNameAlreadyUsed, err == db.ErrEnrollmentPending:
			b.reply(ctx, m, "Это имя уже занято или для него уже выпущен действующий токен. Выберите другое имя.")
		case err == db.ErrInvalidAgentName:
			b.reply(ctx, m, "Недопустимое имя. Используйте 1–64 символа: латиницу, цифры, точку, дефис или подчёркивание.")
		default:
			b.reply(ctx, m, "Не удалось создать токен регистрации. Попробуйте позже.")
		}
		return
	}

	b.reply(ctx, m, fmt.Sprintf(`<b>Токен регистрации создан</b>

Узел: <code>%s</code>
Срок действия: <b>30 минут</b>
Истекает: <code>%s UTC</code>

<code>%s</code>

Токен показывается только один раз. Не публикуйте его и не отправляйте третьим лицам.

<b>Скопируйте команду целиком и выполните в терминале Linux:</b>\n<pre><code>curl -fsSL https://raw.githubusercontent.com/Trytonottry/CheckRKNTools/master/scripts/install-agent.sh -o /tmp/checkrkn-install-agent.sh && sudo bash /tmp/checkrkn-install-agent.sh --server-url https://api.alastor.lol --name %s; rm -f /tmp/checkrkn-install-agent.sh</code></pre>\nУстановщик попросит одноразовый токен. Вставьте код из этого сообщения — символы не будут отображаться. Дождитесь сообщения об успешном запуске службы, затем отправьте /agents.

После успешной регистрации токен больше не нужен. Статус узла: /agents`,
		esc(token.Name), token.ExpiresAt.UTC().Format("2006-01-02 15:04:05"), esc(token.Token), esc(token.Name)))
}

func (b *Bot) cmdOwnedAgents(ctx context.Context, m *Message) {
	agents, err := b.db.ListOwnedAgents(ctx, m.From.ID)
	if err != nil {
		b.reply(ctx, m, "Не удалось получить список агентов.")
		return
	}
	if len(agents) == 0 {
		b.reply(ctx, m, "У вас пока нет агентов. Подключить узел: <code>/connect my-home-server</code>")
		return
	}
	var out strings.Builder
	out.WriteString(fmt.Sprintf("<b>Ваши агенты: %d/%d</b>\n\n", len(agents), publicAgentLimit))
	for _, agent := range agents {
		lastSeen := "ещё не подключался"
		if agent.LastSeenAt != nil {
			lastSeen = agent.LastSeenAt.UTC().Format("2006-01-02 15:04:05 UTC")
		}
		out.WriteString(fmt.Sprintf("• <b>%s</b> — %s\n", esc(agent.Name), esc(agent.Status)))
		if agent.Hostname != "" || agent.OS != "" || agent.Arch != "" {
			out.WriteString(fmt.Sprintf("  <code>%s %s/%s</code>\n", esc(agent.Hostname), esc(agent.OS), esc(agent.Arch)))
		}
		out.WriteString(fmt.Sprintf("  Последний heartbeat: <code>%s</code>\n  ID: <code>%s</code>\n\n", esc(lastSeen), esc(agent.ID)))
	}
	out.WriteString("Отозвать: <code>/agent-revoke AGENT_ID</code>")
	b.reply(ctx, m, out.String())
}

func (b *Bot) cmdRevokeOwnedAgent(ctx context.Context, m *Message, args []string) {
	if len(args) != 1 {
		b.reply(ctx, m, "Использование: <code>/agent-revoke AGENT_ID</code>\nID можно посмотреть командой /agents.")
		return
	}
	if err := b.db.RevokeOwnedAgent(ctx, m.From.ID, args[0]); err != nil {
		if err == db.ErrAgentNotFound {
			b.reply(ctx, m, "Агент не найден, уже отозван или не принадлежит вашему аккаунту.")
			return
		}
		b.reply(ctx, m, "Не удалось отозвать агента.")
		return
	}
	b.reply(ctx, m, "Агент отозван. Его credential больше не принимается сервером.")
}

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

const onboardingHelpText = `🛡 <b>CheckRKNTools — подключение агента</b>

Чтобы добавить узел:
<code>/connect my-home-server</code>

Список ваших узлов: /agents
Отозвать узел: <code>/agent-revoke &lt;agent-id&gt;</code>

Токен одноразовый, действует 30 минут. Передавайте его только своему агенту.`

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
	if len(args) != 1 {
		b.reply(ctx, m, "Использование: <code>/connect my-home-server</code>\nИмя: 1–64 символа, латиница, цифры, точка, дефис или подчёркивание.")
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

На Linux выполните:\n<code>curl -fsSLO https://raw.githubusercontent.com/Trytonottry/CheckRKNTools/master/scripts/install-agent.sh</code>\n<code>sudo bash install-agent.sh --server-url https://api.alastor.lol --name %s</code>\nВставьте токен в интерактивный запрос установщика.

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

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ip_checker/pkg/db"
)

const (
	enrollmentTTL = 30 * time.Minute
	agentLimit    = 3
	telegramAPI   = "https://api.telegram.org"
)

const helpText = `<b>CheckRKNTools — подключение агента</b>

<code>/connect my-home-server</code> — создать одноразовый токен и получить команду установки.
<code>/agents</code> — список ваших агентов.
<code>/agent-revoke AGENT_ID</code> — отозвать свой агент.

Поддерживаются Linux amd64 и arm64 с systemd. Токен действует 30 минут и используется один раз. На один Telegram-аккаунт разрешено до трёх активных или ожидающих регистрации агентов.

Команды доступны только в личном чате с ботом.`

type telegramUser struct {
	ID int64 `json:"id"`
}

type telegramChat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type telegramMessage struct {
	From *telegramUser `json:"from"`
	Chat telegramChat `json:"chat"`
	Text string        `json:"text"`
}

type telegramUpdate struct {
	UpdateID int64            `json:"update_id"`
	Message  *telegramMessage `json:"message"`
}

type telegramResponse struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	Description string          `json:"description"`
	ErrorCode   int             `json:"error_code"`
}

type telegramClient struct {
	token  string
	client *http.Client
}

func newTelegramClient(token string) *telegramClient {
	return &telegramClient{
		token: token,
		client: &http.Client{Timeout: 65 * time.Second},
	}
}

func (t *telegramClient) call(ctx context.Context, method string, values url.Values, target any) error {
	endpoint := telegramAPI + "/bot" + t.token + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(values.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := t.client.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return fmt.Errorf("Telegram transport: %w", urlErr.Err)
		}
		return fmt.Errorf("Telegram transport: %w", err)
	}
	defer resp.Body.Close()

	var result telegramResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return fmt.Errorf("decode Telegram response: %w", err)
	}
	if !result.OK {
		return fmt.Errorf("Telegram %s failed (HTTP %d, API %d): %s", method, resp.StatusCode, result.ErrorCode, result.Description)
	}
	if target != nil {
		if err := json.Unmarshal(result.Result, target); err != nil {
			return fmt.Errorf("decode Telegram %s result: %w", method, err)
		}
	}
	return nil
}

func (t *telegramClient) getUpdates(ctx context.Context, offset int64) ([]telegramUpdate, error) {
	values := url.Values{
		"offset":         {strconv.FormatInt(offset, 10)},
		"timeout":        {"50"},
		"allowed_updates": {`["message"]`},
	}
	var updates []telegramUpdate
	if err := t.call(ctx, "getUpdates", values, &updates); err != nil {
		return nil, err
	}
	return updates, nil
}

func (t *telegramClient) sendMessage(ctx context.Context, chatID int64, message string) error {
	values := url.Values{
		"chat_id":                  {strconv.FormatInt(chatID, 10)},
		"text":                     {message},
		"parse_mode":               {"HTML"},
		"disable_web_page_preview": {"true"},
	}
	return t.call(ctx, "sendMessage", values, nil)
}

type onboardingBot struct {
	tg *telegramClient
	db *db.TSDBStore
}

func main() {
	token := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if token == "" || databaseURL == "" {
		log.Fatal("TELEGRAM_BOT_TOKEN and DATABASE_URL must be set")
	}

	store, err := db.NewTSDBStoreWithoutMigrations(databaseURL)
	if err != nil {
		log.Fatalf("database connection failed: %v", err)
	}
	defer store.Close()

	bot := &onboardingBot{tg: newTelegramClient(token), db: store}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Println("CheckRKNTools onboarding bot started")
	bot.poll(ctx)
	log.Println("CheckRKNTools onboarding bot stopped")
}

func (b *onboardingBot) poll(ctx context.Context) {
	var offset int64
	for ctx.Err() == nil {
		updates, err := b.tg.getUpdates(ctx, offset)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("Telegram polling failed: %v", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		for _, update := range updates {
			offset = update.UpdateID + 1
			if update.Message != nil {
				b.handleMessage(ctx, update.Message)
			}
		}
	}
}

func (b *onboardingBot) handleMessage(ctx context.Context, message *telegramMessage) {
	if message == nil || message.From == nil || message.From.ID <= 0 || message.Chat.Type != "private" {
		return
	}
	fields := strings.Fields(message.Text)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return
	}
	command := strings.TrimPrefix(fields[0], "/")
	if at := strings.IndexByte(command, '@'); at >= 0 {
		command = command[:at]
	}
	args := fields[1:]

	var response string
	switch command {
	case "start", "help":
		response = helpText
	case "connect":
		response = b.connect(ctx, message.From.ID, args)
	case "agents":
		response = b.agents(ctx, message.From.ID)
	case "agent-revoke":
		response = b.revoke(ctx, message.From.ID, args)
	default:
		return
	}
	if err := b.tg.sendMessage(ctx, message.Chat.ID, response); err != nil {
		log.Printf("Telegram sendMessage failed: %v", err)
	}
}

func (b *onboardingBot) connect(ctx context.Context, ownerID int64, args []string) string {
	if len(args) != 1 {
		return "Использование: <code>/connect my-home-server</code>"
	}
	token, err := b.db.CreateEnrollmentTokenForOwner(ctx, args[0], ownerID, enrollmentTTL)
	if err != nil {
		switch {
		case errors.Is(err, db.ErrAgentLimitReached):
			return fmt.Sprintf("Лимит достигнут: не более %d активных или ожидающих регистрации агентов.", agentLimit)
		case errors.Is(err, db.ErrAgentNameAlreadyUsed), errors.Is(err, db.ErrEnrollmentPending):
			return "Это имя уже занято или для него уже выпущен токен. Выберите другое."
		case errors.Is(err, db.ErrInvalidAgentName):
			return "Недопустимое имя. Используйте 1–64 символа: латиницу, цифры, точку, дефис или подчёркивание."
		default:
			log.Printf("create enrollment token failed for Telegram account %d: %v", ownerID, err)
			return "Не удалось создать токен регистрации. Попробуйте позже."
		}
	}

	name := html.EscapeString(token.Name)
	rawToken := html.EscapeString(token.Token)
	expires := token.ExpiresAt.UTC().Format("2006-01-02 15:04:05")
	return fmt.Sprintf(`<b>Токен регистрации создан</b>

Узел: <code>%s</code>
Срок действия: <b>30 минут</b>
Истекает: <code>%s UTC</code>

<code>%s</code>

Токен показывается один раз. Не публикуйте его и не отправляйте третьим лицам.

<b>Команда установки Linux:</b>
<pre><code>curl -fsSL https://raw.githubusercontent.com/Trytonottry/CheckRKNTools/master/scripts/install-agent.sh -o /tmp/checkrkn-install-agent.sh && sudo bash /tmp/checkrkn-install-agent.sh --server-url https://api.alastor.lol --name %s; rm -f /tmp/checkrkn-install-agent.sh</code></pre>
Установщик запросит токен скрытым вводом. После установки проверьте подключение командой /agents.`, name, expires, rawToken, name)
}

func (b *onboardingBot) agents(ctx context.Context, ownerID int64) string {
	agents, err := b.db.ListOwnedAgents(ctx, ownerID)
	if err != nil {
		log.Printf("list agents failed for Telegram account %d: %v", ownerID, err)
		return "Не удалось получить список агентов."
	}
	if len(agents) == 0 {
		return "У вас пока нет агентов. Подключить узел: <code>/connect my-home-server</code>"
	}

	var out strings.Builder
	fmt.Fprintf(&out, "<b>Ваши агенты: %d/%d</b>\n\n", len(agents), agentLimit)
	for _, agent := range agents {
		lastSeen := "ещё не подключался"
		if agent.LastSeenAt != nil {
			lastSeen = agent.LastSeenAt.UTC().Format("2006-01-02 15:04:05 UTC")
		}
		fmt.Fprintf(&out, "• <b>%s</b> — %s\n", html.EscapeString(agent.Name), html.EscapeString(agent.Status))
		if agent.Hostname != "" || agent.OS != "" || agent.Arch != "" {
			fmt.Fprintf(&out, "  <code>%s %s/%s</code>\n", html.EscapeString(agent.Hostname), html.EscapeString(agent.OS), html.EscapeString(agent.Arch))
		}
		fmt.Fprintf(&out, "  Последний heartbeat: <code>%s</code>\n  ID: <code>%s</code>\n\n", html.EscapeString(lastSeen), html.EscapeString(agent.ID))
	}
	out.WriteString("Отозвать: <code>/agent-revoke AGENT_ID</code>")
	return out.String()
}

func (b *onboardingBot) revoke(ctx context.Context, ownerID int64, args []string) string {
	if len(args) != 1 {
		return "Использование: <code>/agent-revoke AGENT_ID</code>"
	}
	if err := b.db.RevokeOwnedAgent(ctx, ownerID, args[0]); err != nil {
		if errors.Is(err, db.ErrAgentNotFound) {
			return "Агент не найден, уже отозван или не принадлежит вашему аккаунту."
		}
		log.Printf("revoke agent failed for Telegram account %d: %v", ownerID, err)
		return "Не удалось отозвать агента."
	}
	return "Агент отозван. Его credential больше не принимается сервером."
}

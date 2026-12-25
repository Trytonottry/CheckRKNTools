package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"ip_checker/pkg/db"
	"ip_checker/pkg/models"
)

const helpText = `🛡 <b>CheckRKNTools Bot</b>

<b>Команды:</b>
/list — список отслеживаемых IP
/add &lt;ip&gt; [ip2 ...] — добавить адреса
/del &lt;ip&gt; [ip2 ...] — удалить адреса
/check — запустить проверку сейчас
/last — прислать последний отчёт
/stats — краткая статистика
/status — состояние бота и планировщика
/compare — различия между агентами за 24 часа
/help — эта справка

Полный JSON-отчёт приходит файлом вместе со сводкой.

<b>Агенты:</b>
/connect &lt;name&gt; — подключить свой агент
/agents — мои агенты
/agent-revoke &lt;id&gt; — отозвать свой агент`

type Bot struct {
	cfg    *Config
	tg     *Telegram
	store  *IPStore
	db     *db.TSDBStore
	runner *Runner
	start  time.Time
}

func main() {
	cfg, err := LoadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ Конфигурация: %v\n", err)
		os.Exit(1)
	}

	var dbStore *db.TSDBStore
	if cfg.DBURL != "" {
		dbStore, err = db.NewTSDBStore(cfg.DBURL)
		if err != nil {
			log.Fatalf("❌ Ошибка инициализации БД: %v", err)
		}
		defer dbStore.Close()
		log.Println("✅ Подключение к TimescaleDB установлено")
	} else {
		log.Println("⚠️ DB_URL не задан. Работа без сохранения в БД.")
	}

	bot := &Bot{
		cfg:    cfg,
		tg:     NewTelegram(cfg.Token),
		store:  NewIPStore(cfg.IPsFile, cfg.MaxIPs),
		db:     dbStore,
		runner: NewRunner(cfg),
		start:  time.Now(),
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// One-shot режимы
	if cfg.ReportFile != "" {
		if err := bot.sendExistingReport(ctx, cfg.ReportFile); err != nil {
			log.Fatalf("отправка отчёта: %v", err)
		}
		return
	}
	if cfg.Notify {
		if err := bot.runAndBroadcast(ctx, "⏰ Плановая проверка"); err != nil {
			log.Fatalf("проверка: %v", err)
		}
		return
	}

	// Демон-режим
	log.Printf("🤖 Бот запущен. Админов: %d, файл: %s, интервал: %s",
		len(cfg.Admins), cfg.IPsFile, cfg.Interval)

	if cfg.Interval > 0 {
		go bot.scheduler(ctx)
	} else {
		log.Printf("ℹ️ Встроенный планировщик выключен (-interval 0), ожидается cron/systemd timer")
	}

	bot.pollLoop(ctx)
	log.Println("👋 Бот остановлен")
}

func (b *Bot) scheduler(ctx context.Context) {
	ticker := time.NewTicker(b.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := b.runAndBroadcast(ctx, "⏰ Плановая проверка"); err != nil {
				log.Printf("плановая проверка: %v", err)
				b.broadcast(ctx, fmt.Sprintf("❌ <b>Ошибка плановой проверки:</b> %s", esc(err.Error())))
			}
		}
	}
}

func (b *Bot) pollLoop(ctx context.Context) {
	var offset int64
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		updates, err := b.tg.GetUpdates(ctx, offset, 50*time.Second)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("getUpdates: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}
		for _, u := range updates {
			offset = u.UpdateID + 1
			if u.Message == nil || u.Message.Text == "" {
				continue
			}
			b.handleMessage(ctx, u.Message)
		}
	}
}

func (b *Bot) handleMessage(ctx context.Context, m *Message) {
	if m.From == nil {
		return
	}
	fields := strings.Fields(m.Text)
	if len(fields) == 0 {
		return
	}
	cmd := strings.TrimPrefix(fields[0], "/")
	if at := strings.Index(cmd, "@"); at > 0 {
		cmd = cmd[:at]
	}
	args := fields[1:]

	// Self-service agent management is available to every Telegram user,
	// but only in a private chat. Administrative scanner commands remain
	// restricted to the configured administrator allowlist.
	switch cmd {
	case "connect", "agents", "agent-revoke":
		if m.Chat.Type != "private" {
			b.reply(ctx, m, "Управление агентами доступно только в личном чате с ботом.")
			return
		}
		b.handleAgentCommand(ctx, m, cmd, args)
		return
	}
	if !b.cfg.IsAdmin(m.From.ID) {
		if cmd == "start" || cmd == "help" {
			b.reply(ctx, m, onboardingHelpText)
			return
		}
		log.Printf("⛔ Отклонён доступ от user_id=%d", m.From.ID)
		_ = b.tg.SendMessage(ctx, m.Chat.ID, "⛔ Административная команда недоступна. Используйте /connect, /agents или /help.")
		return
	}

	actor := fmt.Sprintf("%d(%s)", m.From.ID, m.From.Username)

	switch cmd {
	case "start", "help":
		b.reply(ctx, m, helpText)
	case "list":
		b.cmdList(ctx, m)
	case "add":
		b.cmdAdd(ctx, m, args, actor)
	case "del", "rm", "delete":
		b.cmdDel(ctx, m, args, actor)
	case "check":
		// Scans take minutes; keep polling other commands meanwhile.
		go b.cmdCheck(ctx, m)
	case "last":
		b.cmdLast(ctx, m)
	case "stats":
		b.cmdStats(ctx, m)
	case "compare":
		b.cmdCompare(ctx, m)
	case "status":
		b.cmdStatus(ctx, m)
	default:
		b.reply(ctx, m, "Неизвестная команда. /help")
	}
}

func (b *Bot) reply(ctx context.Context, m *Message, text string) {
	if err := b.tg.SendMessage(ctx, m.Chat.ID, text); err != nil {
		log.Printf("sendMessage: %v", err)
	}
}

func (b *Bot) cmdList(ctx context.Context, m *Message) {
	ips, err := b.store.List()
	if err != nil {
		b.reply(ctx, m, "❌ Ошибка чтения списка: "+esc(err.Error()))
		return
	}
	if len(ips) == 0 {
		b.reply(ctx, m, "📭 Список пуст. Добавьте: <code>/add 1.1.1.1</code>")
		return
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("📋 <b>Отслеживается адресов: %d</b>\n\n", len(ips)))
	for i, ip := range ips {
		if i >= 200 {
			sb.WriteString(fmt.Sprintf("… и ещё %d\n", len(ips)-200))
			break
		}
		sb.WriteString("<code>" + esc(ip) + "</code>\n")
	}
	b.reply(ctx, m, sb.String())
}

func (b *Bot) cmdAdd(ctx context.Context, m *Message, args []string, actor string) {
	if len(args) == 0 {
		b.reply(ctx, m, "Использование: <code>/add 1.1.1.1 8.8.8.8</code>")
		return
	}
	added, skipped, errs, err := b.store.Add(args, actor)
	if err != nil {
		b.reply(ctx, m, "❌ Ошибка записи: "+esc(err.Error()))
		return
	}
	var sb strings.Builder
	if len(added) > 0 {
		sb.WriteString(fmt.Sprintf("✅ Добавлено: <b>%d</b>\n", len(added)))
		for _, ip := range added {
			sb.WriteString("  • <code>" + esc(ip) + "</code>\n")
		}
	}
	if len(skipped) > 0 {
		sb.WriteString(fmt.Sprintf("ℹ️ Уже в списке: %s\n", esc(strings.Join(skipped, ", "))))
	}
	for _, e := range errs {
		sb.WriteString("⚠️ " + esc(e) + "\n")
	}
	sb.WriteString("\nПроверить сейчас: /check")
	b.reply(ctx, m, sb.String())
}

func (b *Bot) cmdDel(ctx context.Context, m *Message, args []string, actor string) {
	if len(args) == 0 {
		b.reply(ctx, m, "Использование: <code>/del 1.1.1.1</code>")
		return
	}
	removed, notFound, err := b.store.Remove(args, actor)
	if err != nil {
		b.reply(ctx, m, "❌ Ошибка записи: "+esc(err.Error()))
		return
	}
	var sb strings.Builder
	if len(removed) > 0 {
		sb.WriteString(fmt.Sprintf("🗑 Удалено: <b>%d</b>\n", len(removed)))
		for _, ip := range removed {
			sb.WriteString("  • <code>" + esc(ip) + "</code>\n")
		}
	}
	if len(notFound) > 0 {
		sb.WriteString("ℹ️ Не найдены: " + esc(strings.Join(notFound, ", ")) + "\n")
	}
	b.reply(ctx, m, sb.String())
}

func (b *Bot) cmdCheck(ctx context.Context, m *Message) {
	ok, wait := b.runner.CanRun()
	if !ok {
		if wait > 0 {
			b.reply(ctx, m, fmt.Sprintf("⏳ Слишком часто. Повторите через %s.", wait.Round(time.Second)))
		} else {
			b.reply(ctx, m, "🔄 Проверка уже выполняется, дождитесь отчёта.")
		}
		return
	}
	b.reply(ctx, m, "🚀 Запускаю проверку…")

	cur, prev, err := b.runner.Run(ctx)
	if err != nil {
		b.reply(ctx, m, "❌ Ошибка проверки: "+esc(err.Error()))
		return
	}
	b.saveReport(ctx, cur, nil)
	b.sendReport(ctx, m.Chat.ID, cur, prev)
}

// saveReport stores a finished scan when a database is configured.
// A nil source is discovered here.
func (b *Bot) saveReport(ctx context.Context, report *models.Report, source *models.SourceInfo) {
	if b.db == nil {
		return
	}
	if source == nil {
		var err error
		if source, err = db.GetSourceInfo(ctx); err != nil {
			log.Printf("⚠️ Не удалось определить источник проверки: %v", err)
		}
	}
	if err := b.db.SaveReport(report, source); err != nil {
		log.Printf("❌ Ошибка сохранения в БД: %v", err)
	} else {
		log.Println("✅ Отчёт успешно сохранён в TimescaleDB")
	}
}

func (b *Bot) cmdLast(ctx context.Context, m *Message) {
	path := b.runner.LastPath()
	if path == "" {
		path = filepath.Join(b.cfg.ReportDir, "latest.json")
	}
	rep, err := LoadReport(path)
	if err != nil {
		b.reply(ctx, m, "📭 Отчётов пока нет. Запустите /check")
		return
	}
	b.sendReport(ctx, m.Chat.ID, rep, nil)
}

func (b *Bot) cmdStats(ctx context.Context, m *Message) {
	rep, err := LoadReport(filepath.Join(b.cfg.ReportDir, "latest.json"))
	if err != nil {
		b.reply(ctx, m, "📭 Отчётов пока нет. Запустите /check")
		return
	}
	b.reply(ctx, m, ReportSummary(rep, nil, nil))
}

func (b *Bot) cmdStatus(ctx context.Context, m *Message) {
	ips, _ := b.store.List()
	last := b.runner.LastRun()
	lastStr := "ещё не запускалась"
	if !last.IsZero() {
		lastStr = last.UTC().Format("2006-01-02 15:04:05 UTC")
	}
	nextStr := "выключен (cron/systemd timer)"
	if b.cfg.Interval > 0 {
		base := last
		if base.IsZero() {
			base = b.start
		}
		nextStr = base.Add(b.cfg.Interval).UTC().Format("2006-01-02 15:04:05 UTC")
	}
	state := "idle"
	if b.runner.IsRunning() {
		state = "running"
	}

	text := fmt.Sprintf(`🤖 <b>Статус</b>
Аптайм: <code>%s</code>
Состояние: <b>%s</b>
Адресов в списке: <b>%d</b>
Последняя проверка: <code>%s</code>
Следующая: <code>%s</code>
Порты: <code>%s</code> | DPI: <code>%v</code> | Throttle: <code>%v</code> | Whois: <code>%v</code>`,
		time.Since(b.start).Round(time.Second), state, len(ips), lastStr, nextStr,
		b.cfg.Ports, b.cfg.DPI, b.cfg.Throttle, b.cfg.Whois)
	b.reply(ctx, m, text)
}

func shortProfile(profile string) string {
	runes := []rune(profile)
	if len(runes) > 64 {
		return string(runes[:61]) + "..."
	}
	return profile
}

func (b *Bot) cmdCompare(ctx context.Context, m *Message) {
	if b.db == nil {
		b.reply(ctx, m, "Для сравнения нужна база данных (database.url)")
		return
	}
	rows, err := b.db.CompareVantages(ctx, 30)
	if err != nil {
		log.Printf("compare: %v", err)
		b.reply(ctx, m, "❌ Не удалось сравнить результаты")
		return
	}
	if len(rows) == 0 {
		b.reply(ctx, m, "Нет пересекающихся измерений от нескольких агентов за 24 часа")
		return
	}
	var sb strings.Builder
	sb.WriteString("🌍 <b>Сопоставление агентов за 24 часа:</b>\n")
	for _, r := range rows {
		agreement := "n/a"
		if r.ConclusiveVantages > 0 {
			agreement = fmt.Sprintf("%.0f%%", r.AgreementRate)
		}
		sb.WriteString(fmt.Sprintf(
			"• <code>%s:%d</code> v=%d n=%d agree=%d/%s mismatch=%d uncertain=%d quality_unknown=%d providers/ASN=%d/%d (%s) [%s] profile=%s\n",
			esc(r.IP), r.Port, r.Vantages, r.ConclusiveVantages, r.AgreementVantages, agreement,
			r.DisagreementVantages, r.IndeterminateVantages, r.QualityUnknownVantages,
			r.ProviderDiversity, r.ASNDiversity, esc(r.IndependenceHint), esc(r.MethodologyVersion), esc(shortProfile(r.MeasurementProfile)),
		))
	}
	b.reply(ctx, m, sb.String())
}

// --- Ключевая логика отправки и сохранения ---

func (b *Bot) runAndBroadcast(ctx context.Context, header string) error {
	// 1. Определяем источник проверки
	source, err := db.GetSourceInfo(ctx)
	if err != nil {
		log.Printf("⚠️ Не удалось определить источник проверки: %v", err)
		source = &models.SourceInfo{IP: "unknown", Org: "unknown", City: "Unknown", Country: "Unknown"}
	} else {
		log.Printf("📍 Источник проверки: %s (%s)", source.IP, source.Org)
	}

	// 2. Запускаем чекер
	cur, prev, err := b.runner.Run(ctx)
	if err != nil {
		b.broadcast(ctx, fmt.Sprintf("❌ <b>%s</b>\nОшибка: %s", esc(header), esc(err.Error())))
		return err
	}

	// 3. Сохраняем в БД
	b.saveReport(ctx, cur, source)

	// 4. Обновляем датасет для ML
	datasetPath := filepath.Join(b.cfg.ReportDir, "ml_dataset.csv")
	if b.db != nil {
		if err := b.db.ExportDatasetForML(datasetPath); err != nil {
			log.Printf("⚠️ Ошибка обновления датасета: %v", err)
		}
	}

	// 5. Рассылка в Telegram
	for _, admin := range b.cfg.Admins {
		b.sendReport(ctx, admin, cur, prev)
	}
	return nil
}

func (b *Bot) sendReport(ctx context.Context, chatID int64, cur, prev *models.Report) {
	changes := DiffReports(prev, cur)
	summary := ReportSummary(cur, prev, changes)
	if err := b.tg.SendMessage(ctx, chatID, summary); err != nil {
		log.Printf("sendMessage: %v", err)
	}

	path := cur.Path
	if path == "" {
		path = filepath.Join(b.cfg.ReportDir, "latest.json")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		log.Printf("read report file: %v", err)
		return
	}

	name := filepath.Base(path)
	if err := b.tg.SendDocument(ctx, chatID, name, data, "Полный JSON-отчёт"); err != nil {
		log.Printf("sendDocument: %v", err)
	}
}

func (b *Bot) sendExistingReport(ctx context.Context, path string) error {
	rep, err := LoadReport(path)
	if err != nil {
		return err
	}
	var prev *models.Report
	if latest, e := LoadReport(filepath.Join(b.cfg.ReportDir, "latest.json")); e == nil && latest.Path != rep.Path {
		prev = latest
	}
	for _, admin := range b.cfg.Admins {
		b.sendReport(ctx, admin, rep, prev)
	}
	return nil
}

func (b *Bot) broadcast(ctx context.Context, text string) {
	for _, admin := range b.cfg.Admins {
		if err := b.tg.SendMessage(ctx, admin, text); err != nil {
			log.Printf("broadcast to %d: %v", admin, err)
		}
	}
}

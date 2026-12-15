package main

import (
	"encoding/json"
	"fmt"
	"html"
	"os"
	"strings"
	"time"

	"ip_checker/pkg/models"
)

// LoadReport поддерживает оба формата: {metadata, results} и «голый» массив
func LoadReport(path string) (*models.Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rep models.Report
	if err := json.Unmarshal(data, &rep); err == nil && len(rep.Results) > 0 {
		rep.Path = path
		return &rep, nil
	}
	var arr []models.ProbeResult
	if err := json.Unmarshal(data, &arr); err == nil && len(arr) > 0 {
		return &models.Report{Results: arr, Path: path}, nil
	}
	return nil, fmt.Errorf("не удалось разобрать отчёт: %s", path)
}

func isAnomaly(p models.ProbeResult) bool {
	return (p.Verdict != "" && p.Verdict != "OK") || !p.IsAlive || p.DPI.Fingerprinted || p.DPI.BlockedByIP ||
		p.DPI.BlockedBySNI || p.DPI.TLSClientBehaviorDiff || p.DPI.SNIBehaviorDiff ||
		p.DPI.AllHandshakesFailed || p.Throttle.IsThrottled || p.IsRKNInfra
}

func reportStats(r *models.Report) (up, down, fp, sni, ipblk, throttle, anomalies int) {
	for _, p := range r.Results {
		if p.IsAlive {
			up++
		} else {
			down++
		}
		if p.DPI.Fingerprinted {
			fp++
		}
		if p.DPI.BlockedBySNI {
			sni++
		}
		if p.DPI.BlockedByIP {
			ipblk++
		}
		if p.Throttle.IsThrottled {
			throttle++
		}
		if isAnomaly(p) {
			anomalies++
		}
	}
	return
}

func esc(s string) string { return html.EscapeString(s) }

func key(p models.ProbeResult) string { return fmt.Sprintf("%s:%d", p.IP, p.Port) }

// ReportSummary формирует HTML-сводку для Telegram
func ReportSummary(r *models.Report, prev *models.Report, changes []string) string {
	up, down, fp, sni, ipblk, throttle, anomalies := reportStats(r)

	var b strings.Builder
	b.WriteString("🛡 <b>CheckRKNTools — отчёт</b>\n")
	if r.Metadata.Timestamp != "" {
		b.WriteString(fmt.Sprintf("🕒 <code>%s</code>\n", esc(r.Metadata.Timestamp)))
	} else {
		b.WriteString(fmt.Sprintf("🕒 <code>%s</code>\n", time.Now().UTC().Format(time.RFC3339)))
	}
	b.WriteString(fmt.Sprintf("📊 Проверок: <b>%d</b> | 🟢 UP: <b>%d</b> | 🔴 DOWN: <b>%d</b>\n", len(r.Results), up, down))
	b.WriteString(fmt.Sprintf("⚠️ Аномалий: <b>%d</b>\n", anomalies))

	if fp+sni+ipblk+throttle > 0 {
		b.WriteString("\n<b>Механизмы воздействия:</b>\n")
		if fp > 0 {
			b.WriteString(fmt.Sprintf("  • JA3/JA4 fingerprint: <b>%d</b>\n", fp))
		}
		if sni > 0 {
			b.WriteString(fmt.Sprintf("  • SNI-block: <b>%d</b>\n", sni))
		}
		if ipblk > 0 {
			b.WriteString(fmt.Sprintf("  • IP-block (L3/L4): <b>%d</b>\n", ipblk))
		}
		if throttle > 0 {
			b.WriteString(fmt.Sprintf("  • Троттлинг/шейпинг: <b>%d</b>\n", throttle))
		}
	}

	if s := r.SpeedTest; s != nil {
		state := "норма"
		if s.Throttled {
			state = "<b>замедление</b>"
		}
		if s.Error != "" {
			state += " (" + esc(s.Error) + ")"
		}
		b.WriteString(fmt.Sprintf("\n🚦 Скорость: %.0f / контроль %.0f кбит/с — %s\n", s.TargetKbps, s.ControlKbps, state))
	}

	if len(changes) > 0 {
		b.WriteString("\n🔄 <b>Изменения с прошлой проверки:</b>\n")
		for i, c := range changes {
			if i >= 15 {
				b.WriteString(fmt.Sprintf("  … и ещё %d\n", len(changes)-15))
				break
			}
			b.WriteString("  • " + esc(c) + "\n")
		}
	}

	var downList []string
	for _, p := range r.Results {
		if !p.IsAlive {
			downList = append(downList, fmt.Sprintf("%s — %s (%.0f ms)", key(p), p.ErrorType, p.TotalMs))
		}
	}
	if len(downList) > 0 {
		b.WriteString("\n🔴 <b>Недоступны:</b>\n")
		for i, s := range downList {
			if i >= 15 {
				b.WriteString(fmt.Sprintf("  … и ещё %d\n", len(downList)-15))
				break
			}
			b.WriteString("  • " + esc(s) + "\n")
		}
	}

	var anom []string
	for _, p := range r.Results {
		if !p.IsAlive {
			continue
		}
		var tags []string
		if p.Verdict != "" && p.Verdict != "OK" {
			tags = append(tags, p.Verdict)
		}
		if p.DPI.Fingerprinted {
			tags = append(tags, "JA3-FP")
		}
		if p.DPI.BlockedBySNI {
			tags = append(tags, "SNI-BLK")
		}
		if p.Throttle.IsThrottled {
			tags = append(tags, fmt.Sprintf("THRTL J=%.0fms L=%.0f%%", p.Throttle.JitterMs, p.Throttle.PacketLossPct))
		}
		if p.DPI.AllHandshakesFailed {
			tags = append(tags, "TLS-FAIL")
		}
		if p.DPI.TLSClientBehaviorDiff {
			tags = append(tags, "TLS-CLIENT-DIFF")
		}
		if p.DPI.SNIBehaviorDiff {
			tags = append(tags, "SNI-DIFF")
		}
		if p.IsRKNInfra {
			tags = append(tags, "RKN-INFRA")
		}
		if len(tags) > 0 {
			anom = append(anom, fmt.Sprintf("%s — %s", key(p), strings.Join(tags, ", ")))
		}
	}
	if len(anom) > 0 {
		b.WriteString("\n🟠 <b>Аномалии на доступных хостах:</b>\n")
		for i, s := range anom {
			if i >= 15 {
				b.WriteString(fmt.Sprintf("  … и ещё %d\n", len(anom)-15))
				break
			}
			b.WriteString("  • " + esc(s) + "\n")
		}
	}

	if anomalies == 0 {
		b.WriteString("\n✅ <b>Аномалий не обнаружено.</b>\n")
	}
	return b.String()
}

// DiffReports сравнивает состояния и наборы аномалий
func DiffReports(prev, cur *models.Report) []string {
	if prev == nil {
		return nil
	}
	old := map[string]models.ProbeResult{}
	for _, p := range prev.Results {
		old[key(p)] = p
	}
	var changes []string
	for _, p := range cur.Results {
		o, ok := old[key(p)]
		if !ok {
			changes = append(changes, fmt.Sprintf("%s — новый адрес в списке", key(p)))
			continue
		}
		if o.Verdict != "" && o.Verdict != p.Verdict {
			changes = append(changes, fmt.Sprintf("%s — %s → %s", key(p), o.Verdict, p.Verdict))
		}
		if o.IsAlive != p.IsAlive {
			if p.IsAlive {
				changes = append(changes, fmt.Sprintf("%s — восстановлен (был %s)", key(p), o.ErrorType))
			} else {
				changes = append(changes, fmt.Sprintf("%s — недоступен (%s)", key(p), p.ErrorType))
			}
		}
		if !o.DPI.Fingerprinted && p.DPI.Fingerprinted {
			changes = append(changes, fmt.Sprintf("%s — появился JA3/JA4 фингерпринтинг", key(p)))
		}
		if o.DPI.Fingerprinted && !p.DPI.Fingerprinted {
			changes = append(changes, fmt.Sprintf("%s — фингерпринтинг больше не срабатывает", key(p)))
		}
		if !o.DPI.BlockedBySNI && p.DPI.BlockedBySNI {
			changes = append(changes, fmt.Sprintf("%s — появилась блокировка по SNI", key(p)))
		}
		if o.DPI.AllHandshakesFailed != p.DPI.AllHandshakesFailed {
			changes = append(changes, fmt.Sprintf("%s — все TLS handshake неудачны: %t", key(p), p.DPI.AllHandshakesFailed))
		}
		if o.DPI.TLSClientBehaviorDiff != p.DPI.TLSClientBehaviorDiff {
			changes = append(changes, fmt.Sprintf("%s — различие TLS-клиентов: %t", key(p), p.DPI.TLSClientBehaviorDiff))
		}
		if o.DPI.SNIBehaviorDiff != p.DPI.SNIBehaviorDiff {
			changes = append(changes, fmt.Sprintf("%s — различие по SNI: %t", key(p), p.DPI.SNIBehaviorDiff))
		}
		if !o.Throttle.IsThrottled && p.Throttle.IsThrottled {
			changes = append(changes, fmt.Sprintf("%s — начался троттлинг (J=%.0fms)", key(p), p.Throttle.JitterMs))
		}
	}
	for k := range old {
		found := false
		for _, p := range cur.Results {
			if key(p) == k {
				found = true
				break
			}
		}
		if !found {
			changes = append(changes, fmt.Sprintf("%s — удалён из списка", k))
		}
	}
	return changes
}

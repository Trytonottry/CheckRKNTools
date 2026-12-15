package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"ip_checker/pkg/models"
)

type Runner struct {
	cfg *Config

	mu       sync.Mutex
	running  bool
	lastRun  time.Time
	lastPath string
}

func NewRunner(cfg *Config) *Runner { return &Runner{cfg: cfg} }

func (r *Runner) IsRunning() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

func (r *Runner) LastRun() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastRun
}

func (r *Runner) LastPath() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastPath
}

func (r *Runner) CanRun() (bool, time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running {
		return false, 0
	}
	if !r.lastRun.IsZero() {
		elapsed := time.Since(r.lastRun)
		if elapsed < r.cfg.Cooldown {
			return false, r.cfg.Cooldown - elapsed
		}
	}
	return true, 0
}

// Run запускает ip_checker, возвращает текущий и предыдущий отчёты
func (r *Runner) Run(ctx context.Context) (*models.Report, *models.Report, error) {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return nil, nil, fmt.Errorf("проверка уже выполняется")
	}
	r.running = true
	r.mu.Unlock()

	defer func() {
		r.mu.Lock()
		r.running = false
		r.lastRun = time.Now()
		r.mu.Unlock()
	}()

	if err := os.MkdirAll(r.cfg.ReportDir, 0755); err != nil {
		return nil, nil, err
	}

	latestPath := filepath.Join(r.cfg.ReportDir, "latest.json")
	prev, _ := LoadReport(latestPath) // может не быть — это нормально

	reportPath := filepath.Join(r.cfg.ReportDir,
		fmt.Sprintf("report-%s.json", time.Now().UTC().Format("20060102-150405")))

	args := []string{
		"-file", r.cfg.IPsFile,
		"-ports", r.cfg.Ports,
		"-timeout", r.cfg.ProbeTimeout.String(),
		"-workers", fmt.Sprintf("%d", r.cfg.Workers),
		"-throttle-samples", fmt.Sprintf("%d", r.cfg.ThrottleSamples),
		"-throttle-interval", r.cfg.ThrottleInterval.String(),
		fmt.Sprintf("-rdns=%t", r.cfg.RDNS),
		"-o", reportPath,
	}
	if r.cfg.DPI && r.cfg.Domain != "" {
		args = append(args, "-dpi", "-domain", r.cfg.Domain)
	}
	if r.cfg.ControlDomain != "" {
		args = append(args, "-control-domain", r.cfg.ControlDomain)
	}
	if r.cfg.SpeedURL != "" && r.cfg.SpeedControlURL != "" {
		args = append(args, "-speed-url", r.cfg.SpeedURL, "-speed-control-url", r.cfg.SpeedControlURL)
	}
	if r.cfg.Throttle {
		args = append(args, "-throttle")
	}
	if r.cfg.Whois {
		args = append(args, "-whois")
	}

	runCtx, cancel := context.WithTimeout(ctx, r.cfg.RunTimeout)
	defer cancel()

	// #nosec G204 — аргументы формируются из конфига, не из пользовательского ввода
	cmd := exec.CommandContext(runCtx, r.cfg.CheckerBin, args...)
	out, err := cmd.CombinedOutput()

	logPath := filepath.Join(r.cfg.ReportDir, "checker.log")
	f, ferr := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0640)
	if ferr == nil {
		fmt.Fprintf(f, "\n=== %s ===\n%s\n", time.Now().UTC().Format(time.RFC3339), out)
		f.Close()
	}

	if runCtx.Err() == context.DeadlineExceeded {
		return nil, prev, fmt.Errorf("таймаут прогона (%s)", r.cfg.RunTimeout)
	}
	if _, statErr := os.Stat(reportPath); statErr != nil {
		return nil, prev, fmt.Errorf("чекер не создал отчёт: %v", err)
	}

	cur, loadErr := LoadReport(reportPath)
	if loadErr != nil {
		return nil, prev, loadErr
	}

	// обновляем latest.json для диффа в следующем прогоне
	if data, readErr := os.ReadFile(reportPath); readErr == nil {
		_ = os.WriteFile(latestPath, data, 0644)
	}

	r.mu.Lock()
	r.lastPath = reportPath
	r.mu.Unlock()

	return cur, prev, nil
}

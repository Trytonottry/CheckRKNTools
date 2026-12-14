package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"ip_checker/pkg/models"
)

type IPStore struct {
	mu      sync.Mutex
	path    string
	maxIPs  int
	auditFn string
}

func NewIPStore(path string, maxIPs int) *IPStore {
	return &IPStore{
		path:    path,
		maxIPs:  maxIPs,
		auditFn: filepath.Join(filepath.Dir(path), "ips.audit.log"),
	}
}

func (s *IPStore) List() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readLocked()
}

func (s *IPStore) readLocked() ([]string, error) {
	f, err := os.Open(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	defer f.Close()

	var ips []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if seen[line] {
			continue
		}
		seen[line] = true
		ips = append(ips, line)
	}
	return ips, sc.Err()
}

// Add валидирует и добавляет адреса. Возвращает добавленные, дубликаты и ошибки.
func (s *IPStore) Add(inputs []string, actor string) (added, skipped []string, errs []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, err := s.readLocked()
	if err != nil {
		return nil, nil, nil, err
	}
	set := map[string]bool{}
	for _, ip := range current {
		set[ip] = true
	}

	for _, raw := range inputs {
		ip := strings.TrimSpace(raw)
		if ip == "" {
			continue
		}
		if net.ParseIP(ip) == nil {
			errs = append(errs, fmt.Sprintf("%s — некорректный IP", ip))
			continue
		}
		if _, perr := models.ParseScanTarget(ip); perr != nil {
			errs = append(errs, fmt.Sprintf("%s — нужен публичный IP", ip))
			continue
		}
		if set[ip] {
			skipped = append(skipped, ip)
			continue
		}
		if len(current)+len(added) >= s.maxIPs {
			errs = append(errs, fmt.Sprintf("достигнут лимит списка (%d)", s.maxIPs))
			break
		}
		set[ip] = true
		added = append(added, ip)
	}

	if len(added) == 0 {
		return added, skipped, errs, nil
	}

	all := append(append([]string{}, current...), added...)
	if err := s.writeLocked(all); err != nil {
		return nil, nil, nil, err
	}
	s.audit(actor, "ADD", strings.Join(added, ","))
	return added, skipped, errs, nil
}

func (s *IPStore) Remove(inputs []string, actor string) (removed, notFound []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, err := s.readLocked()
	if err != nil {
		return nil, nil, err
	}
	toDelete := map[string]bool{}
	for _, raw := range inputs {
		toDelete[strings.TrimSpace(raw)] = true
	}

	var kept []string
	for _, ip := range current {
		if toDelete[ip] {
			removed = append(removed, ip)
			delete(toDelete, ip)
		} else {
			kept = append(kept, ip)
		}
	}
	for ip := range toDelete {
		if ip != "" {
			notFound = append(notFound, ip)
		}
	}
	if len(removed) == 0 {
		return removed, notFound, nil
	}
	if err := s.writeLocked(kept); err != nil {
		return nil, nil, err
	}
	s.audit(actor, "DEL", strings.Join(removed, ","))
	return removed, notFound, nil
}

// writeLocked пишет атомарно: temp-файл + rename, с бэкапом предыдущей версии
func (s *IPStore) writeLocked(ips []string) error {
	sort.Strings(ips)

	if data, err := os.ReadFile(s.path); err == nil {
		_ = os.WriteFile(s.path+".bak", data, 0644)
	}

	dir := filepath.Dir(s.path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, ".ips-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	w := bufio.NewWriter(tmp)
	for _, ip := range ips {
		if _, err := w.WriteString(ip + "\n"); err != nil {
			tmp.Close()
			return err
		}
	}
	if err := w.Flush(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.path)
}

func (s *IPStore) audit(actor, action, payload string) {
	f, err := os.OpenFile(s.auditFn, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0640)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s\t%s\t%s\t%s\n", time.Now().UTC().Format(time.RFC3339), actor, action, payload)
}

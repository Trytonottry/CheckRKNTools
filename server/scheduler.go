package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"ip_checker/pkg/db"
	"ip_checker/pkg/models"
)

const (
	schedulerInterval       = 15 * time.Second
	schedulerCatchUpWindow  = 10 * time.Minute
	schedulerAgentOnlineTTL = 24 * time.Hour
)

// runScheduler creates immutable batches for every active agent and schedule slot.
func runScheduler(ctx context.Context, store *db.TSDBStore, cfg serverConfig) {
	ticker := time.NewTicker(schedulerInterval)
	defer ticker.Stop()
	processedSlots := make(map[time.Time]struct{})

	for {
		now := time.Now().UTC()
		due := dueScheduleSlots(now, cfg.Scheduler.TimesUTC)
		pending := make([]time.Time, 0, len(due))
		for _, slot := range due {
			if _, done := processedSlots[slot]; !done {
				pending = append(pending, slot)
			}
		}
		if len(pending) > 0 {
			handled, err := enqueueScheduledSlots(ctx, store, cfg, pending, now)
			if err != nil && ctx.Err() == nil {
				log.Printf("scheduler: %v", err)
			} else if handled {
				for _, slot := range pending {
					processedSlots[slot] = struct{}{}
				}
			}
		}
		for slot := range processedSlots {
			if now.Sub(slot) > 24*time.Hour {
				delete(processedSlots, slot)
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func enqueueDueScheduledJobs(ctx context.Context, store *db.TSDBStore, cfg serverConfig, now time.Time) error {
	_, err := enqueueScheduledSlots(ctx, store, cfg, dueScheduleSlots(now.UTC(), cfg.Scheduler.TimesUTC), now.UTC())
	return err
}

func enqueueScheduledSlots(ctx context.Context, store *db.TSDBStore, cfg serverConfig, slots []time.Time, now time.Time) (bool, error) {
	if len(slots) == 0 {
		return false, nil
	}

	agents, err := store.ListAgents(ctx)
	if err != nil {
		return false, fmt.Errorf("list agents for scheduler: %w", err)
	}

	active := make([]db.AgentRecord, 0, len(agents))
	for _, agent := range agents {
		if agentEligibleForScheduling(agent, now) {
			active = append(active, agent)
		}
	}
	if len(active) == 0 {
		return false, nil
	}
	if cfg.Scheduler.TargetList != "" {
		for _, agent := range active {
			if !agentSupportsBulkIPTargets(agent.Version) {
				return false, fmt.Errorf(
					"bulk target list scheduling requires agent version >= %s; agent %s reports %q",
					minBulkTargetAgentVersion, agent.ID, agent.Version,
				)
			}
		}
	}

	// Pin one immutable target-list version for the complete scheduling pass.
	var snapshot *targetSnapshot
	var bulkList *db.ActiveScanTargetIPList
	if cfg.Scheduler.TargetList != "" {
		if strings.EqualFold(cfg.Scheduler.Kind, models.ProbeKindDNS) {
			return false, fmt.Errorf("job_scheduler.target_list cannot be used with kind=dns")
		}
		bulkList, err = store.GetActiveScanTargetIPList(ctx, cfg.Scheduler.TargetList)
		if err != nil {
			return false, fmt.Errorf("load scheduler target list: %w", err)
		}
		if bulkList.RecordCount == 0 {
			return false, fmt.Errorf("scheduler target list %q is empty", bulkList.ListName)
		}
	} else {
		snapshot, err = prepareTargetSnapshot(cfg.Scheduler.TargetFile, cfg.Scheduler.Ports,
			func(targets []string) models.ScanJobSpec { return scheduledBatchSpec(cfg, targets) })
		if err != nil {
			return false, fmt.Errorf("validate scheduler targets: %w", err)
		}
		defer func() {
			if err := snapshot.cleanup(); err != nil {
				log.Printf("scheduler: remove target snapshot: %v", err)
			}
		}()
	}

	agentIDs := make([]string, 0, len(active))
	for _, agent := range active {
		agentIDs = append(agentIDs, agent.ID)
	}
	if bulkList != nil {
		log.Printf("scheduler: using bulk target list %s version=%d targets=%d sha256=%s",
			bulkList.ListName, bulkList.Version, bulkList.RecordCount, bulkList.SourceSHA256)
	} else {
		log.Printf("scheduler: using target file %s batches=%d", cfg.Scheduler.TargetFile, snapshot.batchCount)
	}

	// Validate each immutable batch once, then insert jobs for all agents.
	// StartScanJob performs a final live authorization immediately before run.
	for _, slot := range slots {
		baseKey := slot.Format("2006-01-02T15:04Z")
		createdCount := 0
		visit := func(batchIndex int, targets []string) error {
			batchTargets := targets
			if bulkList != nil {
				filtered, err := store.FilterActiveBulkIPTargets(ctx, bulkList.ID, targets)
				if err != nil {
					return fmt.Errorf("filter denied targets in bulk batch %d: %w", batchIndex, err)
				}
				if len(filtered) == 0 {
					log.Printf("scheduler: skipped bulk batch %d; no targets remain authorized", batchIndex)
					return nil
				}
				if len(filtered) != len(targets) {
					log.Printf("scheduler: removed %d denied or inactive targets from bulk batch %d",
						len(targets)-len(filtered), batchIndex)
				}
				batchTargets = filtered
			}
			spec := scheduledBatchSpec(cfg, batchTargets)
			scheduleKey := fmt.Sprintf("%s:batch-%06d", baseKey, batchIndex)
			created, err := store.CreateScanJobsForAgents(ctx, spec, agentIDs, scheduleKey, "scheduler")
			if errors.Is(err, db.ErrScanTargetDenied) {
				log.Printf("scheduler: skipped batch %d because one or more targets are not authorized: %v", batchIndex, err)
				return nil
			}
			if err != nil {
				return fmt.Errorf("enqueue batch %d: %w", batchIndex, err)
			}
			createdCount += len(created)
			for _, job := range created {
				log.Printf("scheduler: created job %s for agent %s (%s, targets=%d)",
					job.ID, job.AgentID, scheduleKey, len(batchTargets))
			}
			return nil
		}

		var batchCount int
		if bulkList != nil {
			batchCount, err = forEachBulkIPBatch(ctx, store, bulkList.ID, cfg.Scheduler.Ports, visit)
		} else {
			batchCount, err = forEachScheduledBatch(snapshot.path, cfg.Scheduler.Ports, visit)
		}
		if err != nil {
			return false, fmt.Errorf("enqueue scheduled slot %s: %w", baseKey, err)
		}
		log.Printf("scheduler: slot %s processed; batches=%d new_jobs=%d",
			baseKey, batchCount, createdCount)
	}

	return true, nil
}

func scheduledBatchSpec(cfg serverConfig, targets []string) models.ScanJobSpec {
	if strings.EqualFold(cfg.Scheduler.Kind, models.ProbeKindDNS) {
		spec := dnsJobSpec(
			cfg.Scheduler.Domain,
			cfg.Scheduler.DNSQueryType,
			cfg.Scheduler.DNSResolver,
			cfg.Scheduler.Timeout,
			cfg.Scheduler.RunTimeout,
			cfg.Scheduler.DNSTCP,
		)
		return spec
	}
	spec := profileSpec(
		cfg.Scheduler.Profile,
		targets,
		cfg.Scheduler.Ports,
		cfg.Scheduler.Domain,
		cfg.Scheduler.Timeout,
		cfg.Scheduler.Workers,
		cfg.Scheduler.RunTimeout,
	)

	spec.ControlDomain = cfg.Scheduler.ControlDomain
	spec.SpeedURL = cfg.Scheduler.SpeedURL
	spec.SpeedControlURL = cfg.Scheduler.SpeedControlURL

	if cfg.Scheduler.Profile == "full" {
		spec.ThrottleSamples = cfg.Scheduler.ThrottleSamples
		spec.ThrottleInterval = cfg.Scheduler.ThrottleInterval
	}

	return spec
}

// forEachScheduledBatch reads the target file incrementally.
// Each batch respects both MaxScanJobTargets and MaxScanJobChecks.
func forEachScheduledBatch(
	filePath string,
	ports []int,
	visit func(batchIndex int, targets []string) error,
) (int, error) {
	if len(ports) == 0 {
		return 0, fmt.Errorf("scheduler ports list is empty")
	}

	file, err := os.Open(filePath)
	if err != nil {
		return 0, fmt.Errorf("open target file: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 1<<20)

	batch := make([]string, 0, models.MaxScanJobTargets)
	batchChecks := 0
	batchIndex := 0
	lineNumber := 0

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}

		batchIndex++
		if err := visit(batchIndex, batch); err != nil {
			return err
		}

		batch = make([]string, 0, models.MaxScanJobTargets)
		batchChecks = 0
		return nil
	}

	for scanner.Scan() {
		lineNumber++

		target, err := models.ParseScanTarget(scanner.Text())
		if err != nil {
			return batchIndex, fmt.Errorf("line %d: %w", lineNumber, err)
		}
		if target == "" {
			continue
		}

		fields := strings.Fields(target)
		checks := len(ports)
		if len(fields) == 2 {
			if _, err := strconv.Atoi(fields[1]); err != nil {
				return batchIndex, fmt.Errorf("line %d: invalid port: %w", lineNumber, err)
			}
			checks = 1
		}

		if checks > models.MaxScanJobChecks {
			return batchIndex, fmt.Errorf("line %d: target exceeds job check limit", lineNumber)
		}

		if len(batch) >= models.MaxScanJobTargets ||
			batchChecks+checks > models.MaxScanJobChecks {
			if err := flush(); err != nil {
				return batchIndex, err
			}
		}

		batch = append(batch, target)
		batchChecks += checks
	}

	if err := scanner.Err(); err != nil {
		return batchIndex, fmt.Errorf("read target file: %w", err)
	}

	if err := flush(); err != nil {
		return batchIndex, err
	}

	if batchIndex == 0 {
		return 0, fmt.Errorf("target file is empty")
	}

	return batchIndex, nil
}

// forEachBulkIPBatch streams one pinned, deduplicated bulk-list version into
// the same bounded immutable jobs used by the file-based scheduler.
type bulkIPListReader interface {
	ForEachScanTargetIP(context.Context, int64, func(string) error) error
}

func forEachBulkIPBatch(
	ctx context.Context,
	store bulkIPListReader,
	listID int64,
	ports []int,
	visit func(batchIndex int, targets []string) error,
) (int, error) {
	if len(ports) == 0 {
		return 0, fmt.Errorf("scheduler ports list is empty")
	}
	maxTargets := models.MaxScanJobTargets
	if byChecks := models.MaxScanJobChecks / len(ports); byChecks < maxTargets {
		maxTargets = byChecks
	}
	if maxTargets < 1 {
		return 0, fmt.Errorf("scheduler ports exceed job check limit")
	}

	batch := make([]string, 0, maxTargets)
	batchIndex := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		batchIndex++
		if err := visit(batchIndex, batch); err != nil {
			return err
		}
		batch = make([]string, 0, maxTargets)
		return nil
	}
	err := store.ForEachScanTargetIP(ctx, listID, func(ip string) error {
		target, err := models.ParseScanTarget(ip)
		if err != nil {
			return fmt.Errorf("stored bulk target %q is invalid: %w", ip, err)
		}
		if target == "" {
			return nil
		}
		if len(batch) >= maxTargets {
			if err := flush(); err != nil {
				return err
			}
		}
		batch = append(batch, target)
		return nil
	})
	if err != nil {
		return batchIndex, err
	}
	if err := flush(); err != nil {
		return batchIndex, err
	}
	if batchIndex == 0 {
		return 0, fmt.Errorf("bulk target list is empty")
	}
	return batchIndex, nil
}

const minBulkTargetAgentVersion = "0.3.2"

// agentSupportsBulkIPTargets fails closed for missing, development or
// pre-0.3.2 versions. Releases before 0.3.2 still download the legacy
// allowlist and cannot authorize targets from versioned bulk IP lists.
func agentSupportsBulkIPTargets(version string) bool {
	parse := func(raw string) ([3]int, bool) {
		var parts [3]int
		raw = strings.TrimSpace(strings.TrimPrefix(raw, "v"))
		if raw == "" || strings.ContainsAny(raw, "-+") {
			return parts, false
		}
		fields := strings.Split(raw, ".")
		if len(fields) != len(parts) {
			return parts, false
		}
		for i, field := range fields {
			value, err := strconv.Atoi(field)
			if err != nil || value < 0 {
				return parts, false
			}
			parts[i] = value
		}
		return parts, true
	}
	got, ok := parse(version)
	if !ok {
		return false
	}
	required, _ := parse(minBulkTargetAgentVersion)
	for i := range got {
		if got[i] != required[i] {
			return got[i] > required[i]
		}
	}
	return true
}

func agentEligibleForScheduling(agent db.AgentRecord, now time.Time) bool {
	if agent.Status != "active" || agent.LastSeenAt == nil {
		return false
	}

	age := now.Sub(*agent.LastSeenAt)
	return age >= -2*time.Minute && age <= schedulerAgentOnlineTTL
}

func dueScheduleSlots(now time.Time, clocks []string) []time.Time {
	now = now.UTC()
	minute := now.Truncate(time.Minute)
	due := make([]time.Time, 0, len(clocks))
	seen := make(map[time.Time]struct{}, len(clocks))

	for _, clock := range clocks {
		parsed, err := time.Parse("15:04", clock)
		if err != nil {
			continue
		}

		slot := time.Date(
			minute.Year(),
			minute.Month(),
			minute.Day(),
			parsed.Hour(),
			parsed.Minute(),
			0,
			0,
			time.UTC,
		)

		if now.Before(slot) || now.Sub(slot) > schedulerCatchUpWindow {
			continue
		}

		if _, ok := seen[slot]; ok {
			continue
		}

		seen[slot] = struct{}{}
		due = append(due, slot)
	}

	return due
}

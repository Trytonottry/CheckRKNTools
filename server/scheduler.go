package main

import (
	"bufio"
	"context"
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

	for {
		if err := enqueueDueScheduledJobs(ctx, store, cfg, time.Now().UTC()); err != nil && ctx.Err() == nil {
			log.Printf("scheduler: %v", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func enqueueDueScheduledJobs(ctx context.Context, store *db.TSDBStore, cfg serverConfig, now time.Time) error {
	slots := dueScheduleSlots(now.UTC(), cfg.Scheduler.TimesUTC)
	if len(slots) == 0 {
		return nil
	}

	agents, err := store.ListAgents(ctx)
	if err != nil {
		return fmt.Errorf("list agents for scheduler: %w", err)
	}

	active := make([]db.AgentRecord, 0, len(agents))
	for _, agent := range agents {
		if agentEligibleForScheduling(agent, now) {
			active = append(active, agent)
		}
	}
	if len(active) == 0 {
		return nil
	}

	// Pass 1: validate an immutable copy of the entire list, including
	// duplicates across batches, before inserting any jobs.
	snapshot, err := prepareTargetSnapshot(cfg.Scheduler.TargetFile, cfg.Scheduler.Ports,
		func(targets []string) models.ScanJobSpec { return scheduledBatchSpec(cfg, targets) })
	if err != nil {
		return fmt.Errorf("validate scheduler targets: %w", err)
	}
	defer func() {
		if err := snapshot.cleanup(); err != nil {
			log.Printf("scheduler: remove target snapshot: %v", err)
		}
	}()
	batchCount := snapshot.batchCount

	log.Printf("scheduler: validated %d batches from %s", batchCount, cfg.Scheduler.TargetFile)

	// Pass 2: create deterministic, idempotent jobs.
	for _, slot := range slots {
		baseKey := slot.Format("2006-01-02T15:04Z")

		createdCount := 0
		_, err := forEachScheduledBatch(
			snapshot.path,
			cfg.Scheduler.Ports,
			func(batchIndex int, targets []string) error {
				spec := scheduledBatchSpec(cfg, targets)
				scheduleKey := fmt.Sprintf("%s:batch-%06d", baseKey, batchIndex)

				for _, agent := range active {
					jobID, created, err := store.CreateScanJob(
						ctx,
						spec,
						agent.ID,
						scheduleKey,
						"scheduler",
					)
					if err != nil {
						return fmt.Errorf(
							"enqueue batch %d for agent %s: %w",
							batchIndex,
							agent.ID,
							err,
						)
					}

					if created {
						createdCount++
						log.Printf(
							"scheduler: created job %s for agent %s (%s, targets=%d)",
							jobID,
							agent.Name,
							scheduleKey,
							len(targets),
						)
					}
				}
				return nil
			},
		)
		if err != nil {
			return fmt.Errorf("enqueue scheduled slot %s: %w", baseKey, err)
		}

		log.Printf(
			"scheduler: slot %s processed; batches=%d new_jobs=%d",
			baseKey,
			batchCount,
			createdCount,
		)
	}

	return nil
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

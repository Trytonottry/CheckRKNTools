package main

import (
	"math"
	"sort"
	"time"

	"ip_checker/pkg/models"
)

const (\n\tadaptiveControlMaxAge       = 30 * time.Minute\n\tadaptiveHighRTTMs           = 750.0\n\tadaptiveRTTMultiplier       = 4.0\n\tadaptiveMaxTimeout          = 10 * time.Second\n\tadaptiveMaxThrottleInterval = time.Second\n)

type adaptiveDecision struct {
	CPUCount           int
	ControlStatus      string
	ControlObservedAt  time.Time
	ControlMedianRTTMs float64
	Reasons            []string
}

// adaptScanParameters caps concurrency and reduces optional measurement load
// when fresh control measurements show a degraded path. It never increases load.
func adaptScanParameters(
	requested models.ScanJobSpec,
	control *models.ControlCheckReport,
	cpuCount int,
	now time.Time,
) (models.ScanJobSpec, adaptiveDecision) {
	if cpuCount < 1 {
		cpuCount = 1
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	effective := requested
	decision := adaptiveDecision{CPUCount: cpuCount, ControlStatus: "unknown"}
	if control != nil {
		decision.ControlObservedAt = control.ObservedAt
		age := now.Sub(control.ObservedAt)
		if control.ObservedAt.IsZero() || age < -2*time.Minute || age > adaptiveControlMaxAge {
			decision.ControlStatus = "stale"
			decision.Reasons = append(decision.Reasons, "control_stale")
		} else {
			decision.ControlStatus = control.Status
			decision.ControlMedianRTTMs = medianControlRTT(control.Observations)
		}
	}

	cpuWorkerLimit := cpuCount * 2
	if cpuWorkerLimit < 1 {
		cpuWorkerLimit = 1
	}
	effectiveWorkers := requested.Workers
	if effectiveWorkers > cpuWorkerLimit {
		effectiveWorkers = cpuWorkerLimit
		decision.Reasons = append(decision.Reasons, "cpu_worker_cap")
	}
	switch decision.ControlStatus {
	case "degraded":
		reduced := effectiveWorkers / 2
		if reduced < 1 {
			reduced = 1
		}
		if reduced < effectiveWorkers {
			effectiveWorkers = reduced
			decision.Reasons = append(decision.Reasons, "control_degraded")
		}
	case "unavailable":
		if effectiveWorkers > 1 {
			effectiveWorkers = 1
			decision.Reasons = append(decision.Reasons, "control_unavailable")
		}
	}
	effective.Workers = effectiveWorkers

	if requestedTimeout, err := time.ParseDuration(requested.Timeout); err == nil {
		effectiveTimeout := requestedTimeout
		if decision.ControlMedianRTTMs > adaptiveHighRTTMs {
			target := time.Duration(math.Ceil(decision.ControlMedianRTTMs*adaptiveRTTMultiplier)) * time.Millisecond
			if target > adaptiveMaxTimeout {
				target = adaptiveMaxTimeout
			}
			if target > effectiveTimeout {
				effectiveTimeout = target
				decision.Reasons = append(decision.Reasons, "control_rtt_timeout_floor")
			}
		}
		effective.Timeout = effectiveTimeout.String()
	}
	adaptThrottleParameters(&effective, &decision)
	return effective, decision
}

func adaptThrottleParameters(effective *models.ScanJobSpec, decision *adaptiveDecision) {
	if !effective.DoThrottle || effective.ThrottleSamples < 1 {
		return
	}
	interval, err := time.ParseDuration(effective.ThrottleInterval)
	if err != nil {
		return
	}
	factor := 1
	minimumInterval := time.Duration(0)
	reason := ""
	switch decision.ControlStatus {
	case "degraded":
		factor, minimumInterval, reason = 2, 100*time.Millisecond, "control_degraded_throttle"
	case "unavailable":
		factor, minimumInterval, reason = 4, 250*time.Millisecond, "control_unavailable_throttle"
	default:
		if decision.ControlMedianRTTMs > adaptiveHighRTTMs {
			factor, minimumInterval, reason = 2, 100*time.Millisecond, "control_rtt_throttle"
		}
	}
	if factor == 1 {
		return
	}
	if decision.ControlStatus == "unavailable" {
		effective.ThrottleSamples = 1
	} else {
		effective.ThrottleSamples = (effective.ThrottleSamples + factor - 1) / factor
		if effective.ThrottleSamples < 1 {
			effective.ThrottleSamples = 1
		}
	}
	interval *= time.Duration(factor)
	if interval < minimumInterval {
		interval = minimumInterval
	}
	if interval > adaptiveMaxThrottleInterval {
		interval = adaptiveMaxThrottleInterval
	}
	effective.ThrottleInterval = interval.String()
	decision.Reasons = append(decision.Reasons, reason)
}

func medianControlRTT(observations []models.ControlObservation) float64 {
	values := make([]float64, 0, len(observations))
	for _, observation := range observations {
		if !observation.TLSSuccess {
			continue
		}
		value := observation.TCPConnectMs + observation.TLSHandshakeMs
		if value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0) {
			values = append(values, value)
		}
	}
	if len(values) == 0 {
		return 0
	}
	sort.Float64s(values)
	middle := len(values) / 2
	if len(values)%2 == 1 {
		return values[middle]
	}
	return (values[middle-1] + values[middle]) / 2
}

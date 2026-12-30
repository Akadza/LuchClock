package main

import (
	"fmt"
	"time"
)

const (
	modeFixed    = "fixed"
	modeAdaptive = "adaptive"
	scenarioContinuous = "continuous"
	scenarioStep = "step"

	heartbeatInterval = time.Second
	stepCycle = 20 * time.Second
	stepMovement = 4 * time.Second
)

// The sample is independent of the wire envelope and the network clock.
// On a physical controller the producer is the local sensor/control task.
type sensorState struct {
	rawAngle int
	sensorOK bool
	motorActive bool
}

type scheduleOptions struct {
	mode string
	scenario string
	interval time.Duration
}

func (o scheduleOptions) validate() error {
	if (o.mode != modeFixed && o.mode != modeAdaptive) ||
		(o.scenario != scenarioContinuous && o.scenario != scenarioStep) ||
		o.interval < defaultInterval || o.interval > maxInterval {
		return fmt.Errorf("expected -mode fixed|adaptive, -scenario continuous|step and -interval 200ms..1000ms")
	}
	return nil
}

// Synthetic motion, not a physical clock model. The same scenarios can be
// executed at either exchange cadence for an A/B comparison.
func simulatedState(elapsed time.Duration, offset int, scenario string) sensorState {
	if elapsed < 0 {
		elapsed = 0
	}
	movingTime := elapsed
	motor := false
	if scenario == scenarioStep {
		phase := elapsed % stepCycle
		movingTime = (elapsed / stepCycle) * stepMovement + min(phase, stepMovement)
		motor = phase < stepMovement
	}
	angle := int((uint64(offset) + uint64(movingTime.Milliseconds())*16/1000) % 4096)
	return sensorState{rawAngle: angle, sensorOK: true, motorActive: motor}
}

// Send complete snapshots, not deltas. Only an acknowledged observation
// establishes the idle baseline. Pending work and recovery take precedence.
func shouldExchange(mode string, now, confirmedAt time.Time, current, confirmed sensorState, pending bool) bool {
	return mode == modeFixed || pending || confirmedAt.IsZero() ||
		current.motorActive || current != confirmed || now.Sub(confirmedAt) >= heartbeatInterval
}

// In idle mode wake at the heartbeat deadline even if interval does not
// divide one second. A blocked request cannot guarantee this deadline.
func nextPoll(mode string, now, confirmedAt time.Time, wait time.Duration) time.Duration {
	if mode == modeAdaptive && !confirmedAt.IsZero() {
		return min(wait, max(time.Duration(0), heartbeatInterval-now.Sub(confirmedAt)))
	}
	return wait
}

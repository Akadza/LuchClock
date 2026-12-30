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
	scenarioFaults = "faults"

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
	targetAngle int
	fault string
	offline bool
}

type scheduleOptions struct {
	mode string
	scenario string
	interval time.Duration
	diagnostics bool
 enrollmentDir string
}

func (o scheduleOptions) validate() error {
	if (o.mode != modeFixed && o.mode != modeAdaptive) ||
		(o.scenario != scenarioContinuous && o.scenario != scenarioStep && o.scenario != scenarioFaults) ||
		o.interval < defaultInterval || o.interval > maxInterval {
		return fmt.Errorf("expected -mode fixed|adaptive, -scenario continuous|step|faults and -interval 200ms..1000ms")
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
	state := sensorState{rawAngle: angle, targetAngle: angle, sensorOK: true, motorActive: motor}
	if scenario == scenarioFaults {
		state.motorActive = true
		switch offset / 1024 {
		case 1:
			if elapsed >= 5*time.Second && elapsed < 15*time.Second {
				state.sensorOK, state.motorActive, state.fault = false, false, "magnet_missing"
			} else if elapsed >= 15*time.Second && elapsed < 25*time.Second {
				state.sensorOK, state.motorActive, state.fault = false, false, "i2c_fault"
			}
		case 2:
			state.offline = elapsed >= 5*time.Second && elapsed < 22*time.Second
		case 3:
			if elapsed >= 5*time.Second && elapsed < 22*time.Second {
				state.rawAngle = (offset + 5*16) % 4096
				state.fault = "motor_stalled"
			} else if elapsed >= 28*time.Second && elapsed < 40*time.Second {
				state.fault = "time_unsynced"
			}
		}
	}
	return state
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

package main

import "github.com/Akadza/LuchClock/server/internal/deviceproto"

func valuePtr[T any](value T) *T { return &value }

func simulatedFault(code string) deviceproto.Fault {
	switch code {
	case "magnet_missing":
		return deviceproto.Fault{Code:"sim.magnet_missing",Level:"error",Message:"Симуляция: магнит не обнаружен"}
	case "i2c_fault":
		return deviceproto.Fault{Code:"sim.i2c_fault",Level:"error",Message:"Симуляция: нет ответа AS5600 по I2C"}
	case "motor_stalled":
		return deviceproto.Fault{Code:"sim.motor_stalled",Level:"critical",Message:"Симуляция: механизм не движется"}
	case "time_unsynced":
		return deviceproto.Fault{Code:"sim.time_unsynced",Level:"warning",Message:"Симуляция: потерян источник времени"}
	default:
		return deviceproto.Fault{}
	}
}

// A scenario emits events on transitions, not every exchange. All four
// scenarios are one-shot and have a small finite number of transitions.
func (c *controller) observeFault(code string) {
	if code == c.activeFault {
		return
	}
	if previous := simulatedFault(c.activeFault); previous.Code != "" {
		c.eventSequence++
		c.events = append(c.events, deviceproto.Event{Sequence:c.eventSequence, Code:previous.Code+".cleared",
			Level:"info", Message:"Симуляция: состояние восстановлено — "+previous.Code})
	}
	if next := simulatedFault(code); next.Code != "" {
		c.eventSequence++
		c.events = append(c.events, deviceproto.Event{Sequence:c.eventSequence, Code:next.Code, Level:next.Level, Message:next.Message})
	}
	c.activeFault = code
}

// This mapping belongs to the synthetic controller, not the server. It is
// deliberately not a formula for the real AS5600/clock mechanism.
func simulatedDiagnostics(state sensorState) *deviceproto.Diagnostics {
	d := &deviceproto.Diagnostics{
		Mode:"idle", I2COK:valuePtr(true), Magnet:"ok", Motion:"idle", TimeSync:"synced",
		TargetSeconds:valuePtr(state.targetAngle*deviceproto.DialSeconds/4096),
		RSSIDBm:valuePtr(-55), FreeInternalHeapBytes:valuePtr(uint32(196608)),
		FreePSRAMBytes:valuePtr(uint32(6*1024*1024)), ActiveFaults:[]deviceproto.Fault{},
	}
	if state.motorActive {
		d.Mode, d.Motion = "tracking", "moving"
	}
	if state.sensorOK {
		position := state.rawAngle*deviceproto.DialSeconds/4096
		d.PositionSeconds = &position
		offset := (position-*d.TargetSeconds+3*deviceproto.DialSeconds/2)%deviceproto.DialSeconds-deviceproto.DialSeconds/2
		d.ErrorSeconds = &offset
	}
	if fault := simulatedFault(state.fault); fault.Code != "" {
		d.ActiveFaults = append(d.ActiveFaults, fault)
		d.Mode = "fault"
	}
	switch state.fault {
	case "magnet_missing":
		d.Magnet = "missing"
	case "i2c_fault":
		d.I2COK, d.Magnet = valuePtr(false), "unknown"
	case "motor_stalled":
		d.Motion = "stalled"
	case "time_unsynced":
		d.TimeSync, d.TargetSeconds, d.ErrorSeconds = "unsynced", nil, nil
	}
	return d
}

package main

import (
	"strings"
	"time"
)

// LHM uses the same AMD GPU Package label for several ADL interfaces,
// including BOARD_POWER. Do not silently relabel it as verified board power.
func isAMDPackagePower(s Sensor) bool {
	group := strings.ToLower(s.Group)
	id := strings.ToLower(s.ID)
	name := strings.ToLower(s.Name)
	return (name == "gpu package power" || name == "gpu package") &&
		(strings.HasPrefix(group, "/gpu-amd/") || strings.HasPrefix(group, "/atigpu/") ||
			strings.HasPrefix(id, "libre:/gpu-amd/") || strings.HasPrefix(id, "libre:/atigpu/"))
}

const amdPowerScopeNote = "AMD GPU driver-reported power; board/package scope unverified"

type cpuPowerHealth struct {
	zeroSince time.Time
}

// A desktop CPU package reporting exactly zero is suspect. A single zero
// can occur during initialization; pause integration immediately, and give
// a more actionable warning if it persists. Direct AC readings and manual
// selections that intentionally omit CPU power are not subject to this gate.
func (h *cpuPowerHealth) check(c Config, sensors, selected []Sensor, now time.Time) string {
	_, direct, _ := selection(sensors)
	if c.Wall || (len(c.Selected) == 0 && direct) {
		h.zeroSince = time.Time{}
		return ""
	}
	found, zero := false, false
	for _, s := range selected {
		if strings.EqualFold(s.Name, "CPU Package Power") {
			found = true
			if s.Watts <= 0 {
				zero = true
			}
		}
	}
	if !found && len(c.Selected) == 0 {
		h.zeroSince = time.Time{}
		return "CPU package power missing; recording paused — check driver and administrator access"
	}
	if !zero {
		h.zeroSince = time.Time{}
		return ""
	}
	if h.zeroSince.IsZero() || now.Before(h.zeroSince) {
		h.zeroSince = now
	}
	if now.Sub(h.zeroSince) >= 10*time.Second {
		return "CPU package power stuck at 0 W; recording paused — check PawnIO and administrator access"
	}
	return "CPU package reports 0 W; verifying sensor before recording"
}

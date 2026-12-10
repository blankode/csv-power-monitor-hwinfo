package main

import (
	"strings"
	"testing"
	"time"
)

func TestAMDReportedPowerScope(t *testing.T) {
	ss := []Sensor{{"cpu", "CPU Package Power", "/intelcpu/0", 77}, {"libre:/gpu-amd/0/power/3", "GPU Package Power", "/gpu-amd/0", 323}}
	ids, _, warn := selection(ss)
	if len(ids) != 2 || !strings.Contains(warn, "scope unverified") {
		t.Fatalf("unexpected selection %v, %q", ids, warn)
	}
	ss = append(ss, Sensor{"board", "GPU Total Board Power", "/gpu-amd/0", 330})
	ids, _, warn = selection(ss)
	if len(ids) != 2 || ids[1] != "board" || warn != "" {
		t.Fatalf("explicit board power must win: %v, %q", ids, warn)
	}
}

func TestCPUPowerHealth(t *testing.T) {
	c := defaults()
	now := time.Now()
	ss := []Sensor{{"cpu", "CPU Package Power", "/intelcpu/0", 0}, {"gpu", "GPU Package Power", "/gpu-amd/0", 323}}
	var h cpuPowerHealth
	if msg := h.check(c, ss, ss, now); !strings.Contains(msg, "verifying") {
		t.Fatal(msg)
	}
	if msg := h.check(c, ss, ss, now.Add(11*time.Second)); !strings.Contains(msg, "stuck") {
		t.Fatal(msg)
	}
	ss[0].Watts = 77
	if msg := h.check(c, ss, ss, now.Add(12*time.Second)); msg != "" || !h.zeroSince.IsZero() {
		t.Fatal("CPU recovery failed", msg)
	}
	if msg := h.check(c, ss[1:], ss[1:], now); !strings.Contains(msg, "missing") {
		t.Fatal("missing CPU accepted", msg)
	}
	c.Selected = []string{"gpu"}
	if msg := h.check(c, ss, ss[1:], now); msg != "" {
		t.Fatal("manual GPU-only selection blocked", msg)
	}
	c.Selected = nil
	ac := []Sensor{{"wall", "Wall Power", "PSU", 400}}
	if msg := h.check(c, ac, ac, now); msg != "" {
		t.Fatal("direct wall reading blocked", msg)
	}
}

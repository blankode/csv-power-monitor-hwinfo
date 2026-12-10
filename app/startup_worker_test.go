package main

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestStartupWorkerNonBlockingAndRefresh(t *testing.T) {
	done := make(chan struct{})
	defer close(done)
	gate := make(chan struct{})
	entered := make(chan struct{})
	var enabled atomic.Bool
	var calls atomic.Int32
	w := newStartupWorker(done, time.Hour, func() (string, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-gate
		}
		if enabled.Load() {
			return "enabled", nil
		}
		return "absent", nil
	})
	<-entered
	if w.status() != "checking" {
		t.Fatal(w.status())
	}
	if !w.submit(func() { enabled.Store(true) }) {
		t.Fatal("could not queue action while query blocked")
	}
	if w.submit(func() { t.Error("duplicate action ran") }) {
		t.Fatal("accepted duplicate action")
	}
	close(gate)
	deadline := time.Now().Add(2 * time.Second)
	for w.pending.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if w.pending.Load() || w.status() != "enabled" {
		t.Fatalf("not refreshed after action: %s", w.status())
	}
}

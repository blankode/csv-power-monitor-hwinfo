package main

import (
	"sync/atomic"
	"time"
)

// The tray thread reads an atomic snapshot only. Task Scheduler queries and
// startup changes run serially off the window message thread.
type startupWorker struct {
	cached  atomic.Value // string
	pending atomic.Bool
	jobs    chan func()
	done    <-chan struct{}
}

func newStartupWorker(done <-chan struct{}, interval time.Duration, query func() (string, error)) *startupWorker {
	w := &startupWorker{jobs: make(chan func(), 1), done: done}
	w.cached.Store("checking")
	refresh := func() {
		status, err := query()
		if err != nil {
			status = "unavailable"
		}
		w.cached.Store(status)
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		refresh()
		for {
			select {
			case <-done:
				return
			case job := <-w.jobs:
				select {
				case <-done:
					w.pending.Store(false)
					return
				default:
				}
				job()
				refresh()
				w.pending.Store(false)
			case <-ticker.C:
				refresh()
			}
		}
	}()
	return w
}

func (w *startupWorker) status() string { return w.cached.Load().(string) }

func (w *startupWorker) submit(job func()) bool {
	if !w.pending.CompareAndSwap(false, true) {
		return false
	}
	select {
	case <-w.done:
		w.pending.Store(false)
		return false
	case w.jobs <- job:
		return true
	default:
		w.pending.Store(false)
		return false
	}
}

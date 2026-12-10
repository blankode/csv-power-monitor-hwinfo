//go:build !windows

package main

import (
	"errors"
	"time"
)

func readShared() ([]Sensor, time.Time, error) {
	return nil, time.Time{}, errors.New("Windows required")
}
func singleInstance() (func(), bool)                                                          { return func() {}, true }
func runTray(url string, done <-chan struct{}, stop func(), dir string, isNative func() bool) { <-done }

func handleUpdateHelper() bool { return false }

func hardwareAccessStatus(mode string) string { return "Hardware access: Windows required for integrated sensors" }

//go:build !windows

package main

import (
	"errors"
	"time"
)

func stopNative() {}
func readNative() ([]Sensor, time.Time, error) {
	return nil, time.Time{}, errors.New("Integrated sensors require Windows")
}

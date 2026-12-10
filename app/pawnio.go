package main

import (
	"strconv"
	"strings"
	"sync/atomic"
)

// v0.9.6 of LibreHardwareMonitor requires PawnIO 2.0 or newer.
const pawnMinimum = "2.0.0"
const pawnVersion = "2.2.0"
const pawnDigest = "1f519a22e47187f70a1379a48ca604981c4fcf694f4e65b734aaa74a9fba3032"
const pawnURL = "https://github.com/namazso/PawnIO.Setup/releases/download/2.2.0/PawnIO_setup.exe"

var driverSetupActive, driverRefresh atomic.Bool

func pawnVersionParts(s string) ([4]int, bool) {
	var result [4]int
	p := strings.Split(strings.TrimSpace(s), ".")
	if len(p) < 2 || len(p) > 4 {
		return result, false
	}
	for i, x := range p {
		n, e := strconv.Atoi(x)
		if e != nil || n < 0 {
			return result, false
		}
		result[i] = n
	}
	return result, true
}
func pawnAtLeast(s, minimum string) bool {
	a, ok := pawnVersionParts(s)
	b, ok2 := pawnVersionParts(minimum)
	if !ok || !ok2 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return true
}

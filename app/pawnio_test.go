package main

import "testing"

func TestPawnVersion(t *testing.T) {
	for _, c := range []struct {
		v    string
		want bool
	}{{"", false}, {"2.0.0", true}, {"2.0.0.0", true}, {"1.9.9.99", false}, {"2.2.0", true}, {"3.0", true}, {"bad", false}, {"2.-1.0", false}} {
		if got := pawnAtLeast(c.v, pawnMinimum); got != c.want {
			t.Errorf("%q: got %v want %v", c.v, got, c.want)
		}
	}
}

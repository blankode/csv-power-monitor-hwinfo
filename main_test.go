package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCSV(t *testing.T) {
	if _, err := os.Stat("../power.CSV"); os.IsNotExist(err) {
		t.Skip("Optional local hardware export not included in repository")
	}
	ss, _, e := parseCSV("../power.CSV")
	if e != nil {
		t.Fatal(e)
	}
	ids, raw, w, b, e := calc(ss, defaults())
	if e != nil {
		t.Fatal(e)
	}
	if len(ids) != 4 || len(b) != 6 {
		t.Fatalf("IDs %v breakdown %v", ids, b)
	}
	if math.Abs(w-(raw+30)/.9) > 1e-8 {
		t.Fatal(w)
	}
	t.Logf("selected %v measured %.2f W wall %.2f W", ids, raw, w)
}
func TestStats(t *testing.T) {
	n := time.Now().UnixMilli()
	s, _ := stats([]Sample{{n - 3600000, n, 350}}, n, 1.3)
	if math.Abs(s[0].Energy-.35) > 1e-9 || math.Abs(s[0].Cost-.455) > 1e-9 || s[0].Hours != 1 {
		t.Fatal(s)
	}
}
func TestWall(t *testing.T) {
	ss := []Sensor{{"a", "PSU Input Power", "PSU", 200}, {"b", "CPU Package Power", "CPU", 60}}
	_, _, w, b, e := calc(ss, defaults())
	if e != nil || w != 200 || len(b) != 1 {
		t.Fatal(w, b, e)
	}
}
func TestMissing(t *testing.T) {
	c := defaults()
	c.Selected = []string{"missing"}
	_, _, _, _, e := calc(nil, c)
	if e == nil {
		t.Fatal("expected missing sensor error")
	}
}

func TestActualExport(t *testing.T) {
	if _, err := os.Stat("../Hwinfostatistics.CSV"); os.IsNotExist(err) {
		t.Skip("Optional local hardware export not included in repository")
	}
	ss, stamp, err := parseCSV("../Hwinfostatistics.CSV")
	if err != nil {
		t.Fatal(err)
	}
	ids, raw, w, _, err := calc(ss, defaults())
	if err != nil || len(ids) != 2 || math.Abs(raw-268.097) > 0.001 {
		t.Fatal(ids, raw, w, stamp, err)
	}
	t.Logf("Actual export: %s CPU + GPU %.3f W, estimated wall %.3f W", stamp, raw, w)
}
func TestGrowingCSV(t *testing.T) {
	header := "Date,Time,CPU Package Power [W],Total Graphics Power (TGP) [W],\n"
	first := "10.12.2026,20:43:17.097,60,200,\n"
	tests := []struct {
		name, tail string
		watts      float64
	}{
		{"repeated header", header, 60},
		{"invalid date same width", "Date invalid,Time invalid,1,2,\n", 60},
		{"partial row", "10.12.2026,20:43:19.097,99,", 60},
		{"full width without newline", "10.12.2026,20:43:19.097,99,201,", 60},
		{"new complete record", header + "10.12.2026,20:43:19.097,99,201,\n", 99},
		{"large file", strings.Repeat(first, 30000) + header, 60},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "growing.csv")
			if err := os.WriteFile(p, []byte(header+first+tt.tail), 0600); err != nil {
				t.Fatal(err)
			}
			ss, _, err := parseCSV(p)
			if err != nil || len(ss) != 2 || ss[0].Watts != tt.watts {
				t.Fatal(ss, err)
			}
		})
	}
}
func TestCSVSemicolon(t *testing.T) {
	p := filepath.Join(t.TempDir(), "semicolon.csv")
	data := "\ufeffDate;Time;CPU Package Power [W];Total Graphics Power (TGP) [W]\r\n10.12.2026;20:43:17,097;60,5;200,2\r\n"
	// HWiNFO uses a period for fractional seconds in the provided export.
	data = strings.Replace(data, "17,097", "17.097", 1)
	if err := os.WriteFile(p, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	ss, _, err := parseCSV(p)
	if err != nil || len(ss) != 2 || ss[0].Watts != 60.5 {
		t.Fatal(ss, err)
	}
}

func TestFreshnessProgressAndClockSkew(t *testing.T) {
	now := time.Now()
	grace := 120 * time.Second
	old := now.Add(-time.Hour)
	var f freshness
	if live, _ := f.observe(old, now, grace); live {
		t.Fatal("Old CSV incorrectly live")
	}
	if live, _ := f.observe(old, now.Add(time.Second), grace); live {
		t.Fatal("Unchanged old CSV incorrectly live")
	}
	if live, changed := f.observe(old.Add(2*time.Second), now.Add(2*time.Second), grace); !live || !changed {
		t.Fatal("New row with mismatched clock not accepted")
	}
	if live, changed := f.observe(old.Add(2*time.Second), now.Add(40*time.Second), grace); !live || changed {
		t.Fatal("Duplicate timestamp must not be a new reading")
	}
	if live, _ := f.observe(old.Add(2*time.Second), now.Add(123*time.Second), grace); live {
		t.Fatal("Stopped logger incorrectly live")
	}
	if live, changed := f.observe(old.Add(4*time.Second), now.Add(124*time.Second), grace); !live || !changed {
		t.Fatal("Logger did not recover")
	}
}
func TestFreshnessInitialAge(t *testing.T) {
	now := time.Now()
	var f freshness
	grace := 120 * time.Second
	stamp := now.Add(-119 * time.Second)
	if live, _ := f.observe(stamp, now, grace); !live {
		t.Fatal("Recent sample rejected")
	}
	if live, _ := f.observe(stamp, now.Add(2*time.Second), grace); live {
		t.Fatal("Initial read must not reset actual age")
	}
}
func TestNoDuplicateRecording(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sample.csv")
	now := time.Now().Truncate(time.Millisecond)
	head := "Date,Time,CPU Package Power [W],Total Board Power (TBP) [W],Total Power [W],Total Power [W]\n"
	row := func(t time.Time) string { return t.Format("02.01.2006,15:04:05.000") + ",50,200,4,5\n" }
	if e := os.WriteFile(p, []byte(head+row(now.Add(-4*time.Second))), 0600); e != nil {
		t.Fatal(e)
	}
	c := defaults()
	c.Mode = "csv"
	c.CSV = p
	f, err := os.OpenFile(filepath.Join(t.TempDir(), "history.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	a := &App{c: c, file: f}
	a.poll()
	a.poll()
	if len(a.history) != 0 || !a.live {
		t.Fatal(a.status, a.history)
	}
	if e := os.WriteFile(p, []byte(head+row(now.Add(-4*time.Second))+row(now.Add(-2*time.Second))), 0600); e != nil {
		t.Fatal(e)
	}
	a.poll()
	a.poll()
	if len(a.history) != 1 {
		t.Fatal(a.history)
	}
	if got := a.history[0].End - a.history[0].Start; got != 2000 {
		t.Fatal(got)
	}
	if math.Abs(a.watts-(50+200+4+5+30)/.9) > 1e-8 {
		t.Fatal(a.watts)
	}
}

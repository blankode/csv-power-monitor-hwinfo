package main

import (
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLibrePowerAndOverlap(t *testing.T) {
	input := `{"Children":[{"SensorId":"/intelcpu/0/power/0","Type":"Power","Text":"CPU Package","RawValue":70.5},{"SensorId":"/intelcpu/0/power/1","Type":"Power","Text":"CPU Cores","Value":"50 W"},{"SensorId":"/gpu-amd/0/power/0","Type":"Power","Text":"GPU Board Power","RawValue":"180 W"},{"SensorId":"/gpu-amd/0/power/1","Type":"Power","Text":"GPU Package","RawValue":120},{"SensorId":"/gpu-amd/0/power/2","Type":"Power","Text":"Unavailable","RawValue":null},{"SensorId":"/gpu-amd/0/temp/0","Type":"Temperature","Text":"GPU Core","RawValue":60}]}`
	ss, e := parseLibre(strings.NewReader(input))
	if e != nil || len(ss) != 4 {
		t.Fatalf("sensors: %v %v", ss, e)
	}
	_, raw, w, _, e := calc(ss, defaults())
	if e != nil || math.Abs(raw-250.5) > 1e-8 || math.Abs(w-280.5/.9) > 1e-8 {
		t.Fatalf("raw %v wall %v error %v", raw, w, e)
	}
}
func TestCalendarMonthBoundary(t *testing.T) {
	months := map[string]Stat{}
	start := time.Date(2025, 12, 31, 23, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	addMonth(months, Sample{start.UnixMilli(), end.UnixMilli(), 1000}, time.UTC)
	got := calendar(months, 1.25)
	if len(got.Months) != 2 || len(got.Years) != 2 || got.Months[0].Period != "2026-01" || got.Months[0].Energy != 1 || got.Total.Energy != 2 || got.Total.Cost != 2.5 || got.Total.Hours != 2 {
		t.Fatalf("unexpected: %+v", got)
	}
}
func TestLibreCSVCompatibility(t *testing.T) {
	dir := t.TempDir()
	stamp := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	ss := []Sensor{{"libre:cpu", "CPU Package Power", "/intelcpu/0", 70}, {"libre:gpu", "GPU Total Board Power", "/gpu-amd/0", 180}}
	for i := 0; i < 2; i++ {
		if e := appendSensorCSV(dir, "libre", stamp.Add(time.Duration(i)*time.Second), ss); e != nil {
			t.Fatal(e)
		}
	}
	paths, e := filepath.Glob(filepath.Join(dir, "sensor-logs", "libre", "*.csv"))
	if e != nil || len(paths) != 1 {
		t.Fatalf("paths %v %v", paths, e)
	}
	got, ts, e := parseCSV(paths[0])
	if e != nil || len(got) != 2 || !ts.Equal(stamp.Add(time.Second)) {
		t.Fatalf("%v %v %v", got, ts, e)
	}
	f, e := os.OpenFile(paths[0], os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := f.WriteString("partial"); e != nil {
		f.Close()
		t.Fatal(e)
	}
	if e := f.Close(); e != nil {
		t.Fatal(e)
	}
	if e := appendSensorCSV(dir, "libre", stamp.Add(2*time.Second), ss); e != nil {
		t.Fatal(e)
	}
	got, ts, e = parseCSV(paths[0])
	if e != nil || len(got) != 2 || !ts.Equal(stamp.Add(2*time.Second)) {
		t.Fatalf("repair %v %v %v", got, ts, e)
	}
	// Verify repair did not overwrite either of the previously complete rows.
	data, e := os.ReadFile(paths[0])
	if e != nil {
		t.Fatal(e)
	}
	rows, e := csv.NewReader(strings.NewReader(string(data))).ReadAll()
	if e != nil || len(rows) != 4 {
		t.Fatalf("expected header plus three complete rows: %v %v", rows, e)
	}
	for i := 1; i < len(rows); i++ {
		if rows[i][1] != stamp.Add(time.Duration(i-1)*time.Second).Format("15:04:05.000") {
			t.Fatalf("previous row overwritten: %v", rows)
		}
	}
	// A crash during the very first header must also be recoverable.
	if e := os.WriteFile(paths[0], []byte("Date,Ti"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := appendSensorCSV(dir, "libre", stamp.Add(3*time.Second), ss); e != nil {
		t.Fatal(e)
	}
	got, ts, e = parseCSV(paths[0])
	if e != nil || len(got) != 2 || !ts.Equal(stamp.Add(3*time.Second)) {
		t.Fatalf("header repair %v %v %v", got, ts, e)
	}
	if e := appendSensorCSV(dir, "libre", stamp.Add(3*time.Second), ss[:1]); e != nil {
		t.Fatal(e)
	}
	paths, _ = filepath.Glob(filepath.Join(dir, "sensor-logs", "libre", "*.csv"))
	if len(paths) != 2 {
		t.Fatal("schema rotation failed")
	}
}

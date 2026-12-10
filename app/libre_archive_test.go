package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLibreArchiveReset(t *testing.T) {
	dir := t.TempDir()
	stamp := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	ss := []Sensor{{"cpu", "CPU Package Power", "/intelcpu/0", 70}}
	a := &App{dir: dir, c: defaults(), history: []Sample{{1, 2, 300}}, months: map[string]Stat{"2026-01": {Energy: 1}}}
	ledger := filepath.Join(dir, "history.jsonl")
	if err := os.WriteFile(ledger, []byte("keep history\n"), 0600); err != nil {
		t.Fatal(err)
	}
	old, err := writeSensorCSV(dir, "libre", stamp.AddDate(0, -1, 0), ss)
	if err != nil {
		t.Fatal(err)
	}
	path, err := writeSensorCSV(dir, "libre", stamp, ss)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = writeSensorCSV(dir, "libre", stamp.Add(time.Second), ss); err != nil {
		t.Fatal(err)
	}
	a.libreArchive.setPath(path)
	info := a.libreArchive.info("native")
	f, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.CanReset || info.Path != path || info.SizeBytes != f.Size() {
		t.Fatalf("bad info %+v", info)
	}
	req := func(rev uint64, confirm bool) int {
		w := httptest.NewRecorder()
		a.resetLibreCSV(w, httptest.NewRequest("POST", "/reset-libre-csv", strings.NewReader(fmt.Sprintf(`{"revision":%d,"confirm":%t}`, rev, confirm))))
		return w.Code
	}
	if req(info.Revision, false) != 400 || req(info.Revision+1, true) != 409 {
		t.Fatal("unconfirmed or stale reset accepted")
	}
	a.c.Mode = "csv"
	if req(info.Revision, true) != 409 {
		t.Fatal("HWiNFO reset accepted")
	}
	a.c.Mode = "native"
	if req(info.Revision, true) != 200 {
		t.Fatal("reset failed")
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("active raw file was not removed", err)
	}
	if got := a.libreArchive.info("native"); got.Exists || got.CanReset || got.SizeBytes != 0 {
		t.Fatalf("bad reset state %+v", got)
	}
	newPath, err := writeSensorCSV(dir, "libre", stamp.Add(2*time.Second), ss)
	if err != nil || newPath != path {
		t.Fatal(newPath, err)
	}
	a.libreArchive.setPath(newPath)
	if req(info.Revision, true) != 409 {
		t.Fatal("old reset reused")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	if _, err = os.Stat(old); err != nil {
		t.Fatal("previous month removed", err)
	}
	b, err := os.ReadFile(ledger)
	if err != nil || string(b) != "keep history\n" || len(a.history) != 1 || a.months["2026-01"].Energy != 1 {
		t.Fatal("history changed", err)
	}
	// Rotation invalidates a confirmation from the prior layout.
	oldRev := a.libreArchive.revision
	next, err := writeSensorCSV(dir, "libre", stamp, append(ss, Sensor{"gpu", "GPU Package Power", "/gpu-amd/0", 300}))
	if err != nil {
		t.Fatal(err)
	}
	a.libreArchive.setPath(next)
	if req(oldRev, true) != 409 {
		t.Fatal("layout rotation accepted stale confirmation")
	}
	if _, err = os.Stat(next); err != nil {
		t.Fatal(err)
	}
}

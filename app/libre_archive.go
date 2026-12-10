package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
)

// The App mutex serializes archive writes, state inspection and resets.
// Revision identifies the current file selection, so a stale browser cannot
// reset a different layout/month or reset a newly recreated file twice.
type libreArchive struct {
	path       string
	revision   uint64
	writeError string
}

type libreArchiveInfo struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	Exists    bool   `json:"exists"`
	CanReset  bool   `json:"canReset"`
	Revision  uint64 `json:"revision"`
	Status    string `json:"status"`
}

func isLibreMode(mode string) bool { return mode == "native" || mode == "libre" }

func (l *libreArchive) setPath(path string) {
	if l.path != path {
		l.path = path
		l.revision++
	}
}

func (l *libreArchive) info(mode string) libreArchiveInfo {
	v := libreArchiveInfo{Revision: l.revision}
	if !isLibreMode(mode) {
		v.Status = "Select and apply a LibreHardwareMonitor source to enable CSV logging."
		return v
	}
	v.Path = l.path
	if l.writeError != "" {
		v.Status = "CSV write failed: " + l.writeError
		return v
	}
	if l.path == "" {
		v.Status = "Waiting for the first successful sensor CSV write."
		return v
	}
	f, err := os.Lstat(l.path)
	if errors.Is(err, os.ErrNotExist) {
		v.Status = "Waiting for the next sensor reading to recreate the CSV."
		return v
	}
	if err != nil {
		v.Status = "Cannot read CSV file size: " + err.Error()
		return v
	}
	if !f.Mode().IsRegular() {
		v.Status = "CSV path is not a regular file."
		return v
	}
	v.SizeBytes, v.Exists, v.CanReset = f.Size(), true, true
	v.Status = "Last successfully written sensor CSV. Size updates automatically."
	return v
}

func (l *libreArchive) reset(dir, mode string, revision uint64) error {
	if !isLibreMode(mode) || l.path == "" || l.revision != revision || l.writeError != "" {
		return errors.New("Active CSV changed or is unavailable; refresh settings and confirm again")
	}
	// Never accept a path supplied by a browser. Only the exact generated
	// LibreHardwareMonitor archive inside the application's own directory.
	if filepath.Dir(l.path) != filepath.Join(dir, "sensor-logs", "libre") || filepath.Ext(l.path) != ".csv" {
		return errors.New("Refusing to reset a file outside the LibreHardwareMonitor archive")
	}
	f, err := os.Lstat(l.path)
	if err != nil {
		return fmt.Errorf("Cannot access active CSV: %w", err)
	}
	if !f.Mode().IsRegular() {
		return errors.New("Refusing to reset a non-regular file")
	}
	if err = os.Remove(l.path); err != nil {
		return fmt.Errorf("Could not delete CSV; close any program using it and retry: %w", err)
	}
	l.revision++
	return nil
}

func (a *App) resetLibreCSV(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Revision *uint64 `json:"revision"`
		Confirm  bool    `json:"confirm"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil || req.Revision == nil || !req.Confirm {
		http.Error(w, "Explicit CSV reset confirmation required", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.libreArchive.reset(a.dir, a.c.Mode, *req.Revision); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(a.libreArchive.info(a.c.Mode))
}

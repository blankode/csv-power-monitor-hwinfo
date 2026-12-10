package main

import (
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// HWiNFO-compatible shape, not an identical set of sensor columns. Keep one
// file per month and sensor layout, so a sensor change never shifts columns.
// This archive is separate from energy intervals (history.jsonl).
func appendSensorCSV(dir, source string, stamp time.Time, ss []Sensor) error {
	if len(ss) == 0 {
		return nil
	}
	sensors := append([]Sensor(nil), ss...)
	sort.Slice(sensors, func(i, j int) bool { return sensors[i].ID < sensors[j].ID })
	header := []string{"Date", "Time"}
	keys := []string{source}
	row := []string{stamp.Format("02.01.2006"), stamp.Format("15:04:05.000")}
	for _, s := range sensors {
		if !valid(s.Watts) {
			continue
		}
		name := strings.NewReplacer("\n", " ", "\r", " ").Replace(s.Name)
		header = append(header, name+" [W]")
		keys = append(keys, s.ID+"\x00"+s.Group+"\x00"+name)
		row = append(row, strconv.FormatFloat(s.Watts, 'f', 3, 64))
	}
	if len(header) == 2 {
		return nil
	}
	hash := sha256.Sum256([]byte(strings.Join(keys, "\x01")))
	folder := filepath.Join(dir, "sensor-logs", source)
	if e := os.MkdirAll(folder, 0700); e != nil {
		return e
	}
	path := filepath.Join(folder, fmt.Sprintf("%s-%x.csv", stamp.Format("2006-01"), hash[:8]))
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	fi, e := f.Stat()
	if e != nil {
		return e
	}
	w := csv.NewWriter(f)
	w.UseCRLF = true
	if fi.Size() > 0 {
		// Repair a torn final write before appending, without changing valid rows.
		var last [1]byte
		if _, e = f.ReadAt(last[:], fi.Size()-1); e != nil {
			return e
		}
		if last[0] != '\n' {
			pos := fi.Size() - 1
			for ; pos >= 0; pos-- {
				if _, e = f.ReadAt(last[:], pos); e != nil {
					return e
				}
				if last[0] == '\n' {
					break
				}
			}
			if e = f.Truncate(pos + 1); e != nil {
				return e
			}
			if pos < 0 {
				if e = w.Write(header); e != nil {
					return e
				}
			}
		}
	} else if e = w.Write(header); e != nil {
		return e
	}
	if e = w.Write(row); e != nil {
		return e
	}
	w.Flush()
	return w.Error()
}

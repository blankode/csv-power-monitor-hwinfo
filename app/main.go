package main

import (
	"bufio"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web/index.html
var page []byte

//go:embed icon.ico
var favicon []byte

const version = "3.6.3"

type Sensor struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Group string  `json:"group"`
	Watts float64 `json:"watts"`
}
type Config struct {
	Price        float64  `json:"price"`
	Mode         string   `json:"mode"`
	CSV          string   `json:"csv"`
	Selected     []string `json:"selected"`
	Wall         bool     `json:"wall"`
	Extra        float64  `json:"extra"`
	Efficiency   float64  `json:"efficiency"`
	Runtime      float64  `json:"runtime"`
	StaleSeconds int      `json:"staleSeconds"`
}
type Sample struct {
	Start int64
	End   int64
	Watts float64
}
type Stat struct {
	Energy float64 `json:"energy"`
	Cost   float64 `json:"cost"`
	Hours  float64 `json:"hours"`
	Avg    float64 `json:"avg"`
	Peak   float64 `json:"peak"`
}
type App struct {
	mu           sync.Mutex
	c            Config
	dir          string
	sensors      []Sensor
	auto         []string
	breakdown    []Sensor
	raw, watts   float64
	live         bool
	status       string
	history      []Sample
	months       map[string]Stat
	last         time.Time
	lastW        float64
	file         *os.File
	done         chan struct{}
	once         sync.Once
	freshness    freshness
	observedAt   time.Time
	sampleStamp  time.Time
	diagnostic   string
	cpuHealth    cpuPowerHealth
	libreArchive libreArchive
}

func defaults() Config {
	return Config{Price: 1, Mode: "native", Extra: 30, Efficiency: 90, Runtime: 24, StaleSeconds: 120}
}
func valid(w float64) bool { return !math.IsNaN(w) && !math.IsInf(w, 0) && w >= 0 && w < 100000 }
func selection(ss []Sensor) ([]string, bool, string) {
	var ids []string
	cpu, gpu := false, false
	seen := map[string]bool{}
	for _, s := range ss {
		n := strings.ToLower(s.Name)
		g := strings.ToLower(s.Group)
		if (strings.Contains(n, "input power") && (strings.Contains(g, "psu") || strings.Contains(g, "power supply") || strings.Contains(n, "psu"))) || n == "system ac power" || n == "wall power" {
			return []string{s.ID}, true, ""
		}
	}
	for _, s := range ss {
		n := strings.ToLower(s.Name)
		g := strings.ToLower(s.Group)
		if n == "cpu package power" {
			key := "cpu:" + g
			if !seen[key] {
				ids = append(ids, s.ID)
				seen[key] = true
				cpu = true
			}
		}
	}
	gpuFallback, amdAmbiguous := false, false
	for _, names := range [][]string{{"total board power (tbp)", "gpu total board power", "gpu board power"}, {"total graphics power (tgp)", "gpu package power", "gpu package"}, {"gpu power"}} {
		for _, sensor := range ss {
			n := strings.ToLower(sensor.Name)
			g := strings.ToLower(sensor.Group)
			key := "gpu:" + g
			if seen[key] {
				continue
			}
			for _, name := range names {
				if n == name {
					ids = append(ids, sensor.ID)
					seen[key] = true
					gpu = true
					if n == "gpu package power" || n == "gpu package" || n == "gpu power" {
						if isAMDPackagePower(sensor) {
							amdAmbiguous = true
						} else {
							gpuFallback = true
						}
					}
					break
				}
			}
		}
	}
	for _, s := range ss {
		n := strings.ToLower(s.Name)
		g := strings.ToLower(s.Group)
		if n == "total power" && (strings.Contains(g, "dimm") || strings.Contains(g, "ddr") || g == "csv ram") {
			ids = append(ids, s.ID)
		}
	}
	warn := ""
	if !cpu || !gpu {
		warn = "Missing CPU or GPU total power; estimate may be incomplete"
	} else if gpuFallback {
		warn = "GPU board power not separately identified; using reported GPU power"
	} else if amdAmbiguous {
		warn = amdPowerScopeNote
	}
	return ids, false, warn
}
func calc(ss []Sensor, c Config) (ids []string, raw, w float64, breakdown []Sensor, err error) {
	ids, direct, warn := selection(ss)
	_ = warn
	if len(c.Selected) > 0 {
		ids = c.Selected
		direct = c.Wall
	} else {
		direct = direct || c.Wall
	}
	if len(ids) == 0 {
		return ids, 0, 0, nil, errors.New("No suitable power sensors")
	}
	for _, id := range ids {
		found := false
		for _, s := range ss {
			if s.ID == id && valid(s.Watts) {
				raw += s.Watts
				breakdown = append(breakdown, s)
				found = true
				break
			}
		}
		if !found {
			return ids, 0, 0, nil, errors.New("Selected sensor unavailable")
		}
	}
	w = raw
	if !direct {
		w = (raw + c.Extra) / (c.Efficiency / 100)
		breakdown = append(breakdown, Sensor{Name: "Other hardware (estimated)", Watts: c.Extra}, Sensor{Name: "PSU losses (estimated)", Watts: w - raw - c.Extra})
	}
	return
}

// HWiNFO writes one physical CSV line per sensor snapshot. Read only
// newline-terminated records from a fixed-size snapshot of the growing file.
func csvRecord(line string, sep rune) ([]string, error) {
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(line, "\ufeff")))
	r.Comma = sep
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	return r.Read()
}
func csvHeader(row []string) bool {
	return len(row) > 2 && strings.EqualFold(strings.TrimSpace(row[0]), "Date") && strings.EqualFold(strings.TrimSpace(row[1]), "Time")
}
func csvStamp(row []string) time.Time {
	if len(row) < 2 {
		return time.Time{}
	}
	stamp := strings.TrimSpace(row[0]) + " " + strings.ReplaceAll(strings.TrimSpace(row[1]), ",", ".")
	for _, layout := range []string{"02.01.2006 15:04:05.999", "2.1.2006 15:04:05.999", "2006-01-02 15:04:05.999", "01/02/2006 15:04:05.999", "02/01/2006 15:04:05.999", "1/2/2006 15:04:05.999", "02-01-2006 15:04:05.999", "2006/01/02 15:04:05.999", "02.01.2006 3:04:05.999 PM", "01/02/2006 3:04:05.999 PM"} {
		if t, e := time.ParseInLocation(layout, stamp, time.Local); e == nil {
			return t
		}
	}
	return time.Time{}
}
func csvSensors(head, row []string, sep rune) []Sensor {
	ss := []Sensor{}
	for i, h := range head {
		h = strings.TrimSpace(h)
		if !strings.HasSuffix(h, "[W]") {
			continue
		}
		name := strings.TrimSpace(strings.TrimSuffix(h, "[W]"))
		val := strings.TrimSpace(row[i])
		if sep != ',' {
			val = strings.ReplaceAll(val, ",", ".")
		}
		w, e := strconv.ParseFloat(val, 64)
		if e != nil || !valid(w) {
			continue
		}
		g := "CSV"
		if strings.EqualFold(name, "Total Power") {
			g = "CSV RAM"
		}
		ss = append(ss, Sensor{fmt.Sprintf("csv:%d", i), name, g, w})
	}
	return ss
}
func parseCSV(path string) ([]Sensor, time.Time, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, time.Time{}, e
	}
	defer f.Close()
	fi, e := f.Stat()
	if e != nil {
		return nil, time.Time{}, e
	}
	// Restrict reads to bytes present at open time; HWiNFO may append concurrently.
	br := bufio.NewReader(io.NewSectionReader(f, 0, fi.Size()))
	line, e := br.ReadString('\n')
	if e != nil {
		return nil, time.Time{}, errors.New("Waiting for complete HWiNFO CSV header")
	}
	var head []string
	sep := ','
	for _, candidate := range []rune{',', ';', '\t'} {
		row, err := csvRecord(line, candidate)
		if err == nil && csvHeader(row) {
			head, sep = row, candidate
			break
		}
	}
	if head == nil {
		return nil, time.Time{}, errors.New("Unsupported CSV header; select an HWiNFO sensor log")
	}
	const tailSize = int64(1024 * 1024)
	if fi.Size() > tailSize {
		br = bufio.NewReader(io.NewSectionReader(f, fi.Size()-tailSize, tailSize))
		_, _ = br.ReadString('\n') // discard possibly partial first line
	}
	var latest []Sensor
	var stamp time.Time
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			break
		} // never accept a partially written final line
		row, err := csvRecord(line, sep)
		if err != nil {
			continue
		}
		if csvHeader(row) {
			// Repeated identical headers (including HWiNFO's footer) are harmless.
			// A changed layout invalidates readings from the old columns.
			if strings.Join(head, "\x00") != strings.Join(row, "\x00") {
				head = row
				latest, stamp = nil, time.Time{}
			}
			continue
		}
		if len(row) != len(head) {
			continue
		}
		t := csvStamp(row)
		if t.IsZero() {
			continue
		}
		ss := csvSensors(head, row, sep)
		if len(ss) == 0 {
			continue
		}
		latest, stamp = ss, t
	}
	if len(latest) == 0 {
		return nil, time.Time{}, errors.New("Waiting for a complete HWiNFO CSV reading")
	}
	return latest, stamp, nil
}

// Freshness is based on actual progression, not just wall-clock agreement.
// A historical file cannot become live solely because we opened it.
type freshness struct {
	stamp, arrived time.Time
	cadence        time.Duration
	verified       bool
}

func (f *freshness) observe(stamp, now time.Time, grace time.Duration) (live, changed bool) {
	if stamp.IsZero() {
		return false, false
	}
	if f.stamp.IsZero() {
		f.stamp, f.arrived = stamp, now
		f.verified = now.Sub(stamp) <= grace && stamp.Sub(now) <= 10*time.Second
		if f.verified && now.After(stamp) {
			f.arrived = stamp
		}
		return f.verified, true
	}
	if !stamp.Equal(f.stamp) {
		d := stamp.Sub(f.stamp)
		if d > 0 && d <= grace {
			f.cadence = d
		}
		// A backwards jump is a clock correction or a restarted log, not elapsed energy.
		f.stamp, f.arrived, f.verified = stamp, now, true
		return true, true
	}
	return f.verified && now.Sub(f.arrived) <= grace, false
}
func (a *App) poll() {
	a.mu.Lock()
	c := a.c
	a.mu.Unlock()
	var ss []Sensor
	var t time.Time
	var e error
	if c.Mode != "native" {
		stopNative()
	}
	if c.Mode == "native" {
		if driverRefresh.Swap(false) || driverSetupActive.Load() {
			stopNative()
			a.mu.Lock()
			a.last = time.Time{}
			a.freshness = freshness{}
			a.live = false
			a.status = "Refreshing integrated sensors"
			a.mu.Unlock()
		}
		if driverSetupActive.Load() {
			a.mu.Lock()
			a.status = "PawnIO setup in progress; sensor recording paused"
			a.mu.Unlock()
			return
		}
		ss, t, e = readNative()
	} else if c.Mode == "csv" {
		ss, t, e = parseCSV(c.CSV)
	} else if c.Mode == "libre" {
		ss, t, e = readLibre()
	} else {
		ss, t, e = readShared()
	}
	now := time.Now()
	grace := time.Duration(c.StaleSeconds) * time.Second
	if grace < 30*time.Second {
		grace = 120 * time.Second
	}
	_, raw, w, b, ce := calc(ss, c)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.c.Mode != c.Mode || a.c.CSV != c.CSV || a.c.Efficiency != c.Efficiency || a.c.Extra != c.Extra || a.c.Wall != c.Wall || a.c.StaleSeconds != c.StaleSeconds || strings.Join(a.c.Selected, ",") != strings.Join(c.Selected, ",") {
		return
	}
	if c.Mode == "native" && (driverSetupActive.Load() || driverRefresh.Load()) {
		a.live = false
		a.last = time.Time{}
		a.freshness = freshness{}
		a.cpuHealth = cpuPowerHealth{}
		return
	}
	if e != nil {
		a.cpuHealth = cpuPowerHealth{}
		if c.Mode == "libre" || c.Mode == "native" {
			a.last = time.Time{}
		}
		// A temporary read error during logging must not erase the last valid reading.
		a.diagnostic = "Read retry: " + e.Error()
		if !a.sampleStamp.IsZero() {
			a.diagnostic += " | Last valid timestamp: " + a.sampleStamp.Format(time.RFC3339)
		}
		if a.live && !a.freshness.arrived.IsZero() && now.Sub(a.freshness.arrived) <= grace {
			a.status = "Waiting for next sensor reading (last valid reading)"
			return
		}
		a.live = false
		a.status = e.Error()
		a.last = time.Time{}
		return
	}
	previousStamp := a.freshness.stamp
	previousCadence := a.freshness.cadence
	live, changed := a.freshness.observe(t, now, grace)
	a.sampleStamp = t
	a.observedAt = a.freshness.arrived
	a.diagnostic = fmt.Sprintf("Last CSV/sensor timestamp: %s | Last new reading: %s ago | Timeout: %ds", t.Format("2006-01-02 15:04:05.000 MST"), now.Sub(a.observedAt).Round(time.Second), int(grace.Seconds()))
	if c.Mode == "csv" {
		if info, err := os.Stat(c.CSV); err == nil {
			a.diagnostic += fmt.Sprintf(" | CSV last modified: %s (%s ago)", info.ModTime().Format("15:04:05"), now.Sub(info.ModTime()).Round(time.Second))
		}
	}
	if a.freshness.cadence > 0 {
		a.diagnostic += fmt.Sprintf(" | Sensor interval: %s", a.freshness.cadence.Round(time.Millisecond))
	}
	if t.Sub(now) > 10*time.Second || now.Sub(t) > grace {
		a.diagnostic += " | Timestamp is outside the live window; checking row progression"
	}
	a.sensors = ss
	a.auto, _, _ = selection(ss)
	if !live {
		a.live = false
		a.status = "Waiting for fresh sensor data; check selected sensor source"
		a.last = time.Time{}
		return
	}
	if (c.Mode == "libre" || c.Mode == "native") && changed {
		path, err := writeSensorCSV(a.dir, "libre", now, ss)
		if err != nil {
			a.libreArchive.setPath("")
			a.libreArchive.writeError = err.Error()
			a.diagnostic += " | CSV archive write failed: " + err.Error()
		} else {
			a.libreArchive.setPath(path)
			a.libreArchive.writeError = ""
		}
	}
	if ce != nil {
		a.cpuHealth = cpuPowerHealth{}
		a.live = false
		a.status = ce.Error()
		a.last = time.Time{}
		return
	}
	// Do not integrate a known-invalid CPU interval into long-term energy.
	// Keep raw readings in the archive and settings sensor list for diagnosis.
	if c.Mode == "native" || c.Mode == "libre" {
		if reason := a.cpuHealth.check(c, ss, b, now); reason != "" {
			a.raw, a.watts, a.breakdown = raw, w, b
			a.live = false
			a.status = reason
			a.diagnostic += " | Consumption recording paused; raw sensor CSV retained"
			a.last = time.Time{}
			return
		}
	} else {
		a.cpuHealth = cpuPowerHealth{}
	}
	a.raw = raw
	a.watts = w
	a.breakdown = b
	a.live = true
	a.status = "Live"
	// Keep the measurement limitation in diagnostics, including manual selections.
	for _, sensor := range b {
		if isAMDPackagePower(sensor) {
			a.diagnostic += " | " + amdPowerScopeNote
			break
		}
	}
	if len(c.Selected) == 0 {
		_, _, warn := selection(ss)
		if warn != "" && warn != amdPowerScopeNote {
			a.status = warn
		}
	}
	if !changed {
		return
	}
	// Integrate only once per new sensor timestamp. Never extrapolate through sleep,
	// a stopped logger, a backwards timestamp, or an unusually large missing interval.
	d := t.Sub(previousStamp)
	maxGap := grace
	if previousCadence > 0 {
		maxGap = min(grace, max(10*time.Second, previousCadence*4))
	}
	if !a.last.IsZero() && d > 0 && d <= maxGap && now.Sub(a.last) <= grace {
		// Use sensor time when it agrees with the PC clock; otherwise anchor the interval to arrival.
		end := now.UnixMilli()
		if !t.After(now) && now.Sub(t) <= grace {
			end = t.UnixMilli()
		}
		start := end - d.Milliseconds()
		if len(a.history) > 0 {
			start = max(start, a.history[len(a.history)-1].End)
		}
		if end > start {
			p := Sample{start, end, (a.lastW + w) / 2}
			if a.file != nil {
				bb, _ := json.Marshal(p)
				if _, err := a.file.Write(append(bb, '\n')); err != nil {
					a.status = "History write failed: " + err.Error()
				} else {
					a.history = append(a.history, p)
					if a.months == nil {
						a.months = make(map[string]Stat)
					}
					addMonth(a.months, p, time.Local)
				}
			} else {
				a.status = "History storage unavailable"
			}
		}
	}
	a.last = now
	a.lastW = w
	cut := now.Add(-30 * 24 * time.Hour).UnixMilli()
	i := 0
	for i < len(a.history) && a.history[i].End < cut {
		i++
	}
	if i > 0 {
		a.history = a.history[i:]
	}
}
func stats(h []Sample, now int64, price float64) ([]Stat, []*float64) {
	out := make([]Stat, 3)
	sums := make([]float64, 96)
	dur := make([]float64, 96)
	for _, p := range h {
		for i, hrs := range []int64{24, 168, 720} {
			start := max(p.Start, now-hrs*3600000)
			end := min(p.End, now)
			if end <= start {
				continue
			}
			d := float64(end-start) / 3600000
			out[i].Hours += d
			out[i].Energy += p.Watts * d / 1000
			out[i].Peak = max(out[i].Peak, p.Watts)
		}
		base := now - 86400000
		start := max(p.Start, base)
		end := min(p.End, now)
		for start < end {
			idx := int((start - base) / 900000)
			if idx < 0 || idx >= 96 {
				break
			}
			next := min(end, base+int64(idx+1)*900000)
			d := float64(next - start)
			sums[idx] += d * p.Watts
			dur[idx] += d
			start = next
		}
	}
	for i := range out {
		out[i].Cost = out[i].Energy * price
		if out[i].Hours > 0 {
			out[i].Avg = out[i].Energy * 1000 / out[i].Hours
		}
	}
	chart := make([]*float64, 96)
	for i := range chart {
		if dur[i] > 0 {
			x := sums[i] / dur[i]
			chart[i] = &x
		}
	}
	return out, chart
}
func (a *App) stop() { a.once.Do(func() { close(a.done) }) }
func (a *App) save() error {
	b, e := json.MarshalIndent(a.c, "", "  ")
	if e != nil {
		return e
	}
	return os.WriteFile(filepath.Join(a.dir, "settings.json"), b, 0600)
}
func main() {
	if handleUpdateHelper() {
		return
	}
	release, ok := singleInstance()
	if !ok {
		return
	}
	defer release()
	base, e := os.UserConfigDir()
	if e != nil {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "PowerMonitor-v3")
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	a := &App{c: defaults(), dir: dir, done: make(chan struct{}), status: "Waiting for sensor source", months: make(map[string]Stat)}
	if b, e := os.ReadFile(filepath.Join(dir, "settings.json")); e == nil {
		json.Unmarshal(b, &a.c)
	} else {
		for _, oldDir := range []string{"PowerMonitor-v2", "PowerMonitor", "PowerMonitorHWiNFO"} {
			if b, e := os.ReadFile(filepath.Join(base, oldDir, "settings.json")); e == nil {
				var old struct {
					Price *float64 `json:"price"`
					Mode  string   `json:"mode"`
					CSV   string   `json:"csv"`
				}
				if json.Unmarshal(b, &old) == nil {
					if old.Price != nil && valid(*old.Price) {
						a.c.Price = *old.Price
					}
					if old.Mode == "csv" && old.CSV != "" {
						a.c.Mode = old.Mode
						a.c.CSV = old.CSV
					}
					_ = a.save()
					break
				}
			}
		}
	}
	if a.c.StaleSeconds < 30 || a.c.StaleSeconds > 600 {
		a.c.StaleSeconds = 120
	}
	if a.c.Efficiency <= 0 || a.c.Efficiency > 100 {
		a.c.Efficiency = 90
	}
	path := filepath.Join(dir, "history.jsonl")
	if f, e := os.Open(path); e == nil {
		sc := bufio.NewScanner(f)
		cut := time.Now().Add(-30 * 24 * time.Hour).UnixMilli()
		for sc.Scan() {
			var p Sample
			if json.Unmarshal(sc.Bytes(), &p) == nil && p.End > p.Start && valid(p.Watts) {
				addMonth(a.months, p, time.Local)
				if p.End >= cut {
					a.history = append(a.history, p)
				}
			}
		}
		f.Close()
	}
	a.file, _ = os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if a.file != nil {
		defer a.file.Close()
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return
	}
	defer ln.Close()
	token := make([]byte, 16)
	rand.Read(token)
	prefix := "/" + hex.EncodeToString(token) + "/"
	url := "http://" + ln.Addr().String() + prefix
	mux := http.NewServeMux()
	mux.HandleFunc(prefix, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == "POST" && r.Header.Get("Origin") != "http://"+ln.Addr().String() {
			http.Error(w, "Invalid origin", 403)
			return
		}
		switch strings.TrimPrefix(r.URL.Path, prefix) {
		case "":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(page)
		case "favicon.ico":
			w.Header().Set("Content-Type", "image/x-icon")
			w.Write(favicon)
		case "state":
			a.mu.Lock()
			defer a.mu.Unlock()
			st, ch := stats(a.history, time.Now().UnixMilli(), a.c.Price)
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"config": a.c, "live": a.live, "status": a.status, "watts": a.watts, "raw": a.raw, "sensors": a.sensors, "auto": a.auto, "breakdown": a.breakdown, "stats": st, "chart": ch, "calendar": calendar(a.months, a.c.Price), "dataDir": dir, "version": version, "diagnostic": a.diagnostic, "accessStatus": hardwareAccessStatus(a.c.Mode), "libreCSV": a.libreArchive.info(a.c.Mode)})
		case "settings":
			if r.Method != "POST" {
				http.Error(w, "Method", 405)
				return
			}
			var c Config
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&c) != nil || !valid(c.Price) || !valid(c.Extra) || c.Efficiency < 1 || c.Efficiency > 100 || c.Runtime < 0 || c.Runtime > 24 || c.StaleSeconds < 30 || c.StaleSeconds > 600 || (c.Mode != "shared" && c.Mode != "csv" && c.Mode != "libre" && c.Mode != "native") {
				http.Error(w, "Invalid settings", 400)
				return
			}
			a.mu.Lock()
			old := a.c
			if old.Mode != c.Mode || (c.Mode == "csv" && old.CSV != c.CSV) {
				c.Selected = nil
				c.Wall = false
			}
			a.c = c
			if e := a.save(); e != nil {
				a.c = old
				http.Error(w, e.Error(), 500)
				a.mu.Unlock()
				return
			}
			if old.Mode != c.Mode {
				a.libreArchive.setPath("")
				a.libreArchive.writeError = ""
			}
			if old.Mode != c.Mode || old.CSV != c.CSV || old.StaleSeconds != c.StaleSeconds || old.Extra != c.Extra || old.Efficiency != c.Efficiency || old.Wall != c.Wall || strings.Join(old.Selected, ",") != strings.Join(c.Selected, ",") {
				a.last = time.Time{}
				a.freshness = freshness{}
				a.cpuHealth = cpuPowerHealth{}
				a.diagnostic = "Waiting for selected source"
				a.live = false
			}
			a.mu.Unlock()
		case "reset-libre-csv":
			a.resetLibreCSV(w, r)
		case "exit":
			if r.Method != "POST" {
				http.Error(w, "Method", 405)
				return
			}
			w.Write([]byte("OK"))
			go func() { time.Sleep(100 * time.Millisecond); a.stop() }()
		case "export-months":
			a.mu.Lock()
			defer a.mu.Unlock()
			w.Header().Set("Content-Type", "text/csv")
			w.Header().Set("Content-Disposition", "attachment; filename=power-monthly-history.csv")
			cw := csv.NewWriter(w)
			cw.Write([]string{"Month", "kWh", "Cost at current tariff RON", "Recorded hours", "Average W", "Peak interval avg W"})
			for _, p := range calendar(a.months, a.c.Price).Months {
				cw.Write([]string{p.Period, fmt.Sprintf("%.8f", p.Energy), fmt.Sprintf("%.4f", p.Cost), fmt.Sprintf("%.4f", p.Hours), fmt.Sprintf("%.2f", p.Avg), fmt.Sprintf("%.2f", p.Peak)})
			}
			cw.Flush()
		case "export":
			a.mu.Lock()
			defer a.mu.Unlock()
			w.Header().Set("Content-Type", "text/csv")
			w.Header().Set("Content-Disposition", "attachment; filename=power-history.csv")
			cw := csv.NewWriter(w)
			cw.Write([]string{"Start", "End", "Watts", "kWh", "Cost RON"})
			for _, p := range a.history {
				en := p.Watts * float64(p.End-p.Start) / 3600000000
				cw.Write([]string{time.UnixMilli(p.Start).Format(time.RFC3339), time.UnixMilli(p.End).Format(time.RFC3339), fmt.Sprintf("%.3f", p.Watts), fmt.Sprintf("%.8f", en), fmt.Sprintf("%.8f", en*a.c.Price)})
			}
			cw.Flush()
		default:
			http.NotFound(w, r)
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(ln)
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		a.poll()
		tk := time.NewTicker(2 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-a.done:
				return
			case <-tk.C:
				a.poll()
			}
		}
	}()
	if lf, e := os.OpenFile(filepath.Join(dir, "monitor.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); e == nil {
		defer lf.Close()
		log.SetOutput(lf)
	}
	runTray(url, a.done, a.stop, dir, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.c.Mode == "native"
	})
	a.stop()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
	<-pollDone
	stopNative()
}

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Only the local, read-only snapshot endpoint is used. Do not follow redirects or proxies.
var libreClient = &http.Client{Timeout: 1500 * time.Millisecond, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type libreNode struct {
	Text     string
	SensorID string
	Type     string
	Value    string
	RawValue json.RawMessage
	Children []libreNode
}

func parseWatts(raw json.RawMessage, display string) (float64, bool) {
	var w float64
	if len(raw) > 0 {
		if string(raw) == "null" {
			return 0, false
		}
		if json.Unmarshal(raw, &w) == nil {
			return w, valid(w)
		}
		var text string
		if json.Unmarshal(raw, &text) == nil && text != "" {
			display = text
		}
	}
	s := strings.TrimSpace(display)
	if !strings.HasSuffix(s, "W") {
		return 0, false
	}
	s = strings.ReplaceAll(strings.TrimSpace(strings.TrimSuffix(s, "W")), ",", ".")
	w, e := strconv.ParseFloat(s, 64)
	return w, e == nil && valid(w)
}
func parseLibre(r io.Reader) ([]Sensor, error) {
	var root libreNode
	if err := json.NewDecoder(r).Decode(&root); err != nil {
		return nil, err
	}
	out := []Sensor{}
	seen := map[string]bool{}
	var walk func(libreNode)
	walk = func(n libreNode) {
		id := strings.ToLower(n.SensorID)
		if id != "" && (strings.EqualFold(n.Type, "Power") || (n.Type == "" && strings.Contains(id, "/power/"))) && !seen[id] {
			if w, ok := parseWatts(n.RawValue, n.Value); ok {
				group := id
				if i := strings.LastIndex(id, "/power/"); i >= 0 {
					group = id[:i]
				}
				name := strings.TrimSpace(n.Text)
				lower := strings.ToLower(name)
				if strings.HasPrefix(id, "/intelcpu/") || strings.HasPrefix(id, "/amdcpu/") {
					if lower == "package" || lower == "cpu package" {
						name = "CPU Package Power"
					}
				}
				if strings.HasPrefix(id, "/gpu-") || strings.HasPrefix(id, "/atigpu/") || strings.HasPrefix(id, "/nvidiagpu/") {
					switch lower {
					case "gpu total board power", "gpu board power", "total board power", "total board power (tbp)":
						name = "GPU Total Board Power"
					case "gpu package", "gpu package power", "gpu total", "gpu total power":
						name = "GPU Package Power"
					}
				}
				seen[id] = true
				out = append(out, Sensor{ID: "libre:" + n.SensorID, Name: name, Group: group, Watts: w})
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	if len(out) == 0 {
		return nil, errors.New("LibreHardwareMonitor returned no valid wattage sensors; check sensor visibility and administrator access")
	}
	return out, nil
}
func readLibre() ([]Sensor, time.Time, error) {
	resp, err := libreClient.Get("http://127.0.0.1:8085/data.json")
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("LibreHardwareMonitor unavailable: enable its local web server on port 8085: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, time.Time{}, fmt.Errorf("LibreHardwareMonitor HTTP status %d", resp.StatusCode)
	}
	ss, err := parseLibre(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, time.Time{}, err
	}
	// The endpoint has no per-reading timestamp; successful reads use local arrival time.
	return ss, time.Now(), nil
}

package main

import (
	"sort"
	"time"
)

type PeriodStat struct {
	Period string `json:"period"`
	Stat
}
type Calendar struct {
	Months []PeriodStat `json:"months"`
	Years  []PeriodStat `json:"years"`
	Total  Stat         `json:"total"`
}

// A recorded interval is apportioned at local calendar boundaries, including DST and leap years.
func addMonth(months map[string]Stat, p Sample, loc *time.Location) {
	if p.End <= p.Start || !valid(p.Watts) {
		return
	}
	for start := p.Start; start < p.End; {
		t := time.UnixMilli(start).In(loc)
		boundary := time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc).UnixMilli()
		end := min(p.End, boundary)
		if end <= start {
			break
		}
		key := t.Format("2006-01")
		s := months[key]
		hours := float64(end-start) / 3600000
		s.Hours += hours
		s.Energy += p.Watts * hours / 1000
		s.Peak = max(s.Peak, p.Watts)
		months[key] = s
		start = end
	}
}
func sumStat(a, b Stat) Stat {
	a.Energy += b.Energy
	a.Hours += b.Hours
	a.Peak = max(a.Peak, b.Peak)
	return a
}
func priced(s Stat, price float64) Stat {
	s.Cost = s.Energy * price
	if s.Hours > 0 {
		s.Avg = s.Energy * 1000 / s.Hours
	}
	return s
}
func calendar(months map[string]Stat, price float64) Calendar {
	out := Calendar{Months: []PeriodStat{}, Years: []PeriodStat{}}
	keys := make([]string, 0, len(months))
	for k := range months {
		keys = append(keys, k)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(keys)))
	years := map[string]Stat{}
	for _, k := range keys {
		s := months[k]
		out.Months = append(out.Months, PeriodStat{k, priced(s, price)})
		years[k[:4]] = sumStat(years[k[:4]], s)
		out.Total = sumStat(out.Total, s)
	}
	ys := make([]string, 0, len(years))
	for k := range years {
		ys = append(ys, k)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ys)))
	for _, k := range ys {
		out.Years = append(out.Years, PeriodStat{k, priced(years[k], price)})
	}
	out.Total = priced(out.Total, price)
	return out
}

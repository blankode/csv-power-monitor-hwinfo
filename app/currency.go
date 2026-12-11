package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ISO 4217 currency and monetary-unit codes (List One, September 2026).
// Excludes precious metals, bond-market units, test and no-currency codes.
// Source: https://www.six-group.com/en/products-services/financial-information/market-reference-data/data-standards.html
var currencyCodes = strings.Fields("AED AFN ALL AMD AOA ARS AUD AWG AZN BAM BBD BDT BHD BIF BMD BND BOB BOV BRL BSD BTN BWP BYN BZD CAD CDF CHE CHF CHW CLF CLP CNY COP COU CRC CUP CVE CZK DJF DKK DOP DZD EGP ERN ETB EUR FJD FKP GBP GEL GHS GIP GMD GNF GTQ GYD HKD HNL HTG HUF IDR ILS INR IQD IRR ISK JMD JOD JPY KES KGS KHR KMF KPW KRW KWD KYD KZT LAK LBP LKR LRD LSL LYD MAD MDL MGA MKD MMK MNT MOP MRU MUR MVR MWK MXN MXV MYR MZN NAD NGN NIO NOK NPR NZD OMR PAB PEN PGK PHP PKR PLN PYG QAR RON RSD RUB RWF SAR SBD SCR SDG SEK SGD SHP SLE SOS SRD SSP STN SVC SYP SZL THB TJS TMT TND TOP TRY TTD TWD TZS UAH UGX USD USN UYI UYU UYW UZS VED VES VND VUV WST XAD XAF XCD XCG XDR XOF XPF XSU XUA YER ZAR ZMW ZWG")

func validCurrency(code string) bool {
	for _, c := range currencyCodes {
		if c == code {
			return true
		}
	}
	return false
}

func validTariff(price float64) bool {
	return !math.IsNaN(price) && !math.IsInf(price, 0) && price >= 0 && price <= 1e12
}

func normalizeCurrency(c *Config) {
	// Earlier versions stored only a RON tariff.
	if !validCurrency(c.Currency) {
		c.Currency = "RON"
	}
	if !validTariff(c.Price) {
		c.Price = 1
	}
}

type exportPricing struct {
	Currency string
	Price float64
}

func exportOptions(q url.Values) (exportPricing, error) {
	p := exportPricing{Currency: q.Get("currency")}
	if !validCurrency(p.Currency) || len(q["currency"]) != 1 {
		return p, errors.New("Select a valid export currency before downloading.")
	}
	if len(q["price"]) != 1 || q.Get("price") == "" {
		return p, errors.New("Enter the electricity tariff for the selected currency.")
	}
	var err error
	p.Price, err = strconv.ParseFloat(q.Get("price"), 64)
	if err != nil || !validTariff(p.Price) {
		return p, errors.New("Invalid export tariff.")
	}
	return p, nil
}

func writeConsumptionCSV(w io.Writer, history []Sample, months map[string]Stat, monthly bool, p exportPricing) error {
	cw := csv.NewWriter(w)
	write := func(row []string) error { return cw.Write(row) }
	tariff := strconv.FormatFloat(p.Price, 'f', -1, 64)
	if monthly {
		if err := write([]string{"Month", "kWh", "Cost at selected tariff " + p.Currency, "Recorded hours", "Average W", "Peak interval avg W", "Tariff " + p.Currency + "/kWh"}); err != nil { return err }
		for _, x := range calendar(months, p.Price).Months {
			if err := write([]string{x.Period, fmt.Sprintf("%.8f", x.Energy), fmt.Sprintf("%.8f", x.Cost), fmt.Sprintf("%.4f", x.Hours), fmt.Sprintf("%.2f", x.Avg), fmt.Sprintf("%.2f", x.Peak), tariff}); err != nil { return err }
		}
	} else {
		if err := write([]string{"Start", "End", "Watts", "kWh", "Cost " + p.Currency, "Tariff " + p.Currency + "/kWh"}); err != nil { return err }
		for _, x := range history {
			en := x.Watts * float64(x.End-x.Start) / 3600000000
			if err := write([]string{time.UnixMilli(x.Start).Format(time.RFC3339), time.UnixMilli(x.End).Format(time.RFC3339), fmt.Sprintf("%.3f", x.Watts), fmt.Sprintf("%.8f", en), fmt.Sprintf("%.8f", en*p.Price), tariff}); err != nil { return err }
		}
	}
	cw.Flush()
	return cw.Error()
}

func (a *App) exportConsumption(w http.ResponseWriter, r *http.Request, monthly bool) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method", http.StatusMethodNotAllowed)
		return
	}
	p, err := exportOptions(r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	name := "power-history-"
	if monthly { name = "power-monthly-history-" }
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+name+p.Currency+".csv")
	_ = writeConsumptionCSV(w, a.history, a.months, monthly, p)
}

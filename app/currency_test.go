package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestCurrencyMigration(t *testing.T) {
	c := defaults()
	if err := json.Unmarshal([]byte(`{"price":0.83,"mode":"csv"}`), &c); err != nil { t.Fatal(err) }
	normalizeCurrency(&c)
	if c.Currency != "RON" || c.Price != 0.83 { t.Fatalf("migration: %+v", c) }
	for _, code := range []string{"RON","EUR","USD","JPY","KWD","IRR","XCG","ZWG"} {
		if !validCurrency(code) { t.Fatal(code) }
	}
	if validCurrency("XXX") || validCurrency("usd") || validCurrency("BAD") { t.Fatal("invalid code accepted") }
}

func TestExportCurrencyRequired(t *testing.T) {
	for _, raw := range []string{"","price=1","currency=USD","currency=BAD&price=1","currency=USD&price=NaN","currency=USD&price=-1","currency=USD&price=1&price=2","currency=USD&currency=EUR&price=1"} {
		q, _ := url.ParseQuery(raw)
		if _, err := exportOptions(q); err == nil { t.Fatal("accepted", raw) }
	}
	a := &App{c:defaults()}
	w := httptest.NewRecorder()
	a.exportConsumption(w, httptest.NewRequest("GET","/export",nil),false)
	if w.Code != 400 || w.Header().Get("Content-Disposition") != "" { t.Fatal(w.Code) }
}

func TestExportCurrencyCost(t *testing.T) {
	a:= &App{c:defaults(),history:[]Sample{{0,3600000,1000}},months:map[string]Stat{"2026-01":{Energy:1,Hours:1,Peak:1000}}}
	for _, monthly := range []bool{false,true} {
		w:=httptest.NewRecorder()
		a.exportConsumption(w,httptest.NewRequest("GET","/export?currency=JPY&price=32.5",nil),monthly)
		if w.Code!=200||!strings.Contains(w.Header().Get("Content-Disposition"),"JPY.csv"){t.Fatal(w.Code,w.Header())}
		rows,err:=csv.NewReader(bytes.NewReader(w.Body.Bytes())).ReadAll()
		if err!=nil||len(rows)!=2{t.Fatal(rows,err)}
		col:=4;if monthly{col=2}
		if !strings.Contains(rows[0][col],"JPY")||rows[1][col]!="32.50000000"||rows[1][len(rows[1])-1]!="32.5"{t.Fatal(rows)}
	}
	if a.c.Currency!="RON"||a.c.Price!=1||a.history[0].Watts!=1000{t.Fatal("export modified saved data")}
}

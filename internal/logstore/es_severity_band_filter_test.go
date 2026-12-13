package logstore

import (
	"encoding/json"
	"strings"
	"testing"
)

// v0.10.2629 — prod kaydı: ES arka ucunda sayısal seviye alanı tanımlı değil;
// CoSRE log araçları severity=error istediğinde süzgeç hiç uygulanmıyor, tek
// çağrı 125–137 KB süzülmemiş satır döndürüyordu. SeverityByBand açıkken
// taban, histogram şeridinin bant tanımıyla metin seviyesinden süzülür.
func TestSeverityMinBandClause(t *testing.T) {
	cands := severityCandidateKeywordFields("log.level")
	enc := func(f Filter) string {
		c := severityMinBandClause(f, cands, "message")
		if c == nil {
			return ""
		}
		b, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := enc(Filter{SeverityMin: 17}); got != "" {
		t.Errorf("bayrak kapalıyken yan tümce olmamalı (/logs sözleşmesi): %s", got)
	}
	if got := enc(Filter{SeverityByBand: true}); got != "" {
		t.Errorf("taban yokken yan tümce olmamalı: %s", got)
	}
	errOnly := enc(Filter{SeverityMin: 17, SeverityByBand: true})
	for _, want := range []string{`"value":"err"`, `"value":"fatal"`, `"case_insensitive":true`, `"log.level"`, `"level err"`} {
		if !strings.Contains(errOnly, want) {
			t.Errorf("hata tabanı: %s yok: %s", want, errOnly)
		}
	}
	for _, not := range []string{`"value":"warn"`, `"value":"info"`, `"range"`} {
		if strings.Contains(errOnly, not) {
			t.Errorf("hata tabanında %s olmamalı: %s", not, errOnly)
		}
	}
	warnUp := enc(Filter{SeverityMin: 13, SeverityByBand: true})
	if !strings.Contains(warnUp, `"value":"warn"`) || !strings.Contains(warnUp, `"value":"err"`) || strings.Contains(warnUp, `"value":"info"`) {
		t.Errorf("uyarı tabanı WARN + ERROR olmalı: %s", warnUp)
	}
}

func TestBuildQuerySeverityByBand(t *testing.T) {
	s := &ESStore{}
	s.cfg.defaults()
	s.fields = s.cfg.Fields
	q := func(f Filter) string {
		b, err := json.Marshal(s.buildQuery(f))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := q(Filter{SeverityMin: 17}); strings.Contains(got, `"prefix"`) {
		t.Errorf("bayrak kapalı: sorgu değişmemeli: %s", got)
	}
	if got := q(Filter{SeverityMin: 17, SeverityByBand: true}); !strings.Contains(got, `"value":"err"`) {
		t.Errorf("bayrak açık, sayısal alan yok: metin bandı süzgeçte olmalı: %s", got)
	}
	// Sayısal alan tanımlıysa eski yol: yalnız range.
	s.fields.SeverityNo = "severity_number"
	got := q(Filter{SeverityMin: 17, SeverityByBand: true})
	if !strings.Contains(got, `"range":{"severity_number":{"gte":17}}`) || strings.Contains(got, `"prefix"`) {
		t.Errorf("sayısal alan varken yalnız range olmalı: %s", got)
	}
}

func TestESSearchUnappliedSeverityByBand(t *testing.T) {
	if got := esSearchUnapplied(Filter{SeverityMin: 17, SeverityByBand: true}, ESFieldMap{}); len(got) != 0 {
		t.Errorf("bantla süzülen seviye \"uygulanamadı\" sayılmaz: %v", got)
	}
	if got := esSearchUnapplied(Filter{SeverityMin: 17}, ESFieldMap{}); len(got) != 1 || got[0] != FilterSeverity {
		t.Errorf("bayrak kapalıyken itiraf sürer: %v", got)
	}
}

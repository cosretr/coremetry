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
	sp := severitySpec{TextFields: severityCandidateKeywordFields("log.level"), Body: "message"}
	enc := func(f Filter) string {
		if !f.SeverityByBand {
			return "" // v0.10.2665 — bant yolu kararı çağıranda (buildQuery)
		}
		c := severityMinBandClause(f.SeverityMin, sp)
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
	// Sayısal (OTel) alan tanımlı, bayrak kapalı (/logs): eski yol, yalnız range.
	s.fields.SeverityNo = "severity_number"
	got := q(Filter{SeverityMin: 17})
	if !strings.Contains(got, `"range":{"severity_number":{"gte":17}}`) || strings.Contains(got, `"prefix"`) {
		t.Errorf("bayrak kapalı + OTel alanı: yalnız range olmalı: %s", got)
	}
	// v0.10.2665 — bayrak açık (CoSRE): bant yolu; OTel aralığı bandın içinde,
	// yerleşik logback level_value ve throwable işareti de.
	got = q(Filter{SeverityMin: 17, SeverityByBand: true})
	for _, want := range []string{`"range":{"severity_number":{"gte":17,"lte":24}}`, `"range":{"level_value":{"gte":40000}}`, `"exists":{"field":"throwable"}`, `"value":"err"`} {
		if !strings.Contains(got, want) {
			t.Errorf("bayrak açık: %s yok: %s", want, got)
		}
	}
	// Logback ölçekli alan: bayrak kapalıyken de ham gte 17 değil bant.
	s.fields.SeverityNo, s.fields.SeverityNumScale = "lvl_num", "logback"
	got = q(Filter{SeverityMin: 17})
	if strings.Contains(got, `"gte":17}`) || !strings.Contains(got, `"range":{"lvl_num":{"gte":40000}}`) {
		t.Errorf("logback alanı ham OTel tabanıyla süzülmemeli: %s", got)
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

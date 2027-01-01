package mcptools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Operatör 2027-01-01 — veritabanı sayfası 15 dakikada 1.400 hata (%0,161)
// gösterirken CoSRE "ölçüm tarafında temiz" dedi: get_db_health tek
// veritabanının hatasını, normalini ve kırılımını taşımıyordu. Hata varken
// kanıt hata sayısıyla başlar ve kırılımı verir.

var dbTestTo = time.Date(2026, 12, 31, 13, 38, 0, 0, time.UTC)

func dbTestSummary() *chstore.DBErrorSummary {
	return &chstore.DBErrorSummary{
		System: "oracle", Instance: "ora-1", DBName: "SEPET",
		From: dbTestTo.Add(-18 * time.Minute), To: dbTestTo,
		Calls: 894000, Errors: 1400, ErrorRatePct: 0.1566, AvgMs: 3.2, P95Ms: 12, P99Ms: 80,
		Prior:         &chstore.DBWindowStat{Calls: 880000, Errors: 1390, ErrorRatePct: 0.158},
		DayAgo:        &chstore.DBWindowStat{Calls: 870000, Errors: 1300, ErrorRatePct: 0.149},
		Callers:       []chstore.DBErrorCaller{{Service: "sepet", Errors: 1100}, {Service: "odeme", Errors: 300}},
		BreakdownFrom: dbTestTo.Add(-18 * time.Minute),
		Breakdown: &chstore.DBErrors{Total: 1400, Groups: []chstore.DBErrorGroup{
			{Signature: "ORA-00001", Kind: "code", Count: 900, TopService: "sepet", Sample: "ORA-00001: unique constraint violated", SampleTraceID: "4bf92f3577b34da6a3ce929d0e0e4736"},
			{Signature: "ORA-12170", Kind: "code", Count: 500, TopService: "odeme"},
		}},
	}
}

func TestRenderDBTargetHealthLeadsWithErrors(t *testing.T) {
	got := RenderDBTargetHealthTR(dbTestSummary())
	t.Logf("modele giden kanıt:\n%s", got)
	for _, want := range []string{
		"oracle://ora-1/SEPET", "2026-12-31T13:20Z – 2026-12-31T13:38Z",
		"HATA VAR: 1.400 hatalı çağrı, 894.000 çağrının %0,157'i",
		"hata var ama her zamanki düzeyde",
		"önceki eşit pencerede %0,158", "24 saat önce aynı aralıkta %0,149",
		"1. ORA-00001: 900 kez, en çok sepet servisinden", "unique constraint violated",
		"Örnek trace: 4bf92f3577b34da6a3ce929d0e0e4736",
		"sepet 1.100, odeme 300",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("kanıtta yok: %q", want)
		}
	}
	if i, j := strings.Index(got, "HATA VAR"), strings.Index(got, "Gecikme"); i < 0 || i > j {
		t.Error("hata sayısı gecikmeden önce gelmeli")
	}
}

func TestDBErrorVerdict(t *testing.T) {
	stat := func(rate float64) *chstore.DBWindowStat {
		return &chstore.DBWindowStat{Calls: 100000, ErrorRatePct: rate}
	}
	for _, c := range []struct {
		name          string
		calls, errs   uint64
		rate          float64
		prior, dayAgo *chstore.DBWindowStat
		want          string
		sentence      string
	}{
		{"çağrı yok", 0, 0, 0, nil, nil, DBErrNoCalls, "söylenemez"},
		{"hata yok", 1000, 0, 0, stat(0.1), nil, DBErrNone, "hatalı çağrı yok"},
		{"iki döneme göre aynı", 100000, 160, 0.16, stat(0.158), stat(0.149), DBErrNormal, "her zamanki düzeyde"},
		{"bu pencerede yükseldi", 100000, 5000, 5, stat(0.1), stat(0.1), DBErrHigher, "bu pencerede yükseldi"},
		{"artış önceki pencerede de vardı", 100000, 5000, 5, stat(5), stat(0.1), DBErrHigher, "artış daha önce başladı"},
		{"her gün bu saatte olur", 100000, 5000, 5, stat(0.1), stat(5), DBErrHigher, "dün aynı saatteki düzeyi aşmıyor"},
		{"kıyas dönemi okunamadı", 100000, 160, 0.16, nil, nil, DBErrNoCompare, "kıyaslanamadı"},
		{"kıyas döneminde çağrı az", 100000, 160, 0.16, &chstore.DBWindowStat{Calls: 20}, nil, DBErrNoCompare, "kıyaslanamadı"},
		{"az sayıda hata artış sayılmaz", 1000, 4, 0.4, stat(0.2), stat(0.2), DBErrNormal, "her zamanki"},
		{"hatasız dönemden sonra yüzlerce hata", 100000, 300, 0.3, stat(0), stat(0), DBErrHigher, "yükseldi"},
		{"her dönemden az", 100000, 100, 0.1, stat(2), stat(2), DBErrLower, "her zamankinden az"},
		{"biri okunamadı, öbürü aynı", 100000, 160, 0.16, nil, stat(0.15), DBErrNormal, "her zamanki"},
	} {
		got, s := dbErrorVerdict(&chstore.DBErrorSummary{Calls: c.calls, Errors: c.errs, ErrorRatePct: c.rate, Prior: c.prior, DayAgo: c.dayAgo})
		if got != c.want || !strings.Contains(s, c.sentence) {
			t.Errorf("%s: %s %q", c.name, got, s)
		}
	}
}

// Okunamayan parça "okunamadı" yazar, sıfır sayılmaz; geri kalanı verilir.
func TestRenderDBTargetHealthUnreadParts(t *testing.T) {
	s := dbTestSummary()
	s.Breakdown, s.BreakdownErr, s.DayAgo = nil, errors.New("timeout"), nil
	got := RenderDBTargetHealthTR(s)
	for _, want := range []string{"HATA VAR: 1.400", "Hata türleri okunamadı", "24 saat önce aynı aralıkta okunamadı", "sepet 1.100"} {
		if !strings.Contains(got, want) {
			t.Errorf("kanıtta yok: %q\n%s", want, got)
		}
	}
	s.Callers, s.CallersErr = nil, errors.New("timeout")
	if got := RenderDBTargetHealthTR(s); !strings.Contains(got, "Hata veren servisler okunamadı") || !strings.Contains(got, "HATA VAR: 1.400") {
		t.Errorf("çağıran okuması düşünce:\n%s", got)
	}
	s = dbTestSummary()
	s.From = s.To.Add(-24 * time.Hour)
	s.BreakdownFrom = s.To.Add(-time.Hour)
	if got := RenderDBTargetHealthTR(s); !strings.Contains(got, "son 1 saatten okunur") {
		t.Errorf("uzun pencerede kırılımın aralığı yazılmalı:\n%s", got)
	}
	s.Breakdown.Groups = nil
	if got := RenderDBTargetHealthTR(s); !strings.Contains(got, "sayılan hatalar daha erken") {
		t.Errorf("son saat boşsa hatalar daha erken denmeli:\n%s", got)
	}
}

func TestRenderDBTargetHealthNoCallsIsNotHealthy(t *testing.T) {
	got := RenderDBTargetHealthTR(&chstore.DBErrorSummary{System: "oracle", Instance: "ora-1"})
	if !strings.Contains(got, "çağrı görülmedi") || strings.Contains(got, "hatalı çağrı yok") {
		t.Errorf("çağrı yokken:\n%s", got)
	}
}

func TestParseAndMatchDBTargets(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want DBTarget
		full bool
	}{
		{"oracle://ora-1/SEPET", DBTarget{"oracle", "ora-1", "SEPET"}, true},
		{"oracle://ora-1:1521/SEPET", DBTarget{"oracle", "ora-1:1521", "SEPET"}, true},
		{"redis://cache-1", DBTarget{"redis", "cache-1", ""}, true},
		{"oracle://*/SEPET", DBTarget{"oracle", "*", "SEPET"}, false},
		{"SEPET", DBTarget{}, false},
		{"oracle://", DBTarget{}, false},
	} {
		if got, full := ParseDBTarget(c.raw); got != c.want || full != c.full {
			t.Errorf("%q: %+v %v", c.raw, got, full)
		}
	}
	rows := []DBHealthRow{
		{System: "oracle", Instance: "ora-1", DBName: "SEPET"}, {System: "oracle", Instance: "ora-1", DBName: "ODEME"},
		{System: "postgresql", Instance: "pg-1", DBName: "odeme"},
	}
	for _, c := range []struct {
		raw  string
		want []DBTarget
	}{
		{"sepet", []DBTarget{{"oracle", "ora-1", "SEPET"}}},
		{"oracle://*/SEPET", []DBTarget{{"oracle", "ora-1", "SEPET"}}},
		{"oracle://ora-1/sepet", []DBTarget{{"oracle", "ora-1", "SEPET"}}},
		{"ORA-1", []DBTarget{{"oracle", "ora-1", ""}}}, // instance: bütün DB'leri tek hedef
		{"odeme", []DBTarget{{"oracle", "ora-1", "ODEME"}, {"postgresql", "pg-1", "odeme"}}},
		{"oracle://*/odeme", []DBTarget{{"oracle", "ora-1", "ODEME"}}},
		{"stok", nil},
		{"oracle://*", nil},
	} {
		got := MatchDBTargets(rows, c.raw)
		if len(got) != len(c.want) {
			t.Errorf("%q: %+v", c.raw, got)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%q[%d]: %+v", c.raw, i, got[i])
			}
		}
	}
}

func TestReadDBTarget(t *testing.T) {
	rows := []DBHealthRow{
		{System: "oracle", Instance: "ora-1", DBName: "SEPET", Calls: 894000, Errors: 1400},
		{System: "oracle", Instance: "ora-1", DBName: "ODEME", Calls: 10, Errors: 1},
		{System: "postgresql", Instance: "pg-1", DBName: "odeme", Calls: 5},
	}
	var asked []DBTarget
	catalogReads := 0
	rd := dbTargetReads{
		summary: func(_ context.Context, t DBTarget, _, _ time.Time) (*chstore.DBErrorSummary, error) {
			asked = append(asked, t)
			if t.DBName == "SEPET" {
				return dbTestSummary(), nil
			}
			return &chstore.DBErrorSummary{System: t.System, Instance: t.Instance, DBName: t.DBName}, nil
		},
		catalog: func(context.Context, time.Time, time.Time) ([]DBHealthRow, error) {
			catalogReads++
			return rows, nil
		},
	}
	run := func(raw string) map[string]any {
		t.Helper()
		asked, catalogReads = nil, 0
		v, err := readDBTarget(context.Background(), rd, raw, 900, dbTestTo.Add(-15*time.Minute), dbTestTo)
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		b, _ := json.Marshal(v)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	if m := run("oracle://ora-1/SEPET"); m["errors"] != 1400.0 || catalogReads != 0 {
		t.Errorf("tam kimlik katalog okumadan bulunmalı: %v (katalog %d)", m, catalogReads)
	} else if m["verdict"] != DBErrNormal || m["from_iso"] != "2026-12-31T13:20Z" || m["to_iso"] != "2026-12-31T13:38Z" {
		t.Errorf("gövde: %v", m)
	}
	if m := run("sepet"); m["errors"] != 1400.0 || len(asked) != 1 || asked[0].Instance != "ora-1" {
		t.Errorf("düz ad: %v %v", m, asked)
	}
	if m := run("oracle://ora-1/sepet"); m["errors"] != 1400.0 {
		t.Errorf("yazım farkı katalogdan düzelmeli: %v", m)
	}
	if c, _ := run("odeme")["candidates"].([]any); len(c) != 2 {
		t.Errorf("belirsiz ad adayları dönmeli: %v", c)
	}
	if m := run("stok"); m["found"] != false {
		t.Errorf("bilinmeyen ad: %v", m)
	}
	rd.summary = func(context.Context, DBTarget, time.Time, time.Time) (*chstore.DBErrorSummary, error) {
		return nil, errors.New("timeout")
	}
	if _, err := readDBTarget(context.Background(), rd, "oracle://ora-1/SEPET", 900, dbTestTo, dbTestTo); err == nil {
		t.Error("toplam okunamazsa hata dönmeli, sıfır değil")
	}
}

func TestDBTargetFormatting(t *testing.T) {
	for v, want := range map[float64]string{0: "0", 0.0004: "0,001'den az", 0.1566: "0,157", 12.5: "12,50"} {
		if got := dbPctTR(v); got != want {
			t.Errorf("%v: %q", v, got)
		}
	}
	for n, want := range map[uint64]string{7: "7", 999: "999", 1400: "1.400", 894000: "894.000", 1234567: "1.234.567"} {
		if got := trCount(n); got != want {
			t.Errorf("%d: %q", n, got)
		}
	}
}

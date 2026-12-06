package chstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSLODefaultNormalizeValidate(t *testing.T) {
	d := DefaultSLODefault()
	if d.Mode != SLODefaultShadow || d.AvailabilityTarget != 0.995 || d.LatencyTarget != 0.99 || d.LatencyBaselineFactor != 2 {
		t.Fatalf("varsayılan: %+v", d)
	}
	if err := ValidateSLODefault(d); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []SLODefault{
		{Mode: "enforce", AvailabilityTarget: 0.995, LatencyTarget: 0.99, LatencyBaselineFactor: 2},
		{Mode: "shadow", AvailabilityTarget: 1, LatencyTarget: 0.99, LatencyBaselineFactor: 2},
		{Mode: "shadow", AvailabilityTarget: 0.5, LatencyTarget: 0.99, LatencyBaselineFactor: 2},
		{Mode: "shadow", AvailabilityTarget: 0.995, LatencyTarget: 0.99, LatencyBaselineFactor: 0.5},
	} {
		if ValidateSLODefault(bad) == nil {
			t.Errorf("kabul edilmemeli: %+v", bad)
		}
	}
	n := NormalizeSLODefault(SLODefault{Mode: "x", AvailabilityTarget: 2})
	if n.Mode != SLODefaultShadow || n.AvailabilityTarget != 0.995 || n.LatencyBaselineFactor != 2 {
		t.Errorf("normalize: %+v", n)
	}
}

func TestClassifyBurnHour(t *testing.T) {
	const tg = 0.995 // bütçe %0,5
	cases := []struct {
		name string
		c    BurnHourCounts
		want string
	}{
		// 1 sa %8 hata = 16×, 6 sa %4 = 8× → critical
		{"critical", BurnHourCounts{T1: 1000, E1: 80, T6: 6000, E6: 240, T24: 24000, E24: 300}, "critical"},
		// 1 sa yüksek ama 6 sa düşük → yok (iki pencere birlikte)
		{"tek kova", BurnHourCounts{T1: 1000, E1: 80, T6: 6000, E6: 90, T24: 24000, E24: 100}, ""},
		// 6 sa %3,5 = 7×, 24 sa %2 = 4× → warning
		{"warning", BurnHourCounts{T1: 1000, E1: 10, T6: 6000, E6: 210, T24: 24000, E24: 480}, "warning"},
		// az trafik → yok
		{"az trafik", BurnHourCounts{T1: 40, E1: 40, T6: 40, E6: 40, T24: 40, E24: 40}, ""},
	}
	for _, c := range cases {
		if got, _, _ := ClassifyBurnHour(c.c, tg); got != c.want {
			t.Errorf("%s: %q, istenen %q", c.name, got, c.want)
		}
	}
}

func TestSLODefaultBurnSQLShape(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	q, args := sloDefaultBurnSQL(from, to, nil, 0.995)
	for _, must := range []string{"FROM service_summary_5m", "LIMIT ?", "max_execution_time = 20", "RANGE BETWEEN 18000 PRECEDING", "RANGE BETWEEN 82800 PRECEDING", "time_bucket >= ? AND time_bucket < ?"} {
		if !strings.Contains(q, must) {
			t.Errorf("SQL %q içermeli", must)
		}
	}
	if strings.Contains(q, "NOT IN") || strings.Count(q, "?") != len(args) {
		t.Errorf("boş dışlama listesi: NOT IN yok, bağ sayısı eşit (%d ? / %d arg)", strings.Count(q, "?"), len(args))
	}
	q2, args2 := sloDefaultBurnSQL(from, to, []string{"svc-a"}, 0.995)
	if !strings.Contains(q2, "NOT IN (?)") || strings.Count(q2, "?") != len(args2) {
		t.Error("açık SLO'lu servisler dışlanmalı")
	}
	q3, args3 := sloDefaultMeasuredSQL(from, to, []string{"svc-a"})
	if !strings.Contains(q3, "LIMIT ?") || !strings.Contains(q3, "max_execution_time") || strings.Count(q3, "?") != len(args3) {
		t.Error("ölçülen servis sorgusu sınırlı olmalı")
	}
}

func TestFoldSLODefaultBurn(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(48 * time.Hour)
	h := func(svc string, hr int, crit bool) BurnHourCounts {
		c := BurnHourCounts{Service: svc, Hour: from.Add(time.Duration(hr) * time.Hour).Unix(), T1: 1000, T6: 6000, T24: 24000}
		if crit {
			c.E1, c.E6, c.E24 = 80, 240, 300
		}
		return c
	}
	ns := func(hr, min int) int64 {
		return from.Add(time.Duration(hr)*time.Hour + time.Duration(min)*time.Minute).UnixNano()
	}
	in := SLODefaultBurnInput{From: from, To: to, Setting: DefaultSLODefault(),
		Hours: []BurnHourCounts{
			h("svc-a", 10, true), h("svc-a", 11, true), // bölüm 1 (bildirildi)
			h("svc-a", 30, true), // bölüm 2 (bildirilmedi → fazla)
			h("svc-b", 5, false), // ön süzgeç kaçağı: ihlal değil
			h("svc-x", 5, true),  // açık SLO'lu → dışarıda
		},
		Measured: map[string]bool{"svc-a": true, "svc-b": true, "svc-x": true},
		Explicit: map[string]bool{"svc-x": true},
		Problems: []Problem{
			{ID: "p1", Service: "svc-a", StartedAt: ns(10, 20)}, // ihlal saatinde → kapsandı
			{ID: "p2", Service: "svc-b", StartedAt: ns(20, 0)},  // ihlal yok → eksik
			{ID: "p3", Service: "svc-x", StartedAt: ns(5, 0)},   // açık SLO
			{ID: "p4", Service: "", StartedAt: ns(6, 0)},        // ölçülemez
			{ID: "p5", Service: "svc-a", StartedAt: ns(40, 0)},  // gönderilmedi
		},
		Sends: map[string]ReplaySend{
			"p1": {OK: 1, FirstSubject: "AÇILDI · [P1] x"}, "p2": {OK: 1, FirstSubject: "AÇILDI · [P2] y"},
			"p3": {OK: 1}, "p4": {OK: 1}, "p5": {OK: 0},
		},
	}
	r := FoldSLODefaultBurn(in)
	if !r.Evaluated || r.SLOSource != "varsayılan" {
		t.Fatalf("etiket: %+v", r)
	}
	if r.ServicesMeasured != 2 || r.ServicesExplicit != 1 {
		t.Errorf("servisler: ölçülen %d açık %d", r.ServicesMeasured, r.ServicesExplicit)
	}
	if r.BreachHours != 3 || r.Episodes != 2 || r.EpisodesBySeverity["critical"] != 2 {
		t.Errorf("bölümler: saat %d bölüm %d %v", r.BreachHours, r.Episodes, r.EpisodesBySeverity)
	}
	if r.Extra != 1 || r.SentMeasured != 2 || r.Fewer != 1 || r.FewerByPriority["P2"] != 1 {
		t.Errorf("fazla %d gönderilen %d eksik %d %v", r.Extra, r.SentMeasured, r.Fewer, r.FewerByPriority)
	}
	if r.SentExplicit != 1 || r.SentUnmeasured != 1 {
		t.Errorf("açık %d ölçülemez %d", r.SentExplicit, r.SentUnmeasured)
	}
	if len(r.List) != 2 || r.List[0].Notified || r.List[0].SLOSource != "varsayılan" || r.List[1].Hours != 2 {
		t.Errorf("liste (bildirilmeyen önce): %+v", r.List)
	}
}

// TestSLODefaultShadowOnly — SÖZLEŞME (operatör 2026-12-05 kuyruk maddesi):
// varsayılan SLO yalnız gölgede. Ayarı okuyan üretim kodu yalnız ayar ucu ve
// bildirim replay'i; evaluator / notify / SLO ekranı okumaz.
func TestSLODefaultShadowOnly(t *testing.T) {
	allowed := map[string]bool{
		"chstore/slo_default.go":          true,
		"chstore/notify_policy_replay.go": true,
		"api/slo_default.go":              true,
		"api/notify_policy_replay.go":     true,
	}
	root := ".."
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		src := string(b)
		if !strings.Contains(src, "SLODefault") {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if !allowed[filepath.ToSlash(rel)] {
			t.Errorf("%s varsayılan SLO'yu okuyor — yalnız gölge (replay) okuyabilir", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

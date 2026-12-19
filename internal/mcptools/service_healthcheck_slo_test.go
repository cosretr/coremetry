package mcptools

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// TestHCClassifyLatencySLO — S7 (D3 a): mutlak gecikme hükmü yalnız SLO'dan.
func TestHCClassifyLatencySLO(t *testing.T) {
	slo := chstore.SLO{Name: "archive-p95", Service: "archive-api", SLIType: chstore.SLITypeLatency, Target: 0.99, WindowDays: 30, ThresholdMs: 2000}
	cases := []struct {
		name  string
		in    []hcSLOState
		err   error
		state string
		seen  string
	}{
		{"SLO yok → uygulanmaz", nil, nil, hcStateNA, "SLO yok"},
		{"liste okunamadı → ölçülemedi", nil, errors.New("boom"), HCUnknown, "okunamadı"},
		{"karşılanıyor → sağlıklı", []hcSLOState{{SLO: slo, Status: &chstore.SLOStatus{SLI: 0.995, Healthy: true, BudgetRemaining: 0.5}}}, nil, HCOK, "SLO karşılanıyor: SLI %99.50 (≤ 2000 ms, hedef %99.00, 30 gün)"},
		{"ihlalde → dikkat", []hcSLOState{{SLO: slo, Status: &chstore.SLOStatus{SLI: 0.95, BurnRate: 5, BudgetRemaining: 0}}}, nil, HCWarn, "SLO ihlalde: SLI %95.00"},
		{"olay yok → ölçülemedi", []hcSLOState{{SLO: slo, Status: &chstore.SLOStatus{NoData: true}}}, nil, HCUnknown, "olay yok"},
		{"durum okunamadı → ölçülemedi", []hcSLOState{{SLO: slo, Err: errors.New("x")}}, nil, HCUnknown, "okunamadı"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rows := hcClassifyLatencySLO("archive-api", c.in, c.err)
			if len(rows) != 1 || rows[0].State != c.state || !strings.Contains(rows[0].Seen, c.seen) {
				t.Fatalf("got %+v; want state %q seen ⊃ %q", rows, c.state, c.seen)
			}
			if rows[0].Check != HCCheckLatencySLO || rows[0].Title != "Gecikme SLO'su" {
				t.Fatalf("satır alanları: %+v", rows[0])
			}
			if rows[0].State == HCWarn && rows[0].Short == "" {
				t.Fatalf("sapan satırın kısa adı yok: %+v", rows[0])
			}
		})
	}
}

func TestHCPickLatencySLOs(t *testing.T) {
	all := []chstore.SLO{
		{Name: "a", Service: "s", SLIType: chstore.SLITypeLatency},
		{Name: "avail", Service: "s", SLIType: chstore.SLITypeAvailability},
		{Name: "other", Service: "x", SLIType: chstore.SLITypeLatency},
		{Name: "b", Service: "s", SLIType: chstore.SLITypeLatency},
		{Name: "c", Service: "s", SLIType: chstore.SLITypeLatency},
		{Name: "d", Service: "s", SLIType: chstore.SLITypeLatency},
	}
	var names []string
	for _, o := range hcPickLatencySLOs(all, "s") {
		names = append(names, o.Name)
	}
	if strings.Join(names, ",") != "a,b,c" {
		t.Fatalf("seçim: %v", names)
	}
}

// TestHCRunnerSLONote — S7 çıkış ölçütü: SLO'suz serviste satır yok, dipnotta
// adıyla görünür ve RED satırı mutlak eşik olmadığını söyler; SLO'lu serviste
// RED satırının hemen altında SLO durumu.
func TestHCRunnerSLONote(t *testing.T) {
	base := sweepReaders{windowRED: func(context.Context, string, string, time.Time, time.Time) (chstore.ServiceWindowRED, error) {
		return chstore.ServiceWindowRED{Spans: 1000, Errors: 9, P99Ms: 11300}, nil
	}}
	r := hcReaders{sweepReaders: base, latencySLOs: func(context.Context, string) ([]hcSLOState, error) { return nil, nil }}
	res, err := runServiceHealthcheck(context.Background(), r, HealthcheckRequest{Service: "archive-api"}, hcDefaultCaps, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(res.NotApplicable, ","), "Gecikme SLO'su") {
		t.Fatalf("uygulanmadı listesi: %v", res.NotApplicable)
	}
	for _, row := range res.Rows {
		if row.Check == HCCheckLatencySLO {
			t.Fatalf("SLO'suz serviste SLO satırı: %+v", row)
		}
		if row.Check == HCCheckRED && !strings.Contains(row.Seen, hcNoSLONote) {
			t.Fatalf("RED satırı SLO yokluğunu söylemeli: %q", row.Seen)
		}
	}

	r.latencySLOs = func(context.Context, string) ([]hcSLOState, error) {
		return []hcSLOState{{SLO: chstore.SLO{Name: "archive-p95", Service: "archive-api", SLIType: chstore.SLITypeLatency, Target: 0.99, WindowDays: 30, ThresholdMs: 2000},
			Status: &chstore.SLOStatus{SLI: 0.9, BurnRate: 10}}}, nil
	}
	res, err = runServiceHealthcheck(context.Background(), r, HealthcheckRequest{Service: "archive-api"}, hcDefaultCaps, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) < 2 || res.Rows[0].Check != HCCheckRED || res.Rows[1].Check != HCCheckLatencySLO || res.Rows[1].State != HCWarn {
		t.Fatalf("sıra / durum: %+v", res.Rows)
	}
	if strings.Contains(res.Rows[0].Seen, hcNoSLONote) {
		t.Fatalf("SLO varken not olmamalı: %q", res.Rows[0].Seen)
	}
}

package chstore

// ml_latency_priority_test.go — v0.10.2564. SÖZLEŞME (D6): ML servis gecikme
// satırı (`anomaly-auto:svc:*`, p50_ms / p90_ms) yalnız oran ≥ 2 VE +300 ms
// VE (biliniyorsa) ≥ 30 çağrı / 5 dk iken P1; 4 saatlik yaş terfi ettirmez;
// hata oranı satırı ve diğer aileler bugünkü merdivende. D6 taban alanları
// dedektörün değerinden dolar, bildirim politikası onları değerlendirir.

import (
	"testing"
	"time"
)

func mlLatRow(metric string, v, th float64, age time.Duration, desc string) Problem {
	now := time.Unix(1_790_000_000, 0)
	return Problem{ID: "anomaly-auto:svc:svc-a", RuleID: "anomaly-auto:svc:svc-a", RuleName: MLPromotedRuleNamePrefix + "servis anomalisi",
		Service: "svc-a", Severity: "critical", Metric: metric, Comparator: ">=", Value: v, Threshold: th, Status: "open",
		Description: desc, StartedAt: now.Add(-age).UnixNano()}
}

func TestMLLatencyPriorityMatrix(t *testing.T) {
	now := time.Unix(1_790_000_000, 0).UnixNano()
	cfg := defaultProblemPriorityKnobs()
	head := "svc-a servisinde yanıt süresi (medyan) normalde 100 ms, şimdi 550 ms (5,5 kat)."
	cases := []struct {
		name string
		p    Problem
		want string
	}{
		{"100→377: oran 3,8 ama +277 ms → P2", mlLatRow("p50_ms", 377, 100, 0, head+" Son 5 dakikada 900 istek."), "P2"},
		{"100→550, 900 çağrı → P1", mlLatRow("p50_ms", 550, 100, 0, head+" Son 5 dakikada 900 istek."), "P1"},
		{"100→550, 75 çağrı (15/dk) → P1", mlLatRow("p50_ms", 550, 100, 0, head+" Son 5 dakikada 75 istek."), "P1"},
		{"100→550, 20 çağrı → P2", mlLatRow("p50_ms", 550, 100, 0, head+" Son 5 dakikada 20 istek."), "P2"},
		{"100→550, çağrı bilinmiyor → P1", mlLatRow("p90_ms", 550, 100, 0, ""), "P1"},
		{"oran 1,7 (+600 ms) → P2", mlLatRow("p90_ms", 1500, 900, 0, ""), "P2"},
		{"4 sa açık, +277 ms → P2 (yaş terfisi yok)", mlLatRow("p50_ms", 377, 100, 5*time.Hour, ""), "P2"},
		{"61→150 (born-P1 eskiden) → P2", mlLatRow("p50_ms", 150, 61, 0, ""), "P2"},
		{"hata oranı satırı: bayat critical → P1 (değişmedi)", mlLatRow("error_rate", 0.012, 0.01, 5*time.Hour, ""), "P1"},
		{"hata oranı satırı: oran ≥ 2 → P1 (değişmedi)", mlLatRow("error_rate", 0.05, 0.01, 0, ""), "P1"},
		{"başka aile (kural satırı p50_ms): merdiven", Problem{RuleID: "rule-x", Severity: "critical", Metric: "p50_ms", Value: 377, Threshold: 100, StartedAt: now}, "P1"},
	}
	for _, c := range cases {
		got, why, msg := computePriorityMsg(c.p, now, cfg)
		if got != c.want || why == "" || msg == nil {
			t.Errorf("%s: %s %q %v", c.name, got, why, msg)
		}
	}
}

func TestMLRTLoadMarker(t *testing.T) {
	s := MLRTLoadSentence(1234)
	if s != "Son 5 dakikada 1.234 istek." {
		t.Fatal(s)
	}
	desc := "svc-a servisinde yanıt süresi (medyan) normalde 100 ms, şimdi 550 ms (5,5 kat). " + s + " " + REDEvidenceVM + "."
	if n, ok := ParseMLRTLoad(desc); !ok || n != 1234 {
		t.Fatalf("parse: %v %v", n, ok)
	}
	p := mlLatRow("p50_ms", 550, 100, 0, desc)
	h, ok := MLPromotedHeadline(p)
	if !ok || h != "svc-a servisinde yanıt süresi (medyan) normalde 100 ms, şimdi 550 ms (5,5 kat)." {
		t.Fatalf("manşet işareti taşımamalı: %q", h)
	}
	if MLRTLoadSentence(-1) != "" {
		t.Fatal("negatif çağrı → boş")
	}
}

// D6 taban alanları dolar; bildirim politikasının taban süzgeci onları okur.
func TestMLLatencyFloorFields(t *testing.T) {
	floors := DefaultNotifyPolicy().ImpactFloors
	head := "svc-a servisinde yanıt süresi (medyan) normalde 100 ms, şimdi 377 ms (3,8 kat)."
	cases := []struct {
		name  string
		p     Problem
		delta float64
		calls *float64
		hold  string
	}{
		{"+277 ms → tutulur", mlLatRow("p50_ms", 377, 100, 0, head+" Son 5 dakikada 900 istek."), 277, f64(900), NotifyHoldImpactLat},
		{"+450 ms, 20 çağrı → tutulur", mlLatRow("p50_ms", 550, 100, 0, head+" Son 5 dakikada 20 istek."), 450, f64(20), NotifyHoldImpactLat},
		{"+450 ms, 900 çağrı → geçer", mlLatRow("p50_ms", 550, 100, 0, head+" Son 5 dakikada 900 istek."), 450, f64(900), ""},
	}
	for _, c := range cases {
		std := StandardizeProblem(c.p, StdFacts{})
		fl := std.Impact.Floor
		if fl.P99DeltaMs == nil || *fl.P99DeltaMs != c.delta || fl.Calls5m == nil || *fl.Calls5m != *c.calls {
			t.Fatalf("%s: taban alanları %+v", c.name, fl)
		}
		if std.Family != StdFamilyLatency {
			t.Fatalf("%s: aile %s", c.name, std.Family)
		}
		if got := impactFloorHold(std, floors); got != c.hold {
			t.Errorf("%s: hold %q want %q", c.name, got, c.hold)
		}
	}
	// hata oranı satırına dokunulmaz
	if fl := StandardizeProblem(mlLatRow("error_rate", 0.05, 0.01, 0, ""), StdFacts{}).Impact.Floor; fl.P99DeltaMs != nil {
		t.Fatalf("hata oranı satırı: %+v", fl)
	}
}

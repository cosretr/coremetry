package ml

// v0.10.2528 — kapı kararlarının ve kart durumunun EK metin anahtarları:
// Türkçe cümle (Reason / Status) AYNEN kalır; anahtar + sayılar yanında
// gider (FE İngilizce arayüz onlardan kurar, yoksa Türkçe cümle).

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestGroupDecisionReasonMsg(t *testing.T) {
	isBatch := func(s string) bool { return strings.HasSuffix(s, "-batch") }
	now := gBase.Add(30 * time.Minute)
	decide := func(evs ...chstore.MLEvent) GroupDecision {
		t.Helper()
		gs := GroupMLEvents(evs, 10*time.Minute)
		if len(gs) != 1 {
			t.Fatalf("tek grup bekleniyordu: %d", len(gs))
		}
		return DecideGroupPromotion(gs[0], evs, GroupGateInput{IsBatch: isBatch}, now)
	}
	cases := []struct {
		name, reason, key string
		args              map[string]any
		d                 GroupDecision
	}{
		{"bitti", "açmazdı: grup bitti (açık olay kalmadı)", "mlGate.finished", nil,
			decide(closed(gateEv("a", detOpLatency, "orders-api", 0, 30, 100, 500)))},
		{"tek sinyal", "açmazdı: tek sinyal (trace), başka sinyal teyit etmedi", "mlGate.single", map[string]any{"sigs": "trace"},
			decide(gateEv("a", detOpLatency, "orders-api", 0, 30, 100, 150))},
		{"çok sinyal", "açardı: 2 farklı sinyal teyit etti (log, trace), en büyük sapma 5.0 kat", "mlGate.multi",
			map[string]any{"n": "2", "sigs": "log, trace", "r": "5.0"},
			decide(gateEv("a", detOpLatency, "orders-api", 0, 30, 100, 500), gateEv("l", detErrorRate, "orders-api", 5, 20, 10, 14))},
	}
	for _, c := range cases {
		if c.d.Reason != c.reason || c.d.ReasonMsg == nil || c.d.ReasonMsg.K != c.key || len(c.d.ReasonMsg.A) != len(c.args) {
			t.Fatalf("%s: %q %+v", c.name, c.d.Reason, c.d.ReasonMsg)
		}
		for k, v := range c.args {
			if c.d.ReasonMsg.A[k] != v {
				t.Fatalf("%s: %s=%v, istenen %v", c.name, k, c.d.ReasonMsg.A[k], v)
			}
		}
	}

	// tek güçlü sinyal: kat ve sayım cümleleri iç içe anahtarla
	d := decide(gateEv("a", detOpLatency, "orders-api", 0, 30, 100, 500))
	why, _ := d.ReasonMsg.A["whyM"].(*chstore.StdMsg)
	if d.Reason != "açardı: tek güçlü sinyal (trace) — op_latency 30 dk sürdü, normalin 5.0 katı (kötüleşme)" ||
		d.ReasonMsg.K != "mlGate.singleOpen" || d.ReasonMsg.A["sigs"] != "trace" || why == nil || why.K != "mlGate.why.ratio" ||
		why.A["det"] != "op_latency" || why.A["min"] != "30" || why.A["r"] != "5.0" {
		t.Fatalf("tek kol: %q %+v %+v", d.Reason, d.ReasonMsg, why)
	}
	d = decide(gateEv("a", detTraceErrorCount, "orders-api", 0, 30, 0, 20))
	why, _ = d.ReasonMsg.A["whyM"].(*chstore.StdMsg)
	if !strings.HasSuffix(d.Reason, "trace_error_count 30 dk sürdü, normalde hiç yokken 20") || why == nil ||
		why.K != "mlGate.why.count" || why.A["obs"] != "20" || why.A["min"] != "30" {
		t.Fatalf("sayım: %q %+v", d.Reason, why)
	}
}

func TestImpactSingleWhyMsg(t *testing.T) {
	e := gateEv("a", "metric_kafka", "orders-consumer", 0, 30, 1000, 3000)
	s, m, _ := impactSingleWhy(e, impactMark{Fired: true, Threshold: 2000, Violations: 3, Window: 5})
	n, _ := m.A["normalM"].(*chstore.StdMsg)
	if s != "metric_kafka etki kuralı: son 5 dakikada 3 ihlal, eşik 2000, şimdi 3000 (normalde 1000)" ||
		m.K != "mlGate.why.impact" || m.A["win"] != "5" || m.A["v"] != "3" || m.A["thr"] != "2000" || m.A["obs"] != "3000" ||
		n == nil || n.K != "mlGate.why.normal" || n.A["base"] != "1000" {
		t.Fatalf("%q %+v %+v", s, m, n)
	}
	e.Baseline = 0
	s, m, _ = impactSingleWhy(e, impactMark{Threshold: 2000, Violations: 2})
	n, _ = m.A["normalM"].(*chstore.StdMsg)
	if s != "metric_kafka etki kuralıyla açık: pencerede 2 ihlal sürüyor, eşik 2000, şimdi 3000 (normalde hiç yok)" ||
		m.K != "mlGate.why.impactOpen" || n == nil || n.K != "mlGate.why.normalNone" {
		t.Fatalf("%q %+v %+v", s, m, n)
	}
}

func TestSvcShadowReasonMsg(t *testing.T) {
	now := time.Date(2026, 11, 13, 9, 30, 0, 0, time.UTC)
	prio := chstore.DefaultProblemPriority()
	evs := []chstore.MLEvent{svcEv("e1", detSvcErrorRate, "orders-api", 0, 0.01, 0.05), svcEv("e2", detSvcBreadth, "orders-api", 5, 1, 3)}
	ds := decideSvcShadow(evs, nil, nil, prio, now)
	own, mem := ds["e1"], ds["e2"]
	why, _ := own.ReasonMsg.A["whyM"].(*chstore.StdMsg)
	if !strings.HasPrefix(own.Reason, "kapıdan geçti: anomaly-auto:svc:orders-api, öncelik ") || own.ReasonMsg.K != "mlGate.svc.passed" ||
		own.ReasonMsg.A["rule"] != "anomaly-auto:svc:orders-api" || own.ReasonMsg.A["prio"] != own.Priority || why == nil || why.K == "" {
		t.Fatalf("sahip %q %+v", own.Reason, own.ReasonMsg)
	}
	if mem.Reason != "aynı servisin svc Problem'ine (anomaly-auto:svc:orders-api) üye, öncelik "+mem.Priority ||
		mem.ReasonMsg.K != "mlGate.svc.member" || mem.ReasonMsg.A["prio"] != mem.Priority {
		t.Fatalf("üye %q %+v", mem.Reason, mem.ReasonMsg)
	}
	g := decidedGroup{D: GroupDecision{WouldOpen: true, RuleID: "anomaly-auto:group:x"}, Members: []chstore.MLEvent{evs[0]}}
	j := decideSvcShadow(evs[:1], nil, []decidedGroup{g}, prio, now)["e1"]
	if j.Reason != "servisin grup Problem'i (anomaly-auto:group:x) var — ona üye, öncelik "+j.Priority ||
		j.ReasonMsg.K != "mlGate.svc.joinGroup" || j.ReasonMsg.A["rule"] != "anomaly-auto:group:x" {
		t.Fatalf("grup %q %+v", j.Reason, j.ReasonMsg)
	}
}

// pod_mem_leak: servis kapısının cümlesi + öncelik gerekçesinin anahtarı.
func TestLeakSvcReasonMsg(t *testing.T) {
	ev := leakTestEvent(t, 1024, 782, 45)
	d := decideSvcShadow([]chstore.MLEvent{ev}, nil, nil, chstore.DefaultProblemPriority(), leakNow)[ev.ID]
	why, _ := d.ReasonMsg.A["whyM"].(*chstore.StdMsg)
	if !strings.HasPrefix(d.Reason, "kapıdan geçti: ") || d.ReasonMsg.K != "mlGate.svc.passed" || d.ReasonMsg.A["prio"] != "P3" ||
		why == nil || !strings.HasPrefix(why.K, "prio.memLeak") || !strings.HasSuffix(d.Reason, "("+d.PriorityReason+")") {
		t.Fatalf("%q %+v %+v", d.Reason, d.ReasonMsg, why)
	}
}

func TestExplainHeaderStatusCode(t *testing.T) {
	t0 := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	in := CardInput{StartedAt: t0}
	cases := []struct {
		stage string
		open  bool
		noDat bool
		code  string
		text  string
	}{
		{chstore.MLStageChronic, false, false, "chronic", "Kronik desen · 90 dk"},
		{chstore.MLStagePromote, false, false, "promoted", "Problem'e taşındı · 90 dk"},
		{"", true, false, "running", "Sürüyor · 90 dk"},
		{"", false, true, "noData", "Veri gelmedi, izlenemedi · 90 dk izlendi"},
		{"", false, false, "done", "Bitti · 90 dk sürdü"},
	}
	for _, c := range cases {
		in.Stage, in.EndNoData = c.stage, c.noDat
		end := t0.Add(90 * time.Minute)
		if got := statusOf(in, c.open, end); got != strings.Replace(c.text, "90 dk", durationShortTR(90*time.Minute), 1) {
			t.Fatalf("%s: %q", c.code, got)
		}
		if got := statusCodeOf(in, c.open); got != c.code {
			t.Fatalf("kod %q, istenen %q", got, c.code)
		}
	}
	if shortDurMin(20*time.Second) != 1 || shortDurMin(90*time.Minute) != 90 {
		t.Fatal("dakika")
	}
}

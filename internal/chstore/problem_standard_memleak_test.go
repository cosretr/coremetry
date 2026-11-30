package chstore

// problem_standard_memleak_test.go — v0.10.2515: bellek sızıntısı manşeti
// (TR tek tanım + EN anahtar), öncelik sınırları (24 sa / 2 sa / %80 / %90),
// asla P1 ve oran yok. Ad değerleri uydurmadır.

import (
	"strings"
	"testing"
	"time"
)

const tMiB = 1 << 20

func TestMLPodMemLeakSentence(t *testing.T) {
	base := MemLeakFacts{Workload: "cart", LeakPods: 1, TotalPods: 1, WindowH: 6, FromB: 512 * tMiB, ToB: 780 * tMiB, RateBPerH: 45 * tMiB, LimitB: 1024 * tMiB, ETAH: 5}
	cases := []struct {
		name string
		mod  func(f *MemLeakFacts)
		want string
	}{
		{"süre", func(*MemLeakFacts) {}, "cart: pod belleği düzenli artıyor — 6 saatte 512 MiB → 780 MiB (saatte +45 MiB); bu hızla 1 GiB limitine yaklaşık 5 saatte ulaşır."},
		{"çok pod", func(f *MemLeakFacts) { f.LeakPods, f.TotalPods = 2, 3 },
			"cart: 3 pod'un 2'sinde bellek düzenli artıyor — 6 saatte 512 MiB → 780 MiB (saatte +45 MiB); bu hızla 1 GiB limitine yaklaşık 5 saatte ulaşır."},
		{"limit ≥ %80 dolu", func(f *MemLeakFacts) { f.ToB, f.UsedPct = 880*tMiB, 86 },
			"cart: pod belleği düzenli artıyor — 6 saatte 512 MiB → 880 MiB (saatte +45 MiB); limitin %86'sı dolu (limit 1 GiB)."},
		{"limit yok", func(f *MemLeakFacts) { f.LimitB = 0 },
			"cart: pod belleği düzenli artıyor — 6 saatte 512 MiB → 780 MiB (saatte +45 MiB); bellek limiti tanımlı değil."},
		{"dakika / ondalık", func(f *MemLeakFacts) { f.ETAH, f.LimitB = 0.5, 1.5*(1<<30) },
			"cart: pod belleği düzenli artıyor — 6 saatte 512 MiB → 780 MiB (saatte +45 MiB); bu hızla 1,5 GiB limitine yaklaşık 30 dakikada ulaşır."},
		{"gün", func(f *MemLeakFacts) { f.ETAH = 72 },
			"cart: pod belleği düzenli artıyor — 6 saatte 512 MiB → 780 MiB (saatte +45 MiB); bu hızla 1 GiB limitine yaklaşık 3 günde ulaşır."},
	}
	for _, c := range cases {
		f := base
		c.mod(&f)
		got := MLPodMemLeakSentence(f)
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
		if mlMemLeakMsg(got) == nil {
			t.Errorf("%s: cümle anahtara geri okunmuyor", c.name)
		}
		if strings.Contains(got, "working_set") || strings.Contains(got, "kube_") {
			t.Errorf("%s: ham metrik adı", c.name)
		}
	}
}

// EN anahtar: ham sayılar (bayt, saniye) önyüz biçimleyicisine; EN metin noktalı.
func TestMLMemLeakMsgArgs(t *testing.T) {
	m := mlMemLeakMsg(MLPodMemLeakSentence(MemLeakFacts{Workload: "cart", LeakPods: 2, TotalPods: 3, WindowH: 6, FromB: 512 * tMiB, ToB: 780 * tMiB,
		RateBPerH: 45 * tMiB, LimitB: 1.5 * (1 << 30), ETAH: 1.5}))
	if m == nil || m.K != "h.mlMemLeak" {
		t.Fatalf("anahtar %+v", m)
	}
	a := m.A
	if a["lim"] != "1.5 GiB" || a["limB"] != 1.5*(1<<30) || a["etaSec"] != 5400.0 || a["fromB"] != 512.0*tMiB || a["n"] != 2 || a["tot"] != 3 || a["wl"] != "cart" {
		t.Errorf("argümanlar %+v", a)
	}
	if who, ok := a["whoM"].(*StdMsg); !ok || who.K != "memLeak.many" {
		t.Errorf("whoM %+v", a["whoM"])
	}
	full := mlMemLeakMsg(MLPodMemLeakSentence(MemLeakFacts{Workload: "cart", WindowH: 6, FromB: 512 * tMiB, ToB: 900 * tMiB, RateBPerH: 45 * tMiB, LimitB: 1 << 30, UsedPct: 88}))
	if full == nil || full.K != "h.mlMemLeakFull" || full.A["usedPct"] != 88.0 {
		t.Errorf("dolu %+v", full)
	}
	if nl := mlMemLeakMsg(MLPodMemLeakSentence(MemLeakFacts{Workload: "cart", WindowH: 6, FromB: 1, ToB: 2, RateBPerH: 1})); nl == nil || nl.K != "h.mlMemLeakNoLim" {
		t.Errorf("limitsiz %+v", nl)
	}
}

func TestMemLeakPriorityAndProblem(t *testing.T) {
	cases := []struct {
		name          string
		limit, eta, u float64
		problem       bool
		prio, reason  string
	}{
		{"limit yok", 0, 1, 50, false, "", ""},
		{"limite 24 sa (sınır dahil)", 1, 24, 50, true, "P3", "limite yaklaşık 24 saat"},
		{"limite 24,1 sa", 1, 24.1, 50, false, "", ""},
		{"%80 dolu, limit uzak", 1, 100, 80, true, "P3", "limitin %80'i dolu"},
		{"%79 dolu, limit uzak", 1, 100, 79, false, "", ""},
		{"limite 2 sa (sınır dahil) → P2", 1, 2, 70, true, "P2", "yaklaşık 2 saatte ulaşır"},
		{"limite 2,1 sa → P3", 1, 2.1, 70, true, "P3", ""},
		{"%90 → P2", 1, 30, 90, true, "P2", "limitin %90'ı dolu ve bellek hâlâ artıyor"},
		{"%89 → P3", 1, 30, 89, true, "P3", ""},
	}
	for _, c := range cases {
		if got := MemLeakIsProblem(c.limit, c.eta, c.u, 24); got != c.problem {
			t.Errorf("%s: Problem=%v", c.name, got)
		}
		if !c.problem {
			continue
		}
		p, why, msg := MemLeakPriority(c.eta, c.u)
		if p != c.prio || !strings.Contains(why, c.reason) || msg == nil || strings.Contains(why, "x threshold") {
			t.Errorf("%s: %s %q", c.name, p, why)
		}
	}
}

// Read-time öncelik: kendi dalı, açık kalma P1'i yok, oran yok.
func TestMemLeakProblemNeverP1(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	desc := MLPodMemLeakSentence(MemLeakFacts{Workload: "cart", WindowH: 6, FromB: 512 * tMiB, ToB: 940 * tMiB, RateBPerH: 45 * tMiB, LimitB: 1 << 30, ETAH: 1.9, UsedPct: 92})
	p := Problem{ID: "anomaly-auto:svc:cart-api", RuleID: "anomaly-auto:svc:cart-api", RuleName: MLPromotedRuleNamePrefix + "servis anomalisi", Service: "cart-api", Severity: "critical", Metric: MLMemLeakMetric,
		Comparator: ">=", Value: 92, Threshold: 1.9, Status: "open", StartedAt: now.Add(-30 * time.Hour).UnixNano(), Description: desc}
	if got, why := computePriority(p, now.UnixNano(), DefaultProblemPriority()); got != "P2" || strings.Contains(why, "critical open") {
		t.Errorf("öncelik %s %q", got, why)
	}
	std := StandardizeProblem(p, StdFacts{Now: now})
	if std.HeadlineMsg == nil || std.HeadlineMsg.K != "h.mlMemLeakFull" || std.Impact.Primary.Msg == nil || std.Impact.Primary.Msg.K != "imp.memLeak" {
		t.Errorf("standart %+v / %+v", std.HeadlineMsg, std.Impact.Primary)
	}
	if !strings.Contains(std.NextStep.Href, "tab=infra") {
		t.Errorf("sonraki adım %+v", std.NextStep)
	}
}

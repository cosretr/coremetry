package api

// Servis sağlık özeti — deterministik hüküm eşikleri (her dal).

import (
	"errors"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/healthverdict"
)

func TestServiceHealthVerdict(t *testing.T) {
	base := aiRED{Spans: 1000, ErrorRate: 0.5, P99Ms: 200}
	cases := []struct {
		name   string
		cur    aiRED
		err    error
		probs  int
		trs    int
		label  string
		nextIn string
	}{
		{"sağlıklı", aiRED{Spans: 900, ErrorRate: 0.6, P99Ms: 210}, nil, 0, 0, "Sağlıklı", "aksiyon gerekmiyor"},
		{"hata +2 puan", aiRED{Spans: 900, ErrorRate: 2.5, P99Ms: 210}, nil, 0, 3, "Dikkat", "Hatalı trace'ler"},
		{"hata mutlak %6", aiRED{Spans: 900, ErrorRate: 6, P99Ms: 210}, nil, 0, 3, "Sorunlu", "Hatalı trace'ler"},
		{"p99 +%30", aiRED{Spans: 900, ErrorRate: 0.5, P99Ms: 260}, nil, 0, 0, "Dikkat", "en yavaş operasyon"},
		{"p99 2.5×", aiRED{Spans: 900, ErrorRate: 0.5, P99Ms: 500}, nil, 0, 0, "Sorunlu", "en yavaş operasyon"},
		{"açık problem", aiRED{Spans: 900, ErrorRate: 0.5, P99Ms: 200}, nil, 2, 0, "Dikkat", "kök neden"},
		{"veri yok", aiRED{}, nil, 0, 0, "Veri yok", "genişletin"},
		{"okuma hatası", aiRED{Spans: 5}, errors.New("timeout"), 0, 0, "Veri yok", "genişletin"},
	}
	for _, c := range cases {
		l, r, n := serviceHealthVerdict(c.cur, base, c.err, healthverdict.OpenProblems{Total: c.probs}, c.trs)
		if l != c.label || !strings.Contains(n, c.nextIn) || len(r) == 0 {
			t.Errorf("%s: %s %v %q", c.name, l, r, n)
		}
	}
	if out := renderServiceHealthVerdictTR("Dikkat", []string{"a", "b"}, "x"); !strings.HasPrefix(out, "HÜKÜM (deterministik eşik, model değil): Dikkat — a; b.") {
		t.Errorf("%s", out)
	}
}

// 2026-12-19 — açık problem satırlarının okuma-anı önceliği hükme P1/P2
// dağılımı olarak gider (guided servis sağlığı + servis raporu).
func TestOpenProblemsOfPriority(t *testing.T) {
	probs := []chstore.Problem{{Priority: "P1"}, {Priority: "P2"}, {Priority: "P3"}, {Priority: ""}}
	if got := openProblemsOf(probs); got != (healthverdict.OpenProblems{Total: 4, Severe: 2}) {
		t.Fatalf("got %+v", got)
	}
	if got := openProblemsOf(nil); got != (healthverdict.OpenProblems{}) {
		t.Fatalf("nil: %+v", got)
	}
	healthy := aiRED{Spans: 1000, ErrorRate: 0.1, P99Ms: 120}
	if l, _, _ := serviceHealthVerdict(healthy, healthy, nil, openProblemsOf(probs[:1]), 0); l != healthverdict.LabelCrit {
		t.Errorf("P1 → %s", l)
	}
	if l, _, _ := serviceHealthVerdict(healthy, healthy, nil, openProblemsOf(probs[2:]), 0); l != healthverdict.LabelWarn {
		t.Errorf("P3 + önceliksiz → %s", l)
	}
	red := reportRED{Cur: hvRED(healthy), Base: hvRED(healthy), OpenProblems: openProblemsOf(probs[1:2])}
	if l, _ := serviceReportVerdict(red, reportOpsView{}, exceptionGroupsEvidence{}, nil); l != healthverdict.LabelCrit {
		t.Errorf("rapor P2 → %s", l)
	}
}

// 2026-12-19 — tavanlı (10) liste started_at sırasıyla gelir; tek P1 12.
// satırdaysa listede görünmez. Hüküm yine Sorunlu olmalı: tavana dayanan
// okumada P1/P2 sınırlı ikinci okumadan sayılır.
func TestOpenProblemsBreakdownP1PastCap(t *testing.T) {
	all := make([]chstore.Problem, 12)
	for i := range all {
		all[i].Priority = "P3"
	}
	all[11].Priority = "P1"
	listed := all[:10]
	var gotLimit int
	rescan := func(limit int) ([]chstore.Problem, error) {
		gotLimit = limit
		if limit < len(all) {
			return all[:limit], nil
		}
		return all, nil
	}
	o := openProblemsBreakdown(listed, problemsTotal{n: 12, known: true}, rescan)
	if o != (healthverdict.OpenProblems{Total: 12, Severe: 1}) || gotLimit != openProblemsSevereScan {
		t.Fatalf("got %+v (limit %d)", o, gotLimit)
	}
	healthy := aiRED{Spans: 1000, ErrorRate: 0.1, P99Ms: 120}
	if l, rs, _ := serviceHealthVerdict(healthy, healthy, nil, o, 0); l != healthverdict.LabelCrit || rs[0] != "1 açık P1/P2 problem" || rs[1] != "11 diğer açık problem" {
		t.Errorf("P1 son satırda: %s %v", l, rs)
	}
	// Toplam bilinmiyor (sayım düştü) → yine ikinci okuma.
	if o := openProblemsBreakdown(listed, problemsTotal{}, rescan); o.Severe != 1 || o.Total != 12 {
		t.Errorf("toplam bilinmiyor: %+v", o)
	}
	// Tavana dayanmadı → ikinci okuma YOK.
	called := false
	noScan := func(int) ([]chstore.Problem, error) { called = true; return nil, nil }
	if o := openProblemsBreakdown(all[:3], problemsTotal{n: 3, known: true}, noScan); called || o != (healthverdict.OpenProblems{Total: 3}) {
		t.Errorf("tavan altı: %+v called=%v", o, called)
	}
	// İkinci okuma düşerse listedeki dağılım kalır.
	failScan := func(int) ([]chstore.Problem, error) { return nil, errors.New("timeout") }
	if o := openProblemsBreakdown(listed, problemsTotal{n: 12, known: true}, failScan); o != (healthverdict.OpenProblems{Total: 12}) {
		t.Errorf("okuma düştü: %+v", o)
	}
}

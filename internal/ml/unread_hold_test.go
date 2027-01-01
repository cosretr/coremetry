package ml

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func unreadCov() tickCoverage {
	c := blindCov(true)
	c.fam["trace_red"] = famCoverage{blind: true, unread: true}
	return c
}

func TestUnreadProblemHold(t *testing.T) {
	row := chstore.Problem{ID: "p1", RuleID: MLSvcRulePrefix + "pay", Service: "pay", Status: "open", Description: "yavaş"}
	plan := func(p chstore.Problem) *groupProblemPlan {
		p.Description += svcResolveReason
		return &groupProblemPlan{Resolve: []chstore.Problem{p}}
	}
	tr, t0, tick, _ := noDataFixture(t)
	r := &Recorder{runs: tr}
	tr.closeStale(t0.Add(tick), unreadCov())
	pl := plan(row)
	if exp := r.holdUnreadProblems(pl, nil, nil, t0.Add(tick)); len(exp) != 0 || len(pl.Resolve) != 0 || len(pl.Refresh) != 1 {
		t.Fatalf("bekletme: %+v", pl)
	}
	held := pl.Refresh[0]
	if !chstore.ProblemHeld(held.Description) || strings.Contains(held.Description, "bitti") {
		t.Fatalf("not: %q", held.Description)
	}
	// Ölçüm döndü: tazelenen satırda not yok; bant içine dönen koşu bugünkü gibi kapanır.
	pl = &groupProblemPlan{Refresh: []chstore.Problem{held}}
	tr.closeStale(t0.Add(2*tick), blindCov(false))
	r.holdUnreadProblems(pl, nil, nil, t0.Add(2*tick))
	if pl.Refresh[0].Description != "yavaş" {
		t.Errorf("not düşmedi: %q", pl.Refresh[0].Description)
	}
	pl = plan(row)
	if r.holdUnreadProblems(pl, nil, nil, t0.Add(2*tick)); len(pl.Resolve) != 1 || !strings.HasSuffix(pl.Resolve[0].Description, svcResolveReason) {
		t.Errorf("biten anomali bugünkü gibi kapanmalı: %+v", pl)
	}
	// 3 saat: koşu ve Problem aynı gerekçeyle.
	tr.closeStale(t0.Add(3*time.Hour), unreadCov())
	pl = plan(held)
	exp := r.holdUnreadProblems(pl, nil, nil, t0.Add(3*time.Hour))
	if len(exp) != 1 || exp[0].Status != "resolved" || !strings.Contains(exp[0].Description, "3 saattir okunamıyor") || strings.Contains(exp[0].Description, "bitti") {
		t.Fatalf("süre sonu: %+v", exp)
	}
	// Yeniden başlatma: koşu yok, kayıtlı olayın KENDİ kaynağı sorulur.
	down := map[string]famCoverage{"trace_red": {blind: true, unread: true}, "log_red": {}}
	trace := chstore.MLEvent{Detector: "op_latency", LastSeen: t0.UnixNano()}
	logEv := chstore.MLEvent{Detector: "new_template", LastSeen: t0.UnixNano()}
	gone := trace
	gone.Stage = chstore.MLStageClosed
	for name, c := range map[string]struct {
		evs  []chstore.MLEvent
		err  error
		held bool
	}{
		"kaynağı okunamıyor":          {evs: []chstore.MLEvent{trace}, held: true},
		"başka kaynak okunamıyor":     {evs: []chstore.MLEvent{logEv}},
		"biri okunuyor":               {evs: []chstore.MLEvent{trace, logEv}},
		"olayı kapanmış":              {evs: []chstore.MLEvent{gone}},
		"açık olay yok":               {},
		"kayıt okunamadı, bilinmiyor": {err: errors.New("ch"), held: true},
	} {
		r2 := &Recorder{runs: newTracker(), cov: tickCoverage{fam: down}}
		pl = plan(row)
		r2.holdUnreadProblems(pl, nil, func(string) ([]chstore.MLEvent, error) { return c.evs, c.err }, t0.Add(time.Hour))
		if (len(pl.Refresh) == 1) != c.held || (len(pl.Resolve) == 1) == c.held {
			t.Errorf("yeniden başlatma, %s: %+v", name, pl)
		}
	}
	// Boş kova okuma hatası değildir: Problem bekletilmez.
	tr3, t3, tick3, _ := noDataFixture(t)
	tr3.closeStale(t3.Add(tick3), blindCov(true))
	if _, unread, known := tr3.unreadService("pay"); unread || !known {
		t.Error("boş kova okunamadı sayıldı")
	}
}

// Ölçüm gelmeden süresi dolan koşu Problem açmaz; okunan servisinki açılır.
func TestUnreadNeverOpens(t *testing.T) {
	tr, t0, tick, _ := noDataFixture(t)
	r := &Recorder{runs: tr}
	tr.closeStale(t0.Add(tick), unreadCov())
	pl := &groupProblemPlan{
		Open:      []chstore.Problem{{ID: "p1", Service: "pay"}, {ID: "p2", Service: "cart"}},
		LiveGroup: map[string]string{"g1": "p1", "g2": "p2"}, LiveSvc: map[string]string{"e1": "p1", "e2": "p2"},
	}
	r.holdUnreadProblems(pl, nil, nil, t0.Add(tick))
	if len(pl.Open) != 1 || pl.Open[0].ID != "p2" || len(pl.LiveGroup) != 1 || len(pl.LiveSvc) != 1 {
		t.Errorf("%+v", pl)
	}
}

type failingThanos struct{ cls []ThanosCluster }

func (f failingThanos) Clusters() []ThanosCluster { return f.cls }
func (f failingThanos) Instant(context.Context, string, string, time.Time) ([]ThanosSample, error) {
	return nil, errors.New("thanos: 503")
}

// Okunamayan cluster'ın koşusu tutulur; kaldırılan cluster'ınki tutulmaz.
func TestThanosRunBlind(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	cfg := chstore.DefaultMLConfig()
	fam := chstore.MLMetricDetectorNames[0]
	cfg.Enabled, cfg.Detectors = true, map[string]bool{fam: true}
	ms := NewMetricSources()
	ms.lastDetect = now
	ms.src[fam] = chstore.MLMetricSource{Source: "thanos"}
	ms.variant[fam] = map[string]int{"c1": 0}
	d := NewMetricThanos(failingThanos{[]ThanosCluster{{ID: "1", Name: "c1"}}}, ms)
	if _, err := d.Tick(context.Background(), Deps{}, cfg, now); err != nil {
		t.Fatal(err)
	}
	id := familyVariantSets(cfg, fam)[0][0].ID
	for cl, want := range map[string]bool{"c1": true, "c2": false} {
		if got := d.runBlind(chstore.MLEvent{Detector: fam, Code: thanosMetricPart(fam, id, cl)}); got != want {
			t.Errorf("%s: %v (%v)", cl, got, d.miss)
		}
	}
}

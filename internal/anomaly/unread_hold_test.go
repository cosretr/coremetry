package anomaly

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestSeriesUnread(t *testing.T) {
	for name, c := range map[string]struct {
		span bool
		used redSourceUsed
		want bool
	}{
		"toplu okuma düştü":             {true, redSourceUsed{}, true},
		"toplu okuma düştü, VM okundu":  {true, redSourceUsed{VM: true}, false},
		"VM okunamadı":                  {false, redSourceUsed{Hold: true, Reason: redReasonVMError + " (x)"}, true},
		"VM ısınıyor":                   {false, redSourceUsed{Hold: true, Reason: "ısınma"}, false},
		"okundu, servis veri taşımıyor": {false, redSourceUsed{}, false},
	} {
		if got := seriesUnread(c.span, c.used); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	// Düşen metrik haritada yok, boş cevap var: ayrım buna dayanır.
	b, _, _ := batchSeries([]string{"bad", "empty"}, func(m string) (map[string][]float64, map[string][]float64, error) {
		if m == "bad" {
			return nil, nil, errors.New("timeout")
		}
		return nil, nil, nil
	}, nil)
	if _, ok := b["bad"]; ok {
		t.Error("düşen metrik haritada")
	}
	if _, ok := b["empty"]; !ok {
		t.Error("boş cevap okunmuş sayılmalı")
	}
}

// Süresi dolan sahip, başka dedektörün canlı üyesi varken kapanmaz.
func TestOwnerInUse(t *testing.T) {
	ctx := context.Background()
	owner := chstore.Problem{ID: "p1", RuleID: "anomaly:orders-api:error_rate", Service: "orders-api", Status: "open"}
	st := newFakeMemberStore()
	if ownerInUse(ctx, st, owner, memNow) {
		t.Error("üyesi yok")
	}
	st.evErr = errors.New("ch")
	if !ownerInUse(ctx, st, owner, memNow) {
		t.Error("üyeler okunamadı: kapatılmaz")
	}
	if owner.RuleID = exceptionStormRuleID; ownerInUse(ctx, st, owner, memNow) {
		t.Error("sahip olamayan aile sorulmaz")
	}
}

// Ölçüm dönünce histerezis tazelemesi notu düşürür; yeni satır ve bildirim yok.
func TestTouchDropsHoldNote(t *testing.T) {
	ctx, st := context.Background(), newFakeMemberStore()
	row, _ := chstore.StepProblemHold(chstore.Problem{ID: "p1", RuleID: "anomaly:orders-api:p99_ms", Service: "orders-api", Metric: "p99_ms", Status: "open", Description: "p99 yüksek"},
		chstore.HoldUnread, time.Time{}, memNow)
	m := LoadMembers(ctx, st, chstore.NewOpenProblems([]chstore.Problem{row}), MemberDetMetricAnomaly, memNow)
	(&Detector{}).applyOutcome(ctx, "orders-api", "p99_ms", anomalyOutcome{Action: "none"}, chstore.DefaultAnomalySensitivity(), m)
	if len(st.problems) != 1 {
		t.Fatalf("tek yazım: %+v", st.problems)
	}
	for _, p := range st.problems {
		if p.ID != "p1" || p.Description != "p99 yüksek" {
			t.Errorf("not düşmedi: %+v", p)
		}
	}
}

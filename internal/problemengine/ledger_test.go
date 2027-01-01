package problemengine

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect"
)

// oldP1 — eski motorun P1 saydığı açık kayıt (eşiğin 4 katı, critical).
func oldP1(id, rule, svc string, start time.Time) chstore.Problem {
	return chstore.Problem{ID: id, RuleID: rule, Service: svc, Severity: "critical", Status: "open", Value: 40, Threshold: 10, Comparator: ">", StartedAt: start.UnixNano()}
}

func noWhy(chstore.Problem) string { return "" }

func lastReportOf(f *fake) chstore.ProblemEngineShadow { return f.reports[len(f.reports)-1] }

// Karar 3'ün verisi: eski motorun P1'lerinden v2'nin hiç açmadıkları birikir,
// kapananlar da kalır; v2'nin açtığı ve hiç değişmeyecek aileler girmez.
func TestMissedP1Accumulates(t *testing.T) {
	detectOwn(t)
	f := &fake{open: []chstore.Problem{oldP1("a", "monitor:x", "x", at(0))}}
	e := New(f, nil, f, lead())
	det := &fakeDet{res: problemdetect.Result{Events: []pc.Event{ownErr("orders", pc.StOpen, at(1), at(1))}}}
	e.SetDetector(det)
	run(t, e, f, 0, 0)
	f.open = []chstore.Problem{oldP1("a", "monitor:x", "x", at(0)), // v2 bunu da açar (olay besler)
		oldP1("seen", "anomaly-auto:svc:orders", "orders", at(1)),
		oldP1("miss", "anomaly-auto:svc:cart", "cart", at(2)),
		oldP1("user", "my-rule", "cart", at(2))}
	run(t, e, f, 1, 10)
	tr := e.term.ledger.d
	if len(tr.Missed) != 1 || tr.Missed[0].ID != "miss" || !tr.Missed[0].Pending || tr.MissedP1() != 0 {
		t.Fatalf("süre dolmadan: %+v", tr.Missed)
	}
	run(t, e, f, 11, 20)
	if tr = e.term.ledger.d; tr.MissedP1() != 1 || tr.Missed[0].Reason == "" {
		t.Fatalf("15 dk sonra: %+v", tr.Missed)
	}
	f.open = f.open[:2] // kapandı: listede kalır
	run(t, e, f, 21, 40)
	if tr = e.term.ledger.d; tr.MissedP1() != 1 || !tr.Missed[0].Closed {
		t.Fatalf("kapandıktan sonra: %+v", tr.Missed)
	}
	if n := len(tr.Days); n != 1 || tr.Days[0].Old != 2 || tr.Days[0].OldP1 != 2 || tr.Days[0].New != 2 {
		t.Errorf("günlük sayılar: %+v", tr.Days)
	}
	if tr.OwnSince != at(0).UnixNano() || tr.LastAt != at(40).UnixNano() {
		t.Errorf("dönem %d..%d", tr.OwnSince, tr.LastAt)
	}
}

// Yeni lider birikimi son rapordan sürdürür; aynı kayıt iki kez sayılmaz. Bir
// saatten uzun kesinti dönemi baştan başlatır.
func TestLedgerSurvivesHandover(t *testing.T) {
	detectOwn(t)
	f := &fake{}
	first := New(f, nil, f, lead())
	first.SetDetector(&fakeDet{})
	run(t, first, f, 0, 1)
	f.open = []chstore.Problem{oldP1("miss", "anomaly-auto:svc:cart", "cart", at(2))}
	run(t, first, f, 2, 30)
	before := *lastReportOf(f).Transition

	second := New(f, nil, f, lead())
	second.SetDetector(&fakeDet{})
	run(t, second, f, 36, 60)
	after := second.term.ledger.d
	if after.OwnSince != before.OwnSince || after.MissedP1() != 1 || after.Days[0].Old != 1 || after.Days[0].OldP1 != 1 || after.Days[0].Minutes <= before.Days[0].Minutes {
		t.Errorf("devir:\n önce %+v\n sonra %+v", before, after)
	}

	third := New(f, nil, f, lead())
	third.SetDetector(&fakeDet{})
	f.open = nil
	run(t, third, f, 60+200, 60+200)
	if d := third.term.ledger.d; d.OwnSince != at(260).UnixNano() || len(d.Missed) != 0 || len(d.Days) != 1 || d.Days[0].Old != 0 {
		t.Errorf("kesinti sonrası: %+v", d)
	}
}

// Önceki rapor okunamazsa üstüne yazılmaz: 7 günlük birikim silinirdi.
func TestUnreadReportIsNotOverwritten(t *testing.T) {
	detectOwn(t)
	f := &fake{shadowErr: fmt.Errorf("okunamadı")}
	e := New(f, nil, f, lead())
	e.SetDetector(&fakeDet{})
	if err := e.Tick(context.Background(), at(0)); err == nil || len(f.reports) != 0 {
		t.Fatalf("hata %v, yazılan rapor %d", err, len(f.reports))
	}
	f.shadowErr = nil
	run(t, e, f, 1, 1)
	if len(f.reports) != 1 || f.reports[0].Transition == nil {
		t.Fatalf("raporlar %+v", f.reports)
	}
}

// Kaynak legacy'ye alınınca kesintisiz dönem biter.
func TestLegacyEndsOwnPeriod(t *testing.T) {
	detectOwn(t)
	f := &fake{}
	e := New(f, nil, f, lead())
	e.SetDetector(&fakeDet{})
	run(t, e, f, 0, 5)
	restore := chstore.SetProblemEngineForTest(chstore.ProblemEngineSetting{Mode: "shadow", Detect: "legacy"})
	run(t, e, f, 6, 8)
	restore()
	if lastReportOf(f).Transition != nil {
		t.Error("legacy raporunda geçiş verisi var")
	}
	run(t, e, f, 9, 9)
	if got := e.term.ledger.d.OwnSince; got != at(9).UnixNano() {
		t.Errorf("dönem %v", time.Unix(0, got))
	}
}

// Kaçırılan P1 listesi sınırlıdır ve 7 günden eskisi düşer.
func TestMissedIsBounded(t *testing.T) {
	l := newLedger(nil)
	l.tick(nil, nil, nil, nil, noWhy, t0)
	var open []chstore.Problem
	for i := range chstore.EngineMissedMax + 50 {
		open = append(open, oldP1(fmt.Sprintf("p%03d", i), "monitor:x", "x", at(1)))
	}
	l.tick(open, nil, nil, nil, noWhy, at(1))
	if len(l.d.Missed) != chstore.EngineMissedMax || l.d.MissedDropped != 50 {
		t.Fatalf("%d kayıt, %d düşen", len(l.d.Missed), l.d.MissedDropped)
	}
	for m := 2; m < 9*24*60; m += 30 {
		l.tick(nil, nil, nil, nil, noWhy, at(m))
	}
	if len(l.d.Missed) != 0 || len(l.d.Days) != chstore.EngineLedgerDays+1 {
		t.Errorf("%d kayıt, %d gün", len(l.d.Missed), len(l.d.Days))
	}
}

// Karar 9: yalnız ölçüm.
func TestMultiClusterCost(t *testing.T) {
	pod := func(svcs ...string) entity.LivePod {
		p := entity.LivePod{}
		for _, s := range svcs {
			p.Services = append(p.Services, entity.LiveService{Name: s})
		}
		return p
	}
	views := []*entity.LiveView{{ClusterID: "a", Pods: []entity.LivePod{pod("orders"), pod("orders", "cart")}},
		{ClusterID: "b", Pods: []entity.LivePod{pod("orders")}}, {ClusterID: "c", Pods: []entity.LivePod{pod("orders", "search")}}, nil}
	multi := multiCluster(views)
	if len(multi) != 1 || multi["orders"] != 3 {
		t.Fatalf("%v", multi)
	}
	// 3 servis, 3 çift, 6 rota → servis başına 4 özne; 2 fazla cluster × 4 × 4.
	if c := clusterCost(multi, &chstore.ProblemEngineCoverage{Services: 3, Pairs: 3, Routes: 6}); c.Services != 1 || c.Extra != 2 || c.Series != 32 {
		t.Errorf("%+v", c)
	}
}

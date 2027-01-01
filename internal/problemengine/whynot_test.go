package problemengine

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect"
)

type sayingDet struct {
	fakeDet
	say map[string]string // servis|ölçü → cümle
}

func (d *sayingDet) Explain(svc, m string) (string, bool) {
	s, ok := d.say[svc+"|"+m]
	return s, ok
}

// Prod gölge raporu (2026-12-31): kaçan P1'in yanında nedeni durur; süre dolunca
// değişmez, üretilemezse boş kalır.
func TestMissedP1SaysWhy(t *testing.T) {
	detectOwn(t)
	f := &fake{}
	e := New(f, nil, f, lead())
	det := &sayingDet{say: map[string]string{"cart|" + pc.MErr: "dakikada 3 istek var", "toplu|" + pc.MLag: "birikme eriyor",
		"grup|" + pc.MErr: "hata normal", "grup|" + pc.MMedian: "süre normal"}}
	e.SetDetector(det)
	run(t, e, f, 0, 0)
	row := func(id, rule, svc, metric string) chstore.Problem {
		p := oldP1(id, rule, svc, at(1))
		p.Metric = metric
		return p
	}
	f.open = []chstore.Problem{row("hata", "anomaly-auto:svc:cart", "cart", "error_rate"),
		row("lag", "anomaly-auto:group:x", "toplu", "ml_group_lag"),
		row("grup", "anomaly-auto:group:y", "grup", "ml_group_signals"),
		row("gizli", "anomaly-auto:svc:q", "q", "error_rate"), nameRow(1814, -600)}
	f.open[4].ID = "ad"
	run(t, e, f, 1, 20)
	det.say["cart|"+pc.MErr] = "başka"
	run(t, e, f, 21, 25)
	got := map[string]string{}
	for _, m := range e.term.ledger.d.Missed {
		got[m.ID] = m.Why
	}
	for id, want := range map[string]string{"hata": "dakikada 3 istek var", "lag": "birikme eriyor", "grup": "hata normal; süre normal",
		"gizli": "", "ad": "son 5 dakikada 0 kez"} {
		if s, ok := got[id]; !ok || want == "" && s != "" || !strings.Contains(s, want) {
			t.Errorf("%s: %q, beklenen %q", id, s, want)
		}
	}
	if s := e.term.whyNot(det, row("s", "anomaly-auto:svc:z", "z", chstore.MLMemLeakMetric)); !strings.Contains(s, "tek başına Problem açmaz") {
		t.Errorf("sızıntı: %q", s)
	}
}

// Günlük sayı türüne göre ayrılır: prod'daki 93 Problemin dağılımı bununla okunur.
func TestDayCountsByKind(t *testing.T) {
	detectOwn(t)
	f := &fake{}
	e := New(f, nil, f, lead())
	wl := ownErr("", pc.StOpen, at(1), at(1))
	wl.ID, wl.Entity, wl.Kind, wl.Measure, wl.Class = "w", "workload:a/b", "workload", pc.MWorkloadDown, pc.ClsUnavail
	e.SetDetector(&fakeDet{res: problemdetect.Result{Events: []pc.Event{ownErr("orders", pc.StOpen, at(1), at(1)), wl}}})
	f.open = []chstore.Problem{oldP1("a", "anomaly-auto:svc:orders", "orders", at(1))}
	run(t, e, f, 0, 15)
	d := lastReportOf(f).Transition.Days
	if len(d) != 1 || d[0].New != 2 || d[0].NewBy["service:"+pc.MErr] != 1 || d[0].NewBy["workload:"+pc.MWorkloadDown] != 1 || d[0].OldBy["anomaly-auto"]+d[0].OldBy["anomaly-auto:svc"] != 1 {
		t.Errorf("%+v", d)
	}
}

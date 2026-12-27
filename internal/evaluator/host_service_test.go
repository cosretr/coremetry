package evaluator

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// hsView — orders servisinin verilen sunuculardaki görünümü.
func hsView(state int, reporting bool, down *vmetrics.HostServiceDown, hosts ...string) hostServiceView {
	v := hostServiceView{down: map[hostServicePair]vmetrics.HostServiceDown{}, state: map[hostServicePair]vmetrics.HostServiceState{}, reporting: map[string]bool{}}
	for _, h := range hosts {
		k := vmetrics.HostServiceKey(h, "OrdersSvc")
		if state > 0 {
			v.state[k] = vmetrics.HostServiceState{Host: h, Name: "OrdersSvc", State: state}
		}
		if down != nil {
			d := *down
			d.Host, d.Service, d.Name, d.Display = h, "svc-"+h, "OrdersSvc", "Orders Service"
			v.down[k] = d
		}
		v.reporting[h] = reporting
	}
	return v
}

func hsOpen(hosts ...string) map[string]*chstore.Problem {
	out := map[string]*chstore.Problem{}
	for _, h := range hosts {
		id := chstore.HostServiceProblemID(h, "OrdersSvc")
		out[id] = &chstore.Problem{ID: id, RuleID: chstore.RuleHostService, Service: "svc-" + h, Severity: "warning", Status: "open", StartedAt: 7, Description: "eski"}
	}
	return out
}

func TestPlanHostServices(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	down := func(min int, ran bool) *vmetrics.HostServiceDown {
		return &vmetrics.HostServiceDown{ExitCode: "1067", RanBefore: ran, For: time.Duration(min) * time.Minute}
	}
	const stopped, running = vmetrics.HostServiceStopped, vmetrics.HostServiceRunning
	for name, c := range map[string]struct {
		v         hostServiceView
		open      map[string]*chstore.Problem
		o, rf, rs int
	}{
		"10 dakikadan kısa":                       {hsView(stopped, true, down(9, true), "a"), nil, 0, 0, 0},
		"10 dakikada açılır":                      {hsView(stopped, true, down(10, true), "a"), nil, 1, 0, 0},
		"hiç çalışmamış servis açılmaz":           {hsView(stopped, true, down(600, false), "a"), nil, 0, 0, 0},
		"ayağa kalkmış, eski ölçü pencerede":      {hsView(running, true, down(30, true), "a"), nil, 0, 0, 0},
		"durumu bilinmeyen açılmaz":               {hsView(0, true, down(30, true), "a"), nil, 0, 0, 0},
		"sürüyor":                                 {hsView(stopped, true, down(30, true), "a"), hsOpen("a"), 0, 1, 0},
		"ajan yeniden başladı, süre sıfırlandı":   {hsView(stopped, true, down(1, false), "a"), hsOpen("a"), 0, 1, 0},
		"ayağa kalkınca kapanır":                  {hsView(running, true, down(30, true), "a"), hsOpen("a"), 0, 0, 1},
		"elle durduruldu ya da devre dışı":        {hsView(stopped, true, nil, "a"), hsOpen("a"), 0, 0, 1},
		"sunucu sustu: açık kalır, tazelenir":     {hsView(stopped, false, nil, "a"), hsOpen("a"), 0, 1, 0},
		"bir gündür haber yok: kapanır":           {hsView(0, false, nil, "a"), hsOpen("a"), 0, 0, 1},
		"9 sunucuda ayrı ayrı":                    {hsView(stopped, true, down(30, true), hsHosts(9)...), nil, 9, 0, 0},
		"10 sunucuda tek Problem":                 {hsView(stopped, true, down(30, true), hsHosts(10)...), nil, 1, 0, 0},
		"2000 sunucuda tek Problem":               {hsView(stopped, true, down(30, true), hsHosts(2000)...), nil, 1, 0, 0},
		"ayrı açıkken yayıldı: tekler kapanır":    {hsView(stopped, true, down(30, true), hsHosts(10)...), hsOpen(hsHosts(4)...), 1, 0, 4},
		"yayılmış, 5 sunucuya indi: tek kalır":    {hsView(stopped, true, down(30, true), hsHosts(5)...), hsOpen("*"), 0, 1, 0},
		"yayılmış, 4 sunucuya indi: ayrı yazılır": {hsView(stopped, true, down(30, true), hsHosts(4)...), hsOpen("*"), 4, 0, 1},
		"kaynak boş, açık yok":                    {hostServiceView{}, nil, 0, 0, 0},
	} {
		o, rf, rs := planHostServices(c.v, c.open, now)
		if len(o) != c.o || len(rf) != c.rf || len(rs) != c.rs {
			t.Errorf("%s: açılan %d, tazelenen %d, kapanan %d; beklenen %d %d %d", name, len(o), len(rf), len(rs), c.o, c.rf, c.rs)
		}
		for _, p := range rf {
			if p.StartedAt != 7 || p.Status != "open" {
				t.Errorf("%s: tazeleme başlangıcı ya da durumu değiştirdi: %+v", name, p)
			}
		}
	}
}

func hsHosts(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("app-%04d", i)
	}
	return out
}

func TestHostServiceProblem(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	d := &vmetrics.HostServiceDown{ExitCode: "1067", RanBefore: true, For: time.Hour}
	o, _, _ := planHostServices(hsView(vmetrics.HostServiceStopped, true, d, "app-01"), nil, now)
	p := o[0]
	if p.Service != "svc-app-01" || p.Severity != "warning" || p.Description != "Orders Service (OrdersSvc) çalışmıyor: beklenmedik biçimde kapandı (Windows hata kodu 1067) · sunucu app-01" {
		t.Errorf("%+v", p)
	}
	d.ExitCode = "0" // Windows hata saklamadı
	o, _, _ = planHostServices(hsView(vmetrics.HostServiceStopped, true, d, "app-01"), nil, now)
	if o[0].Description != "Orders Service (OrdersSvc) çalışmıyor: sunucu açıldığından beri başlamadı · sunucu app-01" {
		t.Errorf("%+v", o[0])
	}
	// Bildirim yok: yaşlanınca yükseltme bildirim gönderirdi.
	if !escalationExempt(p.RuleID) {
		t.Error("yükseltmeden muaf değil")
	}
	if chstore.ProblemCategory(p) != chstore.CategoryAvailability || chstore.ProblemBubbleMode(&p) != chstore.BubbleModeNone {
		t.Errorf("sınıf: %s, %s", chstore.ProblemCategory(p), chstore.ProblemBubbleMode(&p))
	}
	if h := chstore.StandardizeProblem(p, chstore.StdFacts{Now: now}).Headline; h != "app-01: OrdersSvc servisi hatayla durdu" {
		t.Errorf("başlık: %s", h)
	}
	o, _, _ = planHostServices(hsView(vmetrics.HostServiceStopped, true, d, hsHosts(37)...), nil, now)
	p = o[0]
	if !strings.HasSuffix(p.Description, "37 sunucuda hatayla durdu · app-0000, app-0001, app-0002, app-0003, app-0004 ve 32 sunucu daha") {
		t.Errorf("%s", p.Description)
	}
	if h := chstore.StandardizeProblem(p, chstore.StdFacts{Now: now}).Headline; h != "OrdersSvc servisi 37 sunucuda hatayla durdu" {
		t.Errorf("başlık: %s", h)
	}
	// Tur tavanı.
	v := hostServiceView{down: map[hostServicePair]vmetrics.HostServiceDown{}, state: map[hostServicePair]vmetrics.HostServiceState{}}
	for i := range 80 {
		k := vmetrics.HostServiceKey("app-01", fmt.Sprint("s", i))
		v.down[k] = vmetrics.HostServiceDown{Host: k[0], Name: k[1], RanBefore: true, For: time.Hour}
		v.state[k] = vmetrics.HostServiceState{State: vmetrics.HostServiceStopped}
	}
	if o, _, _ := planHostServices(v, nil, now); len(o) != hostServiceMaxNew {
		t.Errorf("tur tavanı: %d", len(o))
	}
}

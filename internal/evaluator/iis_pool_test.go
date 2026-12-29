package evaluator

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

var iisNow = time.Unix(1_700_000_000, 0)

func iisEvent(host, pool string, id, pid int, ago time.Duration) chstore.ServerEventRow {
	return chstore.ServerEventRow{Time: iisNow.Add(-ago), Host: host, Service: "srv-" + host,
		Body: fmt.Sprintf(`{"provider":{"name":"Microsoft-Windows-WAS"},"event_id":{"id":%d},"event_data":{"param1":%q,"param2":"%d"}}`, id, pool, pid)}
}

// iisFake — VM: havuzun durum ölçümleri (ne kadar önce → durum).
type iisFake struct {
	rows    []chstore.ServerEventRow
	samples map[iisPoolKey]map[time.Duration]int
	calls   []time.Duration
	err     error
}

func (f *iisFake) reader() iisPoolReader {
	return iisPoolReader{
		events: func(context.Context, chstore.ServerEventQuery) ([]chstore.ServerEventRow, error) { return f.rows, nil },
		states: func(_ context.Context, _ time.Time, window time.Duration, hosts, pools []string) (map[[2]string]int, error) {
			f.calls = append(f.calls, window)
			out := map[[2]string]int{}
			for k, m := range f.samples {
				if len(hosts) > 0 && !slices.Contains(hosts, k[0]) || len(pools) > 0 && !slices.Contains(pools, k[1]) {
					continue
				}
				for _, ago := range slices.Sorted(maps.Keys(m)) {
					if ago < window {
						out[k] = m[ago]
						break
					}
				}
			}
			return out, f.err
		},
	}
}

func iisOpen(metric string, age time.Duration, hosts ...string) map[string]*chstore.Problem {
	out := map[string]*chstore.Problem{}
	for _, h := range hosts {
		id := chstore.IISPoolProblemID(h, "Demo Web")
		out[id] = &chstore.Problem{ID: id, RuleID: chstore.RuleIISPool, Metric: metric, Service: "demo-web", Severity: "warning", Status: "open",
			StartedAt: iisNow.Add(-age).UnixNano(), Description: "eski"}
	}
	return out
}

func iisAt(m map[time.Duration]int) map[iisPoolKey]map[time.Duration]int {
	return map[iisPoolKey]map[time.Duration]int{vmetrics.IISPoolKey("web-01", "Demo Web"): m}
}

func TestPlanIISPools(t *testing.T) {
	const min = time.Minute
	const up, down, idle = 3, 5, 2
	ev := func(id, pid int, ago time.Duration) chstore.ServerEventRow {
		return iisEvent("web-01", "Demo Web", id, pid, ago)
	}
	was := func(evs ...chstore.ServerEventRow) []chstore.ServerEventRow { return evs }
	stopped, crashing := chstore.IISPoolStoppedMetric, chstore.IISPoolCrashesMetric
	many := func(n int, id int) (out []chstore.ServerEventRow) {
		for i := range n {
			out = append(out, iisEvent(fmt.Sprintf("web-%04d", i), "Demo Web", id, 0, 11*min))
		}
		return out
	}
	fleetDown := func(n int) map[iisPoolKey]map[time.Duration]int {
		out := map[iisPoolKey]map[time.Duration]int{}
		for i := range n {
			out[vmetrics.IISPoolKey(fmt.Sprintf("web-%04d", i), "Demo Web")] = map[time.Duration]int{min: down}
		}
		return out
	}
	for name, c := range map[string]struct {
		rows      []chstore.ServerEventRow
		samples   map[iisPoolKey]map[time.Duration]int
		open      map[string]*chstore.Problem
		o, rf, rs int
	}{
		"tek çökme":                       {was(ev(5011, 7, 5*min)), iisAt(map[time.Duration]int{min: up}), nil, 0, 0, 0},
		"yenileme":                        {was(ev(5074, 7, min), ev(5117, 8, min), ev(5080, 0, min), ev(5079, 0, 2*min)), nil, nil, 0, 0, 0},
		"tek çökme iki olay yazmış":       {was(ev(5011, 7, 5*min), ev(5009, 7, 5*min), ev(5010, 8, 5*min)), nil, nil, 0, 0, 0},
		"15 dakikada üç süreç":            {was(ev(5011, 7, min), ev(5011, 8, 5*min), ev(5010, 9, 14*min)), iisAt(map[time.Duration]int{min: up}), nil, 1, 0, 0},
		"üç çökme yarım saate yayılmış":   {was(ev(5011, 7, min), ev(5011, 8, 10*min), ev(5011, 9, 20*min)), nil, nil, 0, 0, 0},
		"durdu, daha yeni":                {was(ev(5002, 0, min)), iisAt(map[time.Duration]int{10 * time.Second: down}), nil, 0, 0, 0},
		"durdu":                           {was(ev(5002, 0, 3*min)), iisAt(map[time.Duration]int{min: down}), nil, 1, 0, 0},
		"durdu, geri gelmiş":              {was(ev(5002, 0, 5*min)), iisAt(map[time.Duration]int{min: up}), nil, 0, 0, 0},
		"durdu, geri gelmiş, istek yok":   {was(ev(5002, 0, 5*min)), iisAt(map[time.Duration]int{min: idle}), nil, 0, 0, 0},
		"ölçüm olaydan eski":              {was(ev(5002, 0, 5*min)), iisAt(map[time.Duration]int{6 * min: up}), nil, 0, 0, 0},
		"ölçüm hiç gelmiyor":              {was(ev(5057, 0, 11*min)), nil, nil, 1, 0, 0},
		"ölçüm yok, sonradan süreç açmış": {was(ev(5002, 0, 20*min), ev(5011, 9, 12*min)), nil, nil, 0, 0, 0},
		"döngü kapanışla bitti":           {was(ev(5002, 0, 5*min), ev(5011, 7, 5*min), ev(5011, 8, 6*min), ev(5011, 9, 7*min)), iisAt(map[time.Duration]int{min: up}), nil, 0, 0, 0},

		"sürüyor, olay penceresi geçti":    {nil, iisAt(map[time.Duration]int{min: down}), iisOpen(stopped, 5*time.Hour, "web-01"), 0, 1, 0},
		"havuz açıldı":                     {nil, iisAt(map[time.Duration]int{min: up}), iisOpen(stopped, 5*time.Hour, "web-01"), 0, 0, 1},
		"elle açıldı, olay hâlâ pencerede": {was(ev(5002, 0, 20*min), ev(5011, 7, 21*min)), iisAt(map[time.Duration]int{min: up}), iisOpen(stopped, 18*min, "web-01"), 0, 0, 1},
		"döngü: son çökme 20 dakika önce":  {was(ev(5011, 7, 20*min)), iisAt(map[time.Duration]int{min: up}), iisOpen(crashing, time.Hour, "web-01"), 0, 1, 0},
		"döngü: yarım saattir sakin":       {nil, iisAt(map[time.Duration]int{min: up}), iisOpen(crashing, time.Hour, "web-01"), 0, 0, 1},
		"sunucu sustu":                     {nil, iisAt(map[time.Duration]int{3 * time.Hour: up}), iisOpen(stopped, 50*time.Hour, "web-01"), 0, 1, 0},
		"ölçüm hiç yok, yeni":              {nil, nil, iisOpen(stopped, 5*time.Hour, "web-01"), 0, 1, 0},
		"bir gündür haber yok":             {nil, nil, iisOpen(stopped, 25*time.Hour, "web-01"), 0, 0, 1},

		"9 sunucu ayrı ayrı":                 {many(9, 5002), fleetDown(9), nil, 9, 0, 0},
		"10 sunucuda tek satır":              {many(10, 5002), fleetDown(10), nil, 1, 0, 0},
		"yayılmış, olaylar geçti":            {nil, fleetDown(12), iisOpen(stopped, time.Hour, "*"), 0, 1, 0},
		"yayılmış, 4 sunucuya indi":          {nil, fleetDown(4), iisOpen(stopped, time.Hour, "*"), 4, 0, 1},
		"yayılmış, hepsi düzeldi":            {nil, iisAt(map[time.Duration]int{min: up}), iisOpen(stopped, time.Hour, "*"), 0, 0, 1},
		"ayrı açıkken yayıldı":               {many(10, 5002), fleetDown(10), iisOpen(stopped, 9*min, "web-0000", "web-0001"), 1, 0, 2},
		"hiçbir şey yok":                     {nil, nil, nil, 0, 0, 0},
		"okunamayan ve havuzsuz satır geçer": {was(chstore.ServerEventRow{Host: "web-01", Body: "?"}, ev(5002, 0, 0)), nil, nil, 0, 0, 0},
	} {
		f := &iisFake{rows: c.rows, samples: c.samples}
		v, err := f.reader().read(context.Background(), c.open, iisNow)
		if err != nil {
			t.Fatal(err)
		}
		o, rf, rs := planIISPools(v, c.open, func(string, string) string { return "s" }, iisNow)
		if len(o) != c.o || len(rf) != c.rf || len(rs) != c.rs {
			t.Errorf("%s: açılan %d, tazelenen %d, kapanan %d; beklenen %d %d %d", name, len(o), len(rf), len(rs), c.o, c.rf, c.rs)
		}
		for _, p := range rf {
			if p.StartedAt != c.open[p.ID].StartedAt || p.Status != "open" || p.Service != "demo-web" || p.Description == "" {
				t.Errorf("%s: tazeleme satırı bozdu: %+v", name, p)
			}
		}
		if len(c.rows) == 0 && len(c.open) == 0 && len(f.calls) != 0 {
			t.Errorf("%s: gereksiz VM okuması %v", name, f.calls)
		}
	}
	// Yarım okuma hata döner: hiçbir şey açılıp kapanmaz.
	if _, err := (&iisFake{rows: was(ev(5002, 0, 3*min)), err: errors.New("vm")}).reader().read(context.Background(), nil, iisNow); err == nil {
		t.Error("VM hatası yutuldu")
	}
}

func TestIISPoolProblem(t *testing.T) {
	plan := func(v iisPoolView, services ...string) []chstore.Problem {
		o, _, _ := planIISPools(v, nil, func(pool, server string) string { return iisPoolService(pool, server, services) }, iisNow)
		return o
	}
	stop := foldIISPoolEvents([]chstore.ServerEventRow{iisEvent("web-01", "Demo Web", 5002, 0, 12*time.Minute)})
	p := plan(stop, "other", "demo-web")[0]
	if p.Service != "demo-web" || p.Severity != "warning" || p.Description != "Demo Web uygulama havuzu çalışmıyor: çalışan süreç art arda çöktüğü için Windows havuzu kapattı · sunucu web-01" {
		t.Errorf("%+v", p)
	}
	if h := chstore.StandardizeProblem(p, chstore.StdFacts{Now: iisNow}).Headline; h != "web-01: Demo Web havuzu durdu" {
		t.Errorf("başlık: %s", h)
	}
	if !escalationExempt(p.RuleID) {
		t.Error("yükseltmeden muaf değil: yükseltme bildirim gönderirdi")
	}
	if chstore.ProblemCategory(p) != chstore.CategoryAvailability || chstore.ProblemBubbleMode(&p) != chstore.BubbleModeNone {
		t.Errorf("sınıf: %s, %s", chstore.ProblemCategory(p), chstore.ProblemBubbleMode(&p))
	}
	if p := plan(stop, "other")[0]; p.Service != "srv-web-01" {
		t.Errorf("eşleşme yokken servis: %s", p.Service)
	}
	// Windows servisi Problem'i açıkken aynı duruş ikinci kez yazılmaz.
	stop.blocked = map[string]bool{"web-01": true}
	if o := plan(stop); len(o) != 0 {
		t.Errorf("çift Problem: %+v", o)
	}
	loop := plan(foldIISPoolEvents([]chstore.ServerEventRow{
		iisEvent("web-01", "Demo Web", 5011, 1, time.Minute), iisEvent("web-01", "Demo Web", 5011, 2, 2*time.Minute), iisEvent("web-01", "Demo Web", 5012, 3, 3*time.Minute)}))[0]
	if loop.Metric != chstore.IISPoolCrashesMetric || !strings.Contains(loop.Description, "15 dakikada 3 kez") || loop.Value != loop.Threshold {
		t.Errorf("%+v", loop)
	}
	var rows []chstore.ServerEventRow
	for i := range 80 {
		rows = append(rows, iisEvent("web-01", fmt.Sprint("p", i), 5002, 0, 12*time.Minute))
	}
	if o := plan(foldIISPoolEvents(rows)); len(o) != iisPoolMaxNew {
		t.Errorf("tur tavanı: %d", len(o))
	}
}

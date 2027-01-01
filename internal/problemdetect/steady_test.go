package problemdetect

import (
	"strings"
	"testing"
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

// Prod gölge raporu (2026-12-31): eski motorun 9,4 kat dediği kalıp. Dakikada 12
// istekte 5 dakikaya 3 hata düşer; karar 30 dakikalık toplamla verilir.
func TestSteadyErrorsOnLowTraffic(t *testing.T) {
	from, to := 60, 180
	bad := 0
	_, d := setup(t, Options{},
		http("arsiv", func(at time.Time) vmtest.Minute {
			x, m := steady(12, 0, 1)(at), int(at.Sub(t0.Truncate(time.Minute))/time.Minute)
			if x.Failed = 0; m >= from && m < to && m%5 < 3 {
				x.Failed = 1
			}
			return x
		}),
		http("rapor", steady(4, 0, 2)),
		http("vitrin", steady(600, 0.002, 3)))
	for m := from; m < to; m++ {
		if m%5 < 3 {
			bad++
		}
	}
	warm(t, d, from)
	opened, closed, ids, total := 0, 0, map[string]bool{}, 0.0
	for m := from - 2; m < to+60; m++ {
		r := tick(t, d, m)
		if e := find(r, "arsiv", pc.MErr); e != nil {
			ids[e.ID] = true
			if opened == 0 {
				opened = m
			}
			if e.State == pc.StClean {
				closed = m
			}
			total = e.FailedTotal
		}
		switch m {
		case from + 15:
			for svc, want := range map[string]string{"arsiv": "en az 5 gerekir", "rapor": "dakikada 4 istek var", "vitrin": "açma sınırı", "yok": "ölçüm gelmiyor"} {
				if why, ok := d.Explain(svc, pc.MErr); !ok || !strings.Contains(why, want) {
					t.Errorf("%s: %q %v", svc, why, ok)
				}
			}
		case to - 10:
			if why, ok := d.Explain("arsiv", pc.MErr); ok && opened == 0 {
				t.Errorf("açık olay için gerekçe: %q", why)
			}
		}
	}
	if len(ids) != 1 || opened == 0 || opened > from+35 || closed < to+10 || closed > to+35 {
		t.Errorf("olay %v, açılış +%d, kapanış +%d", ids, opened-from, closed-to)
	}
	if total != float64(bad) {
		t.Errorf("başarısız istek %v, gerçek %d", total, bad)
	}
}

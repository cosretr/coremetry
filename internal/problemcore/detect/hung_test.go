package detect

import (
	"testing"
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

func TestHung(t *testing.T) {
	const min = int64(time.Minute)
	load := func(observed float64, st pc.EvState) pc.Event {
		return pc.Event{ID: "yük", Entity: "svc:orders", Measure: pc.MLoad, Class: pc.ClsInfo, Base: 100, Observed: observed, State: st, StartNs: 5 * min, Peak: 3}
	}
	dep := func(target string, st pc.EvState) pc.Event {
		return pc.Event{Entity: "svc:web", Measure: pc.MDepErr, Target: target, TargetRaw: "orders", State: st}
	}
	for name, evs := range map[string][]pc.Event{
		"yük düşüşü tek başına":       {load(5, pc.StOpen)},
		"yük artışı":                  {load(500, pc.StOpen), dep("svc:orders", pc.StOpen)},
		"başka hedef":                 {load(5, pc.StOpen), dep("svc:cart", pc.StOpen)},
		"hedefi çözülmemiş çağıran":   {load(5, pc.StOpen), dep("", pc.StOpen)},
		"çağıran ölçülemiyor":         {load(5, pc.StOpen), dep("svc:orders", pc.StBlind)},
		"yük ölçülemiyor":             {load(5, pc.StBlind), dep("svc:orders", pc.StOpen)},
		"yalnız çağıranın hatası var": {dep("svc:orders", pc.StOpen)},
	} {
		var h Hung
		if got := h.Step(evs, 10*min); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}

	var h Hung
	step := func(m int64, evs ...pc.Event) pc.Event {
		t.Helper()
		got := h.Step(evs, m*min)
		if len(got) != 1 {
			t.Fatalf("dk %d: %+v", m, got)
		}
		return got[0]
	}
	e := step(10, dep("svc:orders", pc.StOpen), load(5, pc.StOpen))
	if e.ID != "svc:orders|hung|5" || e.Measure != pc.MHung || e.Class != pc.ClsUnavail || e.Opens || e.Chronic || e.Peak != 0 || e.StartNs != 5*min {
		t.Errorf("%+v", e)
	}
	// Çağıranlar hiç istek atamaz olsa da düşüş sürdükçe sürer.
	if e = step(11, load(5, pc.StBlind)); e.State != pc.StBlind {
		t.Errorf("%+v", e)
	}
	if e = step(12, load(99, pc.StClean)); e.State != pc.StClean {
		t.Errorf("%+v", e)
	}
	if got := h.Step([]pc.Event{load(5, pc.StOpen)}, 13*min); len(got) != 0 {
		t.Errorf("kapanan olay sürüyor: %+v", got)
	}
	again := load(5, pc.StOpen)
	again.StartNs = 60 * min
	if e = step(70, again, dep("svc:orders", pc.StOpen)); !e.Chronic || e.ID != "svc:orders|hung|60" {
		t.Errorf("%+v", e)
	}
}

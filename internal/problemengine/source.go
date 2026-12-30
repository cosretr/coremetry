package problemengine

// source.go — olay kaynağının seçimi (ayarın detect alanı,
// docs/anomaly/problem-motoru-v2.md §8b).

import (
	"context"
	"fmt"
	"log"
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect"
)

const reasonSwitched = "kaynak değişti"

// ownedDetector — detect=own iken motorun kendisinin ölçtüğü, bu yüzden eski
// olayı okunmayan dedektör. spanmetrics kolu da svc_error_rate adıyla yazar.
func ownedDetector(name string) bool {
	return name == "svc_error_rate" || name == "svc_response_time"
}

// detect — own iken kendi dedektörünün olayları. Kaynak değiştiyse dedektörün
// belleği atılır. Dedektörün hatası tikin hatası değildir: olayları gelmez,
// çekirdek onları ölçülemedi sayar ve rapor söyler.
func (e *Engine) detect(ctx context.Context, t *term, own bool, in *input, now time.Time) error {
	if e.det == nil {
		return nil
	}
	if t.ownKnown && t.own != own {
		e.det.Reset()
		t.adopted, t.coverage = true, nil // yeni kaynak eskisinin olayını devralmaz
	}
	if !own {
		return nil
	}
	if !t.adopted {
		if err := e.adopt(ctx, now); err != nil {
			return err
		}
		t.adopted = true
	}
	res, err := e.tickDetector(ctx, now)
	if err != nil {
		if msg := err.Error(); msg != t.detErr {
			log.Printf("[problem-engine] kendi tespiti: %s", msg)
			t.detErr = msg
		}
		res.Coverage.Errors = append(res.Coverage.Errors, err.Error())
	}
	in.owned, t.coverage = res.Events, &res.Coverage
	return nil
}

// tickDetector — paniği hataya çevirir; bellek güvenilmez olduğundan atılır,
// açık olaylar sonraki tikte dizinden geri alınır.
func (e *Engine) tickDetector(ctx context.Context, now time.Time) (res problemdetect.Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			e.det.Reset()
			e.term.adopted = false
			res, err = problemdetect.Result{}, fmt.Errorf("panik: %v", r)
		}
	}()
	return e.det.Tick(ctx, now)
}

// adopt — liderliğin ilk tiki: dizindeki olay kimlikleri dedektöre verilir,
// öğrenme bitene dek ölçülemedi olarak taşınırlar. Yoksa tabanı olmayan yeni
// lider olayı göremez ve açık Problem 10 dakikada kapanırdı.
func (e *Engine) adopt(ctx context.Context, now time.Time) error {
	a, ok := e.det.(adopter)
	if !ok {
		return nil
	}
	raw, ok, err := e.r.GetProblemEngineIndex(ctx)
	if err != nil {
		return fmt.Errorf("kimlik dizini: %w", err)
	}
	if !ok {
		return nil
	}
	idx, err := decodeIndex(raw)
	if err != nil {
		return nil // restore aynı hatayı günlüğe yazar
	}
	var ids []string
	for _, x := range idx {
		if x.SeedEvent != "" {
			ids = append(ids, x.SeedEvent)
		}
		ids = append(ids, x.Events...)
	}
	a.Adopt(ids, now)
	return nil
}

// switched — etkin kaynağın olayları; kaynak bu tikte değiştiyse öncekinin açık
// olayları da kapanmış olarak: yeni kaynak aynı seriyi görmüyorsa Problem asılı
// kalmaz, görüyorsa açık olay kapanışın önüne geçer ve sürer.
func (t *term) switched(own bool, evs []pc.Event, now time.Time) []pc.Event {
	out := evs
	if t.ownKnown && t.own != own {
		for _, e := range t.owned {
			e.State, e.EndNs, e.EndReason = pc.StClosed, now.UnixNano(), reasonSwitched
			out = append(out, e)
		}
		t.owned = map[string]pc.Event{}
	}
	t.own, t.ownKnown = own, true
	for _, e := range evs {
		k := e.Entity + "|" + e.Measure
		if e.State == pc.StOpen || e.State == pc.StBlind {
			t.owned[k] = e
		} else {
			delete(t.owned, k)
		}
	}
	return out
}

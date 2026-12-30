package problemengine

// source.go — olay kaynağının seçimi (ayarın detect alanı,
// docs/anomaly/problem-motoru-v2.md §8b).

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"slices"
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
	"github.com/cilcenk/coremetry/internal/problemdetect"
)

const reasonSwitched = "kaynak değişti"

// ownedDetector — detect=own iken motorun kendisinin ölçtüğü, bu yüzden eski
// olayı okunmayan dedektör. spanmetrics kolu da svc_error_rate adıyla yazar.
// Pod'un CPU kısması ve bellek artışı eski yoldan gelir.
func ownedDetector(name string) bool {
	switch name {
	case "svc_error_rate", "svc_response_time", "endpoint_impact", "dependency_error_rate", "dependency_latency",
		"svc_downstream_error", "metric_kafka", "pod_oom":
		return true
	}
	return false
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
		t.adopted, t.coverage, t.carry, t.failing = true, nil, problemdetect.Carry{}, nil // yeni kaynak eskisinin olayını devralmaz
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
	} else if c, ok := e.det.(carrier); ok {
		t.carry = c.Carry()
	}
	in.owned, in.blind, in.measured, t.coverage = res.Events, res.Blind, res.Measured, &res.Coverage
	return nil
}

// dropOwnPools — kendi ölçtüğümüz havuz varken eski motorun aynı servisteki
// kanıtı alınmaz: çekirdek ikisini aynı olay sayardı.
func (in *input) dropOwnPools() {
	own := map[string]bool{}
	for _, e := range in.owned {
		if e.Measure == pc.MPool {
			own[e.Entity] = true
		}
	}
	if len(own) > 0 {
		in.batch.Events = slices.DeleteFunc(in.batch.Events, func(e pc.Event) bool { return e.Measure == pc.MPool && own[e.Entity] })
	}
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
	if c, ok := e.det.(carrier); ok { // önce: dizinde aynı serinin kapanmış olayı da olabilir
		e.term.carry = decodeCarry(raw)
		c.Resume(e.term.carry, now)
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
		t.owned, t.hung = map[string]pc.Event{}, detect.Hung{}
	}
	t.own, t.ownKnown = own, true
	t.keepOwned(evs)
	return out
}

// keepOwned — kaynak değişirse kapatılacak açık olaylar.
func (t *term) keepOwned(evs []pc.Event) {
	for _, e := range evs {
		k := e.Entity + "|" + e.Measure + "|" + e.TargetRaw
		if e.State == pc.StOpen || e.State == pc.StBlind {
			t.owned[k] = e
		} else {
			delete(t.owned, k)
		}
	}
}

// hungServices — asılı servisler (karar 4b): yükü düşen ve çağıranların
// ulaşamadığı. Hedefler çözüldükten sonra çağrılır. Karar onay bekliyor: olay
// yalnız kanıttır, Problem açmaz. Toplu iş servisinin yük olayı yoktur, asılı
// da sayılmaz.
func (t *term) hungServices(evs []pc.Event, now time.Time) []pc.Event {
	out := t.hung.Step(evs, now.UnixNano())
	for i := range out {
		out[i].Opens = false
		if out[i].State == pc.StOpen && t.coverage != nil {
			t.coverage.Pending++
		}
	}
	t.keepOwned(out)
	return out
}

// failing — çağıranı hata alan hedef ve bunun son görüldüğü an.
type failing struct {
	target string
	at     int64 // unix ns
}

// failingTargets — yükü yeni olağan sayılmayacak hedefler: bağımlılık hatasının
// bittiği görülmemiş olanlar. Ölçülemeyen ya da ölçülemediği için kapanan hata
// (yeni lider eski arızayı saatlerce yargılayamaz) bitmiş sayılmaz; bir daha
// görülmezse kararlılık süresi kadar tutulur.
func (t *term) failingTargets(evs []pc.Event, now time.Time) []string {
	if t.failing == nil {
		t.failing = map[string]failing{}
	}
	for _, e := range evs {
		if e.Measure != pc.MDepErr {
			continue
		}
		k := e.Entity + "|" + e.TargetRaw
		if e.State == pc.StClean || e.State == pc.StClosed && e.EndReason != pc.ReasonBlind {
			delete(t.failing, k)
			continue
		}
		t.failing[k] = failing{cmp.Or(e.Target, t.failing[k].target), now.UnixNano()}
	}
	var out []string
	for k, f := range t.failing {
		if now.UnixNano()-f.at > int64(detect.SettledHours*time.Hour) {
			delete(t.failing, k)
		} else if f.target != "" {
			out = append(out, f.target)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

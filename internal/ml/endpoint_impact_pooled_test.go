package ml

// endpoint_impact_pooled_test.go — v0.10.2577: uç nokta yanıt süresi
// (endpoint_impact, medyan / en yavaş %10) servis yanıt süresinin v0.10.2564
// HAVUZ kuralına geçti (svc_response_time_pooled_test.go'nun aynası).
// SÖZLEŞME:
//   - ateşleme = 3/5 dakika ihlali (en yeni de) VE aynı 5 dakikanın havuz
//     yüzdeliği eşiğin üstünde; havuz alınamazsa ateşleme yok;
//   - uzatma = aynı koşul; tek yüksek dakika ya da yük kapısı altı yüksek
//     dakika açık koşuyu tutmaz;
//   - gözlenen (manşet "şimdi", Problem Value) = havuz; latest / peak /
//     calls5m kanıtta; açıklamada yük işareti → D6 öncelik ve taban;
//   - hata oranı ölçüsü eski kuralda (tek ihlalle uzar).

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// epLatestPool — eski testlerin uyarlaması: havuz = en yeni ölçülen tek
// dakika (havuz koşulu eski beklentileri değiştirmesin).
func epLatestPool(s [3][]impactSample) (out [2]impactPool) {
	for k := range out {
		xs := s[k+1]
		for i := len(xs) - 1; i >= 0; i-- {
			if xs[i].OK {
				out[k] = impactPool{Value: xs[i].Value, Calls: xs[i].Load * 5, OK: true}
				break
			}
		}
	}
	return out
}

func epDecideT(s [3][]impactSample, b epBase, minSamples int, open bool) epVerdict {
	return epDecide(s, epLatestPool(s), b, minSamples, open)
}

var epPoolKey = epKey{"checkout", "POST /pay"}

// epMin1 — bir dakika: istek sayısı ve medyan (ms); load 0 = ölçülmedi.
type epMin1 struct{ load, p50 float64 }

// epPoolWin — pencere (aile 0): dakika başına (yük, medyan), hata oranı
// %0,1; p90 = medyan × 2. poolOK=false: havuz sorgusu alınamadı.
func epPoolWin(end int64, mins [5]epMin1, poolP50 float64, poolOK bool) epWindow {
	w := epWindow{end: end, min: map[int64]map[epKey]epPick{}, pool: map[int]map[epKey][2]float64{}}
	for i, m := range mins {
		if m.load == 0 {
			continue
		}
		at := end - int64(impactWindow-i)*impactStepSec
		w.min[at] = map[epKey]epPick{epPoolKey: {count: m.load, err: m.load * 0.001, q: [2]float64{m.p50, m.p50 * 2}, errOK: true, rtOK: true}}
	}
	if poolOK {
		w.pool[0] = map[epKey][2]float64{epPoolKey: {poolP50, poolP50 * 2}}
	}
	return w
}

var epPoolEnd = time.Date(2026, 12, 5, 9, 55, 0, 0, time.UTC)

// epPoolBase — taban: dakikada 60 istek, hata %0,2, medyan 100 ms (eşik 200),
// p90 tabanı yok (yalnız medyan yargılanır).
func epPoolBase() epBase { return epBaseOK(1, 0.002, 100, 0) }

func epPoolDecide(w epWindow, open bool) (epVerdict, [3][]impactSample, [2]impactPool) {
	s, fam := epSamples(w, epPoolKey)
	pool := epPoolOf(w, epPoolKey, fam)
	return epDecide(s, pool, epPoolBase(), 20, open), s, pool
}

func TestEndpointRTPooledRule(t *testing.T) {
	slow := func(p50s [5]float64) (out [5]epMin1) {
		for i, v := range p50s {
			out[i] = epMin1{60, v}
		}
		return out
	}
	cases := []struct {
		name       string
		mins       [5]epMin1
		pool       float64
		poolOK     bool
		open       bool
		fire, emit bool
	}{
		{"tek yüksek dakika (kıpırtı) → açmaz", slow([5]float64{120, 120, 120, 120, 900}), 250, true, false, false, false},
		{"açık koşu: tek yüksek dakika → uzamaz", slow([5]float64{120, 120, 120, 120, 900}), 250, true, true, false, false},
		{"3/5 + havuz eşiğin üstünde → açar", slow([5]float64{120, 120, 400, 400, 400}), 300, true, false, true, true},
		{"3/5 ama havuz eşiğin altında → açmaz", slow([5]float64{120, 120, 400, 400, 400}), 180, true, false, false, false},
		{"açık koşu: 3/5 ama havuz altında → uzamaz", slow([5]float64{120, 120, 400, 400, 400}), 180, true, true, false, false},
		{"açık koşu: 3/5 + havuz üstünde, en yeni temiz → uzar (ateşlemez)", slow([5]float64{120, 400, 400, 400, 120}), 260, true, true, false, true},
		{"havuz alınamadı → açmaz", slow([5]float64{120, 120, 400, 400, 400}), 0, false, false, false, false},
		{"açık koşu: havuz alınamadı → uzamaz", slow([5]float64{120, 120, 400, 400, 400}), 0, false, true, false, false},
		{"açık koşu: 2 ihlal + yük kapısı altı yüksek dakika → uzamaz",
			[5]epMin1{{60, 120}, {60, 400}, {60, 400}, {5, 900}, {60, 120}}, 250, true, true, false, false},
	}
	for _, c := range cases {
		v, _, pool := epPoolDecide(epPoolWin(epPoolEnd.Unix(), c.mins, c.pool, c.poolOK), c.open)
		if v.Fire != c.fire || v.Emit != c.emit {
			t.Errorf("%s: fire=%v emit=%v M1=%+v pool=%+v", c.name, v.Fire, v.Emit, v.M[1], pool[0])
		}
		if v.Emit && (v.Lead != 1 || v.M[1].Observed != pool[0].Value) {
			t.Errorf("%s: gözlenen havuz değeri olmalı: lead=%d %v != %v", c.name, v.Lead, v.M[1].Observed, pool[0].Value)
		}
	}
}

// Hata oranı ölçüsü havuz kuralına girmez: açık koşu tek ihlalle uzar (değişmedi).
func TestEndpointErrRateKeepsOldExtend(t *testing.T) {
	s := [3][]impactSample{
		{impS(0.002, 60), impS(0.002, 60), impS(0.002, 60), impS(0.002, 60), impS(0.2, 60)},
		repeatS(impS(120, 60)), repeatS(impGap),
	}
	v := epDecide(s, [2]impactPool{}, epPoolBase(), 20, true)
	if v.Fire || !v.Emit || v.Lead != 0 {
		t.Fatalf("hata oranı eski uzatmayla uzamalı: %+v", v)
	}
}

// Havuz: en yeni ölçülen dakikanın ailesi; çağrı = o ailenin dakikalık sayımları.
func TestEndpointPoolOf(t *testing.T) {
	w := epPoolWin(epPoolEnd.Unix(), [5]epMin1{{60, 120}, {0, 0}, {40, 400}, {40, 400}, {50, 400}}, 300, true)
	// ikinci ailenin dakikası havuz sayımına girmez
	w.min[epPoolEnd.Unix()-5*impactStepSec][epPoolKey] = epPick{count: 999, fam: 1, rtOK: true}
	s, fam := epSamples(w, epPoolKey)
	if fam != 0 || !s[1][4].OK {
		t.Fatalf("ön koşul: fam=%d", fam)
	}
	p := epPoolOf(w, epPoolKey, fam)
	if !p[0].OK || p[0].Value != 300 || p[1].Value != 600 || p[0].Calls != 130 {
		t.Fatalf("havuz: %+v", p)
	}
	if q := epPoolOf(w, epPoolKey, 1); q[0].OK {
		t.Fatal("havuz satırı olmayan aile → OK=false")
	}
	if q := epPoolOf(w, epPoolKey, -1); q[0].OK {
		t.Fatal("ölçülen dakika yok → OK=false")
	}
}

// epPoolEvent — havuz penceresinden canlı uç nokta yanıt süresi olayı.
func epPoolEvent(t *testing.T, load, latest, pool float64) chstore.MLEvent {
	t.Helper()
	mins := [5]epMin1{{load, 120}, {load, 120}, {load, latest}, {load, latest}, {load, latest}}
	v, s, p := epPoolDecide(epPoolWin(epPoolEnd.Unix(), mins, pool, true), false)
	if !v.Fire || v.Lead != 1 {
		t.Fatalf("ön koşul: %+v", v)
	}
	return epEvent(epPoolKey, s, p, v, epPoolBase(), epPoolEnd, 0, chstore.DefaultMLConfig(), "weekday")
}

// Olay alanları ve Problem girdisi: Observed = havuz; latest / peak / calls5m
// kanıtta; açıklamada yük işareti (manşette değil).
func TestEndpointRTPooledEventAndProblem(t *testing.T) {
	ev := epPoolEvent(t, 60, 400, 300)
	if ev.Observed != 300 || ev.Baseline != 100 {
		t.Fatalf("Observed havuz olmalı: %v / %v", ev.Observed, ev.Baseline)
	}
	var m struct {
		Pooled  bool    `json:"pooled"`
		Latest  float64 `json:"latest"`
		Peak    float64 `json:"peak"`
		Calls5m float64 `json:"calls5m"`
	}
	if err := json.Unmarshal([]byte(ev.Evidence), &m); err != nil {
		t.Fatal(err)
	}
	if !m.Pooled || m.Latest != 400 || m.Peak != 400 || m.Calls5m != 300 {
		t.Fatalf("kanıt: %s", ev.Evidence)
	}
	ins := svcProblemInputs([]chstore.MLEvent{ev}, map[string]SvcShadow{ev.ID: {WouldOpen: true}})
	if len(ins) != 1 || ins[0].Value != 300 || ins[0].Metric != "p50_ms" {
		t.Fatalf("girdi: %+v", ins)
	}
	if n, ok := chstore.ParseMLRTLoad(ins[0].Desc); !ok || n != 300 {
		t.Fatalf("yük işareti: %q", ins[0].Desc)
	}
	p := newSvcProblem(ins[0])
	h, ok := chstore.MLPromotedHeadline(p)
	if !ok || h != epSentence(ev) || strings.Contains(h, "istek.") {
		t.Fatalf("manşet: %q", h)
	}
	// hata oranı uç nokta olayında yük işareti yok
	er := epEvFor(t, "checkout", "POST /pay", epBaseOK(2, 0.002, 0, 0), epSamples3(impS(0.14, 120), impGap, impGap))
	if tail := rtLoadTail(er); tail != "" {
		t.Fatalf("hata oranı: %q", tail)
	}
}

// Öncelik: servis satırıyla aynı D6 kuralı (chstore ml_latency_priority.go).
func TestEndpointRTPooledPriority(t *testing.T) {
	problem := func(ev chstore.MLEvent) chstore.Problem {
		ins := svcProblemInputs([]chstore.MLEvent{ev}, map[string]SvcShadow{ev.ID: {WouldOpen: true}})
		if len(ins) != 1 {
			t.Fatalf("girdi: %+v", ins)
		}
		return newSvcProblem(ins[0])
	}
	cases := []struct {
		name               string
		load, latest, pool float64
		calls              float64 // >0: kanıttaki calls5m bununla değişir
		want               string
	}{
		{"4,5 kat, +350 ms, 300 çağrı → P1", 60, 500, 450, 0, "P1"},
		{"3 kat ama +200 ms → P2", 60, 400, 300, 0, "P2"},
		{"2,1 kat ama +110 ms → P2", 60, 400, 210, 0, "P2"},
		{"4,5 kat, +350 ms ama 25 çağrı / 5 dk → P2", 60, 500, 450, 25, "P2"},
	}
	for _, c := range cases {
		ev := epPoolEvent(t, c.load, c.latest, c.pool)
		if c.calls > 0 {
			ev.Evidence = mergeEvidence(ev.Evidence, map[string]any{"calls5m": c.calls})
		}
		p := problem(ev)
		if got := freshPriority(p); got != c.want {
			t.Errorf("%s: öncelik %s (%v / %v, %q)", c.name, got, p.Value, p.Threshold, p.Description)
		}
	}
	// bayat-critical (4 sa) terfi ettirmez
	p := problem(epPoolEvent(t, 60, 400, 300))
	p.StartedAt = time.Now().Add(-5 * time.Hour).UnixNano()
	if got := chstore.EnrichProblemsWithPriority([]chstore.Problem{p})[0].Priority; got != "P2" {
		t.Fatalf("bayat-critical: %s", got)
	}
}

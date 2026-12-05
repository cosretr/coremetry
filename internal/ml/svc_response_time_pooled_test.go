package ml

// svc_response_time_pooled_test.go — v0.10.2564 (operatör fotoğrafları: açık
// P1 "normalde 61 ms, şimdi 56 ms"; 15–22 istek/dk servislerde P1; değer
// çoğunlukla normalken 4–6 sa açık Problem).
// SÖZLEŞME:
//   - ateşleme = 3/5 dakika ihlali (en yeni de) VE aynı 5 dakikanın HAVUZ
//     yüzdeliği (bucket vektörleri toplanır) eşiğin üstünde;
//   - uzatma = aynı koşul (≥ 3/5 VE havuz); tek yüksek dakika koşuyu tutmaz;
//     yük kapısına takılan yüksek dakika ihlal sayılmaz, kapanışı bekletmez;
//   - gözlenen (manşetin "şimdi"si, Problem Value) = havuz değeri; tek dakika
//     değerleri kanıtta (latest, peak), havuzdaki istek calls5m;
//   - olay yazılırken gözlenen hiçbir zaman eşiğin (dolayısıyla tabanın)
//     altında değildir: "normalde 61, şimdi 56" açık Problem'de imkânsız.

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// latestPool — eski testlerin uyarlaması: havuz = en yeni ölçülen tek dakika
// (havuz koşulu eski beklentileri değiştirmesin; havuzun kendi davranışı bu
// dosyadaki testlerde).
func latestPool(s [2][]impactSample) (out [2]impactPool) {
	for k := range s {
		for i := len(s[k]) - 1; i >= 0; i-- {
			if s[k][i].OK {
				out[k] = impactPool{Value: s[k][i].Value, Calls: s[k][i].Load * 5, OK: true}
				break
			}
		}
	}
	return out
}

func rtDecideT(s [2][]impactSample, b rtBase, minSamples int, open bool) rtVerdict {
	return rtDecide(s, latestPool(s), b, minSamples, open)
}

func rtEventT(svc string, s [2][]impactSample, v rtVerdict, end time.Time, openStart int64, cfg chstore.MLConfig, class string) chstore.MLEvent {
	return rtEvent(svc, s, latestPool(s), v, end, openStart, cfg, class)
}

// ms sınırlı bucket'lar: hızlı istek (50,100], yavaş istek (250,500].
var poolLes = []float64{50, 100, 250, 500, 1000, math.Inf(1)}

// poolMinute — fast hızlı + slow yavaş istekli dakikanın kümülatif vektörü.
func poolMinute(fast, slow float64) []histBucket {
	out := make([]histBucket, len(poolLes))
	for i, le := range poolLes {
		n := 0.0
		if le >= 100 {
			n += fast
		}
		if le >= 500 {
			n += slow
		}
		out[i] = histBucket{le: le, n: n}
	}
	return out
}

// poolWindow — dakika başına (hızlı, yavaş) → pencere (aile 0).
func poolWindow(end int64, mins [5][2]float64) rtWindow {
	w := rtWindow{end: end, min: map[int64]map[string]rtPick{}, blindFrom: -1}
	for i, m := range mins {
		at := end - int64(impactWindow-i)*impactStepSec
		if m[0]+m[1] == 0 {
			continue // ölçülmedi
		}
		b := poolMinute(m[0], m[1])
		var p rtPoint
		for k, rm := range rtMeasures {
			p.Q[k], _ = histQuantile(rm.q, b)
		}
		p.Load, p.B = m[0]+m[1], b
		w.min[at] = map[string]rtPick{"svc": {rtPoint: p}}
	}
	return w
}

func TestHistSum(t *testing.T) {
	inf := math.Inf(1)
	a := []histBucket{{100, 10}, {500, 15}, {inf, 15}}
	b := []histBucket{{50, 1}, {100, 4}, {inf, 6}}
	got := histSum([][]histBucket{a, b})
	want := []histBucket{{50, 1}, {100, 14}, {500, 19}, {inf, 21}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

// Az trafik: üç dakikanın tek başına medyanı yavaş bucket'ta (15 istekten
// 8'i yavaş), ama 5 dakikanın havuzunda isteklerin %32'si yavaş → havuz
// medyanı hızlı bucket'ta, eşiğin altında: açılmaz, açık koşu uzamaz.
func TestRTPooledLowTraffic(t *testing.T) {
	const base = 61.0
	b := rtBaseOf(repeat(base, 30), repeat(90, 30))
	end := time.Date(2026, 12, 5, 9, 55, 0, 0, time.UTC).Unix()
	cases := []struct {
		name       string
		mins       [5][2]float64
		open       bool
		fire, emit bool
		poolLow    bool // havuz eşiğin altında
	}{
		{"az trafik: 3/5 tek dakika ihlali, havuz normal → açmaz", [5][2]float64{{15, 0}, {15, 0}, {7, 8}, {7, 8}, {7, 8}}, false, false, false, true},
		{"az trafik, açık koşu: aynı pencere → uzamaz", [5][2]float64{{15, 0}, {15, 0}, {7, 8}, {7, 8}, {7, 8}}, true, false, false, true},
		{"gerçek yavaşlama: havuz da yavaş → açar", [5][2]float64{{15, 0}, {15, 0}, {2, 13}, {2, 13}, {2, 13}}, false, true, true, false},
		{"açık koşu: 3/5 + havuz yavaş, en yeni temiz → uzar (ateşlemez)", [5][2]float64{{15, 0}, {2, 13}, {2, 13}, {2, 13}, {15, 0}}, true, false, true, false},
		{"açık koşu: tek yüksek dakika → uzamaz", [5][2]float64{{15, 0}, {15, 0}, {15, 0}, {15, 0}, {2, 13}}, true, false, false, true},
		{"açık koşu: 2 ihlal + yük kapısı altı yüksek dakika → uzamaz", [5][2]float64{{15, 0}, {2, 13}, {2, 13}, {1, 5}, {15, 0}}, true, false, false, true},
	}
	for _, c := range cases {
		w := poolWindow(end, c.mins)
		s, _ := rtSamples(w, "svc")
		pool := rtPoolOf(w, "svc")
		v := rtDecide(s, pool, b, 20, c.open)
		if v.Fire != c.fire || v.Emit != c.emit {
			t.Errorf("%s: fire=%v emit=%v M0=%+v pool=%+v", c.name, v.Fire, v.Emit, v.M[0], pool[0])
		}
		if low := pool[0].Value < v.M[0].Threshold; low != c.poolLow {
			t.Errorf("%s: havuz %v eşik %v", c.name, pool[0].Value, v.M[0].Threshold)
		}
		if v.Emit && v.M[v.Lead].Observed != pool[v.Lead].Value {
			t.Errorf("%s: gözlenen havuz değeri olmalı: %v != %v", c.name, v.M[v.Lead].Observed, pool[v.Lead].Value)
		}
	}
}

// Olay alanları: Observed = havuz; latest / peak / calls5m kanıtta.
func TestRTPooledEventFields(t *testing.T) {
	cfg := chstore.DefaultMLConfig()
	endT := time.Date(2026, 12, 5, 9, 55, 0, 0, time.UTC)
	w := poolWindow(endT.Unix(), [5][2]float64{{15, 0}, {15, 0}, {2, 13}, {2, 13}, {0, 15}})
	s, _ := rtSamples(w, "svc")
	pool := rtPoolOf(w, "svc")
	b := rtBaseOf(repeat(61, 30), repeat(90, 30))
	v := rtDecide(s, pool, b, 20, false)
	if !v.Fire || v.Lead != 0 {
		t.Fatalf("ön koşul: %+v", v)
	}
	ev := rtEvent("svc", s, pool, v, endT, 0, cfg, "weekday")
	if ev.Observed != pool[0].Value || ev.Observed == s[0][4].Value {
		t.Fatalf("Observed havuz olmalı: %v (havuz %v, son dakika %v)", ev.Observed, pool[0].Value, s[0][4].Value)
	}
	var m struct {
		Pooled  bool    `json:"pooled"`
		Latest  float64 `json:"latest"`
		Peak    float64 `json:"peak"`
		Calls5m float64 `json:"calls5m"`
		Median  struct {
			Hold   bool
			Latest float64
		} `json:"median"`
	}
	if err := json.Unmarshal([]byte(ev.Evidence), &m); err != nil {
		t.Fatal(err)
	}
	if !m.Pooled || m.Latest != s[0][4].Value || m.Peak != s[0][4].Value || m.Calls5m != 75 || !m.Median.Hold || m.Median.Latest != s[0][4].Value {
		t.Fatalf("kanıt: %s", ev.Evidence)
	}
}

// "normalde 61 ms, şimdi 56 ms" açık Problem'de imkânsız: olay yazılan her
// pencerede olayın gözleneni eşiğin (≥ taban × 1,5) üstünde. Bütün 0..3
// yavaş/hızlı karışımları, açık ve kapalı koşu.
func TestRTPooledNeverBelowNormalWhileEmitting(t *testing.T) {
	b := rtBaseOf(repeat(61, 30), repeat(90, 30))
	end := time.Date(2026, 12, 5, 9, 55, 0, 0, time.UTC).Unix()
	mixes := [][2]float64{{15, 0}, {7, 8}, {2, 13}, {1, 5}, {0, 0}, {40, 3}}
	n := 0
	var rec func(i int, mins [5][2]float64)
	rec = func(i int, mins [5][2]float64) {
		if i == 5 {
			w := poolWindow(end, mins)
			s, _ := rtSamples(w, "svc")
			pool := rtPoolOf(w, "svc")
			for _, open := range []bool{false, true} {
				v := rtDecide(s, pool, b, 20, open)
				if !v.Emit {
					continue
				}
				n++
				lv := v.M[v.Lead]
				if lv.Observed < lv.Threshold || lv.Observed <= b.Median[v.Lead] {
					t.Fatalf("%v open=%v: gözlenen %v eşik %v taban %v", mins, open, lv.Observed, lv.Threshold, b.Median[v.Lead])
				}
				h := chstore.MLResponseTimeSentence("svc", rtMeasures[v.Lead].key, lv.Observed, b.Median[v.Lead])
				if lv.Observed < b.Median[v.Lead] {
					t.Fatalf("manşet: %s", h)
				}
			}
			return
		}
		for _, m := range mixes {
			mins[i] = m
			rec(i+1, mins)
		}
	}
	rec(0, [5][2]float64{})
	if n == 0 {
		t.Fatal("hiç olay yazılmadı: test bir şey sınamıyor")
	}
}

// Havuz kuralı yalnız yanıt süresinde: hata oranı / lag / uç nokta eski
// uzatmayı korur (impactEmit tek yüksek dakikayla uzatır).
func TestImpactEmitPooledOnlyWhereSet(t *testing.T) {
	samples := []impactSample{rtS(10, 100), rtS(10, 100), rtS(10, 100), rtS(10, 100), rtS(500, 100)}
	plain := impactDecide(impactResponseMedian, samples, 10)
	if !impactEmit(plain, true) {
		t.Fatal("havuzsuz kural: tek ihlalle açık koşu uzar (değişmedi)")
	}
	pooled := impactDecidePooled(impactResponseMedian, samples, 10, impactPool{Value: 500, OK: true})
	if impactEmit(pooled, true) {
		t.Fatal("havuz kuralı: tek ihlal uzatmaz")
	}
	if p := impactDecidePooled(impactResponseMedian, samples, 10, impactPool{}); p.Fire || p.Hold {
		t.Fatal("havuz hesaplanamadı → ateşleme / uzatma yok")
	}
}

// rtLiveEvent — havuz penceresinden canlı yanıt süresi olayı (base p50 61, p90 90).
func rtLiveEvent(t *testing.T, mins [5][2]float64, open bool) chstore.MLEvent {
	t.Helper()
	endT := time.Date(2026, 12, 5, 9, 55, 0, 0, time.UTC)
	w := poolWindow(endT.Unix(), mins)
	s, _ := rtSamples(w, "svc")
	pool := rtPoolOf(w, "svc")
	v := rtDecide(s, pool, rtBaseOf(repeat(61, 30), repeat(90, 30)), 20, open)
	if !v.Emit {
		t.Fatalf("ön koşul: olay yok %+v", v)
	}
	return rtEvent("svc", s, pool, v, endT, 0, chstore.DefaultMLConfig(), "weekday")
}

// Problem girdisi: manşet havuz değeri, yük işareti açıklamada (manşette
// değil), öncelik / D6 onu okur.
func TestRTProblemInputLoadMarker(t *testing.T) {
	ev := rtLiveEvent(t, [5][2]float64{{15, 0}, {15, 0}, {2, 13}, {2, 13}, {0, 15}}, false)
	ins := svcProblemInputs([]chstore.MLEvent{ev}, map[string]SvcShadow{ev.ID: {WouldOpen: true}})
	if len(ins) != 1 {
		t.Fatalf("girdi: %+v", ins)
	}
	in := ins[0]
	if in.Value != ev.Observed || in.Metric != "p90_ms" && in.Metric != "p50_ms" {
		t.Fatalf("değer: %+v", in)
	}
	if n, ok := chstore.ParseMLRTLoad(in.Desc); !ok || n != 75 {
		t.Fatalf("yük işareti: %q", in.Desc)
	}
	p := newSvcProblem(in)
	h, ok := chstore.MLPromotedHeadline(p)
	if !ok || h != svcEventSentence(ev) {
		t.Fatalf("manşet: %q", h)
	}
	// 75 çağrı, oran büyük ama fark < 300 ms → P2 (eskiden doğuştan P1)
	if got := freshPriority(p); got != "P2" {
		t.Fatalf("öncelik %s (%v / %v)", got, p.Value, p.Threshold)
	}
}

// Satırın gecikme ölçüsü (p90) tik lideri (p50) ile ayrışınca: p90 hâlâ
// tutuyorsa değer / ölçü / manşet p90'da kalır; tutmuyorsa üçü birlikte p50'ye
// geçer — manşetin ölçüsü ile değerin ölçüsü hiç ayrışmaz.
func TestSvcAlignLatencyMeasure(t *testing.T) {
	row := newSvcProblem(svcProblemIn{Service: "svc", Metric: "p90_ms", Value: 900, Threshold: 90, Desc: "eski", StartedAt: gBase.UnixNano()})
	in := svcProblemIn{Service: "svc", Metric: "p50_ms", Value: 300, Threshold: 61, Desc: "medyan",
		RTAlt: map[string]svcRTAlt{"p90_ms": {Value: 400, Threshold: 90, Desc: "en yavaş"}}}
	got := svcAlignLatencyMeasure(row, in)
	if got.Metric != "p90_ms" || got.Value != 400 || got.Desc != "en yavaş" || got.measureSwitch {
		t.Fatalf("tutan ölçü: %+v", got)
	}
	in.RTAlt = nil
	got = svcAlignLatencyMeasure(row, in)
	if got.Metric != "p50_ms" || !got.measureSwitch {
		t.Fatalf("tutmayan ölçü: %+v", got)
	}
	p := planMLProblems(nil, []svcProblemIn{in}, []chstore.Problem{row}, true, descStub)
	if len(p.Refresh) != 1 || p.Refresh[0].Metric != "p50_ms" || p.Refresh[0].Value != 300 || p.Refresh[0].Description != "medyan" {
		t.Fatalf("plan: %+v", p.Refresh)
	}
	// hata oranı satırı: dokunulmaz
	er := row
	er.Metric = "error_rate"
	if g := svcAlignLatencyMeasure(er, in); g.measureSwitch || g.Metric != "p50_ms" {
		t.Fatalf("hata satırı: %+v", g)
	}
}

// B6 — "normalde 100 ms" kesin değeri: istekler en alt bucket'a [0, le0]
// düştüğünde histogram yüzdeliği bucket içi doğrusal kabulle le0 × q verir;
// le0 = 200 ms iken GERÇEK süre ne olursa olsun medyan tam 100 ms.
func TestHistQuantileLowestBucketQuantisation(t *testing.T) {
	bs := []histBucket{{200, 50}, {500, 50}, {math.Inf(1), 50}}
	if v, ok := histQuantile(0.5, bs); !ok || v != 100 {
		t.Fatalf("medyan %v", v)
	}
	if v, _ := histQuantile(0.9, bs); v != 180 {
		t.Fatalf("p90 %v", v)
	}
}

// Kart grafiği dedektörün kendi serisini çizer: kanıttaki aile + etiket, olayın
// ölçüsü, 1 dk pencere, ms (kaydın ifadesiyle aynı).
func TestSvcRTSourceQuery(t *testing.T) {
	sq, ok := SvcRTSourceQuery("http", "service_name", "svc", svcMeasureP50)
	if !ok || sq.Unit != "ms" || !strings.Contains(sq.Expr, "histogram_quantile(0.5,") || !strings.Contains(sq.Expr, "[60s]") ||
		!strings.Contains(sq.Expr, `service_name="svc"`) || !strings.HasSuffix(sq.Expr, "* 1000") {
		t.Fatalf("http medyan: %+v", sq)
	}
	if sq, ok := SvcRTSourceQuery("grpc_legacy", "service_name", "svc", svcMeasureP90); !ok || !strings.Contains(sq.Expr, "histogram_quantile(0.9,") || !strings.HasSuffix(sq.Expr, "* 1") {
		t.Fatalf("grpc p90: %+v", sq)
	}
	if _, ok := SvcRTSourceQuery("", "service_name", "svc", svcMeasureP50); ok {
		t.Fatal("aile yok → düşer")
	}
	if _, ok := SvcRTSourceQuery("http", "", "svc", svcMeasureP50); ok {
		t.Fatal("etiket yok → düşer")
	}
}

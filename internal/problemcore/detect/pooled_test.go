package detect

// ml/svc_response_time_pooled_test.go'dan kopya: yanıt süresinin havuz kuralı.
// Histogram yardımcıları ml/svc_response_time.go'daki işlevlerin test kopyasıdır.

import (
	"math"
	"sort"
	"testing"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

type bucket struct{ le, n float64 }

func quantile(q float64, bs []bucket) (float64, bool) {
	n := len(bs)
	if n < 2 || !(bs[n-1].n > 0) {
		return 0, false
	}
	rank := q * bs[n-1].n
	b := sort.Search(n-1, func(i int) bool { return bs[i].n >= rank })
	if b == n-1 {
		return bs[n-2].le, true
	}
	lo, prev := 0.0, 0.0
	if b > 0 {
		lo, prev = bs[b-1].le, bs[b-1].n
	}
	if bs[b].n <= prev {
		return bs[b].le, true
	}
	return lo + (bs[b].le-lo)*(rank-prev)/(bs[b].n-prev), true
}

var poolLes = []float64{50, 100, 250, 500, 1000, math.Inf(1)}

// poolMinute — fast hızlı (50,100] + slow yavaş (250,500] istek.
func poolMinute(fast, slow float64) []bucket {
	out := make([]bucket, len(poolLes))
	for i, le := range poolLes {
		out[i].le = le
		if le >= 100 {
			out[i].n += fast
		}
		if le >= 500 {
			out[i].n += slow
		}
	}
	return out
}

// rtWindow — dakika başına (hızlı, yavaş) → q yüzdeliğinin örnekleri ve havuzu.
func rtWindow(q float64, mix [5][2]float64) ([]Sample, Pool) {
	s := make([]Sample, len(mix))
	var fast, slow float64
	for i, m := range mix {
		if m[0]+m[1] == 0 {
			continue // ölçülmedi
		}
		fast, slow = fast+m[0], slow+m[1]
		s[i].Value, s[i].OK = quantile(q, poolMinute(m[0], m[1]))
		s[i].Load = m[0] + m[1]
	}
	var p Pool
	p.Value, p.OK = quantile(q, poolMinute(fast, slow))
	p.Calls = fast + slow
	return s, p
}

func TestPooledLowTraffic(t *testing.T) {
	const base = 61.0
	for _, c := range []struct {
		name       string
		mix        [5][2]float64
		open       bool
		fire, emit bool
		poolLow    bool
	}{
		{"az trafik: 3/5 tek dakika ihlali, havuz normal → açmaz", [5][2]float64{{15, 0}, {15, 0}, {7, 8}, {7, 8}, {7, 8}}, false, false, false, true},
		{"az trafik, açık koşu: aynı pencere → uzamaz", [5][2]float64{{15, 0}, {15, 0}, {7, 8}, {7, 8}, {7, 8}}, true, false, false, true},
		{"gerçek yavaşlama: havuz da yavaş → açar", [5][2]float64{{15, 0}, {15, 0}, {2, 13}, {2, 13}, {2, 13}}, false, true, true, false},
		{"açık koşu: 3/5 + havuz yavaş, en yeni temiz → uzar (ateşlemez)", [5][2]float64{{15, 0}, {2, 13}, {2, 13}, {2, 13}, {15, 0}}, true, false, true, false},
		{"açık koşu: tek yüksek dakika → uzamaz", [5][2]float64{{15, 0}, {15, 0}, {15, 0}, {15, 0}, {2, 13}}, true, false, false, true},
		{"açık koşu: 2 ihlal + yük kapısı altı yüksek dakika → uzamaz", [5][2]float64{{15, 0}, {2, 13}, {2, 13}, {1, 5}, {15, 0}}, true, false, false, true},
	} {
		s, pool := rtWindow(0.5, c.mix)
		v := Decide(problemcore.MMedian, s, base, pool)
		if v.Fire != c.fire || Emit(v, c.open) != c.emit {
			t.Errorf("%s: fire=%v emit=%v %+v havuz=%+v", c.name, v.Fire, Emit(v, c.open), v, pool)
		}
		if low := pool.Value < v.Threshold; low != c.poolLow {
			t.Errorf("%s: havuz %v eşik %v", c.name, pool.Value, v.Threshold)
		}
		if v.Observed != pool.Value {
			t.Errorf("%s: gözlenen havuz değeri olmalı: %v != %v", c.name, v.Observed, pool.Value)
		}
	}
}

func TestPooledObservedAndPeak(t *testing.T) {
	s, pool := rtWindow(0.5, [5][2]float64{{15, 0}, {15, 0}, {2, 13}, {2, 13}, {0, 15}})
	v := Decide(problemcore.MMedian, s, 61, pool)
	if !v.Fire || !v.Hold || v.Observed != pool.Value || v.Observed == s[4].Value || v.Peak != s[4].Value || pool.Calls != 75 {
		t.Fatalf("%+v havuz %+v", v, pool)
	}
}

// "normalde 61 ms, şimdi 56 ms" açık Problemde imkânsız: olay yazılan her
// pencerede gözlenen, eşiğin ve tabanın üstünde.
func TestPooledNeverBelowNormalWhileEmitting(t *testing.T) {
	mixes := [][2]float64{{15, 0}, {7, 8}, {2, 13}, {1, 5}, {0, 0}, {40, 3}}
	n := 0
	var mix [5][2]float64
	var rec func(i int)
	rec = func(i int) {
		if i < len(mix) {
			for _, m := range mixes {
				mix[i] = m
				rec(i + 1)
			}
			return
		}
		for _, m := range []struct {
			measure string
			q, base float64
		}{{problemcore.MMedian, 0.5, 61}, {problemcore.MP90, 0.9, 90}} {
			s, pool := rtWindow(m.q, mix)
			v := Decide(m.measure, s, m.base, pool)
			if !Emit(v, true) {
				continue
			}
			n++
			if v.Observed < v.Threshold || v.Observed <= m.base {
				t.Fatalf("%s %v: gözlenen %v eşik %v taban %v", m.measure, mix, v.Observed, v.Threshold, m.base)
			}
		}
	}
	rec(0)
	if n == 0 {
		t.Fatal("hiç olay yazılmadı: test bir şey sınamıyor")
	}
}

// Havuzla uzatma yalnız yanıt süresinde: hata oranı ve lag tek yüksek dakikayla uzar.
func TestEmitPooledOnlyWhereSet(t *testing.T) {
	for _, c := range []struct {
		measure string
		samples []Sample
		base    float64
	}{
		{problemcore.MErr, mins(100, 0, 0, 0, 0, 0.5), 0},
		{problemcore.MLag, mins(0, 0, 0, 0, 0, 5000), 0},
	} {
		v := Decide(c.measure, c.samples, c.base, poolOf(c.samples, c.base))
		if v.Fire || !Emit(v, true) || Emit(v, false) {
			t.Errorf("%s: tek ihlalle açık koşu uzar: %+v", c.measure, v)
		}
	}
	samples := mins(100, 10, 10, 10, 10, 500)
	if v := Decide(problemcore.MMedian, samples, 10, Pool{Value: 500, OK: true}); Emit(v, true) {
		t.Error("havuz kuralı: tek ihlal uzatmaz")
	}
	slow := mins(100, 500, 500, 500, 500, 500)
	if v := Decide(problemcore.MMedian, slow, 10, Pool{}); v.Fire || v.Hold {
		t.Error("havuz hesaplanamadı → ateşleme / uzatma yok")
	}
}

package detect

import (
	"math"
	"testing"
)

func TestSettled(t *testing.T) {
	mk := func(f func(i int) float64) []float64 {
		v := make([]float64, SettledHours)
		for i := range v {
			v[i] = f(i)
		}
		return v
	}
	flat := func(int) float64 { return 400 }
	pick := func(cond func(i int) bool, a, b float64) func(int) float64 {
		return func(i int) float64 {
			if cond(i) {
				return a
			}
			return b
		}
	}
	for _, c := range []struct {
		name string
		v    []float64
		want bool
	}{
		{"düz", mk(flat), true},
		{"yüzde 20 oynama", mk(func(i int) float64 { return 400 * (0.8 + 0.4*float64(i%5)/4) }), true},
		{"yüzde 10 oynama", mk(func(i int) float64 { return 400 * (0.9 + 0.2*float64(i%5)/4) }), true},
		{"üç kısa sıçrama", mk(pick(func(i int) bool { return i == 5 || i == 30 || i == 50 }, 4000, 400)), true},
		{"dört sıçrama", mk(pick(func(i int) bool { return i%16 == 5 }, 4000, 400)), false},
		{"saat saat dalga", mk(pick(func(i int) bool { return i%2 == 0 }, 300, 900)), false},
		{"günde yüzde 10 kötüleşme", mk(func(i int) float64 { return 400 * (1 + 0.1*float64(i)/24) }), false},
		{"yavaş düzelme", mk(func(i int) float64 { return 400 * (1 - 0.1*float64(i)/24) }), false},
		{"son saatte sıçrama", mk(pick(func(i int) bool { return i == 71 }, 600, 400)), false},
		{"günde yüzde 6 kötüleşme", mk(func(i int) float64 { return 400 * (1 + 0.06*float64(i)/24) }), false},
		{"71 saat", mk(flat)[1:], false},
		{"sıfır", mk(func(int) float64 { return 0 }), false},
	} {
		if got := Settled(c.v); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestDailyWave(t *testing.T) {
	mk := func(f func(h int64) float64) map[int64]float64 {
		m := map[int64]float64{}
		for h := range int64(24) {
			m[h] = f(h)
		}
		return m
	}
	square := func(half int64) func(int64) float64 {
		return func(h int64) float64 { return []float64{300, 900}[h/half%2] }
	}
	for _, c := range []struct {
		name string
		m    map[int64]float64
		want bool
	}{
		{"yumuşak dalga", mk(func(h int64) float64 { return 400 * (1 + 0.4*math.Sin(float64(h)*math.Pi/12)) }), true},
		{"mesai saatleri", mk(func(h int64) float64 { return map[bool]float64{true: 900, false: 300}[h >= 8 && h < 18] }), true},
		{"saat başı inip çıkan", mk(square(1)), false},
		{"üç saatte bir inip çıkan", mk(square(3)), false},
	} {
		if got := DailyWave(c.m); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

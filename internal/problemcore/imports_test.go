package problemcore

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func imports(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("kaynak okunamadı: %v", err)
	}
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		a, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range a.Imports {
			out = append(out, strings.Trim(i.Path.Value, `"`))
		}
	}
	return out
}

// BenchmarkStep — 5.000 açık olay, 500 Problem. sürekli: bütün olaylar sürüyor;
// ilk: hepsi aynı tikte yeni; ortak: 2.500 çağıranlı tek hedef.
func BenchmarkStep(b *testing.B) {
	cfg := DefaultConfig()
	tp, evs := storm(500, 10)
	b.Run("surekli", func(b *testing.B) {
		st := NewState(cfg)
		m := 3
		Step(st, at(m), stamp(evs, m), tp, cfg)
		if len(st.Problems()) != 500 || len(st.Evs) != 5000 {
			b.Fatalf("%d Problem, %d olay", len(st.Problems()), len(st.Evs))
		}
		var worst time.Duration
		for b.Loop() {
			m++
			in := stamp(evs, m)
			t := time.Now()
			Step(st, at(m), in, tp, cfg)
			worst = max(worst, time.Since(t))
		}
		b.ReportMetric(float64(worst.Microseconds())/1000, "enkotu-ms")
	})
	b.Run("ilk", func(b *testing.B) {
		in := stamp(evs, 3)
		var worst time.Duration
		for b.Loop() {
			t := time.Now()
			Step(NewState(cfg), at(3), in, tp, cfg)
			worst = max(worst, time.Since(t))
		}
		b.ReportMetric(float64(worst.Microseconds())/1000, "enkotu-ms")
	})
	b.Run("ortak", func(b *testing.B) {
		tp, srcs := dbSlow(2500)
		var evs []Event
		for _, s := range srcs {
			s.ev.StartNs = ns(0)
			evs = append(evs, s.ev)
		}
		in := stamp(evs, 3)
		for b.Loop() {
			st := NewState(cfg)
			Step(st, at(3), in, tp, cfg)
			if len(st.Problems()) != 1 {
				b.Fatal(len(st.Problems()))
			}
		}
	})
}

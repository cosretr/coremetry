package detect

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

func TestLasting(t *testing.T) {
	// En eski → en yeni: x var, . yok, ? ölçülmedi.
	for _, c := range []struct {
		name, s          string
		fire, clear      bool
		since, cleanRuns int
	}{
		{"10 dakika", "xxxxxxxxxx", true, false, 9, 0},
		{"9 dakika", ".xxxxxxxxx", false, false, 8, 0},
		{"arada boşluk", "xxxxx??xxxxx", true, false, 11, 0},
		{"pencereden eski başlangıç", "xxxxxxxxxxxxxxxxxxxx", true, false, 19, 0},
		{"şimdi ölçülmedi", "xxxxxxxxxxxx?", false, false, 12, 0},
		{"9 temiz dakika", "x.........", false, false, 9, 9},
		{"ölçülmeyen temiz sayılmaz", "x.........??", false, false, 11, 9},
		{"10 temiz dakika", "x..........", false, true, 10, 10},
	} {
		v := Lasting(func(back int) FactState {
			i := len(c.s) - 1 - back
			switch {
			case i < 0 || c.s[i] == '?':
				return FactBlind
			case c.s[i] == 'x':
				return FactOn
			}
			return FactOff
		}, WorkloadDownRule)
		if v.Fire != c.fire || v.Clear != c.clear || v.Since != c.since || v.CleanRun != c.cleanRuns {
			t.Errorf("%s: %+v", c.name, v)
		}
	}
}

func TestCountAndLoop(t *testing.T) {
	hits := []Hit{{10, "a"}, {50, "a"}, {55, "b"}, {55, "b"}}
	if c := OOMRule.Count(hits, 60); c != (Counts{N: 3, Pods: 2, First: 50, Quiet: 5}) {
		t.Errorf("%+v", c)
	}
	if c := CrashRule.Count(hits, 90); c.N != 0 || !CrashRule.Clear(c.Quiet) || OOMRule.Clear(29) || !OOMRule.Clear(30) || CrashRule.Fire(2) || !CrashRule.Fire(3) {
		t.Errorf("%+v", c)
	}
	for _, c := range []struct {
		n, pods, total int
		want           bool
	}{{1, 1, 4, false}, {2, 2, 4, true}, {3, 1, 40, true}, {1, 1, 1, false}, {2, 1, 0, false}} {
		if OOMLoop(c.n, c.pods, c.total) != c.want {
			t.Errorf("%+v", c)
		}
	}
}

type nodeTopo struct{ problemcore.Topology }

func (nodeTopo) Parents(id string) []string {
	return map[string][]string{"svc:a": {"wl:a"}, "wl:a": {"node:1"}, "db:x": {"node:1"}}[id]
}

func TestBrokenOn(t *testing.T) {
	kind := func(id string) string {
		if id == "node:1" {
			return "node"
		}
		return "workload"
	}
	ev := func(entity, target string, opens bool) problemcore.Event {
		return problemcore.Event{Entity: entity, Target: target, Opens: opens, State: problemcore.StOpen}
	}
	recovering := ev("db:x", "", true)
	recovering.CleanRun = 1
	if got := BrokenOn([]problemcore.Event{ev("svc:a", "", true), ev("svc:a", "", true), ev("svc:b", "db:x", true)}, nodeTopo{}, kind); len(got) != 1 || got["node:1"] != 2 {
		t.Errorf("%v", got)
	}
	if got := BrokenOn([]problemcore.Event{ev("svc:a", "", false), recovering}, nodeTopo{}, kind); len(got) != 0 {
		t.Errorf("%v", got)
	}
}

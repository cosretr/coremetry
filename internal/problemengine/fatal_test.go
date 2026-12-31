package problemengine

import (
	"reflect"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

func nameRow(count float64, first int) chstore.Problem {
	return chstore.Problem{ID: "fatal-exc:UnknownHostException:orders", RuleID: "exception:fatal-infrastructure", Service: "orders", Severity: "critical",
		Metric: "exception.fatal_infrastructure", Value: count, Threshold: 1, Status: "open", StartedAt: at(first).UnixNano()}
}

// Karar 6: çözülemeyen ad 5 dakikada 3 oluşumla P1 açar; seyrek oluşum açmaz.
// Eski satır yalnız okunur: değeri, eşiği ve başlangıcı değişmez.
func TestNameErrorNeedsThreeInFiveMinutes(t *testing.T) {
	for _, c := range []struct {
		name  string
		first int
		count func(m int) float64
		open  bool
	}{
		{"tek oluşum", 0, func(int) float64 { return 1 }, false},
		{"üç oluşum bir anda", 0, func(int) float64 { return 3 }, true},
		{"4 dakikada üç", 0, func(m int) float64 { return float64(1 + m/2) }, true},
		{"10 dakikada bir", -600, func(m int) float64 { return float64(400 + m/10) }, false},
		{"eski grup, sayacı büyük ama durgun", -600, func(int) float64 { return 9000 }, false},
		{"eski grup yeniden patladı", -600, func(m int) float64 { return float64(9000 + max(0, m-20)) }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{}
			e := New(f, nil, f, lead())
			opened, prio := 0, ""
			for m := range 60 {
				f.open = []chstore.Problem{nameRow(c.count(m), c.first)}
				before := f.open[0]
				run(t, e, f, m, m)
				if !reflect.DeepEqual(before, f.open[0]) {
					t.Fatalf("eski satır değişti: %+v", f.open[0])
				}
				for _, p := range actives(e) {
					if p.Status == "open" {
						opened++
						prio = p.Priority
						if c.first < 0 && at(m).UnixNano()-p.StartNs > int64(time.Hour) {
							t.Fatalf("dk %d: başlangıç %v", m, time.Unix(0, p.StartNs))
						}
					}
				}
			}
			if (opened > 0) != c.open || c.open && prio != "P1" {
				t.Errorf("%d dakika açık, öncelik %q", opened, prio)
			}
		})
	}
}

// Yeni lider, öncekinin açtığı Problemi üç oluşumu yeniden beklemeden taşır.
func TestNameErrorSurvivesHandover(t *testing.T) {
	f := &fake{}
	e := New(f, nil, f, lead())
	id := ""
	for m := range 10 {
		f.open = []chstore.Problem{nameRow(float64(m), 0)}
		run(t, e, f, m, m)
	}
	if ps := actives(e); len(ps) == 1 {
		id = ps[0].ID
	}
	e = New(f, nil, f, lead())
	run(t, e, f, 10, 30)
	ps := actives(e)
	if id == "" || len(ps) != 1 || ps[0].ID != id || ps[0].Status != "open" || ps[0].Priority != "P1" {
		t.Fatalf("%q, %+v", id, ps)
	}
	if evs := e.term.st.Events(id); len(evs) != 1 || evs[0].Measure != pc.MNameErr {
		t.Errorf("%+v", evs)
	}
}

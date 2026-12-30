package problemengine

// level_test.go — "yeni olağan" motorun içinde: Problem nedeniyle kapanır,
// kabul edilen seviye dizinle sonraki lidere geçer.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

func TestNewNormalClosesProblemAndIsHandedOver(t *testing.T) {
	const from, days = 60, 3 * 1440
	services := []vmtest.Service{{Name: "orders", Family: "http", At: model(600, 0.002, 80, from, 1<<30, func(m *vmtest.Minute) { m.Ms *= 5 })}}
	e, f, _, _ := ownEngine(t, services)
	run(t, e, f, 0, from+days-600)
	ps := actives(e)
	if len(ps) != 1 || ps[0].Status != "open" {
		t.Fatalf("%+v", ps)
	}
	id := ps[0].ID

	next := func() *Engine { // yeni lider aynı dizinle
		vm, client, stop := vmtest.New(services...)
		t.Cleanup(stop)
		_ = vm
		x := New(f, nil, f, lead())
		x.SetDetector(problemdetect.New(problemdetect.Options{VM: client}))
		return x
	}
	e2 := next()
	reason, closed := "", 0
	for m := from + days - 599; m < from+days+300; m++ {
		run(t, e2, f, m, m)
		ps := actives(e2)
		if closed == 0 && len(ps) == 0 {
			closed = m
		}
		if closed == 0 && ps[0].ID != id || closed > 0 && len(ps) > 0 {
			t.Fatalf("dk %d: %+v", m, ps)
		}
		for _, r := range e2.term.st.Evs {
			if r.EndReason != "" {
				reason = r.EndReason
			}
		}
	}
	if closed < from+days || closed > from+days+200 || reason != pc.ReasonNewNormal {
		t.Errorf("kapanış %d, neden %q", closed, reason)
	}
	if c := decodeCarry(f.index); len(c.Levels) != 1 || c.Levels[0].Series != "orders" {
		t.Fatalf("devir %+v", c)
	}
	e3 := next()
	for m := from + days + 300; m < from+days+300+1440; m++ {
		run(t, e3, f, m, m)
		if ps := actives(e3); len(ps) > 0 {
			t.Fatalf("dk %d: kabul edilen seviye yeniden açıldı: %+v", m, ps[0])
		}
	}
}

// Devir satırı önceki sürümün okuduğu biçimi bozmaz ve hiçbir Problemi düşürmez:
// kalan yere sığdığı kadar girer. Devir yoksa dizin bayt bayt aynıdır.
func TestCarryRow(t *testing.T) {
	var idx []pc.IndexEntry
	for i := range 40 {
		idx = append(idx, pc.IndexEntry{ProblemID: fmt.Sprintf("pm:%d", i), StartNs: 1, OpenNs: 1, SeedEvent: strings.Repeat("a", 40)})
	}
	plain, _, _ := encodeIndex(idx, chstore.ProblemEngineBlobMax)
	if raw, _, err := encodeWithCarry(idx, problemdetect.Carry{}, chstore.ProblemEngineBlobMax); err != nil || string(raw) != string(plain) {
		t.Fatalf("%v %s", err, raw)
	}
	c := problemdetect.Carry{Levels: []problemdetect.Level{{Series: "a\x00b", From: 3600, At: 7200, Now: []float64{400}}}, Loads: []string{"svc:a|load|1"}}
	for i := range 60 { // yeniden eskiye
		c.Levels = append(c.Levels, problemdetect.Level{Series: fmt.Sprintf("s%d", i), From: 3600, At: int64(7000 - i), Now: []float64{400}})
	}
	for _, n := range []int{0, 5, 40} {
		plain, alone, _ := encodeIndex(idx[:n], 1500)
		raw, dropped, err := encodeWithCarry(idx[:n], c, 1500)
		if err != nil || len(raw) > 1500 || dropped != alone {
			t.Fatalf("%d bayt, düşen %d, devirsiz %d, %v", len(raw), dropped, alone, err)
		}
		back, err := decodeIndex(raw)
		if err != nil || len(back) != n-dropped {
			t.Fatalf("%d satır, %v", len(back), err)
		}
		if n == 40 { // yer kalmadı
			if string(raw) != string(plain) {
				t.Errorf("devir dizini değiştirdi: %s", raw)
			}
			continue
		}
		if got := decodeCarry(raw); len(got.Levels) == 0 || len(got.Levels) > 60 || got.Levels[0].Series != "a\x00b" {
			t.Errorf("%+v", got)
		}
	}
}

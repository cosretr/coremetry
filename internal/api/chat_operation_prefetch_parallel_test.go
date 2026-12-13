package api

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// v0.10.2628 — operasyon ön-getirmesinin okumaları sırayla koşuyor, ortak
// 15 sn'lik bütçeyi tüketip ardındaki kırılım adımlarını zaman aşımına
// düşürüyordu (export 2026-12-11: operation_prefetch 13,8–14,8 sn, trace_drill
// 0–1 sn'de timeout). opParallel: işler birlikte koşar, tavan aşılmaz, hepsi
// bitmeden dönmez.
func TestOpParallel(t *testing.T) {
	t.Run("işler birlikte koşar", func(t *testing.T) {
		// İki iş birbirinin başladığını görmeden bitmez: sıralı koşucu takılır.
		var started sync.WaitGroup
		started.Add(2)
		both := make(chan struct{})
		go func() { started.Wait(); close(both) }()
		job := func() {
			started.Done()
			<-both
		}
		done := make(chan struct{})
		go func() { opParallel(2, job, job); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("işler sırayla koştu (birlikte başlamadı)")
		}
	})
	t.Run("tavan aşılmaz ve hepsi koşar", func(t *testing.T) {
		for _, limit := range []int{0, 1, 3} {
			var running, peak, ran atomic.Int32
			jobs := make([]func(), 12)
			for i := range jobs {
				jobs[i] = func() {
					n := running.Add(1)
					for {
						p := peak.Load()
						if n <= p || peak.CompareAndSwap(p, n) {
							break
						}
					}
					time.Sleep(2 * time.Millisecond)
					running.Add(-1)
					ran.Add(1)
				}
			}
			opParallel(limit, jobs...)
			want := int32(limit)
			if want < 1 {
				want = 1
			}
			if ran.Load() != 12 || peak.Load() > want {
				t.Errorf("limit %d: koşan %d (12 bekleniyordu), tepe eşzamanlılık %d (≤ %d)", limit, ran.Load(), peak.Load(), want)
			}
		}
	})
	t.Run("işsiz çağrı döner", func(t *testing.T) { opParallel(4) })
}

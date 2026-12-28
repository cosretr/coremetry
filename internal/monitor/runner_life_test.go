package monitor

// runner_life_test.go — seyrek yoklanan monitörün DOWN Problem'i tek satır ve
// tek bildirimdir (operatör 2026-12-28: "Monitörleri de düzelt").
//
// Belirti: satır yalnız yoklamada tazeleniyordu. Evaluator'ın bayat süpürmesi 3
// dakika dokunulmayan satırı "source silent" diye kapatır; aralığı 3 dakikadan
// uzun monitör kapalı kaldıkça her yoklamada YENİ satır açıp YENİ bildirim
// gönderiyordu. Heartbeat monitöründe "down" bir kez yazıldığı için satır
// birkaç dakikada kapanıp kesinti sürerken geri gelmiyordu.
//
// Saat testing/synctest ile sahtedir; HTTP cevabı ağsızdır. Süpürme dakikada bir
// sweepStaleProblems'ın kesimiyle (3 × 1 dakika) taklit edilir.

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

type lifeWorld struct {
	r        *Runner
	monitors []chstore.Monitor
	last     map[string]chstore.MonitorResult
	rows     map[string]chstore.Problem
	touched  map[string]time.Time
	writes   int
	probes   int
	code     int // hedefin cevabı

	mu     sync.Mutex
	alerts int
}

func newLifeWorld(m chstore.Monitor) *lifeWorld {
	w := &lifeWorld{
		monitors: []chstore.Monitor{m}, code: 200,
		last: map[string]chstore.MonitorResult{}, rows: map[string]chstore.Problem{}, touched: map[string]time.Time{},
	}
	w.r = &Runner{store: w, cli: &http.Client{Transport: w}, lastStatus: map[string]string{}, keptAt: map[string]time.Time{},
		alert: func(context.Context, chstore.Problem) {
			w.mu.Lock()
			w.alerts++
			w.mu.Unlock()
		}}
	return w
}

func (w *lifeWorld) RoundTrip(*http.Request) (*http.Response, error) {
	w.probes++
	return &http.Response{StatusCode: w.code, Body: io.NopCloser(strings.NewReader(""))}, nil
}

func (w *lifeWorld) ListMonitors(context.Context) ([]chstore.Monitor, error) { return w.monitors, nil }

func (w *lifeWorld) LastMonitorStatus(context.Context) (map[string]chstore.MonitorResult, error) {
	return w.last, nil
}

func (w *lifeWorld) InsertMonitorResult(_ context.Context, r chstore.MonitorResult) error {
	r.Time = time.Now().UnixNano()
	w.last[r.MonitorID] = r
	return nil
}

func (w *lifeWorld) OpenProblemsSnapshot(context.Context) (*chstore.OpenProblems, error) {
	return chstore.NewOpenProblems(w.live()), nil
}

func (w *lifeWorld) LazyOpenSnapshot() *chstore.LazySnapshot {
	return chstore.NewLazySnapshot(w.OpenProblemsSnapshot)
}

func (w *lifeWorld) UpsertProblem(_ context.Context, p chstore.Problem) error {
	w.writes++
	w.rows[p.ID], w.touched[p.ID] = p, time.Now()
	return nil
}

func (w *lifeWorld) live() (out []chstore.Problem) {
	for _, p := range w.rows {
		if p.Status != "resolved" {
			out = append(out, p)
		}
	}
	return out
}

func (w *lifeWorld) resolve(p chstore.Problem) {
	chstore.MarkResolved(&p, time.Now().UnixNano())
	w.rows[p.ID] = p
}

// beat — /api/heartbeats/{token}: "up" yazar, açık satırı kapatır.
func (w *lifeWorld) beat() {
	_ = w.InsertMonitorResult(context.Background(), chstore.MonitorResult{MonitorID: w.monitors[0].ID, Status: "up"})
	for _, p := range w.live() {
		w.resolve(p)
	}
}

func (w *lifeWorld) run(d time.Duration) {
	end := time.Now().Add(d)
	for n := 1; time.Now().Before(end); n++ {
		w.r.runTick(context.Background())
		if n%12 == 0 {
			for _, p := range w.live() {
				if w.touched[p.ID].Before(time.Now().Add(-3 * time.Minute)) {
					w.resolve(p)
				}
			}
		}
		time.Sleep(tickInterval)
	}
	synctest.Wait()
}

func (w *lifeWorld) want(t *testing.T, when string, rows, live, alerts int) {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.rows) != rows || len(w.live()) != live || w.alerts != alerts {
		t.Errorf("%s: %d satır (%d açık), %d bildirim; %d satır (%d açık), %d bildirim olmalı", when, len(w.rows), len(w.live()), w.alerts, rows, live, alerts)
	}
}

func TestSlowMonitorDownIsOneProblem(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newLifeWorld(chstore.Monitor{ID: "m1", Name: "shop", Type: "http", URL: "http://shop.test", IntervalSec: 600, Enabled: true})
		w.run(20 * time.Minute)
		w.want(t, "ayakta", 0, 0, 0)

		w.code = 503
		w.run(2 * time.Hour)
		w.want(t, "iki saat kapalı", 1, 1, 1)

		w.code = 200
		w.run(15 * time.Minute)
		w.want(t, "düzeldi", 1, 0, 1)

		w.code = 503
		w.run(30 * time.Minute)
		w.want(t, "yeniden kapandı", 2, 1, 2)
		if w.probes > 20 {
			t.Errorf("%d yoklama: aralık 10 dakika, tazeleme hedefi yoklamamalı", w.probes)
		}
	})
}

func TestHeartbeatDownStaysOpenUntilBeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newLifeWorld(chstore.Monitor{ID: "m1", Name: "gece-isi", Type: "heartbeat", IntervalSec: 600, Enabled: true})
		w.beat()
		w.run(5 * time.Minute)
		w.want(t, "sinyal taze", 0, 0, 0)
		w.run(2 * time.Hour)
		w.want(t, "iki saat sinyal yok", 1, 1, 1)
		w.beat()
		w.run(5 * time.Minute)
		w.want(t, "sinyal geldi", 1, 0, 1)
		w.run(30 * time.Minute)
		w.want(t, "yeniden sustu", 2, 1, 2)
	})
}

// Dakikada bir yoklanan monitörde yoklama satırı zaten tazeler: ek yazım yok.
func TestFastMonitorWritesOncePerProbe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newLifeWorld(chstore.Monitor{ID: "m1", Name: "shop", Type: "http", URL: "http://shop.test", IntervalSec: 60, Enabled: true})
		w.code = 503
		w.run(time.Hour)
		w.want(t, "bir saat kapalı", 1, 1, 1)
		if w.writes > w.probes+1 {
			t.Errorf("%d yoklamada %d yazım", w.probes, w.writes)
		}
	})
}

// Elle kapatılan ya da silinen monitörün satırı tazelenmez, süpürmeye kalır.
func TestDisabledMonitorIsNotKeptOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newLifeWorld(chstore.Monitor{ID: "m1", Name: "shop", Type: "http", URL: "http://shop.test", IntervalSec: 600, Enabled: true})
		w.code = 503
		w.run(time.Minute)
		w.monitors[0].Enabled = false
		w.run(6 * time.Minute)
		w.want(t, "monitör kapatıldı", 1, 0, 1)
	})
}

package evaluator

// host_disk_life_test.go — dolu disk tek satır kalır (operatör 2026-12-28:
// "Disk uyarısını düzelt").
//
// Belirti: okuma 5 dakikada bir, tazeleme yalnız okumada yapılıyordu. Bayat
// süpürme 3 tik (3 dakika) tazelenmeyen satırı "source silent" diye kapatır;
// sonraki okuma aynı diski sıfırdan yeniden açıyordu. Disk hiç boşalmadan satır
// birkaç dakikada bir kapanıp açılıyor, başlangıcı ve onayı siliniyordu.
//
// Test, evaluator'ı dakika dakika koşturur: önce kural, sonra süpürme
// (evaluateAll'daki sıra). Süpürme burada sweepStaleProblems'ın kesimiyle
// (3 × aralık) ve gerçek staleSweepCandidates ile taklit edilir.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

type hostDiskWorld struct {
	e              *Evaluator
	now            time.Time
	rows           map[string]chstore.Problem
	touched        map[string]time.Time
	reads          int
	opened, closed int

	disks []vmetrics.HostDiskUsage
	err   error
}

func newHostDiskWorld(disks ...vmetrics.HostDiskUsage) *hostDiskWorld {
	return &hostDiskWorld{
		e: &Evaluator{interval: time.Minute}, now: time.Unix(1_700_000_000, 0),
		rows: map[string]chstore.Problem{}, touched: map[string]time.Time{}, disks: disks,
	}
}

func (w *hostDiskWorld) UpsertProblem(_ context.Context, p chstore.Problem) error {
	was, is := w.rows[p.ID].Status, p.Status
	if live := was == "open" || was == "acknowledged"; !live && is != "resolved" {
		w.opened++
	} else if live && is == "resolved" {
		w.closed++
	}
	w.rows[p.ID], w.touched[p.ID] = p, w.now
	return nil
}

func (w *hostDiskWorld) live() (out []chstore.Problem) {
	for _, p := range w.rows {
		if p.Status != "resolved" {
			out = append(out, p)
		}
	}
	return out
}

func (w *hostDiskWorld) run(minutes int) {
	ctx := context.Background()
	for range minutes {
		w.e.hostDiskTick(ctx, w, func(context.Context, time.Time) ([]vmetrics.HostDiskUsage, error) {
			w.reads++
			return w.disks, w.err
		}, chstore.NewOpenProblems(w.live()), w.now)
		var stale []chstore.Problem
		for _, p := range w.live() {
			if w.touched[p.ID].Before(w.now.Add(-3 * w.e.interval)) {
				stale = append(stale, p)
			}
		}
		toClose, _ := staleSweepCandidates(stale, nil)
		for _, p := range toClose {
			chstore.MarkResolved(&p, w.now.UnixNano())
			_ = w.UpsertProblem(ctx, p)
		}
		// Tik aralığı tam dakika değildir; değerlendirme süresi kadar kayar.
		w.now = w.now.Add(w.e.interval + 50*time.Millisecond)
	}
}

func lifeDisk(pct float64) vmetrics.HostDiskUsage {
	return vmetrics.HostDiskUsage{Host: "app-01", Service: "svc-app", Drive: "C:", UsedPct: pct, FreeBytes: 3 << 30}
}

func TestHostDiskStaysOneProblemWhileFull(t *testing.T) {
	w := newHostDiskWorld(lifeDisk(92))
	id := hostDiskProblemID("app-01", "C:")
	w.run(1)
	started := w.rows[id].StartedAt
	ack := w.rows[id]
	ack.Status = "acknowledged"
	_ = w.UpsertProblem(context.Background(), ack)

	w.run(120)
	if w.opened != 1 || w.closed != 0 {
		t.Fatalf("iki saat dolu kalan disk: %d kez açıldı, %d kez kapandı; 1 ve 0 olmalı", w.opened, w.closed)
	}
	if p := w.rows[id]; p.StartedAt != started || p.Status != "acknowledged" {
		t.Fatalf("başlangıç ya da onay kayboldu: başlangıç %d (ilk %d), durum %s", p.StartedAt, started, p.Status)
	}
	if w.reads > 25 {
		t.Fatalf("metrik deposu iki saatte %d kez okundu; 5 dakikada bir okunmalı", w.reads)
	}

	w.disks = []vmetrics.HostDiskUsage{lifeDisk(60)}
	w.run(6)
	if p := w.rows[id]; p.Status != "resolved" || w.closed != 1 {
		t.Fatalf("boşalan diskin satırı kapanmadı: %+v", p)
	}
}

func TestHostDiskStaysOpenWhenUnreadable(t *testing.T) {
	w := newHostDiskWorld(lifeDisk(92))
	w.run(1)
	w.disks, w.err = nil, errors.New("metrik deposu cevap vermiyor")
	w.run(60)
	// Yarım okuma: başka sunucular geldi, bizimki gelmedi.
	other := lifeDisk(10)
	other.Host = "app-02"
	w.disks = []vmetrics.HostDiskUsage{other}
	w.run(60)
	if w.opened != 1 || w.closed != 0 {
		t.Fatalf("okunamadı ≠ boşaldı: %d kez açıldı, %d kez kapandı", w.opened, w.closed)
	}
}

// Okuma başarılı ama 24 saatlik pencerede hiç Windows diski yok: kaynak
// kaldırılmıştır, satır sonsuza dek açık kalmamalı. Tek boş cevap kapatmaz.
func TestHostDiskClosesWhenSourceIsGone(t *testing.T) {
	w := newHostDiskWorld(lifeDisk(92))
	w.run(1)
	full := w.disks
	w.disks = nil
	w.run(6)
	w.disks = full
	w.run(10)
	if w.opened != 1 || w.closed != 0 {
		t.Fatalf("tek boş okuma satırı oynattı: %d kez açıldı, %d kez kapandı", w.opened, w.closed)
	}
	w.disks = nil
	w.run(30)
	if len(w.live()) != 0 {
		t.Fatal("kaynağı kalmayan disk satırı açık kaldı")
	}
}

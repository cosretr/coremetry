package sre

// error_detail_notify_test.go — v0.10.2494 (errorDetailRead varsayılan açık):
// Context Pack kapalıyken errors adımı canlı bildirimin satırlarını
// değiştirmez. Bildirim (notify/sre_summary.go sreBlockLines) Digest'in
// yalnız Sufficient / TopKind / TopLabel / TeamConfirmed / Evidence,
// blind_source DIŞI Missing ve Blind alanlarını çizer; bunlar ayar açık ve
// kapalı koşuda aynı olmalı — errors adımı başarılı, boş ya da hatalı olsa da.

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// renderedDigest — bildirim metnine giren alanlar (sreBlockLines aynası).
type renderedDigest struct {
	Finished, Sufficient, TeamConfirmed bool
	TopKind, TopLabel                   string
	Evidence                            []NotifyEvidence
	Missing                             []GateGap
	Blind                               []ReachEntry
}

func renderedOf(d NotifyDigest) renderedDigest {
	r := renderedDigest{Finished: d.Finished, Sufficient: d.Sufficient, TeamConfirmed: d.TeamConfirmed, TopKind: d.TopKind, TopLabel: d.TopLabel,
		Evidence: d.Evidence, Blind: d.Blind}
	for _, g := range d.Missing {
		if g.Code != GapBlindSource { // kör noktalar satırında; Eksik satırına girmez
			r.Missing = append(r.Missing, g)
		}
	}
	return r
}

func TestErrorDetailNeverChangesLiveNotification(t *testing.T) {
	off := NormalizeContextPackSettings(DefaultContextPackSettings())
	run := func(det bool, mode string) Investigation {
		rd := packReaders(&calls{}, &fakeNarrator{active: true, auto: true, answer: "Ne oldu: x"}, off)
		rd.settings = shadowSettings(det, false)
		switch mode {
		case "empty":
			rd.errorOps = func(context.Context, string, time.Time, time.Time, int) ([]chstore.ErrorRank, error) { return nil, nil }
			rd.exceptions = func(context.Context, chstore.ExceptionFilter) ([]chstore.ExceptionRow, error) { return nil, nil }
		case "error":
			boom := errors.New("ch: timeout")
			rd.errorOps = func(context.Context, string, time.Time, time.Time, int) ([]chstore.ErrorRank, error) {
				return nil, boom
			}
			rd.exceptions = func(context.Context, chstore.ExceptionFilter) ([]chstore.ExceptionRow, error) { return nil, boom }
		}
		inv := newInv()
		runInvestigation(context.Background(), rd, inv, func(*Investigation) {}, func() time.Time { return t0 })
		sort.Slice(inv.Steps, func(i, j int) bool { return inv.Steps[i].Name < inv.Steps[j].Name })
		inv.State = finalState(inv.Steps) // drain'in yazdığı durum
		return *inv
	}
	for _, mode := range []string{"ok", "empty", "error"} {
		a, b := run(false, mode), run(true, mode)
		if b.step(stepErrors) == nil || a.step(stepErrors) != nil {
			t.Fatalf("%s: errors adımı yalnız açıkta koşmalı", mode)
		}
		da, db := Digest(a), Digest(b)
		if !da.Finished {
			t.Fatalf("%s: kayıt bitmiş olmalı: %s", mode, a.State)
		}
		if ra, rb := renderedOf(da), renderedOf(db); !reflect.DeepEqual(ra, rb) {
			t.Fatalf("%s: bildirim alanları değişti:\nkapalı %+v\naçık   %+v", mode, ra, rb)
		}
		for _, r := range db.Blind {
			if r.Source == stepErrors {
				t.Fatalf("%s: kör noktalara errors girdi: %+v", mode, db.Blind)
			}
		}
	}
}

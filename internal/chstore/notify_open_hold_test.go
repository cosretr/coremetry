package chstore

// notify_open_hold_test.go — açılış bekletmesi sözleşmesi: SAF karar
// (OpenHoldVerdict), bekleyen küme katlaması (OpenHoldPendingOf), işaret
// okuması (UTC sarmalı), politika alanlarının geriye uyumu.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestOpenHoldVerdict(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	ns := func(d time.Duration) int64 { return t0.Add(d).UnixNano() }
	// SeenAt = bildirimcinin açılışı ilk gördüğü an (StartedAt değil).
	base := OpenHoldInput{RuleID: "anomaly:svc-a:error_rate", Priority: "P2", Opened: true, SeenAt: ns(0), HoldSec: 90}
	with := func(f func(*OpenHoldInput)) OpenHoldInput { in := base; f(&in); return in }
	cases := []struct {
		name string
		in   OpenHoldInput
		now  time.Duration
		want string
	}{
		{"fresh open inside hold", base, 10 * time.Second, OpenHoldWait},
		{"just before end", base, 89 * time.Second, OpenHoldWait},
		{"exact end releases", base, 90 * time.Second, OpenHoldRelease},
		{"still open after hold", base, 5 * time.Minute, OpenHoldRelease},
		{"resolved inside hold drops", with(func(i *OpenHoldInput) { i.ResolvedAt = ns(30 * time.Second) }), 40 * time.Second, OpenHoldDrop},
		{"resolved inside hold, read later, still drops", with(func(i *OpenHoldInput) { i.ResolvedAt = ns(30 * time.Second) }), time.Hour, OpenHoldDrop},
		{"resolved exactly at end = open at end", with(func(i *OpenHoldInput) { i.ResolvedAt = ns(90 * time.Second) }), 2 * time.Minute, OpenHoldRelease},
		{"resolved after hold releases (caller drops at release)", with(func(i *OpenHoldInput) { i.ResolvedAt = ns(3 * time.Minute) }), 4 * time.Minute, OpenHoldRelease},
		{"resolved before first seen (backdated detector) drops", with(func(i *OpenHoldInput) { i.ResolvedAt = ns(-time.Minute) }), time.Second, OpenHoldDrop},
		{"P1 never held", with(func(i *OpenHoldInput) { i.Priority = "P1" }), time.Second, OpenHoldNone},
		{"P1 resolved inside hold not dropped", with(func(i *OpenHoldInput) { i.Priority = "P1"; i.ResolvedAt = ns(5 * time.Second) }), 10 * time.Second, OpenHoldNone},
		{"not an opened message (escalation/update)", with(func(i *OpenHoldInput) { i.Opened = false }), time.Second, OpenHoldNone},
		{"holdSec 0", with(func(i *OpenHoldInput) { i.HoldSec = 0 }), time.Second, OpenHoldNone},
		{"incident notify-only", with(func(i *OpenHoldInput) { i.RuleID = "incident:abc" }), time.Second, OpenHoldNone},
		{"incident kind", with(func(i *OpenHoldInput) { i.RuleID = "x"; i.Kind = NotifyKindIncident }), time.Second, OpenHoldNone},
		{"exception group notify-only", with(func(i *OpenHoldInput) { i.RuleID = ExceptionGroupRulePrefix + "new" }), time.Second, OpenHoldNone},
		{"unknown first-seen = now (gate's first call) holds", with(func(i *OpenHoldInput) { i.SeenAt = 0 }), 0, OpenHoldWait},
		{"future first-seen (skew) clamps to now", with(func(i *OpenHoldInput) { i.SeenAt = ns(time.Hour) }), 0, OpenHoldWait},
		{"P3 held too", with(func(i *OpenHoldInput) { i.Priority = "P3" }), time.Second, OpenHoldWait},
		{"max hold 600", with(func(i *OpenHoldInput) { i.HoldSec = 600 }), 599 * time.Second, OpenHoldWait},
	}
	for _, c := range cases {
		if got := OpenHoldVerdict(c.in, t0.Add(c.now)); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestOpenHoldPendingOf(t *testing.T) {
	rows := []OpenHoldMarker{
		{"p-a", NotifyOpenHoldHeld, 30},
		{"p-a", NotifyOpenHoldHeld, 10}, // iki pod: en erken
		{"p-b", NotifyOpenHoldHeld, 20},
		{"p-b", NotifyOpenHoldReleased, 50},
		{"p-c", NotifyOpenHoldHeld, 5},
		{"p-c", NotifyOpenHoldDropped, 40},
		{"p-c", NotifyOpenHoldHeld, 60}, // aynı kimlik yeniden açıldı, yeni bekletme: kaybolmaz
		{"p-d", NotifyOpenHoldHeld, 5},
		{"p-e", NotifyOpenHoldHeld, 7},
		{"p-e", NotifyOpenHoldDropped, 7}, // aynı an: sonlanmış
		{"", NotifyOpenHoldHeld, 1},
		{"p-f", "would_send", 1},
	}
	got := OpenHoldPendingOf(rows)
	want := []OpenHoldPending{{"p-d", 5}, {"p-a", 10}, {"p-c", 60}}
	if len(got) != len(want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %+v want %+v", got, want)
		}
	}
	if len(OpenHoldPendingOf(nil)) != 0 {
		t.Fatal("boş girdi")
	}
}

func TestOpenHoldMarkersSQL(t *testing.T) {
	q, args := openHoldMarkersSQL(time.Unix(0, 0))
	for _, want := range []string{"toDateTime64(?, 9, 'UTC')", "channel_kind = 'policy'", "related_kind = 'policy'", "LIMIT ?", "max_execution_time"} {
		if !strings.Contains(q, want) {
			t.Fatalf("sorgu %q içermiyor:\n%s", want, q)
		}
	}
	if strings.Count(q, "?") != len(args) {
		t.Fatalf("yer tutucu %d, argüman %d", strings.Count(q, "?"), len(args))
	}
}

// Eski blob (alan yok) varsayılanla yüklenir; açık 0 korunur; bozuk değer
// varsayılana döner; PUT kapısı aralık dışını reddeder.
func TestNotifyPolicyOpenHoldFields(t *testing.T) {
	d := DefaultNotifyPolicy()
	if d.OpenHold != NotifyModeShadow || d.OpenHoldSec != 90 {
		t.Fatalf("varsayılan: %q %d", d.OpenHold, d.OpenHoldSec)
	}
	old := []byte(`{"mode":"shadow","p3":"digest","digestTimes":["09:00"],"noiseDedupeHours":12}`)
	p, err := decodeNotifyPolicy(old)
	if err != nil || p.OpenHold != NotifyModeShadow || p.OpenHoldSec != 90 {
		t.Fatalf("eski blob: %+v %v", p, err)
	}
	p, err = decodeNotifyPolicy([]byte(`{"openHold":"enforce","openHoldSec":0}`))
	if err != nil || p.OpenHold != NotifyModeEnforce || p.OpenHoldSec != 0 {
		t.Fatalf("açık 0: %+v %v", p, err)
	}
	p, err = decodeNotifyPolicy([]byte(`{"openHold":"bogus","openHoldSec":9999}`))
	if err != nil || p.OpenHold != NotifyModeShadow || p.OpenHoldSec != 90 {
		t.Fatalf("bozuk: %+v %v", p, err)
	}
	raw, _ := json.Marshal(d)
	if !strings.Contains(string(raw), `"openHold":"shadow"`) || !strings.Contains(string(raw), `"openHoldSec":90`) {
		t.Fatalf("JSON: %s", raw)
	}
	for _, c := range []struct {
		hold string
		sec  int
		ok   bool
	}{
		{"shadow", 90, true}, {"enforce", 600, true}, {"off", 0, true}, {"", 90, true},
		{"enforce", 601, false}, {"shadow", -1, false}, {"maybe", 90, false},
	} {
		q := DefaultNotifyPolicy()
		q.OpenHold, q.OpenHoldSec = c.hold, c.sec
		if err := ValidateNotifyPolicy(q); (err == nil) != c.ok {
			t.Errorf("validate %q %d: %v", c.hold, c.sec, err)
		}
	}
}

// TestFoldNotifyReplayOpenHold — "son N günde bekletme kaç açılışı
// düşürürdü; P1 / yeniden açılan / yükselen var mı" okuma-anı cevabı.
func TestFoldNotifyReplayOpenHold(t *testing.T) {
	from := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	to := from.Add(7 * 24 * time.Hour)
	t0 := from.Add(24 * time.Hour)
	ns := func(d time.Duration) int64 { return t0.Add(d).UnixNano() }
	at := func(d time.Duration) *int64 { v := ns(d); return &v }
	mk := func(id, rule, svc, sev string, start time.Duration, res *int64) Problem {
		st := "open"
		if res != nil {
			st = "resolved"
		}
		return Problem{ID: id, RuleID: rule, Service: svc, Metric: "error_rate", Value: 2, Threshold: 1,
			Severity: sev, Status: st, StartedAt: ns(start), ResolvedAt: res}
	}
	probs := []Problem{
		// a: P2, 30 sn yaşadı → düşer; aynı imza 10 dk sonra yeniden açıldı (b).
		mk("a", "user-r1", "svc-a", "warning", 0, at(30*time.Second)),
		mk("b", "user-r1", "svc-a", "warning", 10*time.Minute+30*time.Second, nil),
		// c: P1, 20 sn yaşadı → muaf (gönderilir), p1Exempt.
		mk("c", "user-r2", "svc-c", "critical", time.Hour, at(time.Hour+20*time.Second)),
		// d: P3, 5 dk yaşadı → bekletme bırakırdı.
		mk("d", "user-r3", "svc-d", "warning", 2*time.Hour, at(2*time.Hour+5*time.Minute)),
		// e: gönderilmedi → sayılmaz.
		mk("e", "user-r4", "svc-e", "warning", 3*time.Hour, at(3*time.Hour+10*time.Second)),
		// f: dedektör 95 sn bekleyip gönderdi, gönderimden 5 sn sonra kapandı →
		// referans gönderim anı olduğu için DÜŞER (StartedAt'e göre bekletme biterdi).
		mk("f", "user-r5", "svc-f", "warning", 4*time.Hour, at(4*time.Hour+100*time.Second)),
		// h: gönderildi ama gönderim anı yok → unknown.
		mk("h", "user-r7", "svc-h", "warning", 6*time.Hour, at(6*time.Hour+10*time.Second)),
		// g: P2, açılışta P2 kapanışta critical×büyük ihlal → yükselmiş; gerçek işaretli.
		{ID: "g", RuleID: "user-r6", Service: "svc-g", Metric: "error_rate", Value: 50, Threshold: 1, Severity: "critical",
			Status: "resolved", StartedAt: ns(5 * time.Hour), ResolvedAt: at(5*time.Hour + 45*time.Second)},
	}
	sends := map[string]ReplaySend{
		"a": {RelatedKind: "problem", Rows: 1, OK: 1, FirstSubject: "AÇILDI · [P2] svc-a", FirstAt: ns(time.Second)},
		"b": {RelatedKind: "problem", Rows: 1, OK: 1, FirstSubject: "AÇILDI · [P2] svc-a", FirstAt: ns(10*time.Minute + 31*time.Second)},
		"c": {RelatedKind: "problem", Rows: 1, OK: 1, FirstSubject: "AÇILDI · [P1] svc-c", FirstAt: ns(time.Hour + time.Second)},
		"d": {RelatedKind: "problem", Rows: 1, OK: 1, FirstSubject: "AÇILDI · [P3] svc-d", FirstAt: ns(2*time.Hour + time.Second)},
		"f": {RelatedKind: "problem", Rows: 1, OK: 1, FirstSubject: "AÇILDI · [P2] svc-f", FirstAt: ns(4*time.Hour + 95*time.Second)},
		"g": {RelatedKind: "problem", Rows: 1, OK: 1, FirstSubject: "AÇILDI · [P2] svc-g", FirstAt: ns(5*time.Hour + time.Second)},
		"h": {RelatedKind: "problem", Rows: 1, OK: 1, FirstSubject: "AÇILDI · [P2] svc-h"},
	}
	in := NotifyReplayInput{From: from, To: to, Problems: probs, Sends: sends,
		Verdicts: []ProblemVerdict{{Signature: RuleProblemVerdictSignature("user-r6", "svc-g"), Verdict: ProblemVerdictReal}},
		Policy:   DefaultNotifyPolicy(), Priority: DefaultProblemPriority()}
	oh := FoldNotifyReplay(in).OpenHold
	if oh.Mode != NotifyModeShadow || oh.HoldSec != 90 {
		t.Fatalf("kip/süre: %+v", oh)
	}
	// Uygun: a, b, d, f, g (c P1, e gönderilmedi, h gönderim anı yok).
	if oh.Eligible != 5 || oh.WouldDrop != 3 || oh.P1Exempt != 1 || oh.Unknown != 1 {
		t.Fatalf("sayılar: eligible=%d drop=%d p1=%d unknown=%d", oh.Eligible, oh.WouldDrop, oh.P1Exempt, oh.Unknown)
	}
	if oh.ByPriority["P2"] != 3 || oh.ByPriority["P1"] != 0 || oh.Reopened != 1 || oh.Escalated != 1 || oh.Real != 1 {
		t.Fatalf("ayrıntı: %+v", oh)
	}
	if len(oh.Drops) != 3 || oh.Drops[0].ID != "g" || oh.Drops[1].ID != "f" || oh.Drops[2].ID != "a" {
		t.Fatalf("liste (yeniden eskiye): %+v", oh.Drops)
	}
	a := oh.Drops[2]
	if a.LivedSec != 30 || a.AfterSendSec != 29 || !a.Reopened || a.ReopenAfterSec != 600 || a.Escalated {
		t.Fatalf("a: %+v", a)
	}
	if f := oh.Drops[1]; f.AfterSendSec != 5 || f.LivedSec != 100 {
		t.Fatalf("f: %+v", f)
	}
	// Dedektör beklemesi (gönderim − StartedAt): a 1, b 1, c 1, d 1, f 95, g 1 sn.
	if oh.DetectorWaitN != 6 || oh.DetectorWaitP50Sec != 1 || oh.DetectorWaitP90Sec != 95 {
		t.Fatalf("dedektör beklemesi: n=%d p50=%g p90=%g", oh.DetectorWaitN, oh.DetectorWaitP50Sec, oh.DetectorWaitP90Sec)
	}
	// holdSec 0 → hiçbir şey sayılmaz.
	in.Policy.OpenHoldSec = 0
	if z := FoldNotifyReplay(in).OpenHold; z.Eligible != 0 || z.WouldDrop != 0 || z.Drops == nil {
		t.Fatalf("holdSec 0: %+v", z)
	}
}

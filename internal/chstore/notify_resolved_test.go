package chstore

// notify_resolved_test.go — v0.10.2578 ÇÖZÜLDÜ kuralı (notify_resolved.go):
// karar tablosu, ayar alanları, SQL sınırları, replay bölümü.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func resolvedProb(id string, startedAgo, resolvedAgo time.Duration, now time.Time) Problem {
	p := Problem{ID: id, RuleID: "user-rule-1", RuleName: "r", Service: "svc-a", Metric: "error_rate",
		Value: 1.5, Threshold: 1, Severity: "warning", Status: "open", StartedAt: now.Add(-startedAgo).UnixNano()}
	if resolvedAgo > 0 {
		r := now.Add(-resolvedAgo).UnixNano()
		p.Status, p.ResolvedAt = "resolved", &r
	}
	return p
}

func TestResolvedNotifyVerdict(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	base := resolvedProb("p1", 2*time.Hour, 20*time.Minute, now) // kapanış 20 dk önce
	sentP2 := ResolvedSendFacts{OK: 2, P2: 2}
	cases := []struct {
		name   string
		p      Problem
		sends  ResolvedSendFacts
		others []Problem
		flap   int
		want   string
	}{
		{"açık", resolvedProb("p1", time.Hour, 0, now), sentP2, nil, 15, ResolvedNotifyNA},
		{"notify-only", func() Problem { q := base; q.RuleID = "incident:x"; return q }(), sentP2, nil, 15, ResolvedNotifyNA},
		{"flap süresi dolmadı", base, sentP2, nil, 30, ResolvedNotifyWait},
		{"açılış gitmedi", base, ResolvedSendFacts{}, nil, 15, ResolvedNotifyNotOpened},
		{"yalnız başarısız gönderim", base, ResolvedSendFacts{OK: 0, P2: 0}, nil, 15, ResolvedNotifyNotOpened},
		{"P3 açılış", base, ResolvedSendFacts{OK: 1, P3: 1}, nil, 15, ResolvedNotifyP3},
		{"P3 açılış sonra P1 yükselme", base, ResolvedSendFacts{OK: 2, P3: 1, P1: 1}, nil, 15, ResolvedNotifySend},
		{"P2 gönder", base, sentP2, nil, 15, ResolvedNotifySend},
		{"flap 0", base, sentP2, nil, 0, ResolvedNotifySend},
		{"aynı imza 10 dk sonra açıldı", base, sentP2, []Problem{resolvedProb("p2", 10*time.Minute, 0, now)}, 15, ResolvedNotifyFlap},
		{"aynı imza flap sonrası açıldı", base, sentP2, []Problem{resolvedProb("p2", time.Minute, 0, now)}, 15, ResolvedNotifySend},
		{"başka servis", base, sentP2, []Problem{func() Problem { q := resolvedProb("p2", 10*time.Minute, 0, now); q.Service = "svc-b"; return q }()}, 15, ResolvedNotifySend},
		{"kardeş açık", base, sentP2, []Problem{resolvedProb("p0", 5*time.Hour, 0, now)}, 15, ResolvedNotifySibling},
		{"kardeş karar anından önce kapandı", base, sentP2, []Problem{resolvedProb("p0", 5*time.Hour, 19*time.Minute, now)}, 15, ResolvedNotifySend},
		{"kendisi others'ta", base, sentP2, []Problem{base}, 15, ResolvedNotifySend},
	}
	for _, c := range cases {
		d := ResolvedNotifyVerdict(ResolvedNotifyInput{Problem: c.p, Sends: c.sends, Others: c.others, FlapMin: c.flap}, now)
		if d.Verdict != c.want {
			t.Errorf("%s: %q, beklenen %q (%+v)", c.name, d.Verdict, c.want, d)
		}
	}
	// Ekip kararı öncelikten ve kanaldan bağımsız; flap ve açık kardeş onu da durdurur.
	sibling := []Problem{resolvedProb("p0", 5*time.Hour, 0, now)}
	for _, sends := range []ResolvedSendFacts{{}, {OK: 1, P3: 1}, sentP2} {
		for _, others := range [][]Problem{nil, sibling} {
			d := ResolvedNotifyVerdict(ResolvedNotifyInput{Problem: base, Sends: sends, Others: others, FlapMin: 15}, now)
			if d.Settled != (others == nil) {
				t.Errorf("%+v, kardeş %d: %+v", sends, len(others), d)
			}
		}
	}
	if got := ResolvedNotifyMarkerCode(ResolvedNotifySend, false); got != NotifyResolvedWouldSend {
		t.Fatalf("shadow işareti %q", got)
	}
	if got := ResolvedNotifyMarkerCode(ResolvedNotifySend, true); got != NotifyResolvedSent {
		t.Fatalf("enforce işareti %q", got)
	}
	for _, v := range []string{ResolvedNotifyNA, ResolvedNotifyWait, ResolvedNotifyNotOpened} {
		if ResolvedNotifyMarkerCode(v, true) != "" {
			t.Fatalf("%q işaret yazmamalı", v)
		}
	}
}

func TestNotifyPolicyResolvedNotifyFields(t *testing.T) {
	d := DefaultNotifyPolicy()
	if d.ResolvedNotify != NotifyModeShadow || d.ResolvedNotifyFlapMin != 15 {
		t.Fatalf("varsayılan: %q %d", d.ResolvedNotify, d.ResolvedNotifyFlapMin)
	}
	p, err := decodeNotifyPolicy([]byte(`{"mode":"shadow","p3":"digest","noiseDedupeHours":12}`))
	if err != nil || p.ResolvedNotify != NotifyModeShadow || p.ResolvedNotifyFlapMin != 15 {
		t.Fatalf("eski blob: %+v %v", p, err)
	}
	p, _ = decodeNotifyPolicy([]byte(`{"resolvedNotify":"bogus","resolvedNotifyFlapMin":999}`))
	if p.ResolvedNotify != NotifyModeShadow || p.ResolvedNotifyFlapMin != 15 {
		t.Fatalf("bozuk: %+v", p)
	}
	raw, _ := json.Marshal(d)
	if !strings.Contains(string(raw), `"resolvedNotify":"shadow"`) || !strings.Contains(string(raw), `"resolvedNotifyFlapMin":15`) {
		t.Fatalf("JSON: %s", raw)
	}
	for _, c := range []struct {
		mode string
		min  int
		ok   bool
	}{{"shadow", 15, true}, {"enforce", 120, true}, {"off", 0, true}, {"", 15, true},
		{"enforce", 121, false}, {"shadow", -1, false}, {"maybe", 15, false}} {
		q := DefaultNotifyPolicy()
		q.ResolvedNotify, q.ResolvedNotifyFlapMin = c.mode, c.min
		if err := ValidateNotifyPolicy(q); (err == nil) != c.ok {
			t.Errorf("validate %q %d: %v", c.mode, c.min, err)
		}
	}
}

func TestResolvedNotifySQLBounds(t *testing.T) {
	from := time.Date(2026, 12, 5, 11, 0, 0, 0, time.UTC)
	type built struct {
		name string
		sql  string
		args []any
	}
	a, aa := resolvedProblemsSQL("id", from, from.Add(time.Hour))
	b, ba := resolvedSiblingsSQL("id", []string{"r1"}, from)
	c, ca := problemSendFactsSQL([]string{"p1"}, from)
	d, da := resolvedMarkersSQL(from)
	for _, x := range []built{{"cands", a, aa}, {"siblings", b, ba}, {"sends", c, ca}, {"markers", d, da}} {
		for _, frag := range []string{"LIMIT ?", "max_execution_time = 10", "toDateTime64(?, 9, 'UTC')"} {
			if !strings.Contains(x.sql, frag) {
				t.Errorf("%s: %q yok\n%s", x.name, frag, x.sql)
			}
		}
		if strings.Count(x.sql, "?") != len(x.args) {
			t.Errorf("%s: %d yer tutucu, %d argüman", x.name, strings.Count(x.sql, "?"), len(x.args))
		}
	}
	if !strings.Contains(a, "FROM problems FINAL") || !strings.Contains(a, "status = 'resolved'") {
		t.Errorf("cands:\n%s", a)
	}
	if !strings.Contains(c, "channel_kind NOT IN ('none', 'ignore', 'policy')") || !strings.Contains(c, "related_kind = 'problem'") {
		t.Errorf("gönderim sayımı gölge/sentetik satırları dışlamalı:\n%s", c)
	}
	if !strings.Contains(c, "channel_name != ?") || ca[1] != TeamMailResolvedChannel {
		t.Errorf("ekibin ÇÖZÜLDÜ maili açılış gönderimi sayılmamalı:\n%s", c)
	}
	if !strings.Contains(d, "channel_kind = 'policy'") {
		t.Errorf("markers:\n%s", d)
	}
}

func TestFoldResolvedReplay(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	send := resolvedProb("a", 10*time.Hour, 9*time.Hour, now) // P2 gitti → gönder; 3 sa sonra yeniden açıldı
	reopen := resolvedProb("b", 6*time.Hour, 5*time.Hour, now)
	p3 := resolvedProb("c", 10*time.Hour, 9*time.Hour, now)
	p3.Service = "svc-c"
	quiet := resolvedProb("d", 10*time.Hour, 9*time.Hour, now) // açılış gitmedi
	quiet.Service = "svc-d"
	pending := resolvedProb("e", time.Hour, 5*time.Minute, now) // karar anı gelmedi
	pending.Service = "svc-e"
	sends := map[string]ReplaySend{
		"a": {OK: 2, P2: 2}, "b": {OK: 1, P2: 1}, "c": {OK: 1, P3: 1}, "e": {OK: 1, P1: 1},
	}
	pol := DefaultNotifyPolicy()
	rep := FoldResolvedReplay([]Problem{reopen, send, p3, quiet, pending}, sends, pol, ProblemPriorityConfig{}, now)
	if rep.Mode != NotifyModeShadow || rep.FlapMin != 15 {
		t.Fatalf("kip: %+v", rep)
	}
	if rep.Resolved != 4 || rep.WouldSend != 2 || rep.Skips[ResolvedNotifyP3] != 1 || rep.Skips[ResolvedNotifyNotOpened] != 1 {
		t.Fatalf("sayılar: %+v", rep)
	}
	if rep.RelabelReopened != 1 || rep.ByPriority["P2"] != 2 {
		t.Fatalf("etiket / öncelik: %+v", rep)
	}
	var a *NotifyReplayResolvedItem
	for i := range rep.Items {
		if rep.Items[i].ID == "a" {
			a = &rep.Items[i]
		}
	}
	if a == nil || a.Verdict != ResolvedNotifySend || a.NextLabel != "YENİDEN BAŞLADI" {
		t.Fatalf("a: %+v", rep.Items)
	}
	// FoldNotifyReplay raporu bölümü taşır.
	full := FoldNotifyReplay(NotifyReplayInput{From: now.Add(-14 * 24 * time.Hour), To: now,
		Problems: []Problem{send}, Sends: sends, Policy: pol})
	if full.Resolved.WouldSend != 1 {
		t.Fatalf("replay resolved: %+v", full.Resolved)
	}
}

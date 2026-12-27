package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// p1RuleForTest — giriş kuralını açar, test bitince ayarı geri alır.
func p1RuleForTest(t *testing.T, old bool) {
	t.Helper()
	prevCfg, prevTracked := exceptionTriageCfg.Load(), exceptionP1Tracked.Load()
	t.Cleanup(func() { exceptionTriageCfg.Store(prevCfg); exceptionP1Tracked.Store(prevTracked) })
	c := chstore.DefaultExceptionTriage()
	c.P1OldRule = old
	setExceptionTriage(c)
	exceptionP1Tracked.Store(true)
}

func p1GateGroup(fp, typ string, occ uint64, age time.Duration, hour uint64) chstore.ExceptionGroup {
	now := time.Now()
	return chstore.ExceptionGroup{Fingerprint: fp, Type: typ, Service: "shop", State: chstore.ExStateNew,
		Occurrences: occ, FirstSeen: now.Add(-age).UnixNano(), LastSeen: now.UnixNano(), HourCount: hour}
}

const p1tDayDur = 24 * time.Hour

func TestExceptionPriorityGate(t *testing.T) {
	chronic := p1GateGroup("a", "java.io.IOException", 54812, 90*p1tDayDur, 20)
	prio := func(g chstore.ExceptionGroup) string { p, _ := exceptionPriority(g); return p }

	p1RuleForTest(t, false)
	p, reason, msg := exceptionPriorityMsg(chronic)
	if p != "P3" || !strings.HasPrefix(reason, "kronik · 54,812 toplam") || msg == nil || msg.K != exceptionChronicKey {
		t.Fatalf("kronik: %s %q %+v", p, reason, msg)
	}
	if got := prio(p1GateGroup("b", "java.io.IOException", 600, 2*p1tDayDur, 5)); got != "P1" {
		t.Errorf("yeni grup %s", got)
	}
	if got := prio(p1GateGroup("c", "java.io.IOException", 54812, 90*p1tDayDur, 900)); got != "P1" {
		t.Errorf("hızlanan grup %s", got)
	}
	stamped := chronic
	stamped.P1EntryAt, stamped.P1EntryBy = 1, chstore.ExP1New
	if got := prio(stamped); got != "P1" {
		t.Errorf("hatırlanan giriş %s", got)
	}

	// Kolon yokken ve eski kural açıkken bugünkü merdiven.
	exceptionP1Tracked.Store(false)
	if got := prio(chronic); got != "P1" {
		t.Errorf("kolon yokken %s", got)
	}
	exceptionP1Tracked.Store(true)
	cfg := currentExceptionTriage()
	cfg.P1OldRule = true
	setExceptionTriage(cfg)
	if got := prio(chronic); got != "P1" {
		t.Errorf("eski kuralda %s", got)
	}
}

// Kuralı açmak hiçbir grubu yükseltmez ve P2/P3'e dokunmaz: kanala ya da maile
// giden küme yalnız daralır, yükseltmede bildirim seli olamaz.
func TestExceptionPriorityGateOnlyLowers(t *testing.T) {
	p1RuleForTest(t, false)
	cfg, now := currentExceptionTriage(), time.Now()
	resolved := now.Add(-20 * p1tDayDur).UnixNano()
	n, lowered := 0, 0
	for _, occ := range []uint64{1, 99, 100, 499, 500, 2000, 90000} {
		for _, age := range []time.Duration{time.Minute, time.Hour, 6 * p1tDayDur, 12 * p1tDayDur, 90 * p1tDayDur} {
			for _, hour := range []uint64{0, 29, 400} {
				for _, quiet := range []time.Duration{0, 30 * time.Minute, 20 * time.Hour} {
					for _, st := range []string{chstore.ExStateNew, chstore.ExStateRegressed, chstore.ExStateAcknowledged} {
						g := chstore.ExceptionGroup{Fingerprint: "x", Type: "T", State: st, Occurrences: occ, HourCount: hour,
							LastSeen: now.Add(-quiet).UnixNano(), FirstSeen: now.Add(-quiet - age).UnixNano()}
						if st == chstore.ExStateRegressed {
							g.ResolvedAt, g.OccurrencesAtResolve = &resolved, 1
						}
						was, whyWas, _ := exceptionPriorityAtMsg(g, cfg, now)
						is, whyIs, _ := exceptionPriorityGated(g, cfg, now)
						n++
						if was == is && whyWas == whyIs {
							continue
						}
						lowered++
						if was != "P1" || is != "P3" {
							t.Fatalf("%+v: %s → %s", g, was, is)
						}
					}
				}
			}
		}
	}
	if lowered == 0 || lowered == n {
		t.Fatalf("matris ayırt etmiyor: %d/%d", lowered, n)
	}
}

func TestSplitInboxChronic(t *testing.T) {
	p1RuleForTest(t, false)
	rows := func() []InboxItem {
		return []InboxItem{
			exceptionToInbox(p1GateGroup("a", "java.io.IOException", 54812, 90*p1tDayDur, 20)),
			exceptionToInbox(p1GateGroup("b", "java.io.IOException", 600, 2*p1tDayDur, 5)),
			exceptionToInbox(p1GateGroup("c", "503", 54812, 90*p1tDayDur, 20)),
			{ID: "problem:1", Kind: "problem", Priority: "P1"},
		}
	}
	ids := func(items []InboxItem) string {
		var out []string
		for _, it := range items {
			out = append(out, it.ID)
		}
		return strings.Join(out, " ")
	}
	def := inboxKindsDefaultFor(false)
	for _, c := range []struct {
		status string
		kinds  []string
		want   string
		n      int
	}{
		{"open", def, "exception:b problem:1", 1}, // HTTP hataları varsayılanda kapalı: sayıya girmez
		{"open", inboxKindsAll, "exception:b problem:1", 2},
		{inboxStatusChronic, inboxKindsAll, "exception:a exception:c", 2},
		{"all", inboxKindsAll, "exception:a exception:b exception:c problem:1", 0},
	} {
		kept, n := splitInboxChronic(rows(), c.status, c.kinds)
		if ids(kept) != c.want || n != c.n {
			t.Errorf("%s: %q %d, beklenen %q %d", c.status, ids(kept), n, c.want, c.n)
		}
	}
	if inboxListKeyTail(false) == inboxListKeyTail(true) {
		t.Error("kural önbellek anahtarında değil")
	}
}

// inboxListKeyTail — liste ve rozet anahtarı, kural açık / kapalı.
func inboxListKeyTail(old bool) string {
	c := chstore.DefaultExceptionTriage()
	c.P1OldRule = old
	setExceptionTriage(c)
	key, _ := (&Server{}).inboxView(inboxBadgeQuery(""))
	return key + "|" + inboxCountKeyFor("", false)
}

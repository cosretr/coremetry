package chstore

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

var thinNow = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

// Silme koşulunun her parçası: kimliksiz satır, yüzde payı ve tutulacaklar
// listesi silinmez; ifade tek partition'a bağlıdır.
func TestThinDeleteSQL(t *testing.T) {
	q := thinDeleteSQL("spans_local", " ON CLUSTER `c`", "coremetry", "20261210", 10, "thin-x")
	for _, want := range []string{
		"ALTER TABLE `spans_local` ON CLUSTER `c` DELETE IN PARTITION ID '20261210' WHERE ",
		"trace_id != ''", "cityHash64(trace_id) % 100 >= 10",
		"cityHash64(trace_id) NOT IN (SELECT h FROM `coremetry`.trace_thin_keep WHERE day = toDate('2026-12-10') AND kind IN ('error', 'ref', 'slow'))",
		"'thin-x' != ''", "allow_nondeterministic_mutations = 1", "mutations_sync = 0",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("eksik %q\n%s", want, q)
		}
	}
	if strings.Contains(q, " OR ") {
		t.Errorf("koşullar yalnız AND ile bağlanmalı: %s", q)
	}
}

// Açık onay yoksa silme modu kaydedilmez (store'a hiç gidilmez).
func TestThinningOnNeedsConfirm(t *testing.T) {
	_, err := (&Store{}).SaveThinningSettings(context.Background(), ThinningSettings{Mode: ThinningModeOn, KeepPercent: 10, FullDays: 1})
	if !errors.Is(err, ErrThinningConfirm) {
		t.Fatalf("onaysız on reddedilmeli: %v", err)
	}
}

func TestThinNextPartition(t *testing.T) {
	parts := []string{"20261218", "20261217", "20261216", "20261215", "20261214", "20261118", "20261117", "20261101"}
	cfg := ThinningSettings{Mode: ThinningModeOn, KeepPercent: 10, FullDays: 1}
	next := func(days ...ThinRunDay) string {
		return thinNextPartition(parts, ThinRunState{Days: days}, cfg, 30, thinNow)
	}
	done := func(p string, pct int) ThinRunDay {
		return ThinRunDay{Partition: p, Percent: pct, Stage: thinStageDone}
	}
	if got := next(); got != "20261215" {
		t.Errorf("bugün, dün ve gelecek günler seçilmez: %q", got)
	}
	if got := next(done("20261215", 10)); got != "20261214" {
		t.Errorf("biten gün atlanır: %q", got)
	}
	if got := next(done("20261215", 5), done("20261214", 10)); got != "20261118" {
		t.Errorf("daha az tutulmuş güne dokunulmaz, sıradaki en yeni gün: %q", got)
	}
	if got := next(done("20261215", 20)); got != "20261215" {
		t.Errorf("yüzde düşünce gün yeniden incelir: %q", got)
	}
	if got := next(done("20261215", 10), done("20261214", 10), done("20261118", 10)); got != "" {
		t.Errorf("retention'ın son günü ve ötesi seçilmez: %q", got)
	}
	wait := ThinRunDay{Partition: "20261215", Percent: 10, Stage: thinStageFailed, NextAt: thinNow.Add(time.Hour).UnixMilli()}
	if got := next(wait); got != "20261214" {
		t.Errorf("geri çekilmedeki gün beklenir: %q", got)
	}
	wait.NextAt = thinNow.Add(-time.Hour).UnixMilli()
	if got := next(wait); got != "20261215" {
		t.Errorf("süresi dolan gün yeniden denenir: %q", got)
	}
	cfg.FullDays = 3
	if got := next(); got != "20261118" {
		t.Errorf("fullDays=3 → 20261214 hâlâ bütün: %q", got)
	}
}

func TestThinGuards(t *testing.T) {
	if thinCoverage(1000, 989) == "" || thinCoverage(1000, 990) != "" || thinCoverage(0, 0) != "" {
		t.Error("özet günün %99'unu kapsamıyorsa durmalı")
	}
	for _, c := range []struct {
		hosts, seen, variants uint64
		ok                    bool
	}{{4, 4, 1, true}, {4, 3, 1, false}, {4, 4, 2, false}, {4, 0, 0, true}} {
		if got := thinReplicaVerdict(c.hosts, c.seen, c.variants) == ""; got != c.ok {
			t.Errorf("replika eşitliği %+v: %v", c, got)
		}
	}
	d := ThinRunDay{Stage: thinStageDelete, IssuedAt: 5}
	for i := 1; i < thinMaxAttempts; i++ {
		thinFail(&d, "x", thinNow)
		if d.Stage != thinStageDelete || d.IssuedAt != 0 || d.NextAt <= thinNow.UnixMilli() {
			t.Fatalf("deneme %d: %+v", i, d)
		}
	}
	if thinFail(&d, "x", thinNow); d.Stage != thinStageFailed || d.NextAt != thinNow.Add(thinRetryFailed).UnixMilli() {
		t.Fatalf("hak bitince gün yarına kalır: %+v", d)
	}
}

// Parçalar günü boşluksuz kaplar, her parça sonrakine 10 dk taşar.
func TestThinChunks(t *testing.T) {
	from := time.Date(2026, 12, 9, 20, 3, 0, 0, time.UTC)
	to := from.Add(26 * time.Hour)
	cs := thinChunks(from, to, 30*time.Minute)
	if !cs[0][0].Equal(from.Truncate(5*time.Minute)) || cs[len(cs)-1][1].Before(to) {
		t.Fatalf("kapsam: %v … %v", cs[0], cs[len(cs)-1])
	}
	for i := 1; i < len(cs); i++ {
		if cs[i-1][1].Sub(cs[i][0]) != thinChunkOverlap {
			t.Fatalf("parça %d: %v %v", i, cs[i-1], cs[i])
		}
	}
}

func TestThinP99Scope(t *testing.T) {
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	if w, den := thinP99Scope(day, day.Add(23*time.Hour), 1_000_000, 1); den != 1 || strings.Contains(w, " IN (") {
		t.Errorf("küçük gün bütün okunur: %s / %d", w, den)
	}
	if w, den := thinP99Scope(day, day.Add(23*time.Hour), 2_300_000_000, 1); den < 5 || strings.Count(w, "toDateTime(") != 24 {
		t.Errorf("büyük gün 24 kova örneklemi: %s / %d", w, den)
	}
}

func TestThinFullSinceAndView(t *testing.T) {
	if at, _ := thinFullSince(ThinRunState{Days: []ThinRunDay{{Partition: "20261215", Stage: thinStageKeep}}}); !at.IsZero() {
		t.Errorf("silme başlamadan gün bütündür: %v", at)
	}
	st := ThinRunState{Note: "bekliyor", Days: []ThinRunDay{
		{Partition: "20261213", Stage: thinStageDone, Percent: 10, BytesBefore: 100, BytesAfter: 20},
		{Partition: "20261215", Stage: thinStageDelete, Percent: 5, RunID: "r", Targets: []string{"x"}},
		{Partition: "20261214", Stage: thinStageFailed, Err: "boom"},
	}}
	at, pct := thinFullSince(st)
	if !at.Equal(time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)) || pct != 5 {
		t.Errorf("bütün verinin başı: %v %d", at, pct)
	}
	v := thinRunView(st)
	if v.Days[0].Partition != "20261215" || v.Days[2].Partition != "20261213" || v.Active != "20261215" || v.DoneDays != 1 ||
		v.BytesSaved != 80 || v.LastError != "20261214: boom" || v.Days[0].RunID != "" || v.Days[0].Targets != nil || v.Note != "bekliyor" {
		t.Errorf("görünüm: %+v", v)
	}
	if !thinBusy(st, "2026-12-15") || thinBusy(st, "2026-12-13") {
		t.Error("yalnız işlenen gün meşgul")
	}
	if got := thinRunPrune(st.Days, []string{"20261214"}); len(got) != 2 {
		t.Errorf("düşen partition budanır, işlenen kalır: %+v", got)
	}
}

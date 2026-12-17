//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestCHSmokeReadsTraceThinningApply — GERÇEK ClickHouse'ta uçtan uca silme:
// yüzde payı, hatalı / yavaş / referanslı trace'ler kalır, sıradan trace'ler
// spans'ta ve trace indekslerinde birlikte gider; dün ve öbür günler, logs ve
// servis özeti değişmez. (Ad, chsmoke.sh'nin TestCHSmokeReads desenine girer.)
func TestCHSmokeReadsTraceThinningApply(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	now := time.Now().UTC()
	svc := fmt.Sprintf("smoke-thin-%d", now.UnixNano())
	today := now.Truncate(24 * time.Hour)
	old, yesterday := today.AddDate(0, 0, -5), today.AddDate(0, 0, -1)
	exec := func(q string) {
		t.Helper()
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("%v\n%.300s", err, q)
		}
	}
	num := func(q string) uint64 {
		t.Helper()
		var n uint64
		if err := st.conn.QueryRow(ctx, q).Scan(&n); err != nil {
			t.Fatalf("%v\n%.300s", err, q)
		}
		return n
	}
	// Gün boyu 5.760 trace × 2 span (kök + çocuk); her 100'de biri hatalı
	// (hata çocukta), her 197'de biri 50 kat yavaş.
	seed := func(day time.Time, pfx string) {
		exec(fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, parent_id, name, service_name, kind, time, duration, status_code)
			SELECT concat('%[1]s-', toString(intDiv(number, 2))), concat('%[1]s-', toString(number)),
			  if(number %% 2 = 0, '', concat('%[1]s-', toString(number - 1))), if(number %% 2 = 0, 'GET /thin', 'SELECT'), '%[2]s',
			  if(number %% 2 = 0, 'server', 'client'), toDateTime64(%[3]d + intDiv(number, 2) * 15, 9, 'UTC'),
			  if(intDiv(number, 2) %% 197 = 5, 50, 1) * 1000000,
			  if(number %% 2 = 1 AND intDiv(number, 2) %% 100 = 7, 'error', 'ok')
			FROM numbers(11520)`, pfx, svc, day.Unix()))
	}
	oldP, yP := svc+"-o", svc+"-y"
	seed(old, oldP)
	seed(yesterday, yP)
	// Gece yarısını aşan trace: hata ertesi günde, kök bu günde.
	exec(fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, parent_id, name, service_name, kind, time, duration, status_code) VALUES
		('%[1]s-mid', 'a', '', 'GET /thin', '%[2]s', 'server', toDateTime64(%[3]d, 9, 'UTC'), 60000000000, 'ok'),
		('%[1]s-mid', 'b', 'a', 'x', '%[2]s', 'client', toDateTime64(%[4]d, 9, 'UTC'), 1000000, 'error')`,
		oldP, svc, old.Add(24*time.Hour-5*time.Second).Unix(), old.Add(24*time.Hour+5*time.Second).Unix()))
	// Referanslı, sıradan bir trace: yüzde payına girmeyen birini seç.
	var ref string
	if err := st.conn.QueryRow(ctx, fmt.Sprintf(`SELECT concat('%s-', toString(number)) AS id FROM numbers(5760)
		WHERE cityHash64(id) %% 100 >= 10 AND number %% 100 != 7 AND number %% 197 != 5 LIMIT 1`, oldP)).Scan(&ref); err != nil {
		t.Fatal(err)
	}
	exec(fmt.Sprintf(`INSERT INTO cosre_interactions (trace_id, created_at) VALUES ('%s', now())`, ref))
	exec(fmt.Sprintf(`INSERT INTO logs (trace_id, service_name, time, body) SELECT concat('%s-', toString(number)), '%s', toDateTime64(%d, 9, 'UTC'), 'x' FROM numbers(500)`, oldP, svc, old.Unix()))

	if st.clusterMode() {
		time.Sleep(10 * time.Second) // tohum satırları replikalara yayılsın
	}
	summary := fmt.Sprintf(`SELECT toUInt64(countMerge(span_count_state)) FROM service_summary_5m WHERE service_name = '%s'`, svc)
	before := num(summary)

	// Önceki koşunun kaydı bu günleri "bitti" sayardı.
	if err := st.saveThinRun(ctx, ThinRunState{}); err != nil {
		t.Fatal(err)
	}
	// Deploy etkisi: incelme öncesi ham span'lerden, sonrası özetten — aynı cevap.
	dep := old.Add(6 * time.Hour)
	impBefore, err := st.ComputeDeployImpact(ctx, svc, "v1", dep.UnixNano(), 3600)
	if err != nil || impBefore.Before.Count == 0 || impBefore.After.Count == 0 {
		t.Fatalf("deploy etkisi (önce): %+v err=%v", impBefore, err)
	}
	run := func(percent int) ThinRunDay {
		t.Helper()
		if _, err := st.SaveThinningSettings(ctx, ThinningSettings{Mode: ThinningModeOn, KeepPercent: percent, FullDays: 1, ConfirmDelete: true}); err != nil {
			t.Fatal(err)
		}
		// Sunucu saat dilimi UTC değilse gün iki partition'a yayılır.
		want := map[string]bool{old.Format("20060102"): true, old.AddDate(0, 0, 1).Format("20060102"): true}
		var out ThinRunDay
		for start := time.Now(); time.Since(start) < 4*time.Minute; {
			if err := st.thinApplyTick(ctx, time.Now(), func() bool { return true }); err != nil {
				t.Fatal(err)
			}
			s, err := st.loadThinRun(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range s.Days {
				if d.Err != "" {
					t.Fatalf("%s: %s", d.Partition, d.Err)
				}
				if want[d.Partition] && d.Stage == thinStageDone && d.Percent == percent {
					delete(want, d.Partition)
					if d.SpansBefore > out.SpansBefore {
						out = d
					}
				}
			}
			if len(want) == 0 {
				return out
			}
			time.Sleep(50 * time.Millisecond)
		}
		s, _ := st.loadThinRun(ctx)
		t.Fatalf("gün bitmedi: %+v", s)
		return ThinRunDay{}
	}
	t.Cleanup(func() { _, _ = st.SaveThinningSettings(context.Background(), DefaultThinningSettings()) })

	check := func(percent int) {
		t.Helper()
		if st.clusterMode() { // her replika tek tek aynı sonucu taşımalı
			if got := num(`SELECT uniqExact(n, x) FROM (SELECT tcpPort(), getMacro('shard') AS sh, count() AS n, sum(cityHash64(span_id)) AS x
				FROM clusterAllReplicas('` + st.cfg.ClusterName + `', default.spans_local) GROUP BY ALL)`); got != 2 {
				t.Errorf("%%%d: iki shard'ın replikaları ayrışmış: %d farklı kopya", percent, got)
			}
		}
		expr := fmt.Sprintf(`concat('%s-', toString(number)) AS id, (cityHash64(id) %% 100 < %d) OR number %% 100 = 7 OR number %% 197 = 5 OR id = '%s' AS keep`, oldP, percent, ref)
		want := num(`SELECT countIf(keep) FROM (SELECT ` + expr + ` FROM numbers(5760))`)
		in := fmt.Sprintf(`trace_id LIKE '%s-%%' AND trace_id NOT LIKE '%%-mid'`, oldP)
		if got := num(`SELECT uniqExact(trace_id) FROM spans WHERE ` + in); got != want {
			t.Errorf("%%%d: spans'ta %d trace, beklenen %d", percent, got, want)
		}
		if got := num(`SELECT count() FROM spans WHERE ` + in); got != want*2 {
			t.Errorf("%%%d: trace'ler bütün kalmalı: %d span, beklenen %d", percent, got, want*2)
		}
		wrong := num(`SELECT count() FROM (SELECT ` + expr + ` FROM numbers(5760)) WHERE keep AND id NOT IN (SELECT trace_id FROM spans WHERE ` + in + `)`)
		if wrong != 0 {
			t.Errorf("%%%d: tutulması gereken %d trace silindi", percent, wrong)
		}
		for _, mv := range []string{"trace_summary_5m", "trace_service_index_5m", "trace_id_ts"} {
			if got := num(`SELECT uniqExact(trace_id) FROM ` + mv + ` WHERE ` + in); got != want {
				t.Errorf("%%%d: %s'te %d trace, beklenen %d", percent, mv, got, want)
			}
		}
		if got := num(`SELECT count() FROM spans WHERE trace_id = '` + oldP + `-mid'`); got != 2 {
			t.Errorf("gece yarısını aşan hatalı trace bütün kalmalı: %d span", got)
		}
		if got := num(`SELECT count() FROM spans WHERE startsWith(trace_id, '` + yP + `')`); got != 11520 {
			t.Errorf("dün bütün kalmalı: %d span", got)
		}
		if got := num(`SELECT count() FROM logs WHERE service_name = '` + svc + `'`); got != 500 {
			t.Errorf("loglar değişmemeli: %d", got)
		}
		if got := num(summary); got != before {
			t.Errorf("servis özeti değişmemeli: %d → %d", before, got)
		}
	}

	d := run(10)
	check(10)
	if d.SpansAfter == 0 || d.SpansAfter >= d.SpansBefore {
		t.Errorf("önce / sonra ölçülmeli: %+v", d)
	}
	if full, pct, err := st.TraceFullSince(ctx); err != nil || pct != 10 || full.Before(old) || full.After(yesterday) {
		t.Errorf("bütün verinin başlangıcı: %v %%%d err=%v", full, pct, err)
	}
	imp, err := st.ComputeDeployImpact(ctx, svc, "v1", dep.UnixNano(), 3600)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		n         string
		got, want float64
	}{
		{"önce hata oranı", imp.Before.ErrorRate, impBefore.Before.ErrorRate}, {"sonra hata oranı", imp.After.ErrorRate, impBefore.After.ErrorRate},
		{"önce adet", float64(imp.Before.Count), float64(impBefore.Before.Count)}, {"sonra adet", float64(imp.After.Count), float64(impBefore.After.Count)},
		{"önce ortalama", imp.Before.AvgMs, impBefore.Before.AvgMs}, {"sonra p99", imp.After.P99Ms, impBefore.After.P99Ms},
	} {
		if d := c.got - c.want; d > 0.05*c.want+0.001 || d < -0.05*c.want-0.001 {
			t.Errorf("deploy etkisi %s: %v, inceltme öncesi %v", c.n, c.got, c.want)
		}
	}
	// Yüzde düşünce saklı listeyle yeniden inceltilir; önemliler yine kalır.
	if d = run(5); d.SpansBefore < 9000 {
		t.Errorf("ilk boyut korunmalı: %+v", d)
	}
	check(5)
	// Yüzde artınca bitmiş güne dokunulmaz.
	if _, err := st.SaveThinningSettings(ctx, ThinningSettings{Mode: ThinningModeOn, KeepPercent: 20, FullDays: 1, ConfirmDelete: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.thinApplyTick(ctx, time.Now(), func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	check(5)
}

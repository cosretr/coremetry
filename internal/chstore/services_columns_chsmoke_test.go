//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/rollout"
)

// TestCHSmokeServicesColumns — 2026-12-18: Services listesinin Problem /
// Son deploy sütunlarının okumaları GERÇEK ClickHouse'ta (yalnız metin
// olarak denetlenmişlerdi):
//   - GetOpenProblemCountsByService (openProblemCountsSQL + Go'da öncelik):
//     açık + onaylı sayılır, çözülmüş sayılmaz; servis başına en yüksek
//     öncelik;
//   - ServicesWorkloads (servicesWorkloadsSQL, LIMIT n BY service_name,
//     ORDER BY max(bucket)): 55 iş yüklü servis 50'de kesilir, en eski
//     beşi düşer;
//   - LatestRolloutsForWorkloads (v1) / LatestRolloutV2ForWorkloads (v2):
//     iş yükü başına en son rollout; servis başına en son olan doğru imaj
//     tag'i ve başlangıçla; istenmeyen iş yükünün rollout'u dönmez;
//     rollout'suz servis boş kalır.
func TestCHSmokeServicesColumns(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	stamp := time.Now().UnixNano()
	checkout := fmt.Sprintf("checkout-%d", stamp)
	login := fmt.Sprintf("login-api-%d", stamp)
	cart := fmt.Sprintf("cart-%d", stamp)     // yalnız çözülmüş Problem; rollout'suz iş yükü
	search := fmt.Sprintf("search-%d", stamp) // hiçbir şey yok
	now := time.Now().UTC().Truncate(time.Second)

	t.Run("open problem counts", func(t *testing.T) {
		resolvedAt := now.Add(-time.Minute).UnixNano()
		seed := []Problem{
			{ID: fmt.Sprintf("p1-%d", stamp), RuleID: "smoke-err", RuleName: "errors", Severity: "critical", Service: checkout,
				Metric: "error_rate", Value: 100, Threshold: 10, Comparator: ">", Status: "open", StartedAt: now.Add(-20 * time.Minute).UnixNano()},
			{ID: fmt.Sprintf("p2-%d", stamp), RuleID: "smoke-lat", RuleName: "latency", Severity: "warning", Service: checkout,
				Metric: "p99_ms", Value: 12, Threshold: 10, Comparator: ">", Status: "acknowledged", StartedAt: now.Add(-10 * time.Minute).UnixNano()},
			{ID: fmt.Sprintf("p3-%d", stamp), RuleID: "smoke-lat", RuleName: "latency", Severity: "warning", Service: login,
				Metric: "p99_ms", Value: 12, Threshold: 10, Comparator: ">", Status: "open", StartedAt: now.Add(-5 * time.Minute).UnixNano()},
			{ID: fmt.Sprintf("p4-%d", stamp), RuleID: "smoke-err", RuleName: "errors", Severity: "critical", Service: cart,
				Metric: "error_rate", Value: 100, Threshold: 10, Comparator: ">", Status: "resolved",
				StartedAt: now.Add(-30 * time.Minute).UnixNano(), ResolvedAt: &resolvedAt},
		}
		for _, p := range seed {
			if err := st.UpsertProblem(ctx, p); err != nil {
				t.Fatalf("problem tohumu %s: %v", p.ID, err)
			}
		}
		counts, err := st.GetOpenProblemCountsByService(ctx)
		if err != nil {
			t.Fatalf("GetOpenProblemCountsByService: %v", err)
		}
		cfg, nowNs := CurrentProblemPriority(), time.Now().UnixNano()
		worst := func(ps ...Problem) string {
			best := ""
			for _, p := range ps {
				prio, _ := computePriority(p, nowNs, cfg)
				if best == "" || ProblemPriorityRank(prio) < ProblemPriorityRank(best) {
					best = prio
				}
			}
			return best
		}
		want := map[string]OpenProblemCounts{
			checkout: {Critical: 1, Warning: 1, WorstPriority: worst(seed[0], seed[1])},
			login:    {Warning: 1, WorstPriority: worst(seed[2])},
		}
		for svc, w := range want {
			if got := counts[svc]; got != w {
				t.Errorf("%s: %+v, istenen %+v", svc, got, w)
			}
		}
		for _, svc := range []string{cart, search} {
			if got, ok := counts[svc]; ok {
				t.Errorf("%s sayılmamalı: %+v", svc, got)
			}
		}
		if counts[checkout].WorstPriority == "" || counts[login].WorstPriority == "" {
			t.Errorf("öncelik boş: %+v / %+v", counts[checkout], counts[login])
		}
		t.Logf("checkout=%+v login-api=%+v", counts[checkout], counts[login])
	})

	// İş yükleri: checkout 1, login-api 55 (bucket i dakika; en eski 5'i
	// LIMIT 50 BY'da düşer), cart 1 (rollout'u yok).
	const cluster, ns = "prod-a", "shop"
	coWL := fmt.Sprintf("checkout-web-%d", stamp)
	cartWL := fmt.Sprintf("cart-web-%d", stamp)
	loginWL := func(i int) string { return fmt.Sprintf("login-api-%d-%02d", stamp, i) }
	orphanWL := fmt.Sprintf("orphan-%d", stamp)
	base := now.Add(-2 * time.Hour).Truncate(time.Minute)
	activity := func(svc, wlExpr string, rowsN int, bucketBase time.Time) {
		t.Helper()
		q := fmt.Sprintf(`INSERT INTO workload_revision_activity_1m
			(bucket, cluster, k8s_namespace, workload, workload_kind, revision, service_name, image, image_tag,
			 span_count_state, first_seen_state, last_seen_state)
			SELECT toStartOfMinute(toDateTime64(%[1]d + number * 60, 9, 'UTC')), '%[2]s', '%[3]s', %[4]s, 'Deployment', 'rs-1', '%[5]s',
			       'reg/app', 'v1', countState(toUInt64(1)), minState(toDateTime64(%[1]d + number * 60, 9, 'UTC')),
			       maxState(toDateTime64(%[1]d + number * 60, 9, 'UTC'))
			FROM numbers(%[6]d)
			GROUP BY number`, bucketBase.Unix(), cluster, ns, wlExpr, svc, rowsN)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("aktivite tohumu %s: %v", svc, err)
		}
	}
	activity(checkout, "'"+coWL+"'", 1, base)
	activity(cart, "'"+cartWL+"'", 1, base)
	activity(login, fmt.Sprintf("concat('login-api-%d-', leftPad(toString(number), 2, '0'))", stamp), 55, base)

	wFrom, rFrom := now.Add(-24*time.Hour), now.Add(-7*24*time.Hour)
	names := []string{cart, checkout, login, search}
	var keys []rollout.Key
	owners := map[rollout.Key]string{}
	t.Run("services workloads", func(t *testing.T) {
		var refs []ServiceWorkloadRef
		deadline := time.Now().Add(20 * time.Second)
		for {
			var err error
			refs, err = st.ServicesWorkloads(ctx, names, wFrom, now.Add(time.Minute))
			if err != nil {
				t.Fatalf("ServicesWorkloads: %v", err)
			}
			if len(refs) >= 52 || time.Now().After(deadline) {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		bySvc := map[string][]string{}
		for _, r := range refs {
			if r.Cluster != cluster || r.Namespace != ns {
				t.Errorf("beklenmeyen küme/ns: %+v", r)
			}
			bySvc[r.Service] = append(bySvc[r.Service], r.Workload)
			k := rollout.Key{ClusterID: r.Cluster, Namespace: r.Namespace, Workload: r.Workload}
			keys = append(keys, k)
			owners[k] = r.Service
		}
		if got := bySvc[checkout]; len(got) != 1 || got[0] != coWL {
			t.Errorf("checkout iş yükleri: %v", got)
		}
		if got := bySvc[cart]; len(got) != 1 || got[0] != cartWL {
			t.Errorf("cart iş yükleri: %v", got)
		}
		if got := bySvc[search]; len(got) != 0 {
			t.Errorf("search iş yükü dönmemeli: %v", got)
		}
		lw := bySvc[login]
		if len(lw) != 50 {
			t.Fatalf("login-api: 50 iş yükü (LIMIT BY) beklendi, %d", len(lw))
		}
		// Servis içinde en son bucket önce: 54, 53, …, 5.
		for i, w := range lw {
			if want := loginWL(54 - i); w != want {
				t.Fatalf("login-api sıra %d: %s, istenen %s (liste %v)", i, w, want, lw)
			}
		}
	})

	// Rollout'lar: checkout eski v1 (3 g) + yeni v2 (1 sa); login-api
	// 54'te l2 (2 sa), 53'te eski l1 (5 g) + yeni l3 (30 dk) → servis için l3;
	// istenmeyen iş yükünde daha yeni bir rollout (dönmemeli).
	type seedRollout struct {
		wl  string
		at  time.Time
		tag string
		gen uint64
	}
	seeds := []seedRollout{
		{coWL, now.Add(-72 * time.Hour), "v1", 1},
		{coWL, now.Add(-time.Hour), "v2", 2},
		{loginWL(54), now.Add(-2 * time.Hour), "l2", 1},
		{loginWL(53), now.Add(-120 * time.Hour), "l1", 1},
		{loginWL(53), now.Add(-30 * time.Minute), "l3", 2},
		{orphanWL, now.Add(-10 * time.Minute), "x9", 1},
	}
	wantSvc := map[string]seedRollout{checkout: seeds[1], login: seeds[4]}
	incarnation := now.Add(-30 * 24 * time.Hour)
	var v1 []rollout.Rollout
	var v2ev []rollout.V2Event
	for _, s := range seeds {
		v1 = append(v1, rollout.Rollout{
			ClusterID: cluster, Namespace: ns, Workload: s.wl, Kind: "Deployment", Revision: "rs-" + s.tag,
			StartedAt: s.at, Status: rollout.StatusCompleted, Image: "reg/app", ImageTag: s.tag,
			CompletedAt: s.at.Add(2 * time.Minute), DetectedBy: "spans",
		})
		w := time.Now().UTC()
		v2ev = append(v2ev, rollout.V2Event{
			ClusterID: cluster, Namespace: ns, WorkloadKind: "Deployment", Workload: s.wl,
			IncarnationAt: incarnation, Generation: s.gen, StartedAt: s.at,
			Status: rollout.V2StatusSucceeded, ChangeType: rollout.V2ChangeRollout, NewRevision: "rs-" + s.tag,
			Images: []string{"reg/app:" + s.tag}, SucceededAt: s.at.Add(2 * time.Minute), FinishedAt: s.at.Add(2 * time.Minute),
			UpdatedAt: w, Version: uint64(w.UnixNano()),
		})
	}
	if err := st.RolloutUpsert(ctx, v1); err != nil {
		t.Fatalf("v1 tohumu: %v", err)
	}
	if err := st.RolloutV2WriteEvents(ctx, v2ev); err != nil {
		t.Fatalf("v2 tohumu: %v", err)
	}
	// İstenmeyen iş yükü de anahtar listesinde DEĞİL; checkout + login-api +
	// cart anahtarları sorulur.
	sources := []struct {
		name string
		read func(context.Context, []rollout.Key, time.Time, time.Time) ([]RolloutRow, error)
	}{
		{"v1", st.LatestRolloutsForWorkloads},
		{"v2", st.LatestRolloutV2ForWorkloads},
	}
	for _, src := range sources {
		t.Run("last deploy "+src.name, func(t *testing.T) {
			if len(keys) == 0 {
				t.Skip("iş yükü yok (önceki alt test düştü)")
			}
			var rows []RolloutRow
			deadline := time.Now().Add(20 * time.Second) // async insert
			for {
				var err error
				rows, err = src.read(ctx, keys, rFrom, now.Add(time.Minute))
				if err != nil {
					t.Fatalf("%s okuma: %v", src.name, err)
				}
				if len(rows) >= 3 || time.Now().After(deadline) {
					break
				}
				time.Sleep(500 * time.Millisecond)
			}
			perWL := map[string]RolloutRow{}
			for _, r := range rows {
				if _, dup := perWL[r.Workload]; dup {
					t.Errorf("iş yükü başına tek satır beklendi: %s", r.Workload)
				}
				perWL[r.Workload] = r
				if r.Workload == orphanWL {
					t.Errorf("istenmeyen iş yükü döndü: %+v", r.Rollout)
				}
			}
			if len(perWL) != 3 {
				t.Errorf("3 iş yükü satırı beklendi (checkout-web, login 54, login 53), %d: %v", len(perWL), rolloutWorkloadNames(perWL))
			}
			// Servis başına en son (api.servicesLatestRollout'un kuralı).
			bySvc := map[string]RolloutRow{}
			for _, r := range rows {
				svc := owners[rollout.Key{ClusterID: r.ClusterID, Namespace: r.Namespace, Workload: r.Workload}]
				if cur, ok := bySvc[svc]; !ok || r.StartedAt.After(cur.StartedAt) {
					bySvc[svc] = r
				}
			}
			for svc, w := range wantSvc {
				got, ok := bySvc[svc]
				if !ok {
					t.Errorf("%s: rollout yok", svc)
					continue
				}
				if got.Workload != w.wl || got.ImageTag != w.tag || !got.StartedAt.Equal(w.at) {
					t.Errorf("%s: %s tag=%s başlangıç=%s, istenen %s tag=%s başlangıç=%s",
						svc, got.Workload, got.ImageTag, got.StartedAt.UTC(), w.wl, w.tag, w.at)
				}
			}
			for _, svc := range []string{cart, search} {
				if got, ok := bySvc[svc]; ok {
					t.Errorf("%s rollout'suz olmalı: %+v", svc, got.Rollout)
				}
			}
		})
	}
}

func rolloutWorkloadNames(m map[string]RolloutRow) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

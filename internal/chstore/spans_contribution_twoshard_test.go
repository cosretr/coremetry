//go:build chsmoke && chtwoshard

package chstore

// spans_contribution_twoshard_test.go — explore-ab S7: GROUPING SETS +
// grouping() + dış alt sorguda pencere toplamı iki parçalı kümede tek düğümle
// AYNI cevabı verir. Koşu: scripts/chtwoshard.sh.

import (
	"context"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

func TestTwoShardSpansContributionEqualsSingleNode(t *testing.T) {
	single, cluster := twoShardStores(t)
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Second)
	defer cancel()
	ctx = clickhouse.Context(ctx, clickhouse.WithSettings(clickhouse.Settings{"distributed_foreground_insert": 1}))
	groupingSetsRefused.Store(false)
	at := time.Now().UTC().Truncate(time.Minute).Add(-5 * time.Minute)
	read := func(st *Store, measure string, diff bool) SpansContributionResult {
		t.Helper()
		q := SpansContributionQuery{Measure: measure, SpansCompareQuery: SpansCompareQuery{
			Filters: []FilterExpr{eq("tenant.id", tenants[st])}, From: at.Add(-15 * time.Minute), To: at.Add(time.Minute)}}
		if diff {
			q.A, q.B = []FilterExpr{eq("cluster", "east-1")}, []FilterExpr{eq("cluster", "west-2")}
		}
		res, err := st.QuerySpansContribution(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		checkContributionSums(t, measure, res)
		return res
	}
	for _, st := range []*Store{single, cluster} {
		tenants[st] = seedContribution(t, ctx, st, at, 4000)
	}
	sameContribution(t, "süre", read(single, ContributionDuration, true), read(cluster, ContributionDuration, true))
	// Bilinen cluster adları varken cluster boyutu bir ifadedir (kolon değil).
	prev := knownClusters.Load()
	t.Cleanup(func() { knownClusters.Store(prev) })
	SetKnownClusters([]string{"east-1", "west-2"})
	sameContribution(t, "cluster kuralı", read(single, ContributionDuration, true), read(cluster, ContributionDuration, true))
	// Eşik (TDigest) parçalardan birleşince birkaç kayıt oynar: toplam denetimi yeter.
	read(cluster, ContributionSlow, true)
	read(cluster, ContributionSlow, false)
	if groupingSetsRefused.Load() {
		t.Error("küme GROUPING SETS sorgusunu reddetti: beş ayrı sorgu koştu")
	}
}

var tenants = map[*Store]string{}

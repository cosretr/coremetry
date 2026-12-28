//go:build chsmoke && chtwoshard

package chstore

// spans_compare_twoshard_test.go — explore-ab S4: karşılaştırma okuması iki
// parçalı kümede tek düğümle AYNI cevabı verir (pencere işlevi, LIMIT BY ve
// WITH TOTALS Distributed tablo üstünde).
// Koşu: scripts/chtwoshard.sh.

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

func TestTwoShardSpansCompareEqualsSingleNode(t *testing.T) {
	single, cluster := twoShardStores(t)
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Second)
	defer cancel()
	ctx = clickhouse.Context(ctx, clickhouse.WithSettings(clickhouse.Settings{"distributed_foreground_insert": 1}))
	at := time.Now().UTC().Truncate(time.Minute).Add(-5 * time.Minute)
	tenant := fmt.Sprintf("two-%d", time.Now().UnixNano())
	for _, st := range []*Store{single, cluster} {
		seedCompareCardinality(t, ctx, st, tenant, 60_000, 20_000, at)
	}
	var shards uint64
	if err := cluster.conn.QueryRow(ctx, `SELECT uniqExact(_shard_num) FROM spans WHERE time >= ? AND hasAll(attr_values, [?, 'big'])`, at.Add(-time.Hour), tenant).Scan(&shards); err != nil || shards != 2 {
		t.Fatalf("en büyük grup iki parçaya bölünmeli: %d %v", shards, err)
	}
	base := SpansCompareQuery{Filters: []FilterExpr{eq("tenant.id", tenant)}, A: []FilterExpr{eq("cluster", "east-1")}, B: []FilterExpr{eq("cluster", "west-2")},
		From: at.Add(-15 * time.Minute), To: at.Add(time.Minute)}
	for _, c := range []struct {
		name string
		keys []string
		b    bool
	}{
		{"çok değerli, iki taraf", []string{"request.key", "service.name"}, true},
		// Parça anahtarı service_name: bu grupların durumu iki parçadan birleşir.
		{"parçalara bölünen grup", []string{"request.key"}, true},
		{"tek nüfus", []string{"service.name"}, false},
		{"bölmesiz", nil, true},
	} {
		q := base
		q.Keys = c.keys
		if !c.b {
			q.B = nil
		}
		one, err := single.QuerySpansCompare(ctx, q)
		if err != nil {
			t.Fatalf("%s tek düğüm: %v", c.name, err)
		}
		two, err := cluster.QuerySpansCompare(ctx, q)
		if err != nil {
			t.Fatalf("%s küme: %v", c.name, err)
		}
		if len(c.keys) > 0 {
			checkCompareSums(t, c.name+" (küme)", two)
		}
		if d := compareDiff(one, two); d != "" {
			t.Errorf("%s: %s", c.name, d)
		}
		t.Logf("%s: %d satır, %d grup", c.name, len(two.Rows), two.Total.Groups)
	}

	// Bellek sınırı kümede de hatadır, yarım liste değil.
	q := base
	q.Keys = []string{"request.key"}
	p, err := buildComparePlan(q, cluster.hasOpGroupCol, false, "max_memory_usage = 3000000, max_untracked_memory = 1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cluster.compareCandidates(ctx, p); !isMemoryLimitErr(err) {
		t.Errorf("bellek sınırı: %v", err)
	}
}

// compareDiff — toplanabilir ölçüler birebir, yüzdelik TDigest birleşme sırası
// payıyla (%2).
func compareDiff(a, b SpansCompareResult) string {
	if len(a.Rows) != len(b.Rows) || (a.Others == nil) != (b.Others == nil) {
		return fmt.Sprintf("%d ve %d satır, Diğer %v ve %v", len(a.Rows), len(b.Rows), a.Others != nil, b.Others != nil)
	}
	side := func(what string, x, y *SpansCompareSide) string {
		if (x == nil) != (y == nil) {
			return what + ": taraf eksik"
		}
		if x == nil {
			return ""
		}
		if x.Stored != y.Stored || x.Errors != y.Errors || math.Abs(x.DurationMs-y.DurationMs) > 1e-6 {
			return fmt.Sprintf("%s: %+v ve %+v", what, *x, *y)
		}
		for i, v := range []*float64{x.P50Ms, x.P95Ms, x.P99Ms} {
			w := []*float64{y.P50Ms, y.P95Ms, y.P99Ms}[i]
			if (v == nil) != (w == nil) || (v != nil && math.Abs(*v-*w) > 0.02**v+1e-9) {
				return fmt.Sprintf("%s yüzdelik %d: %v ve %v", what, i, v, w)
			}
		}
		return ""
	}
	both := func(what string, xa, ya SpansCompareSide, xb, yb *SpansCompareSide) string {
		if d := side(what+" A", &xa, &ya); d != "" {
			return d
		}
		return side(what+" B", xb, yb)
	}
	for i := range a.Rows {
		x, y := a.Rows[i], b.Rows[i]
		if strings.Join(x.Key, "\x00") != strings.Join(y.Key, "\x00") || x.Class != y.Class {
			return fmt.Sprintf("satır %d: %v/%s ve %v/%s", i, x.Key, x.Class, y.Key, y.Class)
		}
		if d := both(fmt.Sprint(x.Key), x.A, y.A, x.B, y.B); d != "" {
			return d
		}
	}
	if a.Others != nil {
		if d := both("Diğer", a.Others.A, b.Others.A, a.Others.B, b.Others.B); d != "" {
			return d
		}
	}
	return both("toplam", a.Total.A, b.Total.A, a.Total.B, b.Total.B)
}

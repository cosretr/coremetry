//go:build chsmoke && chtwoshard

package chstore

// spanmetric_topn_twoshard_test.go — sorgu güvenilirliği FAZ 1: iki aşamalı
// ilk-N'in iki shard'lı kümede tek node ile AYNI sonucu verdiğinin kanıtı.
//
// Prod dağıtık kipte koşar (spans_local + Distributed `spans`, MV'ler shard
// başına). Aşama 1'in grup başı agregatı ve pencere fonksiyonu Distributed
// tablo üstünde koşar (shard'lar kısmi agregat, başlatıcı birleştirir); aşama
// 2'nin ilk-N kümesi alt sorgu değil literal küme — GLOBAL IN gerekmez. Bu
// test aynı veriyi hem tek node'a hem iki shard'a yazar ve aynı çağrıları
// karşılaştırır.
//
// Kurulum ve koşu: scripts/chtwoshard.sh (geçici docker compose projesi; tek
// node + iki shard + gömülü Keeper; bitince yalnız kendi konteyner/ağ/birimini
// siler). Ortak test kümesine ve geliştirme CH'sine dokunmaz.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/cilcenk/coremetry/internal/config"
)

func twoShardStores(t *testing.T) (single, cluster *Store) {
	t.Helper()
	sAddr, cAddr, name := os.Getenv("CH_SINGLE_ADDR"), os.Getenv("CH_SHARD_ADDR"), os.Getenv("CH_CLUSTER")
	if sAddr == "" || cAddr == "" || name == "" {
		t.Skip("CH_SINGLE_ADDR / CH_SHARD_ADDR / CH_CLUSTER verilmedi — scripts/chtwoshard.sh")
	}
	restoreCompilerGlobals(t)
	var err error
	if single, err = New(config.CHConfig{Addr: sAddr, Database: "default", DialTimeout: "10s"}, config.RetentionConfig{}); err != nil {
		t.Fatalf("tek node şeması: %v", err)
	}
	if cluster, err = New(config.CHConfig{Addr: cAddr, Database: "default", DialTimeout: "10s", ClusterName: name}, config.RetentionConfig{}); err != nil {
		t.Fatalf("küme şeması: %v", err)
	}
	return single, cluster
}

// twoShardSeed — kesme senaryosu (t1), hata oranı (t2) ve p95 (t3) verisi;
// kümede Distributed tabloya EŞZAMANLI yazılır. spans'ın shard anahtarı
// cityHash64(service_name) (cluster.go defaultShardPolicy): service.name
// kırılımında her grup TEK shard'da durur. Dağıtık birleştirmeyi gerçekten
// sınamak için aşağıdaki "bölünen grup" vakaları shard anahtarı OLMAYAN
// tenant.id ile gruplar — her kiracının servisleri iki shard'a dağılır.
func twoShardSeed(t *testing.T, ctx context.Context, st *Store, endUnix int64) {
	t.Helper()
	ctx = clickhouse.Context(ctx, clickhouse.WithSettings(clickhouse.Settings{"distributed_foreground_insert": 1}))
	cols := "(trace_id, span_id, name, service_name, time, duration, status_code, attr_keys, attr_values, res_keys, res_values)"
	qs := []string{
		fmt.Sprintf(`INSERT INTO spans %s SELECT hex(number), hex(number), 'op', concat('a', leftPad(toString(number + 1), 5, '0')),
			toDateTime64(%d - 1800, 9, 'UTC'), 1000000, 'ok', ['tenant.id'], ['t1'], [], [] FROM numbers(60000)`, cols, endUnix),
		fmt.Sprintf(`INSERT INTO spans %s SELECT hex(number + 1000000), hex(number + 1000000), 'op', 'zzz-big',
			toDateTime64(%d - 3540 + (number %% 3480), 9, 'UTC'), 1000000, 'ok', ['tenant.id'], ['t1'], [], [] FROM numbers(100000)`, cols, endUnix),
	}
	ins := func(svc, tenant string, n, durMs, errs int) {
		qs = append(qs, fmt.Sprintf(`INSERT INTO spans %[7]s SELECT concat('%[1]s', toString(number)), concat('%[1]s', toString(number)), 'op', '%[1]s',
			toDateTime64(%[2]d, 9, 'UTC'), %[3]d * 1000000, if(number < %[4]d, 'error', 'ok'), ['tenant.id'], ['%[5]s'], [], [] FROM numbers(%[6]d)`,
			svc, endUnix-1800, durMs, errs, tenant, n, cols))
	}
	ins("e-hi", "t2", 100, 5, 50)
	ins("e-low", "t2", 200, 5, 2)
	ins("e-solo", "t2", 1, 5, 1)
	for i := 0; i < 60; i++ {
		ins(fmt.Sprintf("e-noise-%02d", i), "t2", 1, 5, 0)
	}
	ins("p-big", "t3", 30, 100, 0)
	ins("p-b", "t3", 25, 50, 0)
	ins("p-a", "t3", 25, 10, 0)
	ins("p-solo", "t3", 1, 5000, 0)
	for _, q := range qs {
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
}

// topNView — karşılaştırılan yüz (kaynak dahil: iki tarafta da aynı yol).
type topNView struct {
	Series        []SpanMetricSeries
	Others        []SpanMetricPoint
	Total         int
	OthersGroups  int
	BelowMinCalls int
	MinCalls      int
	Exact         bool
	Capped        bool
	RankBy        string
	Source        string
	OthersReason  string
}

func viewOf(r SpanMetricTopN) topNView {
	return topNView{r.Series, r.Others, r.Total, r.OthersGroups, r.BelowMinCalls, r.MinCalls, r.Exact, r.Capped, r.RankBy, r.Source, r.OthersReason}
}

func TestTwoShardSpanMetricTopNEqualsSingleNode(t *testing.T) {
	single, cluster := twoShardStores(t)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()
	end := time.Now().UTC().Truncate(time.Minute)
	twoShardSeed(t, ctx, single, end.Unix())
	twoShardSeed(t, ctx, cluster, end.Unix())

	var n uint64
	if err := cluster.conn.QueryRow(ctx, `SELECT count() FROM clusterAllReplicas(?, currentDatabase(), spans_local) WHERE hostName() != ''`,
		os.Getenv("CH_CLUSTER")).Scan(&n); err != nil {
		t.Fatalf("küme satır sayısı: %v", err)
	}
	var perShard []uint64
	if err := cluster.conn.QueryRow(ctx, `SELECT groupArray(c) FROM (SELECT hostName() h, count() c FROM clusterAllReplicas(?, currentDatabase(), spans_local) GROUP BY h ORDER BY h)`,
		os.Getenv("CH_CLUSTER")).Scan(&perShard); err != nil {
		t.Fatalf("shard dağılımı: %v", err)
	}
	t.Logf("küme: toplam %d satır, shard başına %v", n, perShard)
	if len(perShard) != 2 || perShard[0] == 0 || perShard[1] == 0 {
		t.Fatalf("veri iki shard'a bölünmeli: %v", perShard)
	}
	// Bölünen grup: tenant.id shard anahtarı değil — her kiracının satırı iki
	// shard'da da olmalı, yoksa aşağıdaki vakalar dağıtık birleştirmeyi sınamaz.
	var split [][]uint64
	if err := cluster.conn.QueryRow(ctx, `SELECT groupArray(cs) FROM (
			SELECT h, [countIf(tn = 't1'), countIf(tn = 't2'), countIf(tn = 't3')] AS cs
			FROM (SELECT hostName() AS h, attr_values[indexOf(attr_keys, 'tenant.id')] AS tn
			      FROM clusterAllReplicas(?, currentDatabase(), spans_local))
			GROUP BY h ORDER BY h)`, os.Getenv("CH_CLUSTER")).Scan(&split); err != nil {
		t.Fatalf("kiracı başına shard dağılımı: %v", err)
	}
	t.Logf("kiracı (t1,t2,t3) satırı shard başına: %v", split)
	if len(split) != 2 {
		t.Fatalf("iki shard beklenir: %v", split)
	}
	for i := 0; i < 3; i++ {
		if split[0][i] == 0 || split[1][i] == 0 {
			t.Fatalf("kiracı t%d iki shard'a bölünmeli: %v", i+1, split)
		}
	}

	from, to := end.Add(-time.Hour), end
	tenant := func(v string) []FilterExpr { return []FilterExpr{{Key: "tenant.id", Op: "=", Values: []string{v}}} }
	byTenant := func(agg string) SpanMetricFilter {
		return SpanMetricFilter{Aggregation: agg, GroupBy: []string{"tenant.id"}, From: from, To: to}
	}
	cases := []struct {
		name string
		f    SpanMetricFilter
		n    int
	}{
		{"kesme-count-t1", SpanMetricFilter{Filters: tenant("t1"), Aggregation: "count", GroupBy: []string{"service.name", "tenant.id"}, From: from, To: to}, 50},
		{"hata-orani-t2", SpanMetricFilter{Filters: tenant("t2"), Aggregation: "error_rate", GroupBy: []string{"service.name"}, From: from, To: to}, 2},
		{"p95-t3", SpanMetricFilter{Filters: tenant("t3"), Aggregation: "p95", GroupBy: []string{"service.name"}, From: from, To: to}, 1},
		{"mv-count-7g", SpanMetricFilter{Aggregation: "count", GroupBy: []string{"service.name"}, From: end.Add(-7 * 24 * time.Hour), To: end}, 3},
		{"mv-p95-7g", SpanMetricFilter{Aggregation: "p95", GroupBy: []string{"service.name"}, From: end.Add(-7 * 24 * time.Hour), To: end}, 3},
		// Bölünen grup (tenant.id): grup başı agregat ve Diğer iki shard'ın
		// kısmi sonucundan birleşir.
		{"bolunen-count", byTenant("count"), 1},
		{"bolunen-error-rate", byTenant("error_rate"), 1},
		{"bolunen-avg", byTenant("avg"), 1},
		{"bolunen-p95", byTenant("p95"), 1},
		{"bolunen-p99", byTenant("p99"), 2},
	}
	for _, c := range cases {
		a, err := single.QuerySpanMetricTopNResult(ctx, c.f, c.n)
		if err != nil {
			t.Fatalf("%s tek node: %v", c.name, err)
		}
		b, err := cluster.QuerySpanMetricTopNResult(ctx, c.f, c.n)
		if err != nil {
			t.Fatalf("%s küme: %v", c.name, err)
		}
		ja, _ := json.Marshal(viewOf(a))
		jb, _ := json.Marshal(viewOf(b))
		if string(ja) != string(jb) {
			t.Errorf("%s: küme sonucu tek node'dan farklı\n tek : %.600s\n küme: %.600s", c.name, ja, jb)
			continue
		}
		var others float64
		for _, p := range a.Others {
			others += p.Value
		}
		t.Logf("%s: AYNI — kaynak=%s seri=%d total=%d diğerGrup=%d eşikAltı=%d ΣDiğer=%.4g", c.name, a.Source, len(a.Series), a.Total, a.OthersGroups, a.BelowMinCalls, others)
	}

	bf := SpanMetricBatchFilter{Filters: tenant("t1"), GroupBy: []string{"service.name", "tenant.id"}, From: from, To: to,
		Aggs: []SpanMetricAggSpec{{Name: "n", Aggregation: "count"}, {Name: "p", Aggregation: "p95"}}}
	ba, err := single.QuerySpanMetricMultiResult(ctx, bf)
	if err != nil {
		t.Fatalf("batch tek node: %v", err)
	}
	bb, err := cluster.QuerySpanMetricMultiResult(ctx, bf)
	if err != nil {
		t.Fatalf("batch küme: %v", err)
	}
	ja, _ := json.Marshal(ba)
	jb, _ := json.Marshal(bb)
	if string(ja) != string(jb) {
		t.Errorf("batch: küme sonucu tek node'dan farklı (truncated %v/%v total %d/%d seri %d/%d)",
			ba.Truncated, bb.Truncated, ba.TotalSeries, bb.TotalSeries, len(ba.Series["n"]), len(bb.Series["n"]))
	} else {
		t.Logf("batch: AYNI — truncated=%v total=%d seri=%d kaynak=%s", ba.Truncated, ba.TotalSeries, len(ba.Series["n"]), ba.Source)
	}

	// Bölünen grup batch'te: name + tenant.id (shard anahtarı değil).
	sf := SpanMetricBatchFilter{GroupBy: []string{"name", "tenant.id"}, From: from, To: to,
		Aggs: []SpanMetricAggSpec{{Name: "n", Aggregation: "count"}, {Name: "p", Aggregation: "p95"}}}
	sa, err := single.QuerySpanMetricMultiResult(ctx, sf)
	if err != nil {
		t.Fatalf("bölünen batch tek node: %v", err)
	}
	sb, err := cluster.QuerySpanMetricMultiResult(ctx, sf)
	if err != nil {
		t.Fatalf("bölünen batch küme: %v", err)
	}
	ja, _ = json.Marshal(sa)
	jb, _ = json.Marshal(sb)
	if string(ja) != string(jb) {
		t.Errorf("bölünen batch: küme sonucu tek node'dan farklı\n tek : %.600s\n küme: %.600s", ja, jb)
	} else {
		t.Logf("bölünen batch: AYNI — truncated=%v seri=%d kaynak=%s", sa.Truncated, len(sa.Series["n"]), sa.Source)
	}
}

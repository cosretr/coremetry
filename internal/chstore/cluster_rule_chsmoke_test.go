//go:build chsmoke

package chstore

// cluster_rule_chsmoke_test.go — Explore S1 + S3 gerçek ClickHouse'ta
// (docs/frontend/explore-ab-plan.md): kolondan bölme dizi yoluyla aynı grupları
// ve sayıları verir; cluster adı kuralı bölmede, süzgeçte ve trace listesinde
// aynı kümeyi seçer.

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"testing"
	"time"
)

// ruleCases — span başına bir durum: id → (kaynak cluster adı, ortam adı, beklenen).
var ruleCases = []struct{ id, cluster, env, want string }{
	{"01", "east-1", "prod", "east-1"},                 // dolu
	{"02", "", "east-1", "east-1"},                     // düz ad
	{"03", "", "prod-east-1", "east-1"},                // önekli ad
	{"04", "", "prod", ""},                             // yalnız ortam sözcüğü
	{"05", "", "", ""},                                 // ikisi de boş
	{"06", "", "east", ""},                             // tireli adın yarısı
	{"07", "", "prod-east", ""},                        // önek + yarım ad
	{"08", "", "test-east-1", ""},                      // başka önek
	{"09", "prod-west-2", "", "prod-west-2"},           // dolu kolona dokunulmaz
	{"10", "", "o'x\\y", "o'x\\y"},                     // tırnak ve ters bölü
	{"11", "", "a') OR 1=1 --", "a') OR 1=1 --"},       // enjeksiyon denemesi: bilinen ad
	{"12", "", "prod-prod-east-1", ""},                 // önek bir kez kesilir
	{"13", "", "q? {x:String} $1", "q? {x:String} $1"}, // bağ işaretleri
	{"14", "", "east-1-prod", "east-1"},                // sonekli ad
	{"15", "", "east-prod", ""},                        // yarım ad + sonek
	{"16", "", "prod-east-1-prod", ""},                 // önek ve sonek birlikte: tahmin yok
	{"17", "", "-prod", ""},                            // yalnız sonek
}

// Dönen değer kiracı adı: aynı veritabanına ikinci koşu sayılara karışmaz.
func seedRule(t *testing.T, ctx context.Context, st *Store, at time.Time) string {
	t.Helper()
	tenant := fmt.Sprintf("rule-%d", time.Now().UnixNano())
	prefix := fmt.Sprintf("%030x", time.Now().UnixNano())
	for i, c := range ruleCases {
		resK, resV := []string{"deployment.environment.name", "k8s.pod.name", "k8s.namespace.name"}, []string{c.env, "pod-" + c.id, "ns|" + c.id}
		if c.cluster != "" {
			resK, resV = append(resK, "openshift.cluster.name"), append(resV, c.cluster)
		}
		// İkinci span aynı trace'te BAŞKA serviste ve cluster'ı hep east-1.
		for j, svc := range []string{"rule-api", "rule-db"} {
			rk, rv, env, parent := resK, resV, c.env, ""
			if j == 1 {
				rk, rv, env, parent = []string{"k8s.cluster.name"}, []string{"east-1"}, "", c.id+"0"
			}
			if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, parent_id, name, service_name, kind, status_code, time, duration, deploy_env, attr_keys, attr_values, res_keys, res_values)
				VALUES (?, ?, ?, ?, ?, 'server', 'ok', ?, ?, ?, ?, ?, ?, ?)`,
				prefix+c.id, fmt.Sprintf("%s%d", c.id, j), parent, "op", svc, at.Add(time.Duration(i)*time.Second), int64(i+1)*1e6, env,
				[]string{"tenant.id", "function_code"}, []string{tenant, "f" + c.id}, rk, rv); err != nil {
				t.Fatalf("tohum: %v", err)
			}
		}
	}
	return tenant
}

func TestCHSmokeClusterRule(t *testing.T) {
	st := smokeStore(t)
	prev := knownClusters.Load()
	t.Cleanup(func() { knownClusters.Store(prev) })
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	at := time.Now().UTC().Truncate(time.Minute).Add(-10 * time.Minute)
	tenant := seedRule(t, ctx, st, at)
	from, to := at.Add(-5*time.Minute), at.Add(5*time.Minute)
	SetKnownClusters([]string{"east-1", "o'x\\y", "a') OR 1=1 --", "q? {x:String} $1"})

	want := map[string][]string{}
	for _, c := range ruleCases {
		want[c.want] = append(want[c.want], c.id)
	}
	base := []FilterExpr{{Key: "tenant.id", Op: "=", Values: []string{tenant}}, {Key: "service.name", Op: "=", Values: []string{"rule-api"}}}
	f := SpanMetricFilter{Filters: base, Aggregation: "count", GroupBy: []string{ClusterRuleKey, "service.name"}, From: from, To: to, StepSeconds: 60}
	for _, col := range []bool{true, false} { // kolon var / sarmalayıcıda yok
		clusterColReady.Store(col)
		series, _, total, _, err := st.QuerySpanMetricTopNTail(ctx, f, 2) // iki aşama + Diğer
		if err != nil {
			t.Fatalf("bölme (kolon=%v): %v", col, err)
		}
		if total != len(want) || len(series) == 0 {
			t.Errorf("kolon=%v: %d grup, %d bekleniyordu", col, total, len(want))
		}
		all, err := st.QuerySpanMetric(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]float64{}
		for _, s := range all {
			got[s.GroupKey[0]] += seriesSum(s)
		}
		for v, ids := range want {
			if got[v] != float64(len(ids)) {
				t.Errorf("kolon=%v bölme %q = %v, %d bekleniyordu", col, v, got[v], len(ids))
			}
			chip := FilterExpr{Key: ClusterRuleKey, Op: "=", Values: []string{v}}
			// Süzgeç.
			ff := f
			ff.GroupBy, ff.Filters = nil, append(append([]FilterExpr{}, base...), chip)
			fs, err := st.QuerySpanMetric(ctx, ff)
			if err != nil || len(fs) != 1 || seriesSum(fs[0]) != float64(len(ids)) {
				t.Errorf("kolon=%v süzgeç %q = %v %v, %d bekleniyordu", col, v, fs, err, len(ids))
			}
			// Trace listesi: servis çip olarak ve `service=` olarak (Explore kapsamı).
			for name, tf := range map[string]TraceFilter{
				"çip":      {Filters: append(append([]FilterExpr{}, base...), chip)},
				"kapsam":   {Service: "rule-api", Filters: []FilterExpr{base[0], chip}},
				"terfisiz": {Service: "rule-api", Filters: []FilterExpr{base[0], chip}, NoPromoted: true},
			} {
				tf.From, tf.To, tf.Limit = from, to, 50
				rows, _, _, err := st.GetTraces(ctx, tf)
				if err != nil {
					t.Fatalf("trace listesi: %v", err)
				}
				var ids2 []string
				for _, r := range rows {
					ids2 = append(ids2, r.TraceID[30:])
				}
				sort.Strings(ids2)
				if !reflect.DeepEqual(ids2, ids) {
					t.Errorf("kolon=%v trace listesi (%s) %q = %v, %v bekleniyordu", col, name, v, ids2, ids)
				}
			}
		}
	}
}

// Kolon yolu ile dizi yolu aynı grupları ve sayıları verir (S1 çıkış kanıtı).
func TestCHSmokeClusterRuleSplitColumnsMatchArrays(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	at := time.Now().UTC().Truncate(time.Minute).Add(-40 * time.Minute)
	tenant := seedRule(t, ctx, st, at)
	pm := promotedCols()
	if !clusterColReady.Load() || pm["function_code"] == "" || pm["resource.k8s.pod.name"] == "" {
		t.Fatalf("terfi kolonları hazır değil: cluster=%v %v", clusterColReady.Load(), pm)
	}
	read := func(cols bool, gb ...string) map[string][]SpanMetricPoint {
		clusterColReady.Store(cols)
		m := map[string]string{}
		if cols {
			m = pm
		}
		promotedColsPtr.Store(&m)
		series, err := st.QuerySpanMetric(ctx, SpanMetricFilter{
			Filters: []FilterExpr{{Key: "tenant.id", Op: "=", Values: []string{tenant}}, {Key: "service.name", Op: "=", Values: []string{"rule-api"}}}, Aggregation: "p95", GroupBy: gb,
			From: at.Add(-5 * time.Minute), To: at.Add(5 * time.Minute), StepSeconds: 60})
		if err != nil {
			t.Fatalf("%v kolon=%v: %v", gb, cols, err)
		}
		out := map[string][]SpanMetricPoint{}
		for _, s := range series {
			out[seriesMapKey(s.GroupKey)] = s.Points
		}
		return out
	}
	for _, gb := range [][]string{
		{"cluster"}, {"resource.openshift.cluster.name"}, {"resource.k8s.namespace.name"}, {"resource.k8s.pod.name"},
		{"function_code"}, {"cluster", "resource.k8s.namespace.name", "name"}, {"service.name", "function_code", "x.yok"},
	} {
		c, a := read(true, gb...), read(false, gb...)
		if len(c) == 0 || !reflect.DeepEqual(c, a) {
			t.Errorf("%v: kolon %d grup, dizi %d grup; aynı değil\n%v\n%v", gb, len(c), len(a), c, a)
		}
	}
}

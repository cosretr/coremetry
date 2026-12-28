package chstore

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// 2026-12-28 — liste önce ucuz sıralamayı, sonra yalnız çıkan rotaların
// ayrıntısını okur. Sonuç eşitliği gerçek ClickHouse'ta: TestCHSmokeEndpointsTwoStep.

func TestEndpointsTwoStepOnlyWhereItHelps(t *testing.T) {
	base := EndpointsQuery{Limit: 100, Sort: "calls"}
	with := func(f func(*EndpointsQuery)) EndpointsQuery { q := base; f(&q); return q }
	cases := []struct {
		name string
		q    EndpointsQuery
		want bool
	}{
		{"varsayılan", base, true},
		{"bilinmeyen sıra → çağrı", with(func(q *EndpointsQuery) { q.Sort = "x" }), true},
		{"p99 sırası ayrıntı ister", with(func(q *EndpointsQuery) { q.Sort = "p99Ms" }), false},
		{"impact p99 taşır", with(func(q *EndpointsQuery) { q.Sort = "impact" }), false},
		{"tek servis", with(func(q *EndpointsQuery) { q.Service = "a" }), false},
		{"anahtarla okuma", with(func(q *EndpointsQuery) { q.OnlyPaths = []string{"/"} }), false},
		{"uzun liste", with(func(q *EndpointsQuery) { q.Limit = endpointsTopKeysMaxLimit + 1 }), false},
	}
	for _, c := range cases {
		if got := endpointsTwoStep(c.q); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	// Yüzdelik okuyan her sıra pahalı sayılmalı: yeni bir sıra adı eklenirse yakala.
	for _, id := range []string{"service", "path", "calls", "errors", "errorRate", "avgMs", "p50Ms", "p90Ms", "p95Ms", "p99Ms", "reqPerMin", "impact", "totalTime"} {
		order := endpointsOrderBy(id, "desc")
		needs := strings.Contains(order, "p50_ms") || strings.Contains(order, "p90_ms") || strings.Contains(order, "p95_ms") || strings.Contains(order, "p99_ms")
		if endpointsRankCheap(id) == needs {
			t.Errorf("%s: sıra %q ucuz=%v", id, order, endpointsRankCheap(id))
		}
	}
}

func TestEndpointsRankArgsMatchPlaceholders(t *testing.T) {
	where := "time_bucket >= ? AND time_bucket < ? AND positionCaseInsensitive(http_route, ?) > 0"
	for _, sig := range []bool{false, true} {
		var args []any
		proj := "http_route"
		if sig {
			args, proj = append(args, opSigArgs()...), opSigWrap(proj)
		}
		args = append(args, int64(1), int64(60), "from", "to", "search")
		for _, perBucket := range []bool{false, true} {
			got := endpointsRankArgs(args, sig, perBucket, 100)
			sql := endpointsTopKeysSQL(proj, "spanmetrics_1m", where, endpointsOrderBy("calls", "desc"), perBucket)
			if n := countPlaceholders(sql); n != len(got) {
				t.Errorf("sig=%v dilim=%v: %d yer tutucu, %d bağ", sig, perBucket, n, len(got))
			}
			if tail := got[len(got)-4:]; !reflect.DeepEqual(tail, []any{"from", "to", "search", 100}) {
				t.Errorf("sig=%v dilim=%v: WHERE bağları kaydı: %v", sig, perBucket, got)
			}
			if sig && got[0] != any(OpSigReUUID) {
				t.Errorf("şekil bağları başta olmalı: %v", got)
			}
		}
		if args[len(args)-1] != "search" {
			t.Errorf("ayrıntı okumasının bağları değişti: %v", args)
		}
	}
}

// Ağırlıklı sayım dilim başına yuvarlanır; sıralama da öyle yapmazsa sınırdaki
// rota yanlış elenir.
func TestEndpointsRankRoundsLikeTheDetailRead(t *testing.T) {
	cov := weightCov{since: time.Unix(1, 0), full: true}
	sql := weighSQLWith(cov, endpointsTopKeysSQL("http_route", "spanmetrics_1m", "1", "", true))
	inner := sql[:strings.Index(sql, "FROM spanmetrics_1m")]
	for _, w := range []string{"toUInt64(round(sumMerge(w_calls_state)))", "toUInt64(round(sumIfMerge(w_error_state)))", "toInt64(round(sumMerge(w_duration_sum_state)))"} {
		if !strings.Contains(inner, w) {
			t.Errorf("dilim düzeyinde %q yok:\n%s", w, sql)
		}
	}
}

// Kapanmış önceki dönem dakikada bir okunur: pencere kayarken kimlik bir
// dakika boyunca aynı kalmalı, kova kümesi değişince değişmeli.
func TestEndpointsWindowID(t *testing.T) {
	base := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	id := func(at time.Time, w time.Duration) string {
		f, to := EndpointsPriorWindow(EndpointsQuery{From: at.Add(-w), To: at})
		return EndpointsWindowID(f, to, at)
	}
	ids := map[string]bool{}
	for s := 1; s < 60; s++ {
		ids[id(base.Add(time.Duration(s)*time.Second+123*time.Millisecond), 3*time.Hour)] = true
	}
	if len(ids) != 1 {
		t.Errorf("3 saatlik pencere bir dakika içinde tek kimlik taşımalı: %v", ids)
	}
	if ids[id(base.Add(61*time.Second), 3*time.Hour)] {
		t.Error("sonraki dakikada kovalar kayar, kimlik değişmeli")
	}
	if id(base.Add(time.Second), 3*time.Hour) == id(base.Add(time.Second), 6*time.Hour) {
		t.Error("pencere boyu kimlikte olmalı")
	}
	// Kısa pencere 10 sn'lik katmandan okunur: bir kova bile kayarsa kimlik değişir.
	if id(base.Add(time.Second), 15*time.Minute) == id(base.Add(12*time.Second), 15*time.Minute) {
		t.Error("10 sn'lik katmanda kova kümesi değişti, kimlik değişmedi")
	}
}

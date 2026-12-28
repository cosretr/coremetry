package chstore

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// trend_seconds_test.go — kısa pencerenin 1 saniyelik serisi (operatör,
// 2026-12-28, "Aç"): pencere, seyreklik, sınırlar ve kimlik koşulları.

func TestSecondTrendEligible(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		ago  time.Duration // pencere başı
		win  time.Duration
		want bool
	}{
		{"son 10 dk (sınır dahil)", 10 * time.Minute, 10 * time.Minute, true},
		{"son 5 dk", 5 * time.Minute, 5 * time.Minute, true},
		{"10 dk 1 sn", 11 * time.Minute, 10*time.Minute + time.Second, false},
		{"dün, 24 sa içinde", 23 * time.Hour, 10 * time.Minute, true},
		{"24 saatten eski", 25 * time.Hour, 10 * time.Minute, false},
		{"boş pencere", time.Minute, 0, false},
	} {
		from := now.Add(-c.ago)
		if got := SecondTrendEligible(from, from.Add(c.win), now); got != c.want {
			t.Errorf("%s: %v, beklenen %v", c.name, got, c.want)
		}
	}
}

func TestSecondTrendSparse(t *testing.T) {
	from := time.Unix(1_800_000_000, 0)
	to := from.Add(10 * time.Minute)
	if !secondTrendTooSparse(2999, from, to) || secondTrendTooSparse(3000, from, to) {
		t.Error("eşik saniyede 5 çağrı: 10 dakikada 2999 seyrek, 3000 değil")
	}
	// 1 sn'de rate = çağrı; 5 sn adımda rate × 5; dakikalık hız × adım/60.
	pts := func(v float64, n int) []SpanMetricSeries {
		s := SpanMetricSeries{}
		for i := 0; i < n; i++ {
			s.Points = append(s.Points, SpanMetricPoint{Value: v})
		}
		return []SpanMetricSeries{s}
	}
	for _, c := range []struct {
		agg  string
		step int
		v    float64
		n    int
		want bool
	}{
		{"count", 1, 5, 600, false}, {"count", 1, 4.9, 600, true},
		{"rate", 5, 5, 120, false}, {"rate", 5, 4.9, 120, true},
		{"per_min", 1, 300, 600, false}, {"per_min", 1, 299, 600, true},
	} {
		if got := secondSeriesTooSparse(pts(c.v, c.n), c.agg, c.step, from, to); got != c.want {
			t.Errorf("%s adım %d değer %v: %v, beklenen %v", c.agg, c.step, c.v, got, c.want)
		}
	}
	if !secondSeriesTooSparse(append(pts(5, 600), pts(1, 600)...), "count", 1, from, to) {
		t.Error("eşik seri başına ortalama")
	}
}

// Okuma her zaman sınırlı: servis ön eki, zaman, satır ve süre tavanı.
func TestSecondTrendSQL(t *testing.T) {
	for _, many := range []bool{false, true} {
		sql := secondTrendSQL(many, " AND http_route = ?")
		for _, want := range []string{"PREWHERE service_name", "time >= ? AND time < ?", "AND http_route = ?", "LIMIT 700",
			"max_execution_time = 3", "max_rows_to_read = 20000000", "read_overflow_mode = 'throw'"} {
			if !strings.Contains(sql, want) {
				t.Errorf("many=%v: %q yok\n%s", many, want, sql)
			}
		}
		if strings.Contains(sql, "service_name IN ?") != many {
			t.Errorf("many=%v: servis koşulu yanlış\n%s", many, sql)
		}
	}
	// Örneklemeli kurulumda sayılar ağırlıklı.
	w := weighRawSQLWith(true, secondTrendSQL(false, ""))
	if strings.Contains(w, "count()") || !strings.Contains(w, "sample_weight") {
		t.Errorf("ağırlık uygulanmadı:\n%s", w)
	}
}

func TestSecondTrendCond(t *testing.T) {
	for _, c := range []struct {
		name string
		q    SecondTrendQuery
		want string
		args int
	}{
		{"servis", SecondTrendQuery{Kind: "service"}, "", 0},
		{"servis giriş", SecondTrendQuery{Kind: "service", EntryOnly: true, Env: "prod"}, " AND kind IN ('server', 'consumer') AND deploy_env = ?", 1},
		{"endpoint", SecondTrendQuery{Kind: "endpoint", Path: "/a", Method: "GET"}, " AND kind NOT IN ('client', 'producer') AND http_route = ? AND http_method = ?", 2},
		{"rpc", SecondTrendQuery{Kind: "endpoint", Path: "Svc/M", RPC: true}, " AND kind IN ('server', 'consumer') AND http_route = '' AND name = ?", 1},
	} {
		got, args := secondTrendCond(c.q)
		if got != c.want || len(args) != c.args {
			t.Errorf("%s: %q (%d arg), beklenen %q (%d)", c.name, got, len(args), c.want, c.args)
		}
	}
}

func TestSecondTrendIsHeavy(t *testing.T) {
	for _, code := range []int32{158, 159, 307} {
		if !secondTrendIsHeavy(&clickhouse.Exception{Code: code}) {
			t.Errorf("kod %d ağır sayılmalı", code)
		}
	}
	if !secondTrendIsHeavy(context.DeadlineExceeded) || secondTrendIsHeavy(&clickhouse.Exception{Code: 47}) || secondTrendIsHeavy(errors.New("x")) {
		t.Error("yalnız tavan / zaman aşımı ağırdır; SQL hatası hata kalır")
	}
}

// Çözümleyicinin tabanı: kısa pencerede yalnız çağrı sayısı ölçüleri 1 sn.
func TestMetricStepFloor(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	q := func(agg string, win time.Duration, by ...string) MetricResolveQuery {
		return MetricResolveQuery{Agg: agg, From: now.Add(-win), To: now, GroupBy: by}
	}
	for _, c := range []struct {
		name string
		q    MetricResolveQuery
		want int
	}{
		{"rate 10 dk", q("rate", 10*time.Minute, "service.name", "name"), 1},
		{"count 5 dk", q("count", 5*time.Minute), 1},
		{"p99 süre 10 sn'de", q("p99", 5*time.Minute), 10},
		{"hata oranı 10 sn'de", q("error_rate", 5*time.Minute), 10},
		{"15 dk", q("rate", 15*time.Minute), 10},
		{"route'lu (1s kademesinde yok)", q("rate", 5*time.Minute, "http.route"), 10},
		{"rollup dışı boyut", q("rate", 5*time.Minute, "host.name"), 10},
	} {
		if got := metricStepFloor(c.q, now); got != c.want {
			t.Errorf("%s: taban %d, beklenen %d", c.name, got, c.want)
		}
	}
	tier, ok := selectMetricTierFloor(1, now.Add(-10*time.Minute), now, 1, now.Add(-48*time.Hour), now, nil, nil)
	if !ok || tier.table != "spanmetrics_1s" {
		t.Errorf("taban 1, adım 1 → spanmetrics_1s; gelen %q %v", tier.table, ok)
	}
	if tier, _ = selectMetricTier(now.Add(-10*time.Minute), now, 1, now.Add(-48*time.Hour), now, nil, nil); tier.table != "spanmetrics_10s" {
		t.Errorf("varsayılan taban 10 sn kalmalı; gelen %q", tier.table)
	}
}

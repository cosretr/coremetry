package chstore

import (
	"strings"
	"testing"
	"time"
)

func TestSpanREDTier(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		step  int
		age   time.Duration
		table string
		out   int
	}{
		{60, time.Hour, "spanmetrics_1m", 60},
		{300, 24 * time.Hour, "spanmetrics_1m", 300},
		{15, 15 * time.Minute, "spanmetrics_10s", 20},
		{5, 5 * time.Minute, "spanmetrics_10s", 10},
		{30, 30 * time.Minute, "spanmetrics_10s", 30},
		{30, 48 * time.Hour, "spanmetrics_1m", 60}, // 10 sn'lik özet o kadar eskiyi tutmaz
	} {
		table, _, out := spanREDTier(c.step, now.Add(-c.age), now)
		if table != c.table || out != c.out {
			t.Errorf("step=%d age=%s: %s/%d, want %s/%d", c.step, c.age, table, out, c.table, c.out)
		}
	}
}

func TestSpanREDSQLShape(t *testing.T) {
	where, args := spanREDWhere(SpanREDQuery{Service: "orders-api", By: "route"}, time.Unix(0, 0), time.Unix(60, 0))
	for _, want := range []string{"kind IN ('server', 'consumer')", "service_name = ?", "http_route != ''", "time_bucket < ?"} {
		if !strings.Contains(where, want) {
			t.Errorf("where %q içinde %q yok", where, want)
		}
	}
	if len(args) != 3 || strings.Count(where, "?") != 3 {
		t.Fatalf("bağ sayısı: %d / %q", len(args), where)
	}
	// Digest birleştirmesi yalnız p95 istenen çizgide; sıralama okumasında hiç yok.
	for _, rank := range []string{"rate", "error_rate", "p95"} {
		sql := spanREDRankSQL("t", "name", where, rank)
		if strings.Contains(sql, "quantiles") {
			t.Errorf("%s sıralaması digest okuyor", rank)
		}
		wantBinds := 1
		if rank != "rate" {
			wantBinds = 2
		}
		if got := strings.Count(sql, "?") - 3; got != wantBinds {
			t.Errorf("%s: %d bağ, want %d", rank, got, wantBinds)
		}
	}
	if strings.Contains(spanREDSeriesSQL("t", "''", where, 60, false), "quantiles") {
		t.Error("p95 istenmeyen toplam digest okuyor")
	}
}

func TestSpanREDLines(t *testing.T) {
	at := func(sec int64) int64 { return sec * int64(time.Second) }
	lines := spanREDLines([]spanREDCell{
		{bucket: 60, key: "b", calls: 120, errs: 30, p95: 42},
		{bucket: 0, key: "a", calls: 60, errs: 0, p95: 7},
		{bucket: 999, key: "a", calls: 5}, // pencere dışı
		{bucket: 0, key: "x", calls: 5},   // seçilmemiş
	}, []string{"b", "a"}, []int64{at(0), at(60)}, 60, true)
	b, a := lines[0], lines[1]
	if b.Key != "b" || b.Calls != 120 || b.Rate[1] != 2 || *b.ErrorRate[1] != 25 || *b.P95Ms[1] != 42 {
		t.Fatalf("b: %+v", b)
	}
	if b.Rate[0] != 0 || b.ErrorRate[0] != nil || b.P95Ms[0] != nil {
		t.Fatalf("isteksiz adım: hız 0, oran ve p95 boş olmalı: %+v", b)
	}
	if a.Calls != 60 || *a.ErrorRate[0] != 0 {
		t.Fatalf("a: %+v", a)
	}
}

func TestSpanREDQueryValidate(t *testing.T) {
	ok := SpanREDQuery{By: "service", Rank: "rate", From: time.Unix(0, 0), To: time.Unix(60, 0)}
	if ok.Validate() != nil {
		t.Fatal("geçerli sorgu reddedildi")
	}
	for _, m := range []func(*SpanREDQuery){
		func(q *SpanREDQuery) { q.By = "pod" }, func(q *SpanREDQuery) { q.Rank = "p42" }, func(q *SpanREDQuery) { q.To = q.From },
	} {
		q := ok
		m(&q)
		if q.Validate() == nil {
			t.Errorf("reddedilmeliydi: %+v", q)
		}
	}
}

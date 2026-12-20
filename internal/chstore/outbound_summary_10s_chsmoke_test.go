//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// outbound_summary_10s_chsmoke_test.go — v0.10.2673. outbound_summary_10s
// GERÇEK ClickHouse'ta: MV kurulur ve dolar, host detayı trendi 10 sn
// seriyi döndürür (hız = kova çağrısı / 10) ve karolar 1m'den gelir, 10s
// ile 1m toplamı aynı, ortam süzgeci 10s'te de çalışır, kapsama probu →
// seçici (ilk kovadan önce başlayan pencere 10s okumaz; sonrası 10s),
// EXPLAIN indexes=1 birincil anahtarı host ile kullanır.
func TestCHSmokeOutboundSummary10s(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	svc := fmt.Sprintf("smoke-ob10-%d", stamp)
	host := fmt.Sprintf("ext10-%d.vendor.test", stamp)
	base := time.Now().UTC().Add(-20 * time.Minute).Truncate(time.Minute)

	// 60 istemci span'i, 2 sn arayla (2 dakika): her 10 sn kovaya 5 span;
	// her 6. hatalı. 6 ek span başka ortamda (ortam süzgeci sınaması).
	if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration,
		status_code, http_method, http_status, deploy_env, attr_keys, attr_values)
		SELECT concat('%[1]s', toString(number)), concat('%[1]s', toString(number)), 'call', '%[1]s', 'client',
		       toDateTime64(%[2]d + number * 2, 9, 'UTC'), (number + 1) * 1000000, if(number %% 6 = 0, 'error', 'ok'),
		       'GET', if(number %% 6 = 0, 503, 200), if(number < 60, 'smoke-env', 'other-env'),
		       ['server.address', 'url.full'], ['%[3]s', concat('https://%[3]s/v1/items/', toString(number))]
		FROM numbers(66)`, svc, base.Unix(), host)); err != nil {
		t.Fatalf("tohum: %v", err)
	}

	from, to := base.Add(-time.Minute), base.Add(5*time.Minute)
	plan := OutboundPlan{OutboundGrain: OutboundGrain{Table: outboundTableFine, BucketSec: 60}, MV: true,
		Trend: OutboundGrain{Table: outboundTable10s, BucketSec: 10}}
	q := OutboundReadQuery{From: from, To: to, Env: "smoke-env", Scope: OutboundScopeAll}
	var d *ExternalHostDetail
	var err error
	for i := 0; i < 20; i++ {
		if d, err = st.GetOutboundHostDetail(ctx, plan, host, q); err != nil {
			t.Fatalf("10s detay: %v", err)
		}
		if len(d.Trend) >= 12 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if d.TrendSource != outboundTable10s || d.TrendBucketSec != 10 || len(d.Trend) != 12 {
		t.Fatalf("10s seri: kaynak %s, kova %d, %d nokta (12 beklenir)", d.TrendSource, d.TrendBucketSec, len(d.Trend))
	}
	if d.Source != outboundTableFine || d.BucketSec != 60 || d.Summary.Calls != 60 {
		t.Errorf("karolar 1m'den gelmeli: kaynak %s, kova %d, çağrı %d", d.Source, d.BucketSec, d.Summary.Calls)
	}
	var calls, errs uint64
	for i, p := range d.Trend {
		if want := base.Add(time.Duration(i*10) * time.Second).Unix(); p.Bucket != want {
			t.Errorf("nokta %d zamanı %d, beklenen %d (10 sn ızgara)", i, p.Bucket, want)
		}
		if p.Rps != 0.5 { // 5 span / 10 sn
			t.Errorf("nokta %d hız %v, 0.5 beklenir", i, p.Rps)
		}
		if p.P99Ms <= 0 || p.P50Ms <= 0 || p.P50Ms > p.P99Ms {
			t.Errorf("nokta %d süre: %+v", i, p)
		}
		calls += p.Calls
		errs += p.Errors
	}
	if calls != d.Summary.Calls || errs != d.Summary.Errors {
		t.Errorf("10s toplamı (%d / %d) 1m karolarıyla (%d / %d) aynı olmalı", calls, errs, d.Summary.Calls, d.Summary.Errors)
	}
	// Ortam süzgeci 10s tabloda da: diğer ortam 6 çağrı.
	q2 := q
	q2.Env = "other-env"
	d2, err := st.GetOutboundHostDetail(ctx, plan, host, q2)
	if err != nil {
		t.Fatalf("diğer ortam: %v", err)
	}
	var other uint64
	for _, p := range d2.Trend {
		other += p.Calls
	}
	if other != 6 {
		t.Errorf("diğer ortam 10s trendi %d çağrı, 6 beklenir", other)
	}

	// EXPLAIN: tek host okuması birincil anahtarı host ile kullanır.
	tStart := from.Truncate(10 * time.Second)
	r, err := st.conn.Query(ctx, "EXPLAIN indexes = 1 "+outboundTrendSQL(outboundTable10s, false, false, true),
		outboundArgs(host, nil, "", tStart, to, "smoke-env", "")...)
	if err != nil {
		t.Fatalf("EXPLAIN: %v", err)
	}
	var lines []string
	for r.Next() {
		var ln string
		if err := r.Scan(&ln); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, ln)
	}
	r.Close()
	p := strings.Join(lines, "\n")
	if !strings.Contains(p, "PrimaryKey") || !strings.Contains(p, "host") {
		t.Errorf("10s okuması birincil anahtarı host ile kullanmıyor:\n%s", p)
	}
	t.Logf("outbound_summary_10s okuması EXPLAIN:\n%s", p)

	// Kapsama → seçici: ilk kovadan önce başlayan pencere 10s okumaz; sonrası
	// (≤ 1 sa, canlı) 10s okur. Plan MV'si için 1m de kapsamalı (aynı tohum).
	var first time.Time
	var n uint64
	if err := st.conn.QueryRow(ctx, "SELECT min(time_bucket), count() FROM outbound_summary_10s").Scan(&first, &n); err != nil || n == 0 {
		t.Fatalf("10s probu: %v n=%d", err, n)
	}
	if g := st.OutboundHostPlan(ctx, first.Add(-time.Hour), first).TrendGrain(); g.Table == outboundTable10s {
		t.Errorf("ilk kovadan önceki pencere 10s okudu: %+v", g)
	}
	// Paylaşılan duman veritabanında ilk kova eski bir koşudan olabilir: o
	// zaman canlı pencere şimdiye göre kurulur (her iki hâlde kapsanır).
	cf := first.Add(time.Minute)
	if time.Since(first) > 23*time.Hour {
		cf = time.Now().Add(-30 * time.Minute)
	}
	if g := st.OutboundHostPlan(ctx, cf, cf.Add(30*time.Minute)).TrendGrain(); g.Table != outboundTable10s || g.BucketSec != 10 {
		t.Errorf("kapsanan 30 dk canlı pencere 10s okumalı: %+v", g)
	}
	if g := st.OutboundHostPlan(ctx, cf, cf.Add(2*time.Hour)).TrendGrain(); g.Table == outboundTable10s {
		t.Errorf("2 sa pencere 10s okudu: %+v", g)
	}
}

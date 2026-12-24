//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// outbound_read_chsmoke_test.go — v0.10.2669 (External audit Dilim 3).
// outbound MV okuyucusu GERÇEK ClickHouse'a karşı:
//
//   - liste: "Dış" kapsamı topology_edges_5m dış kümesi + servis dışlaması
//     (enstrümante servis adı ve topolojide olmayan küme içi host düşer),
//     "Tümü" MV'deki her hostu verir; env süzgeci; host araması; sparkline;
//   - detay: özet (p50/p95/p99), çağıranlar, trend, ilk yollar; kapsam dışı
//     host OutOfScope;
//   - yol sayfası: sıralama + limit/offset + total (pencere fonksiyonu),
//     odak yolu trendi;
//   - kapsama probu → plan (MV yeni doldu: pencere başı ilk kovadan önce →
//     eski okuma; sonra → 1m);
//   - EXPLAIN indexes=1: tek host okuması birincil anahtarı host ile kullanır.
//   - Bütün SQL GLOBAL IN alt sorgusu + WITH skaleri dahil motor tarafından
//     kabul edilir (bind sayısı, sözdizimi).

func TestCHSmokeOutboundRead(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	svc := fmt.Sprintf("smoke-obr-%d", stamp)
	hExt := fmt.Sprintf("ext-%d.vendor.test", stamp)
	hInt := fmt.Sprintf("int-%d.ns.svc.cluster.local", stamp)
	hSvc := fmt.Sprintf("smoke-obr-svc-%d", stamp) // hem ext kenarı hem enstrümante servis
	base := time.Now().UTC().Add(-20 * time.Minute).Truncate(5 * time.Minute)

	type sp struct {
		svc, kind, host, url, status, env string
		httpStatus                        uint16
		durMs                             int
		off                               time.Duration
	}
	spans := []sp{
		{svc, "client", hExt, "https://" + hExt + "/v1/a/123", "ok", "smoke-env", 200, 10, 0},
		{svc, "client", hExt, "https://" + hExt + "/v1/a/456", "error", "smoke-env", 503, 30, time.Minute},
		{svc, "client", hExt, "https://" + hExt + "/v1/a/789", "ok", "smoke-env", 200, 20, 2 * time.Minute},
		{svc, "client", hExt, "https://" + hExt + "/v1/b", "ok", "other-env", 200, 40, 3 * time.Minute},
		{svc, "client", hInt, "http://" + hInt + "/x", "ok", "smoke-env", 200, 5, 0},
		{svc, "client", hSvc, "http://" + hSvc + "/y", "ok", "smoke-env", 200, 5, 0},
		{hSvc, "server", "", "", "ok", "smoke-env", 200, 1, 0}, // hSvc enstrümante servis
	}
	vals := make([]string, 0, len(spans))
	for i, s := range spans {
		keys, vs := []string{}, []string{}
		if s.host != "" {
			keys, vs = append(keys, "server.address", "url.full"), append(vs, s.host, s.url)
		}
		vals = append(vals, fmt.Sprintf("(%s, %s, 'call', %s, %s, toDateTime64(%d, 9, 'UTC'), %d, %s, '', %s, %d, '', '', %s, %s, %s)",
			chLit(fmt.Sprintf("%s-%d", svc, i)), chLit(fmt.Sprintf("%s-%d", svc, i)), chLit(s.svc), chLit(s.kind),
			base.Add(s.off).Unix(), s.durMs*1_000_000, chLit(s.status), chLit("GET"), s.httpStatus,
			chLit(s.env), chArr(keys), chArr(vs)))
	}
	if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
		db_system, http_method, http_status, rpc_system, peer_service, deploy_env, attr_keys, attr_values) VALUES `+
		strings.Join(vals, ", ")); err != nil {
		t.Fatalf("span tohumu: %v", err)
	}
	// Topoloji dış kümesi: hExt ve hSvc (hInt topolojide yok — cevaplı küme içi çağrı).
	for _, h := range []string{hExt, hSvc} {
		if err := st.conn.Exec(ctx, `INSERT INTO topology_edges_5m
			(time_bucket, parent_service, child_node, node_kind, protocol, top_labels, distinct_labels, calls, errors)
			VALUES (?, ?, ?, 'external', 'http', [], 0, 1, 0)`, base, svc, "ext:"+h); err != nil {
			t.Fatalf("topoloji tohumu: %v", err)
		}
	}

	from, to := base.Add(-5*time.Minute), base.Add(30*time.Minute)
	for _, table := range outboundRetentionMVs {
		g := OutboundGrain{Table: table, BucketSec: 300}
		if table == outboundTableFine {
			g.BucketSec = 60
		}
		plan := OutboundPlan{OutboundGrain: g, MV: true}
		q := OutboundReadQuery{From: from, To: to, Scope: OutboundScopeExternal, Q: fmt.Sprint(stamp)}

		// MV yazımı asenkron olabilir: liste dolana kadar kısa bekle.
		var page *ExternalHostsPage
		var err error
		for i := 0; i < 20; i++ {
			qa := q
			qa.Scope = OutboundScopeAll
			if page, err = st.GetOutboundHosts(ctx, plan, qa); err != nil {
				t.Fatalf("%s liste (all): %v", table, err)
			}
			if len(page.Hosts) >= 3 {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if got := hostNames(page.Hosts); got != strings.Join(sortedStrs(hExt, hInt, hSvc), ",") {
			t.Fatalf("%s all kapsamı: %s", table, got)
		}
		page, err = st.GetOutboundHosts(ctx, plan, q)
		if err != nil {
			t.Fatalf("%s liste (external): %v", table, err)
		}
		if got := hostNames(page.Hosts); got != hExt {
			t.Fatalf("%s external kapsamı yalnız %s olmalı, got %s", table, hExt, got)
		}
		h := page.Hosts[0]
		if h.Calls != 4 || h.Errors != 1 || h.Callers != 1 || h.P99Ms <= 0 || h.P50Ms <= 0 || h.P95Ms < h.P50Ms ||
			len(h.CallerNames) != 1 || h.CallerNames[0] != svc || len(h.Spark) == 0 || len(h.TopLabels) == 0 {
			t.Errorf("%s satır: %+v", table, h)
		}
		var sparkCalls uint64
		for _, p := range h.Spark {
			sparkCalls += p.Calls
		}
		if sparkCalls != h.Calls {
			t.Errorf("%s sparkline toplamı %d ≠ satır %d", table, sparkCalls, h.Calls)
		}
		qe := q
		qe.Env = "smoke-env"
		if page, err = st.GetOutboundHosts(ctx, plan, qe); err != nil || len(page.Hosts) != 1 || page.Hosts[0].Calls != 3 {
			t.Errorf("%s env süzgeci: %v %+v", table, err, page)
		}
		qn := q
		qn.Q = "yok-boyle-bir-host-" + fmt.Sprint(stamp)
		if page, err = st.GetOutboundHosts(ctx, plan, qn); err != nil || len(page.Hosts) != 0 {
			t.Errorf("%s arama: %v %+v", table, err, page)
		}

		// Detay.
		d, err := st.GetOutboundHostDetail(ctx, plan, hExt, q)
		if err != nil {
			t.Fatalf("%s detay: %v", table, err)
		}
		if d.OutOfScope || d.Summary == nil || d.Summary.Calls != 4 || d.Summary.Errors != 1 || d.Summary.Callers != 1 ||
			d.Summary.P99Ms <= 0 || len(d.Callers) != 1 || len(d.Trend) == 0 || len(d.Paths) != 2 || d.Source != table {
			t.Errorf("%s detay: %+v summary=%+v", table, d, d.Summary)
		}
		var trendCalls uint64
		for _, p := range d.Trend {
			trendCalls += p.Calls
			if p.Rps <= 0 {
				t.Errorf("%s trend noktası rps yok: %+v", table, p)
			}
		}
		if trendCalls != 4 {
			t.Errorf("%s trend toplamı %d", table, trendCalls)
		}
		if d, err = st.GetOutboundHostDetail(ctx, plan, hInt, q); err != nil || !d.OutOfScope || len(d.Callers) != 0 {
			t.Errorf("%s küme içi host external kapsamında: %v %+v", table, err, d)
		}
		if d, err = st.GetOutboundHostDetail(ctx, plan, hSvc, q); err != nil || !d.OutOfScope {
			t.Errorf("%s enstrümante servis external kapsamında: %v %+v", table, err, d)
		}
		qa := q
		qa.Scope = OutboundScopeAll
		if d, err = st.GetOutboundHostDetail(ctx, plan, hInt, qa); err != nil || d.OutOfScope || d.Summary.Calls != 1 {
			t.Errorf("%s all kapsamında küme içi host: %v %+v", table, err, d)
		}

		// Yol sayfası: /v1/a/{id} (3) ve /v1/b (1).
		qp := q
		qp.Q = ""
		pg, err := st.GetOutboundHostPaths(ctx, plan, hExt, qp, ParseOutboundPathsSort("path", ""), 1, 1, nil)
		if err != nil {
			t.Fatalf("%s yollar: %v", table, err)
		}
		if pg.Total != 2 || len(pg.Rows) != 1 || pg.Rows[0].Path != "/v1/b" || pg.Rows[0].Calls != 1 {
			t.Errorf("%s yol sayfası (path asc, 1/1): %+v", table, pg)
		}
		focus := "/v1/a/{id}"
		pg, err = st.GetOutboundHostPaths(ctx, plan, hExt, qp, ParseOutboundPathsSort("calls", "desc"), 10, 0, &focus)
		if err != nil {
			t.Fatalf("%s yollar odak: %v", table, err)
		}
		if len(pg.Rows) != 2 || pg.Rows[0].Path != focus || pg.Rows[0].Calls != 3 || pg.Rows[0].Errors != 1 ||
			len(pg.Rows[0].Methods) != 1 || pg.Focus == nil || len(pg.Focus.Points) == 0 {
			t.Errorf("%s odak sayfası: %+v focus=%+v", table, pg, pg.Focus)
		}
		// v0.10.2671 — metot süzgeci: tohumun hepsi GET; POST satır ve odak
		// noktası döndürmez, GET süzgeçsizle aynı (bind sırası canlı CH'de).
		qm := qp
		qm.Method = "GET"
		if pg, err = st.GetOutboundHostPaths(ctx, plan, hExt, qm, ParseOutboundPathsSort("calls", "desc"), 10, 0, &focus); err != nil ||
			pg.Total != 2 || pg.Method != "GET" || pg.Focus == nil || len(pg.Focus.Points) == 0 {
			t.Errorf("%s metot GET: %v %+v", table, err, pg)
		}
		qm.Method = "POST"
		if pg, err = st.GetOutboundHostPaths(ctx, plan, hExt, qm, ParseOutboundPathsSort("calls", "desc"), 10, 0, &focus); err != nil ||
			pg.Total != 0 || len(pg.Rows) != 0 || pg.Focus == nil || len(pg.Focus.Points) != 0 {
			t.Errorf("%s metot POST: %v %+v", table, err, pg)
		}
		qp.Q = "/B"
		if pg, err = st.GetOutboundHostPaths(ctx, plan, hExt, qp, ParseOutboundPathsSort("", ""), 10, 0, nil); err != nil ||
			pg.Total != 1 || pg.Rows[0].Path != "/v1/b" {
			t.Errorf("%s yol araması: %v %+v", table, err, pg)
		}

		// EXPLAIN: tek host yol okuması birincil anahtarı host ile kullanır.
		sql := outboundPathsSQL(table, ParseOutboundPathsSort("", ""), false, false, false)
		r, err := st.conn.Query(ctx, "EXPLAIN indexes = 1 "+sql, hExt, from, to, 10, 0)
		if err != nil {
			t.Fatalf("%s EXPLAIN: %v", table, err)
		}
		var plan2 []string
		for r.Next() {
			var ln string
			if err := r.Scan(&ln); err != nil {
				t.Fatal(err)
			}
			plan2 = append(plan2, ln)
		}
		r.Close()
		p := strings.Join(plan2, "\n")
		if !strings.Contains(p, "PrimaryKey") || !strings.Contains(p, "host") {
			t.Errorf("%s: yol okuması birincil anahtarı host ile kullanmıyor:\n%s", table, p)
		}
		t.Logf("%s yol okuması EXPLAIN:\n%s", table, p)
	}

	// Geri dönüş (MV pencere başını kapsamıyor): liste topology_edges_5m,
	// yollar ham spans; kaynak ve ifade edilemeyen süzgeç ilan edilir.
	fb := OutboundPlan{OutboundGrain: OutboundGrain{Table: outboundTableCoarse, BucketSec: 300}}
	fq := OutboundReadQuery{From: from, To: to, Scope: OutboundScopeAll, Env: "smoke-env", Q: fmt.Sprint(stamp)}
	fpage, err := st.GetOutboundHosts(ctx, fb, fq)
	if err != nil {
		t.Fatalf("geri dönüş liste: %v", err)
	}
	if fpage.Source != OutboundSourceTopology || !fpage.EnvIgnored || !fpage.ScopeIgnored || hostNames(fpage.Hosts) != hExt {
		t.Errorf("geri dönüş liste: %+v hosts=%s", fpage, hostNames(fpage.Hosts))
	}
	fd, err := st.GetOutboundHostDetail(ctx, fb, hExt, fq)
	if err != nil || fd.Source != OutboundSourceTopology || fd.Summary == nil || fd.Summary.Calls != 1 || len(fd.Callers) != 1 {
		t.Errorf("geri dönüş detay: %v %+v", err, fd)
	}
	// v0.10.2671 — ham yol metot kırılımı taşımaz: süzgeç uygulanmaz, ilan edilir.
	fp, err := st.GetOutboundHostPaths(ctx, fb, hExt, OutboundReadQuery{From: from, To: to, Method: "POST"}, ParseOutboundPathsSort("", ""), 10, 0, nil)
	if err != nil || fp.Source != OutboundSourceSpans || !fp.MethodIgnored || fp.Total != 2 || fp.Rows[0].Path != "/v1/a/{id}" || fp.Rows[0].Calls != 3 {
		t.Errorf("geri dönüş yollar: %v %+v", err, fp)
	}

	// Kapsama → plan: 1m tablonun ilk kovasından önce başlayan pencere eski
	// okumaya düşer; sonra başlayan 1 sa pencere 1m okur.
	var first time.Time
	var n uint64
	if err := st.conn.QueryRow(ctx, "SELECT min(time_bucket), count() FROM outbound_summary_1m").Scan(&first, &n); err != nil || n == 0 {
		t.Fatalf("1m probu: %v n=%d", err, n)
	}
	if p := OutboundPlanFor(first.Add(-time.Hour), first, st.sourceCovers(ctx, priorSrcOutboundSummary1m, first.Add(-time.Hour)), false); p.MV {
		t.Errorf("ilk kovadan önceki pencere MV okudu: %+v", p)
	}
	if p := st.OutboundPlan(ctx, first.Add(2*time.Minute), first.Add(62*time.Minute)); !p.MV || p.Table != outboundTableFine {
		t.Errorf("kapsanan 1 sa pencere: %+v", p)
	}
}

func hostNames(hs []ExternalHost) string {
	out := make([]string, 0, len(hs))
	for _, h := range hs {
		out = append(out, h.Host)
	}
	return strings.Join(sortedStrs(out...), ",")
}

func sortedStrs(xs ...string) []string {
	out := append([]string(nil), xs...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// v0.10.2687 — gruplu liste gerçek motorda ve sürücü bind'leriyle: 5 tek
// çağıranlı küçük hedef gruplanır, yoğun ve iki çağıranlı hedef kendi satırında.
func TestCHSmokeOutboundGroups(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	stamp := time.Now().UnixNano()
	env := fmt.Sprintf("grp-%d", stamp)
	sched, app := fmt.Sprintf("sched-%d", stamp), fmt.Sprintf("app-%d", stamp)
	base := time.Now().UTC().Add(-20 * time.Minute).Truncate(5 * time.Minute)
	var vals []string
	add := func(svc, host string, n int, status string) {
		for i := 0; i < n; i++ {
			id := fmt.Sprintf("%s-%s-%d", svc, host, i)
			vals = append(vals, fmt.Sprintf("(%s, %s, 'call', %s, 'client', toDateTime64(%d, 9, 'UTC'), 5000000, %s, '', 'GET', 200, '', '', %s, %s, %s)",
				chLit(id), chLit(id), chLit(svc), base.Unix(), chLit(status), chLit(env),
				chArr([]string{"server.address", "url.full"}), chArr([]string{host, "https://" + host + "/x"})))
		}
	}
	for i := 0; i < 5; i++ {
		add(sched, fmt.Sprintf("job-%d.test", i), 2, "error")
	}
	add(app, "big.test", 1200, "ok")
	add(app, "shared.test", 1, "ok")
	add(sched, "shared.test", 1, "ok")
	if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
		db_system, http_method, http_status, rpc_system, peer_service, deploy_env, attr_keys, attr_values) VALUES `+strings.Join(vals, ", ")); err != nil {
		t.Fatalf("span tohumu: %v", err)
	}
	plan := OutboundPlan{OutboundGrain: OutboundGrain{Table: outboundTableFine, BucketSec: 60}, MV: true}
	q := OutboundReadQuery{From: base.Add(-5 * time.Minute), To: base.Add(20 * time.Minute), Scope: OutboundScopeAll, Env: env}
	var page *ExternalHostsPage
	var err error
	for i := 0; i < 20; i++ {
		if page, err = st.GetOutboundHostsGrouped(ctx, plan, q); err != nil {
			t.Fatal(err)
		}
		if page.Targets == 7 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if page.Targets != 7 || hostNames(page.Hosts) != "big.test,shared.test" || len(page.Groups) != 1 {
		t.Fatalf("gruplu liste: %+v", page)
	}
	if g := page.Groups[0]; g.Caller != sched || g.Targets != 5 || g.ErrTargets != 5 || g.Calls != 10 || g.Errors != 10 || g.P99Ms <= 0 || len(g.Spark) == 0 {
		t.Errorf("grup: %+v", g)
	}
	kids, err := st.GetOutboundGroupHosts(ctx, plan, page.Groups[0].Key, q)
	if err != nil || kids.Targets != 5 || len(kids.Hosts) != 5 || kids.Hosts[0].Calls != 2 {
		t.Errorf("grup hedefleri: %v %+v", err, kids)
	}
	focus := "/x"
	paths, err := st.GetOutboundGroupPaths(ctx, plan, page.Groups[0].Key, q, OutboundPathsSort{Key: "calls", Desc: true}, 50, 0, &focus)
	if err != nil || paths.Caller != sched || paths.Targets != 5 || paths.Total != 1 || len(paths.Rows) != 1 ||
		paths.Rows[0].Path != "/x" || paths.Rows[0].Calls != 10 || paths.Rows[0].Targets != 5 {
		t.Errorf("grup yolları: %v %+v", err, paths)
	} else if f := paths.Focus; f == nil || f.Total != 5 || len(f.Hosts) != 5 || f.Hosts[0].Calls != 2 || f.Hosts[0].Caller != sched {
		t.Errorf("yolun hedefleri: %+v", f)
	}
	q.Q = "JOB-3"
	if page, err = st.GetOutboundHostsGrouped(ctx, plan, q); err != nil || len(page.Hosts) != 0 || len(page.Groups) != 1 || page.Groups[0].Matched != 1 || len(page.Groups[0].Hosts) != 1 {
		t.Errorf("arama: %v %+v", err, page)
	}
}

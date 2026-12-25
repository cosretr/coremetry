package chstore

// outbound_read_test.go — v0.10.2669 (External audit Dilim 3). outbound
// MV okuyucusunun SAF parçaları: kaynak seçici (≤ 6 sa → 1m, kapsamıyorsa
// 5m, ikisi de kapsamıyorsa eski okuma), "Dış" kapsam tanımı (bugünkü
// /api/external kümesiyle aynı), SQL sınırları (LIMIT + max_execution_time +
// zaman sınırlı WHERE + host öneki + bind sayısı), sıralama/sayfalama.

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestOutboundGrainFor(t *testing.T) {
	to := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		window time.Duration
		fine   bool
		table  string
		sec    int
	}{
		{"15 dk, 1m kapsıyor", 15 * time.Minute, true, outboundTableFine, 60},
		{"1 sa, 1m kapsıyor", time.Hour, true, outboundTableFine, 60},
		{"tam 6 sa dahil", 6 * time.Hour, true, outboundTableFine, 60},
		{"6 sa + 1 sn", 6*time.Hour + time.Second, true, outboundTableCoarse, 300},
		{"24 sa", 24 * time.Hour, true, outboundTableCoarse, 300},
		{"1 sa, 1m kapsamıyor", time.Hour, false, outboundTableCoarse, 300},
		{"sıfır pencere", 0, true, outboundTableCoarse, 300},
		{"ters pencere", -time.Hour, true, outboundTableCoarse, 300},
	}
	for _, c := range cases {
		g := outboundGrainFor(to.Add(-c.window), to, c.fine)
		if g.Table != c.table || g.BucketSec != c.sec {
			t.Errorf("%s: got %s/%d, want %s/%d", c.name, g.Table, g.BucketSec, c.table, c.sec)
		}
	}
}

func TestOutboundPlanFor(t *testing.T) {
	to := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name         string
		window       time.Duration
		fine, coarse bool
		table        string
		mv           bool
		source       string
	}{
		{"kısa + 1m", time.Hour, true, true, outboundTableFine, true, outboundTableFine},
		{"kısa, yalnız 5m", time.Hour, false, true, outboundTableCoarse, true, outboundTableCoarse},
		{"uzun + 5m", 24 * time.Hour, true, true, outboundTableCoarse, true, outboundTableCoarse},
		{"hiçbiri", time.Hour, false, false, outboundTableCoarse, false, OutboundSourceTopology},
		{"uzun, 5m kapsamıyor", 7 * 24 * time.Hour, true, false, outboundTableCoarse, false, OutboundSourceTopology},
	}
	for _, c := range cases {
		p := OutboundPlanFor(to.Add(-c.window), to, c.fine, c.coarse)
		if p.Table != c.table || p.MV != c.mv || p.Source(OutboundSourceTopology) != c.source {
			t.Errorf("%s: got %+v source=%s", c.name, p, p.Source(OutboundSourceTopology))
		}
	}
	// nil Store: prob yok → eski okuma (sessiz, panik yok).
	var s *Store
	if p := s.OutboundPlan(t.Context(), to.Add(-time.Hour), to); p.MV {
		t.Errorf("nil store MV planı döndü: %+v", p)
	}
}

func TestOutboundProbeSourcesRegistered(t *testing.T) {
	for src, tbl := range map[priorSource]string{
		priorSrcOutboundSummary1m: outboundTableFine,
		priorSrcOutboundSummary5m: outboundTableCoarse,
	} {
		if !strings.Contains(priorSourceProbeSQL[src], "FROM "+tbl+" ") {
			t.Errorf("kaynak %d probu yanlış tablo: %q", src, priorSourceProbeSQL[src])
		}
	}
}

func TestParseOutboundScope(t *testing.T) {
	for in, want := range map[string]OutboundScope{
		"": OutboundScopeExternal, "external": OutboundScopeExternal, "all": OutboundScopeAll,
		" all ": OutboundScopeAll, "ALL": OutboundScopeExternal, "x": OutboundScopeExternal,
	} {
		if got := ParseOutboundScope(in); got != want {
			t.Errorf("ParseOutboundScope(%q) = %q, want %q", in, got, want)
		}
	}
}

// "Dış" kapsamı bugünkü /api/external kümesiyle AYNI tanım: aynı kaynak
// (topology_edges_5m FINAL, node_kind='external'), aynı servis dışlaması
// (extPeerIsServiceSQL + extPeerResolveCandidatesSQL), aynı svc_names
// alt sorgusu. Biri değişip öteki değişmezse liste ve detay iki farklı
// "dış" görür.
func TestOutboundExternalScopeMatchesExternalHosts(t *testing.T) {
	excl := "HAVING NOT " + extPeerIsServiceSQL(extPeerResolveCandidatesSQL("substring(child_node, 5)"))
	set := outboundExternalHostSetSQL(false)
	for _, want := range []string{
		"FROM topology_edges_5m FINAL", "WHERE node_kind = 'external'", "GROUP BY child_node",
		"FROM service_summary_5m", ") AS svc_names", "SELECT substring(child_node, 5) AS ext_host", excl,
	} {
		if !strings.Contains(set, want) {
			t.Errorf("kapsam tanımı %q içermiyor", want)
		}
		if want != "SELECT substring(child_node, 5) AS ext_host" && !strings.Contains(externalHostsSQL(), want) {
			t.Errorf("externalHostsSQL %q içermiyor — iki tanım ıraksadı", want)
		}
	}
	if n := strings.Count(set, "?"); n != 4 {
		t.Errorf("küme alt sorgusu %d bind, want 4", n)
	}
	one := outboundExternalHostSetSQL(true)
	if !strings.Contains(one, "AND child_node = concat('ext:', ?)") || strings.Count(one, "?") != 5 {
		t.Errorf("tek host varyantı bozuk:\n%s", one)
	}

	to := time.Date(2026, 12, 20, 12, 3, 0, 0, time.UTC)
	if sql, args := outboundScopeFilter(OutboundScopeAll, to.Add(-time.Hour), to); sql != "" || args != nil {
		t.Errorf("all kapsamı süzgeç üretti: %q %v", sql, args)
	}
	sql, args := outboundScopeFilter(OutboundScopeExternal, to.Add(-10*time.Minute), to)
	if !strings.Contains(sql, "AND host GLOBAL IN (") || len(args) != 4 {
		t.Fatalf("external süzgeci: %q %v", sql, args)
	}
	// Tek satırda IN (SELECT yok (make audit CHECK 5); GLOBAL'sız IN alt sorgusu yok.
	if regexp.MustCompile(`(^|[^L] )IN \(\s*SELECT`).MatchString(sql) || strings.Contains(sql, "IN (SELECT") {
		t.Errorf("GLOBAL'sız IN alt sorgusu:\n%s", sql)
	}
	// Üyelik penceresi en az 1 sa, 5 dk kovaya hizalı.
	sf, st := args[0].(time.Time), args[1].(time.Time)
	if want := to.Add(-time.Hour).Truncate(5 * time.Minute); !sf.Equal(want) || !st.Equal(to) {
		t.Errorf("üyelik penceresi %v–%v, want %v–%v", sf, st, want, to)
	}
	if f, _ := outboundScopeWindow(to.Add(-3*time.Hour), to); !f.Equal(to.Add(-3 * time.Hour).Truncate(5 * time.Minute)) {
		t.Errorf("uzun pencere daraltıldı: %v", f)
	}
	// all kapsamında prob koşmadan evet.
	var s *Store
	if in, err := s.OutboundHostInScope(t.Context(), "x", OutboundScopeAll, to.Add(-time.Hour), to); !in || err != nil {
		t.Errorf("all kapsamı: %v %v", in, err)
	}
	if in, err := s.OutboundHostInScope(t.Context(), "", OutboundScopeExternal, to.Add(-time.Hour), to); in || err != nil {
		t.Errorf("boş host: %v %v", in, err)
	}
}

// Her okuma: LIMIT + max_execution_time + zaman sınırlı WHERE; tablo yalnız
// iki sabitten; bind sayısı arg kurucusuyla birebir (clickhouse-go konumsal
// bind — fazla/eksik '?' çalışma anında patlar).
func TestOutboundSQLBounds(t *testing.T) {
	to := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	p := "/x"
	scopeSQL, scopeArgs := outboundScopeFilter(OutboundScopeExternal, from, to)
	type tc struct {
		name   string
		sql    string
		args   int
		oneHst bool
	}
	for _, table := range []string{outboundTableFine, outboundTableCoarse, "spans; DROP TABLE x"} {
		want := outboundTableOf(table)
		cases := []tc{
			{"liste", outboundHostsSQL(table, false, false, ""), 2, false},
			{"liste env+q+kapsam", outboundHostsSQL(table, true, true, scopeSQL), 4 + len(scopeArgs), false},
			{"spark", outboundSparkSQL(table, 120, false), 3, false},
			{"spark env", outboundSparkSQL(table, 120, true), 4, false},
			{"özet", outboundSummarySQL(table, false), len(outboundArgs("h", nil, "", from, to, "", "")), true},
			{"özet env", outboundSummarySQL(table, true), len(outboundArgs("h", nil, "", from, to, "e", "")), true},
			{"çağıranlar", outboundCallersSQL(table, true), len(outboundArgs("h", nil, "", from, to, "e", "")), true},
			{"trend", outboundTrendSQL(table, false, false, false), len(outboundArgs("h", nil, "", from, to, "", "")), true},
			{"odak trend", outboundTrendSQL(table, true, false, true), len(outboundArgs("h", &p, "", from, to, "e", "")), true},
			// v0.10.2671 — metot süzgeçli odak trendi ve yol sayfası.
			{"odak trend metot", outboundTrendSQL(table, true, true, true), len(outboundArgs("h", &p, "GET", from, to, "e", "")), true},
			{"yollar", outboundPathsSQL(table, OutboundPathsSort{Key: "p95Ms", Desc: true}, false, true, true),
				len(outboundArgs("h", nil, "", from, to, "e", "q")) + 2, true},
			{"yollar metot", outboundPathsSQL(table, OutboundPathsSort{Key: "calls", Desc: true}, true, true, true),
				len(outboundArgs("h", nil, "POST", from, to, "e", "q")) + 2, true},
		}
		for _, c := range cases {
			for _, must := range []string{"LIMIT ", "max_execution_time = ", "time_bucket >= ? AND time_bucket < ?", "FROM " + want + "\n"} {
				if !strings.Contains(c.sql, must) {
					t.Errorf("%s/%s: %q yok:\n%s", table, c.name, must, c.sql)
				}
			}
			if strings.Contains(c.sql, "FROM spans") || strings.Contains(c.sql, "DROP") {
				t.Errorf("%s/%s: tablo adı sabit dışından girdi", table, c.name)
			}
			if n := strings.Count(c.sql, "?"); n != c.args {
				t.Errorf("%s/%s: %d bind, arg kurucusu %d", table, c.name, n, c.args)
			}
			if c.oneHst && !strings.Contains(c.sql, "WHERE host = ?") {
				t.Errorf("%s/%s: tek host okuması ORDER BY önekini (host) kullanmıyor", table, c.name)
			}
		}
	}
	if n := strings.Count(outboundHostInScopeSQL(), "?"); n != 5 || !strings.Contains(outboundHostInScopeSQL(), "max_execution_time") {
		t.Errorf("üyelik probu: %d bind", n)
	}
}

// Sayım + kuantil literal'leri weighSQL'in tanıdığı biçimde: kapsamlı
// pencerede ağırlıklı ikizlere dönüşür (outbound MV'leri weightedMVs'de).
func TestOutboundSQLWeighable(t *testing.T) {
	cov := weightCov{since: time.Unix(1, 0), full: true}
	for name, sql := range map[string]string{
		"liste":  outboundHostsSQL(outboundTableFine, false, false, ""),
		"trend":  outboundTrendSQL(outboundTableFine, false, false, false),
		"yollar": outboundPathsSQL(outboundTableCoarse, OutboundPathsSort{Key: "calls", Desc: true}, false, false, false),
	} {
		w := weighSQLWith(cov, sql)
		for _, must := range []string{"w_span_count_state", "w_error_count_state", "w_duration_q_state"} {
			if !strings.Contains(w, must) {
				t.Errorf("%s: ağırlıklı ikiz %q yok", name, must)
			}
		}
		if weighSQLWith(weightCov{}, sql) != sql {
			t.Errorf("%s: kapalı kipte metin değişti", name)
		}
	}
}

func TestOutboundPathsSortAndPaging(t *testing.T) {
	for _, c := range []struct {
		key, order, wantKey string
		desc                bool
	}{
		{"", "", "calls", true},
		{"calls", "asc", "calls", false},
		{"p99Ms", "", "p99Ms", true},
		{"path", "", "path", false},
		{"path", "desc", "path", true},
		{"calls; DROP", "desc", "calls", true},
		{"errorRate", "bogus", "errorRate", true},
	} {
		got := ParseOutboundPathsSort(c.key, c.order)
		if got.Key != c.wantKey || got.Desc != c.desc {
			t.Errorf("ParseOutboundPathsSort(%q,%q) = %+v", c.key, c.order, got)
		}
	}
	// Beyaz liste dışı anahtar SQL'e girmez.
	if sql := outboundPathsSQL(outboundTableFine, OutboundPathsSort{Key: "x; DROP"}, false, false, false); strings.Contains(sql, "DROP") ||
		!strings.Contains(sql, "ORDER BY calls ASC, path ASC") {
		t.Errorf("sıralama beyaz listesi delindi:\n%s", sql)
	}
	for k, col := range outboundPathSortCols {
		if !strings.Contains(outboundPathsSQL(outboundTableFine, OutboundPathsSort{Key: k, Desc: true}, false, false, false), "ORDER BY "+col+" DESC, path ASC") {
			t.Errorf("sıralama %s → %s SQL'e yansımadı", k, col)
		}
	}
	for _, c := range []struct{ l, o, wl, wo int }{
		{0, 0, 50, 0}, {-3, -1, 50, 0}, {25, 10, 25, 10}, {5000, 99999, OutboundPathsMaxLimit, OutboundPathsMaxOffset},
	} {
		if l, o := ClampOutboundPaging(c.l, c.o, 50); l != c.wl || o != c.wo {
			t.Errorf("ClampOutboundPaging(%d,%d) = %d,%d", c.l, c.o, l, o)
		}
	}
	rows := []ExternalPathRow{
		{Path: "/b", Calls: 5, Errors: 1, ErrorRate: 20},
		{Path: "/a", Calls: 5, Errors: 0},
		{Path: "/c", Calls: 9, Errors: 3, ErrorRate: 33.3},
	}
	sortPathRows(rows, OutboundPathsSort{Key: "calls", Desc: true})
	if rows[0].Path != "/c" || rows[1].Path != "/a" || rows[2].Path != "/b" {
		t.Errorf("calls desc (eşitlikte yol artan): %v", rows)
	}
	sortPathRows(rows, OutboundPathsSort{Key: "path"})
	if rows[0].Path != "/a" || rows[2].Path != "/c" {
		t.Errorf("path asc: %v", rows)
	}
	if pg := pagePathRows(rows, 2, 1); len(pg) != 2 || pg[0].Path != "/b" {
		t.Errorf("sayfa 2/1: %v", pg)
	}
	if pg := pagePathRows(rows, 2, 5); len(pg) != 0 || pg == nil {
		t.Errorf("taşan offset boş dilim (null değil) vermeli: %#v", pg)
	}
	if f := filterPathsQ(rows, "B"); len(f) != 1 || f[0].Path != "/b" {
		t.Errorf("yol araması harf duyarsız: %v", f)
	}
	hs := []ExternalHost{{Host: "api.Vendor.test"}, {Host: "other"}}
	if f := filterExternalHostsQ(hs, "vendor"); len(f) != 1 {
		t.Errorf("host araması: %v", f)
	}
}

func TestOutboundSparkStepSec(t *testing.T) {
	to := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		w      time.Duration
		bucket int
		want   int
	}{
		{5 * time.Minute, 60, 60},
		{time.Hour, 60, 120},
		{6 * time.Hour, 60, 720},
		{24 * time.Hour, 300, 3000},
		{7 * 24 * time.Hour, 300, 20400},
		{time.Hour, 0, 300},
	} {
		got := outboundSparkStepSec(to.Add(-c.w), to, c.bucket)
		if got != c.want {
			t.Errorf("step(%v, %d) = %d, want %d", c.w, c.bucket, got, c.want)
		}
		b := c.bucket
		if b <= 0 {
			b = 300
		}
		if got%b != 0 || int(c.w/time.Second)/got > outboundSparkPoints+1 {
			t.Errorf("step(%v) = %d kova katı değil ya da nokta tavanını aşıyor", c.w, got)
		}
	}
}

func TestOutboundSummaryAndTrendPoint(t *testing.T) {
	sm := summaryFromCallers([]ExternalCaller{
		{Calls: 10, Errors: 1, AvgMs: 10, P99Ms: 50},
		{Calls: 30, Errors: 3, AvgMs: 30, P99Ms: 80},
	})
	if sm.Calls != 40 || sm.Errors != 4 || sm.ErrorRate != 10 || sm.AvgMs != 25 || sm.P99Ms != 80 || sm.Callers != 2 || sm.P50Ms != 0 {
		t.Errorf("summaryFromCallers: %+v", sm)
	}
	if z := summaryFromCallers(nil); z.Calls != 0 || z.ErrorRate != 0 {
		t.Errorf("boş çağıran: %+v", z)
	}
	for _, c := range []struct {
		sec     int
		rps, er float64
	}{{60, 2, 25}, {300, 0.4, 25}, {0, 0.4, 25}} {
		p := ExternalTrendPoint{Calls: 120, Errors: 30}
		trendPointOf(&p, c.sec)
		if p.Rps != c.rps || p.ErrorRate != c.er {
			t.Errorf("trendPointOf(%d): %+v", c.sec, p)
		}
	}
}

// TestOutboundMethodFilter — v0.10.2671 (External audit Dilim 4; operatör
// kararı 2026-12-20: "yol tablosu yol başına tek satır, yol detayına metot
// süzgeci"). Metot süzgeci yol sayfasının ve odak trendinin WHERE'ine
// `method = ?` olarak girer, bind'i host/yol'dan HEMEN sonra ve zaman
// aralığından önce gelir (outboundHostWhere sırası); süzgeçsiz metin
// öncekiyle bayt bayt aynı kalır. Bind sırası kayarsa clickhouse-go zaman
// değerini method kolonuna bağlar — sessiz boş sonuç.
func TestOutboundMethodFilter(t *testing.T) {
	to := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	p := "/v1/x"
	for _, c := range []struct {
		name   string
		sql    string
		method bool
	}{
		{"yollar", outboundPathsSQL(outboundTableFine, OutboundPathsSort{Key: "calls", Desc: true}, true, false, false), true},
		{"odak trend", outboundTrendSQL(outboundTableFine, true, true, false), true},
		{"yollar süzgeçsiz", outboundPathsSQL(outboundTableFine, OutboundPathsSort{Key: "calls", Desc: true}, false, false, false), false},
		{"özet", outboundSummarySQL(outboundTableFine, false), false},
		{"çağıranlar", outboundCallersSQL(outboundTableFine, false), false},
	} {
		has := strings.Contains(c.sql, "AND method = ?")
		if has != c.method {
			t.Errorf("%s: method yüklemi = %v, beklenen %v:\n%s", c.name, has, c.method, c.sql)
		}
		if c.method {
			// method yüklemi zaman aralığından ÖNCE (bind sırası).
			if strings.Index(c.sql, "AND method = ?") > strings.Index(c.sql, "time_bucket >= ?") {
				t.Errorf("%s: method yüklemi zaman aralığından sonra — bind sırası kayar", c.name)
			}
		}
	}
	args := outboundArgs("h", &p, "GET", from, to, "e", "")
	want := []any{"h", p, "GET", from, to, "e"}
	if len(args) != len(want) {
		t.Fatalf("args = %v", args)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Errorf("arg %d = %v, beklenen %v", i, args[i], want[i])
		}
	}
	if a := outboundArgs("h", nil, "", from, to, "", ""); len(a) != 3 {
		t.Errorf("süzgeçsiz args = %v", a)
	}
}

// v0.10.2706 — metot seçenekleri hostun / grubun TAMAMINDAN: metot ve arama
// yüklemi yok, tavan + süre + zaman sınırı var, yer tutucu sayısı bind sayısıyla eş.
func TestOutboundMethodOptionsSQL(t *testing.T) {
	to := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	q := OutboundReadQuery{From: from, To: to, Env: "e"}
	for name, c := range map[string]struct {
		sql  string
		args []any
	}{
		"host": {outboundHostMethodsSQL(outboundTableFine, true), outboundArgs("h", nil, "", from, to, "e", "")},
		"grup": {outboundGroupMethodsSQL(outboundTableFine, false, true, ""),
			outboundGroupKeyArgs("caller:a", outboundGrouping{}, from, q, nil, nil)},
	} {
		if strings.Contains(c.sql, "method = ?") || strings.Contains(c.sql, "positionCaseInsensitive") {
			t.Errorf("%s: seçenekler süzülüyor:\n%s", name, c.sql)
		}
		for _, want := range []string{"SELECT DISTINCT", "time_bucket >= ?", "LIMIT 50", "max_execution_time"} {
			if !strings.Contains(c.sql, want) {
				t.Errorf("%s: %q yok:\n%s", name, want, c.sql)
			}
		}
		if n := strings.Count(c.sql, "?"); n != len(c.args) {
			t.Errorf("%s: %d yer tutucu, %d bind", name, n, len(c.args))
		}
	}
}

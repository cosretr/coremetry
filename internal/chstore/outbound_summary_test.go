package chstore

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/config"
)

// outbound_summary_test.go — v0.10.2668 (External / giden çağrı audit'i,
// Dilim 2; operatör kararları 2026-12-20). outbound_summary_5m +
// outbound_summary_1m şemasını pinler:
//
//  1. katalog — ikisi de dilimin SONUNDA (konumsal pinler), 5m önce;
//  2. 1m metni 5m'den yalnız ad + kova ile ayrışır (kaskad yok, aynı
//     *Merge okuyucuları iki tabloda çalışır); TTL ikisinde de
//     retention.spans'in ilk değeri + ttl_only_drop_parts;
//  3. şekil — ORDER BY host ile başlar; LowCardinality YALNIZ method /
//     status_class; TDigest durumu; kaynak kapıları; CHECK 5; '?' yok;
//  4. host = topoloji düğüm adı (externalPeerHostSQL + geçit dönüşümü,
//     gw_groups ifadesi topology.go ile birebir);
//  5. yol tavanı — Go tablosu + SQL'in aynı sabitlerden üretildiği
//     (gerçek CH eşliği outbound_summary_chsmoke_test.go);
//  6. küme kipi + üç gün-bir kaydı + purge + örnekleme ağırlığı kaydı;
//  7. TTL bağı — spansRetentionMVs ve her birim (h/d) için ALTER metni.

var outboundTwins = map[string]string{"outbound_summary_1m": "outbound_summary_5m"}

func TestOutboundSummaryCatalogueLast(t *testing.T) {
	names := canonicalMVNames()
	n := len(names)
	if names[n-2] != "outbound_summary_5m" || names[n-1] != "outbound_summary_1m" {
		t.Fatalf("outbound çifti dilimin sonunda olmalı (5m, 1m): %v", names[n-3:])
	}
}

func TestOutboundSummary1mDerivesFrom5m(t *testing.T) {
	for fine, coarse := range outboundTwins {
		sib := sqlNormalize(canonicalMVDDL(coarse))
		got := sqlNormalize(canonicalMVDDL(fine))
		derived := strings.NewReplacer(coarse, fine, "INTERVAL 5 MINUTE", "INTERVAL 1 MINUTE").Replace(sib)
		if derived != got {
			t.Fatalf("1m 5m'den yalnız ad/kova ile ayrışmalı:\n5m→1m: %s\n   1m: %s", derived, got)
		}
		for _, name := range []string{fine, coarse} {
			ddl := sqlNormalize(canonicalMVDDL(name))
			states := regexp.MustCompile(`AS ([a-z_]+_state)`).FindAllString(ddl, -1)
			if len(states) != 4 {
				t.Fatalf("%s: 4 state kolonu beklenir, %d", name, len(states))
			}
			for _, want := range []string{
				"TTL toDate(time_bucket) + INTERVAL 30 DAY SETTINGS index_granularity = 8192, ttl_only_drop_parts = 1",
				"quantilesTDigestState(0.5, 0.95, 0.99)(duration) AS duration_q_state",
			} {
				if !strings.Contains(ddl, want) {
					t.Errorf("%s: %q yok", name, want)
				}
			}
			if strings.Contains(ddl, "POPULATE") || strings.Contains(ddl, "quantilesState") {
				t.Fatalf("%s: POPULATE / rezervuar quantilesState yasak", name)
			}
		}
	}
}

func TestOutboundSummaryShape(t *testing.T) {
	for _, name := range outboundRetentionMVs {
		ddl := sqlNormalize(canonicalMVDDL(name))
		if ddl == "" {
			t.Fatalf("%s katalogda yok", name)
		}
		if !strings.Contains(ddl, "ORDER BY (host, service_name, path, method, status_class, deploy_env, time_bucket)") {
			t.Errorf("%s: ORDER BY filtre öznesi (host) ile başlamalı", name)
		}
		// LowCardinality yalnız ölçülü küçük kümelere (clickhouse-schema C2/C3).
		if c := strings.Count(ddl, "LowCardinality(String)"); c != 2 {
			t.Errorf("%s: LowCardinality yalnız method + status_class (2), %d", name, c)
		}
		for _, want := range []string{
			"AS LowCardinality(String)) AS method",
			"AS LowCardinality(String)) AS status_class",
			"AS String) AS host",
			"AS String) AS path",
			"FROM spans WHERE kind = 'client' AND db_system = '' AND msg_system = '' AND " + sqlNormalize(externalPeerHostSQL) + " != ''",
			"GROUP BY service_name, deploy_env, host, method, path, status_class, time_bucket",
		} {
			if !strings.Contains(ddl, want) {
				t.Errorf("%s: %q yok", name, want)
			}
		}
		// CHECK 5 + clickhouse-go yer tutucuları: '?' konumsal arg, '{ad:Tip}'
		// sunucu parametresi sayılır (v0.10.1146 dersi).
		if strings.Contains(ddl, "IN (SELECT") || strings.Contains(ddl, "JOIN (SELECT") {
			t.Errorf("%s: tek satırda IN/JOIN (SELECT", name)
		}
		if strings.Contains(ddl, "?") || regexp.MustCompile(`\{[^}]*:[^}]*\}`).MatchString(ddl) {
			t.Errorf("%s: DDL '?' ya da '{…:…}' taşıyor — clickhouse-go yer tutucu sanar", name)
		}
		if strings.Contains(ddl, "sample_weight") {
			t.Errorf("%s: kanonik DDL sample_weight okumamalı — kolonsuz kurulumda ingest düşer", name)
		}
	}
}

// Host = topoloji ext: düğüm adı. gw_groups ifadesi topology.go infra
// pass'indekiyle BİREBİR (boşluk bağımsız) — ayrışırsa /external'ın MV
// satırları topology_edges_5m'in "Dış" kümesiyle eşleşmez.
func TestOutboundHostMatchesTopologyNode(t *testing.T) {
	b, err := os.ReadFile("topology.go")
	if err != nil {
		t.Fatal(err)
	}
	strip := func(s string) string { return strings.Join(strings.Fields(s), "") }
	src := strip(string(b))
	want := strip(strings.Replace(outboundGatewayGroupsSQL, gatewayPathRegex, "`+gatewayPathRegex+`", 1) + " AS gw_groups")
	if !strings.Contains(src, want) {
		t.Fatalf("topology.go gw_groups ifadesi outboundGatewayGroupsSQL ile ayrıştı:\n%s", outboundGatewayGroupsSQL)
	}
	if !strings.Contains(src, strip("concat('ext:', `+gatewayExtExpr(\"infra_host\")+`)")) {
		t.Fatal("topology.go ext düğümünü artık gatewayExtExpr(infra_host) ile adlandırmıyor")
	}
	h := outboundHostSQL()
	if strings.Contains(h, "gw_groups") {
		t.Fatal("MV ifadesi alias'a dayanmamalı (SELECT kolonuna dönüşür)")
	}
	for _, part := range []string{externalPeerHostSQL, outboundGatewayGroupsSQL, "concat(", "'@'", "':'"} {
		if !strings.Contains(h, part) {
			t.Errorf("host ifadesi %q taşımıyor", part)
		}
	}
}

func TestCapOutboundPath(t *testing.T) {
	long := strings.Repeat("z", 65) // hex olmayan harf: {id} kuralına takılmasın
	ok64 := strings.Repeat("y", 64)
	seg := strings.Repeat("q", 60)
	cases := []struct{ name, raw, want string }{
		{"URL yok → boş (kökten ayrı)", "", ""},
		{"kök", "http://h", "/"},
		{"kök eğik çizgi", "https://h/", "/"},
		{"query + fragment düşer", "https://h/a/b?x=1#f", "/a/b"},
		{"göreli, baş eğik çizgisiz", "a/b", "/a/b"},
		{"{id} kuralları tavandan ÖNCE", "/orders/12345/items/550e8400-e29b-41d4-a716-446655440000", "/orders/{id}/items/{id}"},
		{"ilk 4 segment", "https://h/v1/a/b/c/d/e", "/v1/a/b/c"},
		{"tam 4 segment dokunulmaz", "/v1/a/b/c", "/v1/a/b/c"},
		{"64 bayt segment kalır", "/x/" + ok64, "/x/" + ok64},
		{"65 bayt segment {long}", "/x/" + long + "/y", "/x/{long}/y"},
		{"toplam 200 bayt", "/" + seg + "/" + seg + "/" + seg + "/" + seg, ("/" + seg + "/" + seg + "/" + seg + "/" + seg)[:200]},
		{"çift eğik çizgi", "/a//b/", "/a/b"},
		{"http_route şablonu", "/users/{id}", "/users/{id}"},
		// Bugünkü davranış (açık karar): geçit öneki yolun parçası kalır.
		{"çıkış geçidi yolu", "https://gw.example.internal/10.0.0.1_8080/OrderSvc/api/v1/x", "/10.0.0.1_8080/OrderSvc/api/v1"},
	}
	for _, c := range cases {
		got := outboundPathOf(c.raw)
		if got != c.want {
			t.Errorf("%s: outboundPathOf(%q) = %q, want %q", c.name, c.raw, got, c.want)
		}
		if len(got) > outboundPathMaxLen {
			t.Errorf("%s: tavan aşıldı (%d)", c.name, len(got))
		}
		if got != "" && outboundPathOf(got) != got {
			t.Errorf("%s: idempotent değil: %q → %q", c.name, got, outboundPathOf(got))
		}
	}
}

// Go ve SQL tavanı AYNI sabitlerden üretilir; normalize kuralları
// externalPathNormalizeSQL üzerinden (tek liste) iner.
func TestOutboundPathSQLSingleSource(t *testing.T) {
	sql := outboundPathSQL()
	if !strings.Contains(sql, externalPathURLSQL+" = ''") {
		t.Error("URL'siz span boş yol almalı")
	}
	if !strings.Contains(sql, "replaceRegexpAll(concat(") || !strings.Contains(sql, externalPathSlashCollapse) {
		t.Error("normalize ifadesi (externalPathNormalizeSQL) yok")
	}
	for _, r := range externalPathRules {
		if !strings.Contains(sql, "'"+r.Pattern+"', '"+r.Replace+"'") {
			t.Errorf("kural SQL'e inmemiş: %s", r.Why)
		}
	}
	for _, want := range []string{
		"if(length(x) > 64, '{long}', x)",
		"arraySlice(arrayFilter(x -> x != '', splitByChar('/', ",
		"), 1, 4)",
		"), 1, 200)",
		"cutQueryStringAndFragment(",
		"startsWith(",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL %q taşımıyor", want)
		}
	}
	if outboundPathMaxSegments != 4 || outboundPathMaxSegmentLen != 64 || outboundPathMaxLen != 200 {
		t.Fatal("tavan operatör kararından (4 segment, 64, 200) ayrıştı — karar değiştiyse audit'e yaz")
	}
}

func TestOutboundStatusClass(t *testing.T) {
	cases := []struct {
		http uint16
		code string
		want string
	}{
		{200, "ok", "2xx"}, {204, "unset", "2xx"}, {301, "unset", "3xx"},
		{404, "error", "4xx"}, {503, "error", "5xx"}, {101, "unset", "1xx"},
		{0, "error", "err"}, {0, "ok", ""}, {0, "unset", ""}, {600, "error", "err"}, {99, "unset", ""},
	}
	for _, c := range cases {
		if got := outboundStatusClass(c.http, c.code); got != c.want {
			t.Errorf("outboundStatusClass(%d,%q) = %q, want %q", c.http, c.code, got, c.want)
		}
	}
}

func TestOutboundSummaryClusterDDL(t *testing.T) {
	for _, name := range outboundRetentionMVs {
		if !highVolumeTables[name] || !tablesWithoutTraceID[name] || defaultShardPolicy[name] != "cityHash64(host)" {
			t.Fatalf("%s: gün-bir üç kayıt eksik", name)
		}
		purged := false
		for _, n := range telemetryPurgeTables {
			purged = purged || n == name
		}
		if !purged {
			t.Fatalf("%s telemetri purge listesinde yok", name)
		}
		s := &Store{cfg: config.CHConfig{ClusterName: "c", ReplicaPath: "/p"}}
		got := s.adaptDDL(canonicalMVDDL(name))
		if len(got) != 2 {
			t.Fatalf("%s küme kipi: _local MV + Distributed beklenir, %d ifade", name, len(got))
		}
		local := sqlNormalize(got[0])
		for _, want := range []string{
			"CREATE MATERIALIZED VIEW IF NOT EXISTS " + name + "_local ON CLUSTER `c` ",
			"ENGINE = ReplicatedAggregatingMergeTree('/p/{shard}/" + name + "', '{replica}')",
			"FROM spans_local WHERE kind = 'client'",
		} {
			if !strings.Contains(local, want) {
				t.Errorf("%s _local DDL %q taşımıyor:\n%s", name, want, local)
			}
		}
		wrap := "CREATE TABLE IF NOT EXISTS " + name + " ON CLUSTER `c` AS " + name + "_local " +
			"ENGINE = Distributed(`c`, currentDatabase(), " + name + "_local, cityHash64(host))"
		if got[1] != wrap {
			t.Errorf("Distributed sarmalayıcı:\n got: %s\nwant: %s", got[1], wrap)
		}
	}
}

func TestOutboundSummaryWeighted(t *testing.T) {
	for _, name := range outboundRetentionMVs {
		cols, ok := weightedMVs[name]
		if !ok || len(cols) != 4 {
			t.Fatalf("%s: weightedMVs kaydı yok", name)
		}
		want := 5 * time.Minute
		if strings.HasSuffix(name, "_1m") {
			want = time.Minute
		}
		if weightedMVBucket(name) != want {
			t.Fatalf("%s: kapsama hizası %s olmalı", name, want)
		}
		w := weightMVDDL(canonicalMVDDL(name))
		for _, c := range []string{"w_span_count_state", "w_error_count_state", "w_duration_sum_state", "w_duration_q_state"} {
			if !strings.Contains(w, " AS "+c) {
				t.Errorf("%s: ağırlıklı CREATE %s taşımıyor", name, c)
			}
		}
	}
}

// TTL = retention.spans (operatör kararı). v0.6.36 birim-karıştırma kuralı:
// HER birim — saat satır düzeyi (toDateTime), gün partition hizalı (toDate).
func TestOutboundRetentionTTL(t *testing.T) {
	got := map[string]bool{}
	for _, mv := range spansRetentionMVs() {
		got[mv] = true
	}
	for _, mv := range append([]string{"trace_summary_5m", "trace_service_index_5m"}, outboundRetentionMVs...) {
		if !got[mv] {
			t.Fatalf("%s spansRetentionMVs'te yok — applyTraceMVTTL TTL'ini bağlamaz", mv)
		}
	}
	cases := []struct{ val, ttl string }{
		{"30d", "toDate(time_bucket) + INTERVAL 30 DAY"},
		{"7d", "toDate(time_bucket) + INTERVAL 7 DAY"},
		{"48h", "toDateTime(time_bucket) + INTERVAL 48 HOUR"},
		{"6h", "toDateTime(time_bucket) + INTERVAL 6 HOUR"},
	}
	for _, c := range cases {
		ttl, err := buildRetentionTTL(c.val, "time_bucket")
		if err != nil || ttl != c.ttl {
			t.Fatalf("%s: ttl=%q err=%v, want %q", c.val, ttl, err, c.ttl)
		}
		stmts := traceMVTTLStmts(".inner_id.x", "", ttl)
		if stmts[0] != "ALTER TABLE `.inner_id.x` MODIFY SETTING ttl_only_drop_parts = 1" ||
			stmts[1] != "ALTER TABLE `.inner_id.x` MODIFY TTL "+c.ttl+" SETTINGS materialize_ttl_after_modify = 0, alter_sync = 0" {
			t.Errorf("%s: %v", c.val, stmts)
		}
		if strings.HasSuffix(c.val, "h") && strings.Contains(ttl, "toDate(") {
			t.Errorf("%s: saatlik TTL toDate() ile sarılmış (v0.6.36)", c.val)
		}
	}
}

package chstore

// outbound_summary.go — v0.10.2668 (External / giden çağrı audit'i, Dilim 2;
// docs/audit/external-outbound-audit.md §A "Veri", operatör kararları
// 2026-12-20). outbound_summary_1m + outbound_summary_5m combined MV'lerinin
// SELECT gövdesi ve yol tavanının TEK kaynağı.
//
// NEDEN: /external bugün topology_edges_5m'den okuyor — Go işçisinin yazdığı
// düz tablo, satırda tek bir p99 nokta tahmini var (TDigest durumu yok), kova
// 5 dk, ortam ORDER BY dışında. Host düzeyinde p50/p95, gerçek pencere p99'u,
// 1 dk seri ve ortam süzgeci bu kaynaktan verilemiyor; yol kırılımı ham spans
// (≤ 6 sa, ≤ 10 satır). Bu iki MV giden HTTP/RPC client span'lerini INSERT
// anında (servis, ortam, host, metot, normalize yol, durum sınıfı) başına
// TDigest durumuyla toplar.
//
// İki MV spans'ten BAĞIMSIZ beslenir (kaskad yok; db_summary_1m /
// messaging_summary_1m emsali). 1m metni 5m'den yalnız ad + kova ile ayrışır
// (outbound_summary_test.go türetir). TTL ikisinde de retention.spans
// (operatör kararı): CREATE'teki 30 gün yalnız taze kurulumun ilk değeri,
// açılışta ve admin retention PUT'unda applyTraceMVTTL inner tabloya
// MODIFY TTL ile gerçek değeri yazar (retention_trace_mv.go). Geriye DOLMAZ.
//
// Kaynak (topology.go infra pass'in ext dallarıyla aynı kapılar, "cevapsız"
// HARİÇ — MV INSERT anında başka span göremez; audit "Dış tanımı"):
//
//	kind = 'client' AND db_system = '' AND msg_system = '' AND host zinciri dolu
//
// Host = topoloji düğüm adı (ext: öneki olmadan): externalPeerHostSQL zinciri
// + çıkış geçidi dönüşümü (gatewayExtExpr → "<Svc>@<host>:<port>"). Audit
// §5'in notu: yol okuması (external_paths.go) geçidi ham host ile eşliyor,
// topoloji geçit adını kullanıyor; MV TOPOLOJİ adını kullanır ki Dilim 3
// okuması topology_edges_5m'in "Dış" kümesiyle aynı anahtarla birleşsin.
//
// Kardinalite: MV INSERT anında top-N yapamaz, tavan ifadenin içinde
// (operatör kararı, soru 2): mevcut {id} kuralları (externalPathRules) →
// ilk outboundPathMaxSegments segment → outboundPathMaxSegmentLen'den uzun
// segment outboundPathLongToken → toplam outboundPathMaxLen bayt. Go
// (outboundPathOf) ve SQL (outboundPathSQL) AYNI sabitlerden üretilir;
// eşlik gerçek CH'ye karşı outbound_summary_chsmoke_test.go'da.
//
// PII redaksiyonu DEĞİL: query string yalnız kardinalite için düşer
// (external_paths.go ile aynı), değerler maskelenmez.

import (
	"fmt"
	"strings"
)

const (
	// outboundPathMaxSegments — normalize yolun tutulan baştaki segment sayısı.
	outboundPathMaxSegments = 4
	// outboundPathMaxSegmentLen — bundan UZUN segment outboundPathLongToken olur
	// (bayt; CH length() ile Go len() aynı birimi sayar).
	outboundPathMaxSegmentLen = 64
	// outboundPathMaxLen — tavanlı yolun azami bayt uzunluğu.
	outboundPathMaxLen = 200
	// outboundPathLongToken — uzun segment yer tutucusu. '{…}' içinde ':' YOK:
	// clickhouse-go '{ad:Tip}' biçimini sunucu tarafı parametre sayar.
	outboundPathLongToken = "{long}"
)

// outboundRetentionMVs — satır TTL'i retention.spans'i izleyen outbound MV'leri
// (spansRetentionMVs üzerinden applyTraceMVTTL'e girer).
var outboundRetentionMVs = []string{"outbound_summary_5m", "outbound_summary_1m"}

// capOutboundPath — SAF; normalizeExternalPath çıktısına tavanı uygular.
// Boş segmentler (kök, sondaki '/') sayılmaz; kök "/" kalır.
func capOutboundPath(norm string) string {
	segs := make([]string, 0, outboundPathMaxSegments)
	for _, s := range strings.Split(norm, "/") {
		if s == "" {
			continue
		}
		if len(segs) == outboundPathMaxSegments {
			break
		}
		if len(s) > outboundPathMaxSegmentLen {
			s = outboundPathLongToken
		}
		segs = append(segs, s)
	}
	out := "/" + strings.Join(segs, "/")
	if len(out) > outboundPathMaxLen {
		out = out[:outboundPathMaxLen]
	}
	return out
}

// outboundPathOf — SAF; MV'nin `path` kolonunun Go karşılığı. raw =
// externalPathURLSQL zincirinin değeri. URL'siz span (çoğu RPC) "" verir —
// kök "/" çağrısından ayrı tutulur.
func outboundPathOf(raw string) string {
	if raw == "" {
		return ""
	}
	return capOutboundPath(normalizeExternalPath(raw))
}

// outboundPathCapSQL — capOutboundPath'in CH ifadesi. `in` normalize edilmiş
// (sonunda guard '/' olabilen) yol ifadesi.
func outboundPathCapSQL(in string) string {
	return fmt.Sprintf("substring(concat('/', arrayStringConcat(arrayMap(x -> if(length(x) > %d, '%s', x), "+
		"arraySlice(arrayFilter(x -> x != '', splitByChar('/', %s)), 1, %d)), '/')), 1, %d)",
		outboundPathMaxSegmentLen, outboundPathLongToken, in, outboundPathMaxSegments, outboundPathMaxLen)
}

// outboundPathSQL — MV `path` kolonu: URL zinciri → yol (şema+host, query,
// fragment düşer; baştaki '/' garanti — Go externalURLToPath ile aynı) →
// externalPathNormalizeSQL → tavan. Zincir boşsa boş dize.
func outboundPathSQL() string {
	u := externalPathURLSQL
	bp := "if(position(" + u + ", '://') > 0, path(" + u + "), cutQueryStringAndFragment(" + u + "))"
	lead := "if(startsWith(" + bp + ", '/'), " + bp + ", concat('/', " + bp + "))"
	return "if(" + u + " = '', '', " + outboundPathCapSQL(externalPathNormalizeSQL(lead)) + ")"
}

// outboundGatewayGroupsSQL — topology.go infra pass'indeki gw_groups alias'ının
// ifadesi (eşliği outbound_summary_test.go pinler). MV'de alias SELECT
// kolonuna dönüşeceği için satır içine gömülür; CH aynı alt ifadeyi bir kez
// hesaplar.
var outboundGatewayGroupsSQL = "extractGroups(coalesce(" +
	"nullIf(attr_values[indexOf(attr_keys, 'url.full')], ''), " +
	"nullIf(attr_values[indexOf(attr_keys, 'http.url')], ''), " +
	"''), '" + gatewayPathRegex + "')"

// outboundHostSQL — MV `host` kolonu: topoloji ext: düğüm adı, önek olmadan.
func outboundHostSQL() string {
	return strings.ReplaceAll(gatewayExtExpr(externalPeerHostSQL), "gw_groups", outboundGatewayGroupsSQL)
}

// outboundMethodSQL — HTTP metodu, yoksa RPC sistemi (grpc, …), yoksa boş dize.
const outboundMethodSQL = "if(http_method != '', http_method, rpc_system)"

// outboundStatusClassSQL — '1xx'…'5xx' HTTP durumundan; HTTP durumu yoksa
// span hatalıysa 'err'; aksi boş dize.
const outboundStatusClassSQL = "multiIf(http_status >= 100 AND http_status < 600, " +
	"concat(toString(intDiv(http_status, 100)), 'xx'), status_code = 'error', 'err', '')"

// outboundStatusClass — SAF; outboundStatusClassSQL'in Go karşılığı (Dilim 3
// okuyucusu ve eşlik testi için).
func outboundStatusClass(httpStatus uint16, statusCode string) string {
	switch {
	case httpStatus >= 100 && httpStatus < 600:
		return fmt.Sprintf("%dxx", httpStatus/100)
	case statusCode == "error":
		return "err"
	}
	return ""
}

// outboundSourceWhereSQL — MV popülasyonu.
var outboundSourceWhereSQL = "kind = 'client' AND db_system = '' AND msg_system = '' AND " +
	externalPeerHostSQL + " != ''"

// outboundMVSelect — iki MV'nin ortak SELECT gövdesi (" AS SELECT" sonrası).
// bucketMin: kova dakikası (1 | 5). host/path düz String (yüksek kardinalite,
// clickhouse-schema C2/C3); method/status_class LowCardinality (ölçülü küçük
// küme: HTTP metotları + rpc sistemleri; 6 durum sınıfı).
func outboundMVSelect(bucketMin int) string {
	return fmt.Sprintf(`
		   service_name,
		   deploy_env,
		   CAST(%s AS String)                            AS host,
		   CAST(%s AS LowCardinality(String))            AS method,
		   CAST(%s AS String)                            AS path,
		   CAST(%s AS LowCardinality(String))            AS status_class,
		   toStartOfInterval(time, INTERVAL %d MINUTE)   AS time_bucket,
		   countState()                                  AS span_count_state,
		   countIfState(status_code = 'error')           AS error_count_state,
		   sumState(duration)                            AS duration_sum_state,
		   quantilesTDigestState(0.5, 0.95, 0.99)(duration)  AS duration_q_state
		 FROM spans
		 WHERE %s
		 GROUP BY service_name, deploy_env, host, method, path, status_class, time_bucket`,
		outboundHostSQL(), outboundMethodSQL, outboundPathSQL(), outboundStatusClassSQL,
		bucketMin, outboundSourceWhereSQL)
}

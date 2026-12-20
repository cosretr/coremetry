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
// + çıkış geçidi dönüşümü (gatewayExtExpr → "<Svc>@<host>:<port>"). MV
// TOPOLOJİ adını kullanır ki Dilim 3 okuması topology_edges_5m'in "Dış"
// kümesiyle aynı anahtarla birleşsin. (Audit §5'in notu — ham yol okuması
// geçidi ham host ile eşliyordu — v0.10.2670'te kapandı: external_paths.go
// da outboundHostSQL ile eşler.)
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
//
// v0.10.2670 (Dilim 2b, operatör kararları 2026-12-20) — yol anahtarı:
//
//  1. Çıkış geçidi öneki `/<ip>_<port>/<Svc>` yoldan sökülür: host kolonu
//     zaten "<Svc>@<ip>:<port>" (gatewayExtExpr), üç bileşenin üçü de
//     hostta; yolda tekrar etmeleri 4 segment tavanının ikisini yiyordu.
//     Söküm koşulu host dönüşümüyle AYNI (gatewayCondExpr) + yolun önekle
//     gerçekten başlaması.
//  2. URL'siz RPC çağrısında yol = "/<rpc.service>/<rpc.method>" (HTTP
//     yollarıyla aynı biçim, aynı normalize + tavan).
//  3. 4 segmentte kesilen yolun sonuna outboundPathTruncMark ("/…"),
//     yalnız gerçekten kesildiyse; işaret 200 bayt tavanının İÇİNDE.
//
// Aynı anahtar ham geri dönüş okumasında da üretilir (external_paths.go
// externalPathsSQL outboundPathSQL'i gruplar) — MV ile geri dönüşün yol
// satırları birbirine karşılık gelir.

import (
	"fmt"
	"regexp"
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
	// outboundPathTruncMark — v0.10.2670: outboundPathMaxSegments'te kesilen
	// yolun sonuna eklenir (yalnız gerçekten kesildiyse). outboundPathMaxLen
	// bu işareti İÇERİR. '?' ve '{…:…}' yok (bind güvenli).
	outboundPathTruncMark = "/…"
)

// outboundRetentionMVs — satır TTL'i retention.spans'i izleyen outbound MV'leri
// (spansRetentionMVs üzerinden applyTraceMVTTL'e girer; v0.10.2670'ten beri
// saatlik partition enforcer'ında da: mvRetentionTargets, spans + 1 gün).
var outboundRetentionMVs = []string{"outbound_summary_5m", "outbound_summary_1m"}

// capOutboundPath — SAF; normalize yola tavanı uygular. Boş segmentler
// (kök, sondaki '/') sayılmaz; kök "/" kalır. outboundPathMaxSegments'ten
// fazla segment varsa ilk outboundPathMaxSegments tutulur ve sonuna
// outboundPathTruncMark eklenir; toplam outboundPathMaxLen baytı aşmaz
// (kesilmiş yolda gövde işarete yer açacak kadar kısalır, sondaki '/'
// atılır ki "//…" olmasın).
func capOutboundPath(norm string) string {
	segs := make([]string, 0, outboundPathMaxSegments)
	truncated := false
	for _, s := range strings.Split(norm, "/") {
		if s == "" {
			continue
		}
		if len(segs) == outboundPathMaxSegments {
			truncated = true
			break
		}
		if len(s) > outboundPathMaxSegmentLen {
			s = outboundPathLongToken
		}
		segs = append(segs, s)
	}
	out := "/" + strings.Join(segs, "/")
	if truncated {
		if lim := outboundPathMaxLen - len(outboundPathTruncMark); len(out) > lim {
			out = out[:lim]
		}
		return strings.TrimRight(out, "/") + outboundPathTruncMark
	}
	if len(out) > outboundPathMaxLen {
		out = out[:outboundPathMaxLen]
	}
	return out
}

// outboundPathSpan — outboundPathOf'un girdisi: MV ifadesinin okuduğu span
// alanlarının Go karşılığı (eşlik testleri bunları attr'lardan kurar).
type outboundPathSpan struct {
	URL        string // externalPathURLSQL zincirinin değeri
	GatewayURL string // coalesce(url.full, http.url) — outboundGatewayGroupsSQL'in kaynağı
	PeerHost   string // externalPeerHostSQL zincirinin değeri (gatewayHosts koşulu)
	RPCService string // attr rpc.service
	RPCMethod  string // rpc_method kolonu (attr rpc.method)
}

// gatewayPathRe — gatewayPathRegex'in Go derlemesi (RE2; '\x3F' Go'da da
// '?' kaçışıdır, CH'de dize kaçışıyla aynı karaktere iner).
var gatewayPathRe = regexp.MustCompile(gatewayPathRegex)

// gatewayGroupsOf — SAF; extractGroups(gwURL, gatewayPathRegex) +
// gatewayCondExpr koşulunun Go karşılığı. Geçit değilse nil; aksi
// [<ip|host>, <port>, <Svc>].
func gatewayGroupsOf(gwURL, peerHost string) []string {
	m := gatewayPathRe.FindStringSubmatch(gwURL)
	if len(m) != 4 {
		return nil
	}
	if len(gatewayHosts) > 0 {
		in := false
		for _, h := range gatewayHosts {
			in = in || h == peerHost
		}
		if !in {
			return nil
		}
	}
	return m[1:]
}

// outboundPathSourceOf — SAF; outboundPathSourceSQL'in Go karşılığı: URL
// zinciri, yoksa "/<rpc.service>/<rpc.method>" (ikisi de boşsa boş dize).
func outboundPathSourceOf(sp outboundPathSpan) string {
	if sp.URL != "" {
		return sp.URL
	}
	if sp.RPCService == "" && sp.RPCMethod == "" {
		return ""
	}
	return "/" + sp.RPCService + "/" + sp.RPCMethod
}

// outboundPathOf — SAF; MV'nin `path` kolonunun Go karşılığı. Kaynağı
// olmayan span (URL yok, RPC alanı yok) "" verir — kök "/" çağrısından
// ayrı tutulur.
func outboundPathOf(sp outboundPathSpan) string {
	src := outboundPathSourceOf(sp)
	if src == "" {
		return ""
	}
	bp := externalURLToPath(src)
	if g := gatewayGroupsOf(sp.GatewayURL, sp.PeerHost); g != nil {
		bp = strings.TrimPrefix(bp, "/"+g[0]+"_"+g[1]+"/"+g[2])
	}
	return capOutboundPath(normalizeExternalBasePath("/" + bp))
}

// outboundPathCapSQL — capOutboundPath'in CH ifadesi. `in` normalize edilmiş
// (sonunda guard '/' olabilen) yol ifadesi. Segment dizisi lambda ile BİR
// kez bağlanır (kesilme sınaması ve gövde aynı diziyi okur; metin `in`'i
// iki kez gömmez).
func outboundPathCapSQL(in string) string {
	body := fmt.Sprintf("concat('/', arrayStringConcat(arrayMap(x -> if(length(x) > %d, '%s', x), arraySlice(s, 1, %d)), '/'))",
		outboundPathMaxSegmentLen, outboundPathLongToken, outboundPathMaxSegments)
	return fmt.Sprintf("arrayElement(arrayMap(s -> if(length(s) > %d, "+
		"concat(trim(TRAILING '/' FROM substring(%s, 1, %d)), '%s'), substring(%s, 1, %d)), "+
		"[arrayFilter(x -> x != '', splitByChar('/', %s))]), 1)",
		outboundPathMaxSegments, body, outboundPathMaxLen-len(outboundPathTruncMark), outboundPathTruncMark,
		body, outboundPathMaxLen, in)
}

// outboundRPCServiceSQL — rpc.service attr'ı (kolonu yok; rpc.method
// rpc_method kolonunda).
const outboundRPCServiceSQL = "attr_values[indexOf(attr_keys, 'rpc.service')]"

// outboundPathSourceSQL — yolun kaynağı: externalPathURLSQL zinciri, o boşsa
// "/<rpc.service>/<rpc.method>". İkisi de boşken concat "//" verir, nullIf
// onu eler → boş dize. Zincirin öğeleri externalPathURLSQL'den (tek liste).
var outboundPathSourceSQL = strings.TrimSuffix(externalPathURLSQL, ", '')") +
	", nullIf(concat('/', " + outboundRPCServiceSQL + ", '/', rpc_method), '//'), '')"

// outboundPathSQL — MV `path` kolonu: kaynak (URL zinciri | RPC) → yol
// (şema+host, query, fragment düşer — Go externalURLToPath ile aynı) →
// geçit öneki söküm (host dönüşümüyle aynı koşul) → baş '/' (normalize
// "//"yi teke indirir) → externalPathNormalizeSQL → tavan + kesme işareti.
// Kaynak boşsa boş dize.
func outboundPathSQL() string {
	src := outboundPathSourceSQL
	bp := "if(position(" + src + ", '://') > 0, path(" + src + "), cutQueryStringAndFragment(" + src + "))"
	g := outboundGatewayGroupsSQL
	cond := strings.ReplaceAll(gatewayCondExpr(externalPeerHostSQL), "gw_groups", g)
	prefix := "concat('/', " + g + "[1], '_', " + g + "[2], '/', " + g + "[3])"
	strip := "substring(" + bp + ", if(" + cond + " AND startsWith(" + bp + ", " + prefix + "), length(" + prefix + "), 0) + 1)"
	return "if(" + src + " = '', '', " + outboundPathCapSQL(externalPathNormalizeSQL("concat('/', "+strip+")")) + ")"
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

// outboundMVSelect10s — v0.10.2673: outbound_summary_10s gövdesi. Host
// ifadesi, popülasyon (WHERE) ve dört state outboundMVSelect ile AYNI
// sabitlerden; boyutlar yalnız (deploy_env, host). Kardinalite: kova başına
// satır ≤ etkin (host, ortam) çifti — host kümesi 1m'inkiyle aynı (topoloji
// düğüm adı), yol / metot / durum / servis çarpanı yok.
func outboundMVSelect10s() string {
	return fmt.Sprintf(`
		   deploy_env,
		   CAST(%s AS String)                            AS host,
		   toStartOfInterval(time, INTERVAL 10 SECOND)   AS time_bucket,
		   countState()                                  AS span_count_state,
		   countIfState(status_code = 'error')           AS error_count_state,
		   sumState(duration)                            AS duration_sum_state,
		   quantilesTDigestState(0.5, 0.95, 0.99)(duration)  AS duration_q_state
		 FROM spans
		 WHERE %s
		 GROUP BY deploy_env, host, time_bucket`,
		outboundHostSQL(), outboundSourceWhereSQL)
}

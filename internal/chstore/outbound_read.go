package chstore

// outbound_read.go — v0.10.2669 (External / giden çağrı audit'i, Dilim 3;
// docs/audit/external-outbound-audit.md §A "1m + 5m kademesi", "Dış tanımı",
// operatör kararları 2026-12-20 soru 1 ve 3). outbound_summary_{1m,5m}
// MV'lerinin (Dilim 2, outbound_summary.go) OKUYUCUSU: /api/external listesi,
// host detayı ve sunucu sayfalı yol tablosu.
//
// KAYNAK SEÇİMİ (outboundGrainFor + OutboundPlanFor):
//
//	pencere ≤ 6 sa VE outbound_summary_1m pencere başını kapsıyor → 1m, 60 sn
//	aksi hâlde outbound_summary_5m pencere başını kapsıyor        → 5m, 300 sn
//	ikisi de kapsamıyor                                            → ESKİ OKUMA
//
// v0.10.2673 — host detayının TREND okuması (yalnız o) üçüncü kademeyi
// görür (outboundTrendGrainFor, OutboundHostPlan): MV yolunda, pencere ≤ 3 sa
// VE başı son 24 sa içinde VE outbound_summary_10s pencere başını kapsıyorsa
// 10 sn kova; aksi planın kendi kovası. Karolar, çağıranlar, ilk 10 yol,
// liste, sparkline, yol sayfası ve odak yolu trendi (10s tabloda yol yok)
// ile CoSRE okumaları değişmez.
//
// MV'ler geriye DOLMAZ (tablolar kurulumla başlar). Kapsamayan pencerede
// eksik bir MV toplamı çizmek yerine bugünkü okuma servis edilir: liste ve
// detay topology_edges_5m'den (GetExternalHosts / GetExternalHostDetail),
// yol tablosu ham spans'ten (GetExternalHostPaths, ≤ 6 sa). Yanıt bunu
// `source` alanıyla AÇIKÇA söyler; eski kaynak ortam süzgecini ya da "Tümü"
// kapsamını ifade edemiyorsa `envIgnored` / `scopeIgnored` ile ilan eder
// (clickhouse-schema §7 (c): daraltamayan cevap sessizce genişlemez).
//
// "DIŞ" KAPSAMI (operatör kararı soru 3) — TANIM TEK YERDE:
// outboundExternalHostSetSQL. Bugünkü /api/external kümesiyle aynı: host
// topology_edges_5m'in node_kind='external' kümesinde VE enstrümante servis
// dışlamasını (extPeerIsServiceSQL, v0.10.1266/1344) geçiyor. MV'nin host
// kolonu topoloji ext: düğüm adının önek-siz hâli olduğu için (Dilim 2)
// eşleşme birebir. "Tümü" = MV'deki her giden host (küme içi
// *.svc.cluster.local, ingress host'ları dahil). CoSRE Dilim 5 aynı
// fonksiyonları kullanır (OutboundHostInScope).
//
// Üyelik penceresi en az outboundScopeMinLookback (1 sa): topoloji işçisi
// tamamlanmış 5 dk kovaları yazar; 5-15 dakikalık bir pencerede kenar
// tablosu henüz boş olabilir ve "Dış" kapsamı sahte bir boş liste verirdi.
// Üyelik bir SINIFLANDIRMADIR, sayım değil — geniş pencere sayıları
// değiştirmez, yalnız hangi hostların sayılacağını belirler.
//
// SINIRLAR (CLAUDE.md sert kısıt + clickhouse-schema): her okuma zaman
// sınırlı WHERE (time_bucket ≥ kovaya hizalı from, < to), LIMIT ve
// SETTINGS max_execution_time taşır; tek host okumaları ORDER BY önekini
// (host, …) kullanır. Tablo adları SQL'e YALNIZ sabitlerden girer
// (outboundTableOf). Sayım ve kuantiller weighSQL'den geçer (outbound MV'leri
// weightedMVs'de, Dilim 2): örnekleme kipi kapalıyken metin birebir aynı.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

// Outbound MV tabloları — SQL'e YALNIZ bu sabitlerden girer.
const (
	outboundTableFine   = "outbound_summary_1m"
	outboundTableCoarse = "outbound_summary_5m"
	// outboundTable10s — v0.10.2673: host düzeyi 10 sn ikiz (yol / servis
	// boyutu yok); YALNIZ host trendi okur (outboundTrendTableOf).
	outboundTable10s = "outbound_summary_10s"
)

// v0.10.2673 — 10 sn kademesi (operatör kararı 2026-12-20, "grafikler daha
// güzel gözüksün, metrik kadar iyi"; db_summary_10s emsali). Üst sınır
// trend_density.go'da ortak; seyrek host 1 dk'ya döner.
const outboundTrend10sMaxWindow = trend10sMaxWindow

// outboundTrend10sSafeAge — 10 sn tablosunun GARANTİLİ kapsama tabanı: TTL
// `toDate(time_bucket) + INTERVAL 2 DAY` gün hizalı, D gününün geç kovası en
// erken D+2 00:00'da düşer (dbTrend10sSafeAge ile aynı akıl yürütme). Eski
// bir olaya daraltılmış kısa pencere boşalmış 10 sn tablosunu değil 1m'i okur.
const outboundTrend10sSafeAge = 24 * time.Hour

// Kaynak adları (yanıtın `source` alanı). MV yolunda tablo adı.
const (
	OutboundSourceTopology = "topology_edges_5m" // liste / detay geri dönüşü
	OutboundSourceSpans    = "spans"             // yol tablosu geri dönüşü
)

// outboundFineMaxWindow — bu süreye kadar (dahil) pencereler 1 dk kovadan
// okunur (operatör kararı soru 1: ≤ 6 sa → 1m; 360 nokta).
const outboundFineMaxWindow = 6 * time.Hour

// outboundScopeMinLookback — "Dış" üyeliğinin en kısa penceresi (dosya başı).
const outboundScopeMinLookback = time.Hour

// Satır tavanları.
const (
	outboundHostsLimit       = 500   // liste: bugünkü externalHostsSQL ile aynı
	outboundCallersLimit     = 100   // detay çağıranları: externalCallersSQL ile aynı
	outboundTrendLimit       = 10000 // 5m'de 30 g = 8 640 kova; 1m yolu ≤ 361
	outboundSparkPoints      = 30    // liste sparkline'ı: host başına en çok ~31 nokta
	outboundDetailPaths      = externalPathsDefaultLimit
	OutboundPathsMaxLimit    = 200 // yol sayfası boyu tavanı
	OutboundPathsMaxOffset   = 10000
	outboundPathsFallbackMax = 100 // ham geri dönüşün okuduğu en çok yol
	outboundMaxExecSec       = 10
)

// OutboundScope — liste/detay kapsamı (operatör kararı soru 3).
type OutboundScope string

const (
	OutboundScopeExternal OutboundScope = "external" // varsayılan: topoloji dış kümesi + servis dışlaması
	OutboundScopeAll      OutboundScope = "all"      // MV'deki her giden host
)

// ParseOutboundScope — bilinmeyen / boş değer varsayılana (external) düşer.
func ParseOutboundScope(v string) OutboundScope {
	if OutboundScope(strings.TrimSpace(v)) == OutboundScopeAll {
		return OutboundScopeAll
	}
	return OutboundScopeExternal
}

// OutboundGrain — okuma kaynağı: tablo + kova genişliği (sn).
type OutboundGrain struct {
	Table     string
	BucketSec int
}

// outboundGrainFor — SAF seçici (tablo testi outbound_read_test.go).
//
//	pencere ≤ 6 sa VE 1m tablo pencere başını kapsıyor → outbound_summary_1m, 60 sn
//	aksi hâlde                                        → outbound_summary_5m, 300 sn
//
// fineCovers=false üç durumu birden taşır: tablo yok (küme kipinde DDL
// ertelendi), boş, ya da ilk kovası pencere başından sonra (geriye dolmaz).
// Hepsinde 5m'e SESSİZCE düşülür (dbTrendGrainFor emsali).
func outboundGrainFor(from, to time.Time, fineCovers bool) OutboundGrain {
	if w := to.Sub(from); w > 0 && w <= outboundFineMaxWindow && fineCovers {
		return OutboundGrain{Table: outboundTableFine, BucketSec: 60}
	}
	return OutboundGrain{Table: outboundTableCoarse, BucketSec: 300}
}

// OutboundPlan — bir isteğin okuma planı. MV=false → eski okuma (dosya başı).
type OutboundPlan struct {
	OutboundGrain
	MV bool
	// Trend — v0.10.2673: host detay trendinin kaynağı (yalnız OutboundHostPlan
	// doldurur). Boş → planın kendi grenliği (TrendGrain).
	Trend OutboundGrain
}

// TrendGrain — host trendinin okunacağı tablo + kova (boş Trend → plan).
func (p OutboundPlan) TrendGrain() OutboundGrain {
	if p.Trend.Table == "" {
		return p.OutboundGrain
	}
	return p.Trend
}

// outboundTrendGrainFor — SAF seçici (tablo testi outbound_read_test.go).
//
//	plan MV VE pencere ≤ 3 sa VE pencere başı son 24 sa içinde VE
//	10s tablo pencere başını kapsıyor        → outbound_summary_10s, 10 sn
//	aksi hâlde                               → planın kendi grenliği (1m / 5m)
//
// covers10s=false: tablo yok (küme kipinde DDL ertelendi), boş, ya da ilk
// kovası pencere başından sonra (geriye dolmaz / TTL'i aştı) — SESSİZCE
// planın kovasına düşülür. Geri dönüş (MV=false) detayı topology'den okur,
// 10 sn kovası yoktur.
func outboundTrendGrainFor(plan OutboundPlan, from, to, now time.Time, covers10s bool) OutboundGrain {
	if plan.MV && covers10s && outboundTrend10sEligible(from, to, now) {
		return OutboundGrain{Table: outboundTable10s, BucketSec: 10}
	}
	return plan.OutboundGrain
}

// outboundTrend10sEligible — pencere 10 sn kademesinin boyunda ve garantili
// ufkunda mı (gelecekteki bir başlangıç da "yakın" sayılır).
func outboundTrend10sEligible(from, to, now time.Time) bool {
	w := to.Sub(from)
	return w > 0 && w <= outboundTrend10sMaxWindow && now.Sub(from) <= outboundTrend10sSafeAge
}

// OutboundHostPlan — host detayı planı: OutboundPlan + trend kademesi. 10s
// probu yalnız uygun pencerede koşar (60 sn önbellekli, hata → kapsamıyor).
func (s *Store) OutboundHostPlan(ctx context.Context, from, to time.Time) OutboundPlan {
	return s.outboundHostPlanAt(ctx, from, to, time.Now())
}

func (s *Store) outboundHostPlanAt(ctx context.Context, from, to, now time.Time) OutboundPlan {
	p := s.OutboundPlan(ctx, from, to)
	covers := false
	if p.MV && outboundTrend10sEligible(from, to, now) {
		covers = s.sourceCovers(ctx, priorSrcOutboundSummary10s, from.Truncate(10*time.Second))
	}
	p.Trend = outboundTrendGrainFor(p, from, to, now, covers)
	return p
}

// OutboundPlanFor — SAF: seçici + geri dönüş kararı. 1m seçildiyse MV okunur;
// 5m seçildiyse yalnız 5m tablo pencere başını kapsıyorsa.
func OutboundPlanFor(from, to time.Time, fineCovers, coarseCovers bool) OutboundPlan {
	g := outboundGrainFor(from, to, fineCovers)
	return OutboundPlan{OutboundGrain: g, MV: g.Table == outboundTableFine || coarseCovers}
}

// Source — yanıtın `source` alanı: MV yolunda tablo, aksi hâlde fallback.
func (p OutboundPlan) Source(fallback string) string {
	if p.MV {
		return p.Table
	}
	return fallback
}

// OutboundPlan — pencere için planı seçer. Problar 60 sn önbellekli
// (sourceCovers), hata → kapsamıyor. 1m probu yalnız kısa pencerede koşar.
// nil Store → MV yok (eski okuma).
func (s *Store) OutboundPlan(ctx context.Context, from, to time.Time) OutboundPlan {
	fine := false
	if w := to.Sub(from); w > 0 && w <= outboundFineMaxWindow {
		fine = s.sourceCovers(ctx, priorSrcOutboundSummary1m, from.Truncate(time.Minute))
	}
	coarse := fine
	if !coarse {
		coarse = s.sourceCovers(ctx, priorSrcOutboundSummary5m, from.Truncate(5*time.Minute))
	}
	return OutboundPlanFor(from, to, fine, coarse)
}

// outboundTableOf — tablo adı yalnız iki sabitten biri; başka her şey 5m.
func outboundTableOf(table string) string {
	if table == outboundTableFine {
		return outboundTableFine
	}
	return outboundTableCoarse
}

// outboundScopeWindow — SAF: "Dış" üyelik penceresi; en az 1 sa geriye bakar
// ve topoloji kovasına (5 dk) hizalanır.
func outboundScopeWindow(from, to time.Time) (time.Time, time.Time) {
	if to.Sub(from) < outboundScopeMinLookback {
		from = to.Add(-outboundScopeMinLookback)
	}
	return from.Truncate(5 * time.Minute), to
}

// outboundExternalHostSetSQL — "DIŞ" KAPSAMININ TEK TANIMI: tek kolonlu
// (host, ext: öneksiz) alt sorgu. Bind sırası: svc penceresi (from, to),
// kenar penceresi (from, to) — ikisi de outboundScopeWindow'dan; oneHost ise
// en sonda host. Tanım bugünkü externalHostsSQL ile aynı küme: node_kind =
// 'external' + enstrümante servis dışlaması (HAVING, LIMIT'ten önce).
func outboundExternalHostSetSQL(oneHost bool) string {
	one := ""
	if oneHost {
		one = "\n\t\t\t  AND child_node = concat('ext:', ?)"
	}
	return `
			WITH (
				SELECT tuple(groupArrayArray(ns), groupArrayIf(l, length(ns) = 1))
				FROM (
					SELECT lowerUTF8(toString(service_name)) AS l,
					       groupUniqArray(toString(service_name)) AS ns
					FROM service_summary_5m
					WHERE time_bucket >= ? AND time_bucket < ?
					GROUP BY l
				)
			) AS svc_names
			SELECT substring(child_node, 5) AS ext_host
			FROM topology_edges_5m FINAL
			WHERE node_kind = 'external'
			  AND time_bucket >= ? AND time_bucket < ?` + one + `
			GROUP BY child_node
			HAVING NOT ` + extPeerIsServiceSQL(extPeerResolveCandidatesSQL("substring(child_node, 5)"))
}

// outboundScopeFilter — liste okumasının kapsam süzgeci: SQL parçası + bind'ler.
// all → boş. external → `host GLOBAL IN (<tanım>)` (dağıtıkta alt sorgu
// başlatıcıda bir kez koşar; make audit CHECK 5).
func outboundScopeFilter(scope OutboundScope, from, to time.Time) (string, []any) {
	if scope == OutboundScopeAll {
		return "", nil
	}
	sf, st := outboundScopeWindow(from, to)
	return "\n\t\t  AND host GLOBAL IN (" + outboundExternalHostSetSQL(false) + "\n\t\t  )",
		[]any{sf, st, sf, st}
}

// outboundHostInScopeSQL — tek host üyelik probu.
func outboundHostInScopeSQL() string {
	return `
		SELECT count() FROM (` + outboundExternalHostSetSQL(true) + `
		)
		SETTINGS max_execution_time = 10`
}

// OutboundHostInScope — host bu kapsamda mı? all → her zaman evet.
// external → topoloji dış kümesinde VE servis değil (pencere
// outboundScopeWindow). CoSRE Dilim 5 aynı fonksiyonu kullanır.
func (s *Store) OutboundHostInScope(ctx context.Context, host string, scope OutboundScope, from, to time.Time) (bool, error) {
	if scope == OutboundScopeAll {
		return true, nil
	}
	if host == "" {
		return false, nil
	}
	sf, st := outboundScopeWindow(from, to)
	var n uint64
	if err := s.telemetryReadConn().QueryRow(ctx, outboundHostInScopeSQL(), sf, st, sf, st, host).Scan(&n); err != nil {
		return false, fmt.Errorf("external kapsam probu: %w", err)
	}
	return n > 0, nil
}

// outboundREDCols — ortak RED + kuantil sütunları (weighSQL literal'leri).
const outboundREDCols = `countMerge(span_count_state)                                    AS calls,
		       countIfMerge(error_count_state)                                 AS errors,
		       sumMerge(duration_sum_state) / nullIf(countMerge(span_count_state), 0) / 1e6 AS avg_ms,
		       arrayElement(quantilesTDigestMerge(0.5, 0.95, 0.99)(duration_q_state) AS q, 1) / 1e6 AS p50_ms,
		       arrayElement(q, 2) / 1e6                                        AS p95_ms,
		       arrayElement(q, 3) / 1e6                                        AS p99_ms`

// outboundLabelsSQL — satır başlığındaki "en sık yollar" (topology
// top_labels'ın karşılığı): MV satırları arasında en sık görülen
// "<metot> <yol>" (kova×boyut sıklığı; çağrı ağırlıklı değil).
func outboundLabelsSQL(n int) string {
	return fmt.Sprintf("topKIf(%d)(trimLeft(concat(toString(method), ' ', path)), path != '')", n)
}

func outboundSettings() string {
	return fmt.Sprintf("SETTINGS max_execution_time = %d, %s", outboundMaxExecSec, mvQuantileMemSettings)
}

// OutboundReadQuery — okuma girdileri (API ucu doldurur).
type OutboundReadQuery struct {
	From, To time.Time
	Env      string // deploy_env; boş = tümü
	Scope    OutboundScope
	Q        string // liste: host araması; yol sayfası: yol araması (harf duyarsız alt dizgi)
	// Method — v0.10.2671 (Dilim 4, operatör kararı 2026-12-20 "yol detayına
	// metot süzgeci"): YALNIZ yol sayfası (satırlar + odak trendi) okur; MV'nin
	// method kolonuna eşitlik (http_method | rpc_system). Liste ve detay
	// okumaları bu alanı görmez (detay temizler).
	Method string
}

// outboundHostsSQL — SAF: liste. Bind: bucketStart, to, [env], [q], [kapsam ×4].
func outboundHostsSQL(table string, hasEnv, hasQ bool, scopeSQL string) string {
	return `
		SELECT host,
		       uniqExact(service_name)                                         AS callers,
		       arraySort(groupUniqArray(8)(service_name))                      AS caller_names,
		       ` + outboundREDCols + `,
		       ` + outboundLabelsSQL(8) + ` AS labels
		FROM ` + outboundTableOf(table) + `
		WHERE time_bucket >= ? AND time_bucket < ?` + outboundEnvQ("host", hasEnv, hasQ) + scopeSQL + `
		GROUP BY host
		ORDER BY calls DESC, host ASC
		LIMIT ` + fmt.Sprint(outboundHostsLimit) + `
		` + outboundSettings()
}

// outboundEnvQ — ortam + arama yüklemleri (bind sırası env, q).
func outboundEnvQ(qCol string, hasEnv, hasQ bool) string {
	out := ""
	if hasEnv {
		out += "\n\t\t  AND deploy_env = ?"
	}
	if hasQ {
		out += "\n\t\t  AND positionCaseInsensitiveUTF8(" + qCol + ", ?) > 0"
	}
	return out
}

// outboundSparkStepSec — SAF: sparkline adımı; kova genişliğinin katı, pencere
// başına en çok ~outboundSparkPoints nokta.
func outboundSparkStepSec(from, to time.Time, bucketSec int) int {
	if bucketSec <= 0 {
		bucketSec = 300
	}
	w := int(to.Sub(from) / time.Second)
	per := (w + outboundSparkPoints - 1) / outboundSparkPoints
	n := (per + bucketSec - 1) / bucketSec
	if n < 1 {
		n = 1
	}
	return n * bucketSec
}

// outboundSparkSQL — SAF: listedeki hostların sparkline'ı TEK sorguda.
// Bind: hosts, bucketStart, to, [env]. step kod içi tamsayı (kullanıcı girdisi
// değil). LIMIT host × (nokta + 2).
func outboundSparkSQL(table string, stepSec int, hasEnv bool) string {
	return fmt.Sprintf(`
		SELECT host,
		       toInt64(intDiv(toUnixTimestamp(time_bucket), %[1]d) * %[1]d) AS b,
		       countMerge(span_count_state)    AS calls,
		       countIfMerge(error_count_state) AS errors
		FROM %[2]s
		WHERE host IN ?
		  AND time_bucket >= ? AND time_bucket < ?%[3]s
		GROUP BY host, b
		ORDER BY host, b
		LIMIT %[4]d
		SETTINGS max_execution_time = %[5]d`,
		stepSec, outboundTableOf(table), outboundEnvQ("host", hasEnv, false),
		outboundHostsLimit*(outboundSparkPoints+2), outboundMaxExecSec)
}

// ExternalSparkPoint — liste satırının sparkline noktası (unix sn).
type ExternalSparkPoint struct {
	T      int64  `json:"t"`
	Calls  uint64 `json:"calls"`
	Errors uint64 `json:"errors"`
}

// ExternalHostsPage — /api/external yanıtı. v0.10.2671 (Dilim 4, operatör
// kararı): tek biçim bu zarf; çıplak dizi yolu ve ?envelope= kaldırıldı.
type ExternalHostsPage struct {
	Hosts        []ExternalHost `json:"hosts"`
	Source       string         `json:"source"`
	BucketSec    int            `json:"bucketSec"`
	SparkStepSec int            `json:"sparkStepSec,omitempty"`
	SettledToSec int64          `json:"settledToSec,omitempty"` // chart_settled.go
	Scope        OutboundScope  `json:"scope"`
	Env          string         `json:"env,omitempty"`
	EnvIgnored   bool           `json:"envIgnored,omitempty"`
	ScopeIgnored bool           `json:"scopeIgnored,omitempty"`
	// v0.10.2687 — yalnız ?view=grouped (outbound_groups.go).
	Groups           []ExternalGroup `json:"groups,omitempty"`
	Targets          int             `json:"targets,omitempty"`          // aramaya uyan bütün hedefler (gruplardakiler dahil)
	HostsCapped      bool            `json:"hostsCapped,omitempty"`      // satırlar outboundHostsLimit'te kesildi
	TargetsTruncated bool            `json:"targetsTruncated,omitempty"` // üyelik okuması tavanda
	GroupIgnored     bool            `json:"groupIgnored,omitempty"`     // kaynak gruplayamıyor (MV yok): düz liste
}

// newOutboundPage — zarfın istekten gelen alanları.
func newOutboundPage(plan OutboundPlan, q OutboundReadQuery) *ExternalHostsPage {
	return &ExternalHostsPage{Hosts: []ExternalHost{}, Source: plan.Source(OutboundSourceTopology),
		BucketSec: plan.BucketSec, Scope: q.Scope, Env: q.Env, SettledToSec: ChartSettledSec(q.From, q.To, time.Now())}
}

// GetOutboundHosts — /api/external listesi. MV yolunda iki okuma (liste +
// sparkline, ikisi de tek sorgu); kapsamayan pencerede GetExternalHosts.
func (s *Store) GetOutboundHosts(ctx context.Context, plan OutboundPlan, q OutboundReadQuery) (*ExternalHostsPage, error) {
	page := newOutboundPage(plan, q)
	if !plan.MV {
		return s.outboundHostsFallback(ctx, page, q)
	}
	scopeSQL, scopeArgs := outboundScopeFilter(q.Scope, q.From, q.To)
	hosts, step, err := s.outboundHostRead(ctx, plan, q, scopeSQL, scopeArgs)
	if err != nil {
		return nil, err
	}
	page.Hosts, page.SparkStepSec = hosts, step
	return page, nil
}

// outboundHostRead — host satırları + sparkline; filterSQL kapsam süzgeci ya
// da `host IN ?` (outbound_groups.go). İkinci dönüş sparkline adımı (satır
// yoksa 0).
func (s *Store) outboundHostRead(ctx context.Context, plan OutboundPlan, q OutboundReadQuery, filterSQL string, filterArgs []any) ([]ExternalHost, int, error) {
	table := outboundTableOf(plan.Table)
	bucketStart := q.From.Truncate(time.Duration(plan.BucketSec) * time.Second)
	args := []any{bucketStart, q.To}
	if q.Env != "" {
		args = append(args, q.Env)
	}
	if q.Q != "" {
		args = append(args, q.Q)
	}
	args = append(args, filterArgs...)
	conn := s.telemetryReadConn()
	rows, err := conn.Query(ctx, s.weighSQL(outboundHostsSQL(table, q.Env != "", q.Q != "", filterSQL), bucketStart, table), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("external liste (%s): %w", table, err)
	}
	out := []ExternalHost{}
	idx := map[string]int{}
	for rows.Next() {
		var h ExternalHost
		var avg *float64
		if err := rows.Scan(&h.Host, &h.Callers, &h.CallerNames, &h.Calls, &h.Errors,
			&avg, &h.P50Ms, &h.P95Ms, &h.P99Ms, &h.TopLabels); err != nil {
			rows.Close()
			return nil, 0, err
		}
		finishExternalHost(&h, avg)
		idx[h.Host] = len(out)
		out = append(out, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(out) == 0 {
		return out, 0, nil
	}

	// Sparkline: listedeki hostlar için tek sorgu (host IN — ORDER BY öneki).
	step := outboundSparkStepSec(q.From, q.To, plan.BucketSec)
	hosts := make([]string, 0, len(out))
	for _, h := range out {
		hosts = append(hosts, h.Host)
	}
	sargs := []any{hosts, bucketStart, q.To}
	if q.Env != "" {
		sargs = append(sargs, q.Env)
	}
	srows, err := conn.Query(ctx, s.weighSQL(outboundSparkSQL(table, step, q.Env != ""), bucketStart, table), sargs...)
	if err != nil {
		return nil, 0, fmt.Errorf("external sparkline (%s): %w", table, err)
	}
	defer srows.Close()
	for srows.Next() {
		var host string
		var p ExternalSparkPoint
		if err := srows.Scan(&host, &p.T, &p.Calls, &p.Errors); err != nil {
			return nil, 0, err
		}
		if i, ok := idx[host]; ok {
			out[i].Spark = append(out[i].Spark, p)
		}
	}
	return out, step, srows.Err()
}

// finishExternalHost — hata oranı, ortalama, vendor sınıfı (iki yolda aynı).
func finishExternalHost(h *ExternalHost, avg *float64) {
	h.AvgMs = safeF(avg)
	if h.Calls > 0 {
		h.ErrorRate = float64(h.Errors) * 100 / float64(h.Calls)
	}
	if h.CallerNames == nil {
		h.CallerNames = []string{}
	}
	if h.TopLabels == nil {
		h.TopLabels = []string{}
	}
	if display, kind, ok := classifyExternal(h.Host); ok {
		h.Display, h.Category = display, kind
	}
}

// outboundHostsFallback — MV kapsamıyor: bugünkü topology okuması. Ortam ve
// "Tümü" bu kaynakta ifade EDİLEMEZ → ilan edilir; arama Go'da süzülür.
func (s *Store) outboundHostsFallback(ctx context.Context, page *ExternalHostsPage, q OutboundReadQuery) (*ExternalHostsPage, error) {
	page.BucketSec = 300
	page.EnvIgnored = q.Env != ""
	page.ScopeIgnored = q.Scope == OutboundScopeAll
	hosts, err := s.GetExternalHosts(ctx, q.From, q.To)
	if err != nil {
		return nil, err
	}
	page.Hosts = filterExternalHostsQ(hosts, q.Q)
	return page, nil
}

// filterExternalHostsQ — SAF: harf duyarsız alt dizgi (MV yolundaki
// positionCaseInsensitiveUTF8 ile aynı anlam).
func filterExternalHostsQ(hosts []ExternalHost, q string) []ExternalHost {
	if q == "" {
		return hosts
	}
	lq := strings.ToLower(q)
	out := []ExternalHost{}
	for _, h := range hosts {
		if strings.Contains(strings.ToLower(h.Host), lq) {
			out = append(out, h)
		}
	}
	return out
}

// ─── Detay ───────────────────────────────────────────────────────────

// ExternalHostSummary — detay RED karoları (pencere toplamı).
type ExternalHostSummary struct {
	Calls     uint64  `json:"calls"`
	Errors    uint64  `json:"errors"`
	ErrorRate float64 `json:"errorRate"`
	AvgMs     float64 `json:"avgMs"`
	P50Ms     float64 `json:"p50Ms,omitempty"`
	P95Ms     float64 `json:"p95Ms,omitempty"`
	P99Ms     float64 `json:"p99Ms"`
	Callers   uint64  `json:"callers"`
}

// outboundHostWhere — tek host okumalarının WHERE'i (ORDER BY öneki host).
// Bind: host, [path], [method], bucketStart, to, [env], [q].
func outboundHostWhere(hasPath, hasMethod, hasEnv, hasQ bool) string {
	p := ""
	if hasPath {
		p = " AND path = ?"
	}
	if hasMethod {
		p += " AND method = ?"
	}
	return `
		WHERE host = ?` + p + `
		  AND time_bucket >= ? AND time_bucket < ?` + outboundEnvQ("path", hasEnv, hasQ)
}

// outboundSummarySQL — SAF: tek hostun pencere toplamı.
func outboundSummarySQL(table string, hasEnv bool) string {
	return `
		SELECT ` + outboundREDCols + `,
		       uniqExact(service_name) AS callers
		FROM ` + outboundTableOf(table) + outboundHostWhere(false, false, hasEnv, false) + `
		LIMIT 1
		` + outboundSettings()
}

// outboundCallersSQL — SAF: tek hostun çağıran servisleri (F13).
func outboundCallersSQL(table string, hasEnv bool) string {
	return `
		SELECT service_name,
		       ` + outboundREDCols + `,
		       ` + outboundLabelsSQL(5) + ` AS labels
		FROM ` + outboundTableOf(table) + outboundHostWhere(false, false, hasEnv, false) + `
		GROUP BY service_name
		ORDER BY calls DESC, service_name ASC
		LIMIT ` + fmt.Sprint(outboundCallersLimit) + `
		` + outboundSettings()
}

// outboundTrendTableOf — trend okumasının beyaz listesi: 10s tablo YALNIZ
// yolsuz + metotsuz host trendine (tabloda path / method yok); başka her
// şey outboundTableOf.
func outboundTrendTableOf(table string, hasPath, hasMethod bool) string {
	if table == outboundTable10s && !hasPath && !hasMethod {
		return outboundTable10s
	}
	return outboundTableOf(table)
}

// outboundTrendSQL — SAF: tek hostun (ya da host+yolun[+metodun]) kova serisi.
// LIMIT outboundTrendLimit: 10s yolu ≤ 1081 kova.
func outboundTrendSQL(table string, hasPath, hasMethod, hasEnv bool) string {
	return `
		SELECT toInt64(toUnixTimestamp(time_bucket)) AS bucket,
		       ` + outboundREDCols + `
		FROM ` + outboundTrendTableOf(table, hasPath, hasMethod) + outboundHostWhere(hasPath, hasMethod, hasEnv, false) + `
		GROUP BY time_bucket
		ORDER BY time_bucket ASC
		LIMIT ` + fmt.Sprint(outboundTrendLimit) + `
		` + outboundSettings()
}

// outboundArgs — tek host bind listesi (outboundHostWhere sırası).
func outboundArgs(host string, path *string, method string, bucketStart, to time.Time, env, q string) []any {
	args := []any{host}
	if path != nil {
		args = append(args, *path)
	}
	if method != "" {
		args = append(args, method)
	}
	args = append(args, bucketStart, to)
	if env != "" {
		args = append(args, env)
	}
	if q != "" {
		args = append(args, q)
	}
	return args
}

// trendPointOf — SAF: kova noktası; hız kovanın KENDİ genişliğine bölünür.
func trendPointOf(p *ExternalTrendPoint, bucketSec int) {
	if bucketSec <= 0 {
		bucketSec = 300
	}
	p.Rps = float64(p.Calls) / float64(bucketSec)
	if p.Calls > 0 {
		p.ErrorRate = float64(p.Errors) * 100 / float64(p.Calls)
	}
}

// GetOutboundHostDetail — /api/external/host. MV yolunda: kapsam probu →
// özet → çağıranlar → trend → ilk 10 yol (çekmecenin F14'ü). Kapsamayan
// pencerede GetExternalHostDetail (bugünkü çekmece yükü) + özet Go'da.
func (s *Store) GetOutboundHostDetail(ctx context.Context, plan OutboundPlan, host string, q OutboundReadQuery) (*ExternalHostDetail, error) {
	if !plan.MV {
		return s.outboundHostDetailFallback(ctx, host, q)
	}
	table := outboundTableOf(plan.Table)
	d := &ExternalHostDetail{Host: host, Callers: []ExternalCaller{}, Trend: []ExternalTrendPoint{},
		Paths: []ExternalPathRow{}, Source: table, BucketSec: plan.BucketSec, Scope: q.Scope, Env: q.Env,
		Summary: &ExternalHostSummary{}}
	if display, kind, ok := classifyExternal(host); ok {
		d.Display, d.Category = display, kind
	}
	if host == "" {
		return d, nil
	}
	in, err := s.OutboundHostInScope(ctx, host, q.Scope, q.From, q.To)
	if err != nil {
		return nil, err
	}
	if !in {
		d.OutOfScope = true
		return d, nil
	}
	conn := s.telemetryReadConn()
	bucketStart := q.From.Truncate(time.Duration(plan.BucketSec) * time.Second)
	args := outboundArgs(host, nil, "", bucketStart, q.To, q.Env, "")
	hasEnv := q.Env != ""

	// Özet (karolar).
	var avg *float64
	sm := d.Summary
	if err := conn.QueryRow(ctx, s.weighSQL(outboundSummarySQL(table, hasEnv), bucketStart, table), args...).
		Scan(&sm.Calls, &sm.Errors, &avg, &sm.P50Ms, &sm.P95Ms, &sm.P99Ms, &sm.Callers); err != nil {
		return nil, fmt.Errorf("external detay özeti (%s): %w", table, err)
	}
	sm.AvgMs = safeF(avg)
	if sm.Calls > 0 {
		sm.ErrorRate = float64(sm.Errors) * 100 / float64(sm.Calls)
	} else {
		// Boş pencere: kuantil NaN'ı JSON'a gitmesin.
		sm.P50Ms, sm.P95Ms, sm.P99Ms = 0, 0, 0
	}

	// Çağıranlar.
	rows, err := conn.Query(ctx, s.weighSQL(outboundCallersSQL(table, hasEnv), bucketStart, table), args...)
	if err != nil {
		return nil, fmt.Errorf("external çağıranlar (%s): %w", table, err)
	}
	for rows.Next() {
		var c ExternalCaller
		var cavg *float64
		if err := rows.Scan(&c.Service, &c.Calls, &c.Errors, &cavg, &c.P50Ms, &c.P95Ms, &c.P99Ms, &c.TopLabels); err != nil {
			rows.Close()
			return nil, err
		}
		c.AvgMs = safeF(cavg)
		if c.Calls > 0 {
			c.ErrorRate = float64(c.Errors) * 100 / float64(c.Calls)
		}
		if c.TopLabels == nil {
			c.TopLabels = []string{}
		}
		d.Callers = append(d.Callers, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Trend — v0.10.2673: kendi kademesi (≤ 3 sa canlı pencerede 10 sn; seyrek
	// host planın kendi kovasıyla okunur: çağrı sayısı yukarıdaki özetten).
	// Başlangıç TREND kovasına hizalanır; özetin 1 dk hizası 10 sn seriye
	// pencere öncesi kova sokmasın.
	tg := plan.TrendGrain()
	if tg.Table != outboundTable10s {
		tg = OutboundGrain{Table: table, BucketSec: plan.BucketSec}
	}
	d.SettledToSec = ChartSettledSec(q.From, q.To, time.Now())
	if tg.Table == outboundTable10s && trend10sTooSparse(sm.Calls, q.From, q.To) {
		tg = OutboundGrain{Table: table, BucketSec: plan.BucketSec}
	}
	d.TrendSource, d.TrendBucketSec = tg.Table, tg.BucketSec
	tStart := q.From.Truncate(time.Duration(tg.BucketSec) * time.Second)
	targs := outboundArgs(host, nil, "", tStart, q.To, q.Env, "")
	if d.Trend, err = s.outboundTrend(ctx, tg.Table, tg.BucketSec, targs, false, false, hasEnv, tStart); err != nil {
		return nil, err
	}

	// İlk 10 yol (çekmece F14 sözleşmesi: paths / pathsWindowS / pathsError).
	// Hata YUTULMAZ ama detayı öldürmez (external.go v0.9.1255 duruşu).
	d.PathsWindowS = int64(q.To.Sub(q.From) / time.Second)
	q.Q = "" // detayın arama girdisi yok; liste araması yol süzgecine sızmasın
	q.Method = ""
	pg, perr := s.outboundPathsMV(ctx, table, plan.BucketSec, host, q, OutboundPathsSort{Key: "calls", Desc: true}, outboundDetailPaths, 0)
	if perr != nil {
		d.PathsError = perr.Error()
	} else {
		d.Paths = pg.Rows
	}
	return d, nil
}

// outboundTrend — tek host (ya da host+yol) kova serisi.
func (s *Store) outboundTrend(ctx context.Context, table string, bucketSec int, args []any, hasPath, hasMethod, hasEnv bool, bucketStart time.Time) ([]ExternalTrendPoint, error) {
	out := []ExternalTrendPoint{}
	rows, err := s.telemetryReadConn().Query(ctx, s.weighSQL(outboundTrendSQL(table, hasPath, hasMethod, hasEnv), bucketStart, table), args...)
	if err != nil {
		return nil, fmt.Errorf("external trend (%s): %w", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var p ExternalTrendPoint
		var avg *float64
		if err := rows.Scan(&p.Bucket, &p.Calls, &p.Errors, &avg, &p.P50Ms, &p.P95Ms, &p.P99Ms); err != nil {
			return nil, err
		}
		p.AvgMs = safeF(avg)
		trendPointOf(&p, bucketSec)
		out = append(out, p)
	}
	return out, rows.Err()
}

// outboundHostDetailFallback — bugünkü çekmece yükü + Go özeti.
func (s *Store) outboundHostDetailFallback(ctx context.Context, host string, q OutboundReadQuery) (*ExternalHostDetail, error) {
	d, err := s.GetExternalHostDetail(ctx, host, q.From, q.To)
	if err != nil {
		return nil, err
	}
	d.Source, d.BucketSec, d.Scope, d.Env = OutboundSourceTopology, 300, q.Scope, q.Env
	d.EnvIgnored = q.Env != ""
	d.ScopeIgnored = q.Scope == OutboundScopeAll
	d.Summary = summaryFromCallers(d.Callers)
	for i := range d.Trend {
		trendPointOf(&d.Trend[i], 300)
	}
	return d, nil
}

// summaryFromCallers — SAF: topoloji geri dönüşünde karolar. p50/p95 yok
// (kaynakta durum yok); p99 = çağıranların en büyüğü (kaynağın kendi
// "conservative max" anlamı); avg çağrı ağırlıklı.
func summaryFromCallers(cs []ExternalCaller) *ExternalHostSummary {
	sm := &ExternalHostSummary{Callers: uint64(len(cs))}
	var durMs float64
	for _, c := range cs {
		sm.Calls += c.Calls
		sm.Errors += c.Errors
		durMs += c.AvgMs * float64(c.Calls)
		if c.P99Ms > sm.P99Ms {
			sm.P99Ms = c.P99Ms
		}
	}
	if sm.Calls > 0 {
		sm.ErrorRate = float64(sm.Errors) * 100 / float64(sm.Calls)
		sm.AvgMs = durMs / float64(sm.Calls)
	}
	return sm
}

// ─── Yol tablosu (sunucu sayfalı) ────────────────────────────────────

// OutboundPathsSort — doğrulanmış sıralama (anahtar yalnız beyaz listeden).
type OutboundPathsSort struct {
	Key  string
	Desc bool
}

// outboundPathSortCols — API anahtarı → SQL alias'ı (beyaz liste; SQL'e
// yalnız buradan girer).
var outboundPathSortCols = map[string]string{
	"calls":     "calls",
	"errors":    "errors",
	"errorRate": "err_rate",
	"avgMs":     "avg_ms",
	"p50Ms":     "p50_ms",
	"p95Ms":     "p95_ms",
	"p99Ms":     "p99_ms",
	"path":      "path",
}

// ParseOutboundPathsSort — SAF: bilinmeyen anahtar → calls; yön "asc" değilse
// azalan (path için varsayılan artan).
func ParseOutboundPathsSort(key, order string) OutboundPathsSort {
	if _, ok := outboundPathSortCols[key]; !ok {
		key = "calls"
	}
	switch order {
	case "asc":
		return OutboundPathsSort{Key: key, Desc: false}
	case "desc":
		return OutboundPathsSort{Key: key, Desc: true}
	}
	return OutboundPathsSort{Key: key, Desc: key != "path"}
}

// ClampOutboundPaging — SAF: limit 1..OutboundPathsMaxLimit (0/negatif →
// def), offset 0..OutboundPathsMaxOffset.
func ClampOutboundPaging(limit, offset, def int) (int, int) {
	if limit <= 0 {
		limit = def
	}
	if limit > OutboundPathsMaxLimit {
		limit = OutboundPathsMaxLimit
	}
	if offset < 0 {
		offset = 0
	}
	if offset > OutboundPathsMaxOffset {
		offset = OutboundPathsMaxOffset
	}
	return limit, offset
}

// outboundPathsSQL — SAF: tek hostun yol sayfası. total = sayfalamadan önceki
// grup sayısı (pencere fonksiyonu GROUP BY'dan sonra koşar). Bind: host,
// [method], bucketStart, to, [env], [q], limit, offset. Metot süzgeci verilince
// satırlar ve `methods` o metoda daralır (yol başına tek satır kalır).
func outboundPathsSQL(table string, sort OutboundPathsSort, hasMethod, hasEnv, hasQ bool) string {
	col, ok := outboundPathSortCols[sort.Key]
	if !ok {
		col = "calls"
	}
	dir := "ASC"
	if sort.Desc {
		dir = "DESC"
	}
	return `
		SELECT path,
		       arraySort(groupUniqArray(5)(toString(method)))                  AS methods,
		       ` + outboundREDCols + `,
		       errors / nullIf(calls, 0)                                        AS err_rate,
		       count() OVER ()                                                  AS total
		FROM ` + outboundTableOf(table) + outboundHostWhere(false, hasMethod, hasEnv, hasQ) + `
		GROUP BY path
		ORDER BY ` + col + ` ` + dir + `, path ASC
		LIMIT ? OFFSET ?
		` + outboundSettings()
}

// outboundMethodOptionsMax — metot süzgecinin en çok seçeneği.
const outboundMethodOptionsMax = 50

// outboundMethodOptionsSelect — SAF: süzgecin seçenekleri. Host ya da grubun
// TAMAMINDAN okunur (metot ve arama süzgeçsiz): sayfadaki satırlardan türetilen
// liste, GET seçilince POST'u kaybediyordu.
func outboundMethodOptionsSelect(fromWhere string) string {
	return `
		SELECT DISTINCT toString(method) AS m` + fromWhere + `
		  AND method != ''
		ORDER BY m
		LIMIT ` + fmt.Sprint(outboundMethodOptionsMax) + `
		` + outboundSettings()
}

func outboundHostMethodsSQL(table string, hasEnv bool) string {
	return outboundMethodOptionsSelect(`
		FROM ` + outboundTableOf(table) + outboundHostWhere(false, false, hasEnv, false))
}

func (s *Store) outboundMethodOptions(ctx context.Context, sql string, args []any) ([]string, error) {
	rows, err := s.telemetryReadConn().Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("external metotları: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ExternalPathsPage — /api/external/host/paths yanıtı.
type ExternalPathsPage struct {
	Host       string        `json:"host"`
	Source     string        `json:"source"` // outbound_summary_1m | outbound_summary_5m | spans
	BucketSec  int           `json:"bucketSec"`
	WindowS    int64         `json:"windowS"` // yolların GERÇEKTEN kapsadığı saniye (ham geri dönüş ≤ 6 sa)
	Scope      OutboundScope `json:"scope"`
	Env        string        `json:"env,omitempty"`
	EnvIgnored bool          `json:"envIgnored,omitempty"`
	OutOfScope bool          `json:"outOfScope,omitempty"`
	// v0.10.2671 — metot süzgeci (yalnız MV yolu). Ham geri dönüş yolu metot
	// kırılımı taşımaz → süzgeç uygulanamaz ve ilan edilir (MethodIgnored).
	Method        string             `json:"method,omitempty"`
	MethodIgnored bool               `json:"methodIgnored,omitempty"`
	MethodOptions []string           `json:"methodOptions,omitempty"` // hostun bütün metotları
	Sort          string             `json:"sort"`
	Order         string             `json:"order"`
	Limit         int                `json:"limit"`
	Offset        int                `json:"offset"`
	Total         uint64             `json:"total"`
	Rows          []ExternalPathRow  `json:"rows"`
	Focus         *ExternalPathFocus `json:"focus,omitempty"`
	SettledToSec  int64              `json:"settledToSec,omitempty"` // odak trendi (chart_settled.go)
}

// ExternalPathFocus — ?path= ile tek yol odaklı trend.
type ExternalPathFocus struct {
	Path   string               `json:"path"`
	Points []ExternalTrendPoint `json:"points"`
	// BucketSec — odak serisinin kovası (10 = ham 10 sn, outbound_path_raw.go;
	// yoksa sayfanın bucketSec'i). 2026-12-20.
	BucketSec int `json:"bucketSec,omitempty"`
}

// GetOutboundHostPaths — yol sayfası (+ isteğe bağlı odak yolu trendi).
// MV kapsamıyorsa ham GetExternalHostPaths (≤ 6 sa, en çok 100 yol; sıralama
// ve sayfalama o alt küme üzerinde Go'da) — source = "spans".
func (s *Store) GetOutboundHostPaths(ctx context.Context, plan OutboundPlan, host string, q OutboundReadQuery,
	srt OutboundPathsSort, limit, offset int, focusPath *string) (*ExternalPathsPage, error) {
	limit, offset = ClampOutboundPaging(limit, offset, 50)
	order := "asc"
	if srt.Desc {
		order = "desc"
	}
	base := &ExternalPathsPage{Host: host, Source: plan.Source(OutboundSourceSpans), BucketSec: plan.BucketSec,
		WindowS: int64(q.To.Sub(q.From) / time.Second), Scope: q.Scope, Env: q.Env, Method: q.Method,
		Sort: srt.Key, Order: order, Limit: limit, Offset: offset, Rows: []ExternalPathRow{},
		SettledToSec: ChartSettledSec(q.From, q.To, time.Now())}
	if host == "" {
		return base, nil
	}
	if !plan.MV {
		return s.outboundPathsFallback(ctx, base, host, q, srt, limit, offset)
	}
	in, err := s.OutboundHostInScope(ctx, host, q.Scope, q.From, q.To)
	if err != nil {
		return nil, err
	}
	if !in {
		base.OutOfScope = true
		return base, nil
	}
	table := outboundTableOf(plan.Table)
	var pg *outboundPathsResult
	eg, ectx := errgroup.WithContext(ctx)
	eg.Go(func() (e error) {
		pg, e = s.outboundPathsMV(ectx, table, plan.BucketSec, host, q, srt, limit, offset)
		return e
	})
	eg.Go(func() (e error) {
		start := q.From.Truncate(time.Duration(plan.BucketSec) * time.Second)
		base.MethodOptions, e = s.outboundMethodOptions(ectx, outboundHostMethodsSQL(table, q.Env != ""),
			outboundArgs(host, nil, "", start, q.To, q.Env, ""))
		return e
	})
	if err := eg.Wait(); err != nil {
		return nil, err
	}
	base.Rows, base.Total = pg.Rows, pg.Total
	if focusPath != nil {
		if outboundPathRawEligible(q.From, q.To, time.Now()) {
			if pts, rerr := s.outboundPathRawTrend(ctx, host, *focusPath, q.Method, q.Env, q.From, q.To); rerr == nil && pts != nil {
				base.Focus = &ExternalPathFocus{Path: *focusPath, Points: pts, BucketSec: outboundPathRawStepSec}
				return base, nil
			}
		}
		bucketStart := q.From.Truncate(time.Duration(plan.BucketSec) * time.Second)
		pts, err := s.outboundTrend(ctx, table, plan.BucketSec,
			outboundArgs(host, focusPath, q.Method, bucketStart, q.To, q.Env, ""), true, q.Method != "", q.Env != "", bucketStart)
		if err != nil {
			return nil, err
		}
		base.Focus = &ExternalPathFocus{Path: *focusPath, Points: pts, BucketSec: plan.BucketSec}
	}
	return base, nil
}

type outboundPathsResult struct {
	Rows  []ExternalPathRow
	Total uint64
}

func (s *Store) outboundPathsMV(ctx context.Context, table string, bucketSec int, host string, q OutboundReadQuery,
	srt OutboundPathsSort, limit, offset int) (*outboundPathsResult, error) {
	bucketStart := q.From.Truncate(time.Duration(bucketSec) * time.Second)
	args := append(outboundArgs(host, nil, q.Method, bucketStart, q.To, q.Env, q.Q), limit, offset)
	rows, err := s.telemetryReadConn().Query(ctx,
		s.weighSQL(outboundPathsSQL(table, srt, q.Method != "", q.Env != "", q.Q != ""), bucketStart, table), args...)
	if err != nil {
		return nil, fmt.Errorf("external yollar (%s): %w", table, err)
	}
	defer rows.Close()
	res := &outboundPathsResult{Rows: []ExternalPathRow{}}
	for rows.Next() {
		var r ExternalPathRow
		var avg, errRate *float64
		var total uint64
		if err := rows.Scan(&r.Path, &r.Methods, &r.Calls, &r.Errors, &avg, &r.P50Ms, &r.P95Ms, &r.P99Ms, &errRate, &total); err != nil {
			return nil, err
		}
		r.AvgMs = safeF(avg)
		r.ErrorRate = safeF(errRate) * 100
		res.Total = total
		res.Rows = append(res.Rows, r)
	}
	return res, rows.Err()
}

// outboundPathsFallback — ham spans yolu: çağıranlar topology'den (ham
// okumanın birincil anahtar öneki), yollar GetExternalHostPaths'ten.
func (s *Store) outboundPathsFallback(ctx context.Context, base *ExternalPathsPage, host string, q OutboundReadQuery,
	srt OutboundPathsSort, limit, offset int) (*ExternalPathsPage, error) {
	base.BucketSec = 0
	base.EnvIgnored = q.Env != ""
	base.MethodIgnored = q.Method != ""
	pFrom, pTo := clampExternalPathsWindow(q.From, q.To)
	base.WindowS = int64(pTo.Sub(pFrom) / time.Second)
	callers, err := s.externalHostCallers(ctx, host, q.From, q.To)
	if err != nil {
		return nil, err
	}
	svcs := make([]string, 0, len(callers))
	for _, c := range callers {
		svcs = append(svcs, c.Service)
	}
	rows, err := s.GetExternalHostPaths(ctx, host, svcs, q.From, q.To, outboundPathsFallbackMax)
	if err != nil {
		return nil, err
	}
	rows = filterPathsQ(rows, q.Q)
	sortPathRows(rows, srt)
	base.Total = uint64(len(rows))
	base.Rows = pagePathRows(rows, limit, offset)
	return base, nil
}

// filterPathsQ — SAF: yol araması (harf duyarsız alt dizgi).
func filterPathsQ(rows []ExternalPathRow, q string) []ExternalPathRow {
	if q == "" {
		return rows
	}
	lq := strings.ToLower(q)
	out := []ExternalPathRow{}
	for _, r := range rows {
		if strings.Contains(strings.ToLower(r.Path), lq) {
			out = append(out, r)
		}
	}
	return out
}

// sortPathRows — SAF: geri dönüş satırlarının Go sıralaması (SQL ile aynı
// anahtarlar; eşitlikte yol artan).
func sortPathRows(rows []ExternalPathRow, srt OutboundPathsSort) {
	val := func(r ExternalPathRow) float64 {
		switch srt.Key {
		case "errors":
			return float64(r.Errors)
		case "errorRate":
			return r.ErrorRate
		case "avgMs":
			return r.AvgMs
		case "p50Ms":
			return r.P50Ms
		case "p95Ms":
			return r.P95Ms
		case "p99Ms":
			return r.P99Ms
		}
		return float64(r.Calls)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if srt.Key == "path" {
			if srt.Desc {
				return rows[i].Path > rows[j].Path
			}
			return rows[i].Path < rows[j].Path
		}
		a, b := val(rows[i]), val(rows[j])
		if a != b {
			if srt.Desc {
				return a > b
			}
			return a < b
		}
		return rows[i].Path < rows[j].Path
	})
}

// pagePathRows — SAF: offset/limit dilimi (taşan offset → boş).
func pagePathRows(rows []ExternalPathRow, limit, offset int) []ExternalPathRow {
	if offset >= len(rows) {
		return []ExternalPathRow{}
	}
	end := offset + limit
	if end > len(rows) {
		end = len(rows)
	}
	return rows[offset:end]
}

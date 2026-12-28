package chstore

import (
	"context"
	"fmt"
	"time"
)

// db_detail_trend.go — v0.10.1095 — /database detayının üç grafiği
// (Calls/s · Error % · P99) için TEK veritabanı trend okuması.
//
// Operatör kararı ("Önerin A yapalım", docs/DECISIONS.md 2026-10-04):
// grafikler db_summary_5m'in 5 dk kovalarını çiziyordu, 10 dakikalık bir
// DB olayı tek nokta oluyordu. Kısa pencerede (≤ 3 sa) kaynak artık
// db_summary_1m (1 dk kova, TTL 7 gün); uzun pencerede bugünkü gibi
// db_summary_5m.
//
// NEDEN AYRI OKUMA, /api/databases/trends DEĞİL: o uç filo geneli (her
// veritabanının sparkline'ı + sağlık rozeti) ve /databases tablosu onu
// kendi ızgarasıyla tüketiyor (dbListTrendStepSec, Cur* son TAM kova).
// Uca grenlik parametresi eklemek tablonun rozet kuralını da değiştirirdi;
// burada kimlik üçlüsü PK önekinde süzülür, okuma tek DB'nin kovalarıdır.
//
// Karolar (CALLS / ERRORS / …) DEĞİŞMEDİ: GetDatabaseDetail →
// dbDetailAggregate (db_caller_summary_5m). db-health dedektörü de 5m'de
// kalır (db_health.go) — bu dosya yalnız grafiklerin kaynağıdır.
// Statement detayının trendi v0.10.1525'den beri kendi 1 dk ikizinden
// (db_statement_summary_1m, ≤ 6 sa; dbstmt_detail.go dbStmtTrendGrainFor).
//
// v0.10.2672 — üçüncü kademe db_summary_10s (10 sn kova, TTL 2 gün): başı son
// 24 sa içinde ve tablo kapsıyorsa (operatör kararı 2026-12-20; Endpoints
// spanmetrics_10s emsali). Pencere sınırı ≤ 1 sa idi, 2026-12-27'de ≤ 3 sa
// (trend_density.go; seyrek veritabanı 1 dk'ya döner). /databases sparkline'ı
// bu kademeyi okumaz.

// dbTrendFineMaxWindow — bu süreye kadar (dahil) pencereler 1 dk kovadan
// okunur. 3 sa = 180 nokta: 150 px'lik üç panelde okunur kalır, operatör
// kararıyla sabit (servis grafiklerinin metricAutoStep merdiveni 6 sa'e
// kadar 60 sn verir; DB tarafı daha temkinli).
const dbTrendFineMaxWindow = 3 * time.Hour

// v0.10.2672 — 10 sn kademesi (operatör kararı 2026-12-20, "grafikler daha
// güzel gözüksün"); üst sınır trend_density.go'da ortak.
const dbTrend10sMaxWindow = trend10sMaxWindow

// dbTrend10sSafeAge — 10 sn tablosunun GARANTİLİ kapsama tabanı. TTL
// `toDate(time_bucket) + INTERVAL 2 DAY` (store.go): D gününün geç saatinde
// yazılan kova en erken D+2 00:00'da düşer — 24 sa'ten biraz fazla sonra.
// Saatlik retention enforcer'ı (retention_mv.go, 2 gün) günlük partition'ı
// ancak son kovası 48 sa'i geçince düşürür, tabanı aşağı çekmez. Bu yüzden
// pencere başı en çok 24 sa geride olabilir (spanmetrics10sSafeAgeSec ile
// aynı akıl yürütme): eski bir olaya daraltılmış kısa pencere TTL'in
// boşalttığı 10 sn tablosunu değil 1m'i okur.
const dbTrend10sSafeAge = 24 * time.Hour

// DB detay trend kaynakları — SQL'e YALNIZ bu sabitlerden girer.
const (
	dbTrendTable10s    = "db_summary_10s"
	dbTrendTableFine   = "db_summary_1m"
	dbTrendTableCoarse = "db_summary_5m"
)

// dbTrendGrains — tablo → kova genişliği (sn); TEK kaynak. Seçici, okuyucu
// normalizasyonu ve SQL beyaz listesi buradan okur.
var dbTrendGrains = map[string]int{
	dbTrendTable10s:    10,
	dbTrendTableFine:   60,
	dbTrendTableCoarse: 300,
}

// dbTrendGrainOf — tanınan tablo → kendi grenliği; tanınmayan → 5m.
func dbTrendGrainOf(table string) DBTrendGrain {
	if sec, ok := dbTrendGrains[table]; ok {
		return DBTrendGrain{Table: table, BucketSec: sec}
	}
	return DBTrendGrain{Table: dbTrendTableCoarse, BucketSec: dbTrendGrains[dbTrendTableCoarse]}
}

// DBTrendGrain — detay trendinin kaynağı: tablo + kova genişliği (sn).
// Önbellek anahtarı BucketSec'i taşır (api/db_detail_trend.go): kapsama
// değişince (1m / 10s tablo yeni doldu) eski yük ince anahtarda servis
// edilmesin. BucketSec tabloyu birebir belirler (10 / 60 / 300).
type DBTrendGrain struct {
	Table     string
	BucketSec int
}

// dbTrendGrainFor — SAF seçici (tablo testi db_detail_trend_test.go).
//
//	pencere ≤ 3 sa VE pencere başı son 24 sa içinde VE 10s tablo
//	pencere başını kapsıyor                     → db_summary_10s, 10 sn
//	pencere ≤ 3 sa VE 1m tablo kapsıyor          → db_summary_1m, 60 sn
//	aksi hâlde                                  → db_summary_5m, 300 sn
//
// covers10s / fineCovers=false üç durumu birden taşır: tablo yok (küme
// kipinde DDL ertelendi), boş, ya da ilk kovası pencere başından sonra
// (geriye dolmaz / TTL'i aştı). Hepsinde bir sonraki kademeye SESSİZCE
// düşülür — eksik bir ince seriyi çizmektense doğru bir kaba seri.
func dbTrendGrainFor(from, to, now time.Time, covers10s, fineCovers bool) DBTrendGrain {
	w := to.Sub(from)
	if w <= 0 {
		return dbTrendGrainOf(dbTrendTableCoarse)
	}
	if w <= dbTrend10sMaxWindow && dbTrend10sAgeOK(from, now) && covers10s {
		return dbTrendGrainOf(dbTrendTable10s)
	}
	if w <= dbTrendFineMaxWindow && fineCovers {
		return dbTrendGrainOf(dbTrendTableFine)
	}
	return dbTrendGrainOf(dbTrendTableCoarse)
}

// dbTrend10sAgeOK — pencere başı 10 sn tablosunun garantili ufkunda mı
// (gelecekteki bir başlangıç da "yakın" sayılır).
func dbTrend10sAgeOK(from, now time.Time) bool {
	return now.Sub(from) <= dbTrend10sSafeAge
}

// DBDetailTrendGrain — pencere için kaynağı seçer. Kapsama probları yalnız
// ilgili kademenin penceresinde koşar (uzun pencerede cevap zaten 5m); prob
// 60 sn önbellekli (sourceCovers), hata → kapsamıyor. nil Store → 5m.
func (s *Store) DBDetailTrendGrain(ctx context.Context, from, to time.Time) DBTrendGrain {
	return s.dbDetailTrendGrainAt(ctx, from, to, time.Now())
}

func (s *Store) dbDetailTrendGrainAt(ctx context.Context, from, to, now time.Time) DBTrendGrain {
	covers10s, fine := false, false
	w := to.Sub(from)
	if w > 0 && w <= dbTrend10sMaxWindow && dbTrend10sAgeOK(from, now) {
		covers10s = s.sourceCovers(ctx, priorSrcDBSummary10s, from.Truncate(10*time.Second))
	}
	if !covers10s && w > 0 && w <= dbTrendFineMaxWindow {
		fine = s.sourceCovers(ctx, priorSrcDBSummary1m, from.Truncate(time.Minute))
	}
	return dbTrendGrainFor(from, to, now, covers10s, fine)
}

// dbDetailTrendSQL — SAF: tek veritabanının kova serisi. SQL golden testi
// db_detail_trend_test.go. Üç sınır (sert kısıt): zaman-sınırlı WHERE
// (`>= from` kovaya hizalı, `< to` — v0.9.823 sözleşmesi), LIMIT, süre
// tavanı. Kimlik üçlüsü ORDER BY önekinde (db_system, instance, db_name):
// okuma birkaç granül. nameSQL dbDetailNameFilter'dan (boş dbName =
// "bu instance'taki tüm veritabanları", karolarla AYNI kapsam).
//
// LIMIT 30000: 5m'de 90 gün = 25 920 kova; 1m yolu ≤ 181, 10s yolu ≤ 1081 kova.
//
// 2026-12-18 (Databases detay grafikleri) — süre grafiği Avg · P50 · P99
// çizer (tablolarla aynı sıra). Üçü de AYNI okumadan: üç tablo da
// duration_sum_state + quantilesTDigestState(0.5, 0.95, 0.99) taşır
// (store.go db_summary_5m / db_summary_1m / db_summary_10s); ek sorgu yok, ham spans yok,
// sınırlar aynı. Avg = sumMerge / countMerge (alert_target.go deseni).
func dbDetailTrendSQL(table, nameSQL string) string {
	table = dbTrendGrainOf(table).Table
	return `
		SELECT toUnixTimestamp64Nano(toDateTime64(time_bucket, 9))                     AS bucket_ns,
		       countMerge(span_count_state)                                            AS span_count,
		       countIfMerge(error_count_state)                                         AS error_count,
		       arrayElement(quantilesTDigestMerge(0.5, 0.95, 0.99)(duration_q_state), 3) / 1e6 AS p99_ms,
		       sumMerge(duration_sum_state) / nullIf(countMerge(span_count_state), 0) / 1e6 AS avg_ms,
		       arrayElement(quantilesTDigestMerge(0.5, 0.95, 0.99)(duration_q_state), 1) / 1e6 AS p50_ms
		FROM ` + table + `
		WHERE db_system = ? AND instance = ?` + nameSQL + `
		  AND time_bucket >= ? AND time_bucket < ?
		GROUP BY time_bucket
		ORDER BY time_bucket
		LIMIT 30000
		SETTINGS max_execution_time = 10`
}

// DBDetailTrendPoint — detay grafiğinin kovası: filo trendinin noktası
// (DBTrendPoint, /databases sparkline'larıyla aynı alanlar) + süre
// grafiğinin Avg ve P50'si. Gömülü yapı JSON'da düz alanlar olarak çıkar;
// filo yükü (/api/databases/trends) DEĞİŞMEZ.
type DBDetailTrendPoint struct {
	DBTrendPoint
	AvgMs float64 `json:"avgMs"`
	P50Ms float64 `json:"p50Ms"`
}

// DBDetailTrend — /database detay grafiklerinin yükü. Points artan zamanlı,
// boş kova yok (DBTrendPoint sözleşmesi; çağrısız dakika yükte YOKTUR —
// ızgarayı istemci kurar: frontend pages/databases/trendGrid.ts);
// Rps = kova çağrısı / BucketSec.
type DBDetailTrend struct {
	BucketSec    int                  `json:"bucketSec"`
	Source       string               `json:"source"` // db_summary_10s | db_summary_1m | db_summary_5m
	Points       []DBDetailTrendPoint `json:"points"`
	SettledToSec int64                `json:"settledToSec,omitempty"` // chart_settled.go
}

// GetDBDetailTrend — g'nin tablosundan (system, instance, dbName) kimliğinin
// kova serisi. instance "" → 'unknown' (GetDatabaseDetail ile aynı eşleme).
// 10 sn kovaya seyrek kalan veritabanı 1 dk tablodan ikinci kez okunur
// (trend_density.go); yanıtın BucketSec / Source'u çizilen seriyi söyler.
func (s *Store) GetDBDetailTrend(
	ctx context.Context, g DBTrendGrain, system, instance, dbName string, from, to time.Time,
) (*DBDetailTrend, error) {
	out, calls, err := s.readDBDetailTrend(ctx, g, system, instance, dbName, from, to)
	if err != nil || out.Source != dbTrendTable10s || !trend10sTooSparse(calls, from, to) ||
		!s.sourceCovers(ctx, priorSrcDBSummary1m, from.Truncate(time.Minute)) {
		return out, err
	}
	if fine, _, ferr := s.readDBDetailTrend(ctx, dbTrendGrainOf(dbTrendTableFine), system, instance, dbName, from, to); ferr == nil {
		return fine, nil
	}
	return out, nil // 1 dk okunamadı: eldeki 10 sn seri doğru, yalnız gürültülü
}

// readDBDetailTrend — tek kademenin okuması; calls = penceredeki çağrı.
func (s *Store) readDBDetailTrend(
	ctx context.Context, g DBTrendGrain, system, instance, dbName string, from, to time.Time,
) (*DBDetailTrend, uint64, error) {
	var calls uint64
	g = dbTrendGrainOf(g.Table) // tablo beyaz listede, BucketSec tablodan (tek kaynak)
	out := &DBDetailTrend{BucketSec: g.BucketSec, Source: g.Table, Points: []DBDetailTrendPoint{},
		SettledToSec: ChartSettledSec(from, to, time.Now())}
	if system == "" {
		return out, 0, nil
	}
	mvInstance := instance
	if mvInstance == "" {
		mvInstance = "unknown"
	}
	nameSQL, nameArgs := dbDetailNameFilter("db_name", dbName)
	bucketStart := from.Truncate(time.Duration(g.BucketSec) * time.Second)
	args := append([]any{system, mvInstance}, nameArgs...)
	args = append(args, bucketStart, to)
	rows, err := s.telemetryReadConn().Query(ctx, s.weighSQL(dbDetailTrendSQL(g.Table, nameSQL), bucketStart, g.Table), args...) // v0.10.2452
	if err != nil {
		return nil, 0, fmt.Errorf("db detay trendi (%s): %w", g.Table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			bucketNs              int64
			spanCount, errorCount uint64
			p99Ms, avgMs, p50Ms   *float64
		)
		if err := rows.Scan(&bucketNs, &spanCount, &errorCount, &p99Ms, &avgMs, &p50Ms); err != nil {
			return nil, 0, err
		}
		calls += spanCount
		out.Points = append(out.Points, DBDetailTrendPoint{
			DBTrendPoint: dbTrendPointOf(bucketNs, spanCount, errorCount, p99Ms, g.BucketSec),
			AvgMs:        safeF(avgMs),
			P50Ms:        safeF(p50Ms),
		})
	}
	return out, calls, rows.Err()
}

// dbTrendPointOf — SAF: bir kovanın noktası. Hız kovanın KENDİ genişliğine
// bölünür (10s'de 10, 1m'de 60, 5m'de 300) — sabit 300'e bölmek 1m serisini 5× düşük
// çizerdi.
func dbTrendPointOf(bucketNs int64, spanCount, errorCount uint64, p99Ms *float64, bucketSec int) DBTrendPoint {
	if bucketSec <= 0 {
		bucketSec = 300
	}
	pt := DBTrendPoint{
		T:     bucketNs,
		Rps:   float64(spanCount) / float64(bucketSec),
		P99Ms: safeF(p99Ms),
	}
	if spanCount > 0 {
		pt.ErrorRate = float64(errorCount) / float64(spanCount) * 100
	}
	return pt
}

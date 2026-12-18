package chstore

import (
	"context"
	"strconv"
	"time"
)

// DBTrendPoint is one bucket of a database's RED trend. t is unix ns at
// the bucket start; the three RED series ride alongside it. The bucket
// width is the trend's BucketSec (list: window-derived step since
// 2026-12-18; detail / messaging: 60 or 300).
//
// Rps is spans/sec within the bucket (span_count / bucket width). ErrorRate is
// 0..100. P99Ms is the merged 0.99 quantile in milliseconds.
type DBTrendPoint struct {
	T         int64   `json:"t"`         // unix ns — bucket start
	Rps       float64 `json:"rps"`       // call rate: span_count / 300
	ErrorRate float64 `json:"errorRate"` // 0..100
	P99Ms     float64 `json:"p99Ms"`     // p99 duration, ms
}

// DBTrend is the per-row sparkline + latest-bucket health snapshot
// for one database on the /databases (or /messaging) overview grid.
// Keyed identically to chstore.DBInstance / the frontend DepRow:
// (DbSystem, Instance, DbName, Cluster). Cluster is empty for
// db_summary_5m-sourced rows (DB rows carry no cluster dimension);
// it rides the struct so the same shape can serve the messaging
// grid join key without a second type.
//
// Points is an ascending-time array of ~bucketsPerWindow entries
// (one per 5-minute bucket the window covers, capped). The Cur*
// fields are the latest non-empty bucket's snapshot — what the
// per-row health gauge renders without the frontend having to
// scan the array.
type DBTrend struct {
	DbSystem string `json:"dbSystem"`
	Instance string `json:"instance"`
	DbName   string `json:"dbName"`
	Cluster  string `json:"cluster"`

	Points []DBTrendPoint `json:"points"`

	// Son TAM kovanın sağlık anlık görüntüsü (rozet kaynağı).
	//
	// v0.9.820 — "son kova" idi, "son TAM kova" oldu. Canlı bir pencerede
	// en son kova henüz DOLUYOR: 5 dakikalık bir kovanın ilk saniyesinde
	// okunan rps neredeyse sıfır, p99 ise o ana dek görülmüş birkaç
	// span'in quantile'ı. Rozet bu yüzden her sayfa yenilemesinde
	// "trafik durdu / gecikme düzeldi" diye parlıyordu ve operatör
	// sayfayı yenileyince kendi kendine "düzelen" bir sistem görüyordu.
	// Sağlık göstergesinin dalgalanması, sağlık göstergesinin olmamasından
	// kötüdür.
	CurRps       float64 `json:"curRps"`
	CurErrorRate float64 `json:"curErrorRate"` // 0..100
	CurP99Ms     float64 `json:"curP99Ms"`
	// CurFromPartial — pencerede TEK BİR tam kova bile yoktu, rozet
	// dolmakta olan kovadan okundu. omitempty: normal hâlde alan hiç
	// çıkmaz; çıktığında frontend tooltip'i bunu söyler.
	CurFromPartial bool `json:"curFromPartial,omitempty"`
	// BucketSec — v0.10.2450: kova genişliği (sn). Messaging trendi 60 | 300
	// (msgTrendGrainFor); 2026-12-18'den beri /databases liste trendi de
	// doldurur (dbListTrendStepSec, 300 … 86400).
	BucketSec int `json:"bucketSec,omitempty"`
	// CurBucketSec — 2026-12-18 (tur 2 inceleme): Cur* alanlarının kova
	// genişliği BucketSec'ten farklıysa (liste trendi uzun pencerede 3 sa /
	// 12 sa adımla çizer ama sağlık çipi hâlâ son TAM 5 dk kovadan okunur)
	// 300; aynıysa alan çıkmaz.
	CurBucketSec int `json:"curBucketSec,omitempty"`
}

// dbTrendCurrentIdx — sağlık rozetinin okunacağı noktanın indeksi.
// SAF; tablo-güdümlü test (databases_series_test.go).
//
// Sondan geriye ilk TAM kovayı arar. Hiç yoksa (pencere tek ve hâlâ
// dolan bir kovadan ibaret) son noktaya düşer ve partial=true ile bunu
// İLAN eder — sessizce yanlış bir sayı basmaktansa "bu sayı henüz
// oturmadı" demek.
//
// Boş seri → (-1, false): çağıran Cur* alanlarına dokunmaz.
func dbTrendCurrentIdx(pts []DBTrendPoint, bucketSec, nowUnix int64) (int, bool) {
	if len(pts) == 0 {
		return -1, false
	}
	for i := len(pts) - 1; i >= 0; i-- {
		start := pts[i].T / 1e9
		if start+bucketSec <= nowUnix {
			return i, false
		}
	}
	return len(pts) - 1, true
}

// dbListTrendStepRungs — 2026-12-18 (Databases tur 2): liste trend
// sütununun kova adımı pencereden türer. Eskiden her pencere 5 dk kovayla
// geliyordu: 7 g = 2016 nokta/DB, ~100 DB'de LIMIT 200000 aşılıyor ve kesme
// alfabetik olduğu için sona kalan sistemlerin sparkline'ı sessizce boş
// çıkıyordu. Basamaklar günü tam böler (kova sınırları gün sınırına oturur);
// hedef DB başına ≤ dbListTrendTargetPoints nokta.
var dbListTrendStepRungs = []int{300, 600, 900, 1800, 3600, 7200, 10800, 21600, 43200, 86400}

// dbListTrendTargetPoints — 120 px'lik sparkline için yeterli nokta.
const dbListTrendTargetPoints = 60

// dbTrendsRowCap — sonuç satırı tavanı. Adım pencereden türediği için DB
// başına ≤ ~61 satır: tavan ancak ~3 300 kimlikten sonra dolar. Dolarsa son
// (yarım kalmış olabilecek) kimlik atılır ve yanıt capped=true taşır —
// sessiz kesme yok.
const dbTrendsRowCap = 200000

// dbListTrendStepSec — SAF: pencere için kova adımı (sn). ≤ 5 sa pencere
// bugünkü gibi 5 dk; üstünde en küçük basamak ki nokta sayısı ≤ 60.
func dbListTrendStepSec(from, to time.Time) int {
	w := to.Sub(from).Seconds()
	for _, s := range dbListTrendStepRungs {
		if w/float64(s) <= dbListTrendTargetPoints {
			return s
		}
	}
	return dbListTrendStepRungs[len(dbListTrendStepRungs)-1]
}

// dbTrendsSQL — SAF: filo geneli liste trendi. db_summary_5m kovaları
// stepSec adımında YENİDEN gruplanır (sayaç state'leri ve TDigest
// birleştirmesi kova birleştirmede doğru kalır). Kova anahtarı epoch
// saniyesinin tamsayı bölümü: sunucu saat diliminden bağımsız (prod CH UTC
// olmayabilir). stepSec yalnız dbListTrendStepRungs'tan gelir; başka değer
// 300'e düşer. Üç sınır: zaman-sınırlı WHERE (`< to`, v0.9.823), LIMIT
// (tavan + 1: dolduğu anlaşılsın), süre tavanı.
func dbTrendsSQL(stepSec int) string {
	ok := false
	for _, s := range dbListTrendStepRungs {
		if s == stepSec {
			ok = true
		}
	}
	if !ok {
		stepSec = 300
	}
	step := strconv.Itoa(stepSec)
	return `
		SELECT db_system,
		       instance,
		       db_name,
		       toUInt64(intDiv(toUnixTimestamp(time_bucket), ` + step + `) * ` + step + `)      AS bucket_s,
		       countMerge(span_count_state)                                            AS span_count,
		       countIfMerge(error_count_state)                                         AS error_count,
		       arrayElement(quantilesTDigestMerge(0.5, 0.95, 0.99)(duration_q_state), 3) / 1e6 AS p99_ms
		FROM db_summary_5m
		WHERE time_bucket >= ? AND time_bucket < ?
		GROUP BY db_system, instance, db_name, bucket_s
		ORDER BY db_system, instance, db_name, bucket_s
		LIMIT ` + strconv.Itoa(dbTrendsRowCap+1) + `
		SETTINGS max_execution_time = 15`
}

// dbTrendRow — dbTrendsSQL'in bir satırı.
type dbTrendRow struct {
	system, instance, dbName string
	bucketSec                int64
	spanCount, errorCount    uint64
	p99Ms                    *float64
}

// foldDBTrendRows — SAF: sıralı satırları kimlik başına seriye katlar.
// Satır sayısı rowCap'i AŞARSA (sorgu tavan+1 ister) son kimlik atılır —
// sıralama kimlik önekli olduğu için yarım kalmış olabilecek tek seri odur —
// ve capped=true döner.
func foldDBTrendRows(rows []dbTrendRow, rowCap, stepSec int) ([]DBTrend, bool) {
	capped := len(rows) > rowCap
	if capped {
		rows = rows[:rowCap]
	}
	out := []DBTrend{}
	type key struct{ system, instance, dbName string }
	idxByKey := map[key]int{}
	for _, r := range rows {
		k := key{r.system, r.instance, r.dbName}
		i, ok := idxByKey[k]
		if !ok {
			out = append(out, DBTrend{
				DbSystem: r.system, Instance: r.instance, DbName: r.dbName,
				Points: []DBTrendPoint{}, BucketSec: stepSec,
			})
			i = len(out) - 1
			idxByKey[k] = i
		}
		out[i].Points = append(out[i].Points, dbTrendPointOf(r.bucketSec*1e9, r.spanCount, r.errorCount, r.p99Ms, stepSec))
	}
	if capped && len(out) > 0 {
		out = out[:len(out)-1]
	}
	return out, capped
}

// DBTrendsResult — /api/databases/trends yükü (2026-12-18, tur 2): seriler +
// kova adımı + tavan bayrağı. Capped iken listede trendi olmayan satırların
// hücresi "tavan" der, "bu pencerede trend yok" demez.
type DBTrendsResult struct {
	Trends    []DBTrend `json:"trends"`
	BucketSec int       `json:"bucketSec"`
	Capped    bool      `json:"capped"`
}

// GetDBTrends reads db_summary_5m bucketed by (db_system, instance, db_name)
// and a window-derived step (dbListTrendStepSec) over [from,to] and returns
// one DBTrend per (db_system, instance, db_name) — a small call-rate / p99 /
// error-rate sparkline plus the latest-full-bucket health snapshot. Drives
// the per-row RED sparklines (#1) + health gauges (#6) on the /databases grid.
//
// MV-only (NOT raw spans) per the aggregate-read invariant — same
// AggregatingMergeTree the overview's GetDatabases reads, so the row
// identities line up exactly. Bounded three ways (dbTrendsSQL).
//
// from is truncated to the step grid so a rolling window snaps to bucket
// boundaries and the first point covers a whole step (cache key + bucket
// alignment stay stable across adjacent polls). Every rung divides a day, so
// Go's Truncate (zero-time based) agrees with the epoch-based SQL bucket.
//
// v0.9.823 — ÜST SINIR `< to`, `<= to` DEĞİL (sözleşme
// db_bucket_bound_test.go'da; dbTrendsSQL'e çapalı).
//
// env: db_summary_5m deploy_env taşımaz; uç env almaz, sayfa env seçiliyken
// sütun başlığında "tüm ortamlar" beyan eder (DependenciesTable).
func (s *Store) GetDBTrends(ctx context.Context, from, to time.Time) (*DBTrendsResult, error) {
	if from.IsZero() {
		from = time.Now().Add(-1 * time.Hour)
	}
	if to.IsZero() {
		to = time.Now()
	}
	stepSec := dbListTrendStepSec(from, to)
	bucketStart := from.Truncate(time.Duration(stepSec) * time.Second)

	// countIfMerge for the error state because the MV defines it as
	// countIfState(status_code = 'error'); countMerge would silently read
	// the wrong aggregate.
	rows, err := s.conn.Query(ctx, s.weighSQL(dbTrendsSQL(stepSec), bucketStart, "db_summary_5m"), bucketStart, to) // v0.10.2435 — sampling-weight Phase 2
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	raw := []dbTrendRow{}
	for rows.Next() {
		var r dbTrendRow
		var bucketS uint64
		if err := rows.Scan(&r.system, &r.instance, &r.dbName, &bucketS, &r.spanCount, &r.errorCount, &r.p99Ms); err != nil {
			return nil, err
		}
		r.bucketSec = int64(bucketS)
		raw = append(raw, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out, capped := foldDBTrendRows(raw, dbTrendsRowCap, stepSec)
	now := time.Now()
	if stepSec <= 300 {
		// v0.9.820 — Cur* son TAM kovadan (gerekçe: DBTrend başlığı).
		applyDBTrendCurrent(out, int64(stepSec), now.Unix())
		return &DBTrendsResult{Trends: out, BucketSec: stepSec, Capped: capped}, nil
	}
	// 2026-12-18 (tur 2 inceleme) — adım 5 dk'dan büyükse sağlık çipi seri
	// noktasından OKUNMAZ: 7 g'de 3 sa, 30 g'de 12 sa'lik son tam kova
	// yarım saat önceki bir arızayı saatlerin ortalamasına gömer ya da
	// düzelmiş bir DB'yi kırmızı tutar. Cur* her pencerede son TAM 5 dk
	// kovadan: kimlik başına tek satır dönen ayrı, sınırlı bir okuma.
	cur, err := s.dbTrendCurrent5m(ctx, from.Truncate(5*time.Minute), to, now)
	if err != nil {
		return nil, err
	}
	applyDBTrendCurrent5m(out, cur, now.Unix())
	return &DBTrendsResult{Trends: out, BucketSec: stepSec, Capped: capped}, nil
}

// dbTrendCurrent5mSQL — SAF: kimlik başına son TAM 5 dk kovası (yoksa son
// dolan kova). Sıra: önce "kapanmış mı" (bind: now unix), sonra en yeni;
// LIMIT 1 BY kimlik başına tek satır bırakır. Üç sınır: zaman-sınırlı WHERE
// (`< to`, v0.9.823), LIMIT, süre tavanı. Sorgu pencereyi eski liste
// okumasıyla aynı 5 dk taneyle tarar ama kimlik başına bir satır döndürür.
func dbTrendCurrent5mSQL() string {
	return `
		SELECT db_system,
		       instance,
		       db_name,
		       toUInt64(toUnixTimestamp(time_bucket))                                   AS bucket_s,
		       countMerge(span_count_state)                                            AS span_count,
		       countIfMerge(error_count_state)                                         AS error_count,
		       arrayElement(quantilesTDigestMerge(0.5, 0.95, 0.99)(duration_q_state), 3) / 1e6 AS p99_ms
		FROM db_summary_5m
		WHERE time_bucket >= ? AND time_bucket < ?
		GROUP BY db_system, instance, db_name, time_bucket
		ORDER BY db_system, instance, db_name, (toUnixTimestamp(time_bucket) + 300 <= ?) DESC, time_bucket DESC
		LIMIT 1 BY db_system, instance, db_name
		LIMIT ` + strconv.Itoa(dbTrendsRowCap) + `
		SETTINGS max_execution_time = 15`
}

func (s *Store) dbTrendCurrent5m(ctx context.Context, from, to, now time.Time) ([]dbTrendRow, error) {
	rows, err := s.conn.Query(ctx, s.weighSQL(dbTrendCurrent5mSQL(), from, "db_summary_5m"), from, to, now.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []dbTrendRow{}
	for rows.Next() {
		var r dbTrendRow
		var bucketS uint64
		if err := rows.Scan(&r.system, &r.instance, &r.dbName, &bucketS, &r.spanCount, &r.errorCount, &r.p99Ms); err != nil {
			return nil, err
		}
		r.bucketSec = int64(bucketS)
		out = append(out, r)
	}
	return out, rows.Err()
}

// applyDBTrendCurrent5m — SAF: Cur* alanlarını kimlik başına son 5 dk
// satırından doldurur (adım > 300 yolu). Satırı olmayan seri Cur*'a
// dokunmaz; her seri CurBucketSec=300 taşır ki tooltip "5 dk" desin.
func applyDBTrendCurrent5m(out []DBTrend, cur []dbTrendRow, nowUnix int64) {
	type key struct{ system, instance, dbName string }
	byKey := make(map[key]dbTrendRow, len(cur))
	for _, r := range cur {
		byKey[key{r.system, r.instance, r.dbName}] = r
	}
	for i := range out {
		out[i].CurBucketSec = 300
		r, ok := byKey[key{out[i].DbSystem, out[i].Instance, out[i].DbName}]
		if !ok {
			continue
		}
		p := dbTrendPointOf(r.bucketSec*1e9, r.spanCount, r.errorCount, r.p99Ms, 300)
		out[i].CurRps = p.Rps
		out[i].CurErrorRate = p.ErrorRate
		out[i].CurP99Ms = p.P99Ms
		out[i].CurFromPartial = r.bucketSec+300 > nowUnix
	}
}

// applyDBTrendCurrent — her trendin Cur* alanlarını son TAM kovadan
// doldurur. GetDBTrends ve GetMessagingTrends'in ORTAK adımı: iki
// sayfanın sağlık rozeti aynı tanımdan okumalı.
//
// v0.10.2450 — bucketSec parametre: messaging trendi 1 dk kovadan da
// okunabiliyor (msgTrendGrainFor); "tam kova" kovanın KENDİ genişliğiyle.
func applyDBTrendCurrent(out []DBTrend, bucketSec, nowUnix int64) {
	for i := range out {
		idx, partial := dbTrendCurrentIdx(out[i].Points, bucketSec, nowUnix)
		if idx < 0 {
			continue
		}
		p := out[i].Points[idx]
		out[i].CurRps = p.Rps
		out[i].CurErrorRate = p.ErrorRate
		out[i].CurP99Ms = p.P99Ms
		out[i].CurFromPartial = partial
	}
}

// DbNamesBySystem returns the dominant db.name (schema / instance) per
// db.system over [from,to], ranked by call volume, read from db_summary_5m
// (the db.name dimension added in v0.5.327). The service-graph endpoint uses
// it to enrich database nodes — which are keyed on db.system — with the OTel
// db.name on their card. MV-only (never raw spans); the MV coalesces a missing
// db.name to 'default', which we skip so only a real schema/instance shows.
func (s *Store) DbNamesBySystem(ctx context.Context, from, to time.Time) (map[string]string, error) {
	if from.IsZero() {
		from = time.Now().Add(-1 * time.Hour)
	}
	if to.IsZero() {
		to = time.Now()
	}
	bucketStart := from.Truncate(5 * time.Minute)
	rows, err := s.conn.Query(ctx, s.weighSQL(` // v0.10.2435 — sampling-weight Phase 2
		SELECT db_system, db_name, countMerge(span_count_state) AS calls
		FROM db_summary_5m
		WHERE time_bucket >= ? AND time_bucket < ?
		  AND db_name != '' AND db_name != 'default'
		GROUP BY db_system, db_name
		ORDER BY db_system, calls DESC
		LIMIT 5000
		SETTINGS max_execution_time = 10`, bucketStart, "db_summary_5m"), bucketStart, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// ORDER BY db_system, calls DESC → the first row seen for a db_system is
	// its busiest db.name; keep that one.
	out := map[string]string{}
	for rows.Next() {
		var system, dbName string
		var calls uint64
		if err := rows.Scan(&system, &dbName, &calls); err != nil {
			return nil, err
		}
		if _, seen := out[system]; !seen {
			out[system] = dbName
		}
	}
	return out, rows.Err()
}

// GetMessagingTrends (v0.9.434, kuyruk #3b — desen paritesi) —
// GetDBTrends'in messaging ikizi: messaging_summary_5m'i
// (msg_system, cluster, destination, time_bucket) kırılımında okur,
// satır başına sparkline + son-bucket sağlık anlık görüntüsü döner.
// DBTrend şekli yeniden kullanılır (başlık yorumu bunu zaten
// vadediyordu): DbSystem=msg_system, Instance=destination,
// Cluster=cluster, DbName boş — frontend join anahtarı messaging'de
// (system|cluster|destination). MV-only; üç sınır (time-bounded WHERE
// + LIMIT + max_execution_time). error_count_state bu MV'de countState
// — countMerge (db_summary_5m'in countIfMerge'ünden farklı, getMessaging
// ile birebir aynı okuma).
//
// v0.10.2450 — kaynak g'den (MessagingTrendGrain): ≤ 3 sa pencerede ve
// messaging_summary_1m pencere başını kapsıyorsa 1 dk kova, aksi 5m.
// Rps kovanın KENDİ genişliğine bölünür; Cur* son TAM kovadan — 1m'de
// tam sayılmak için kova bittikten sonra msgTrendSettle (30 sn) geçmeli
// (geç gelen span'ler son dakikayı eksik sayıp sahte "trafik düştü"
// rozeti basmasın).
func (s *Store) GetMessagingTrends(ctx context.Context, g DBTrendGrain, from, to time.Time) ([]DBTrend, error) {
	if from.IsZero() {
		from = time.Now().Add(-1 * time.Hour)
	}
	if to.IsZero() {
		to = time.Now()
	}
	if g.Table != msgTrendTableFine {
		g = DBTrendGrain{Table: msgTrendTableCoarse, BucketSec: 300}
	}
	bucketStart := from.Truncate(time.Duration(g.BucketSec) * time.Second)
	rows, err := s.conn.Query(ctx, s.weighSQL(msgTrendsSQL(g.Table), bucketStart, g.Table), bucketStart, to) // v0.10.2435 — sampling-weight Phase 2
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []DBTrend{}
	type key struct{ system, cluster, dest string }
	idxByKey := map[key]int{}
	for rows.Next() {
		var (
			system, cluster, dest string
			bucketNs              int64
			spanCount, errorCount uint64
			p99Ms                 *float64
		)
		if err := rows.Scan(&system, &cluster, &dest, &bucketNs, &spanCount, &errorCount, &p99Ms); err != nil {
			return nil, err
		}
		k := key{system, cluster, dest}
		i, ok := idxByKey[k]
		if !ok {
			out = append(out, DBTrend{
				DbSystem:  system,
				Instance:  dest,
				Cluster:   cluster,
				Points:    []DBTrendPoint{},
				BucketSec: g.BucketSec,
			})
			i = len(out) - 1
			idxByKey[k] = i
		}
		out[i].Points = append(out[i].Points, dbTrendPointOf(bucketNs, spanCount, errorCount, p99Ms, g.BucketSec))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// v0.9.820 — DB ikiziyle aynı kural: rozet son TAM kovadan.
	applyDBTrendCurrent(out, int64(g.BucketSec), msgTrendCurrentNow(g, time.Now()).Unix())
	return out, nil
}

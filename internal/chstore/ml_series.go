package chstore

// ml_series.go — ML log dilim 1: servis × seviye × kova sayım serisi
// (taban CH'de; ES'e yalnız son pencere sorulur — audit K2). Tablo store.go
// `ml_series` (RMT(version), ORDER BY (signal, service, part, bucket,
// bucket_sec), TTL 28 g). Backfill 1 saatlik kova yazar (bucket_sec=3600);
// taban okuması oranı hedef kovaya normalize eder (count·target/bucket_sec).

import (
	"context"
	"strconv"
	"strings"
	"time"
)

type MLSeriesRow struct {
	Signal    string
	Service   string
	Part      string // log: seviye; trace: endpoint
	Bucket    time.Time
	BucketSec uint32
	Count     float64
}

// InsertMLSeries — toplu yazım (RMT: aynı anahtar yeniden yazılır, idempotent).
func (s *Store) InsertMLSeries(ctx context.Context, rows []MLSeriesRow) error {
	if len(rows) == 0 {
		return nil
	}
	batch, err := s.conn.PrepareBatch(ctx, `INSERT INTO ml_series (signal, service, part, bucket, bucket_sec, count)`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := batch.Append(r.Signal, r.Service, r.Part, r.Bucket.UTC(), r.BucketSec, r.Count); err != nil {
			return err
		}
	}
	return batch.Send()
}

// MLBaselineRequest — aynı takvim sınıfı günler × saat penceresi.
type MLBaselineRequest struct {
	Signal    string
	Dates     []string // "2026-10-24" … (takvim sınıfı eşleşen günler)
	HourFrom  int      // yerel saat penceresi [HourFrom, HourTo] (döngüsel değil; çağıran böler)
	HourTo    int
	TargetSec int // normalize hedefi (ör. 300)
	TZ        string
	// Fresh — yalnız Since'ten beri yazılmış örnekleri geçerli olan parçalar
	// (bkz. MLFullSince); öteki parçalar etkilenmez.
	Fresh []MLFreshParts
	// SkipPrefix — bu önekli parçalar okunmaz ("" = hepsi okunur). Ortak
	// 20.000'lik tavanda başka dedektörün serileri çağıranınkileri düşürmesin.
	SkipPrefix string
}

type MLFreshParts struct {
	Parts []string
	Since time.Time
}

// MLBaselineSeries — anahtar → normalize edilmiş oran örnekleri.
type MLBaselineSeries map[string][]float64 // key = service + "\x00" + part

func MLSeriesKey(service, part string) string { return service + "\x00" + part }

// mlBaselineSQL — SAF. Tavan ölçü başınadır: servis düzeyi parçaların (`*|…`)
// ve metrik ifadelerinin (`metric_…`; topic'leri ifadesiyle birlikte) her biri
// kendi 20.000 serisini, kalan bütün parçalar birlikte 20.000 seriyi
// alır. Tek ortak tavanda artan servis satırları uç nokta ve bağımlılık
// serilerini tabandan düşürürdü (seçim sırasızdır).
func mlBaselineSQL(fresh int, skip bool) string {
	cond := strings.Repeat(`
		  AND (part NOT IN (?) OR bucket >= ?)`, fresh)
	if skip {
		cond += `
		  AND NOT startsWith(part, ?)`
	}
	return `
		SELECT service, part, groupArray(count * ? / bucket_sec) AS xs
		FROM ml_series
		WHERE signal = ?
		  AND toDate(bucket, ?) IN (?)
		  AND toHour(bucket, ?) BETWEEN ? AND ?
		  AND bucket >= ?` + cond + `
		GROUP BY service, part
		LIMIT 20000 BY multiIf(startsWith(part, '*|'), part, startsWith(part, 'metric_'), splitByChar('#', part)[1], '')
		SETTINGS max_execution_time = 10`
}

// system_settings anahtarları: servis tabanının (yanıt süresi | hata oranı)
// geçerli ilk kovası, unix sn. 1 = eski örnekler de geçerli.
const (
	MLSvcRTFullSinceKey  = "ml_svc_rt_full_since"
	MLSvcErrFullSinceKey = "ml_svc_err_full_since"
	// MLDepErrFullSincePrefix + aile (db | messaging): bağımlılık hata oranı tabanı.
	MLDepErrFullSincePrefix = "ml_dep_err_full_since_"
)

// MLFullSince — işareti okur; yoksa first'ü işaret olarak yazar. Yazan yalnız
// ML lideridir.
func (s *Store) MLFullSince(ctx context.Context, key string, first time.Time) (time.Time, error) {
	raw, err := s.GetSetting(ctx, key)
	if err != nil {
		return time.Time{}, err
	}
	if n, perr := strconv.ParseInt(string(raw), 10, 64); perr == nil && n > 0 {
		return time.Unix(n, 0), nil
	}
	return first, s.PutSetting(ctx, key, strconv.AppendInt(nil, first.Unix(), 10))
}

// MLBaseline — tek CH okuması; örnekler Go'da medyan/MAD'a gider (ml paketi).
// FINAL yok: RMT çift satırı groupArray'de iki örnek olur, medyan dayanıklı.
func (s *Store) MLBaseline(ctx context.Context, req MLBaselineRequest) (MLBaselineSeries, error) {
	if len(req.Dates) == 0 {
		return MLBaselineSeries{}, nil
	}
	tz := req.TZ
	if tz == "" {
		tz = "UTC"
	}
	args := []any{float64(req.TargetSec), req.Signal, tz, req.Dates, tz, req.HourFrom, req.HourTo,
		time.Now().Add(-35 * 24 * time.Hour).UTC()} // bucket DateTime: DateTime64 bind YOK (AST pini)
	for _, f := range req.Fresh {
		args = append(args, f.Parts, f.Since.UTC())
	}
	if req.SkipPrefix != "" {
		args = append(args, req.SkipPrefix)
	}
	rows, err := s.conn.Query(ctx, mlBaselineSQL(len(req.Fresh), req.SkipPrefix != ""), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := MLBaselineSeries{}
	for rows.Next() {
		var svc, part string
		var xs []float64
		if err := rows.Scan(&svc, &part, &xs); err != nil {
			return nil, err
		}
		out[MLSeriesKey(svc, part)] = xs
	}
	return out, rows.Err()
}

// MLPoint — zaman damgalı seri noktası (backtest / replay).
type MLPoint struct {
	T int64   `json:"t"` // unix sn (kova başı)
	V float64 `json:"v"` // hedef kovaya normalize
}

// MLSeriesRange — bir servisin [from, to) aralığındaki tüm parçaları,
// hedef kovaya normalize (backtest motoru). Servis zorunlu: tek servis ×
// ≤ 6 hafta, tavan 400k nokta. FINAL yok: çift satır aynı (t, v) iki kez
// gelir, çağıran t ile tekilleştirir.
func (s *Store) MLSeriesRange(ctx context.Context, signal, service string, from, to time.Time, targetSec int) (map[string][]MLPoint, error) {
	rows, err := s.conn.Query(ctx, `
		SELECT part, toUnixTimestamp(bucket) AS t, count * ? / bucket_sec AS v
		FROM ml_series
		WHERE signal = ? AND service = ? AND bucket >= ? AND bucket < ?
		ORDER BY part, t
		LIMIT 400000
		SETTINGS max_execution_time = 10`,
		float64(targetSec), signal, service, from.UTC(), to.UTC()) // DateTime kolon: DateTime64 bind YOK
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]MLPoint{}
	for rows.Next() {
		var part string
		var t uint32
		var v float64
		if err := rows.Scan(&part, &t, &v); err != nil {
			return nil, err
		}
		pts := out[part]
		if n := len(pts); n > 0 && pts[n-1].T == int64(t) {
			continue
		}
		out[part] = append(pts, MLPoint{T: int64(t), V: v})
	}
	return out, rows.Err()
}

// MLSeriesOldest — sinyalin en eski kovası (sıfır = satır yok); backfill kararı.
func (s *Store) MLSeriesOldest(ctx context.Context, signal string) (time.Time, error) {
	rows, err := s.conn.Query(ctx, `SELECT min(bucket) FROM ml_series WHERE signal = ? SETTINGS max_execution_time = 5`, signal)
	if err != nil {
		return time.Time{}, err
	}
	defer rows.Close()
	var t time.Time
	if rows.Next() {
		if err := rows.Scan(&t); err != nil {
			return time.Time{}, err
		}
	}
	if t.Year() < 2000 {
		return time.Time{}, rows.Err()
	}
	return t, rows.Err()
}

// MLSeriesKeyRow — bir seri anahtarı.
type MLSeriesKeyRow struct{ Service, Part string }

// MLSeriesParts — `since`'den beri yazılmış, öneki tutan seri anahtarları
// (log dilim 2: izlenen şablon aileleri restart sonrası geri yüklenir).
func (s *Store) MLSeriesParts(ctx context.Context, signal, prefix string, since time.Time) ([]MLSeriesKeyRow, error) {
	rows, err := s.conn.Query(ctx, `
		SELECT DISTINCT service, part FROM ml_series
		WHERE signal = ? AND startsWith(part, ?) AND bucket >= ?
		LIMIT 2000
		SETTINGS max_execution_time = 5`, signal, prefix, since.UTC()) // DateTime kolon: DateTime64 bind YOK
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MLSeriesKeyRow
	for rows.Next() {
		var r MLSeriesKeyRow
		if err := rows.Scan(&r.Service, &r.Part); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MLSeriesFirstSeen — öneki tutan anahtarların [since, before) içindeki ilk
// kovası (log dilim 3: nadir hata kodu "kod bu serviste görülmüş mü" +
// servisin kod geçmişi ne kadar eski). Anahtar MLSeriesKey(service, part).
func (s *Store) MLSeriesFirstSeen(ctx context.Context, signal, prefix string, since, before time.Time) (map[string]time.Time, error) {
	rows, err := s.conn.Query(ctx, `
		SELECT service, part, min(bucket) FROM ml_series
		WHERE signal = ? AND startsWith(part, ?) AND bucket >= ? AND bucket < ? AND count > 0
		GROUP BY service, part
		LIMIT 50000
		SETTINGS max_execution_time = 5`, signal, prefix, since.UTC(), before.UTC()) // DateTime kolon: DateTime64 bind YOK
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var svc, part string
		var t time.Time
		if err := rows.Scan(&svc, &part, &t); err != nil {
			return nil, err
		}
		out[MLSeriesKey(svc, part)] = t
	}
	return out, rows.Err()
}

// MLProfileRequest — mevsimsel profil: aynı takvim sınıfı günlerin gün-içi
// dilim (slot = gün saniyesi / TargetSec) başına çeyreklikleri.
type MLProfileRequest struct {
	Signal     string
	Parts      []string // tam parça adları; boşsa PartPrefix
	PartPrefix string
	PartSuffix string // ek süzgeç (trace kırılması: "|p95"); "" = yok
	Dates      []string
	Slots      []int // istenen dilimler (≤ 288)
	TargetSec  int
	TZ         string
}

// MLProfileStat — dilim çeyreklikleri (normalize).
type MLProfileStat struct{ Q25, Q50, Q75 float64 }

// MLSeasonalProfile — tek okuma: anahtar → dilim → çeyreklik (CUSUM referansı).
func (s *Store) MLSeasonalProfile(ctx context.Context, req MLProfileRequest) (map[string]map[int]MLProfileStat, error) {
	out := map[string]map[int]MLProfileStat{}
	if len(req.Dates) == 0 || len(req.Slots) == 0 || req.TargetSec <= 0 {
		return out, nil
	}
	tz := req.TZ
	if tz == "" {
		tz = "UTC"
	}
	partCond, partArg := mlPartCond(req.Parts, req.PartPrefix, req.PartSuffix)
	rows, err := s.conn.Query(ctx, `
		SELECT service, part, intDiv(toUInt32(toHour(bucket, ?)) * 3600 + toUInt32(toMinute(bucket, ?)) * 60, ?) AS slot,
		       quantiles(0.25, 0.5, 0.75)(count * ? / bucket_sec) AS q
		FROM ml_series
		WHERE signal = ? AND `+partCond+`
		  AND toDate(bucket, ?) IN (?)
		  AND bucket >= ?
		GROUP BY service, part, slot
		HAVING slot IN (?)
		LIMIT 400000
		SETTINGS max_execution_time = 10`,
		tz, tz, req.TargetSec, float64(req.TargetSec), req.Signal, partArg, tz, req.Dates,
		time.Now().Add(-35*24*time.Hour).UTC(), req.Slots) // bucket DateTime: DateTime64 bind YOK
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var svc, part string
		var slot uint32
		var q []float64
		if err := rows.Scan(&svc, &part, &slot, &q); err != nil {
			return nil, err
		}
		if len(q) != 3 {
			continue
		}
		k := MLSeriesKey(svc, part)
		if out[k] == nil {
			out[k] = map[int]MLProfileStat{}
		}
		out[k][int(slot)] = MLProfileStat{Q25: q[0], Q50: q[1], Q75: q[2]}
	}
	return out, rows.Err()
}

// MLSeriesRecent — tüm servislerin parçalarının [since, ∞) noktaları
// (CUSUM penceresi), hedef kovaya normalize; yalnız hedef kova çözünürlüğü.
func (s *Store) MLSeriesRecent(ctx context.Context, signal string, parts []string, partPrefix, partSuffix string, since time.Time, targetSec int) (map[string][]MLPoint, error) {
	partCond, partArg := mlPartCond(parts, partPrefix, partSuffix)
	rows, err := s.conn.Query(ctx, `
		SELECT service, part, toUnixTimestamp(bucket) AS t, max(count) AS v
		FROM ml_series
		WHERE signal = ? AND `+partCond+` AND bucket >= ? AND bucket_sec = ?
		GROUP BY service, part, t
		ORDER BY service, part, t
		LIMIT 400000
		SETTINGS max_execution_time = 10`, signal, partArg, since.UTC(), uint32(targetSec))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]MLPoint{}
	for rows.Next() {
		var svc, part string
		var t uint32
		var v float64
		if err := rows.Scan(&svc, &part, &t, &v); err != nil {
			return nil, err
		}
		k := MLSeriesKey(svc, part)
		out[k] = append(out[k], MLPoint{T: int64(t), V: v})
	}
	return out, rows.Err()
}

// mlPartCond — SAF: parça süzgeci; tek bağ argümanı (tam liste | önek | sonek).
func mlPartCond(parts []string, prefix, suffix string) (string, any) {
	switch {
	case len(parts) > 0:
		return "part IN (?)", parts
	case suffix != "":
		return "endsWith(part, ?)", suffix
	}
	return "startsWith(part, ?)", prefix
}

// v0.10.2018 (T-err) — trace_error_count tabanı.
// mlSuffixBaselineSQL — MLBaseline'ın parça sonekiyle daraltılmış ikizi;
// zaman damgaları da döner (dedektör sıfır dolgusu için "ölçülen kova"
// kümesini kurar). FINAL yok: RMT çift satırı medyanı/üst sınırı bozmaz.
const mlSuffixBaselineSQL = `
		SELECT service, part, groupArray(toUnixTimestamp(bucket)) AS ts, groupArray(count * ? / bucket_sec) AS xs
		FROM ml_series
		WHERE signal = ?
		  AND endsWith(part, ?)
		  AND toDate(bucket, ?) IN (?)
		  AND toHour(bucket, ?) BETWEEN ? AND ?
		  AND bucket >= ?
		GROUP BY service, part
		LIMIT 20000
		SETTINGS max_execution_time = 10`

// MLSuffixBaseline — taban örnekleri + zaman damgaları (parça soneki süzgeçli).
// Dönüş: anahtar → noktalar (hijyen dışlaması uygulanmış).
func (s *Store) MLSuffixBaseline(ctx context.Context, req MLBaselineRequest, suffix string) (map[string][]MLPoint, error) {
	out := map[string][]MLPoint{}
	if len(req.Dates) == 0 {
		return out, nil
	}
	tz := req.TZ
	if tz == "" {
		tz = "UTC"
	}
	rows, err := s.conn.Query(ctx, mlSuffixBaselineSQL,
		float64(req.TargetSec), req.Signal, suffix, tz, req.Dates, tz, req.HourFrom, req.HourTo,
		time.Now().Add(-35*24*time.Hour).UTC()) // bucket DateTime: DateTime64 bind YOK
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var svc, part string
		var ts []uint32
		var xs []float64
		if err := rows.Scan(&svc, &part, &ts, &xs); err != nil {
			return nil, err
		}
		if len(ts) != len(xs) {
			continue
		}
		pts := make([]MLPoint, 0, len(xs))
		for i, v := range xs {
			pts = append(pts, MLPoint{T: int64(ts[i]), V: v})
		}
		out[MLSeriesKey(svc, part)] = pts
	}
	return out, rows.Err()
}

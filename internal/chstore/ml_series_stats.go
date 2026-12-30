package chstore

import (
	"context"
	"strings"
	"time"
)

// ml_series_stats.go — önekli parçaların taban ÖZETİ (n, medyan, MAD).
// MLBaseline ham örnekleri döndürür ve tavanını bütün trace parçalarıyla
// paylaşır; bağımlılık dedektörü on binlerce seri okur, özet ClickHouse'ta
// hesaplanınca pod belleğine seri başına üç sayı gelir.

// MLSeriesStat — bir serinin tabanı.
type MLSeriesStat struct {
	N        int
	Med, MAD float64
}

// MLFreshMatch — Prefix ile başlayıp Suffix ile biten parçaların yalnız
// Since'ten beri yazılmış örnekleri geçerlidir (MLFreshParts'ın kalıplı hali).
type MLFreshMatch struct {
	Prefix, Suffix string
	Since          time.Time
}

// MLStatsRequest — MLBaselineRequest'in önekli hali (Fresh yerine Match).
type MLStatsRequest struct {
	MLBaselineRequest
	PartPrefix string
	MinSamples int // daha az örnekli seri dönmez
	Match      []MLFreshMatch
}

// mlStatsLimit — bugün yazılan serilerin en çoğu 40.000 (ml/dependency_whole.go);
// kalanı artık görülmeyen hedeflerdir. En çok örneği olan seriler önce gelir.
const mlStatsLimit = "100000"

// mlStatsSQL — SAF. quantileExactInclusive(0.5) çift sayıda örnekte ortadaki
// ikinin ortalamasıdır: ml.medianMAD ile aynı sayı.
func mlStatsSQL(match int) string {
	return `
		SELECT service, part, toUInt32(length(xs)) AS n,
		       arrayReduce('quantileExactInclusive(0.5)', xs) AS med,
		       arrayReduce('quantileExactInclusive(0.5)', arrayMap(x -> abs(x - med), xs)) AS mad
		FROM (
			SELECT service, part, groupArray(count * ? / bucket_sec) AS xs
			FROM ml_series
			WHERE signal = ? AND startsWith(part, ?)
			  AND toDate(bucket, ?) IN (?)
			  AND toHour(bucket, ?) BETWEEN ? AND ?
			  AND bucket >= ?` + strings.Repeat(`
			  AND (NOT (startsWith(part, ?) AND endsWith(part, ?)) OR bucket >= ?)`, match) + `
			GROUP BY service, part
			HAVING length(xs) >= ?
		)
		ORDER BY n DESC, service, part
		LIMIT ` + mlStatsLimit + `
		SETTINGS max_execution_time = 10`
}

// MLStats — tek okuma; anahtar MLSeriesKey(service, part). FINAL yok (MLBaseline gibi).
func (s *Store) MLStats(ctx context.Context, req MLStatsRequest) (map[string]MLSeriesStat, error) {
	out := map[string]MLSeriesStat{}
	if len(req.Dates) == 0 {
		return out, nil
	}
	tz := req.TZ
	if tz == "" {
		tz = "UTC"
	}
	args := []any{float64(req.TargetSec), req.Signal, req.PartPrefix, tz, req.Dates, tz, req.HourFrom, req.HourTo,
		time.Now().Add(-35 * 24 * time.Hour).UTC()} // bucket DateTime: DateTime64 bind YOK
	for _, m := range req.Match {
		args = append(args, m.Prefix, m.Suffix, m.Since.UTC())
	}
	rows, err := s.conn.Query(ctx, mlStatsSQL(len(req.Match)), append(args, max(req.MinSamples, 1))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var svc, part string
		var n uint32
		var st MLSeriesStat
		if err := rows.Scan(&svc, &part, &n, &st.Med, &st.MAD); err != nil {
			return nil, err
		}
		st.N = int(n)
		out[MLSeriesKey(svc, part)] = st
	}
	return out, rows.Err()
}

package chstore

// endpoints_top_keys.go — /endpoints listesinin iki adımlı MV okuması.
//
// GetEndpointsMV her (servis, rota, zaman dilimi) için dört yüzdelik durumu,
// altı mini grafik ve iki örnek trace hesaplayıp SONRA ilk N satırı seçiyordu:
// binlerce rotanın ayrıntısı, gösterilen 100 satır için. Sıra tdigest'siz
// bulunabiliyorsa (çağrı, hata, ortalama, ad) önce o ucuz okuma koşar, ağır
// okuma yalnız çıkan servis ve rotalara iner.
//
// Sonuç aynıdır: süzgeç servis × rota çarpımıdır, ilk N'i hep kapsar; ağır
// okuma kendi ORDER BY + LIMIT'ini korur ve son sırayı o verir. İki okuma aynı
// değeri aynı biçimde hesaplamak ZORUNDADIR: eşitliği aynı kural (servis, rota)
// bozar, ağırlıklı sayımda yuvarlama da aynı düzeyde yapılır (perBucket).

import (
	"context"
	"time"
)

// endpointsTopKeysMaxLimit — bunun üstünde süzgeç listesi uzar, kazanç azalır.
const endpointsTopKeysMaxLimit = 500

// endpointsRankCheap — SAF: sıralama yalnız sayaç ve süre toplamından çıkar mı.
// Yüzdelik sıralamaları (p50 / p95 / p99, impact) ayrıntının kendisini ister.
func endpointsRankCheap(sort string) bool {
	switch sort {
	case "p50Ms", "p95Ms", "p99Ms", "impact":
		return false
	}
	return true // endpointsOrderBy'da bilinmeyen ad → calls
}

// endpointsTwoStep — SAF: iki adımlı okuma bu sorguda kazandırır mı. Servise ya
// da anahtara inmiş okuma zaten dar.
func endpointsTwoStep(q EndpointsQuery) bool {
	return q.Limit > 0 && q.Limit <= endpointsTopKeysMaxLimit &&
		q.Service == "" && len(q.OnlyServices) == 0 && len(q.OnlyPaths) == 0 &&
		endpointsRankCheap(q.Sort)
}

// endpointsTopKeysSQL — SAF: sıralama okuması. where, GetEndpointsMV'nin
// koşulunun aynısıdır; takma adlar endpointsOrderBy'ın beklediği adlar.
//
// perBucket: örnekleme ağırlığı açıkken weighSQL her sayımı round() ile sarar.
// Ayrıntı okuması dilim dilim yuvarlayıp toplar; burada pencere tek seferde
// yuvarlansaydı sınırdaki iki rota yer değiştirebilir, doğru satır elenirdi.
// O yüzden ağırlıklıyken aynı iki düzey kurulur (bağlar: from.Unix(), bucketSec
// SELECT listesinde). Ağırlıksız sayımlar tamsayıdır, tek düzey yeter.
func endpointsTopKeysSQL(pathProj, source, where, orderBy string, perBucket bool) string {
	if !perBucket {
		return `
		SELECT service_name,
		       ` + pathProj + `                                 AS path,
		       countMerge(calls_state)                          AS calls,
		       countIfMerge(error_state)                        AS errors,
		       errors * 100.0 / nullIf(calls, 0)                AS error_rate,
		       sumMerge(duration_sum_state) / nullIf(calls, 0) / 1e6 AS avg_ms
		FROM ` + source + `
		WHERE ` + where + `
		GROUP BY service_name, path
		` + orderBy + `
		LIMIT ?
		SETTINGS max_execution_time = 15`
	}
	return `
		WITH per_bucket AS (
		  SELECT service_name,
		         ` + pathProj + `                                 AS path,
		         intDiv(toUnixTimestamp(time_bucket) - ?, ?)      AS b,
		         countMerge(calls_state)                          AS bv,
		         countIfMerge(error_state)                        AS bv_err,
		         sumMerge(duration_sum_state)                     AS bv_sum_dur
		  FROM ` + source + `
		  WHERE ` + where + `
		  GROUP BY service_name, path, b
		)
		SELECT service_name,
		       path,
		       sum(bv)                                          AS calls,
		       sum(bv_err)                                      AS errors,
		       sum(bv_err) * 100.0 / nullIf(sum(bv), 0)         AS error_rate,
		       sum(bv_sum_dur) / nullIf(sum(bv), 0) / 1e6       AS avg_ms
		FROM per_bucket
		GROUP BY service_name, path
		` + orderBy + `
		LIMIT ?
		SETTINGS max_execution_time = 15`
}

// endpointsRankArgs — SAF: ayrıntı okumasının bağlarından sıralamanınkiler.
// args = [şekil regex'leri], from.Unix(), bucketSec, WHERE bağları… Dilim
// bağları yalnız iki düzeyli (perBucket) sıralamada vardır.
func endpointsRankArgs(args []any, bySig, perBucket bool, limit int) []any {
	at := 0
	if bySig {
		at = len(opSigArgs())
	}
	out := append(make([]any, 0, len(args)+1), args[:at]...)
	if perBucket {
		out = append(out, args[at:at+2]...)
	}
	return append(append(out, args[at+2:]...), limit)
}

// endpointsTopKeys — ilk N satırın servisleri ve rotaları. where / args ayrıntı
// okumasınınkiler. full: satır sayısı N'den az, süzgeç hiçbir şeyi elemez.
func (s *Store) endpointsTopKeys(ctx context.Context, q EndpointsQuery, sourceMV string, from time.Time, pathProj, where string, args []any) (services, paths []string, full bool, err error) {
	weighted := weightedCoverage(CurrentIngestSampling().Mode, WeightedSinceMarkers(), from, sourceMV).on()
	sql := s.weighSQL(endpointsTopKeysSQL(pathProj, s.spanmetricsSourceFor(sourceMV), where,
		endpointsOrderBy(q.Sort, q.Dir), weighted)+s.heavyScanSpill(), from, sourceMV)
	rows, err := s.conn.Query(ctx, sql, endpointsRankArgs(args, q.BySignature, weighted, q.Limit)...)
	if err != nil {
		return nil, nil, false, err
	}
	defer rows.Close()
	seenS, seenP := map[string]struct{}{}, map[string]struct{}{}
	n := 0
	for rows.Next() {
		var svc, path string
		var calls, errs uint64
		var rate, avg *float64
		if err := rows.Scan(&svc, &path, &calls, &errs, &rate, &avg); err != nil {
			return nil, nil, false, err
		}
		n++
		if _, ok := seenS[svc]; !ok {
			seenS[svc] = struct{}{}
			services = append(services, svc)
		}
		if _, ok := seenP[path]; !ok {
			seenP[path] = struct{}{}
			paths = append(paths, path)
		}
	}
	return services, paths, n < q.Limit, rows.Err()
}

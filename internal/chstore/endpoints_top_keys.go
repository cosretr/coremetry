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
// okuma kendi ORDER BY + LIMIT'ini korur ve son sırayı o verir.

import (
	"context"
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
func endpointsTopKeysSQL(pathProj, source, where, orderBy string) string {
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

// endpointsTopKeys — ilk N satırın servisleri ve rotaları. full: satır sayısı
// N'den az, yani süzgeç hiçbir şeyi elemez.
func (s *Store) endpointsTopKeys(ctx context.Context, sql string, args []any, limit int) (services, paths []string, full bool, err error) {
	rows, err := s.conn.Query(ctx, sql, args...)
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
	return services, paths, n < limit, rows.Err()
}

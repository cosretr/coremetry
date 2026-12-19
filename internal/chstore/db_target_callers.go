package chstore

// db_target_callers.go — CoSRE canlı soru turu (2026-12-19): "Oracle'ı
// hangi servisler çağırıyor, hangisi en yavaş?" sorusu 5 model turu ve
// ~98 sn sürdü (get_db_health çağıranları taşımıyor; model topolojinin 200
// kenarını okuyup elle süzdü). Bu okuma soruyu TEK sınırlı MV okumasıyla
// cevaplar: bir DB hedefinin (sistem / instance / DB adı) çağıran servisleri,
// her çağıranın O KENARDAKİ çağrı, hata, avg ve p50/p95/p99 gecikmesiyle.
//
// KAYNAK db_caller_summary_5m (Databases çekmecesinin çağıran kırılımı ile
// aynı MV ve aynı kimlik zinciri), topology_edges_5m DEĞİL: topoloji DB
// düğümünü instance düzeyinde tutar (db:<sistem>@<instance>) ve DB ADINI
// ("COREBANK") taşımaz; bu MV taşır ve p50/p95 de verir. ORDER BY
// (db_system, instance, db_name, service_name, …) olduğundan `db_system IN`
// önek budaması geçerli.

import (
	"context"
	"fmt"
	"time"
)

// DBTargetField — hedefin eşlendiği kimlik sütunu.
type DBTargetField string

const (
	DBTargetSystem   DBTargetField = "system"
	DBTargetInstance DBTargetField = "instance"
	DBTargetName     DBTargetField = "db_name"
)

// dbTargetCallersLimit — okuma tavanı (çağıran servis sayısı). Tek DB'yi
// 200'den fazla servis çağırıyorsa Capped=true ilan edilir.
const dbTargetCallersLimit = 200

// DBTargetCaller — bir çağıran servisin hedef DB kenarı.
type DBTargetCaller struct {
	Service string
	Calls   uint64
	Errors  uint64
	AvgMs   float64
	P50Ms   float64
	P95Ms   float64
	P99Ms   float64
}

// dbTargetColumn — SAF: alan → SQL sütunu (yalnız sabit üç ad; değer bind).
func dbTargetColumn(f DBTargetField) (string, bool) {
	switch f {
	case DBTargetSystem:
		return "db_system", true
	case DBTargetInstance:
		return "instance", true
	case DBTargetName:
		return "db_name", true
	}
	return "", false
}

// dbTargetCallersSQL — SAF (golden testli). Arg sırası: bucketStart, to,
// systems (dizi), value.
func dbTargetCallersSQL(col string) string {
	return `
		SELECT service_name,
		       countMerge(span_count_state)   AS calls,
		       countIfMerge(error_count_state) AS errs,
		       sumMerge(duration_sum_state) / 1e6
		         / nullIf(countMerge(span_count_state), 0) AS avg_ms,
		       arrayElement(quantilesTDigestMerge(0.5, 0.95, 0.99)(duration_q_state), 1) / 1e6 AS p50_ms,
		       arrayElement(quantilesTDigestMerge(0.5, 0.95, 0.99)(duration_q_state), 2) / 1e6 AS p95_ms,
		       arrayElement(quantilesTDigestMerge(0.5, 0.95, 0.99)(duration_q_state), 3) / 1e6 AS p99_ms
		FROM db_caller_summary_5m
		WHERE time_bucket >= ? AND time_bucket < ?
		  AND db_system IN ? AND ` + col + ` = ?
		  AND service_name != ''
		GROUP BY service_name
		ORDER BY calls DESC, service_name ASC
		LIMIT ` + itoa(dbTargetCallersLimit+1) + `
		SETTINGS max_execution_time = 8`
}

// DBTargetCallers — hedef DB'nin çağıranları. systems: hedefe eşleşen
// satırların sistemleri (önek budaması; boşsa okuma yapılmaz). capped: tavan
// aşıldı, liste en yoğun dbTargetCallersLimit servisle sınırlı.
func (s *Store) DBTargetCallers(ctx context.Context, from, to time.Time, field DBTargetField, value string, systems []string) ([]DBTargetCaller, bool, error) {
	col, ok := dbTargetColumn(field)
	if !ok {
		return nil, false, fmt.Errorf("db target callers: unknown field %q", field)
	}
	if value == "" || len(systems) == 0 {
		return nil, false, nil
	}
	bucketStart := from.Truncate(5 * time.Minute)
	q := s.weighSQL(dbTargetCallersSQL(col), bucketStart, "db_caller_summary_5m")
	rows, err := s.telemetryReadConn().Query(ctx, q, bucketStart, to, systems, value)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []DBTargetCaller{}
	for rows.Next() {
		var c DBTargetCaller
		var avg, p50, p95, p99 *float64
		if err := rows.Scan(&c.Service, &c.Calls, &c.Errors, &avg, &p50, &p95, &p99); err != nil {
			return nil, false, err
		}
		c.AvgMs, c.P50Ms, c.P95Ms, c.P99Ms = derefFinite(avg), derefFinite(p50), derefFinite(p95), derefFinite(p99)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	capped := len(out) > dbTargetCallersLimit
	if capped {
		out = out[:dbTargetCallersLimit]
	}
	return out, capped, nil
}

// derefFinite — SAF: nullable ölçü → sayı (nil / NaN / Inf → 0).
func derefFinite(p *float64) float64 {
	if p == nil {
		return 0
	}
	return finiteOrZero(*p)
}

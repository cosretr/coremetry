package chstore

// trend_seconds.go — kısa pencerede (≤ 10 dk) 1 saniyelik çağrı ve hata serisi
// (operatör, 2026-12-28: "Saniyelik yapsak çok mu yük gelir ... Dynatrace
// nasıl yapıyor" → ölçüldü → "Aç"). Üç yüzey: /database, /endpoint ve servis
// sayfasının trace kaynaklı istek grafiği.
//
// YENİ TABLO YOK: yalnız ekrandaki tek öğenin ham span'leri okunur. Birincil
// anahtar (service_name, time) olduğu için endpoint ve servis kendi
// granüllerini okur; veritabanının çağıranları önce db_caller_summary_5m'den
// (ucuz) alınıp anahtar ön eki yapılır. Ölçüm (CH 26.2, 24M span / 10 dk,
// 4 iş parçacığı): endpoint 20-45 ms, veritabanı 200-490 ms.
//
// SÜRELER 1 SANİYELİK DEĞİL: saniyede birkaç on çağrıda p99 o saniyenin en
// yavaş çağrısıdır; süre grafikleri 10 sn kovada kalır.
//
// Sınırlar (sert): zamanla sınırlı WHERE, LIMIT, satır tavanı ve süre tavanı.
// Seyrek ya da ağır öğede seri boş döner, nedeni Reason'da; sayfa 10 sn
// kovasını çizmeye devam eder.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

const (
	secondTrendMaxWindow = 10 * time.Minute
	secondTrendSafeAge   = 24 * time.Hour
	// secondTrendMinPerSec — ortalama bu hızın altında saniye kovası 0 / 1 /
	// 2 çağrı çizer: trafik değil örnekleme gürültüsü (trend_density.go'nun
	// 10 sn kuralıyla aynı hız: 50 çağrı / 10 sn).
	secondTrendMinPerSec = 5
	secondTrendMaxRows   = 20_000_000
	secondTrendMaxSec    = 3
	secondTrendCallers   = 200
	secondTrendLimit     = 700 // 10 dk = 600 kova + kenar payı
)

// Serinin boş kalma nedeni (yanıtta; arayüz göstermez, teşhis için).
const (
	SecondTrendWindow = "window" // pencere uzun ya da eski
	SecondTrendSparse = "sparse" // saniyede 5 çağrının altı
	SecondTrendHeavy  = "heavy"  // satır / süre / çağıran tavanı
)

// SecondTrendQuery — tek öğe. Kind: "service" | "endpoint" | "db".
type SecondTrendQuery struct {
	Kind string
	// service / endpoint
	Service   string
	Env       string
	EntryOnly bool   // service: yalnız giriş span'leri (server + consumer)
	Path      string // endpoint: http_route; RPC'de span adı
	RPC       bool
	Method    string
	// db
	System, Instance, DBName string

	From, To time.Time
}

// SecondTrendPoint — bir saniye. Çağrısız saniye yükte yoktur.
type SecondTrendPoint struct {
	Sec    int64  `json:"s"`
	Calls  uint64 `json:"c"`
	Errors uint64 `json:"e"`
}

// SecondTrend — [FromSec, ToSec) penceresinin serisi. Points boşsa Reason dolu.
type SecondTrend struct {
	FromSec      int64              `json:"fromSec"`
	ToSec        int64              `json:"toSec"`
	SettledToSec int64              `json:"settledToSec"`
	Points       []SecondTrendPoint `json:"points"`
	Reason       string             `json:"reason,omitempty"`
}

// SecondTrendEligible — SAF: pencere 1 sn'ye uygun mu (≤ 10 dk, başı son 24 sa).
func SecondTrendEligible(from, to, now time.Time) bool {
	w := to.Sub(from)
	return w > 0 && w <= secondTrendMaxWindow && now.Sub(from) <= secondTrendSafeAge
}

// secondTrendTooSparse — SAF: ortalama hız eşiğin altında mı.
func secondTrendTooSparse(calls uint64, from, to time.Time) bool {
	return float64(calls) < secondTrendMinPerSec*to.Sub(from).Seconds()
}

// secondTrendSQL — SAF. Bind sırası: servis(ler), from, to, sonra cond.
func secondTrendSQL(svcMany bool, cond string) string {
	svc := "service_name = ?"
	if svcMany {
		svc = "service_name IN ?"
	}
	return fmt.Sprintf(`
		SELECT toInt64(toUnixTimestamp(time)) AS sec,
		       count() AS calls,
		       countIf(status_code = 'error') AS errors
		FROM spans
		PREWHERE %s
		WHERE time >= ? AND time < ?%s
		GROUP BY sec ORDER BY sec ASC
		LIMIT %d
		SETTINGS max_execution_time = %d, max_rows_to_read = %d, read_overflow_mode = 'throw'`,
		svc, cond, secondTrendLimit, secondTrendMaxSec, secondTrendMaxRows)
}

// secondTrendCond — SAF: servis ve endpoint'in ek koşulu. Endpoint kimliği
// GetEndpointsMV ile aynı (http_route + giriş türü; RPC'de span adı).
func secondTrendCond(q SecondTrendQuery) (string, []any) {
	var sb strings.Builder
	var args []any
	switch {
	case q.Kind == "endpoint" && q.RPC:
		sb.WriteString(" AND kind IN ('server', 'consumer') AND http_route = '' AND name = ?")
		args = append(args, q.Path)
	case q.Kind == "endpoint":
		sb.WriteString(" AND kind NOT IN ('client', 'producer') AND http_route = ?")
		args = append(args, q.Path)
	case q.EntryOnly:
		sb.WriteString(" AND kind IN ('server', 'consumer')")
	}
	if q.Method != "" {
		sb.WriteString(" AND http_method = ?")
		args = append(args, q.Method)
	}
	if q.Env != "" {
		sb.WriteString(" AND deploy_env = ?")
		args = append(args, q.Env)
	}
	return sb.String(), args
}

// secondTrendIsHeavy — sınırı aşan okuma mı (satır 158 / 307, süre 159, bizim
// zaman aşımımız)? Öyleyse hata değil, "ağır" cevabı.
func secondTrendIsHeavy(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ex *clickhouse.Exception
	return errors.As(err, &ex) && (ex.Code == 158 || ex.Code == 159 || ex.Code == 307)
}

// secondTrendDBCallers — veritabanını çağıran servisler (5 dk özet, ucuz).
func (s *Store) secondTrendDBCallers(ctx context.Context, q SecondTrendQuery) ([]string, error) {
	nameSQL, nameArgs := dbDetailNameFilter("db_name", q.DBName)
	args := append([]any{q.System, q.Instance}, nameArgs...)
	args = append(args, q.From.Truncate(5*time.Minute), q.To)
	rows, err := s.telemetryReadConn().Query(ctx, `
		SELECT DISTINCT service_name FROM db_caller_summary_5m
		WHERE db_system = ? AND instance = ?`+nameSQL+`
		  AND time_bucket >= ? AND time_bucket < ?
		LIMIT `+fmt.Sprint(secondTrendCallers+1)+`
		SETTINGS max_execution_time = `+fmt.Sprint(secondTrendMaxSec), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var sv string
		if err := rows.Scan(&sv); err != nil {
			return nil, err
		}
		out = append(out, sv)
	}
	return out, rows.Err()
}

// GetSecondTrend — tek öğenin saniyelik çağrı ve hata sayısı.
func (s *Store) GetSecondTrend(ctx context.Context, q SecondTrendQuery) (*SecondTrend, error) {
	now := time.Now()
	from, to := q.From.Truncate(time.Second), q.To.Truncate(time.Second)
	out := &SecondTrend{FromSec: from.Unix(), ToSec: to.Unix(),
		SettledToSec: ChartSettledSec(from, to, now), Points: []SecondTrendPoint{}}
	if !SecondTrendEligible(from, to, now) {
		out.Reason = SecondTrendWindow
		return out, nil
	}
	ctx, cancel := context.WithTimeout(ctx, (secondTrendMaxSec+1)*time.Second)
	defer cancel()

	cond, condArgs := secondTrendCond(q)
	var svc any = q.Service
	if q.Kind == "db" {
		if q.Instance == "" {
			q.Instance = "unknown" // GetDatabaseDetail ile aynı eşleme
		}
		callers, err := s.secondTrendDBCallers(ctx, q)
		if err != nil {
			return nil, err
		}
		if len(callers) > secondTrendCallers {
			out.Reason = SecondTrendHeavy
			return out, nil
		}
		if len(callers) == 0 {
			out.Reason = SecondTrendSparse
			return out, nil
		}
		nameSQL, nameArgs := dbDetailNameFilter(dbNameExpr, q.DBName)
		svc = callers
		cond = " AND db_system = ? AND " + dbInstanceExpr + " = ?" + nameSQL
		condArgs = append([]any{q.System, q.Instance}, nameArgs...)
	}
	args := append([]any{svc, from, to}, condArgs...)
	rows, err := s.telemetryReadConn().Query(ctx, s.weighRawSQL(secondTrendSQL(q.Kind == "db", cond)), args...)
	if err == nil {
		defer rows.Close()
		var total uint64
		for rows.Next() {
			var p SecondTrendPoint
			if err = rows.Scan(&p.Sec, &p.Calls, &p.Errors); err != nil {
				return nil, err
			}
			total += p.Calls
			out.Points = append(out.Points, p)
		}
		if err = rows.Err(); err == nil {
			if secondTrendTooSparse(total, from, to) {
				out.Points, out.Reason = []SecondTrendPoint{}, SecondTrendSparse
			}
			return out, nil
		}
	}
	if secondTrendIsHeavy(err) {
		out.Points, out.Reason = []SecondTrendPoint{}, SecondTrendHeavy
		return out, nil
	}
	return nil, fmt.Errorf("saniyelik trend (%s): %w", q.Kind, err)
}

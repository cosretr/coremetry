package chstore

// service_health_report.go — v0.10.2454 (operatör 2026-11-22: "X servisi
// nasıl" cevabı metrik, trace hatası, hatalı operasyonlar, teknik hatalar,
// exception ve messaging bölümlerini kaynağıyla taşımalı). mcptools
// get_service_health raporunun iki CH okuması; geri kalan bölümler mevcut
// okuyuculardan (ListExceptionGroups, MessagingFlow, DownstreamEdges,
// BaselineDeploys, service_summary_5m). SAF telemetri, telemetryReadConn.
//
// Sınırlar (prod ~27k span/s, ~2,3 milyar/gün; upstream tüm HATALARI + %5'i
// saklar → hatalı span'ler tam):
//   - ServiceErrorProfile: ham spans, YALNIZ hatalı span'ler —
//     PREWHERE service_name (ORDER BY öneki) + status_code = 'error'
//     [+ deploy_env], pencere ≤ 1 sa (sona yaslanır, cevapta beyan),
//     GROUPING SETS (operasyon × sınıf, toplam), LIMIT, max_execution_time 8,
//     max_rows_to_read 50M + read_overflow_mode='break' (kesilen okuma kısmi).
//   - ServiceOpTotals: operation_summary_5m (MV), ad listesi LİTERAL (alt
//     sorgu yok → GLOBAL IN gerekmez), LIMIT, max_execution_time 5.

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const (
	// HealthErrProfileMax — hata profili ham okumasının pencere tavanı.
	HealthErrProfileMax = time.Hour
	// HealthErrProfileGroups — (operasyon × sınıf) grup tavanı (+1 toplam satırı).
	HealthErrProfileGroups = 200
	// healthErrMessageRows — sınıf başına mesaj satırları (sınıflardan sonra gelir).
	healthErrMessageRows = 200
	healthErrMessagesMax = 5
	healthOpTotalsMax    = 50
)

// ErrorProfileRow — bir (operasyon × hata sınıfı) grubu.
type ErrorProfileRow struct {
	Operation  string
	ErrorType  string // error.type özniteliği
	HTTPStatus uint16 // 0 = yok
	GRPCCode   string // rpc.grpc.status_code
	DBSystem   string
	Errors     uint64
	Traces     uint64
	Sample     string // örnek trace id
	Message    string // ilk dolu status_msg (≤120)
	// Messages — sınıfın mesajları, sayılarıyla, çoktan aza (rakam dizileri "#").
	// Tek örnek mesaj sınıfın tamamının nedeni sanılıyordu.
	Messages []ErrorMessageCount
}

// ErrorMessageCount — bir hata mesajı ve kaç hatalı span'de geçtiği.
type ErrorMessageCount struct {
	Message string
	Count   uint64
}

// ErrorProfile — servisin pencere içi hatalı span profili.
type ErrorProfile struct {
	From, To    time.Time
	Clamped     bool // pencere HealthErrProfileMax'a kırpıldı
	TotalErrors uint64
	ErrorTraces uint64 // ayrık hatalı trace (uniq, ±%2)
	Rows        []ErrorProfileRow
	Truncated   bool // grup tavanı doldu
	// Weighted — v0.10.2457: error counts are Σ sample_weight (mode on +
	// column); ErrorTraces stays distinct stored traces.
	Weighted bool
}

// ServiceErrorProfileSQL — SAF. Bind: service, [env], from, to, limit.
func ServiceErrorProfileSQL(env bool) string { return ServiceErrorProfileSQLW(env, false) }

// ServiceErrorProfileSQLW — SAF (v0.10.2457). w: count() → Σ sample_weight
// (inner projection carries the column); uniq(trace_id) stays stored.
// w=false is the pre-v0.10.2457 text byte for byte.
func ServiceErrorProfileSQLW(env, w bool) string { return serviceErrorProfileSQL(env, false, w) }

// ServiceOperationErrorProfileSQLW — SAF (QA 2026-12-19): aynı sınırlı okuma,
// tek operasyona daraltılmış (PREWHERE … AND name = ?). Bind: service, [env],
// operation, from, to, limit.
func ServiceOperationErrorProfileSQLW(env, w bool) string {
	return serviceErrorProfileSQL(env, true, w)
}

func serviceErrorProfileSQL(env, op, w bool) string {
	envCond := ""
	if env {
		envCond = " AND deploy_env = ?"
	}
	if op {
		envCond += " AND name = ?"
	}
	return weighRawSQLWith(w, `SELECT grouping(name) AS is_total, grouping(msg_key) AS is_class, msg_key, name, err_type, http_status, grpc_code, db_system,
       count() AS errors, uniq(trace_id) AS traces, any(trace_id) AS sample,
       substring(anyIf(status_msg, status_msg != ''), 1, 120) AS msg
FROM (
  SELECT name, attr_values[indexOf(attr_keys, 'error.type')] AS err_type, http_status,
         attr_values[indexOf(attr_keys, 'rpc.grpc.status_code')] AS grpc_code, db_system, trace_id, status_msg,
         replaceRegexpAll(substring(status_msg, 1, 120), '[0-9]+', '#') AS msg_key`+rawWeightProj(w)+`
  FROM spans
  PREWHERE service_name = ? AND status_code = 'error'`+envCond+`
  WHERE time >= ? AND time < ?
)
GROUP BY GROUPING SETS ((name, err_type, http_status, grpc_code, db_system, msg_key), (name, err_type, http_status, grpc_code, db_system), ())
ORDER BY is_total DESC, is_class DESC, errors DESC
LIMIT ?
SETTINGS max_execution_time = 8, max_rows_to_read = `+fmt.Sprint(LookupScopedRowsMax)+`, read_overflow_mode = 'break'`)
}

// ServiceErrorProfileArgs — SAF: bind sırası ServiceErrorProfileSQL ile aynı.
func ServiceErrorProfileArgs(service, env string, from, to time.Time) []any {
	args := []any{service}
	if env != "" {
		args = append(args, env)
	}
	// +1 toplam satırı, +1 kesilme sezimi.
	return append(args, from, to, HealthErrProfileGroups+2+healthErrMessageRows)
}

// ServiceOperationErrorProfileArgs — SAF: bind sırası ServiceOperationErrorProfileSQLW ile aynı.
func ServiceOperationErrorProfileArgs(service, operation, env string, from, to time.Time) []any {
	args := []any{service}
	if env != "" {
		args = append(args, env)
	}
	return append(args, operation, from, to, HealthErrProfileGroups+2+healthErrMessageRows)
}

// ServiceErrorProfile — servisin hatalı span'lerinin operasyon × sınıf
// dağılımı + toplam hata / ayrık hatalı trace.
func (s *Store) ServiceErrorProfile(ctx context.Context, service, env string, from, to time.Time) (ErrorProfile, error) {
	return s.serviceErrorProfile(ctx, service, "", env, from, to)
}

// ServiceOperationErrorProfile — QA 2026-12-19: ServiceErrorProfile'ın tek
// operasyona daraltılmış hâli (aynı pencere tavanı HealthErrProfileMax, aynı
// satır / süre sınırları). Grup tavanı operasyonun kendi sınıflarına kalır.
func (s *Store) ServiceOperationErrorProfile(ctx context.Context, service, operation, env string, from, to time.Time) (ErrorProfile, error) {
	if strings.TrimSpace(operation) == "" {
		return ErrorProfile{}, fmt.Errorf("operation required")
	}
	return s.serviceErrorProfile(ctx, service, operation, env, from, to)
}

func (s *Store) serviceErrorProfile(ctx context.Context, service, operation, env string, from, to time.Time) (ErrorProfile, error) {
	var p ErrorProfile
	service, env = strings.TrimSpace(service), strings.TrimSpace(env)
	if service == "" {
		return p, fmt.Errorf("service required")
	}
	p.From, p.To, p.Clamped = ClampLookupWindow(from, to, HealthErrProfileMax)
	p.Weighted = s.rawSpansWeighted()
	q, args := ServiceErrorProfileSQLW(env != "", p.Weighted), ServiceErrorProfileArgs(service, env, p.From, p.To)
	if operation != "" {
		q, args = ServiceOperationErrorProfileSQLW(env != "", p.Weighted), ServiceOperationErrorProfileArgs(service, operation, env, p.From, p.To)
	}
	rows, err := s.telemetryReadConn().Query(ctx, q, args...)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var isTotal, isClass uint64
		var msg string
		var r ErrorProfileRow
		if err := rows.Scan(&isTotal, &isClass, &msg, &r.Operation, &r.ErrorType, &r.HTTPStatus, &r.GRPCCode, &r.DBSystem,
			&r.Errors, &r.Traces, &r.Sample, &r.Message); err != nil {
			return p, err
		}
		if isTotal == 1 {
			p.TotalErrors, p.ErrorTraces = r.Errors, r.Traces
			continue
		}
		if isClass == 0 {
			p.addMessage(r, msg)
			continue
		}
		p.Rows = append(p.Rows, r)
	}
	if len(p.Rows) > HealthErrProfileGroups {
		p.Rows, p.Truncated = p.Rows[:HealthErrProfileGroups], true
	}
	return p, rows.Err()
}

// addMessage — SAF: mesaj satırı kendi sınıfına eklenir (sınıf satırları önce gelir).
func (p *ErrorProfile) addMessage(m ErrorProfileRow, msg string) {
	if msg == "" {
		return
	}
	for i := range p.Rows {
		r := &p.Rows[i]
		if r.Operation == m.Operation && r.ErrorType == m.ErrorType && r.HTTPStatus == m.HTTPStatus && r.GRPCCode == m.GRPCCode && r.DBSystem == m.DBSystem {
			if len(r.Messages) < healthErrMessagesMax {
				r.Messages = append(r.Messages, ErrorMessageCount{Message: msg, Count: m.Errors})
			}
			return
		}
	}
}

// OpTotal — operasyonun pencere içi saklanan span / hata sayısı (MV).
type OpTotal struct {
	Calls  uint64
	Errors uint64
	// Weighted — v0.10.2457: sampling-weighted states (mode on + marker).
	Weighted bool
}

// ServiceOpTotalsSQL — SAF. Bind: service, names, from, to, limit.
const ServiceOpTotalsSQL = `SELECT name, countMerge(span_count_state) AS calls, countIfMerge(error_count_state) AS errs
FROM operation_summary_5m
WHERE service_name = ? AND name IN ? AND time_bucket >= ? AND time_bucket < ?
GROUP BY name
LIMIT ?
SETTINGS max_execution_time = 5`

// ServiceOpTotals — verilen operasyonların toplamları (operation_summary_5m;
// ortam boyutu YOK — çağıran env'li soruda bunu beyan eder).
func (s *Store) ServiceOpTotals(ctx context.Context, service string, names []string, from, to time.Time) (map[string]OpTotal, error) {
	out := map[string]OpTotal{}
	if strings.TrimSpace(service) == "" || len(names) == 0 {
		return out, nil
	}
	if len(names) > healthOpTotalsMax {
		names = names[:healthOpTotalsMax]
	}
	from = from.Truncate(5 * time.Minute)
	// v0.10.2457 — sampling weight: mode ≠ on → identical SQL.
	wsql := s.weighSQL(ServiceOpTotalsSQL, from, "operation_summary_5m")
	weighted := wsql != ServiceOpTotalsSQL
	rows, err := s.telemetryReadConn().Query(ctx, wsql, service, names, from, to, healthOpTotalsMax)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		var t OpTotal
		if err := rows.Scan(&n, &t.Calls, &t.Errors); err != nil {
			return nil, err
		}
		t.Weighted = weighted
		out[n] = t
	}
	return out, rows.Err()
}

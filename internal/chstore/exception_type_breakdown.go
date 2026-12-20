package chstore

// exception_type_breakdown.go — top_errors exception=<ad> (döngü-önce
// sohbeti, tek exception grubunun detayı): bir (servis, exception tipi)
// grubunun PENCEREDEKİ operasyon × pod dağılımı ve hücre başına son örnek
// trace kimliği.
//
// Neden yeni okuma: exception hattının pre-aggregate'i yok; grup sayımı
// (GetExceptions) ve pod dağılımı (GetExceptionGroupPods) da ham spans
// üzerinde, aynı eşleşme yüklemiyle (exFragments → MATERIALIZED ex_* kolonları)
// koşar. GetExceptionGroupPods parmak izine göre ve grubun BÜTÜN ömrünü (en
// yeni 3000 satır + mesaj + stack) tarar; burada pencere çağıranın, grup
// tipin (breakdown=exceptions'ın type-service gruplaması) ve okunan kolonlar
// hafif (name, k8s_pod, trace_id, time). Sınırlar: servis + zaman sınırlı
// WHERE, GROUP BY sonrası LIMIT, max_execution_time.

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// ExceptionTypeCell — (operasyon, pod) hücresi.
type ExceptionTypeCell struct {
	Operation     string
	Pod           string // "" = span pod bağlamı taşımıyor
	Count         uint64
	LastSeen      int64 // ns
	SampleTraceID string
}

// ExceptionTypeBreakdownLimit — dönen en çok hücre (sayıya göre azalan).
const ExceptionTypeBreakdownLimit = 200

// exceptionTypeBreakdownSQL — SAF; tablo testli. Bind sırası: service, from,
// to, type. withPod=false → k8s_pod kolonu olmayan şema (boş dizgi sabiti).
func exceptionTypeBreakdownSQL(f exFrag, withPod bool) string {
	pod := "k8s_pod"
	if !withPod {
		pod = "''"
	}
	return `SELECT name, ` + pod + ` AS pod,
		       count() AS cnt,
		       toUnixTimestamp64Nano(max(time)) AS last_seen,
		       argMax(trace_id, time) AS sample_trace
		FROM spans
		WHERE service_name = ?
		  AND time >= ? AND time <= ?
		  AND ` + f.Match + `
		  AND ` + f.Type + ` = ?
		GROUP BY name, pod
		ORDER BY cnt DESC
		LIMIT ` + strconv.Itoa(ExceptionTypeBreakdownLimit) + `
		SETTINGS max_execution_time = 10`
}

// ExceptionTypeBreakdown — grubun penceredeki operasyon × pod hücreleri.
func (s *Store) ExceptionTypeBreakdown(ctx context.Context, service, exType string, from, to time.Time) ([]ExceptionTypeCell, error) {
	from, to = boundWindow(from, to, time.Hour)
	frag := exFragments(s.hasExCols)
	cells, err := s.exceptionTypeBreakdown(ctx, exceptionTypeBreakdownSQL(frag, true), service, exType, from, to)
	if isUnknownIdentifier(err) { // k8s_pod yok (eski dış şema): pod'suz
		cells, err = s.exceptionTypeBreakdown(ctx, exceptionTypeBreakdownSQL(frag, false), service, exType, from, to)
	}
	if err != nil {
		return nil, fmt.Errorf("exception type breakdown: %w", err)
	}
	return cells, nil
}

func (s *Store) exceptionTypeBreakdown(ctx context.Context, q, service, exType string, from, to time.Time) ([]ExceptionTypeCell, error) {
	rows, err := s.conn.Query(ctx, q, service, from, to, exType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExceptionTypeCell
	for rows.Next() {
		var c ExceptionTypeCell
		if err := rows.Scan(&c.Operation, &c.Pod, &c.Count, &c.LastSeen, &c.SampleTraceID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

package chstore

// exception_sample_page.go — v0.10.2529 (operatör: "İsterse tüm traceleri
// görebilmeli kullanıcı; sample traces yeterli olmuyor bazen yeni gelen
// tracelerle.").
//
// Hata grubu detayındaki "Sample traces" kartı en yeni 100 örneği tek atışta
// çekip 14'ünü gösteriyor; ötesine ve sayfa açıldıktan sonra gelenlere yol
// yoktu. Bu dosya grubun oluşumlarını en yeniden geriye, keyset imleciyle
// sayfalar. Yeni tablo / MV YOK: iki kaynak da bugünkü örnek sorgusunun
// şeklini korur.
//
//   - Span grubu: GetExceptionGroupSamples'ın aday sorgusu (tek servis +
//     exception.type + grubun kendi penceresi + LIMIT exSampleBatch +
//     max_execution_time). İmleç (time, span_id) — ORDER BY time DESC,
//     span_id DESC; parmak izi yine Go'da. İstek başına aday tavanı
//     exSampleMaxScan (kartla aynı): tavana çarpan sayfa kısa döner ama
//     imleç taranan son satırdan devam eder, yeniden tarama yok.
//   - Oracle grubu (`ora:`): oracle_error_log, ORDER BY (source_id, time,
//     row_id) — imleç (time, row_id) birincil anahtarın kendisi. Sayfa
//     başına okunan zaman dilimi oracleGroupSampleLookback (24 sa, kartın
//     bugünkü penceresi); istek en çok oraclePageSlices dilim yürür.
//
// Neden ayrı fonksiyon, GetExceptionGroupSamples'a parametre değil: kartın
// sözleşmesi (zarf, Explain kanıt tazelemesi, CoSRE okuyucusu) aynen kalır;
// sayfalı okuma yalnız yeni uca bağlı.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	// ExSamplePageDefault / ExSamplePageMax — sayfa boyu (FE 50 ister; tablo
	// standardı: tek sayfa ≤100 satır).
	ExSamplePageDefault = 50
	ExSamplePageMax     = 100
	// oraclePageSlices — Oracle isteğinin en çok yürüyeceği 24 sa'lik dilim.
	oraclePageSlices = 4
)

// ExceptionSampleCursor — "bundan daha eski" konumu. Time unix ns; ID span
// grubunda span_id, Oracle grubunda row_id (ondalık). Time==0 = ilk sayfa.
// ID=="" ve Time>0 = "Time'dan kesin eski" (eşit zamanlı satır kalmadı).
type ExceptionSampleCursor struct {
	Time int64
	ID   string
}

// ExceptionSamplePage — sayfalı liste zarfı. HasMore=false yalnız grubun
// penceresi sonuna kadar okunduğunda; Next* yalnız HasMore iken dolu.
type ExceptionSamplePage struct {
	Samples    []ExceptionSample `json:"samples"`
	Scanned    int               `json:"scanned"`
	ScanCapped bool              `json:"scanCapped"`
	HasMore    bool              `json:"hasMore"`
	NextBefore int64             `json:"nextBefore,omitempty"`
	NextID     string            `json:"nextBeforeId,omitempty"`
}

// ClampExSamplePageLimit — SAF: 1..ExSamplePageMax, geçersiz → varsayılan.
func ClampExSamplePageLimit(n int) int {
	if n <= 0 || n > ExSamplePageMax {
		return ExSamplePageDefault
	}
	return n
}

// olderThan — SAF: (t, id) satırı imleçten kesin eski mi (time DESC, id DESC).
func (c ExceptionSampleCursor) olderThan(t int64, id string) bool {
	if c.Time == 0 {
		return true
	}
	if t != c.Time {
		return t < c.Time
	}
	return c.ID != "" && id < c.ID
}

// scanExceptionSamplePage — SAF çekirdek (span grubu). fetch, [from, to]
// içindeki en yeni `size` adayı time DESC, span_id DESC döner. Eşleşen ve
// (traced ise) trace id'li satırlar `limit`e kadar toplanır; aday tavanı
// maxScan. İmleç her zaman İNCELENEN son satırdır: tavanda kalınan yerden,
// dolu sayfada son verilen satırdan devam edilir.
func scanExceptionSamplePage(from, to time.Time, after ExceptionSampleCursor, limit, maxScan int, traced bool,
	fetch exSampleFetch, match func(ExceptionSample) bool) (ExceptionSamplePage, error) {
	limit = ClampExSamplePageLimit(limit)
	page := ExceptionSamplePage{Samples: make([]ExceptionSample, 0, limit)}
	cur := after
	if cur.Time != 0 && cur.Time > to.UnixNano() {
		cur = ExceptionSampleCursor{} // pencere üstündeki imleç = ilk sayfa
	}
	setNext := func(c ExceptionSampleCursor) {
		page.HasMore = true
		page.NextBefore, page.NextID = c.Time, c.ID
	}
	for {
		upper := to
		if cur.Time != 0 {
			upper = time.Unix(0, cur.Time)
			if cur.ID == "" {
				upper = upper.Add(-time.Nanosecond)
			}
		}
		if upper.Before(from) {
			return page, nil // pencere bitti
		}
		size := exSampleBatch
		if rem := maxScan - page.Scanned; size > rem {
			size = rem
		}
		if size <= 0 {
			page.ScanCapped = true
			setNext(cur)
			return page, nil
		}
		rows, err := fetch(from, upper, size)
		if err != nil {
			return page, err
		}
		advanced := false
		for _, row := range rows {
			if !cur.olderThan(row.Time, row.SpanID) {
				continue // imleçle aynı ns'deki görülmüş satır
			}
			advanced = true
			page.Scanned++
			cur = ExceptionSampleCursor{Time: row.Time, ID: row.SpanID}
			if !match(row) || (traced && strings.TrimSpace(row.TraceID) == "") {
				continue
			}
			page.Samples = append(page.Samples, row)
			if len(page.Samples) >= limit {
				setNext(cur)
				return page, nil
			}
		}
		if len(rows) < size {
			return page, nil // kısa sayfa = pencerenin sonu
		}
		if !advanced {
			// Tam sayfa aynı ns'de ve hepsi görülmüş: o ns'yi atla (sonsuz
			// döngü bekçisi; ns çözünürlüğünde gerçek bir nüfus değil).
			cur = ExceptionSampleCursor{Time: rows[len(rows)-1].Time}
		}
	}
}

// exSamplePageSQL — span grubu aday sayfası: kart sorgusunun şekli + ikincil
// sıra span_id (imlecin eşitlik bozucusu). Zaman sınırları ns tamsayı +
// fromUnixTimestamp64Nano: clickhouse-go konumsal `?`'e time.Time'ı SANİYEYE
// kırparak basar (bind.go format(tz, Seconds, …)); ns imleç orada bozulurdu.
func exSamplePageSQL(f exFrag) string {
	return `
		SELECT trace_id, span_id, toUnixTimestamp64Nano(time),
		       ` + f.Msg + ` AS message,
		       ` + f.Stack + ` AS stacktrace,
		       name, status_msg,
		       ` + exSampleVersionCols() + `
		FROM spans
		WHERE service_name = ?
		  AND time >= fromUnixTimestamp64Nano(?) AND time <= fromUnixTimestamp64Nano(?)
		  AND ` + f.Match + `
		  AND ` + f.Type + ` = ?
		ORDER BY time DESC, span_id DESC
		LIMIT ?
		SETTINGS max_execution_time = 10`
}

// GetExceptionGroupSamplePage — grubun oluşumları, en yeni önce, `after`
// imlecinden eski. traced=true trace id'siz satırları düşürür.
func (s *Store) GetExceptionGroupSamplePage(ctx context.Context, fingerprint string, after ExceptionSampleCursor, limit int, traced bool) (ExceptionSamplePage, error) {
	limit = ClampExSamplePageLimit(limit)
	g, err := s.GetExceptionGroup(ctx, fingerprint)
	if err != nil {
		return ExceptionSamplePage{}, err
	}
	if g == nil {
		return ExceptionSamplePage{Samples: []ExceptionSample{}}, nil
	}
	if IsOracleGroup(fingerprint) {
		return s.oracleGroupSamplePage(ctx, g, after, limit, traced)
	}
	f := exFragments(s.hasExCols)
	query := exSamplePageSQL(f)
	winFrom, winTo := exceptionScanWindow(g.FirstSeen, g.LastSeen)
	return scanExceptionSamplePage(winFrom, winTo, after, limit, exSampleMaxScan, traced,
		func(from, to time.Time, size int) ([]ExceptionSample, error) {
			rows, err := s.conn.Query(ctx, query, g.Service, from.UnixNano(), to.UnixNano(), g.Type, size)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			out := make([]ExceptionSample, 0, size)
			for rows.Next() {
				var sm ExceptionSample
				var ver [len(exSampleVersionKeys)]string
				dest := []any{&sm.TraceID, &sm.SpanID, &sm.Time, &sm.Message, &sm.Stacktrace, &sm.SpanName, &sm.StatusMsg}
				for i := range ver {
					dest = append(dest, &ver[i])
				}
				if err := rows.Scan(dest...); err != nil {
					return nil, err
				}
				sm.RunningVersion = sampleRunningVersion(ver)
				out = append(out, sm)
			}
			return out, rows.Err()
		},
		func(sm ExceptionSample) bool {
			return FingerprintException(g.Type, sm.Message, g.Service, sm.Stacktrace) == fingerprint
		})
}

// oracleSamplePageSQL — SAF: Oracle sayfası. PK (source_id, time, row_id)
// önekinde; imleç (time, row_id) tuple karşılaştırması; traced iken
// trace_id boş satır SQL'de düşer.
func oracleSamplePageSQL(traced bool) string {
	tr := ""
	if traced {
		tr = "\n		  AND trace_id != ''"
	}
	return fmt.Sprintf(`SELECT source_id, time, row_id, severity_num, severity_text, body, trace_id, span_id,
			host_name, instance_id, operation_code, error_code, external_code, error_type, channel_code, task_code,
			request_id, customer_id, teller_id, location, attr_keys, attr_values
		FROM oracle_error_log FINAL
		WHERE source_id = ?
		  AND time >= fromUnixTimestamp64Nano(?) AND time <= fromUnixTimestamp64Nano(?)
		  AND (time < fromUnixTimestamp64Nano(?) OR (time = fromUnixTimestamp64Nano(?) AND row_id < ?))
		  AND trimBoth(operation_code) = ? AND trimBoth(error_code) = ?%s
		ORDER BY time DESC, row_id DESC
		LIMIT ?
		SETTINGS max_execution_time = %d`, tr, oracleErrorsMaxExecSec)
}

// oracleRowFetch — test dikişi: [from, upper] dilimi, (ct, cid) imlecinden eski,
// en çok `size` satır, en yeni önce.
type oracleRowFetch func(from, upper, ct time.Time, cid uint64, size int) ([]OracleErrorRow, error)

// scanOracleSamplePage — SAF çekirdek (Oracle grubu). Grubun penceresi
// [groupFrom, groupTo]; her dilim en çok `slice` uzunluğunda, istek en çok
// `slices` dilim. Satır tavanı limit; HasMore pencere altına inilmediyse.
func scanOracleSamplePage(groupFrom, groupTo time.Time, after ExceptionSampleCursor, limit int, slice time.Duration, slices int,
	fetch oracleRowFetch) (ExceptionSamplePage, error) {
	limit = ClampExSamplePageLimit(limit)
	page := ExceptionSamplePage{Samples: make([]ExceptionSample, 0, limit)}
	ct, cid := groupTo, uint64(math.MaxUint64)
	if after.Time != 0 && after.Time <= groupTo.UnixNano() {
		ct = time.Unix(0, after.Time).UTC()
		cid = 0 // ID boş = ct'den kesin eski
		if after.ID != "" {
			n, err := strconv.ParseUint(after.ID, 10, 64)
			if err != nil {
				return page, fmt.Errorf("%w: beforeId", ErrBadCursor)
			}
			cid = n
		}
	}
	for i := 0; i < slices; i++ {
		if ct.Before(groupFrom) {
			return page, nil
		}
		lo := ct.Add(-slice)
		if lo.Before(groupFrom) {
			lo = groupFrom
		}
		need := limit - len(page.Samples)
		rows, err := fetch(lo, ct, ct, cid, need)
		if err != nil {
			return page, err
		}
		page.Scanned += len(rows)
		for _, r := range rows {
			page.Samples = append(page.Samples, oracleSampleFromRow(r))
		}
		if len(rows) >= need && len(rows) > 0 {
			last := rows[len(rows)-1]
			page.HasMore = true
			page.NextBefore, page.NextID = last.Time.UnixNano(), strconv.FormatUint(last.RowID, 10)
			return page, nil
		}
		if !lo.After(groupFrom) {
			return page, nil // pencerenin altına inildi
		}
		ct, cid = lo, 0 // dilim bitti: lo'dan kesin eski (lo dahil okundu)
	}
	page.HasMore = true
	page.NextBefore, page.NextID = ct.UnixNano(), ""
	return page, nil
}

// ErrBadCursor — imleç çözülemedi (API 400'e çevirir).
var ErrBadCursor = errors.New("geçersiz imleç")

func (s *Store) oracleGroupSamplePage(ctx context.Context, g *ExceptionGroup, after ExceptionSampleCursor, limit int, traced bool) (ExceptionSamplePage, error) {
	src, err := s.oracleGroupSource(ctx, g)
	if err != nil {
		return ExceptionSamplePage{}, err
	}
	if src == "" {
		return ExceptionSamplePage{Samples: []ExceptionSample{}}, nil
	}
	groupFrom := time.Unix(0, g.FirstSeen).UTC()
	groupTo := time.Unix(0, g.LastSeen).UTC().Add(2 * time.Minute)
	if !groupTo.After(groupFrom) {
		groupTo = groupFrom.Add(time.Minute)
	}
	q := oracleSamplePageSQL(traced)
	op, code := strings.TrimSpace(g.Message), strings.TrimSpace(g.Type)
	page, err := scanOracleSamplePage(groupFrom, groupTo, after, limit, oracleGroupSampleLookback, oraclePageSlices,
		func(from, upper, ct time.Time, cid uint64, size int) ([]OracleErrorRow, error) {
			rows, err := s.conn.Query(ctx, q, src, from.UnixNano(), upper.UnixNano(), ct.UnixNano(), ct.UnixNano(), cid, op, code, size)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			out := []OracleErrorRow{}
			for rows.Next() {
				var r OracleErrorRow
				if err := rows.Scan(
					&r.SourceID, &r.Time, &r.RowID, &r.SeverityNum, &r.SeverityText, &r.Body, &r.TraceID, &r.SpanID,
					&r.HostName, &r.InstanceID, &r.OperationCode, &r.ErrorCode, &r.ExternalCode, &r.ErrorType, &r.ChannelCode, &r.TaskCode,
					&r.RequestID, &r.CustomerID, &r.TellerID, &r.Location, &r.AttrKeys, &r.AttrValues,
				); err != nil {
					return nil, err
				}
				out = append(out, r)
			}
			return out, rows.Err()
		})
	if err != nil {
		return ExceptionSamplePage{}, err
	}
	// Kartla aynı: Oracle trace id'si spans'ta var mı (tek sınırlı sorgu).
	markOracleSampleTraces(ctx, page.Samples, s.TraceFactsByIDs)
	return page, nil
}

package chstore

// error_message_search.go — top_errors contains=<metin> (döngü-önce sohbeti).
//
// Canlı QA turu 6 (v0.10.2662): "X'te JWT hataları ne zamandan beri var?",
// "Y'de timeout var mı?" soruları "yok" cevabı aldı; model yalnız logları ve
// exception gruplarını aradı, oysa hata metni span DURUM MESAJINDAYDI
// (status_msg; uygulama log yazmıyor, exception event'i de yok). Bu okuma
// pencere içindeki HATALI span'lerin durum mesajında (ve kolonlu şemada
// exception tip / mesajında) harf duyarsız metin arar.
//
// Kaynak: status_msg yalnız ham spans'ta (hiçbir MV / rollup taşımıyor —
// service_summary_5m / operation_summary_5m yalnız sayı). Sınırlar
// (cosre_lookup.go emsali): PREWHERE status_code = 'error' (+ servis), zaman
// sınırlı WHERE, pencere tavanı Go'da kırpılır ve cevapta beyan edilir
// (servisli 24 sa, filo 1 sa), GROUP BY sonrası LIMIT, max_execution_time.
// Zaman aşımı HATA döner (read_overflow_mode='break' DEĞİL): kesilmiş okuma
// "eşleşme yok" diye okunmasın.

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// ErrorSearchScopedMax / ErrorSearchFleetMax — ham okumanın pencere tavanı.
	ErrorSearchScopedMax = 24 * time.Hour
	ErrorSearchFleetMax  = time.Hour
	// ErrorSearchGroupLimit — dönen en çok (servis, span, tür, karşı taraf, mesaj) grubu.
	ErrorSearchGroupLimit = 300
	errorSearchMsgRunes   = 200
)

// ErrorMessageQuery — arama girdisi. Services boş = filo.
type ErrorMessageQuery struct {
	Services []string
	Text     string
	From, To time.Time
	// Wide — özgül hata kodu: servis boşken de ErrorSearchScopedMax'a kadar
	// (çağıran süreyi bağlamıyla sınırlar; db-hata kodu sohbet araması).
	Wide bool
}

// ErrorMessageGroup — bir (servis, span, tür, karşı taraf, mesaj) grubu.
type ErrorMessageGroup struct {
	Service, Span, Kind, Peer, Message string
	Count                              uint64
	SampleTraceID                      string
}

// ErrorMessageResult — gruplar + bütün eşleşmelerin toplamı (LIMIT'ten önce).
type ErrorMessageResult struct {
	Groups              []ErrorMessageGroup
	Total               uint64 // eşleşen hatalı span (tüm gruplar)
	GroupCount          uint64 // toplam grup sayısı (LIMIT'ten önce)
	FirstSeen, LastSeen int64  // ns, tüm eşleşmeler
	From, To            time.Time
	Clamped             bool // pencere tavana kırpıldı
}

// errorMessageSearchSQL — SAF; tablo testli. Bind sırası: [servisler],
// from, to, metin × (1 | 3).
func errorMessageSearchSQL(hasExCols bool, nServices int) string {
	svc := ""
	if nServices > 0 {
		svc = ` AND service_name IN (` + strings.TrimRight(strings.Repeat("?,", nServices), ",") + `)`
	}
	msg, match := `status_msg`, `multiSearchAnyCaseInsensitive(status_msg, ?)`
	if hasExCols {
		// MATERIALIZED exception kolonları (exception.go exFragments): ucuz,
		// events JSON'u okunmaz. error.type doğumlu satırda ex_msg = status_msg.
		msg = `if(status_msg != '', status_msg, if(ex_match = 1, concat(ex_type, ': ', ex_msg), ''))`
		match += ` OR (ex_match = 1 AND (multiSearchAnyCaseInsensitive(ex_type, ?) OR multiSearchAnyCaseInsensitive(ex_msg, ?)))`
	}
	return `SELECT service_name, name, kind, peer, msg,
       count() AS cnt,
       argMax(trace_id, time) AS sample,
       sum(count()) OVER () AS total,
       count() OVER () AS groups,
       min(toUnixTimestamp64Nano(min(time))) OVER () AS first_seen,
       max(toUnixTimestamp64Nano(max(time))) OVER () AS last_seen
FROM (
  SELECT service_name, name, kind, ` + lookupPeerSQL + ` AS peer,
         substring(` + msg + `, 1, ` + strconv.Itoa(errorSearchMsgRunes) + `) AS msg, time, trace_id
  FROM spans
  PREWHERE status_code = 'error'` + svc + `
  WHERE time >= ? AND time < ? AND (` + match + `)
)
GROUP BY service_name, name, kind, peer, msg
ORDER BY cnt DESC
LIMIT ` + strconv.Itoa(ErrorSearchGroupLimit) + `
SETTINGS max_execution_time = 15`
}

// errorSearchFamilies — aynı anlamın yaygın yazımları (QA 2026-12-20 tur 7:
// "timeout" araması "valuation timed out waiting for FX marks" mesajını
// kaçırdı). Arama metni bir ailenin üyesini içeriyorsa ailenin hepsi aranır.
var errorSearchFamilies = [][]string{
	{"timeout", "timed out", "time out", "time-out", "zaman aşımı"},
	{"refused", "connection refused", "econnrefused"},
	{"unavailable", "503"},
}

// ErrorSearchVariants — SAF: aranacak yazımlar (ilki kullanıcının metni,
// tekil, küçük harf). Aile yoksa yalnız metnin kendisi.
func ErrorSearchVariants(text string) []string {
	t := strings.ToLower(strings.TrimSpace(text))
	out := []string{t}
	for _, fam := range errorSearchFamilies {
		hit := false
		for _, v := range fam {
			if strings.Contains(t, v) {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		for _, v := range fam {
			if !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	return out
}

// ErrorMessageSearch — pencere içindeki hatalı span'lerin mesajında metin arar.
func (s *Store) ErrorMessageSearch(ctx context.Context, q ErrorMessageQuery) (ErrorMessageResult, error) {
	res := ErrorMessageResult{Groups: []ErrorMessageGroup{}}
	text := strings.TrimSpace(q.Text)
	if text == "" {
		return res, fmt.Errorf("text required")
	}
	maxWin := ErrorSearchFleetMax
	if len(q.Services) > 0 || q.Wide {
		maxWin = ErrorSearchScopedMax
	}
	from, to := boundWindow(q.From, q.To, time.Hour)
	res.From, res.To, res.Clamped = ClampLookupWindow(from, to, maxWin)
	args := make([]any, 0, len(q.Services)+5)
	for _, sv := range q.Services {
		args = append(args, sv)
	}
	variants := ErrorSearchVariants(text)
	args = append(args, res.From, res.To, variants)
	if s.hasExCols {
		args = append(args, variants, variants)
	}
	rows, err := s.telemetryReadConn().Query(ctx, errorMessageSearchSQL(s.hasExCols, len(q.Services)), args...)
	if err != nil {
		return res, fmt.Errorf("error message search: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var g ErrorMessageGroup
		if err := rows.Scan(&g.Service, &g.Span, &g.Kind, &g.Peer, &g.Message, &g.Count, &g.SampleTraceID,
			&res.Total, &res.GroupCount, &res.FirstSeen, &res.LastSeen); err != nil {
			return res, err
		}
		res.Groups = append(res.Groups, g)
	}
	return res, rows.Err()
}

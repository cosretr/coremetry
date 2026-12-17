package api

// logs_trace_fallback.go — karar 11 (docs/logs/log-search-v2-audit.md §4,
// operatör 2026-12-16): /logs'ta traceId + GÖRELİ aralıkta istemci from/to
// göndermez; sunucu trace'in kendi penceresini (trace_summary_5m) çözer
// (v0.10.690). Trace CH'de yoksa (örneklenmiş / CH saklaması dışı) pencere
// boş kalıyordu: liste ES'e zaman süzgeçsiz (tüm saklama süresi), histogram
// ve alan istatistiği ise clampWindow'un "son 10 dk"sıyla gidiyordu. Artık
// istemci göreli aralığını `fallbackFrom`/`fallbackTo` (ns) ile yollar ve
// yalnız bu durumda uygulanır. Trace'in penceresi biliniyorsa O kazanır;
// istemcinin gönderdiği pencere asla ezilmez.

import (
	"net/url"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
)

// Etkin pencerenin kaynağı (traceLogsWindowResolve ikinci dönüşü).
const (
	traceWinTrace = "trace" // trace'in kendi penceresi (trace_summary_5m)
	traceWinRange = "range" // istemcinin göreli aralığı (trace bulunamadı)
)

// logsWindow — istemcinin göreli aralığı (trace geri düşüşü).
type logsWindow struct{ From, To time.Time }

func (w logsWindow) valid() bool {
	return !w.From.IsZero() && !w.To.IsZero() && w.To.After(w.From)
}

// traceLogsWindowResolve — SAF: traceId seçili ve istemci penceresi boşken
// etkin pencere. Sıra: trace'in kendi penceresi (found) → istemcinin göreli
// aralığı (fb) → değişmez ("").
func traceLogsWindowResolve(f logstore.Filter, lo, hi time.Time, found bool, fb logsWindow) (logstore.Filter, string) {
	if f.TraceID == "" || !f.From.IsZero() || !f.To.IsZero() {
		return f, ""
	}
	if found {
		if tf, ok := traceLogsWindowFallback(f, lo, hi); ok {
			return tf, traceWinTrace
		}
	}
	if fb.valid() {
		f.From, f.To = fb.From, fb.To
		return f, traceWinRange
	}
	return f, ""
}

// logsTraceFallbackParam — `fallbackFrom`/`fallbackTo` yalnız traceId seçili
// ve istemci penceresi boşken okunur; canlı uçtaki aralık ucun TTL'ine
// oturtulur (snapLogsWindow, from/to ile aynı kural). İkinci dönüş önbellek
// anahtarı ekidir: geçerli aralık yoksa boş — öteki isteklerin anahtarı
// bayt bayt aynı kalır.
func logsTraceFallbackParam(f logstore.Filter, q url.Values, ttl time.Duration) (logsWindow, string) {
	if f.TraceID == "" || !f.From.IsZero() || !f.To.IsZero() {
		return logsWindow{}, ""
	}
	rawFrom, rawTo := q.Get("fallbackFrom"), q.Get("fallbackTo")
	w := logstore.Filter{From: parseTime(rawFrom), To: parseTime(rawTo)}
	if !(logsWindow{From: w.From, To: w.To}).valid() {
		return logsWindow{}, ""
	}
	a, b := snapLogsWindow(&w, rawFrom, rawTo, ttl)
	return logsWindow{From: w.From, To: w.To}, ":fb=" + a + "-" + b
}

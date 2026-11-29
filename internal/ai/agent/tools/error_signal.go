package tools

// error_signal.go — v0.10.2494 (yakınsama audit'i, karar K14 a, "Kural A"):
// hata sinyali görülen ama hata MESAJI okunmamış alışverişte modele ipucu.
// Tıkanma ipucu makinesinin (stuck.go) yeni nedeni: error_signal_unread.
//
// Tetik, alışveriş başına EN ÇOK bir kez: yürüyen bir araç sonucu YAPISAL
// bir hata sinyali taşır (aşağıda HasErrorSignal) VE bu alışverişte hata
// mesajı taşıyan araçlardan (ErrorMessageTools, tek tablo) hiçbiri henüz
// çağrılmamıştır. Sınıflandırma (iş kuralı reddi mi, altyapı arızası mı)
// modelin işidir; kodda kelime listesiyle sınıflandırma YOK (K14: "not
// found", "unauthorized", "rate limit" gerçek arıza da olabilir). Paket SAF:
// ayar, span ve olay api tarafında (api/chat_error_signal_hint.go).

import (
	"encoding/json"
	"strings"
	"sync"
)

// StuckErrorSignalUnread — neden adı (loop_stop künyesi ve span özniteliği).
const StuckErrorSignalUnread = "error_signal_unread"

// ErrorSignalUnreadHint — modele giden ipucu (tıkanma ipuçlarıyla aynı ses).
const ErrorSignalUnreadHint = "Hata sinyali: bu sonuçta yüksek bir hata oranı var. Hata oranı bir " +
	"belirtidir, neden değil: bir neden söylemeden önce hata mesajını oku (exception grubu ve " +
	"örnekleri, trace ayrıntısı ya da loglar). Beklenen bir iş kuralı reddi (ör. geçersiz istek, " +
	"yetersiz bakiye) altyapı arızası değildir; ayrımı okuduğun mesaja dayandır."

// ErrorSignalDefaultThreshold — varsayılan eşik (hata payı, 0..1).
const ErrorSignalDefaultThreshold = 0.10

// ErrorMessageTools — hata MESAJI taşıyan araçlar: exception grupları ve
// örnekleri, trace ayrıntısı, log araması / desenleri. Bunlardan biri
// çağrıldıysa ipucu verilmez.
var ErrorMessageTools = map[string]bool{
	"list_exception_groups": true, "get_exception_samples": true,
	"get_trace": true, "explain_trace": true, "pivot_from_trace": true, "trace_where": true,
	"get_logs_for_trace": true, "query_logs": true, "search_logs": true, "log_patterns": true,
	"explain_log_spike": true,
}

// ErrorSignalDetector — alışveriş başına durum. nil alıcı = kapalı.
type ErrorSignalDetector struct {
	mu        sync.Mutex
	threshold float64
	read      bool
	fired     bool
	tool      string
}

// NewErrorSignalDetector — eşik (0,1] dışındaysa varsayılan.
func NewErrorSignalDetector(threshold float64) *ErrorSignalDetector {
	if threshold <= 0 || threshold > 1 {
		threshold = ErrorSignalDefaultThreshold
	}
	return &ErrorSignalDetector{threshold: threshold}
}

// Observe — yürüyen çağrının sonucu; bu çağrıda tetiklenirse
// [StuckErrorSignalUnread], değilse nil. Hata sonucu (isErr) sinyal sayılmaz.
func (d *ErrorSignalDetector) Observe(name, content string, isErr bool) []string {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if ErrorMessageTools[name] {
		d.read = true
		return nil
	}
	if d.read || d.fired || isErr || !HasErrorSignal(content, d.threshold) {
		return nil
	}
	d.fired, d.tool = true, name
	return []string{StuckErrorSignalUnread}
}

// MarkRead — hata mesajı okundu: adı ErrorMessageTools'ta olmayan ama bu
// çağrıda mesaj taşıyan araç (görünüme bağlı araçlar; kararı çağıran verir).
func (d *ErrorSignalDetector) MarkRead() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.read = true
	d.mu.Unlock()
}

// Fired — tetiklendiyse [StuckErrorSignalUnread] (nil = hayır).
func (d *ErrorSignalDetector) Fired() []string {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.fired {
		return nil
	}
	return []string{StuckErrorSignalUnread}
}

// FiredBy — tetikleyen aracın adı ("" = tetiklenmedi).
func (d *ErrorSignalDetector) FiredBy() string {
	if d == nil {
		return ""
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.tool
}

// Hata sinyali alanları (araç çıktılarının gerçek JSON adları).
var (
	// errorFractionKeys — 0..1 pay; bazı yayıncılar aynı adla yüzde yazar,
	// 1'den büyük değer yüzde sayılır.
	errorFractionKeys = []string{"errorRate", "error_rate", "errRate", "failureRate", "failure_rate"}
	// errorPctKeys — yüzde (0..100).
	errorPctKeys = []string{"error_rate_pct", "error_pct", "errPct", "errorPct", "errorRatePct", "failure_pct"}
	// errorCountKeys / errorTotalKeys — sayı + toplam aynı nesnede.
	errorCountKeys = []string{"errorCount", "error_count", "errors", "errorSpans", "error_spans", "error_span_count", "errorCalls", "failed", "failures"}
	errorTotalKeys = []string{"spanCount", "span_count", "spans", "total", "total_count", "totalCalls", "calls", "callCount", "requests", "requestCount", "count"}
)

// errorSignalMaxNodes — yürüyüş tavanı (büyük sonuçta sabit maliyet).
const errorSignalMaxNodes = 4096

// HasErrorSignal — SAF: sonuçtaki herhangi bir nesnede hata payı eşiği
// AŞIYOR mu. Sırayla, nesne başına:
//
//  1. sayı + toplam (errorCount / errors / error_spans … ve spanCount /
//     total / calls … ikisi de > 0) varsa pay = sayı / toplam (kesin; oran
//     alanına bakılmaz);
//  2. yoksa yüzde alanı / 100;
//  3. yoksa pay alanı (1'den büyükse yüzde sayılır).
//
// JSON değilse false. prior* / baseline* alanları listede yok (geçmiş
// pencere sinyal değil).
func HasErrorSignal(content string, threshold float64) bool {
	t := strings.TrimSpace(content)
	if t == "" || (t[0] != '{' && t[0] != '[') {
		return false
	}
	var v any
	if json.Unmarshal([]byte(t), &v) != nil {
		return false
	}
	nodes := 0
	var walk func(any) bool
	walk = func(x any) bool {
		nodes++
		if nodes > errorSignalMaxNodes {
			return false
		}
		switch o := x.(type) {
		case map[string]any:
			if r, ok := objectErrorShare(o); ok && r > threshold {
				return true
			}
			for _, c := range o {
				if walk(c) {
					return true
				}
			}
		case []any:
			for _, c := range o {
				if walk(c) {
					return true
				}
			}
		}
		return false
	}
	return walk(v)
}

func num(m map[string]any, keys []string) (float64, bool) {
	for _, k := range keys {
		if n, ok := m[k].(float64); ok {
			return n, true
		}
	}
	return 0, false
}

// objectErrorShare — nesnenin hata payı (ok = okunabilir alan vardı).
func objectErrorShare(m map[string]any) (float64, bool) {
	if e, ok := num(m, errorCountKeys); ok && e > 0 {
		if tot, ok := num(m, errorTotalKeys); ok && tot > 0 {
			return e / tot, true
		}
	}
	if p, ok := num(m, errorPctKeys); ok {
		return p / 100, true
	}
	if r, ok := num(m, errorFractionKeys); ok {
		if r > 1 {
			r /= 100
		}
		return r, true
	}
	return 0, false
}

package api

// public_status_components.go — herkese açık durum sayfasının bileşen satırları.
// Okuma hatası "çalışıyor" demek DEĞİL: Problem'ler ya da kontrol sonuçları
// okunamazsa onlara dayanan satır "unknown" olur, genel durum da öyle.

import (
	"log"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

type publicComponentRow struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Status      string `json:"status"` // operational | degraded | outage | unknown
	// Reason — açıklama satırının kodu (publicReasonText anahtarı); sayfa kendi dilinde yazar.
	Reason string `json:"reason,omitempty"`
	// Message — aynı cümlenin İngilizcesi, JSON'u doğrudan okuyanlar için.
	// Kural adı, eşik ve ham denetim hatası buraya YAZILMAZ: uç oturumsuzdur.
	Message    string    `json:"message,omitempty"`
	UptimeDays []float64 `json:"uptimeDays,omitempty"` // 90 oran; -1 = veri yok
}

// publicReasonText — dışarıya çıkabilen bütün açıklamalar.
var publicReasonText = map[string]string{
	"errors":       "Some requests are failing",
	"slow":         "Responses are slower than usual",
	"down":         "Not responding",
	"slowResponse": "Responding slowly",
	"issue":        "This component has a problem",
	"noData":       "No measurements yet",
}

// publicReads — durum sayfasının iki okuması ve hataları.
type publicReads struct {
	monitors map[string]chstore.MonitorResult
	monErr   error
	problems []chstore.Problem
	probErr  error
}

// publicComponents — bileşen satırları ve genel durum. Genel durum: bilinen
// arıza öne geçer; yoksa ve bir satır okunamadıysa "unknown". Henüz kontrol
// sonucu olmayan yeni monitör genel durumu değiştirmez.
func publicComponents(comps []chstore.StatusComponent, in publicReads, uptime func(string) ([]float64, error)) ([]publicComponentRow, string) {
	if in.probErr != nil {
		log.Printf("[public-status] Problem'ler okunamadı: %v", in.probErr)
	}
	if in.monErr != nil {
		log.Printf("[public-status] monitör sonuçları okunamadı: %v", in.monErr)
	}
	byService := map[string]chstore.Problem{} // servis başına en ağır Problem
	for _, p := range in.problems {
		if prev, ok := byService[p.Service]; !ok || severityRank(p.Severity) > severityRank(prev.Severity) {
			byService[p.Service] = p
		}
	}
	rank := map[string]int{"operational": 0, "degraded": 1, "outage": 2}
	worst, unread := "operational", false
	rows := make([]publicComponentRow, 0, len(comps))
	for _, c := range comps {
		row := publicComponentRow{ID: c.ID, Name: c.Name, Description: c.Description, Status: "operational"}
		switch {
		case c.MonitorID != "":
			if in.monErr != nil {
				row.Status, unread = "unknown", true
			} else {
				row.Status, row.Reason = publicMonitorState(in.monitors, c.MonitorID)
			}
			if up, err := uptime(c.MonitorID); err == nil { // 90 günlük çubuk
				row.UptimeDays = up
			}
		case c.ServiceName != "" && in.probErr != nil:
			row.Status, unread = "unknown", true
		case c.ServiceName != "":
			if p, ok := byService[c.ServiceName]; ok {
				row.Status, row.Reason = "degraded", publicProblemReason(p)
				if p.Severity == "critical" {
					row.Status = "outage"
				}
			}
		}
		row.Message = publicReasonText[row.Reason]
		if rank[row.Status] > rank[worst] {
			worst = row.Status
		}
		rows = append(rows, row)
	}
	if unread && worst == "operational" {
		worst = "unknown"
	}
	return rows, worst
}

// publicProblemReason — SAF: Problem'in türü → açıklama kodu. Yalnız isteklerin
// kendisini ölçenler adlandırılır; geri kalanı (kaynak, anomali, veritabanı,
// kuyruk…) "issue": okura doğrulanmamış bir neden söylenmez.
func publicProblemReason(p chstore.Problem) string {
	if chstore.IsEngineProblem(p.RuleID) {
		switch chstore.ProblemCategory(p) {
		case chstore.CategoryError:
			return "errors"
		case chstore.CategorySlowdown:
			return "slow"
		}
		return "issue"
	}
	if strings.HasPrefix(strings.TrimSpace(p.Comparator), "<") {
		return "issue"
	}
	switch p.Metric {
	case "error_rate", "error_count", "http_route_error_rate", chstore.TraceMetricErrorRate, chstore.TraceMetricErrorCount:
		return "errors"
	case "p50_ms", "p90_ms", "p95_ms", "p99_ms", "avg_ms", "http_p99_ms", "http_route_p95_ms", "http_route_p99_ms",
		chstore.TraceMetricP95, chstore.TraceMetricP99:
		return "slow"
	}
	return "issue"
}

// publicDownReason — SAF: düşen denetim. HTTP kodu varsa hedef yanıt vermiştir;
// sertifika ve sinyal (heartbeat) denetimleri, hedefe hiç gidemeyen hatalı monitör
// ayarı da "yanıt vermiyor" demek değildir.
func publicDownReason(r chstore.MonitorResult) string {
	if r.HTTPCode != 0 {
		return "issue"
	}
	for _, p := range []string{"certificate ", "no peer certificate", "no heartbeat", "build request: ", "bad target: "} {
		if strings.HasPrefix(r.Message, p) {
			return "issue"
		}
	}
	return "down"
}

// publicMonitorState — SAF: son kontrol sonucu → satır durumu ve açıklama kodu.
func publicMonitorState(last map[string]chstore.MonitorResult, id string) (status, reason string) {
	r, ok := last[id]
	if !ok {
		return "unknown", "noData"
	}
	switch r.Status {
	case "up":
		return "operational", ""
	case "down":
		return "outage", publicDownReason(r)
	case "degraded":
		return "degraded", "slowResponse"
	}
	return "unknown", ""
}

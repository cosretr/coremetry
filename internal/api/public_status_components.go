package api

// public_status_components.go — herkese açık durum sayfasının bileşen satırları.
// Okuma hatası "çalışıyor" demek DEĞİL: Problem'ler ya da kontrol sonuçları
// okunamazsa onlara dayanan satır "unknown" olur, genel durum da öyle.

import (
	"log"

	"github.com/cilcenk/coremetry/internal/chstore"
)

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
				row.Status, row.Message = publicMonitorState(in.monitors, c.MonitorID)
			}
			if up, err := uptime(c.MonitorID); err == nil { // 90 günlük çubuk
				row.UptimeDays = up
			}
		case c.ServiceName != "" && in.probErr != nil:
			row.Status, unread = "unknown", true
		case c.ServiceName != "":
			if p, ok := byService[c.ServiceName]; ok {
				row.Status, row.Message = "degraded", p.RuleName
				if p.Severity == "critical" {
					row.Status = "outage"
				}
			}
		}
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

// publicMonitorState — SAF: son kontrol sonucu → satır durumu ve iletisi.
func publicMonitorState(last map[string]chstore.MonitorResult, id string) (status, message string) {
	r, ok := last[id]
	if !ok {
		return "unknown", "no probe data yet"
	}
	switch r.Status {
	case "up":
		return "operational", ""
	case "down":
		return "outage", r.Message
	case "degraded":
		return "degraded", r.Message
	}
	return "unknown", ""
}

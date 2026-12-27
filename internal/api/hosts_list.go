package api

// hosts_list.go — GET /api/hosts gövdesi. Satır tavanı YOK (operatör
// 2026-12-27: "sınırı kaldır"): liste, arama, sıralama ve üstteki cümle bütün
// host'ları kapsar. Önceki 2000'lik tavan tablonun bütün satırları çizdiği
// zamandandı; tablo artık yalnız görünen satırları çiziyor (WindowedRows).
//
// Kalan sınır metrik deposunu korur: tek cevapta hostsLatestSeriesCap seri,
// aşılırsa okuma bölünür, yine sığmazsa cevap `series_cap` der ve sayfa yazar.
//
// Paylaşılan önbellek 1 MB'tan büyük değeri yazmaz (cache_envelope.go): sığmayan
// liste her açılışta yeniden okunurdu. Sayılar bu yüzden sayfanın gösterdiği
// hassasiyete yuvarlanır (trimHostRow).

import (
	"math"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	// Gövdedeki `gaps` değerleri.
	hostsGapSeries = "series_cap"   // tek okuma seri tavanına çarptı: bazı host'lar hiç gelmedi
	hostsGapOlder  = "older_unread" // aralığın eski kısmı okunamadı: susmuş host'lar eksik
	// v0.10.2720 — düşen okuma sayfayı boşaltmaz, eksik bölüm adıyla söylenir.
	hostsGapCPU     = "cpu_unread"
	hostsGapMemory  = "memory_unread"
	hostsGapLimit   = "limit_unread"  // bellek yüzdesi
	hostsGapSystem  = "system_unread" // system.*: sunucunun kendi değerleri
	hostsGapSeen    = "seen_unread"   // son ölçüm zamanı
	hostsGapPartial = "partial"       // kaynak kendisi "eksik yanıt" dedi
)

// HostList — GET /api/hosts.
type HostList struct {
	Hosts []chstore.HostRow `json:"hosts"`
	// Total — satır sayısı; Truncated ise alt sınır.
	Total     int      `json:"total"`
	Truncated bool     `json:"truncated"`
	Gaps      []string `json:"gaps,omitempty"`
	// Stale — yeni okuma tam değildi, bu eldeki son tam liste (hosts_list_last.go).
	Stale *HostListStale `json:"stale,omitempty"`
}

// markBatchHosts — SAF. Batch işi bitince pod'u kapanır ve verisi kesilir: bu
// bir arıza değildir (operatör 2026-12-26). Üstünde batch olmayan bir servis de
// koşan host ve makinenin kendisi (system.*) işaretlenmez.
func markBatchHosts(rows []chstore.HostRow, isBatch func(string) bool) {
	for i := range rows {
		r := &rows[i]
		machine := r.HostLevel && r.App == nil
		r.Batch = !machine && len(r.Services) > 0 &&
			!slices.ContainsFunc(r.Services, func(s string) bool { return !isBatch(s) })
	}
}

// newHostList — SAF.
func newHostList(rows []chstore.HostRow, gaps []string) *HostList {
	for i := range rows {
		trimHostRow(&rows[i])
	}
	return &HostList{Hosts: rows, Total: len(rows), Gaps: gaps, Truncated: slices.Contains(gaps, hostsGapSeries)}
}

// trimHostRow — SAF: yüzde iki hane, bayt tam sayı, zaman milisaniye.
func trimHostRow(r *chstore.HostRow) {
	pct := func(v float64) float64 { return math.Round(v*100) / 100 }
	r.CPUPct, r.MemPct = pct(r.CPUPct), pct(r.MemPct)
	r.MemBytes, r.MemLimitBytes, r.MemTotalBytes = math.Round(r.MemBytes), math.Round(r.MemLimitBytes), math.Round(r.MemTotalBytes)
	r.LastSeen -= r.LastSeen % int64(time.Millisecond)
	if a := r.App; a != nil {
		a.CPUPct, a.MemPct = pct(a.CPUPct), pct(a.MemPct)
		a.MemBytes, a.MemLimitBytes = math.Round(a.MemBytes), math.Round(a.MemLimitBytes)
	}
}

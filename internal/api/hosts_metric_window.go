package api

// v0.10.2710 — operatör: /hosts 5 dakikada açılıyor, 1 saatte 502. Güncel
// değerler her aralıkta yalnız son hostsRecentWindow'dan okunur; aralıkta
// görülüp susmuş host'lar ayrı ve en iyi çaba ile (hosts_metric_read.go).

import "time"

const (
	hostsRecentWindow  = 5 * time.Minute
	hostsStoppedBudget = 5 * time.Second
	hostsStoppedCap    = 200 // belleği de okunan susmuş host (en son susan önce)
	hostsStoppedChunk  = 50  // GET sorgusu: host adları URL'e sığsın
)

// hostsRecentFrom — güncel değer okumasının başlangıcı: aralığın kendisi ya da
// son hostsRecentWindow, hangisi kısaysa.
func hostsRecentFrom(from, to time.Time) time.Time {
	if lo := to.Add(-hostsRecentWindow); from.Before(lo) {
		return lo
	}
	return from
}

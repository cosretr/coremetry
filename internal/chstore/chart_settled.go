package chstore

import "time"

// chart_settled.go — v0.10.2706 (operatör: "grafiğin bitiminde çizgi direkt
// aşağıya iniyor, doğru değil"). Grafiğin son kovaları iki nedenle eksiktir:
// pencere kovayı ortadan keser ya da kova kapanmıştır ama span'leri henüz
// yazılmamıştır (collector grubu + async insert). Eksik kova tam kova gibi
// çizilince her grafik sonda düşüyordu. Sınır sunucuda hesaplanır: sorgunun
// saatini ve pencerenin gerçek sonunu (önbellekten dönen yanıtta da) o bilir.

// chartIngestLag — kova kapandıktan sonra beklenen yazım payı.
const chartIngestLag = 60 * time.Second

// ChartSettledSec — SAF: sayısı tamam sayılan son an (unix sn). Kova yalnız
// bitişi buna eşit ya da önceyse çizilir. Payın iki katından kısa pencerede pay
// uygulanmaz (grafik boşalmasın).
func ChartSettledSec(from, to, now time.Time) int64 {
	if lim := now.Add(-chartIngestLag); to.After(lim) && to.Sub(from) > 2*chartIngestLag {
		return lim.Unix()
	}
	return to.Unix()
}

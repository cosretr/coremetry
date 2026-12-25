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

// SparkGrid — satır içi mini grafiğin ızgarası: i. dilim
// [SparkFromSec + i·SparkStepSec, +SparkStepSec). Bitişi SettledToSec'i aşan
// dilim eksiktir, çizilmez.
type SparkGrid struct {
	SparkFromSec float64 `json:"sparkFromSec,omitempty"`
	SparkStepSec float64 `json:"sparkStepSec,omitempty"`
	SettledToSec int64   `json:"settledToSec,omitempty"`
}

// sparkGridFor — SAF. origin = dilim 0'ın başı (pencere başından önce olabilir).
func sparkGridFor(origin time.Time, stepSec int64, to, now time.Time) SparkGrid {
	return SparkGrid{
		SparkFromSec: float64(origin.UnixNano()) / 1e9,
		SparkStepSec: float64(stepSec),
		SettledToSec: ChartSettledSec(origin, to, now),
	}
}

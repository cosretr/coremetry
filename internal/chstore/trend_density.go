package chstore

import "time"

// trend_density.go — detay grafiklerinin 10 sn kademesi 3 saate kadar
// (operatör, 2026-12-27: "Coremetrydeki traceten metrikler de saniyelik
// üremiyor hep 1 dakikalık kovalardan" → "Aç"). Dört yüzey aynı kuralı okur:
// /database (db_detail_trend.go), /external/host (outbound_read.go), SQL
// ifadesi (dbstmt_detail.go), /endpoint (endpoints.go).
//
// Sayfalar 3 saatle açılıyor, kademe ise ≤ 1 sa ile sınırlıydı: 10 sn verisi
// yazılıyor ama varsayılan görünümde hiç çizilmiyordu. Ölçüm (CH 26.2, 24M
// span / 3 sa): tek kimliğin 3 saati 10 sn tabloda da 1 dk tabloda da 2
// granül, 10-30 ms.
//
// SEYREK KİMLİK: 1080 noktalı bir seride kova başına birkaç çağrı düşerse
// çizgi trafik değil örnekleme gürültüsü çizer (n çağrılı kovada hızın sapması
// ~1/√n; p99 kovanın en yavaş çağrısıdır). 1 saatten uzun pencerede kova
// başına ortalama trendMinCallsPerBucket çağrı yoksa seri 1 dk tablodan
// okunur. ≤ 1 sa pencere bu kurala girmez (v0.10.2672 davranışı aynen).

// trend10sMaxWindow — 10 sn kademesinin en uzun penceresi (dahil). 3 sa =
// 1080 nokta; sayfaların varsayılan penceresi.
const trend10sMaxWindow = 3 * time.Hour

// trendDenseWindow — bu süreye kadar (dahil) seyreklik sorulmaz.
const trendDenseWindow = time.Hour

// trendMinCallsPerBucket — 1 saatten uzun pencerede 10 sn kova için gereken
// ortalama çağrı (50 = saniyede 5; hız sapması ~%14). Ekranda bakıldı: 6/sn'de
// hata ve süre sıçraması gerçek boyunda, çağrı çizgisi bant ama okunur; daha
// seyreğinde bant çizgiyi örtüyor.
const trendMinCallsPerBucket = 50

// trend10sTooSparse — SAF: bu pencerede calls çağrılı kimlik 10 sn kovaya
// seyrek mi (→ 1 dk kaynağa dön).
func trend10sTooSparse(calls uint64, from, to time.Time) bool {
	return to.Sub(from) > trendDenseWindow && belowTrendDensity(calls, from, to)
}

// belowTrendDensity — SAF: 10 sn kova başına ortalama çağrı eşiğin altında mı.
func belowTrendDensity(calls uint64, from, to time.Time) bool {
	return float64(calls) < trendMinCallsPerBucket*to.Sub(from).Seconds()/10
}

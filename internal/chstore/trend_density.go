package chstore

import "time"

// trend_density.go — detay grafiklerinin 10 sn kademesi. Dört yüzey aynı
// kuralı okur: /database (db_detail_trend.go), /external/host
// (outbound_read.go), SQL ifadesi (dbstmt_detail.go), /endpoint (endpoints.go).
//
// 10 sn kademesi 2026-12-27'de 3 saate açılmıştı: 1080 nokta ~430 piksellik
// grafikte bant çiziyordu (operatör, 2027-01-01: "sıkışık duruyor"). 1 saatten
// uzun pencere 1 dk kovadan okunur (3 sa = 180 nokta); yakınlaşınca 10 sn gelir.

// trend10sMaxWindow — 10 sn kademesinin en uzun penceresi (dahil), 360 nokta.
const trend10sMaxWindow = time.Hour

// trendMinCallsPerBucket — endpoint serisinde 10 sn kova için gereken ortalama
// çağrı (n çağrılı kovada hızın sapması ~1/√n).
const trendMinCallsPerBucket = 50

// belowTrendDensity — SAF: 10 sn kova başına ortalama çağrı eşiğin altında mı.
func belowTrendDensity(calls uint64, from, to time.Time) bool {
	return float64(calls) < trendMinCallsPerBucket*to.Sub(from).Seconds()/10
}

package chstore

// operation_names_window.go — operatör 2026-12-18 (/traces: "operasyon
// seçince bazen boş geliyor"). /api/operation-names'in isteğe bağlı pencere
// parçası. Ayrı dosyada çünkü chDateTimeArg çağıran her dosya
// TestCHTimeHelperBindsAreUTCWrapped taramasına girer; summary.go'nun
// time.Time ile bağlanan (doğru) çıplak sınırları o taramayı düşürürdü.

import "time"

// operationNamesBucket — operation_summary_5m'in time_bucket ızgarası.
const operationNamesBucket = 5 * time.Minute

// operationNamesWindowed — pencere geçerli mi (ikisi de dolu ve to > from).
func operationNamesWindowed(from, to time.Time) bool {
	return !from.IsZero() && !to.IsZero() && to.After(from)
}

// operationNamesWindowQuery — SAF (summary_operation_names_test.go),
// v0.10.x (operatör 2026-12-18, /traces: "operasyon seçince bazen boş
// geliyor"). operationNamesQuery + seçili pencereye time_bucket sınırı.
// time_bucket toStartOfInterval(…, 5 MINUTE) ürünü DÜZ DateTime'dır →
// chDateTimeArg + toDateTime(?, 'UTC') (chtime.go kuralı). Alt sınır 5 dk
// kova başına indirilir: pencere kova ortasında başlasa da o kova görünür.
// Pencere geçersizse (biri boş / to <= from) operationNamesQuery'nin aynısı.
func operationNamesWindowQuery(service, pattern string, from, to time.Time) (whereClause, string) {
	wc, orderBy := operationNamesQuery(service, pattern)
	if operationNamesWindowed(from, to) {
		wc.add("time_bucket >= toDateTime(?, 'UTC')", chDateTimeArg(from.UTC().Truncate(operationNamesBucket)))
		wc.add("time_bucket <= toDateTime(?, 'UTC')", chDateTimeArg(to))
	}
	return wc, orderBy
}

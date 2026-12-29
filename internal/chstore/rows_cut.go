package chstore

import "log"

// LogCutRows — bir ek bilginin (çağıranlar, sparkline, kırılım) okuması yarıda
// kesildiyse günlüğe yazar; sayfa eldeki satırlarla çizilmeye devam eder.
//
// Sürücü zaman aşımını ve kopan bağlantıyı Next()'te değil Err()'de verir.
// Sayfanın ASIL verisi için bu kullanılmaz: orada hata çağırana döner, yoksa
// eksik liste tam gibi görünür (rows_err_guard_test.go).
func LogCutRows(what string, err error) {
	if err != nil {
		log.Printf("[ch] %s: okuma yarıda kesildi, sonuç eksik olabilir: %v", what, err)
	}
}

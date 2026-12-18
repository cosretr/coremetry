package api

import "testing"

// TestSlowQueriesGlobalKeyHashesAllInputs — 2026-12-18 (D1): service da
// anahtarın girdisi; alan sınırları %q ile kayamaz (v0.5.187 sınıfı).
func TestSlowQueriesGlobalKeyHashesAllInputs(t *testing.T) {
	base := slowQueriesGlobalKey("b1", "oracle", "orders-db", "", 10)
	for name, k := range map[string]string{
		"bucket":  slowQueriesGlobalKey("b2", "oracle", "orders-db", "", 10),
		"system":  slowQueriesGlobalKey("b1", "postgresql", "orders-db", "", 10),
		"db":      slowQueriesGlobalKey("b1", "oracle", "billing-db", "", 10),
		"service": slowQueriesGlobalKey("b1", "oracle", "orders-db", "billing-api", 10),
		"limit":   slowQueriesGlobalKey("b1", "oracle", "orders-db", "", 20),
	} {
		if k == base {
			t.Errorf("%s anahtarı değiştirmedi: %s", name, k)
		}
	}
	if slowQueriesGlobalKey("b1", "a:svc=x", "", "", 10) == slowQueriesGlobalKey("b1", "a", "", "x", 10) {
		t.Error("alan sınırı kaydı: farklı girdiler aynı anahtara düştü")
	}
}

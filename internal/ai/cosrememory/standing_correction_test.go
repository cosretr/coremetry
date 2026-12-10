package cosrememory

import "testing"

func TestDetectStandingCorrection(t *testing.T) {
	yes := map[string]string{
		"şunu düzeltelim alpha=Team-Payments yani aynı takım bundan sonra bu şekilde değerlendir.": "alpha=Team-Payments yani aynı takım bundan sonra bu şekilde değerlendir.",
		"Düzeltelim: checkout'un veritabanı pay-db, bundan böyle öyle bil":                         "checkout'un veritabanı pay-db, bundan böyle öyle bil",
		"from now on treat alpha as Team-Payments, correct your notes":                             "from now on treat alpha as Team-Payments, correct your notes",
	}
	for msg, want := range yes {
		got, ok := DetectStandingCorrection(msg)
		if !ok || got != want {
			t.Fatalf("%q: got (%q, %v) want %q", msg, got, ok, want)
		}
	}
	for _, msg := range []string{
		"bu yanlış",                                     // örtük itiraz
		"bundan sonra neye bakmalıyım",                  // kalıcılık var, düzeltme fiili yok
		"şunu düzeltelim alpha=Team-Payments",           // fiil var, kalıcılık yok
		"bundan sonra hata düzeltildi mi?",              // soru
		"bundan sonra düzeltilmiş sürümü kullanıyor mu", // soru (ek)
		"orders-api nasıl",
	} {
		if got, ok := DetectStandingCorrection(msg); ok {
			t.Fatalf("%q düzeltme sayılmamalı: %q", msg, got)
		}
	}
	// Önekli biçim aynen; öneksiz kalıcı düzeltme DetectCorrection'a sızmaz.
	if got, ok := DetectCorrection("Düzeltme: checkout'un veritabanı pay-db"); !ok || got != "checkout'un veritabanı pay-db" {
		t.Fatalf("önekli biçim: %q %v", got, ok)
	}
	if _, ok := DetectCorrection("şunu düzeltelim alpha=Team-Payments, bundan sonra böyle"); ok {
		t.Fatal("DetectCorrection yalnız önekli biçimi tanımalı")
	}
}

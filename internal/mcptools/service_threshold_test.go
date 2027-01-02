package mcptools

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestServiceThresholdAsk(t *testing.T) {
	for q, want := range map[string]ServiceThreshold{
		"hata oranı %5 üstü servisleri yüzdeleriyle listele": {"error_rate", 5},
		"hata oranı yüzde 2,5'i geçen servisler":             {"error_rate", 2.5},
		"en az 200 hata veren servisler":                     {"error_count", 200},
		"100'den fazla hata veren servisler hangileri":       {"error_count", 100},
		"p99u 2 saniyeyi geçen servisler hangileri":          {"p99_ms", 2000},
		"yanıt süresi 800 ms üzeri servisler":                {"p99_ms", 800},
		"services with error rate over 5%":                   {"error_rate", 5},
		"en az 1.500 hata veren servisler":                   {"error_count", 1500},
		"p99'u 1.500 ms üstü servisler":                      {"p99_ms", 1500},
		"p99u 2 saniyenin üstünde olan servisler hangileri":  {"p99_ms", 2000},
		"son 30 saniyede p99'u 2 saniyeyi geçen servisler":   {"p99_ms", 2000},
		"hata oranı %5 üstünde olan servisler hangileri":     {"error_rate", 5},
		"son 3 saatte en az 200 hata veren servisler":        {"error_count", 200},
		"500 hatadan fazla veren servisler":                  {"error_count", 500},
	} {
		if got, ok := ServiceThresholdAsk(q); !ok || got != want {
			t.Errorf("%q: %+v %v, beklenen %+v", q, got, ok, want)
		}
	}
	for _, q := range []string{"en çok hata veren servisler", "hata oranı %1 altında olan servisler", "card-service hata oranı %5 üstü mü",
		"p95'i 2 saniyeyi geçen servisler", "hata oranı %5 ile %10 üstü servisler", "%5 üstü endpoint'ler", "cpu kullanımı %80 üstü servisler", "",
		"geçen hafta 500 hatası veren servisler hangileri", "en yüksek 503 hatası alan servisler", "en fazla 10 hata veren servisler",
		"hata oranı %5 üstü olmayan servisler", "hata oranı %50'den fazla artan servisler", "düne göre hata oranı %20'den fazla artan servisler",
		"hata oranı %5 üstü ve p99'u 2 saniye üstü servisler"} {
		if got, ok := ServiceThresholdAsk(q); ok {
			t.Errorf("%q eşik sorusu sanıldı: %+v", q, got)
		}
	}
}

func TestServicesOver(t *testing.T) {
	rows := []chstore.ServiceSummary{{Name: "buyuk", SpanCount: 45000, ErrorCount: 2203, ErrorRate: 4.79}, {Name: "a", SpanCount: 2500, ErrorCount: 300, ErrorRate: 11.8},
		{Name: "az", SpanCount: 4, ErrorCount: 2, ErrorRate: 50}, {Name: "b", SpanCount: 2700, ErrorCount: 270, ErrorRate: 9.9}, {Name: "tam", SpanCount: 1000, ErrorCount: 50, ErrorRate: 5}}
	got, low := servicesOver(rows, ServiceThreshold{"error_rate", 5})
	names := []string{}
	for _, r := range got {
		names = append(names, r.Name)
	}
	if strings.Join(names, " ") != "a b az" || low != 1 {
		t.Fatalf("sıra %v, az çağrılı %d", names, low)
	}
	n := thresholdNoteTR(ServiceThreshold{"error_rate", 5}, 5, 3, 3, low, false, false)
	for _, w := range []string{"%5 üstü", "3 servis geçti", "Hepsi listede", "100 çağrıdan az"} {
		if !strings.Contains(n, w) {
			t.Errorf("not %q taşımalı: %s", w, n)
		}
	}
	if got, _ := servicesOver(rows, ServiceThreshold{"error_count", 50}); len(got) != 4 {
		t.Errorf("en az 50 hata: %d servis, beklenen 4 (sınır dahil)", len(got))
	}
}

func TestThresholdScoped(t *testing.T) {
	for q, want := range map[string]bool{"ödeme takımının hata oranı %5 üstü servisleri": true, "prod-a cluster'ında hata oranı %5 üstü servisler": true,
		"adında payment geçen servislerin hata oranı %5 üstü olanları": true, "hata oranı %5 üstü servisler": false} {
		if ThresholdScoped(q) != want {
			t.Errorf("%q: %v", q, !want)
		}
	}
	if n := thresholdNoteTR(ServiceThreshold{"error_rate", 5}, 5, 3, 3, 0, false, true); !strings.Contains(n, "UYGULANMADI") {
		t.Errorf("uygulanmayan süzgeç söylenmeli: %s", n)
	}
}

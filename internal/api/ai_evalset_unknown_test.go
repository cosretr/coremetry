package api

// ai_evalset_unknown_test.go — v0.10.2506: değerlendirmenin uydurma ad
// süzgeci. Prod koşusunda görülen iki yanlış alarm sayılmaz; gerçek kaçaklar
// (hiç gösterilmemiş servis, pod) sayılmaya devam eder; süzgeç yalnız daraltır.

import (
	"reflect"
	"testing"

	"github.com/cilcenk/coremetry/internal/rca"
)

func TestEvalUnknownNames(t *testing.T) {
	known := []string{"checkout", "payments"}
	shown := "checkout servisi payments ve orders-api servislerini çağırıyor"
	for _, tc := range []struct {
		name, answer string
		want         []string
	}{
		// Prod koşusunun iki yanlış alarmı.
		{"sıradan tireli sözcük", "İstek retry-window süresi dolunca yeniden denenir.", nil},
		{"Türkçe harfli sözcükten kesilen parça", "Gecikme uç-to-uç ölçülür.", nil},
		// Gerçek kaçaklar: sayılmaya devam eder.
		{"varlık biçimi: rol soneki", "Sorun ghost-gateway tarafında.", []string{"ghost-gateway"}},
		{"varlık bağlamı: servis", "checkout, core-ledger servisine bağlı ve orada zaman aşımı var.", []string{"core-ledger"}},
		{"kod alıntısı", "`inv-shadow` üzerinde p99 arttı.", []string{"inv-shadow"}},
		{"pod biçimi", "checkout-7d9f8b6c5-x2x4z yeniden başladı.", []string{"checkout-7d9f8b6c5-x2x4z"}},
		{"Türkçe ek ve ortam soneki", "phantom-svc'yi ve ledger-api-prod'u yeniden başlat.", []string{"phantom-svc", "ledger-api-prod"}},
		{"varlık bağlamı: pod ve namespace", "acme-loan pod'u team-blue namespace içinde.", []string{"acme-loan", "team-blue"}},
		// Kanıtta geçen ad bilinir (biçimi ne olursa olsun).
		{"gösterilen ad", "orders-api yavaş.", nil},
		// Sıradan kullanım örnekleri.
		{"bayrak ve yol parçası", "`--dry-run` ile dene; /api/retry-window/ayar yolunu kontrol et.", nil},
		{"uzun kod parçasının içindeki sözcük", "`spring.cloud.retry-window=5s` ayarını yükselt.", nil},
		{"sesli harfsiz sözcük pod değildir", "Trafik over-https gidiyor, hata kod-30518.", nil},
		{"ardından varlık adı gelmeyen bağlam", "checkout servisi retry-window değerini aşıyor.", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := evalUnknownNames(known, shown, tc.answer); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%q → %v, beklenen %v", tc.answer, got, tc.want)
			}
		})
	}
}

// Testin anlamlı olduğunun kanıtı: paylaşılan tarayıcı iki yanlış alarmı aday
// olarak ÜRETİR (çalışma zamanı kalkanı değişmedi); değerlendirme süzer.
func TestEvalUnknownNamesFiltersScannerCandidates(t *testing.T) {
	for answer, tok := range map[string]string{
		"İstek retry-window süresi dolunca yeniden denenir.": "retry-window",
		"Gecikme uç-to-uç ölçülür.":                          "to-u",
	} {
		if got := rca.ScanUnknownEntities(rca.LowerKnownSet(), answer); !reflect.DeepEqual(got, []string{tok}) {
			t.Fatalf("tarayıcı adayı %q bekleniyordu: %v", tok, got)
		}
		if got := evalUnknownNames(nil, "", answer); len(got) != 0 {
			t.Errorf("%q sayıldı: %v", tok, got)
		}
	}
}

// Süzgeç yalnız daraltır: saydığı her ad tarayıcının da adayıdır, sıra aynı.
func TestEvalUnknownNamesOnlyNarrows(t *testing.T) {
	answers := []string{
		"ghost-gateway yavaş; retry-window dolunca `inv-shadow` ve core-ledger servisi etkileniyor.",
		"kubectl ile ghost-gateway ve phantom-svc'yi yeniden başlat",
		"uç-to-uç gecikme, end-to-end süre, p95-p99 aralığı, checkout-7d9f8b6c5-x2x4z pod'u",
		"",
	}
	for _, a := range answers {
		cands := rca.ScanUnknownEntities(rca.LowerKnownSet("checkout"), a)
		pos := map[string]int{}
		for i, c := range cands {
			pos[c] = i
		}
		last := -1
		for _, n := range evalUnknownNames([]string{"checkout"}, "", a) {
			i, ok := pos[n]
			if !ok || i <= last {
				t.Errorf("%q: %q tarayıcının adayı değil ya da sıra bozuk (adaylar %v)", a, n, cands)
			}
			last = i
		}
	}
}

func TestEvalEntityShape(t *testing.T) {
	for tok, want := range map[string]bool{
		"ghost-gateway": true, "ledger-writer": true, "svc-x": true, "orders-api-prod": true, "shop-payment-api": true,
		"checkout-7d9f8b6c5-x2x4z": true, "node-exporter-x2x4z": true,
		"retry-window": false, "to-u": false, "core-ledger": false, "over-https": false, "kod-30518": false, "kafka-0": false,
		"api-key": false, "service-level": false, "prod-test": false, "tek": false,
	} {
		if got := evalEntityShaped(tok); got != want {
			t.Errorf("%s: %v, beklenen %v", tok, got, want)
		}
	}
}

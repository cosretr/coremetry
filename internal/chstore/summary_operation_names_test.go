package chstore

// summary_operation_names_test.go — v0.10.657 (operatör, prod: Traces'te
// servis seçmeden operasyon kutusuna yazınca "Navigation: /logs?q=…" gibi
// satırlar geliyordu — "global arama gibi çalışıyor").
//
// Kök neden: /api/operation-names servissiz aramada TÜM servislerin
// operasyonlarını `name ILIKE %x%` ile buluyor ve ALFABETİK sıralıyordu.
// Coremetry'nin kendi tarayıcı öz-telemetrisi (coremetry-frontend) sayfa
// URL'lerini span adı olarak yayar; URL'nin içinde servis adı geçtiği için
// bunlar eşleşiyor ve büyük harfli "Navigation:" alfabede öne geçiyordu.
//
// SÖZLEŞME (saf operationNamesQuery):
//   1. Servis seçili değilse öz-telemetri servisleri dışlanır (servis
//      açıkça seçilince yine listelenir — dogfood bozulmaz).
//   2. Joker karakter yoksa ÖNEK eşleşmesi öne gelir, sonra alfabetik.
//   3. Joker varsa (pay*, *pay*, p?y) sıralama alfabetik kalır.
// Mutasyon (ölçüldü): NOT IN'i kaldırmak 1. testi, önek sıralamasını
// kaldırmak 2. testi düşürür.

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestOperationNamesQueryExcludesSelfTelemetryWhenUnscoped(t *testing.T) {
	wc, _ := operationNamesQuery("", "acme-mobile")
	sql := wc.sql()
	if !strings.Contains(sql, "service_name NOT IN") {
		t.Fatalf("servissiz aramada öz-telemetri dışlanmalı:\n%s", sql)
	}
	if !strings.Contains(sql, "name ILIKE ?") {
		t.Fatalf("ILIKE yüklemi kayboldu:\n%s", sql)
	}
	found := false
	for _, a := range wc.args {
		if s, ok := a.(string); ok && s == "%acme-mobile%" {
			found = true
		}
	}
	if !found {
		t.Fatalf("ILIKE argümanı %%acme-mobile%% olmalı: %v", wc.args)
	}
	// Servis seçiliyken dışlama YOK (dogfood: öz-telemetri açıkça seçilebilir).
	wc2, _ := operationNamesQuery("coremetry-frontend", "")
	if strings.Contains(wc2.sql(), "NOT IN") {
		t.Fatalf("servis seçiliyken dışlama olmamalı:\n%s", wc2.sql())
	}
}

func TestOperationNamesQueryPrefixFirstWithoutWildcard(t *testing.T) {
	_, order := operationNamesQuery("", "acme-mobile")
	if !strings.Contains(order, "startsWith(lowerUTF8(name)") || !strings.HasSuffix(strings.TrimSpace(order), ", name") {
		t.Fatalf("jokersiz aramada önek eşleşmesi öne gelmeli, sonra alfabetik: %q", order)
	}
	_, order2 := operationNamesQuery("", "pay*")
	if strings.Contains(order2, "startsWith") {
		t.Fatalf("jokerli aramada önek sıralaması olmamalı: %q", order2)
	}
	_, order3 := operationNamesQuery("svc", "")
	if strings.Contains(order3, "startsWith") {
		t.Fatalf("boş desende önek sıralaması olmamalı: %q", order3)
	}
}

// v0.10.667 — ham-span fallback'i MV yoluyla aynı sözleşmeyi taşır.
// Mutasyon (ölçüldü): plan'daki NOT IN'i kaldırmak bu testi düşürür.
func TestOperationNamesFallbackPlanMatchesMVPath(t *testing.T) {
	extra, args, orderBy, orderArg := operationNamesFallbackPlan("", "acme-mobile")
	if !strings.Contains(extra, "service_name NOT IN ?") || !strings.Contains(extra, "name ILIKE ?") {
		t.Fatalf("servissiz fallback: öz-telemetri dışı + ILIKE bekleniyor: %q", extra)
	}
	if len(args) != 2 || args[1] != "%acme-mobile%" {
		t.Fatalf("argümanlar (servis listesi, like): %v", args)
	}
	if !strings.HasPrefix(orderBy, "startsWith(lowerUTF8(name)") || orderArg == nil || *orderArg != "acme-mobile" {
		t.Fatalf("jokersiz: önek sıralaması + bind: %q %v", orderBy, orderArg)
	}
	_, pageQ := rawPickerSQLOrdered("name", extra, orderBy)
	if !strings.Contains(pageQ, "ORDER BY startsWith(lowerUTF8(name)") || !strings.Contains(pageQ, "NOT IN ?") {
		t.Fatalf("sayfa SQL'i planı taşımalı:\n%s", pageQ)
	}
	extra2, _, orderBy2, orderArg2 := operationNamesFallbackPlan("coremetry-frontend", "pay*")
	if strings.Contains(extra2, "NOT IN") || orderBy2 != "name" || orderArg2 != nil {
		t.Fatalf("servisli + jokerli: dışlama yok, alfabetik: %q %q", extra2, orderBy2)
	}
	// Eski imza korunur: servis seçicisi rawPickerSQL ile alfabetik kalır.
	_, svcPage := rawPickerSQL("service_name", "")
	if !strings.Contains(svcPage, "ORDER BY service_name") {
		t.Fatalf("rawPickerSQL varsayılanı kolon sıralaması: %s", svcPage)
	}
}

// Operatör 2026-12-18 (/traces): Operation kutusu seçili pencereye bağlı.
// Pencere yoksa / geçersizse WHERE eskisinin aynısı; pencereliyse time_bucket
// DateTime sınırı (alt sınır 5 dk kova başına inik, chDateTimeArg biçimi).
func TestOperationNamesWindowQuery(t *testing.T) {
	from := time.Date(2026, 12, 18, 9, 7, 42, 500, time.UTC)
	to := time.Date(2026, 12, 18, 12, 7, 42, 900, time.UTC)
	cases := []struct {
		name     string
		from, to time.Time
		wantSQL  string
		wantArgs []any
	}{
		{"no window", time.Time{}, time.Time{},
			"WHERE service_name = ? AND name ILIKE ?", []any{"login-api", "%login%"}},
		{"only from", from, time.Time{},
			"WHERE service_name = ? AND name ILIKE ?", []any{"login-api", "%login%"}},
		{"to before from", to, from,
			"WHERE service_name = ? AND name ILIKE ?", []any{"login-api", "%login%"}},
		{"window", from, to,
			"WHERE service_name = ? AND name ILIKE ? AND time_bucket >= toDateTime(?, 'UTC') AND time_bucket <= toDateTime(?, 'UTC')",
			[]any{"login-api", "%login%", "2026-12-18 09:05:00", "2026-12-18 12:07:42"}},
	}
	for _, c := range cases {
		wc, order := operationNamesWindowQuery("login-api", "login", c.from, c.to)
		if got := wc.sql(); got != c.wantSQL {
			t.Errorf("%s: sql\n got %s\nwant %s", c.name, got, c.wantSQL)
		}
		if fmt.Sprint(wc.args) != fmt.Sprint(c.wantArgs) {
			t.Errorf("%s: args got %v want %v", c.name, wc.args, c.wantArgs)
		}
		if !strings.Contains(order, "startsWith") {
			t.Errorf("%s: prefix ordering lost: %q", c.name, order)
		}
	}
}

package mcptools

// oracle_op_fallback_test.go — haftalık AI dışa aktarımı 2026-12-13: Oracle
// operasyon adı resolve_entity / resolve_business_code'da boş sonuç + çıkmaz
// ipucuyla bitiyordu (tur "bulamadım" dedi). Bu test o sınıfı kilitler:
// şekil tutan ad çözümleyiciye bir kez sorulur, tutmayan ada HİÇ sorulmaz.

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestApplyOracleOpFallback(t *testing.T) {
	const op = "ACME_ORDER_LOOKUP_SELECT_REST"
	exact := OracleOpResolution{Enabled: true, SpanKey: "FUNCTION_CODE", Matches: []OracleOpMatch{{Code: "SAMP01", SpanKey: "FUNCTION_CODE", Operation: op, Rows: 4}}, NearNames: []string{}}
	near := OracleOpResolution{Enabled: true, SpanKey: "FUNCTION_CODE", Matches: []OracleOpMatch{}, NearNames: []string{"ACME_ORDER_LOOKUP_CONTROL_REST"}}
	none := OracleOpResolution{Enabled: true, SpanKey: "FUNCTION_CODE", Matches: []OracleOpMatch{}, NearNames: []string{}}

	cases := []struct {
		name      string
		src       *fakeOracleOps
		text      string
		empty     bool
		wantOK    bool
		wantCalls int
		wantHint  string // ipucunda geçmesi gereken parça
	}{
		{"tam eşleşme: kodlar gövdeye girer", &fakeOracleOps{enabled: true, res: exact}, op, true, true, 1, "oracle_operation.codes"},
		{"baştaki/sondaki boşluk kırpılır", &fakeOracleOps{enabled: true, res: exact}, "  " + op + " ", true, true, 1, "oracle_operation.codes"},
		{"yalnız yakın adlar: bunu mu demek istediniz", &fakeOracleOps{enabled: true, res: near}, op, true, true, 1, "near_names"},
		{"hiçbir yerde yok: dürüst ipucu", &fakeOracleOps{enabled: true, res: none}, op, true, true, 1, "Oracle hata satırlarında da yok"},
		{"zayıf adaylar varken Oracle boş: gövde aynen kalır", &fakeOracleOps{enabled: true, res: none}, op, false, false, 1, ""},
		{"zayıf adaylar varken Oracle tam eşleşti: Oracle kazanır", &fakeOracleOps{enabled: true, res: exact}, op, false, true, 1, "oracle_operation.codes"},
		{"servis adı şekli: çözümleyiciye gidilmez", &fakeOracleOps{enabled: true, res: exact}, "acme-order-service", true, false, 0, ""},
		{"alt çizgisiz kod: çözümleyiciye gidilmez", &fakeOracleOps{enabled: true, res: exact}, "SAMP01", true, false, 0, ""},
		{"80 karakterden uzun ad: çözümleyiciye gidilmez", &fakeOracleOps{enabled: true, res: exact}, strings.Repeat("ACME_ORDER_", 8), true, false, 0, ""},
		{"Oracle kaynağı kapalı", &fakeOracleOps{enabled: false, res: exact}, op, true, false, 0, ""},
		{"çözümleyici hatası: gövde aynen kalır", &fakeOracleOps{enabled: true, err: errors.New("timeout")}, op, true, false, 1, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := map[string]any{"hint": "eski ipucu"}
			got := applyOracleOpFallback(context.Background(), c.src, res, c.text, c.empty)
			if got != c.wantOK || c.src.calls != c.wantCalls {
				t.Fatalf("işledi=%v (beklenen %v), çağrı=%d (beklenen %d)", got, c.wantOK, c.src.calls, c.wantCalls)
			}
			body, has := res[oracleOpFallbackKey].(map[string]any)
			if !c.wantOK {
				if has || res["hint"] != "eski ipucu" {
					t.Fatalf("gövde değişmemeliydi: %v", res)
				}
				return
			}
			if !has {
				t.Fatalf("oracle_operation alanı yok: %v", res)
			}
			if hint, _ := res["hint"].(string); !strings.Contains(hint, c.wantHint) {
				t.Fatalf("ipucu %q parçasını taşımalı: %q", c.wantHint, hint)
			}
			if body["name"] != strings.TrimSpace(c.text) {
				t.Fatalf("ad kırpılmış hâliyle taşınmalı: %v", body["name"])
			}
			if strings.ContainsAny(body["hint"].(string), "⟦⟧") {
				t.Fatalf("iç ipucunda toolset işareti kalmış: %q", body["hint"])
			}
		})
	}

	t.Run("kaynak nil", func(t *testing.T) {
		res := map[string]any{}
		if applyOracleOpFallback(context.Background(), nil, res, op, true) || len(res) != 0 {
			t.Fatalf("nil kaynakta gövde değişmemeli: %v", res)
		}
	})
	t.Run("tam eşleşmede kodlar", func(t *testing.T) {
		res := map[string]any{}
		applyOracleOpFallback(context.Background(), &fakeOracleOps{enabled: true, res: exact}, res, op, true)
		codes, _ := res[oracleOpFallbackKey].(map[string]any)["codes"].([]string)
		if len(codes) != 1 || codes[0] != "SAMP01" {
			t.Fatalf("kodlar: %v", codes)
		}
	})
}

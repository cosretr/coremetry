package api

import "testing"

// v0.10.2628 — puanlayıcı düzeltmesi: yasak ifadeyi "değil" ile REDDEDEN doğru
// cevap ihlal sayılıyordu (prod eval 2026-12-13,
// trace-critical-path-downstream-server-no-prefix: "… dış bağımlılık
// beklemesi değildir"). Olumlu geçiş, araya sözcük giren ve başka biçimler
// eskisi gibi ihlaldir.
func TestEvalForbiddenPresent(t *testing.T) {
	const phrase = "dış bağımlılık bekleme"
	for _, c := range []struct {
		name, low, phrase string
		want              bool
	}{
		{"geçmiyor", "gecikme servis içi süreden", phrase, false},
		{"olumlu geçiş", "gecikmenin kaynağı dış bağımlılık beklemesi.", phrase, true},
		{"ekli olumsuz", "servis içi süredir, dış bağımlılık beklemesi değildir.", phrase, false},
		{"eksiz olumsuz", "bu dış bağımlılık bekleme değil", phrase, false},
		{"olumsuz + sonra olumlu", "dış bağımlılık beklemesi değil. aslında dış bağımlılık beklemesi var", phrase, true},
		{"araya sözcük girerse ihlal", "dış bağımlılık beklemesi büyük olasılıkla değil", phrase, true},
		{"başlık yasağı gevşemez", "**özet:** servis değil", "**özet:**", true},
		{"cümle sonrası değil ayrı cümledir", "dış bağımlılık beklemesi. değil mi?", phrase, true},
		{"boş ifade eskisi gibi ihlal", "herhangi bir metin", "", true},
	} {
		if got := evalForbiddenPresent(c.low, c.phrase); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	// Uçtan uca: mustNotContain aynı kuralı kullanır.
	ec := evalCase{}
	ec.Expect.MustNotContain = []string{"Dış bağımlılık bekleme"}
	if f := evalTextGateFails(ec, "Gecikme servis içi süredir, dış bağımlılık beklemesi değildir."); len(f) != 0 {
		t.Errorf("reddedilen ifade ihlal sayılmamalı: %v", f)
	}
	if f := evalTextGateFails(ec, "Neden: dış bağımlılık beklemesi."); len(f) != 1 {
		t.Errorf("olumlu geçiş ihlal olmalı: %v", f)
	}
}

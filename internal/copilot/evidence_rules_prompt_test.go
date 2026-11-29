package copilot

// v0.10.2493 (C8) — kanıt disiplini eki: tek blok, ≤ 700 B, üç güven kademesi
// (K7 b), mevcut kurallarla çelişmeyen sözcükler; altın değer bilerek pinli.

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

const evidenceRulesGolden = "05b1bf30f95ba7d15de3584ebb8cbe9ecb8172b8533f814883ccef44fce9d544"

func TestEvidenceRulesAddendumShape(t *testing.T) {
	a := ChatEvidenceRulesAddendum()
	if n := len(a); n > 700 {
		t.Fatalf("ek %d bayt, tavan 700", n)
	}
	if strings.Count(a, "KANIT DİSİPLİNİ:") != 1 || !strings.HasPrefix(a, "\n") || !strings.HasSuffix(a, "\n") {
		t.Fatalf("tek blok, satır sınırlı olmalı: %q", a)
	}
	for _, w := range []string{"yüksek, orta ya da düşük", "iş reddi", "hata mesajını oku", "çağrılanın iç durumunun", "Boş sonuç bulgudur", "sinyal toplanmıyor", "pencerede veri yok", "süzgeç dar", "ikisini de yaz", "cümle içinde"} {
		if !strings.Contains(a, w) {
			t.Errorf("ek %q taşımıyor", w)
		}
	}
	// K8 a — anlatım kuralları değişmez: ek plan / ara cümle istemez.
	for _, w := range []string{"planı", "önce şunu", "ne yaptığını", "Kritik", "Spekülatif"} {
		if strings.Contains(a, w) {
			t.Errorf("ek %q içermemeli", w)
		}
	}
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(a))); got != evidenceRulesGolden {
		t.Fatalf("kanıt disiplini eki değişti (%s) — bilerek değiştiysen altın değeri yenile", got)
	}
}

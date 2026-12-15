package opamp

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestConfigMapHash(t *testing.T) {
	if ConfigMapHash(nil) != "" {
		t.Fatal("boş map boş hash vermeli")
	}
	m := map[string]ConfigFile{
		"60-service-a.yaml": {ContentType: "text/yaml", Body: []byte("b: 2\n")},
		"10-base-x.yaml":    {ContentType: "text/yaml", Body: []byte("a: 1\n")},
	}
	sum := sha256.Sum256([]byte("10-base-x.yaml\x00text/yaml\x00a: 1\n\x0060-service-a.yaml\x00text/yaml\x00b: 2\n\x00"))
	if got, want := ConfigMapHash(m), hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("hash = %s, beklenen %s (sözlük sırası)", got, want)
	}
	m2 := map[string]ConfigFile{"10-base-x.yaml": {ContentType: "text/yaml", Body: []byte("a: 1\n")}}
	if ConfigMapHash(m2) == ConfigMapHash(m) {
		t.Fatal("farklı map aynı hash")
	}
	// Ayraç: anahtar/gövde sınırı kaydırılınca hash değişmeli.
	a := map[string]ConfigFile{"k": {ContentType: "t", Body: []byte("xy")}}
	b := map[string]ConfigFile{"k": {ContentType: "tx", Body: []byte("y")}}
	if ConfigMapHash(a) == ConfigMapHash(b) {
		t.Fatal("ayraçsız birleştirme çakışması")
	}
}

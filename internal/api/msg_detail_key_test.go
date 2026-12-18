package api

import (
	"fmt"
	"strings"
	"testing"
)

// TestMsgDetailKeyNoColonCollision — 2026-12-18 (Messaging tur 1, M11).
// Eski `msg-detail:%s:%s:%s:…` biçiminde bu iki üçlü AYNI anahtara düşüyordu.
func TestMsgDetailKeyNoColonCollision(t *testing.T) {
	const bucket = "1000_2000"
	a := [3]string{"kafka", "broker-1:9092", "orders.created"}
	b := [3]string{"kafka", "broker-1", "9092:orders.created"}
	old := func(p [3]string) string {
		return fmt.Sprintf("msg-detail:%s:%s:%s:%t:%s", p[0], p[1], p[2], false, bucket)
	}
	if old(a) != old(b) {
		t.Fatal("tanık bozuk: eski biçimde iki üçlü çakışmalıydı")
	}
	ka := msgDetailKey(a[0], a[1], a[2], false, bucket)
	kb := msgDetailKey(b[0], b[1], b[2], false, bucket)
	if ka == kb {
		t.Errorf("iki farklı üçlü aynı anahtar: %s", ka)
	}
	// Boş alan da ayrışır (system "kafka:x" + cluster "" ↔ "kafka" + "x").
	if msgDetailKey("kafka:x", "", "d", false, bucket) == msgDetailKey("kafka", "x", "d", false, bucket) {
		t.Error("alan sınırı kayması çakıştı")
	}
	// assumedCluster ve kova anahtarda.
	if msgDetailKey(a[0], a[1], a[2], true, bucket) == ka {
		t.Error("assumedCluster anahtarda değil")
	}
	if msgDetailKey(a[0], a[1], a[2], false, "1000_3000") == ka {
		t.Error("kova anahtarda değil")
	}
	// Ham operatör verisi anahtara sızmaz.
	if strings.Contains(ka, "orders.created") || !strings.HasPrefix(ka, "msg-detail:v2:") {
		t.Errorf("beklenmeyen biçim: %s", ka)
	}
}

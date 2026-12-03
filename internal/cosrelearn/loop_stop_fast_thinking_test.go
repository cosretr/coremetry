package cosrelearn

// v0.10.2499 — fast_thinking yalnız karar varken. v0.10.2532: listesiz
// künyede son anahtar; listeler (stuck skills sel misses) ondan sonra gelir.

import (
	"strings"
	"testing"
)

func TestLoopStopDetailFastThinkingLast(t *testing.T) {
	base := LoopShape{Stop: "stop", Rounds: 2, Calls: 1, Tools: 12, SchemaBytes: 900, Tier: "simple",
		StructRounds: 1, NocallRounds: 1, LoopFirst: true}
	plain := LoopStopDetail(base)
	if strings.Contains(plain, "fast_thinking") {
		t.Fatalf("karar yokken anahtar yazıldı: %q", plain)
	}
	for _, v := range []string{"1", "0"} {
		l := base
		l.FastThinking = v
		d := LoopStopDetail(l)
		if d != plain+" fast_thinking="+v {
			t.Fatalf("anahtar en sonda ve tek fark olmalı: %q", d)
		}
		if got := ParseLoopStopDetail(d); got != l {
			t.Fatalf("gidiş-dönüş: %+v, beklenen %+v", got, l)
		}
	}
	// Kapalı küme: bilinmeyen değer yazılmaz / okunmaz.
	l := base
	l.FastThinking = "evet"
	if LoopStopDetail(l) != plain || ParseLoopStopDetail(plain+" fast_thinking=evet").FastThinking != "" {
		t.Fatal("kapalı küme dışı değer kabul edildi")
	}
}

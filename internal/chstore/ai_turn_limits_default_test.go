package chstore

import "testing"

// Operatör 2026-12-19: kayıtlı ayar yoksa kişi başı soru sınırı uygulanmaz;
// kaydedilmiş blob kendi değerini korur.
func TestAITurnLimitsDefaultOff(t *testing.T) {
	got, ok := parseAITurnLimits(nil)
	if !ok || !got.Disabled {
		t.Fatalf("boş blob: sınır kapalı olmalı, got %+v ok=%v", got, ok)
	}
	if got.PerHour != DefaultTurnsPerHour || got.PerDay != DefaultTurnsPerDay {
		t.Fatalf("boş blob: açılırsa kullanılacak sayılar dolu olmalı, got %+v", got)
	}
	saved, ok := parseAITurnLimits([]byte(`{"perHour":20,"perDay":100}`))
	if !ok || saved.Disabled || saved.PerHour != 20 {
		t.Fatalf("kayıtlı blob değerini korumalı, got %+v", saved)
	}
	if on, _ := parseAITurnLimits([]byte(`{"disabled":true}`)); !on.Disabled {
		t.Fatalf("kayıtlı kapalı blob kapalı kalmalı, got %+v", on)
	}
}

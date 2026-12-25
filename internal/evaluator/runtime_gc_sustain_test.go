package evaluator

import (
	"testing"
	"time"
)

// Bir tik eşiği geçip düşen duraklama Problem açmaz; süren ihlal açar.
func TestGCSustained(t *testing.T) {
	t0 := time.Date(2026, 12, 24, 5, 51, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	since := map[string]gcBreach{}
	const gap = 3 * time.Minute

	for m := 0; m < 5; m++ {
		if gcSustained(since, "a", true, false, at(m), 5, gap) {
			t.Fatalf("5 dakika dolmadan açılmamalı (dk %d)", m)
		}
	}
	if !gcSustained(since, "a", true, false, at(5), 5, gap) {
		t.Fatal("5 dakika süren ihlal açmalı")
	}
	// Araya giren temiz tik saati sıfırlar.
	gcSustained(since, "b", true, false, at(0), 5, gap)
	gcSustained(since, "b", false, false, at(3), 5, gap)
	if gcSustained(since, "b", true, false, at(6), 5, gap) {
		t.Fatal("kesintili ihlal baştan sayılmalı")
	}
	// Örneği kesilen pod'un saati de sıfırlanır.
	pruneGCSince(since, map[string]bool{})
	if len(since) != 0 {
		t.Fatalf("görülmeyen pod silinmeli: %v", since)
	}
	// Açık Problem beklemeden tazelenir, kapanış gecikmez; 1 = eski davranış.
	if !gcSustained(since, "c", true, true, at(0), 5, gap) || gcSustained(since, "c", false, true, at(1), 5, gap) {
		t.Fatal("açık Problem'in tazelenmesi ve kapanışı kapıya girmemeli")
	}
	if !gcSustained(since, "d", true, false, at(0), 1, gap) {
		t.Fatal("1 = ilk tikte aç")
	}
	// Lider değişimi / VM kesintisi: uzun boşluktan sonra eski başlangıç sayılmaz;
	// tek atlanan tik saati bozmaz.
	gcSustained(since, "e", true, false, at(0), 5, gap)
	if gcSustained(since, "e", true, false, at(120), 5, gap) {
		t.Fatal("boşluktan sonraki ilk ihlal tiki açmamalı")
	}
	for _, m := range []int{0, 1, 3, 4} {
		gcSustained(since, "f", true, false, at(m), 5, gap)
	}
	if !gcSustained(since, "f", true, false, at(5), 5, gap) {
		t.Fatal("tek atlanan tik saati sıfırlamamalı")
	}
}

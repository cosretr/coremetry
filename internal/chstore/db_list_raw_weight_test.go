package chstore

import (
	"strings"
	"testing"
)

// TestDBListRawWeighted — 2026-12-18 (Databases tur 1, D6): env seçiliyken
// /databases ham spans okur. MV yolu gibi sampling ağırlığını uygular ve üst
// sınırı yarı açık tutar (`time < ?`, MV'nin `time_bucket < to`'su gibi).
func TestDBListRawWeighted(t *testing.T) {
	for name, sql := range map[string]string{"rows": dbListRawSQL, "callers": dbListRawCallersSQL} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(sql, "time >= ? AND time < ?") || strings.Contains(sql, "time <= ?") {
				t.Fatalf("üst sınır yarı açık değil:\n%s", sql)
			}
			if weighRawSQLWith(false, sql) != sql {
				t.Fatal("ağırlık kapalıyken SQL değişti")
			}
			w := weighRawSQLWith(true, sql)
			for _, bare := range []string{"count()", "countIf(", "sum(duration)", "quantilesTDigest("} {
				if strings.Contains(w, bare) {
					t.Errorf("ağırlıksız %q kaldı:\n%s", bare, w)
				}
			}
			if countPlaceholders(w) != countPlaceholders(sql) {
				t.Errorf("bağ sayısı değişti")
			}
		})
	}
	w := weighRawSQLWith(true, dbListRawSQL)
	if !strings.Contains(w, "quantilesTDigestWeighted(0.5, 0.95, 0.99)(duration, "+rawWeightUInt+")") {
		t.Fatalf("quantile ağırlıklı değil:\n%s", w)
	}
}

// TestWeighRawQuantilesTDigest — çok seviyeli quantilesTDigest(...)(duration)
// da ağırlıklı ikizine döner; -State biçimi (kendi kuralı) dokunulmaz.
func TestWeighRawQuantilesTDigest(t *testing.T) {
	got := weighRawSQLWith(true, "arrayElement(quantilesTDigest(0.5, 0.99)(duration), 1)")
	if got != "arrayElement(quantilesTDigestWeighted(0.5, 0.99)(duration, "+rawWeightUInt+"), 1)" {
		t.Fatalf("got %s", got)
	}
	st := weighRawSQLWith(true, "quantilesTDigestState(0.5, 0.99)(duration) AS q")
	if strings.Contains(st, "quantilesTDigestWeighted(") || !strings.Contains(st, "quantilesTDigestWeightedState(") {
		t.Fatalf("state biçimi: %s", st)
	}
}

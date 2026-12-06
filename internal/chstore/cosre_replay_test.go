package chstore

import (
	"context"
	"strings"
	"testing"
	"time"
)

// replay dilim 1 — env / range_s / range_to_ms: bayrak kapalıyken INSERT
// kolonları anmaz; açıkken EN SON üç kolon ve üç arg (sıra env, range_s,
// range_to_ms); kolon sayısı argüman sayısına eşit. ALTER'lar alters
// diliminde, DEFAULT'lu (Nullable yok), kolon varken gitmez.
func TestCosreInteractionScopeColumns(t *testing.T) {
	r := CosreInteraction{AnomalyID: "ml:abc", Env: "uat", RangeS: 3600, RangeToMs: 1700000000000}
	off := cosreInteractionCols{Anomaly: true}
	if s := cosreInteractionsInsertSQL(off); strings.Contains(s, "range_s") || strings.Contains(s, ", env") {
		t.Fatal("bayrak kapalıyken kapsam kolonları anılmamalı")
	}
	on := cosreInteractionCols{Evidence: true, Toolset: true, Blocks: true, Verify: true, Anomaly: true, Scope: true}
	sql := cosreInteractionsInsertSQL(on)
	args := cosreInteractionArgs(r, on)
	if !strings.HasSuffix(strings.TrimSuffix(sql, ")"), ", anomaly_id, env, range_s, range_to_ms") {
		t.Fatalf("kapsam kolonları sonda olmalı: %s", sql)
	}
	n := len(args)
	if args[n-3] != "uat" || args[n-2] != uint32(3600) || args[n-1] != int64(1700000000000) || args[n-4] != "ml:abc" {
		t.Fatalf("son argümanlar: %v", args[n-4:])
	}
	if cols := strings.Count(sql[strings.Index(sql, "(")+1:], ",") + 1; cols != n {
		t.Fatalf("kolon %d, argüman %d", cols, n)
	}
	want := map[string]string{"env": "String DEFAULT ''", "range_s": "UInt32 DEFAULT 0", "range_to_ms": "Int64 DEFAULT 0"}
	var mine []string
	for _, q := range migrateDDLSlice(t, "alters") {
		if tbl, col, ok := ddlAddsColumn(q); ok && tbl == "cosre_interactions" && want[col] != "" {
			if !strings.Contains(q, want[col]) || strings.Contains(q, "Nullable") {
				t.Errorf("%s tip/DEFAULT: %s", col, q)
			}
			mine = append(mine, q)
		}
	}
	if len(mine) != 3 {
		t.Fatalf("alters diliminde %d kapsam ALTER'ı (beklenen 3)", len(mine))
	}
	have := map[string]bool{"cosre_interactions.env": true, "cosre_interactions.range_s": true, "cosre_interactions.range_to_ms": true}
	if send, skipped := planAlterDDL(mine, have); len(send) != 0 || skipped != 3 {
		t.Error("kolon varken ALTER gitmemeli (idempotent)")
	}
	if !strings.Contains(readFileT(t, "ddl_defer.go"), "!CosreInteractionsScopeCol()") {
		t.Error("ertelenen DDL sonrası yeniden probe kapsam bayrağına bakmalı (küme kipi)")
	}
}

// replay dilim 1 — okumalar sınırlı: zaman sınırları açık UTC sarmalı
// (toDateTime64(?, 3, 'UTC')), literal IN (?), alt sorgu yok, LIMIT +
// max_execution_time; kapsam kolonları yalnız bayrak açıkken seçilir.
func TestCosreReplaySQLBounded(t *testing.T) {
	for name, q := range map[string]string{
		"turns":      cosreReplayTurnsSQL(false),
		"turnsScope": cosreReplayTurnsSQL(true),
		"conv":       cosreReplayConvSQL,
	} {
		for _, want := range []string{
			"FROM cosre_interactions",
			"created_at >= toDateTime64(?, 3, 'UTC')",
			"created_at <  toDateTime64(?, 3, 'UTC')",
			" IN (?)",
			"LIMIT ?",
			"max_execution_time",
		} {
			if !strings.Contains(q, want) {
				t.Errorf("%s: %q yok:\n%s", name, want, q)
			}
		}
		if strings.Contains(strings.ToUpper(q), "IN (SELECT") || strings.Count(q, "?") != 4 {
			t.Errorf("%s: alt sorgu yok, 4 bind: %s", name, q)
		}
	}
	if strings.Contains(cosreReplayTurnsSQL(false), "range_s") || !strings.Contains(cosreReplayTurnsSQL(true), "env, range_s, range_to_ms") {
		t.Error("kapsam kolonları yalnız bayrakla")
	}
	for _, col := range []string{"tool_args", "tool_output", "tool_bytes", "tool_origin", "tool_error"} {
		if !strings.Contains(cosreReplayTurnsSQL(false), col) {
			t.Errorf("tur okuması %s taşımalı", col)
		}
	}
	var nilStore *Store
	from, to := time.Unix(0, 0), time.Unix(10, 0)
	if rows, err := nilStore.CosreReplayTurns(context.Background(), []string{"x"}, from, to); err != nil || len(rows) != 0 {
		t.Errorf("nil store: %v %v", rows, err)
	}
	if rows, err := nilStore.CosreReplayConversations(context.Background(), []string{"c"}, from, to); err != nil || len(rows) != 0 {
		t.Errorf("nil store: %v %v", rows, err)
	}
}

// replay dilim 1 — paralel tool dizileri satıra hizalı açılır (kısa dizi
// eksik alanı sıfır bırakır, panik yok).
func TestCosreReplayToolsOf(t *testing.T) {
	got := cosreReplayToolsOf([]string{"a", "b"}, []string{"", "guided"}, []string{`{"x":1}`}, []uint8{1, 0},
		[]string{"", "boom"}, []uint32{12, 0}, []string{"out"})
	if len(got) != 2 || got[0].Name != "a" || got[0].Args != `{"x":1}` || !got[0].OK || got[0].Bytes != 12 || got[0].Output != "out" {
		t.Fatalf("ilk araç: %+v", got[0])
	}
	if got[1].Origin != "guided" || got[1].OK || got[1].Error != "boom" || got[1].Args != "" || got[1].Output != "" {
		t.Fatalf("ikinci araç: %+v", got[1])
	}
}

// replay dilim 2 (v0.10.2581) — gürültü havuzu okuması sınırlı ve
// deterministik: açık UTC sınırları, toplam sıra, LIMIT + max_execution_time,
// alt sorgu yok; nil store / boş pencere / limit 0 okumaz.
func TestCosreReplayNoisePoolSQL(t *testing.T) {
	q := cosreReplayNoisePoolSQL
	for _, want := range []string{
		"FROM cosre_interactions",
		"created_at >= toDateTime64(?, 3, 'UTC')",
		"created_at <  toDateTime64(?, 3, 'UTC')",
		"notEmpty(tool_name)",
		"ORDER BY created_at DESC, exchange_id",
		"LIMIT ?",
		"max_execution_time",
		"tool_output",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("%q yok:\n%s", want, q)
		}
	}
	if strings.Contains(strings.ToUpper(q), "IN (SELECT") || strings.Count(q, "?") != 3 {
		t.Errorf("alt sorgu yok, 3 bind: %s", q)
	}
	var nilStore *Store
	from, to := time.Unix(0, 0), time.Unix(10, 0)
	if rows, err := nilStore.CosreReplayNoisePool(context.Background(), from, to, 10); err != nil || len(rows) != 0 {
		t.Errorf("nil store: %v %v", rows, err)
	}
}

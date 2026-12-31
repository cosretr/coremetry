//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestCHSmokeMVLiveTTL — v1.0.33, GERÇEK iki replikalı küme (CI tek düğüm:
// atlanır). Saklama süresi değiştirilmiş bir MV bir host'ta kaybolunca hem
// açılış yolu (execDDL) hem "Yeniden kur" (rebuildMVOnConn) onu geri kurar;
// düzeltmeden önce ikisi de kod 342 (METADATA_MISMATCH) alıyordu.
//
//	CH_SMOKE_ADDR=<1. düğüm> CH_SMOKE_ADDR2=<2. düğüm> CH_SMOKE_CLUSTER=<ad>
func TestCHSmokeMVLiveTTL(t *testing.T) {
	addr2 := os.Getenv("CH_SMOKE_ADDR2")
	if addr2 == "" || os.Getenv("CH_SMOKE_CLUSTER") == "" {
		t.Skip("CH_SMOKE_ADDR2 / CH_SMOKE_CLUSTER verilmedi — iki replikalı küme gerekir")
	}
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	node2, err := st.shardConn(ctx, addr2)
	if err != nil {
		t.Fatalf("2. düğüm: %v", err)
	}

	st.applyTraceMVTTL(ctx, "8d", false)
	for _, mv := range spansRetentionMVs() {
		storage := st.mvStorageName(mv)
		check := func(step string) {
			t.Helper()
			inners := st.mvInnerTablesCluster(ctx, storage)
			creates, err := st.createQueriesEverywhere(ctx, inners)
			if err != nil {
				t.Fatalf("%s %s: %v", mv, step, err)
			}
			n := 0
			for _, list := range creates {
				for _, c := range list {
					n++
					if !strings.Contains(tableTTLFromCreate(c), "toIntervalDay(8)") {
						t.Errorf("%s %s: TTL %q", mv, step, tableTTLFromCreate(c))
					}
				}
			}
			if n != 2 {
				t.Errorf("%s %s: iç tablo %d host'ta (2 beklenir)", mv, step, n)
			}
		}
		drop := func() {
			t.Helper()
			if err := node2.Exec(ctx, "DROP TABLE IF EXISTS `"+storage+"` SYNC"); err != nil {
				t.Fatalf("%s: %v", mv, err)
			}
		}
		drop()
		if err := st.execDDL(ctx, st.liveMVDDL(mv)); err != nil {
			t.Errorf("%s açılış yolu: %v", mv, err)
			continue
		}
		check("açılış")
		drop()
		if _, err := st.rebuildMVOnConn(ctx, node2, storage, mv, mvPeerIDs{}); err != nil {
			t.Errorf("%s yeniden kur: %v", mv, err)
			continue
		}
		check("yeniden kur")
	}
}

// TestCHSmokeMVPeerColumns — v1.0.34, aynı iki replikalı küme. Kolon TTL'i ya
// da ağırlık kolonları iç tabloda sonradan değişmiş her MV bir host'ta
// kaybolunca geri kurulur (önce kod 122), eşle aynı kolonları taşır ve o
// host'a yazılan span'i toplar.
func TestCHSmokeMVPeerColumns(t *testing.T) {
	addr2 := os.Getenv("CH_SMOKE_ADDR2")
	if addr2 == "" || os.Getenv("CH_SMOKE_CLUSTER") == "" {
		t.Skip("CH_SMOKE_ADDR2 / CH_SMOKE_CLUSTER verilmedi — iki replikalı küme gerekir")
	}
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	node2, err := st.shardConn(ctx, addr2)
	if err != nil {
		t.Fatalf("2. düğüm: %v", err)
	}
	exec := func(err error, what string) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	lose := func(mv string) {
		t.Helper()
		exec(node2.Exec(ctx, "DROP TABLE IF EXISTS `"+st.mvStorageName(mv)+"` SYNC"), mv)
	}
	same := func(tag, mv string) {
		t.Helper()
		inners := st.mvInnerTablesCluster(ctx, st.mvStorageName(mv))
		creates, err := st.createQueriesEverywhere(ctx, inners)
		exec(err, mv)
		var all []string
		for _, l := range creates {
			all = append(all, l...)
		}
		if len(all) != 2 || commonColumnList(all) == "" {
			t.Errorf("%s %s: iç tablo %d host'ta, kolonlar aynı=%v", tag, mv, len(all), commonColumnList(all) != "")
		}
	}

	st.applyExemplarColTTL(ctx, "8d", nil)
	for _, d := range canonicalMVs() {
		mv := mvNameFromDDL(d)
		if reMVWithTO.MatchString(d) {
			continue
		}
		lose(mv)
		if err := st.execDDL(ctx, st.liveMVDDL(mv)); err != nil {
			t.Errorf("%s açılış yolu: %.400s", mv, err)
			continue
		}
		same("açılış", mv)
	}
	for _, mv := range exemplarStateMVs {
		lose(mv)
		if _, err := st.rebuildMVOnConn(ctx, node2, st.mvStorageName(mv), mv, mvPeerIDs{}); err != nil {
			t.Errorf("%s yeniden kur: %.400s", mv, err)
			continue
		}
		same("yeniden kur", mv)
	}

	// Eş ağırlıksız, sonra yerinde ağırlıklı (w_* sona eklenir, CODEC'li).
	const mv = "outbound_summary_5m"
	for _, tag := range []string{"eş ağırlıksız", "eş yerinde ağırlıklı"} {
		// İki host'ta da düşür: ağırlık göçü iç tablo uuid'leri aynıyken koşar.
		lose(mv)
		exec(st.dropCombinedMV(ctx, st.mvStorageName(mv)), "drop")
		exec(st.execDDL(ctx, canonicalMVDDL(mv)), "ağırlıksız kurulum")
		if tag == "eş yerinde ağırlıklı" {
			if ok, _, err := st.migrateWeightedMV(ctx, mv); err != nil || !ok {
				t.Fatalf("ağırlık göçü: %v %v", ok, err)
			}
		}
		lose(mv)
		if err := st.execDDL(ctx, st.liveMVDDL(mv)); err != nil {
			t.Errorf("%s: %.400s", tag, err)
			continue
		}
		same(tag, mv)
	}

	// Yeniden kurulan MV'ler 2. düğüme yazılan span'i toplar.
	svc := fmt.Sprintf("smoke-peercols-%d", time.Now().UnixNano())
	exec(node2.Exec(ctx, fmt.Sprintf(`INSERT INTO spans_local (trace_id, span_id, name, service_name, kind, time, duration,
		status_code, attr_keys, attr_values) SELECT concat('%[1]s', toString(number)), toString(number), 'call', '%[1]s', 'client',
		now64(9), 1000, 'ok', ['server.address'], ['x.vendor.test'] FROM numbers(7)`, svc)), "span")
	for tbl, col := range map[string]string{"spanmetrics_1m_local": "calls_state", "outbound_summary_5m_local": "span_count_state"} {
		var n uint64
		exec(node2.QueryRow(ctx, fmt.Sprintf("SELECT countMerge(%s) FROM %s WHERE service_name = ?", col, tbl), svc).Scan(&n), tbl)
		if n != 7 {
			t.Errorf("%s: %d çağrı (7 beklenir)", tbl, n)
		}
	}
	var w float64
	exec(node2.QueryRow(ctx, "SELECT sumMerge(w_span_count_state) FROM outbound_summary_5m_local WHERE service_name = ?", svc).Scan(&w), "ağırlık")
	if w != 7 {
		t.Errorf("ağırlıklı çağrı %v (7 beklenir)", w)
	}
}

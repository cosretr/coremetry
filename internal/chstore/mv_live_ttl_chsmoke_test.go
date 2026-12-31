//go:build chsmoke

package chstore

import (
	"context"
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

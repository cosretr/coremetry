//go:build chsmoke

// trace_absence.go'nun gerçek ClickHouse duman testi: kapsama işareti sorgusu,
// üst sınırlı kademe, taze kuyruk ve "yalnız tablodan eski dilim" okuması.
package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestCHSmokeTraceAbsence(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// 1) Kapsama işareti: MV boot DDL'iyle az önce kuruldu.
	since, ok := st.traceIDTsSince(ctx)
	if !ok || since.After(now.Add(time.Minute)) || since.Before(now.Add(-365*24*time.Hour)) {
		t.Fatalf("traceIDTsSince = %v %v", since, ok)
	}

	// 2) Hiç yazılmamış trace: arama ıska (hata değil).
	base := fmt.Sprintf("smoke-absence-%d", now.UnixNano())
	if _, _, s := st.traceIDTsLookup(ctx, base+"-none"); s != idtsMiss {
		t.Fatalf("yazılmamış trace ıska olmalı: %v", s)
	}

	// 3) "Tablodan eski" trace (3 gün önce) ve taze trace: span'ler yazılır,
	// MV satırları silinir (MV kurulmadan önce yazılmış / henüz çoğalmamış).
	inner, ok := st.mvInnerTable(ctx, traceIDTsMV)
	if !ok {
		t.Fatal("trace_id_ts iç tablosu çözülemedi")
	}
	oldID, freshID := base+"-old", base+"-fresh"
	oldAt := now.Add(-3 * 24 * time.Hour)
	for id, at := range map[string]time.Time{oldID: oldAt, freshID: now.Add(-10 * time.Second)} {
		if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, service_name, name, time, duration) VALUES (?, ?, 'smoke-absence', 'op', ?, 1000)`,
			id, "s1", at); err != nil {
			t.Fatal(err)
		}
		if _, _, s := st.traceIDTsLookup(ctx, id); s == idtsMiss {
			t.Fatalf("%s: MV satırı yazılmış olmalı", id)
		}
	}
	if err := st.conn.Exec(ctx, "ALTER TABLE `"+inner+"` DELETE WHERE trace_id IN (?, ?) SETTINGS mutations_sync = 2", oldID, freshID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{oldID, freshID} {
		if _, _, s := st.traceIDTsLookup(ctx, id); s != idtsMiss {
			t.Fatalf("%s: silindikten sonra ıska olmalı: %v", id, s)
		}
	}

	// 3b) Tüm replika doğrulaması: sunucuda kendini gösteren tek host'lu bir
	// küme tanımı varsa (resmi imajın `default` kümesi) sorgu biçimi gerçek
	// CH'de koşar: silinmiş kimlik 0, MV satırı duran kimlik ≥ 1.
	var self string
	_ = st.conn.QueryRow(ctx, "SELECT cluster FROM system.clusters GROUP BY cluster HAVING count() = 1 AND min(is_local) = 1 ORDER BY cluster LIMIT 1").Scan(&self)
	if self == "" {
		t.Log("tek host'lu yerel küme tanımı yok — tüm replika sorgusu koşmadı")
	} else {
		keptID := base + "-kept"
		if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, service_name, name, time, duration) VALUES (?, 's1', 'smoke-absence', 'op', ?, 1000)`, keptID, now.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
		for id, wantRows := range map[string]bool{oldID: false, keptID: true} {
			var n uint64
			if err := st.conn.QueryRow(ctx, traceIDTsAllReplicasSQL(self, "default", traceIDTsMV), id).Scan(&n); err != nil || (n > 0) != wantRows {
				t.Errorf("tüm replika sorgusu (%s küme, %s): %d satır, hata %v", self, id, n, err)
			}
		}
	}

	covers, misses := now.Add(-2*24*time.Hour), now.Add(-4*24*time.Hour) // eski trace'i içeren / dışlayan sınır
	beyond := now.Add(-40 * 24 * time.Hour)                              // saklama tabanından eski

	// 4) Kademe: üst sınırlı sorgu gerçek CH'de koşar.
	if lo, hi, ok := st.traceWindowCascade(ctx, oldID, covers); !ok || oldAt.Before(lo) || oldAt.After(hi) {
		t.Errorf("eski trace sınırın altında bulunmalı: %v %v %v", lo, hi, ok)
	}
	if _, _, ok := st.traceWindowCascade(ctx, oldID, misses); ok {
		t.Error("sınırdan yeni trace kademede aranmamalı")
	}
	if _, _, ok := st.traceWindowCascade(ctx, freshID, beyond); !ok {
		t.Error("taze trace kademenin taze kuyruk probunda bulunmalı")
	}
	if _, _, ok := st.traceWindowCascade(ctx, base+"-none", beyond); ok {
		t.Error("yazılmamış trace bulunmamalı")
	}

	// 5) Penceresiz okuma.
	for _, c := range []struct {
		name      string
		id        string
		olderThan time.Time
		want      int
	}{
		{"eski dilim taranır", oldID, covers, 1},
		{"sınırdan yeni span okunmaz", oldID, misses, 0},
		{"tablo tabanı kapsıyor: eski tarama yok", oldID, beyond, 0},
		{"taze kuyruk her zaman okunur", freshID, beyond, 1},
		{"taze kuyruk + eski dilim", freshID, covers, 1},
		{"yazılmamış trace: boş, hatasız", base + "-none", covers, 0},
		{"sınır yok: eski davranış", oldID, time.Time{}, 1},
	} {
		r, err := st.readTraceUnknown(ctx, c.id, c.olderThan)
		if err != nil || len(r.Spans) != c.want {
			t.Errorf("%s: %d span, hata %v (beklenen %d)", c.name, len(r.Spans), err, c.want)
		}
	}

	// 6) Uçtan uca, kapsama işareti 2 gün önceye sabitlenmiş.
	st.idtsSince.mu.Lock()
	st.idtsSince.at, st.idtsSince.since, st.idtsSince.ok = time.Now(), covers.Add(-traceIDTsAbsentSlack), true
	st.idtsSince.mu.Unlock()
	for id, want := range map[string]int{oldID: 1, freshID: 1, base + "-none": 0} {
		r, err := st.GetTraceRead(ctx, id)
		if err != nil || len(r.Spans) != want {
			t.Errorf("GetTraceRead(%s): %d span, hata %v (beklenen %d)", id, len(r.Spans), err, want)
		}
		r, err = st.GetTraceNearRead(ctx, id, now.Add(-24*time.Hour))
		if err != nil || len(r.Spans) != want {
			t.Errorf("GetTraceNearRead(%s): %d span, hata %v (beklenen %d)", id, len(r.Spans), err, want)
		}
		r, err = st.GetTracePage(ctx, id, TraceCursor{})
		if err != nil || len(r.Spans) != want {
			t.Errorf("GetTracePage(%s): %d span, hata %v (beklenen %d)", id, len(r.Spans), err, want)
		}
	}
}

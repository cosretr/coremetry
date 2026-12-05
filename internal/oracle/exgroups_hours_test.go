package oracle

// exgroups_hours_test.go — olağan saat (operatör 2026-12-05: Oracle P1 ani
// artış da ister; uzun süredir akan durgun grup P2). Sözleşme:
//   - kırılım 25 saatlik saatlik toplam tutar (Hours), Slots ile aynı
//     turda budanır; eski blob (Hours / HoursFrom yok) sorunsuz yüklenir;
//   - TypicalHour = son saat HARİÇ önceki 24 saatin saatlik toplamlarının
//     medyanı; yalnız blob'un kapsadığı (HoursFrom sonrası) tam saatler
//     "bilinen" sayılır, değeri olmayan bilinen saat 0'dır.

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestTypicalHour(t *testing.T) {
	end := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	lastStart := end.Add(-time.Hour)
	hours := func(n int, w uint64) map[int64]uint64 {
		m := map[int64]uint64{}
		for i := 1; i <= n; i++ {
			m[lastStart.Add(-time.Duration(i)*time.Hour).Unix()] = w
		}
		return m
	}
	long := end.Add(-48 * time.Hour).Unix()
	cases := []struct {
		name      string
		b         *ExGroupBreakdown
		hoursFrom int64
		endNs     int64
		typ       uint64
		known     int
	}{
		{"24 sa durgun 100 → 100", &ExGroupBreakdown{Hours: hours(24, 100)}, long, end.UnixNano(), 100, 24},
		{"son saat sayılmaz", &ExGroupBreakdown{Hours: func() map[int64]uint64 {
			m := hours(24, 100)
			m[lastStart.Unix()] = 5000
			return m
		}()}, long, end.UnixNano(), 100, 24},
		{"25. saat sayılmaz", &ExGroupBreakdown{Hours: func() map[int64]uint64 {
			m := hours(24, 100)
			m[lastStart.Add(-25*time.Hour).Unix()] = 1
			return m
		}()}, long, end.UnixNano(), 100, 24},
		{"bilinen boş saat 0 → medyan 0", &ExGroupBreakdown{Hours: hours(10, 100)}, long, end.UnixNano(), 0, 24},
		{"kapsam 4 sa → 4 bilinen", &ExGroupBreakdown{Hours: hours(24, 100)}, lastStart.Add(-4 * time.Hour).Unix(), end.UnixNano(), 100, 4},
		{"eski blob (HoursFrom 0) → bilinmez", &ExGroupBreakdown{Hours: hours(24, 100)}, 0, end.UnixNano(), 0, 0},
		{"nil kırılım: kapsam varsa 0'lar bilinir", nil, long, end.UnixNano(), 0, 24},
		{"hizasız uç: 23 tam saat", &ExGroupBreakdown{Hours: hours(24, 100)}, long, end.Add(30 * time.Minute).UnixNano(), 100, 23},
		{"çift sayıda: iki ortanın ortalaması", &ExGroupBreakdown{Hours: map[int64]uint64{
			lastStart.Add(-1 * time.Hour).Unix(): 10, lastStart.Add(-2 * time.Hour).Unix(): 20,
			lastStart.Add(-3 * time.Hour).Unix(): 40, lastStart.Add(-4 * time.Hour).Unix(): 1000,
		}}, lastStart.Add(-4 * time.Hour).Unix(), end.UnixNano(), 30, 4},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			typ, known := TypicalHour(c.b, c.hoursFrom, c.endNs)
			if typ != c.typ || known != c.known {
				t.Fatalf("TypicalHour = %d, %d; beklenen %d, %d", typ, known, c.typ, c.known)
			}
		})
	}
}

// Tazeleyici saatlik toplamı yazar, kapsam başlangıcını bir kez koyar.
func TestRefreshWritesHours(t *testing.T) {
	base := time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC)
	var rows []minuteRow
	for i := 0; i < 120; i++ {
		w := uint64(1)
		if i >= 60 {
			w = 4
		}
		rows = append(rows, minuteRow{base.Add(time.Duration(i) * time.Minute), "APP_ERR_001", "OP_A", "MOB", w})
	}
	state := &fakeState{}
	src := exSource(ProblemModeShadow)
	r := NewExGroupRefresher(&fakeExStore{rows: rows}, state, nil)
	r.now = func() time.Time { return base.Add(136 * time.Minute) } // kapanış 11:00
	if _, err := r.Refresh(context.Background(), src); err != nil {
		t.Fatal(err)
	}
	blob := DecodeExGroupState(state.kv[ExGroupKey(src.ID)])
	b := blob.Groups[chstore.OracleGroupFingerprint(src.ID, "APP_ERR_001", "OP_A")]
	if blob.HoursFrom != base.Unix() || b.Hours[base.Unix()] != 60 || b.Hours[base.Add(time.Hour).Unix()] != 240 || len(b.Hours) != 2 {
		t.Fatalf("saatlik toplam: from=%d hours=%v", blob.HoursFrom, b.Hours)
	}
	if typ, known := TypicalHour(b, blob.HoursFrom, blob.CursorNs); typ != 60 || known != 1 {
		t.Fatalf("olağan saat 60 / 1 bilinen: %d %d", typ, known)
	}
	// Bellekteki kopya (sonraki turun tabanı) aynı alanları taşır.
	r.mu.Lock()
	w := r.written[src.ID]
	r.mu.Unlock()
	if w.HoursFrom != blob.HoursFrom || len(w.Groups[chstore.OracleGroupFingerprint(src.ID, "APP_ERR_001", "OP_A")].Hours) != 2 {
		t.Fatalf("kopya saatleri taşımalı: %+v", w)
	}
}

// Kesinti (geriye bakış tavanı kırpıldı): kapsam kırpılan başlangıca taşınır,
// sayılmamış saatler 0 diye "bilinmez".
func TestHoursFromResetsOnGap(t *testing.T) {
	cursor := time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC)
	from, _, _ := exGroupRange(cursor, cursor.Add(10*time.Hour))
	st := &ExGroupState{HoursFrom: cursor.Add(-24 * time.Hour).Unix()}
	markHoursCoverage(st, cursor, from)
	if st.HoursFrom != from.Unix() {
		t.Fatalf("kesintide kapsam %v olmalı: %d", from, st.HoursFrom)
	}
	st2 := &ExGroupState{HoursFrom: 7}
	markHoursCoverage(st2, cursor, cursor)
	if st2.HoursFrom != 7 {
		t.Fatalf("kesintisiz tur kapsamı değiştirmez: %d", st2.HoursFrom)
	}
}

func TestPruneHours(t *testing.T) {
	end := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	b := &ExGroupBreakdown{Hours: map[int64]uint64{
		end.Add(-26 * time.Hour).Unix(): 1, end.Add(-27 * time.Hour).Unix(): 1, end.Add(-25 * time.Hour).Unix(): 2, end.Add(-time.Hour).Unix(): 3,
	}}
	pruneSlots(&ExGroupState{Groups: map[string]*ExGroupBreakdown{"x": b}}, end)
	if len(b.Hours) != 2 || b.Hours[end.Add(-25*time.Hour).Unix()] != 2 {
		t.Fatalf("25 sa'ten eski saat düşer: %v", b.Hours)
	}
}

// Eski blob (Hours / HoursFrom yok) yüklenir; önbellek olağan saati bilinmez döner.
func TestOldBlobLoadsWithoutHours(t *testing.T) {
	src := exSource(ProblemModeLive)
	fp := chstore.OracleGroupFingerprint(src.ID, "APP_ERR_001", "OP_A")
	end := time.Date(2026, 10, 3, 11, 0, 0, 0, time.UTC)
	raw := []byte(`{"v":1,"cursorNs":` + jsonInt(end.UnixNano()) + `,"groups":{"` + fp + `":{"code":"APP_ERR_001","op":"OP_A","slots":{"` +
		jsonInt(end.Add(-10*time.Minute).Unix()) + `":7000},"lastSeen":0}}}`)
	st := DecodeExGroupState(raw)
	if st.CursorNs != end.UnixNano() || st.HoursFrom != 0 || st.Groups[fp] == nil || st.Groups[fp].Hours != nil {
		t.Fatalf("eski blob: %+v", st)
	}
	c := NewGroupStatsCache(func(context.Context, string) ([]byte, error) { return raw, nil },
		func() Settings { return Settings{Sources: []SourceConfig{src}} })
	c.now = func() time.Time { return end.Add(16 * time.Minute) }
	gs, ok := c.Stats(chstore.ExceptionGroup{Fingerprint: fp, Type: "APP_ERR_001", Message: "OP_A"})
	if !ok || gs.LastHour != 7000 || gs.TypicalHour != 0 || gs.TypicalKnown != 0 {
		t.Fatalf("eski blob istatistiği: %+v", gs)
	}
	// Yeni blob: önbellek olağan saati verir.
	hours := map[int64]uint64{}
	for i := 2; i <= 25; i++ {
		hours[end.Add(-time.Duration(i)*time.Hour).Unix()] = 50
	}
	nb := ExGroupState{V: 1, CursorNs: end.UnixNano(), HoursFrom: end.Add(-48 * time.Hour).Unix(), Groups: map[string]*ExGroupBreakdown{fp: {Hours: hours}}}
	raw2, _ := json.Marshal(nb)
	c2 := NewGroupStatsCache(func(context.Context, string) ([]byte, error) { return raw2, nil },
		func() Settings { return Settings{Sources: []SourceConfig{src}} })
	c2.now = c.now
	gs, _ = c2.Stats(chstore.ExceptionGroup{Fingerprint: fp, Type: "APP_ERR_001", Message: "OP_A"})
	if gs.TypicalHour != 50 || gs.TypicalKnown != 24 {
		t.Fatalf("yeni blob olağan saat: %+v", gs)
	}
}

func jsonInt(v int64) string { b, _ := json.Marshal(v); return string(b) }

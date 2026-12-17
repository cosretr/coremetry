package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

var onsetT0 = time.Date(2026, 12, 16, 6, 0, 0, 0, time.UTC)

// histOf — yarım saatlik dilimler; p99 ve hata oranı (%) dilim sırasıyla.
func histOf(p99, errPct []float64) *opHistory {
	h := &opHistory{From: onsetT0, To: onsetT0.Add(time.Duration(len(p99)) * 30 * time.Minute), StepS: 1800}
	for i, v := range p99 {
		p := chstore.OpREDPoint{Start: onsetT0.Add(time.Duration(i) * 30 * time.Minute), Calls: 1000, P50Ms: v / 4, P95Ms: v / 2, P99Ms: v}
		if errPct != nil {
			p.Errors = uint64(errPct[i] * 10)
		}
		h.Points = append(h.Points, p)
	}
	return h
}

// Prod dışa aktarımı 2026-12-16: "ne zamandan beri?" sorusu cevapsız kalmıştı.
func TestOpOnset(t *testing.T) {
	cases := []struct {
		name string
		p99  []float64
		want string // p99 satırında geçmeli
	}{
		{"yükseldi ve sürüyor", []float64{180, 200, 190, 170, 185, 195, 1900, 2100, 2000, 2000}, "16.12 09:00 diliminde yükseldi, o zamandan beri sürüyor; öncesi ortanca 188 ms, sonrası 2 sn"},
		{"pencerenin çoğunda yüksek", []float64{180, 200, 190, 1900, 2100, 1800, 2000, 1950, 2050, 1990}, "16.12 07:30 diliminde yükseldi"},
		{"tek sıçrama, geri döndü", []float64{180, 200, 190, 3100, 185, 195, 180, 190, 200, 185}, "kalıcı bir yükselme yok; ortanca 190 ms, en yüksek 3,1 sn (16.12 07:30)"},
		{"düz", []float64{180, 200, 190, 210, 185, 195, 180, 190, 200, 185}, "kalıcı bir yükselme yok"},
		{"düştü", []float64{1900, 2100, 1800, 2000, 180, 200, 190, 185}, "kalıcı bir yükselme yok"},
		{"küçük mutlak fark", []float64{2, 2, 2, 2, 5, 5, 5, 5}, "kalıcı bir yükselme yok"},
		{"yalnız son dilim", []float64{180, 200, 190, 170, 185, 195, 190, 2100}, "16.12 09:30 diliminde yükseldi, yalnız son dilim, kesin değil"},
	}
	for _, c := range cases {
		got := histOf(c.p99, nil).onsetText(nil)
		if first, _, _ := strings.Cut(got, "\n"); !strings.HasPrefix(first, "Ne zamandan beri (p99): ") || !strings.Contains(first, c.want) {
			t.Errorf("%s:\n%s\nbeklenen: %s", c.name, first, c.want)
		}
	}
}

func TestOpOnsetErrorRateAndSentence(t *testing.T) {
	flat := []float64{180, 180, 180, 180, 180, 180, 180, 180}
	h := histOf(flat, []float64{0, 0.1, 0, 0, 0, 12, 14, 13})
	if got := h.onsetText(nil); !strings.Contains(got, "Ne zamandan beri (hata oranı): 16.12 08:30 diliminde yükseldi") {
		t.Errorf("hata başlangıcı: %s", got)
	}
	if got := h.onsetSentence("Son 1 saatte …", nil); got != " Hata oranı 16.12 08:30 diliminden beri yüksek (öncesi %0)." {
		t.Errorf("kart cümlesi: %q", got)
	}
	if histOf(flat, nil).onsetSentence("x", nil) != "" || h.onsetSentence("", nil) != "" || (*opHistory)(nil).onsetSentence("x", nil) != "" {
		t.Error("başlangıç ya da kart cümlesi yoksa ek yok")
	}
}

// Okunamayan ya da az çağrılı seyir uydurma zaman üretmez.
func TestOpOnsetUnknown(t *testing.T) {
	if got := (&opHistory{Failed: true}).onsetText(nil); !strings.Contains(got, "okunamadı; başlangıç zamanı söylenemez") {
		t.Errorf("hata: %q", got)
	}
	h := histOf([]float64{1, 1, 1, 1, 900, 900, 900, 900}, nil)
	for i := range h.Points {
		h.Points[i].Calls = 2
	}
	if got := h.onsetText(nil); !strings.Contains(got, "başlangıç hesaplanamadı") {
		t.Errorf("az çağrı: %q", got)
	}
	if (*opHistory)(nil).onsetText(nil) != "" || (*opHistory)(nil).table(nil) != "" {
		t.Error("seyir yok → özet eski")
	}
}

func TestOpHistoryPlan(t *testing.T) {
	to := time.Date(2026, 12, 16, 10, 17, 0, 0, time.UTC)
	for _, c := range []struct {
		rangeS, spanS int64
		step          int
	}{
		{3600, 86400, 1800}, {86400, 2 * 86400, 3600}, {7 * 86400, 14 * 86400, 6 * 3600}, {30 * 86400, 30 * 86400, 86400},
	} {
		from, step := opHistoryPlan(c.rangeS, to)
		if step != c.step || from.Unix()%int64(step) != 0 {
			t.Errorf("%d sn: adım %d (beklenen %d), hizalı=%v", c.rangeS, step, c.step, from.Unix()%int64(step) == 0)
		}
		if d := to.Sub(from); d < time.Duration(c.spanS)*time.Second || d > time.Duration(c.spanS+int64(step))*time.Second {
			t.Errorf("%d sn: seyir %s", c.rangeS, d)
		}
	}
}

// Özet: p50 / p95 / ortalama ve başlangıç toplamların hemen ardında, tablo
// sonda ve yeniden eskiye (sonuç tavanı eskileri kırpar).
func TestOpPrefetchSummaryCarriesHistory(t *testing.T) {
	p := &opPrefetch{Operation: "GET /orders", MatchKind: "exact", RangeS: 3600,
		Current:  chstore.OpRED{Calls: 100, P99Ms: 1900, P50Ms: 90, P95Ms: 800, AvgMs: 140, Measured: true},
		Previous: chstore.OpRED{Calls: 100, P99Ms: 200, P50Ms: 80, P95Ms: 150, AvgMs: 95, Measured: true},
		history:  histOf([]float64{180, 200, 190, 170, 185, 195, 1900, 2100}, nil)}
	got := p.summary()
	red, lat, onset, table := strings.Index(got, "Çağrı 100"), strings.Index(got, "Yanıt süresi: ortalama 140 ms (önce 95 ms) · p50 90 ms (önce 80 ms) · p95 800 ms (önce 150 ms)"),
		strings.Index(got, "Ne zamandan beri (p99): 16.12 09:00"), strings.Index(got, "Seyir (yeniden eskiye, 30dk dilimler")
	if red < 0 || lat < red || onset < lat || table < onset {
		t.Fatalf("sıra %d %d %d %d:\n%s", red, lat, onset, table, got)
	}
	if i, j := strings.Index(got[table:], "16.12 09:30 · 1.000"), strings.Index(got[table:], "16.12 06:00 · 1.000"); i < 0 || j < i {
		t.Fatalf("yeni dilim önce gelmeli:\n%s", got[table:])
	}
}

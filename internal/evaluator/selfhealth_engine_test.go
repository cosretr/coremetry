package evaluator

import (
	"strings"
	"testing"
	"time"
)

// `on` kipinde motor sustuğunda Problem listesi boş kalır; boşluğun nedeni öz
// sağlık satırıdır (docs/anomaly/problem-motoru-v2.md §5, "açık kalan boşluk").
func TestEngineBlind(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	ago := func(m int) int64 { return now.Add(-time.Duration(m) * time.Minute).UnixNano() }
	for _, c := range []struct {
		name    string
		r       engineSight
		watched int
		why     string // "" = satır yok
		mins    int
		known   bool
	}{
		{"ölçüyor", engineSight{At: ago(14), Mode: "on"}, 600, "", 0, true},
		{"rapor durdu: tik takıldı, lider yok ya da okuma hatası", engineSight{At: ago(45), Mode: "on"}, 600, "çalışmıyor", 45, true},
		{"hiç rapor yok", engineSight{}, 31, "çalışmıyor", 31, true},
		{"rapor hâlâ gölgeden, devralınamıyor", engineSight{At: ago(5), Mode: "shadow"}, 40, "çalışmıyor", 5, true},
		{"yeni açıldı", engineSight{At: ago(300), Mode: "shadow"}, 10, "", 0, false},
		{"yeni değerlendirici, eski rapor", engineSight{At: ago(300), Mode: "on"}, 5, "", 0, false},
		{"kısa VM kesintisi", engineSight{At: ago(2), Mode: "on", BlindSince: ago(12), BlindWhy: "503"}, 600, "", 0, false},
		{"VM yarım saattir okunamıyor", engineSight{At: ago(2), Mode: "on", BlindSince: ago(33), BlindWhy: "503"}, 600, "okuyamıyor: 503", 33, true},
	} {
		why, since, known := engineBlind(c.r, now.Add(-time.Duration(c.watched)*time.Minute), now)
		if known != c.known || (why == "") != (c.why == "") || !strings.Contains(why, c.why) {
			t.Errorf("%s: %q %v", c.name, why, known)
		}
		if why != "" && int(now.Sub(since).Minutes()) != c.mins {
			t.Errorf("%s: %v dakika, beklenen %d", c.name, now.Sub(since).Minutes(), c.mins)
		}
	}
}

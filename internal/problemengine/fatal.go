package problemengine

// fatal.go — çözülemeyen bağımlılık adı (karar 6). Eski kural tek oluşumda P1
// açar ve ömür boyu sayacı yazar. Motor 5 dakikadaki oluşumu o sayacın
// farkından çıkarır: 3'ün altı bilgi olayıdır (§2.4), Problem açmaz. Eski kural
// değişmez.

import (
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

const (
	fatalWindow = 5 * time.Minute
	fatalMin    = 3
)

// fatalCount — bir (tip, servis) satırının sayaç geçmişi.
type fatalCount struct {
	at    []int64 // son pencerenin örnekleri; ilki pencerenin başından önceki son örnek
	n     []float64
	since int64 // kuralın sağlandığı an; 0 = henüz değil
}

// fatalOpens — kuralı sağlamayan olayları bilgiye çevirir. Kural bir kez sağlanınca olay
// kapanana dek geçerlidir. İlk oluşumu pencerenin içinde olan satırda sayacın
// tamamı pencerededir; daha eskisinde fark sayılır.
func (t *term) fatalOpens(evs []pc.Event, now time.Time) {
	nowNs, from := now.UnixNano(), now.Add(-fatalWindow).UnixNano()
	seen := map[string]bool{}
	for i := range evs {
		e := &evs[i]
		if e.Measure != pc.MNameErr {
			continue
		}
		if e.State == pc.StClosed {
			delete(t.fatal, e.ID)
			continue
		}
		seen[e.ID] = true
		c := t.fatal[e.ID]
		if c == nil {
			c = &fatalCount{}
			if e.StartNs >= from {
				c.at, c.n = []int64{e.StartNs}, []float64{0}
			}
			if t.fatal == nil {
				t.fatal = map[string]*fatalCount{}
			}
			t.fatal[e.ID] = c
		}
		c.at, c.n = append(c.at, nowNs), append(c.n, e.Observed)
		for len(c.at) > 1 && c.at[1] <= from {
			c.at, c.n = c.at[1:], c.n[1:]
		}
		n := max(0, e.Observed-c.n[0])
		if c.since == 0 && n >= fatalMin {
			c.since = max(e.StartNs, from)
		}
		c.apply(e, n)
	}
	for id := range t.fatal {
		if !seen[id] {
			delete(t.fatal, id)
		}
	}
}

func (c *fatalCount) apply(e *pc.Event, n float64) {
	e.Observed, e.Peak, e.Failed, e.Affected, e.Threshold = n, n, n, n, fatalMin
	if c.since > 0 {
		e.Measure, e.Class, e.Opens, e.StartNs = pc.MNameErr, pc.ClsError, true, c.since
	} else {
		e.Measure, e.Class, e.Opens = pc.MException, pc.ClsInfo, false
	}
}

// inheritFatal — lider devri: önceki liderin bu olaydan açtığı Problem sürer,
// yeni lider 3 oluşumu baştan beklemez.
func (t *term) inheritFatal(idx []pc.IndexEntry, evs []pc.Event) {
	by := map[string]int64{}
	for _, x := range idx {
		by[x.SeedEvent] = x.StartNs
	}
	for i := range evs {
		e := &evs[i]
		if c, start := t.fatal[e.ID], by[e.ID]; c != nil && c.since == 0 && start > 0 {
			c.since = start
			c.apply(e, e.Observed)
		}
	}
}

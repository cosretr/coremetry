package detect

// fact.go — örnek serisi olmayan kanıtlar (§2.3): süren olgu (hazır pod yok,
// node hazır değil), sayılan olgu (OOM, çökme) ve node/host üstündeki bozuk
// varlık sayısı. Uçtan uca koşu ile ürün aynı işlevleri çağırır.

import "github.com/cilcenk/coremetry/internal/problemcore"

// FactState — olgunun bir dakikadaki durumu.
type FactState uint8

const (
	FactBlind FactState = iota // ölçülmedi: ne var ne yok sayılır
	FactOff
	FactOn
)

// FactRule — son Window dakikanın Need dakikasında ve şimdi varsa olaydır;
// Clean ölçülmüş olgusuz dakikada kapanır.
type FactRule struct{ Window, Need, Clean int }

// WorkloadDownRule — hazır pod yok.
var WorkloadDownRule = FactRule{Window: 15, Need: 10, Clean: 10}

// factReach — ölçülmemiş dakikalar atlanırken bakılan en eski dakika.
const factReach = 240

// FactVerdict — Since: olayın başladığı dakika kaç dakika önce (yalnız Fire).
type FactVerdict struct {
	Fire, Clear     bool
	Since, CleanRun int
}

// Lasting — süren olgunun kararı. at(b): b dakika önceki durum, 0 = şimdi.
func Lasting(at func(back int) FactState, r FactRule) FactVerdict {
	var v FactVerdict
	hits := 0
	for b := range r.Window {
		if at(b) == FactOn {
			hits++
			v.Since = b
		}
	}
	if v.Fire = hits >= r.Need && at(0) == FactOn; v.Fire {
		for at(v.Since+1) == FactOn {
			v.Since++
		}
	}
	for b := 0; b < factReach && v.CleanRun < r.Clean && at(b) != FactOn; b++ {
		if at(b) == FactOff {
			v.CleanRun++
		}
	}
	v.Clear = v.CleanRun >= r.Clean
	return v
}

// CountRule — sayılan olgu: Window dakikada en az Need kez olursa açılır,
// sonuncusundan Quiet dakika sonra kapanır.
type CountRule struct{ Window, Quiet, Need int }

var (
	OOMRule   = CountRule{Window: 30, Quiet: 30, Need: 1}
	CrashRule = CountRule{Window: 15, Quiet: 10, Need: 3}
)

// Hit — bir ölüm: dakikası ve pod'u.
type Hit struct {
	Minute int
	Pod    string
}

// Counts — penceredeki ölüm ve ayrı pod sayısı, ilk ölümün dakikası,
// sonuncusundan (pencere dışındaki dahil) bu yana geçen dakika.
type Counts struct{ N, Pods, First, Quiet int }

// Count — SAF sayım.
func (r CountRule) Count(hits []Hit, minute int) Counts {
	c, last, pods := Counts{}, -1<<30, map[string]bool{}
	for _, h := range hits {
		last = max(last, h.Minute)
		if h.Minute <= minute-r.Window {
			continue
		}
		if c.N == 0 {
			c.First = h.Minute
		}
		c.N++
		pods[h.Pod] = true
	}
	c.Pods, c.Quiet = len(pods), minute-last
	return c
}

func (r CountRule) Fire(n int) bool      { return n >= r.Need }
func (r CountRule) Clear(quiet int) bool { return quiet >= r.Quiet }

// OOMLoop — tekrarlanan bellek yetersizliği: 30 dakikada ≥ 3 ölüm ya da
// pod'ların en az yarısı. Tek pod'lu iş yükü yalnız tekrarla döngü sayılır
// (emsal chstore.OOMPriority). total ≤ 0: pod sayısı bilinmiyor.
func OOMLoop(n, pods, total int) bool {
	return n >= 3 || (total > 1 && 2*pods >= total)
}

// BrokenOn — node ve host başına, üstünde şu an bozuk olan ayrı varlık sayısı:
// belirti veren servisler ve çağıranlarında hata görünen bağımlılık hedefleri.
// kind: varlığın türü.
func BrokenOn(evs []problemcore.Event, topo problemcore.Topology, kind func(id string) string) map[string]int {
	seen, out := map[string]bool{}, map[string]int{}
	for _, e := range evs {
		id := e.Entity
		if e.Target != "" {
			id = e.Target
		}
		if e.State != problemcore.StOpen || e.CleanRun > 0 || !e.Opens || seen[id] {
			continue
		}
		seen[id] = true
		up := map[string]bool{}
		for level := []string{id}; len(level) > 0; {
			var next []string
			for _, x := range level {
				for _, p := range topo.Parents(x) {
					if !up[p] {
						up[p] = true
						next = append(next, p)
					}
				}
			}
			level = next
		}
		for p := range up {
			if k := kind(p); k == "node" || k == "host" {
				out[p]++
			}
		}
	}
	return out
}

package problemcore

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"time"
)

// evRec — durumda tutulan olay. Alanlar JSON gidiş dönüşü için dışa açıktır.
type evRec struct {
	Event
	Src      string // kaynağın son verdiği kimlik
	Owner    string // sahibi Problem; "" = sahipsiz
	Strong   bool   // Probleme güçlü bağla bağlı
	Syn      bool   // B-ORTAK: hedefin çekirdekte doğan kendi olayı
	Done     bool   // sahibi bitti; yeniden açılmaz, bağ kurmaz
	Fresh    bool   // bağı aranacak
	Floor    int64  // başlangıç bundan geriye çekilmez (önceki bölümün sonu)
	SeenNs   int64  // son kez ölçüldüğü tik
	BornNs   int64  // durumda doğduğu tik
	ClosedNs int64  // kapandığı tik
	Meas     int    // ilk görülüşten sonra gelen ölçülmüş dakika
	Gaps     int    // son ölçümden beri ölçülemeyen tik
}

type probRec struct {
	Problem
	Seed      string // tohum olayın durumdaki kimliği
	SeedSrc   string // tohum olayın kaynak kimliği
	SeedKey   string
	CreatedNs int64
	DoneNs    int64 // bittiği tik; 0 = etkin
	Dirty     bool  // kök yeniden hesaplanacak
}

func (p *probRec) active() bool { return p.DoneNs == 0 }

// State — motorun durumu. Tek yazarı Step'tir; eşzamanlı kullanılmaz.
type State struct {
	Evs    map[string]*evRec
	Probs  map[string]*probRec
	Claims map[string]string // dizinden gelen, olayı henüz görülmemiş kimlik → Problem
	Drops  map[string]int
}

// NewState — boş durum.
func NewState(Config) *State {
	return &State{Evs: map[string]*evRec{}, Probs: map[string]*probRec{}, Claims: map[string]string{}, Drops: map[string]int{}}
}

// Problems — kimliğe göre sıralı; bitenler (kapalı, geçici, birleşti) 24 saat
// tutulur. Dönen işaretçiler durumun kendisidir: Notified, PreNotified ve
// Frequent'i çağıran yazar, ötekilere dokunmaz.
func (st *State) Problems() []*Problem {
	out := make([]*Problem, 0, len(st.Probs))
	for _, id := range sortedKeys(st.Probs) {
		out = append(out, &st.Probs[id].Problem)
	}
	return out
}

// Events — Problemin üye olayları, başlangıç sırasıyla.
func (st *State) Events(problemID string) []*Event {
	p := st.Probs[problemID]
	if p == nil {
		return nil
	}
	return st.members(p)
}

func (st *State) members(p *probRec) []*Event {
	out := make([]*Event, 0, len(p.Members))
	for _, id := range p.Members {
		if r := st.Evs[id]; r != nil {
			out = append(out, &r.Event)
		}
	}
	slices.SortFunc(out, byStart)
	return out
}

func byStart(a, b *Event) int {
	return cmp.Or(cmp.Compare(a.StartNs, b.StartNs), strings.Compare(a.ID, b.ID))
}

// Dropped — SON adımda tavan yüzünden düşenler: info, event, problem,
// neighbor, hop, old (uzun süren Problemin eski kapanmış üyeleri); ayrıca eksik alanlı olaylar için invalid. Her adımda sıfırlanır.
func (st *State) Dropped() map[string]int {
	out := make(map[string]int, len(st.Drops))
	for k, v := range st.Drops {
		out[k] = v
	}
	return out
}

// WeakMembers — etkin Problemlerde zayıf bağlı üye ve toplam üye sayısı
// (gölge raporundaki zayıf bağ payı).
func (st *State) WeakMembers() (weak, total int) {
	for _, r := range st.Evs {
		if p := st.Probs[r.Owner]; p != nil && p.active() {
			total++
			if !r.Strong {
				weak++
			}
		}
	}
	return weak, total
}

// ProblemID — tohum olaydan kimlik. Yalnız açılışta bir kez çağrılır.
func ProblemID(seed *Event) string {
	h := fnv.New64()
	_, _ = h.Write([]byte(seed.Entity + "|" + seed.Measure))
	return fmt.Sprintf("pm:%016x:%d", h.Sum64(), seed.StartNs/minuteNs)
}

// Index — etkin Problemlerin kimlik dizini. Olay kimlikleri kaynağın verdiği
// kimliklerdir; çekirdekte doğan olaylar yazılmaz.
func (st *State) Index() []IndexEntry {
	var out []IndexEntry
	for _, id := range sortedKeys(st.Probs) {
		p := st.Probs[id]
		if !p.active() {
			continue
		}
		e := IndexEntry{ProblemID: id, SeedEvent: p.SeedSrc, StartNs: p.StartNs, OpenNs: p.OpenNs, Notified: p.Notified || p.PreNotified}
		var recs []*evRec
		for _, m := range p.Members {
			if r := st.Evs[m]; r != nil && !r.Syn && r.Src != "" {
				recs = append(recs, r)
			}
		}
		slices.SortFunc(recs, func(a, b *evRec) int {
			return cmp.Or(boolCmp(a.EndNs == 0, b.EndNs == 0), boolCmp(opens(&a.Event), opens(&b.Event)), byStart(&a.Event, &b.Event))
		})
		for _, r := range recs {
			if len(e.Events) < 4 && !slices.Contains(e.Events, r.Src) {
				e.Events = append(e.Events, r.Src)
			}
		}
		for _, src := range sortedKeys(st.Claims) { // olayı henüz görülmemiş kimlik kaybolmasın
			if st.Claims[src] == id && len(e.Events) < 4 && !slices.Contains(e.Events, src) {
				e.Events = append(e.Events, src)
			}
		}
		slices.Sort(e.Events)
		out = append(out, e)
	}
	return out
}

// boolCmp — doğru olan önce.
func boolCmp(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// Restore — lider devri: dizindeki Problemler kimlikleriyle geri gelir, açık
// olaylar önce dizinden, sonra bağla sahiplerine döner. Bağlanamayan olay
// durumdan bırakılır; ilk adımda yeni olay gibi işlenir. Şu an ölçülemeyen
// (StBlind) olay yalnız dizinde adı geçiyorsa açık sayılıp devralınır; ölçülemedi
// süresi son ölçümünden işler.
func Restore(idx []IndexEntry, open []Event, topo Topology, cfg Config, now time.Time) *State {
	st := NewState(cfg)
	s := newStepper(st, now, topo, cfg)
	for _, e := range idx {
		if e.ProblemID == "" || st.Probs[e.ProblemID] != nil {
			continue
		}
		p := &probRec{Problem: Problem{ID: e.ProblemID, Status: "analysis", StartNs: e.StartNs, OpenNs: e.OpenNs, Notified: e.Notified,
			Title: cmp.Or(e.Title, "Devralınan Problem; olayı bekleniyor")}, SeedSrc: e.SeedEvent, CreatedNs: s.now, Dirty: true}
		if e.OpenNs > 0 {
			p.Status = "open"
		}
		st.Probs[e.ProblemID] = p
		for _, src := range append([]string{e.SeedEvent}, e.Events...) {
			if src != "" && st.Claims[src] == "" {
				st.Claims[src] = e.ProblemID
			}
		}
	}
	evs := make([]Event, 0, len(open))
	blind := map[string]bool{}
	for _, e := range open {
		if e.State == StBlind {
			if e.ID == "" || st.Claims[e.ID] == "" {
				continue
			}
			blind[e.ID] = true
			e.State = StOpen
		}
		evs = append(evs, e)
	}
	s.ingest(Batch{Events: evs})
	for _, r := range st.Evs {
		if blind[r.Src] {
			r.SeenNs = min(r.LastNs, r.SeenNs)
		}
	}
	s.sharedTargets()
	s.view = newView(s.tc, cfg, s.activeEvents())
	all := make([]*evRec, 0, len(st.Evs))
	for _, id := range sortedKeys(st.Evs) {
		all = append(all, st.Evs[id])
	}
	s.reverse(all)
	s.reattach()
	for _, id := range sortedKeys(st.Evs) {
		r := st.Evs[id]
		if r.Owner == "" {
			delete(st.Evs, id)
		}
		r.Fresh = false
	}
	s.restrong()
	s.summarize()
	st.Drops = map[string]int{}
	return st
}

// reattach — sahipsiz olayları yaş istisnası olmadan komşularının Problemine
// bağlar; zincir tamamlanana dek yineler.
func (s *stepper) reattach() {
	for moved := true; moved; {
		moved = false
		for _, id := range sortedKeys(s.st.Evs) {
			r := s.st.Evs[id]
			if r.Owner != "" || r.Class == ClsMonitor {
				continue
			}
			hits, _ := s.hits(r)
			if len(hits) > 0 {
				s.attach(s.st.Probs[hits[0].pid], r, hits[0].strong)
				moved = true
			}
		}
	}
}

// restrong — dizin bağ gücünü taşımaz; üyeler arasındaki güçlü bağlardan
// yeniden kurulur.
func (s *stepper) restrong() {
	for _, id := range sortedKeys(s.st.Evs) {
		r := s.st.Evs[id]
		p := s.st.Probs[r.Owner]
		if p == nil {
			continue
		}
		r.Strong = r.Strong || len(p.Members) == 1
		for _, o := range s.candidates(r) {
			if o.Owner == r.Owner && s.view.link(&r.Event, &o.Event).strong {
				r.Strong, o.Strong = true, true
			}
		}
	}
}

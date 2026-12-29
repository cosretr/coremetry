package problemcore

import (
	"math"
	"slices"
)

// Bağ kuralları (§3.2). Her ret adlıdır.
const (
	RuleSame     = "B-AYNI"
	RuleVertical = "B-DİKEY"
	RuleCall     = "B-ÇAĞRI"
	RuleShared   = "B-ORTAK"
	RuleInfo     = "B-BİLGİ"

	NoRel      = "ilişki yok"
	NoTime     = "zaman uymuyor"
	NoTopo     = "topoloji eksik"
	NoClean    = "bağımlılık ölçülüyor ve temiz"
	NoSlowOnly = "çağrılan hata, çağıran yalnız yavaş"
	NoTarget   = "bağımlılık olayının hedefi başka"
	NoNode     = "node bağının şartı sağlanmadı"
	NoClass    = "olay sınıfı bağlanmaz"
	NoWindow   = "başlangıç farkı pencereden büyük"
)

// topoCache — bir adımın topoloji okumaları; aynı varlık bir kez sorulur.
type topoCache struct {
	topo    Topology
	callees map[string][]string
	anc     map[string][]string
}

func newTopoCache(t Topology) *topoCache {
	return &topoCache{topo: t, callees: map[string][]string{}, anc: map[string][]string{}}
}

func (c *topoCache) missing() bool { return c.topo == nil || c.topo.Truncated() }

func (c *topoCache) calleesOf(e string) []string {
	if c.topo == nil {
		return nil
	}
	v, ok := c.callees[e]
	if !ok {
		v = c.topo.Callees(e)
		c.callees[e] = v
	}
	return v
}

// ancestors — dikey zincir, en çok 3 adım (pod → iş yükü → node).
func (c *topoCache) ancestors(e string) []string {
	if c.topo == nil {
		return nil
	}
	if v, ok := c.anc[e]; ok {
		return v
	}
	var out []string
	level := []string{e}
	for hop := 0; hop < maxHops && len(level) > 0; hop++ {
		var next []string
		for _, x := range level {
			for _, p := range c.topo.Parents(x) {
				if p != e && !slices.Contains(out, p) {
					out = append(out, p)
					next = append(next, p)
				}
			}
		}
		level = next
	}
	c.anc[e] = out
	return out
}

// share — servisin canlı pod'larının en az yarısı o node'da mı; on: hiç var mı.
func (c *topoCache) share(service, node string) (half, on, ok bool) {
	if c.topo == nil {
		return false, false, false
	}
	n, total, ok := c.topo.PodShare(service, node)
	if !ok || total <= 0 {
		return false, false, false
	}
	return 2*n >= total, n > 0, true
}

// view — bir olay kümesinin sorgulanabilir görünümü. Adım işlevi bütün etkin
// olaylarla, RootCause yalnız Problemin olaylarıyla kurar.
type view struct {
	*topoCache
	cfg    Config
	ents   map[string][]*Event
	svcs   map[string][]*Event // Service adı → olaylar
	target map[string][]*Event // çözülmüş hedef → bağımlılık olayları
	raw    map[string][]*Event // çözülememiş hedef → bağımlılık olayları
	nodes  []*Event            // node olayları
	onNode map[string]int      // node → üstünde olay veren servis sayısı
}

func newView(tc *topoCache, cfg Config, evs []*Event) *view {
	v := &view{topoCache: tc, cfg: cfg, ents: map[string][]*Event{}, svcs: map[string][]*Event{},
		target: map[string][]*Event{}, raw: map[string][]*Event{}, onNode: map[string]int{}}
	for _, e := range evs {
		v.ents[e.Entity] = append(v.ents[e.Entity], e)
		if e.Service != "" && inService(e.Kind) {
			v.svcs[e.Service] = append(v.svcs[e.Service], e)
		}
		if isDep(e) {
			if e.Target != "" {
				v.target[e.Target] = append(v.target[e.Target], e)
			} else {
				v.raw[e.TargetRaw] = append(v.raw[e.TargetRaw], e)
			}
		}
		if e.Kind == "node" {
			v.nodes = append(v.nodes, e)
		}
	}
	return v
}

// caller — olayın çağrı grafındaki varlığı: endpoint, pod, iş yükü ve tüketici
// olayı sahibi servisin adına konuşur.
func (v *view) caller(e *Event) string {
	if e.Kind == "service" || !inService(e.Kind) {
		return e.Entity
	}
	for _, o := range v.svcs[e.Service] {
		if o.Kind == "service" && sameService(e, o) {
			return o.Entity
		}
	}
	if e.Kind == "endpoint" && v.topo != nil {
		if p := v.topo.Parents(e.Entity); len(p) > 0 {
			return p[0]
		}
	}
	if e.Service == "" {
		return e.Entity
	}
	if kindOf(e.Service) == "service" && e.Service != shortName(e.Service) {
		return e.Service
	}
	return "svc:" + e.Service
}

type linkRes struct {
	rule   string
	strong bool
	reason string
	dir    int // +1: a, b'yi çağırıyor; −1: tersi
}

func (r linkRes) ok() bool { return r.rule != "" }

func no(reason string) linkRes { return linkRes{reason: reason} }

// link — iki olay arasındaki bağ ya da adlı ret.
func (v *view) link(a, b *Event) linkRes {
	if a.ID == b.ID {
		return no(NoRel)
	}
	if a.Class == ClsMonitor || b.Class == ClsMonitor {
		if a.Class == b.Class && a.Entity == b.Entity && overlaps(a, b) {
			return linkRes{rule: RuleSame, strong: true}
		}
		return no(NoClass)
	}
	if a.Class == ClsInfo || b.Class == ClsInfo {
		return v.linkInfo(a, b)
	}
	if a.Entity == b.Entity || sameService(a, b) {
		if !overlaps(a, b) {
			return no(NoTime)
		}
		return linkRes{rule: RuleSame, strong: true}
	}
	if a.Class == ClsCustom || b.Class == ClsCustom {
		return no(NoClass)
	}
	if v.missing() {
		return no(NoTopo)
	}
	reason := NoRel
	for _, f := range []func(a, b *Event) linkRes{v.vertical, v.shared, v.call} {
		r := f(a, b)
		if r.ok() {
			return r
		}
		if reason == NoRel {
			reason = r.reason
		}
	}
	return no(reason)
}

func (v *view) linkInfo(a, b *Event) linkRes {
	if a.Class == ClsInfo && b.Class == ClsInfo {
		return no(NoClass)
	}
	info, x := a, b
	if b.Class == ClsInfo {
		info, x = b, a
	}
	if info.Entity != x.Entity && !sameService(info, x) &&
		!slices.Contains(v.ancestors(x.Entity), info.Entity) && !slices.Contains(v.ancestors(info.Entity), x.Entity) {
		return no(NoRel)
	}
	early := info.StartNs < x.StartNs-infoBeforeNs
	if info.Measure == MLoad && info.EndNs == 0 {
		early = false // süren yük değişimi başlangıcından bağımsız geçerlidir
	}
	if early || (x.EndNs > 0 && info.StartNs > x.EndNs+int64(v.cfg.CloseWaitMin)*minuteNs) {
		return no(NoTime)
	}
	return linkRes{rule: RuleInfo, strong: true}
}

// vertical — pod → iş yükü → servis; servis → node ya da host.
func (v *view) vertical(a, b *Event) linkRes {
	reason := NoRel
	for _, d := range [2][2]*Event{{a, b}, {b, a}} {
		up, low := d[0], d[1] // low: altta duran varlık
		var ok bool
		switch {
		case low.Kind == "node":
			half, on, _ := v.share(v.caller(up), low.Entity)
			rel := on || slices.Contains(v.ancestors(up.Entity), low.Entity)
			switch {
			case !rel || !inService(up.Kind):
				continue
			case up.Kind == "pod" || half:
				ok = true
			case low.Class == ClsUnavail:
				ok = v.servicesOn(low.Entity) >= 2
			default:
				ok = v.podEventOn(up, low.Entity)
			}
			if !ok {
				reason = NoNode
				continue
			}
		case low.Kind == "host":
			if !slices.Contains(v.ancestors(up.Entity), low.Entity) && !slices.Contains(v.ancestors(v.caller(up)), low.Entity) {
				continue
			}
			if half, _, known := v.share(v.caller(up), low.Entity); known && !half && low.Class == ClsResource {
				reason = NoNode
				continue
			}
			ok = true
		case low.Kind == "workload" || low.Kind == "pod" || up.Kind == "pod":
			ok = slices.Contains(v.ancestors(up.Entity), low.Entity) || v.siblings(up, low)
		}
		if !ok {
			continue
		}
		if !overlaps(a, b) {
			return no(NoTime)
		}
		return linkRes{rule: RuleVertical, strong: true}
	}
	return no(reason)
}

// siblings — pod ile servis aynı iş yükünün altında.
func (v *view) siblings(a, b *Event) bool {
	if (a.Kind != "pod" || b.Kind != "service") && (a.Kind != "service" || b.Kind != "pod") {
		return false
	}
	pb := v.topo.Parents(b.Entity)
	for _, p := range v.topo.Parents(a.Entity) {
		if kindOf(p) != "node" && kindOf(p) != "host" && slices.Contains(pb, p) {
			return true
		}
	}
	return false
}

func (v *view) servicesOn(node string) int {
	if n, ok := v.onNode[node]; ok {
		return n
	}
	seen := map[string]bool{}
	for id, evs := range v.ents {
		for _, e := range evs {
			if !inService(e.Kind) || e.Class == ClsInfo || e.Class == ClsCustom {
				continue
			}
			svc := v.caller(e)
			if seen[svc] {
				continue
			}
			if _, on, _ := v.share(svc, node); on || slices.Contains(v.ancestors(id), node) {
				seen[svc] = true
			}
		}
	}
	v.onNode[node] = len(seen)
	return len(seen)
}

func (v *view) podEventOn(up *Event, node string) bool {
	hit := func(e *Event) bool {
		return e.Kind == "pod" && e.Class != ClsInfo && slices.Contains(v.ancestors(e.Entity), node)
	}
	for _, e := range v.svcs[up.Service] {
		if sameService(e, up) && hit(e) {
			return true
		}
	}
	return false
}

// matches — çözülmüş hedef bu olayın varlığı mı, ya da onu taşıyan iş yükü,
// pod ya da host mu.
func (v *view) matches(target string, b *Event) bool {
	if target == b.Entity || target == v.caller(b) {
		return true
	}
	return (b.Kind == "workload" || b.Kind == "host") && slices.Contains(v.ancestors(target), b.Entity)
}

// call — B-ÇAĞRI, iki yönde.
func (v *view) call(a, b *Event) linkRes {
	r := v.callDir(a, b)
	if r.ok() {
		r.dir = 1
		return r
	}
	q := v.callDir(b, a)
	if q.ok() {
		q.dir = -1
		return q
	}
	if r.reason == NoRel {
		return q
	}
	return r
}

func (v *view) callDir(a, b *Event) linkRes {
	if !inService(a.Kind) || a.Kind == "pod" || a.Kind == "workload" || !isSymptom(a) || b.Class > ClsResource {
		return no(NoRel)
	}
	from := v.caller(a)
	if isDep(a) && a.Target != "" {
		if !v.matches(a.Target, b) {
			return no(NoTarget)
		}
		if !overlaps(a, b) {
			return no(NoTime)
		}
		return linkRes{rule: RuleCall, strong: true}
	}
	if v.depEvent(from, a, b) {
		// Çağrılanın olayı, çağıranınki başladığında açık ya da en çok 5 dk
		// önce kapanmış; dakika hizası için aynı pay başlangıçta da var.
		if !overlaps(a, b) || b.StartNs > a.StartNs+linkSlackNs {
			return no(NoTime)
		}
		return linkRes{rule: RuleCall, strong: true}
	}
	to := v.caller(b)
	if from == to || !slices.Contains(v.calleesOf(from), to) {
		return no(NoRel)
	}
	switch {
	case v.topo.Measured(from, to, b.Class):
		return no(NoClean)
	case !isSymptom(b):
		return no(NoClass)
	case !overlaps(a, b):
		return no(NoTime)
	case absDiff(a.StartNs, b.StartNs) > int64(v.cfg.WeakWindowMin)*minuteNs:
		return no(NoWindow)
	case b.Class == ClsError && v.slowOnly(from, a):
		return no(NoSlowOnly)
	}
	return linkRes{rule: RuleCall}
}

// depEvent — çağıranda, hedefi b olan ve a ile örtüşen bağımlılık olayı var mı.
func (v *view) depEvent(from string, a, b *Event) bool {
	hit := func(e *Event) bool {
		return isDep(e) && e.Target != "" && v.matches(e.Target, b) && overlaps(e, a) && overlaps(e, b)
	}
	if slices.ContainsFunc(v.ents[from], hit) {
		return true
	}
	return slices.ContainsFunc(v.svcs[a.Service], func(e *Event) bool { return sameService(e, a) && hit(e) })
}

func (v *view) slowOnly(from string, a *Event) bool {
	bad := func(e *Event) bool { return e.Class == ClsError || e.Class == ClsUnavail }
	if bad(a) || slices.ContainsFunc(v.ents[from], bad) {
		return false
	}
	return !slices.ContainsFunc(v.svcs[a.Service], func(e *Event) bool { return sameService(e, a) && bad(e) })
}

// shared — B-ORTAK: iki çağıranda aynı hedefli bağımlılık olayı.
func (v *view) shared(a, b *Event) linkRes {
	if !isDep(a) || !isDep(b) || a.Target != b.Target || (a.Target == "" && a.TargetRaw != b.TargetRaw) {
		return no(NoRel)
	}
	if a.EndNs != 0 || b.EndNs != 0 {
		return no(NoTime)
	}
	if a.Target != "" && v.sharedStrong(a.Target) {
		return linkRes{rule: RuleShared, strong: true}
	}
	if absDiff(a.StartNs, b.StartNs) > linkSlackNs {
		return no(NoWindow)
	}
	return linkRes{rule: RuleShared}
}

// apart — evs çağıran düğümün olayları, to çağrılan, start çağrılanın ilk
// belirtisi. Çağıranın kendi belirtisi, bu hedefe ait ilk kanıttan (hedefin olayı
// ya da çağırandaki bağımlılık olayı) 5 dk'dan önce başladıysa çağrılan onun
// nedeni olamaz: neden sonuçtan sonra gelmez. Bağımlılık olayı yoksa karar yoktur
// (zayıf bağın kendi zaman penceresi geçerlidir).
func (v *view) apart(evs []*Event, to string, start int64) bool {
	own, dep := int64(math.MaxInt64), int64(math.MaxInt64)
	for _, e := range evs {
		switch {
		case !isSymptom(e):
		case !isDep(e):
			own = min(own, e.StartNs)
		case e.Target == to || (e.Target != "" && slices.Contains(v.ancestors(e.Target), to)):
			dep = min(dep, e.StartNs)
		}
	}
	return own != math.MaxInt64 && dep != math.MaxInt64 && min(dep, start)-own > linkSlackNs
}

// sharedStrong — güçlü kademe: şu an ihlalde olan çağıran ≥ 5, ya da ≥ 2 ve payı
// ≥ %30. Olayı açık ama son dakikası temiz çağıran sayılmaz: sırayla kısa süre
// bozulan servisler ortak arıza değildir.
func (v *view) sharedStrong(target string) bool {
	seen := map[string]bool{}
	for _, e := range v.target[target] {
		if e.EndNs == 0 && e.CleanRun == 0 {
			seen[v.caller(e)] = true
			if len(seen) >= sharedMin {
				return true
			}
		}
	}
	if len(seen) < 2 || v.topo == nil {
		return false
	}
	n, ok := v.topo.Callers(target)
	return ok && n > 0 && float64(len(seen)) >= sharedShare*float64(n)
}

// sharedWeak — hedef en az zayıf kademede ortak kök adayı mı: en çok 5 dk
// arayla başlamış iki ayrı çağıran.
func (v *view) sharedWeak(target string) bool {
	evs := v.target[target]
	for i, a := range evs {
		for _, b := range evs[:i] {
			if a.Entity != b.Entity && absDiff(a.StartNs, b.StartNs) <= linkSlackNs && overlaps(a, b) {
				return true
			}
		}
		if i >= 64 {
			break
		}
	}
	return false
}

// soleDep — hedef tek çağıranlı bir veritabanı ya da kuyruk ve çağıranın bozuk
// tek bağımlılığı: kendi olayı doğamaz (B-ORTAK ≥ 2 çağıran ister) ama zayıf kök
// adayıdır. Başka çağıranı olan hedef aday değildir: ötekiler sağlamsa sorun
// çağıranda olabilir.
func (v *view) soleDep(evs []*Event, target string) bool {
	if k := kindOf(target); (k != "db" && k != "queue") || v.topo == nil {
		return false
	}
	if n, ok := v.topo.Callers(target); !ok || n != 1 {
		return false
	}
	return !slices.ContainsFunc(evs, func(e *Event) bool { return isDep(e) && e.Target != target })
}

// Link — iki olayın bağı: kural, güç ya da adlı ret. Bağımlılık kanıtı için
// durumdaki etkin olaylara da bakar; durumu değiştirmez.
func Link(st *State, a, b *Event, topo Topology, cfg Config) (rule string, strong bool, reason string) {
	s := &stepper{st: st}
	evs := s.activeEvents()
	for _, e := range []*Event{a, b} {
		evs = append(slices.DeleteFunc(evs, func(x *Event) bool { return x.ID == e.ID }), e)
	}
	r := newView(newTopoCache(topo), cfg, evs).link(a, b)
	return r.rule, r.strong, r.reason
}

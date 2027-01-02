package api

// explain_trace_branches.go — "Ne oldu" çizgisindeki durakların ÖTEKİ çağrıları (operatör onayı 2027-01-02,
// docs/DECISIONS.md "CoSRE: dallanan çağrılar"). SAF: yalnız zaten okunmuş span'ler; ek sorgu yok.
//
// Ana yol değişmez. Her durak için ana yolda olmayan çağrılar sayılır: başarılı ve 4xx dönenler durağın satırında
// (traceEvFlow.Others), hatalılar ayrı kolda (traceEvArm, en çok traceArmsMax; kalanı traceEvArmsMore).
// Ana yoldaki çağrının önceki hatalı denemeleri kol olmaz, satıra deneme sayısı yazılır (traceEvFlow.Attempt).
//
// Sayma: durağın kendi span'inin altındaki CLIENT / PRODUCER span'leri, aynı servisin iç adımlarından geçerek.
// İç içe istemcide yalnız dıştaki sayılır. CLIENT ile karşı taraftaki SERVER tek çağrıdır; SERVER bazen CLIENT'ın
// çocuğu değil kardeşidir (ikisi aynı üst span'e bağlı), pairSiblings onları eşler.

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

const (
	traceArmsMax       = 2
	traceTargetsMax    = 12
	traceTargetsSoft   = 4          // 4xx hedeflerine ayrılan en az yer
	traceCallNestedMax = 4          // iç içe istemcide çağrılanı arama derinliği
	tracePairSlackNs   = 50_000_000 // kardeş CLIENT / SERVER eşlemesinde saat farkı payı
)

// traceEvTarget — aynı hedefe ve işleme giden çağrılar (FE TraceEvidenceTarget).
type traceEvTarget struct {
	To     string  `json:"to"`
	Op     string  `json:"op,omitempty"`
	Result string  `json:"result"`
	Count  int     `json:"count"`
	MaxMs  float64 `json:"maxMs"`
	OK     bool    `json:"ok"`
}

// traceEvOthers — satırın çağıranının ana yolda olmayan çağrıları (FE TraceEvidenceOthers).
type traceEvOthers struct {
	Calls    int             `json:"calls"`              // başarılı
	MaxMs    float64         `json:"maxMs,omitempty"`    // başarılıların en uzunu
	Client   int             `json:"client,omitempty"`   // 4xx ve sunucu hatası anlamında olmayan gRPC kodu
	Failed   int             `json:"failed,omitempty"`   // hatalı; flowArms / flowArmsMore'da çizilir
	FailedTo string          `json:"failedTo,omitempty"` // tek hatalı çağrının hedefi
	Targets  []traceEvTarget `json:"targets,omitempty"`  // başarılı + 4xx, uzundan kısaya
	More     int             `json:"more,omitempty"`     // Targets'a sığmayan çağrı
}

// traceEvArm — hatalı kol. FromSpanID kolun ayrıldığı durağın flow satırı (o duraktan çıkan satırın spanId'si);
// "" = durak çizgide görünmüyor (atlanan adımlardan).
type traceEvArm struct {
	FromSpanID string      `json:"fromSpanId,omitempty"`
	Row        traceEvFlow `json:"row"`
	Count      int         `json:"count"`
	MaxMs      float64     `json:"maxMs"`
}

// traceEvArmsMore — kol olarak çizilmeyen hatalı çağrılar.
type traceEvArmsMore struct {
	Calls   int             `json:"calls"`
	Targets []traceEvTarget `json:"targets"`
}

type traceFlowBranches struct {
	Arms []traceEvArm
	More *traceEvArmsMore
}

type traceCallClass int

const (
	traceCallOK     traceCallClass = iota
	traceCallClient                // başarılı değil, kırmızı kol da açmaz
	traceCallBad
)

// traceCallOutcome — bir span'in kardeş çağrı olarak sonucu. Coded: HTTP ya da gRPC kodu var.
type traceCallOutcome struct {
	Text  string
	Class traceCallClass
	Coded bool
}

// traceCallOutcomeOf — SAF: önce kod (4xx gri, 5xx kırmızı), kod yoksa gRPC, o da yoksa span durumu. 4xx span
// durumundan önce gelir: istemci span'i 404'te de hata durumunda olabilir. traceFlowResult kullanılmaz; o, çağıran
// istek düşmüşse 4xx'i hata sayar. Kodu başarılı ama durumu hata olan span ne başarılı ne kırmızıdır.
func traceCallOutcomeOf(sp chstore.SpanRow) traceCallOutcome {
	code, g := tracechain.SpanFailure(sp).HTTPCode, slices.Index(traceGRPCNames, traceGRPCCode(sp)) // g: -1 = gRPC kodu yok
	failed := sp.StatusCode == "error"
	switch {
	case code >= 500:
		return traceCallOutcome{fmt.Sprintf("HTTP %d", code), traceCallBad, true}
	case code >= 400:
		return traceCallOutcome{fmt.Sprintf("HTTP %d", code), traceCallClient, true}
	case g > 0:
		c := traceCallClient
		switch g {
		case 2, 4, 12, 13, 14, 15:
			c = traceCallBad
		}
		return traceCallOutcome{fmt.Sprintf("gRPC %d", g), c, true}
	case code > 0 || g == 0:
		t := "gRPC 0"
		if code > 0 {
			t = fmt.Sprintf("HTTP %d", code)
		}
		if failed {
			return traceCallOutcome{t + " (hata)", traceCallClient, true}
		}
		return traceCallOutcome{t, traceCallOK, true}
	case failed:
		return traceCallOutcome{"hata", traceCallBad, false}
	}
	return traceCallOutcome{"OK", traceCallOK, false}
}

// traceCallJoin — SAF: çağrılan tarafın sonucu ile çağıranınki. Kodlu olan önce; çağrılan başarılı ama çağıran
// değilse (zaman aşımı, bağlantı) çağıranınki.
func traceCallJoin(inner, outer traceCallOutcome) traceCallOutcome {
	if (!inner.Coded && outer.Coded) || (inner.Class == traceCallOK && outer.Class != traceCallOK) {
		return outer
	}
	return inner
}

// traceCall — tek çağrı: CLIENT + (varsa) içteki istemcileri + karşı taraftaki SERVER.
type traceCall struct {
	members    []int // members[0] çağrının dış span'i
	callee     int   // -1 = yok
	start, end int64
	to, op     string
	traceCallOutcome
}

func (c *traceCall) same(o *traceCall) bool { return c.to == o.to && c.op == o.op }

// traceCallIndex — span'ler üstünde bir kez kurulan dizin. Her durağın çağrıları bir kez toplanır ve durakların
// alt ağaçları ayrık olduğundan toplam iş span sayısıyla doğrusaldır.
type traceCallIndex struct {
	spans    []chstore.SpanRow
	byID     map[string]int
	kids     map[string][]int
	owners   map[int]int // span → durağın kendi span'i
	calls    map[int][]*traceCall
	services map[string]bool
}

func newTraceCallIndex(spans []chstore.SpanRow) *traceCallIndex {
	x := &traceCallIndex{spans: spans, byID: make(map[string]int, len(spans)), kids: make(map[string][]int, len(spans)),
		owners: map[int]int{}, calls: map[int][]*traceCall{}, services: map[string]bool{}}
	for i := range spans {
		sp := &spans[i]
		if _, dup := x.byID[sp.SpanID]; dup || sp.SpanID == "" {
			continue // aynı kimlikle ikinci kopya ayrı çağrı sayılmaz
		}
		x.byID[sp.SpanID] = i
		x.services[strings.ToLower(sp.ServiceName)] = true
		if sp.ParentSpanID != "" && sp.ParentSpanID != sp.SpanID {
			x.kids[sp.ParentSpanID] = append(x.kids[sp.ParentSpanID], i)
		}
	}
	return x
}

func (x *traceCallIndex) parent(i int) int {
	if p, ok := x.byID[x.spans[i].ParentSpanID]; ok && p != i {
		return p
	}
	return -1
}
func (x *traceCallIndex) out(i int) bool     { return tracechain.KindRank(x.spans[i].Kind) == 1 }
func (x *traceCallIndex) entry(i int) bool   { return isEntrySpanKind(x.spans[i].Kind) }
func (x *traceCallIndex) same(a, b int) bool { return x.spans[a].ServiceName == x.spans[b].ServiceName }

// owner — spans[i]'yi yapan durağın kendi span'i: aynı servisin iç adımlarından geçerek en üstteki. Dış istemcinin
// içindeyse o istemci (iç içe çağrı). Çağıranı görünmüyorsa -1.
func (x *traceCallIndex) owner(i int) int {
	p := x.parent(i)
	if p >= 0 && x.entry(i) && x.out(p) {
		i, p = p, x.parent(p)
	}
	if p < 0 || (!x.same(i, p) && !x.entry(i)) {
		return -1
	}
	var walked []int
	for range x.spans {
		if o, ok := x.owners[p]; ok {
			p = o
			break
		}
		walked = append(walked, p)
		q := x.parent(p)
		if x.out(p) || q < 0 || !x.same(p, q) || (x.out(q) && x.entry(p)) {
			break
		}
		p = q
	}
	for _, w := range walked {
		x.owners[w] = p
	}
	return p
}

// callsOf — durağın yaptığı çağrılar, başlangıç sırasıyla.
func (x *traceCallIndex) callsOf(owner int) []*traceCall {
	if got, ok := x.calls[owner]; ok {
		return got
	}
	var all []*traceCall
	seen := map[int]bool{owner: true}
	for stack := []int{owner}; len(stack) > 0; {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		var calls []*traceCall
		var servers, consumers []int
		for _, k := range x.kids[x.spans[n].SpanID] {
			switch {
			case seen[k]:
			case x.out(k):
				if x.same(k, owner) {
					calls = append(calls, x.newCall(k))
				}
			case x.entry(k) && x.out(n): // istemcinin karşı tarafı
			case x.same(k, owner):
				seen[k] = true
				stack = append(stack, k)
			case strings.EqualFold(x.spans[k].Kind, "server"):
				servers = append(servers, k)
			case x.entry(k):
				consumers = append(consumers, k)
			}
		}
		for _, k := range x.pairSiblings(calls, servers, "client") {
			calls = append(calls, &traceCall{members: []int{k}, callee: k}) // çağıranın CLIENT span'i yok
		}
		x.pairSiblings(calls, consumers, "producer") // eşlenmeyen tüketici çağrı sayılmaz
		all = append(all, calls...)
	}
	for _, c := range all {
		x.describe(c)
	}
	slices.SortStableFunc(all, func(a, b *traceCall) int { return cmp.Compare(a.start, b.start) })
	x.calls[owner] = all
	return all
}

// newCall — dış istemci span'i; karşı taraf doğrudan altında ya da tek içteki istemcinin altında.
func (x *traceCallIndex) newCall(i int) *traceCall {
	c := &traceCall{members: []int{i}, callee: -1}
	for cur := i; len(c.members) <= traceCallNestedMax; {
		nested, n := -1, 0
		for _, k := range x.kids[x.spans[cur].SpanID] {
			if x.entry(k) && c.callee < 0 {
				c.callee = k
			} else if x.out(k) && x.same(k, i) {
				nested, n = k, n+1
			}
		}
		if c.callee >= 0 || n != 1 {
			break
		}
		c.members, cur = append(c.members, nested), nested
	}
	if c.callee >= 0 {
		c.members = append(c.members, c.callee)
	}
	return c
}

// tracePeerLabel — hedef adının karşılaştırma biçimi: host'un ilk parçası, küçük harf.
func tracePeerLabel(s string) string {
	s, _, _ = strings.Cut(strings.ToLower(s), ".")
	s, _, _ = strings.Cut(s, ":")
	return s
}

// pairSiblings — aynı üst span'e bağlı SERVER / CONSUMER'ları karşı tarafı görünmeyen çağrılarla eşler, kalanları
// döner. Kesin anahtardan gevşeğe iner; gevşek aşamada çağrının hedefi trace'teki BAŞKA bir servisse ya da
// veritabanıysa eşlenmez. Her aşama kovalı ve başlangıç sıralıdır: iş span sayısıyla doğrusal.
func (x *traceCallIndex) pairSiblings(calls []*traceCall, entries []int, kind string) []int {
	var open []*traceCall
	for _, c := range calls {
		if c.callee < 0 && strings.EqualFold(x.spans[c.members[0]].Kind, kind) {
			open = append(open, c)
		}
	}
	if len(open) == 0 || len(entries) == 0 {
		return entries
	}
	byStart := func(a, b int) int { return cmp.Compare(x.spans[a].StartTime, x.spans[b].StartTime) }
	slices.SortStableFunc(open, func(a, b *traceCall) int { return byStart(a.members[0], b.members[0]) })
	slices.SortStableFunc(entries, byStart)
	type key struct {
		name, op, code string
		loose          bool // ad eşleşmesi yok
	}
	keyOf := func(i int) key {
		sp := x.spans[i]
		k := key{op: traceFlowOp(sp), code: traceCallOutcomeOf(sp).Text}
		if x.entry(i) {
			k.name, k.loose = tracePeerLabel(sp.ServiceName), true
			return k
		}
		p := tracechain.PeerOf(sp)
		k.op = traceFlowOp(sp, p.Target)
		k.name = tracePeerLabel(p.Target)
		k.loose = p.Kind != "db" && (p.Kind == "name" || !x.services[strings.ToLower(p.Target)] && !x.services[k.name])
		return k
	}
	method := func(op string) string { m, _, _ := strings.Cut(op, " "); return m }
	stages := []struct {
		named, timed bool
		key          func(key) string
	}{
		{true, true, func(k key) string { return k.name + "\x00" + k.op }},
		{true, true, func(k key) string { return k.name }},
		{true, false, func(k key) string { return k.name }},
		{false, true, func(k key) string { return k.op + "\x00" + k.code }},
		{false, true, func(k key) string { return k.op }},
		{false, true, func(k key) string { return method(k.op) + "\x00" + k.code }},
		{false, true, func(k key) string { return method(k.op) }},
		{false, true, func(key) string { return "" }},
	}
	keys := make(map[int]key, len(open)+len(entries))
	for _, c := range open {
		keys[c.members[0]] = keyOf(c.members[0])
	}
	for _, e := range entries {
		keys[e] = keyOf(e)
	}
	for _, st := range stages {
		buckets := map[string][]*traceCall{}
		for _, c := range open {
			if k := keys[c.members[0]]; c.callee < 0 && (st.named || k.loose) {
				buckets[st.key(k)] = append(buckets[st.key(k)], c)
			}
		}
		var rest []int
		for _, e := range entries {
			k, sp := st.key(keys[e]), x.spans[e]
			q := buckets[k]
			for st.timed && kind == "client" && len(q) > 0 && traceSpanEnd(x.spans[q[0].members[0]])+tracePairSlackNs < sp.StartTime {
				q = q[1:] // bu çağrı sonraki SERVER'lar başlamadan da bitmişti
			}
			if len(q) == 0 || (st.timed && x.spans[q[0].members[0]].StartTime > sp.StartTime+tracePairSlackNs) {
				buckets[k], rest = q, append(rest, e)
				continue
			}
			q[0].callee, q[0].members = e, append(q[0].members, e)
			buckets[k] = q[1:]
		}
		if entries = rest; len(entries) == 0 {
			break
		}
	}
	return entries
}

func traceSpanEnd(sp chstore.SpanRow) int64 { return sp.StartTime + tracechain.SpanDurNs(sp) }

// describe — çağrının adı, işlemi, sonucu ve süresi; metinler ana yol satırıyla (traceFlowRows) aynı kuraldan.
func (x *traceCallIndex) describe(c *traceCall) {
	outer := x.spans[c.members[0]]
	c.start, c.end = outer.StartTime, traceSpanEnd(outer)
	c.traceCallOutcome = traceCallOutcomeOf(outer)
	if c.callee == c.members[0] {
		c.to, c.op = outer.ServiceName, traceFlowOp(outer)
		c.trim()
		return
	}
	async := strings.EqualFold(outer.Kind, "producer")
	name := outer
	for _, m := range c.members[1:] {
		if async || m == c.callee {
			continue
		}
		c.traceCallOutcome = traceCallJoin(traceCallOutcomeOf(x.spans[m]), c.traceCallOutcome)
		if tracechain.PeerOf(name).Kind == "name" {
			name = x.spans[m]
		}
	}
	p := tracechain.PeerOf(name)
	c.to, c.op = p.Target, traceFlowOp(name, p.Target)
	if c.callee >= 0 && (!async || p.Kind == "name") {
		callee := x.spans[c.callee]
		c.to = callee.ServiceName
		if traceFlowPath(callee) != "" || traceFlowPath(name) == "" {
			c.op = traceFlowOp(callee)
		}
		if !async { // mesajı alan tarafın sonucu gönderenin çağrısını değiştirmez
			c.traceCallOutcome = traceCallJoin(traceCallOutcomeOf(callee), c.traceCallOutcome)
		}
	}
	c.trim()
}

func (c *traceCall) trim() {
	c.to, c.op = traceFlowMid(c.to, traceFlowSvcRunes), traceFlowMid(c.op, traceFlowOpRunes)
}

// callOf — spans[i]'yi taşıyan çağrı (durağın çağrıları içinde); yoksa nil.
func (x *traceCallIndex) callOf(owner, i int) *traceCall {
	for _, c := range x.callsOf(owner) {
		if slices.Contains(c.members, i) {
			return c
		}
	}
	return nil
}

// traceEarlierTries — c'nin önceki hatalı denemeleri: aynı hedef ve işlem, üst üste binmeden art arda.
func traceEarlierTries(calls []*traceCall, c *traceCall) []*traceCall {
	var out []*traceCall
	cur := c
	for i := slices.Index(calls, c) - 1; i >= 0; i-- {
		o := calls[i]
		if !o.same(c) {
			continue
		}
		if o.Class != traceCallBad || o.end > cur.start {
			break
		}
		out = append(out, o)
		cur = o
	}
	return out
}

// lastTry — SAF: zincir kuralı eşit derinlikte ilk hatayı seçer, yani yeniden denenen çağrının İLK denemesini.
// Ana yolda son deneme gösterilir; yalnız son deneme aynı servislerden geçerek aynı biçimde düştüyse.
func (x *traceCallIndex) lastTry(path []chstore.SpanRow) []chstore.SpanRow {
	for j := 0; j < len(path); j++ {
		i := x.byID[path[j].SpanID]
		client := x.out(i)
		if !client && (!x.entry(i) || (j > 0 && x.out(x.byID[path[j-1].SpanID]))) {
			continue // iç adım ya da önceki satırdaki çağrının karşı tarafı
		}
		o := x.owner(i)
		if o < 0 {
			continue
		}
		c := x.callOf(o, i)
		if c == nil || c.Class != traceCallBad {
			continue
		}
		calls, last := x.callsOf(o), c
		for _, n := range calls[slices.Index(calls, c)+1:] {
			if !n.same(c) {
				continue
			}
			if n.Class != traceCallBad || n.start < last.end {
				break
			}
			last = n
		}
		from := last.members[0]
		if !client {
			from = last.callee
		}
		if last == c || from < 0 {
			continue
		}
		var sub []chstore.SpanRow
		stack := []int{from}
		for n := 0; len(stack) > 0 && n < len(x.spans); n++ {
			k := stack[len(stack)-1]
			sub = append(sub, x.spans[k])
			stack = append(stack[:len(stack)-1], x.kids[x.spans[k].SpanID]...)
		}
		ch := tracechain.Of(sub)
		if !ch.OK || len(ch.Hops) != len(path)-j {
			continue
		}
		next := slices.Clone(path[:j])
		for h := len(ch.Hops) - 1; h >= 0; h-- {
			sp, old := ch.Hops[h].Span, path[len(next)]
			if sp.ServiceName != old.ServiceName || sp.Kind != old.Kind || sp.Name != old.Name {
				next = nil
				break
			}
			next = append(next, sp)
		}
		if next != nil {
			path = next
		}
	}
	return path
}

// traceCallGroup — aynı durağın aynı hedefe ve işleme giden, aynı sınıftaki çağrıları.
type traceCallGroup struct {
	owner   int
	calls   int
	top     *traceCall // en uzunu
	results map[string]int
}

func (g *traceCallGroup) maxMs() float64 { return float64(g.top.end-g.top.start) / 1e6 }

// result — en çok görülen sonuç; eşitlikte en uzun çağrınınki.
func (g *traceCallGroup) result() string {
	best := g.top.Text
	for r, n := range g.results {
		if n > g.results[best] || (n == g.results[best] && best != g.top.Text && r < best) {
			best = r
		}
	}
	return best
}

func (g *traceCallGroup) target() traceEvTarget {
	t := traceEvTarget{To: g.top.to, Op: g.top.op, Result: g.result(), Count: g.calls, MaxMs: g.maxMs(), OK: g.top.Class == traceCallOK}
	if t.Op == t.To {
		t.Op = ""
	}
	return t
}

// traceCallGroups — gruplar, uzundan kısaya.
func traceCallGroups(owner int, calls []*traceCall, class traceCallClass) []*traceCallGroup {
	var out []*traceCallGroup
	at := map[[3]string]*traceCallGroup{}
	for _, c := range calls {
		if c.Class != class {
			continue
		}
		k := [3]string{c.to, c.op}
		if class == traceCallClient {
			k[2] = c.Text // gri satırda koduyla yazılır
		}
		g := at[k]
		if g == nil {
			g = &traceCallGroup{owner: owner, top: c, results: map[string]int{}}
			at[k], out = g, append(out, g)
		}
		g.calls++
		g.results[c.Text]++
		if c.end-c.start > g.top.end-g.top.start {
			g.top = c
		}
	}
	sortTraceCallGroups(out)
	return out
}

func sortTraceCallGroups(g []*traceCallGroup) {
	slices.SortStableFunc(g, func(a, b *traceCallGroup) int { return cmp.Compare(b.maxMs(), a.maxMs()) })
}

func traceCallCount(g []*traceCallGroup) (n int) {
	for _, x := range g {
		n += x.calls
	}
	return n
}

func traceTargets(g []*traceCallGroup) []traceEvTarget {
	out := make([]traceEvTarget, 0, len(g))
	for _, x := range g {
		out = append(out, x.target())
	}
	return out
}

// branches — satırlara öteki çağrıları ve deneme sayısını yazar, hatalı kolları döner. path: ana yolun tamamı;
// rows: çizilen (kısaltılmış olabilir) satırlar.
func (x *traceCallIndex) branches(path []chstore.SpanRow, rows []traceEvFlow) traceFlowBranches {
	onPath := make(map[int]bool, len(path))
	for _, sp := range path {
		onPath[x.byID[sp.SpanID]] = true
	}
	rowOf := map[int]*traceEvFlow{}  // durağın kendi span'i → o duraktan çıkan ilk görünen satır
	rowFor := map[int]*traceEvFlow{} // span → satırı
	for r := range rows {
		for _, id := range rows[r].covers {
			rowFor[x.byID[id]] = &rows[r]
		}
		if o := x.owner(x.byID[rows[r].covers[0]]); o >= 0 && rowOf[o] == nil {
			rowOf[o] = &rows[r]
		}
	}
	var bad []*traceCallGroup
	done := map[int]bool{}
	for _, sp := range path {
		o := x.owner(x.byID[sp.SpanID])
		if o < 0 || done[o] {
			continue
		}
		done[o] = true
		calls := x.callsOf(o)
		var main *traceCall
		for _, c := range calls {
			if slices.ContainsFunc(c.members, func(m int) bool { return onPath[m] }) {
				main = c
				break
			}
		}
		if main == nil { // ana yol bu duraktan çağrıyla çıkmıyor: son durak
			continue
		}
		skip := map[*traceCall]bool{main: true}
		tries := traceEarlierTries(calls, main)
		for _, t := range tries {
			skip[t] = true
		}
		for _, m := range main.members {
			if r := rowFor[m]; r != nil && len(tries) > 0 {
				r.Attempt = len(tries) + 1
				break
			}
		}
		if x.out(o) { // iç içe istemci: dıştaki çağrı zaten sayıldı
			continue
		}
		rest := slices.DeleteFunc(slices.Clone(calls), func(c *traceCall) bool { return skip[c] })
		failed := traceCallGroups(o, rest, traceCallBad)
		bad = append(bad, failed...)
		if r := rowOf[o]; r != nil {
			r.Others = traceOthersOf(traceCallGroups(o, rest, traceCallOK), traceCallGroups(o, rest, traceCallClient), failed)
		}
	}
	if len(bad) == 0 {
		return traceFlowBranches{}
	}
	sortTraceCallGroups(bad)
	var out traceFlowBranches
	for _, g := range bad[:min(len(bad), traceArmsMax)] {
		t := g.target()
		a := traceEvArm{Count: g.calls, MaxMs: t.MaxMs, Row: traceEvFlow{SpanID: x.spans[g.top.members[0]].SpanID,
			From: traceFlowMid(x.spans[g.owner].ServiceName, traceFlowSvcRunes), To: g.top.to, Op: g.top.op, Result: t.Result, Failed: true, DurMs: t.MaxMs}}
		for _, m := range g.top.members {
			a.Row.covers = append(a.Row.covers, x.spans[m].SpanID)
		}
		if r := rowOf[g.owner]; r != nil {
			a.FromSpanID = r.SpanID
		}
		out.Arms = append(out.Arms, a)
	}
	if rest := bad[len(out.Arms):]; len(rest) > 0 {
		out.More = &traceEvArmsMore{Calls: traceCallCount(rest), Targets: traceTargets(rest[:min(len(rest), traceTargetsMax)])}
	}
	return out
}

func traceOthersOf(ok, client, failed []*traceCallGroup) *traceEvOthers {
	if len(ok)+len(client)+len(failed) == 0 {
		return nil
	}
	o := &traceEvOthers{Calls: traceCallCount(ok), Client: traceCallCount(client), Failed: traceCallCount(failed)}
	if len(ok) > 0 {
		o.MaxMs = ok[0].maxMs()
	}
	if o.Failed == 1 {
		o.FailedTo = failed[0].top.to
	}
	soft := min(len(client), max(traceTargetsSoft, traceTargetsMax-len(ok)))
	soft = min(soft, traceTargetsMax)
	shown := append(slices.Clone(client[:soft]), ok[:min(len(ok), traceTargetsMax-soft)]...)
	sortTraceCallGroups(shown)
	o.Targets = traceTargets(shown)
	o.More = o.Calls + o.Client - traceCallCount(shown)
	return o
}

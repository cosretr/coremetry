package api

// explain_trace_branch_pair.go — aynı üst span'e bağlı CLIENT ile SERVER'ın (PRODUCER ile CONSUMER'ın) aynı çağrı
// olup olmadığı. SAF. Yanlış ad yazmaktansa iki ayrı çağrı saymak yeğdir: ad uyuşmuyorsa yol, metot ve sonuç
// çelişmemeli; yol da kanıt vermiyorsa iki yönde de tek aday olmalı. İş span sayısıyla doğrusal (sıralama hariç).

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

const (
	tracePairSlackNs  = 50_000_000 // saat farkı payı; yalnız adı ya da yolu uyuşan çiftte, kapsayan çağrı yoksa
	tracePairAny      = -1         // zamana bakma
	tracePairScansMax = 32         // bu kadar farklı aday arasında seçim yapılmaz
)

func traceSpanEnd(sp chstore.SpanRow) int64 { return sp.StartTime + tracechain.SpanDurNs(sp) }

// tracePeerLabel — hedef adının karşılaştırma biçimi: host'un ilk parçası, küçük harf.
func tracePeerLabel(s string) string {
	s, _, _ = strings.Cut(strings.ToLower(s), ".")
	s, _, _ = strings.Cut(s, ":")
	return s
}

// tracePairKey — eşlemede karşılaştırılanlar.
type tracePairKey struct {
	name, op     string
	method, path string // işlemden; "" = bilinmiyor
	code         string
	class        traceCallClass
	coded        bool
	loose        bool // hedef trace'teki bir servis ya da veritabanı değil: ad eşleşmesi beklenmez
}

func (x *traceCallIndex) pairKey(i int) tracePairKey {
	sp := x.spans[i]
	o := traceCallOutcomeOf(sp)
	k := tracePairKey{code: o.Text, class: o.Class, coded: o.Coded}
	if x.entry(i) {
		k.name, k.op, k.loose = tracePeerLabel(sp.ServiceName), traceFlowOp(sp), true
	} else {
		p := tracechain.PeerOf(sp)
		k.name, k.op = tracePeerLabel(p.Target), traceFlowOp(sp, p.Target)
		k.loose = p.Kind != "db" && (p.Kind == "name" || !x.services[strings.ToLower(p.Target)] && !x.services[k.name])
	}
	k.method, k.path = tracePairOp(k.op)
	return k
}

// tracePairOp — SAF: işlem metninden metot ve yol; RPC adında ("paket.Servis/Metot") yol adın kendisi.
func tracePairOp(op string) (method, path string) {
	first, rest, _ := strings.Cut(op, " ")
	switch first {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		method, op = first, strings.TrimSpace(rest)
	}
	if strings.Contains(op, "://") {
		_, op = tracechain.URLHostPath(op)
	}
	if strings.Contains(op, "/") && !strings.Contains(op, " ") {
		path = op
	}
	return method, path
}

// tracePathSame — SAF: yollar aynı mı; kalıp parçası ({id}, :id, *) her değere uyar.
func tracePathSame(a, b string) bool {
	if a == b {
		return true
	}
	x, y := strings.Split(strings.Trim(a, "/"), "/"), strings.Split(strings.Trim(b, "/"), "/")
	wild := func(s string) bool { return s != "" && strings.ContainsRune("{:*<", rune(s[0])) }
	return len(x) == len(y) && !slices.ContainsFunc(x, func(s string) bool { y0 := y[0]; y = y[1:]; return s != y0 && !wild(s) && !wild(y0) })
}

// fits — adı uyuşmayan iki uç aynı çağrı OLABİLİR mi: bilinen hiçbir şey çelişmiyor. Kodsuz ve hatasız uç,
// 4xx ile çelişmez (SERVER 4xx'te durumu boş bırakır).
func (k tracePairKey) fits(o tracePairKey) bool {
	quiet := func(a, b tracePairKey) bool { return a.class == traceCallClient && b.class == traceCallOK && !b.coded }
	return (k.method == "" || o.method == "" || k.method == o.method) &&
		(k.path == "" || o.path == "" || tracePathSame(k.path, o.path)) &&
		(k.class == o.class || quiet(k, o) || quiet(o, k))
}

// pairSiblings — aynı üst span'e bağlı SERVER / CONSUMER'ları karşı tarafı görünmeyen çağrılarla eşler, kalanları
// döner. Önce SERVER'ı zamanca içine alan çağrı, saat farkı payı yalnız ondan sonra: payla başlamak, hızlı
// reddedilen ilk denemeyi ikincinin SERVER'ına bağlardı. Aynı ad ve işlemde önce sonucu da aynı olan.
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
	keys := make(map[int]tracePairKey, len(open)+len(entries))
	for _, c := range open {
		keys[c.members[0]] = x.pairKey(c.members[0])
	}
	for _, e := range entries {
		keys[e] = x.pairKey(e)
	}
	end := func(c *traceCall) int64 {
		if kind != "client" { // mesaj gönderildikten sonra da alınabilir
			return math.MaxInt64 - tracePairSlackNs
		}
		return traceSpanEnd(x.spans[c.members[0]])
	}
	name := func(k tracePairKey) string { return k.name }
	op := func(k tracePairKey) string { return k.name + "\x00" + k.op }
	opCode := func(k tracePairKey) string { return op(k) + "\x00" + k.code }
	pathCode := func(k tracePairKey) string { return k.op + "\x00" + k.code }
	pathClass := func(k tracePairKey) string { return k.op + "\x00" + strconv.Itoa(int(k.class)) }
	for _, st := range []struct {
		named bool
		slack int64
		key   func(tracePairKey) string
	}{
		{true, 0, opCode}, {true, 0, op}, {true, tracePairSlackNs, opCode}, {true, tracePairSlackNs, op},
		{true, 0, name}, {true, tracePairSlackNs, name}, {true, tracePairAny, name},
		{false, 0, pathCode}, {false, 0, pathClass}, {false, tracePairSlackNs, pathCode}, {false, tracePairSlackNs, pathClass},
	} {
		buckets := map[string][]*traceCall{}
		for _, c := range open {
			if k := keys[c.members[0]]; c.callee < 0 && (st.named || (k.loose && k.path != "")) {
				buckets[st.key(k)] = append(buckets[st.key(k)], c)
			}
		}
		var rest []int
		for _, e := range entries {
			k, at := st.key(keys[e]), x.spans[e].StartTime
			q := buckets[k]
			for st.slack != tracePairAny && len(q) > 0 && end(q[0])+st.slack < at {
				q = q[1:] // bu çağrı sonraki SERVER'lar başlamadan da bitmişti
			}
			buckets[k] = q
			if len(q) == 0 || (st.slack != tracePairAny && x.spans[q[0].members[0]].StartTime > at+st.slack) {
				rest = append(rest, e)
				continue
			}
			q[0].pair(e)
			buckets[k] = q[1:]
		}
		if entries = rest; len(entries) == 0 {
			return entries
		}
	}
	return x.pairByTime(slices.DeleteFunc(open, func(c *traceCall) bool { return c.callee >= 0 || !keys[c.members[0]].loose }), entries, keys, end)
}

func (c *traceCall) pair(e int) { c.callee, c.members = e, append(c.members, e) }

// pairByTime — ne adı ne yolu kanıt olan uçlar: yalnız zamanca içinde, çelişmeyen ve iki yönde de TEK aday varsa.
// Anahtarı aynı olan çağrılar tek aday sayılır. open ve entries başlangıç sıralı.
func (x *traceCallIndex) pairByTime(open []*traceCall, entries []int, keys map[int]tracePairKey, end func(*traceCall) int64) []int {
	next := make([]int, len(entries)) // anahtarı farklı ilk sonraki uç
	for i := len(entries) - 1; i >= 0; i-- {
		if next[i] = i + 1; i+1 < len(entries) && keys[entries[i]] == keys[entries[i+1]] {
			next[i] = next[i+1]
		}
	}
	only := func(c *traceCall) bool {
		k, found, n := keys[c.members[0]], -1, 0
		i, _ := slices.BinarySearchFunc(entries, x.spans[c.members[0]].StartTime, func(e int, at int64) int { return cmp.Compare(x.spans[e].StartTime, at) })
		for ; i < len(entries) && x.spans[entries[i]].StartTime <= end(c); i = next[i] {
			if n++; n > tracePairScansMax {
				return false
			}
			if e := entries[i]; k.fits(keys[e]) {
				if found >= 0 && keys[found] != keys[e] {
					return false
				}
				found = e
			}
		}
		return found >= 0
	}
	ending := slices.Clone(open)
	slices.SortStableFunc(ending, func(a, b *traceCall) int { return cmp.Compare(end(a), end(b)) })
	live := map[tracePairKey]int{} // süren, eşlenmemiş çağrılar
	queue := map[tracePairKey][]*traceCall{}
	drop := func(k tracePairKey) {
		if live[k]--; live[k] == 0 {
			delete(live, k)
		}
	}
	var rest []int
	for _, e := range entries {
		at := x.spans[e].StartTime
		for ; len(open) > 0 && x.spans[open[0].members[0]].StartTime <= at; open = open[1:] {
			k := keys[open[0].members[0]]
			live[k]++
			if only(open[0]) {
				queue[k] = append(queue[k], open[0])
			}
		}
		for ; len(ending) > 0 && end(ending[0]) < at; ending = ending[1:] {
			if ending[0].callee < 0 {
				drop(keys[ending[0].members[0]])
			}
		}
		var pick tracePairKey
		n := 0
		if len(live) <= tracePairScansMax {
			for k := range live {
				if k.fits(keys[e]) {
					pick, n = k, n+1
				}
			}
		}
		q := queue[pick]
		for n == 1 && len(q) > 0 && end(q[0]) < at {
			q = q[1:]
			queue[pick] = q
		}
		if n != 1 || len(q) == 0 {
			rest = append(rest, e)
			continue
		}
		q[0].pair(e)
		queue[pick] = q[1:]
		drop(pick)
	}
	return rest
}

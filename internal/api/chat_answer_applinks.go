package api

// chat_answer_applinks.go — v0.10.2533 (docs/cosre/chat-improvement-audit.md
// §3 "Link", dilim 6): modelin final cevaba yazdığı UYGULAMA İÇİ linkler.
//
// sanitizeAnswerLinks (chat_answer_links.go) yalnız mutlak linklere bakar;
// model "/traces/<uydurma id>" ya da var olmayan bir sayfa yolunu kök-göreli
// yazınca link sohbette tıklanır kalıyordu (chatLinks.ts "relative"). Bu
// dosya cevap dikişinde (answer_seam.go answer) doğrulayıcının topladığı
// kanıtla (turun TAM araç çıktıları, araç argümanları, önsözler, operatör
// metni — answerVerifyTurn) ve cevap olayının sunucu linkleriyle (çip
// href'leri, allowedLinks, kanıt çiplerinin href'leri) her linki denetler.
//
// Sıra (karar tablosu, chat_answer_applinks_test.go):
//
//	(a) kanonik biçimi (yol harf duyarsız, sondaki "/" yok, sorgu sırasız ve
//	    kodlamasız, parça yok) doğrulanmış bir linkle aynı      → KALIR
//	(b) yol bilinen bir uygulama rotası (App.tsx) ve taşıdığı kimlikler
//	    (yol parametresi + kimlik sorgu alanları) kanıtta geçiyor → KALIR
//	(c) kimliklerinin hepsini taşıyan, aynı (ya da tekil/çoğul) kök yollu
//	    doğrulanmış link var                                    → DEĞİŞİR
//	(d) hiçbiri                                                 → SÖKÜLÜR
//	    (markdown linkte etiket metni kalır; cümle bozulmaz)
//
// Şüphede KALIR: kimlik dışı sorgu alanları (range, sort, tab, q …)
// denetlenmez; kimlik kanıtta harf duyarsız alt dizgi olarak aranır. Çıplak
// kök-göreli yol arayüzde tıklanmaz (chatInline.ts yalnız markdown ve http
// linki çizer): ilk parçası bilinen bir rota kökü değilse link sayılmaz (dosya
// yolu olabilir); öyleyse (a)/(b) geçmezse (c) ile değişir, yoksa metne
// dokunulmaz ve yalnız sayılır. Kod çiti ve satır içi kod hiç denetlenmez.
// Dış (http/https) linke dokunulmaz.

import (
	"context"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// appLinkRoutes — frontend/src/App.tsx rotaları ("*" hariç). Eşitlik testi:
// TestAppLinkRoutesMatchAppTsx. ":id" kimlik, ":tab" / ":section" değil.
var appLinkRoutes = []string{
	"/", "/admin/:tab", "/ai", "/alerts", "/anomalies", "/anomalies/:id", "/anomalies/ml/:id", "/clusters",
	"/cosre", "/cosre/shared/:id", "/dashboard", "/dashboards", "/database", "/databases",
	"/databases/slow-queries", "/databases/statement", "/deployment-report", "/deploys", "/design",
	"/endpoint", "/endpoints", "/entity", "/errors", "/events", "/exceptions", "/explore", "/external",
	"/external/group", "/external/host",
	"/hosts", "/hosts/install", "/inbox", "/incident", "/incidents", "/login", "/logs", "/messaging", "/messaging/topic",
	"/metrics", "/monitors", "/now", "/pod", "/problems", "/profile", "/profiling", "/public-status",
	"/public/trace", "/rollouts", "/runbook", "/runbook-exec", "/runbooks", "/search", "/service",
	"/service-map", "/service/backtrace", "/services", "/settings", "/settings/:section", "/shift",
	"/slos", "/sre/report/:id", "/status", "/system", "/system/:tab", "/topology", "/trace",
	"/trace/compare", "/traces", "/users", "/users/:id", "/watchers",
}

// appLinkUIParams — kimlik taşımayan yol parametreleri.
var appLinkUIParams = map[string]bool{"tab": true, "section": true}

// appLinkIdentityKeys — değeri kanıtta aranan sorgu alanları (küçük harf).
// Listede olmayan alan (range, sort, order, tab, src, env, q, hasError …)
// denetlenmez: şüphede link kalır.
var appLinkIdentityKeys = map[string]bool{
	"service": true, "services": true, "svc": true, "name": true, "operation": true, "op": true,
	"traceid": true, "trace": true, "id": true, "spanid": true, "pod": true, "cluster": true,
	"namespace": true, "ns": true, "workload": true, "deployment": true, "host": true, "node": true,
	"container": true, "endpoint": true, "route": true, "db": true, "database": true, "statement": true,
	"topic": true, "problem": true, "problemid": true, "incident": true, "entity": true,
	"requestid": true, "exception": true, "fingerprint": true,
}

// appLinkRoots — rotaların ilk yol parçaları (çıplak yol tespiti).
var appLinkRoots = func() map[string]bool {
	out := map[string]bool{}
	for _, r := range appLinkRoutes {
		if seg := appLinkFirstSeg(r); seg != "" {
			out[seg] = true
		}
	}
	return out
}()

// appLinkValidatedMax — kanıttan çıkarılan doğrulanmış link tavanı (bellek).
const appLinkValidatedMax = 4096

// appLinkStats — bir cevabın link denetimi sayaçları.
type appLinkStats struct {
	Checked  int // denetlenen link (markdown + çıplak rota yolu)
	Replaced int // (c) doğrulanmış eşiyle değişen
	Dropped  int // (d) sökülen markdown link
	Bare     int // (d) doğrulanmayan çıplak yol — tıklanmaz, metne dokunulmadı
}

// compact — verify kolonundaki ek: " links=denetlenen/değişen/sökülen/çıplak".
func (s appLinkStats) compact() string {
	if s.Checked == 0 {
		return ""
	}
	return " links=" + strconv.Itoa(s.Checked) + "/" + strconv.Itoa(s.Replaced) + "/" + strconv.Itoa(s.Dropped) + "/" + strconv.Itoa(s.Bare)
}

// appLinkCheckOn — anahtar: v2 VE cosre_conversation.linkCheck = on.
// Kanıt doğrulayıcının toplayıcısından gelir; o yoksa (verification=off)
// dikiş denetimi atlar.
func appLinkCheckOn(ctx context.Context) bool {
	return cosreV2Marked(ctx) && chstore.CurrentCosreConversation().LinkCheck == chstore.CosreLinkCheckOn
}

// appLinkRef — bir linkin ayrıştırılmış hâli.
type appLinkRef struct {
	raw  string
	key  string   // kanonik anahtar ("" = ayrıştırılamadı)
	path string   // küçük harf, sondaki "/" yok
	root string   // ilk yol parçası
	ids  []string // linkin kimlik değerleri (küçük harf)
	vals []string // doğrulanmış linkte: bütün yol parçaları + bütün sorgu değerleri
}

// appLinkEvidence — turun doğrulanmış kümesi.
type appLinkEvidence struct {
	hay   string // kanıt metni (küçük harf, JSON kaçışı ve URL kodlaması çözülmüş)
	links []appLinkRef
	keys  map[string]bool
}

var (
	// appLinkRelRe — metindeki kök-göreli yol (öncesi harf/rakam/yol karakteri değil).
	appLinkRelRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.~%/:-])(/[A-Za-z][^\s"'<>()\[\]{}\\` + "`" + `]*)`)
	// appLinkAbsRe — mutlak URL'nin yol kısmı (kendi kurulumumuzun linki de olabilir).
	appLinkAbsRe = regexp.MustCompile(`https?://[^/\s"'<>]+(/[^\s"'<>()\[\]{}\\` + "`" + `]*)`)
	// appLinkMDRe — markdown link, kök-göreli hedef ("//host" ve "/\" değil).
	appLinkMDRe = regexp.MustCompile(`(!?)\[([^\]\n]*)\]\((/[^\s)]*)\)`)
	// appLinkBareRe — çıplak kök-göreli yol (öncesi boşluk / satır başı / açılış işareti).
	appLinkBareRe = regexp.MustCompile(`(^|[\s(«"'])(/[A-Za-z][^\s"'<>()\[\]{}\\` + "`" + `]*)`)
)

// newAppLinkEvidence — SAF: kanıt metinleri + sunucunun cevap linkleri.
func newAppLinkEvidence(texts, hrefs []string) *appLinkEvidence {
	ev := &appLinkEvidence{keys: map[string]bool{}}
	var hay strings.Builder
	add := func(raw string) {
		if len(ev.links) >= appLinkValidatedMax {
			return
		}
		raw = strings.TrimRight(raw, ".,;:!?*_~")
		r := parseAppLink(raw)
		if r.key == "" || ev.keys[r.key] {
			return
		}
		ev.keys[r.key] = true
		ev.links = append(ev.links, r)
	}
	for _, h := range hrefs {
		if !isSameOriginPath(h) {
			if isHTTPURL(h) {
				if m := appLinkAbsRe.FindStringSubmatch(h); m != nil {
					add(m[1])
				}
			}
			continue
		}
		add(h)
		hay.WriteString(appLinkDecode(h))
		hay.WriteByte('\n')
	}
	for _, t := range texts {
		t = appLinkJSONUnescape(t)
		hay.WriteString(t)
		hay.WriteByte('\n')
		if d := appLinkDecode(t); d != t {
			hay.WriteString(d)
			hay.WriteByte('\n')
		}
		if !strings.Contains(t, "/") {
			continue
		}
		for _, m := range appLinkAbsRe.FindAllStringSubmatch(t, -1) {
			add(m[1])
		}
		for _, m := range appLinkRelRe.FindAllStringSubmatch(t, -1) {
			add(m[1])
		}
	}
	ev.hay = strings.ToLower(hay.String())
	return ev
}

// appLinkJSONUnescape — SAF: JSON kodlayıcının HTML kaçışları ve "\/".
func appLinkJSONUnescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	return strings.NewReplacer(`&`, "&", `<`, "<", `>`, ">", `=`, "=", `\/`, "/").Replace(s)
}

// appLinkDecode — SAF: URL kodlaması çözülmüş kopya (çözülemezse aynen).
func appLinkDecode(s string) string {
	if !strings.Contains(s, "%") && !strings.Contains(s, "+") {
		return s
	}
	if d, err := url.QueryUnescape(s); err == nil {
		return d
	}
	if d, err := url.PathUnescape(s); err == nil {
		return d
	}
	return s
}

func appLinkFirstSeg(p string) string {
	p = strings.TrimPrefix(p, "/")
	if i := strings.IndexAny(p, "/?#"); i >= 0 {
		p = p[:i]
	}
	return strings.ToLower(p)
}

// parseAppLink — SAF: kök-göreli linkin kanonik hâli. Ayrıştırılamazsa key "".
func parseAppLink(raw string) appLinkRef {
	r := appLinkRef{raw: raw}
	if !isSameOriginPath(raw) {
		return r
	}
	u, err := url.Parse(raw)
	if err != nil {
		return r
	}
	p := strings.ToLower(u.Path)
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
		if p == "" {
			p = "/"
		}
	}
	r.path, r.root = p, appLinkFirstSeg(p)
	q, _ := url.ParseQuery(u.RawQuery)
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, strings.ToLower(k))
	}
	sort.Strings(keys)
	lower := map[string][]string{}
	for k, vs := range q {
		lk := strings.ToLower(k)
		for _, v := range vs {
			lower[lk] = append(lower[lk], strings.ToLower(strings.TrimSpace(v)))
		}
	}
	var b strings.Builder
	b.WriteString(p)
	sep := byte('?')
	for _, k := range keys {
		vs := lower[k]
		sort.Strings(vs)
		for _, v := range vs {
			b.WriteByte(sep)
			sep = '&'
			b.WriteString(url.QueryEscape(k) + "=" + url.QueryEscape(v))
		}
		if appLinkIdentityKeys[k] {
			for _, v := range vs {
				if v != "" {
					r.ids = append(r.ids, v)
				}
			}
		}
		r.vals = append(r.vals, vs...)
	}
	r.key = b.String()
	segs := strings.Split(strings.TrimPrefix(p, "/"), "/")
	if len(segs) > 1 {
		r.vals = append(r.vals, segs[1:]...)
	}
	return r
}

// appLinkRouteIDs — SAF: yol bilinen bir rotaya uyuyorsa (true) yol
// parametrelerinin kimlik değerleri.
func appLinkRouteIDs(path string) ([]string, bool) {
	segs := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for _, rt := range appLinkRoutes {
		rs := strings.Split(strings.TrimPrefix(rt, "/"), "/")
		if len(rs) != len(segs) {
			continue
		}
		var ids []string
		ok := true
		for i, s := range rs {
			if strings.HasPrefix(s, ":") {
				if segs[i] == "" {
					ok = false
					break
				}
				if !appLinkUIParams[s[1:]] {
					ids = append(ids, segs[i])
				}
				continue
			}
			if s != segs[i] {
				ok = false
				break
			}
		}
		if ok {
			return ids, true
		}
	}
	return nil, false
}

type appLinkAct int

const (
	appLinkKeep appLinkAct = iota
	appLinkReplace
	appLinkDrop
)

// decide — SAF: tek link için karar (tablo testli).
func (ev *appLinkEvidence) decide(raw string) (string, appLinkAct) {
	r := parseAppLink(raw)
	if r.key == "" {
		for _, v := range ev.links { // ayrıştırılamayan: yalnız birebir eşi kurtarır
			if v.raw == raw {
				return "", appLinkKeep
			}
		}
		return "", appLinkDrop
	}
	if ev.keys[r.key] { // (a)
		return "", appLinkKeep
	}
	pathIDs, known := appLinkRouteIDs(r.path)
	ids := append(append([]string(nil), pathIDs...), r.ids...)
	if known && ev.allPresent(ids) { // (b)
		return "", appLinkKeep
	}
	if !known { // bilinmeyen rota: kökten sonraki yol parçaları kimlik sayılır
		segs := strings.Split(strings.TrimPrefix(r.path, "/"), "/")
		ids = append(append([]string(nil), segs[1:]...), r.ids...)
	}
	if v := ev.sameTarget(r, ids); v != "" { // (c)
		return v, appLinkReplace
	}
	return "", appLinkDrop // (d)
}

// allPresent — her kimlik kanıtta (harf duyarsız alt dizgi) geçiyor mu.
func (ev *appLinkEvidence) allPresent(ids []string) bool {
	for _, id := range ids {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" {
			continue
		}
		if !strings.Contains(ev.hay, id) {
			return false
		}
	}
	return true
}

// sameTarget — (c): kimliklerin hepsini taşıyan, kökü aynı (ya da tekil/çoğul
// eşi) doğrulanmış link; kimliksiz linkin eşi yok. Birden çoksa sonuncusu.
func (ev *appLinkEvidence) sameTarget(r appLinkRef, ids []string) string {
	var need []string
	for _, id := range ids {
		if id = strings.ToLower(strings.TrimSpace(id)); id != "" {
			need = append(need, id)
		}
	}
	if len(need) == 0 {
		return ""
	}
	out := ""
	for _, v := range ev.links {
		if !appLinkRootsAlike(r.root, v.root) {
			continue
		}
		if _, known := appLinkRouteIDs(v.path); !known {
			continue
		}
		has := map[string]bool{}
		for _, x := range v.vals {
			has[x] = true
		}
		all := true
		for _, id := range need {
			if !has[id] {
				all = false
				break
			}
		}
		if all {
			out = v.raw
		}
	}
	return out
}

// appLinkRootsAlike — SAF: aynı kök ya da tekil/çoğul eşi ("traces" ~ "trace").
func appLinkRootsAlike(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.TrimSuffix(a, "s") == strings.TrimSuffix(b, "s")
}

// checkAnswerAppLinks — SAF: metindeki uygulama içi linkleri denetler. Kod
// çiti ve satır içi kod atlanır.
func checkAnswerAppLinks(text string, ev *appLinkEvidence) (string, appLinkStats) {
	var st appLinkStats
	if ev == nil || !strings.Contains(text, "/") {
		return text, st
	}
	bare := func(seg string) string {
		return appLinkBareRe.ReplaceAllStringFunc(seg, func(m string) string {
			sub := appLinkBareRe.FindStringSubmatch(m)
			lead, raw := sub[1], sub[2]
			if !appLinkRoots[appLinkFirstSeg(raw)] {
				return m // rota kökü değil: link sayılmaz (dosya yolu olabilir)
			}
			path := strings.TrimRight(raw, ".,;:!?*_~")
			tail := raw[len(path):]
			st.Checked++
			repl, act := ev.decide(path)
			switch act {
			case appLinkReplace:
				st.Replaced++
				return lead + repl + tail
			case appLinkDrop:
				st.Bare++ // tıklanmaz; metin aynen kalır
			}
			return m
		})
	}
	md := func(m string) string {
		sub := appLinkMDRe.FindStringSubmatch(m)
		if sub[1] == "!" || !isSameOriginPath(sub[3]) {
			return m // görsel (arayüz çizmez) ya da "//host"
		}
		st.Checked++
		repl, act := ev.decide(sub[3])
		switch act {
		case appLinkReplace:
			st.Replaced++
			return "[" + sub[2] + "](" + repl + ")"
		case appLinkDrop:
			st.Dropped++
			return sub[2]
		}
		return m
	}
	out := mapOutsideCode(text, func(seg string) string {
		var b strings.Builder
		last := 0
		for _, loc := range appLinkMDRe.FindAllStringIndex(seg, -1) {
			b.WriteString(bare(seg[last:loc[0]])) // markdown linkin içi çıplak yol sayılmaz
			b.WriteString(md(seg[loc[0]:loc[1]]))
			last = loc[1]
		}
		b.WriteString(bare(seg[last:]))
		return b.String()
	})
	return out, st
}

// hasAppLinkCandidate — SAF: metinde denetlenecek bir link adayı var mı
// (kök-göreli markdown hedefi ya da rota kökünden başlayan çıplak yol).
func hasAppLinkCandidate(text string) bool {
	if strings.Contains(text, "](/") {
		return true
	}
	for _, m := range appLinkBareRe.FindAllStringSubmatch(text, -1) {
		if appLinkRoots[appLinkFirstSeg(m[2])] {
			return true
		}
	}
	return false
}

// mapOutsideCode — SAF: fn yalnız kod çiti ve satır içi kod DIŞINDAKİ
// parçalara uygulanır; kod parçaları bayt aynı kalır.
func mapOutsideCode(text string, fn func(string) string) string {
	var b strings.Builder
	var plain strings.Builder
	flush := func() {
		if plain.Len() > 0 {
			b.WriteString(mapOutsideInlineCode(plain.String(), fn))
			plain.Reset()
		}
	}
	fence := ""
	for _, ln := range strings.SplitAfter(text, "\n") {
		t := strings.TrimLeft(ln, " \t")
		if fence != "" {
			b.WriteString(ln)
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			flush()
			fence = t[:3]
			b.WriteString(ln)
			continue
		}
		plain.WriteString(ln)
	}
	flush()
	return b.String()
}

// mapOutsideInlineCode — SAF: `…` aralıkları korunur (kapanmayan ters tırnak düz metin).
func mapOutsideInlineCode(s string, fn func(string) string) string {
	if !strings.Contains(s, "`") {
		return fn(s)
	}
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '`')
		if i < 0 {
			b.WriteString(fn(s))
			return b.String()
		}
		n := 1
		for i+n < len(s) && s[i+n] == '`' {
			n++
		}
		tick := s[i : i+n]
		j := strings.Index(s[i+n:], tick)
		if j < 0 {
			b.WriteString(fn(s))
			return b.String()
		}
		end := i + n + j + n
		b.WriteString(fn(s[:i]))
		b.WriteString(s[i:end])
		s = s[end:]
	}
}

// answerPayloadHrefs — cevap olayının sunucu linkleri: çipler, allowedLinks,
// kanıt çiplerinin href'leri.
func answerPayloadHrefs(m map[string]any) []string {
	var out []string
	if ls, ok := m["links"].([]guidedAnswerLink); ok {
		for _, l := range ls {
			out = append(out, l.Href)
		}
	}
	if al, ok := m["allowedLinks"].([]string); ok {
		out = append(out, al...)
	}
	if evs, ok := m["evidence"].([]mcptools.ChatEvidence); ok {
		for _, e := range evs {
			if e.Href != "" {
				out = append(out, e.Href)
			}
		}
	}
	return out
}

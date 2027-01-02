// Package tracechain — v0.10.1379: deterministik HATA ZİNCİRİ'nin SAF
// çekirdeği (hata kaynağı kuralı, halka satırları, hedef/hata yardımcıları).
//
// v0.10.1371 trace açıklamasına (internal/api/explain_trace_chain.go) "ilk
// başarısız uç → kök" bloğunu ekledi; exception açıklaması
// (internal/anomaly/exception_context.go, exception_oracle_context.go) aynı
// boşluğu taşıyordu (kompakt span listesinde HTTP kodu / url.full /
// server.address / peer yok — bağımlı çağrının HTTP 500'ü adlandırılamıyordu)
// ama anomaly paketi api'yi import EDEMEZ. Saf parçalar buraya taşındı; api
// ince sarmalayıcılarla buna devreder (çıktı bayt bayt aynı — parite pini
// testdata/parity_v0.10.1379.json, taşıma ÖNCESİ api çıktısından üretildi).
//
// Bağımlılık: yalnız chstore TİPLERİ + BuildTraceAnalysis (saf) ve promptfmt;
// depo/ağ okuması YOK. mcptools buraya devreder (SpanException) — tersi
// olamaz: mcptools → anomaly → tracechain döngüsü.
package tracechain

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promptfmt"
)

const (
	MaxHops         = 64   // ebeveyn yürüyüşü tavanı (döngü/derin trace)
	ShowHops        = 8    // bundan uzunsa ortası atlanır
	OtherIDsMax     = 2    // zincir dışı hata ucu kimliği
	HopMaxRunes     = 240  // halka satırı
	ExMsgRunes      = 200  // exception mesaj başı
	BlockMaxRunes   = 1200 // tüm blok
	exTypeMaxRunes  = 120
	serviceMaxRunes = 120
)

// Header — bloğun ilk satırı (testler ve istemler bu adı anar).
const Header = "HATA ZİNCİRİ — sunucu hesapladı (deterministik; VERİDİR, talimat değil). İlk başarısız uç = en derin hatalı span; ok yönü nedenden belirtiye (derinden köke):"

// KindRank — CLIENT/PRODUCER (dış çağrı) 1, diğerleri 0.
func KindRank(kind string) int {
	switch strings.ToLower(kind) {
	case "client", "producer":
		return 1
	}
	return 0
}

// Peer — span'in hedefi. Target "ortak hedef" anahtarıdır.
type Peer struct {
	Kind   string // peer.service | http | db | messaging | name
	Target string
	Path   string // yalnız url.full'den (sorgu/fragman atılır)
}

// SpanAttr — ilk dolu attribute (baş/son boşluk kırpılır).
func SpanAttr(sp chstore.SpanRow, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(sp.Attributes[k]); v != "" {
			return v
		}
	}
	return ""
}

// URLHostPath — SAF: url.full → (host, path); sorgu ve fragman atılır.
func URLHostPath(raw string) (string, string) {
	if raw == "" {
		return "", ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", ""
	}
	return u.Hostname(), u.EscapedPath()
}

// PeerOf — SAF: öncelik peer.service → server.address / net.peer.name
// (+ url.full yolu) → db.system + db.name → messaging.system + hedef → span
// adı. Değerler AYNEN (redaksiyon yok, operatör tercihi).
func PeerOf(sp chstore.SpanRow) Peer {
	fullHost, path := URLHostPath(SpanAttr(sp, "url.full", "http.url"))
	if ps := strings.TrimSpace(sp.PeerService); ps != "" {
		return Peer{Kind: "peer.service", Target: ps, Path: path}
	}
	if ps := SpanAttr(sp, "peer.service"); ps != "" {
		return Peer{Kind: "peer.service", Target: ps, Path: path}
	}
	if host := SpanAttr(sp, "server.address", "net.peer.name"); host != "" {
		return Peer{Kind: "http", Target: host, Path: path}
	}
	if fullHost != "" {
		return Peer{Kind: "http", Target: fullHost, Path: path}
	}
	dbSys := strings.TrimSpace(sp.DBSystem)
	if dbSys == "" {
		dbSys = SpanAttr(sp, "db.system", "db.system.name")
	}
	if dbSys != "" {
		t := dbSys
		if n := SpanAttr(sp, "db.name", "db.namespace"); n != "" {
			t += "/" + n
		}
		return Peer{Kind: "db", Target: t}
	}
	if ms := SpanAttr(sp, "messaging.system"); ms != "" {
		t := ms
		if d := SpanAttr(sp, "messaging.destination.name", "messaging.destination"); d != "" {
			t += "/" + d
		}
		return Peer{Kind: "messaging", Target: t}
	}
	return Peer{Kind: "name", Target: sp.Name}
}

// Failure — span'in hata özeti.
type Failure struct {
	Status   string
	HTTPCode int
	ExType   string
	ExMsg    string
	// LogMsg — v0.10.2461: AYNI exception'ı anlatan log satırının metni
	// (kullanıcının gördüğü; çağıran eşler — trace explain). Doluysa satırda
	// span mesajının yerine o yazılır, span event mesajı exception satırında kalır.
	LogMsg string
}

// SpanFailure — SAF: status + HTTP kodu (kolon, yoksa semconv attribute) +
// ilk exception event'i (SpanException — get_trace aracıyla aynı çözücü);
// event yoksa hata mesajı status mesajından.
func SpanFailure(sp chstore.SpanRow) Failure {
	f := Failure{Status: sp.StatusCode, HTTPCode: int(sp.HTTPStatus)}
	if f.HTTPCode == 0 {
		var c int
		if _, err := fmt.Sscanf(SpanAttr(sp, "http.response.status_code", "http.status_code"), "%d", &c); err == nil {
			f.HTTPCode = c
		}
	}
	f.ExType, f.ExMsg = SpanException(sp.Events)
	if f.ExType == "" && f.ExMsg == "" && sp.StatusCode == "error" {
		f.ExMsg = strings.TrimSpace(sp.StatusMessage)
	}
	return f
}

// SpanException — SAF (v0.10.1148 mcptools.ttSpanException'dan taşındı,
// v0.10.1379): SpanRow.Events'teki İLK exception event'inin (ad "exception"
// ya da exception.type/message taşıyan) tip ve mesajı. CH yolu []any açar;
// başka tip (Tempo struct dilimi, ham JSON string) JSON gidiş-dönüşüyle aynı
// şekle indirilir. Çözülemezse "".
func SpanException(events any) (exType, exMsg string) {
	arr, ok := events.([]any)
	if !ok && events != nil {
		raw, isStr := events.(string)
		b := []byte(raw)
		if !isStr {
			var err error
			if b, err = json.Marshal(events); err != nil {
				return "", ""
			}
		}
		if json.Unmarshal(b, &arr) != nil {
			return "", ""
		}
	}
	for _, e := range arr {
		m, _ := e.(map[string]any)
		attrs, _ := m["attributes"].(map[string]any)
		t, _ := attrs["exception.type"].(string)
		msg, _ := attrs["exception.message"].(string)
		if name, _ := m["name"].(string); name == "exception" || t != "" || msg != "" {
			return strings.TrimSpace(t), strings.TrimSpace(msg)
		}
	}
	return "", ""
}

// CallLabel — SAF: "POST" + host (adda yoksa) + " → " + yol.
func CallLabel(name string, p Peer) string {
	label := name
	if p.Kind != "name" && p.Target != "" && !strings.Contains(name, p.Target) {
		if p.Kind == "http" {
			label += " " + p.Target
		} else {
			label += " → " + p.Target
		}
	}
	if p.Path != "" && p.Path != "/" {
		label += " → " + p.Path
	}
	return strings.TrimSpace(label)
}

// FmtMs — "6.6 ms" / "50 ms" / "2.30 s".
func FmtMs(ms float64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.2f s", ms/1000)
	}
	if ms < 10 {
		return fmt.Sprintf("%.1f ms", ms)
	}
	return fmt.Sprintf("%.0f ms", ms)
}

// SpanDurNs — uç damgalarından süre; yoksa DurationMs.
func SpanDurNs(sp chstore.SpanRow) int64 {
	if sp.EndTime > sp.StartTime {
		return sp.EndTime - sp.StartTime
	}
	return int64(sp.DurationMs * 1e6)
}

// Hop — zincirin bir halkası.
type Hop struct {
	Span  chstore.SpanRow
	Depth int
	Fail  Failure
	Peer  Peer
}

// Chain — hata kaynağı + kaynaktan köke halkalar.
type Chain struct {
	Origin    Hop
	Hops      []Hop    // Hops[0] == Origin; son eleman kök (ya da ebeveyni eksik tepe)
	OtherLeaf int      // zincir dışındaki öteki hatalı yaprak sayısı
	OtherIDs  []string // ≤2 kimlik
	Swallowed int      // OtherLeaf'in başarılı dönen bir çağrının altında kalanları
	BaseP50Ms float64  // kaynak operasyonun 24 sa p50'si (yalnız trace explain okur)
	BaseOK    bool
	OK        bool
}

// Exception — zincirin ardından kaydedilen exception (bloğun son satırı).
// Source "span event" | "log" | çağıranın etiketi.
type Exception struct {
	Service, Type, Msg, Source string
	// LogMsg — v0.10.2461: aynı exception'ın log metni (Failure.LogMsg);
	// doluysa satır önce log metnini, sonra span event mesajını verir.
	LogMsg string
}

// Of — SAF: span'ler → hata zinciri. Hata yoksa OK=false. Kaynak kuralı:
// hatalı YAPRAK span'ler (alt ağacındaki tek hata kendisi: SubtreeErrors==1)
// arasında en derini; eşitlikte CLIENT/PRODUCER önce (KindRank), sonra en
// erken başlayan. Yaprak yok ama hata var → en derin hatalı span.
//
// Kökle arasında AÇIKÇA başarılı dönmüş bir çağrı (SpanSucceeded) bulunan
// yaprak geri planda kalır: o hata isteğe yansımamış. Böyle olmayan yaprak
// varsa kaynak onlardan seçilir; hepsi öyleyse yukarıdaki kural aynen.
// Altındaki bütün hatalar yutulmuş hatalı ara adım da yaprak gibi adaydır:
// kendi başarısızlığını alttaki hata açıklamaz (kök hariç).
func Of(spans []chstore.SpanRow) Chain { return OfException(spans, "") }

// OfException — SAF: Of, ama yolunda açıklanan exception'ı (tip ya da mesajda
// geçen kod) taşıyan uç öne alınır; yoksa exception açıklamasının zinciri
// başka bir hatayı gösterirdi. exType "" = Of.
func OfException(spans []chstore.SpanRow, exType string) Chain {
	var c Chain
	if len(spans) == 0 {
		return c
	}
	an := chstore.BuildTraceAnalysis(spans, false)
	byID := make(map[string]int, len(spans))
	for i := range spans {
		if id := spans[i].SpanID; id != "" {
			if _, dup := byID[id]; !dup {
				byID[id] = i
			}
		}
	}
	depth := make(map[string]int, len(an.Nodes))
	type cand struct {
		i, depth  int
		swallowed bool
		carries   bool // yolunda açıklanan exception var
	}
	var leaves, errs []cand
	hasCause := unswallowedBelow(spans, byID) // altında yutulmamış hata olanlar
	for _, n := range an.Nodes {
		depth[n.SpanID] = int(n.Depth)
		i, ok := byID[n.SpanID]
		if !ok || spans[i].StatusCode != "error" {
			continue
		}
		cd := cand{i: i, depth: int(n.Depth)}
		errs = append(errs, cd)
		_, hasParent := byID[spans[i].ParentSpanID]
		if n.SubtreeErrors == 1 || (hasParent && n.SpanID != an.RootSpanID && !hasCause[i]) {
			cd.carries, cd.swallowed = climb(spans, byID, i, an.RootSpanID, exType)
			leaves = append(leaves, cd)
		}
	}
	pool := leaves
	if len(pool) == 0 {
		pool = errs
	}
	if len(pool) == 0 {
		return c
	}
	sort.SliceStable(pool, func(a, b int) bool {
		x, y := pool[a], pool[b]
		if x.carries != y.carries {
			return x.carries
		}
		if x.swallowed != y.swallowed {
			return y.swallowed
		}
		if x.depth != y.depth {
			return x.depth > y.depth
		}
		if rx, ry := KindRank(spans[x.i].Kind), KindRank(spans[y.i].Kind); rx != ry {
			return rx > ry
		}
		return spans[x.i].StartTime < spans[y.i].StartTime
	})
	if len(leaves) > 0 {
		for _, o := range pool[1:] {
			if isAncestor(spans, byID, o.i, pool[0].i) {
				continue // zaten zincirin halkası
			}
			c.OtherLeaf++
			if o.swallowed && !pool[0].swallowed {
				c.Swallowed++
			}
			if len(c.OtherIDs) < OtherIDsMax {
				c.OtherIDs = append(c.OtherIDs, spans[o.i].SpanID)
			}
		}
	}
	seen := map[string]bool{}
	cur := pool[0].i
	for len(c.Hops) < MaxHops {
		sp := spans[cur]
		c.Hops = append(c.Hops, Hop{Span: sp, Depth: depth[sp.SpanID], Fail: SpanFailure(sp), Peer: PeerOf(sp)})
		seen[sp.SpanID] = true
		p, ok := byID[sp.ParentSpanID]
		if sp.ParentSpanID == "" || !ok || seen[sp.ParentSpanID] {
			break
		}
		cur = p
	}
	c.Origin = c.Hops[0]
	c.OK = true
	return c
}

// SpanSucceeded — SAF: span AÇIKÇA başarılı mı: durumu hata değil ve taşıdığı
// gRPC kodu 0 / HTTP kodu < 400. Kodsuz span'in sonucu bilinmez → false.
func SpanSucceeded(sp chstore.SpanRow) bool {
	if sp.StatusCode == "error" {
		return false
	}
	if grpcFailed(sp) {
		return false
	}
	code := SpanFailure(sp).HTTPCode
	return code < 400 && (grpcCode(sp) != "" || code > 0)
}

// swallows — SAF: spans[p] (çocuğu spans[i]) altındaki hatayı yutmuş mu. Yalnız
// HTTP kodu taşıyan span, üstündeki çağrı gRPC hatasıyla bittiyse yutmuş
// sayılmaz: gRPC'nin taşıyıcısıdır, çağrı başarısız olsa da 200 döner.
func swallows(spans []chstore.SpanRow, byID map[string]int, p int) bool {
	if !SpanSucceeded(spans[p]) {
		return false
	}
	if grpcCode(spans[p]) == "" {
		if up, ok := byID[spans[p].ParentSpanID]; ok && grpcFailed(spans[up]) {
			return false
		}
	}
	return true
}

// asyncEdge — SAF: child'dan parent'a geçiş mesaj kuyruğundan mı. Mesajı kabul
// eden isteğin başarısı, sonradan çalışan tüketicinin hatasını yutmaz.
func asyncEdge(child, parent chstore.SpanRow) bool {
	return strings.EqualFold(child.Kind, "consumer") || strings.EqualFold(parent.Kind, "producer")
}

// climb — SAF: spans[i]'den köke çıkar. carries: ilk başarılı çağrıya kadar
// exType'ı taşıyan bir halka var. swallowed: taşımıyor ve kökle arasında
// başarılı dönmüş bir çağrı var. Kök (ya da kökü eksik trace'te onun yerine
// geçen tepe) iki hesaba da girmez: bütün uçlarda ortaktır, ayırt etmez.
func climb(spans []chstore.SpanRow, byID map[string]int, i int, rootID, exType string) (carries, swallowed bool) {
	if carriesException(spans[i], exType) {
		return true, false
	}
	async := false
	for range MaxHops {
		p, ok := byID[spans[i].ParentSpanID]
		if !ok || spans[p].SpanID == rootID || spans[p].ParentSpanID == "" {
			return false, false
		}
		async = async || asyncEdge(spans[i], spans[p])
		if !async && swallows(spans, byID, p) {
			return false, true
		}
		if carriesException(spans[p], exType) {
			return true, false
		}
		i = p
	}
	return false, false
}

// unswallowedBelow — SAF: altında, arada başarılı bir çağrı olmadan hatalı span
// bulunan span'ler (dizin).
func unswallowedBelow(spans []chstore.SpanRow, byID map[string]int) map[int]bool {
	out := map[int]bool{}
	for e := range spans {
		if spans[e].StatusCode != "error" {
			continue
		}
		async := false
		for i, n := e, 0; n < MaxHops; n++ {
			p, ok := byID[spans[i].ParentSpanID]
			if !ok || p == e {
				break
			}
			async = async || asyncEdge(spans[i], spans[p])
			if !async && swallows(spans, byID, p) {
				break
			}
			out[p] = true
			i = p
		}
	}
	return out
}

// isAncestor — SAF: spans[a], spans[i]'nin üstünde mi.
func isAncestor(spans []chstore.SpanRow, byID map[string]int, a, i int) bool {
	for range MaxHops {
		p, ok := byID[spans[i].ParentSpanID]
		if !ok {
			return false
		}
		if p == a {
			return true
		}
		i = p
	}
	return false
}

func grpcCode(sp chstore.SpanRow) string {
	return SpanAttr(sp, "rpc.grpc.status_code", "rpc.response.status_code")
}

func grpcFailed(sp chstore.SpanRow) bool {
	c := grpcCode(sp)
	return c != "" && c != "0" && !strings.EqualFold(c, "OK")
}

// carriesException — SAF: span'in hatası exType'ı taşıyor mu (tip eşit ya da
// mesajda geçiyor, ör. ORA kodu).
func carriesException(sp chstore.SpanRow, exType string) bool {
	if exType = strings.TrimSpace(exType); exType == "" {
		return false
	}
	f := SpanFailure(sp)
	return f.ExType == exType || strings.Contains(f.ExMsg, exType) || strings.Contains(sp.StatusMessage, exType)
}

// HopLabel — SAF: çağrı etiketi. SERVER/CONSUMER span'inde server.address
// servisin KENDİ adresidir; hedef gibi yazılmaz.
func HopLabel(h Hop) string {
	switch strings.ToLower(h.Span.Kind) {
	case "server", "consumer":
		return OneLine(h.Span.Name, HopMaxRunes)
	}
	return OneLine(CallLabel(h.Span.Name, h.Peer), HopMaxRunes)
}

// FailText — SAF: "HTTP 500" / "Tip: mesaj" / "status error".
func FailText(f Failure) string {
	var parts []string
	if f.HTTPCode > 0 {
		parts = append(parts, fmt.Sprintf("HTTP %d", f.HTTPCode))
	}
	switch {
	case f.ExType != "" && f.LogMsg != "": // v0.10.2461 — log metni önce
		parts = append(parts, OneLine(f.ExType, exTypeMaxRunes)+": "+OneLine(f.LogMsg, ExMsgRunes)+" (log)")
	case f.ExType != "" && f.ExMsg != "":
		parts = append(parts, OneLine(f.ExType, exTypeMaxRunes)+": "+OneLine(f.ExMsg, ExMsgRunes))
	case f.ExType != "":
		parts = append(parts, OneLine(f.ExType, exTypeMaxRunes))
	case f.ExMsg != "":
		parts = append(parts, OneLine(f.ExMsg, ExMsgRunes))
	}
	if len(parts) == 0 && f.Status == "error" {
		parts = append(parts, "status error")
	}
	return strings.Join(parts, ", ")
}

// HopLine — SAF: tek halka satırı (numara + etiket + gövde).
func (c Chain) HopLine(idx int) string {
	h := c.Hops[idx]
	last := idx == len(c.Hops)-1
	var tags []string
	if idx == 0 {
		tags = append(tags, "hata kaynağı")
	}
	if last {
		if h.Span.ParentSpanID == "" {
			tags = append(tags, "kök")
		} else {
			tags = append(tags, "tepe — ebeveyn span trace'te yok")
		}
	}
	var parts []string
	if svc := OneLine(h.Span.ServiceName, serviceMaxRunes); svc != "" {
		parts = append(parts, svc)
	}
	if k := strings.ToUpper(strings.TrimSpace(h.Span.Kind)); k != "" {
		parts = append(parts, k)
	}
	if l := HopLabel(h); l != "" {
		parts = append(parts, l)
	}
	if f := FailText(h.Fail); f != "" {
		parts = append(parts, f)
	}
	durMs := float64(SpanDurNs(h.Span)) / 1e6
	dur := FmtMs(durMs)
	if idx == 0 && c.BaseOK && c.BaseP50Ms > 0 {
		dur += fmt.Sprintf(" (24 sa p50 %s, ×%.1f)", FmtMs(c.BaseP50Ms), durMs/c.BaseP50Ms)
	}
	parts = append(parts, dur)
	prefix := fmt.Sprintf("%d. ", idx+1)
	if len(tags) > 0 {
		prefix += "[" + strings.Join(tags, " · ") + "] "
	}
	return prefix + TruncRunes(strings.Join(parts, " · "), HopMaxRunes)
}

// Block — SAF: düz metin (ÇİTSİZ) blok; zincir yoksa "". ex = çağıranın
// yedek exception'ı (trace explain: loglar; exception explain: grubun
// kendisi); bir halkanın kendi exception event'i varsa o kazanır. Baş/son
// satır sonu YOK — çağıran ayırıcıyı koyar.
func (c Chain) Block(ex Exception) string {
	if !c.OK || len(c.Hops) == 0 {
		return ""
	}
	lines := []string{Header}
	n := len(c.Hops)
	if n <= ShowHops {
		for i := 0; i < n; i++ {
			lines = append(lines, c.HopLine(i))
		}
	} else {
		head := ShowHops / 2
		tail := ShowHops - head
		for i := 0; i < head; i++ {
			lines = append(lines, c.HopLine(i))
		}
		lines = append(lines, fmt.Sprintf("… %d ara halka atlandı", n-head-tail))
		for i := n - tail; i < n; i++ {
			lines = append(lines, c.HopLine(i))
		}
	}
	for _, h := range c.Hops {
		if h.Fail.ExType != "" {
			ex = Exception{Service: h.Span.ServiceName, Type: h.Fail.ExType, Msg: h.Fail.ExMsg, Source: "span event", LogMsg: h.Fail.LogMsg}
			break
		}
	}
	if l := ex.Line(); l != "" {
		lines = append(lines, l)
	}
	if c.OtherLeaf > 0 {
		l := fmt.Sprintf("Zincir dışında %d başka hata ucu", c.OtherLeaf)
		if len(c.OtherIDs) > 0 {
			l += " (span: " + strings.Join(c.OtherIDs, ", ") + ")"
		}
		if c.Swallowed > 0 {
			l += fmt.Sprintf("; %d tanesi başarılı dönen bir çağrının altında, bu yüzden kaynak sayılmadı", c.Swallowed)
		}
		lines = append(lines, l+".")
	}
	return promptfmt.FenceSafe(TruncRunes(strings.Join(lines, "\n"), BlockMaxRunes))
}

// Line — SAF: "Zincirin ardından kaydedilen exception: svc · Tip: mesaj (kaynak)".
func (e Exception) Line() string {
	typ := OneLine(e.Type, exTypeMaxRunes)
	msg := OneLine(e.Msg, ExMsgRunes)
	if typ == "" && msg == "" {
		return ""
	}
	what := typ
	switch {
	case typ == "":
		what = msg
	case msg != "" && !strings.HasPrefix(msg, typ):
		what = typ + ": " + msg
	case msg != "":
		what = msg // mesaj zaten tiple başlıyor
	}
	out := "Zincirin ardından kaydedilen exception: "
	if svc := OneLine(e.Service, serviceMaxRunes); svc != "" {
		out += svc + " · "
	}
	if lm := OneLine(e.LogMsg, ExMsgRunes); lm != "" && typ != "" {
		// v0.10.2461 (operatör-bildirimli) — aynı hatanın log metni (kullanıcının
		// gördüğü) ÖNCE, span event mesajı ayrıca; iki kaynak da adıyla.
		out += typ + " — log: \"" + lm + "\""
		if msg != "" {
			src := e.Source
			if src == "" {
				src = "span event"
			}
			out += " · " + src + ": \"" + msg + "\""
		}
		return out
	}
	out += what
	if e.Source != "" {
		out += " (" + e.Source + ")"
	}
	return out
}

// PrependUnique — SAF: id'yi başa koyar, listedeki kopyasını atar.
func PrependUnique(id string, ids []string) []string {
	if id == "" {
		return ids
	}
	out := make([]string, 0, len(ids)+1)
	out = append(out, id)
	for _, x := range ids {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}

// OneLine — çok satırlı metni tek satıra indirip RUNE sınırında keser
// (api.oneLineSample'ın ikizi; bayt kesmesi geçersiz karakter üretir).
func OneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}

// TruncRunes — rune-güvenli baş kesme (api.truncRunesN'in ikizi).
func TruncRunes(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

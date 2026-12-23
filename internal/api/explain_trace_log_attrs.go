package api

// explain_trace_log_attrs.go — v0.10.2506 (operatör: "trace explain ederken
// logs sayfasında gelen tüm içeriği de göz önüne al"): LOGLAR bloğunda satırın
// TAM içeriği — Loglar sekmesinin bir satırda gösterdiği her şey: mesaj,
// seviye, servis, saat ve BÜTÜN öznitelikler (exception tipi / mesajı / stack
// dahil), kaynak (resource) öznitelikleriyle.
//
// Bütçe aynı (blok bütçesi + 24 KB kanıt bütçesi); içerik onun İÇİNDE:
//   - Öznitelikler mesaj satırının ALTINDA: "öznitelikler: k=v · k=v". Desen
//     (×N) satırında N kayıtta AYNI olan öznitelik bir kez yazılır; değişen
//     "k=[a | b | c | +M değer]" ile (kaç satırda bulunduğuyla).
//   - Kaynak öznitelikleri servis başına BİR KEZ ("kaynak:"); sonraki
//     satırlarda yalnız farklı olanlar.
//   - Satırda zaten yazan değer yinelenmez: anahtar alanlara giren öznitelik,
//     stack'i taşıyan öznitelik, pod, mesajın / trace / span kimliğinin kopyası.
//   - Satır başına pay (traceExplainLogAttrBytes × ölçek) ve blokta toplam pay
//     (traceLogAttrSharePct): öznitelikler desen çeşitliliğini yemez.
//   - Uzun stack SATIR bazında kesilir: her bölümün (ilk satır + her
//     "Caused by:") başlığı ve üst frame'leri; atlanan "… +N frame" ile.
//   - Yazılmayan öznitelik ve kısaltılan değer SAYILIR; satırında ve bloğun
//     sonundaki ÖZNİTELİK KESİMİ satırında söylenir (model örneği tam sanmaz).

import (
	"fmt"
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/stackparse"
)

const (
	traceExplainLogAttrBytes    = 900 // tek satırın öznitelik payı (× ölçek)
	traceExplainLogAttrValRunes = 240 // tek öznitelik değeri (× ölçek)
	traceExplainLogExMsgRunes   = 600 // exception.message değeri (× ölçek)
	traceLogAttrSharePct        = 50  // blok bütçesinde özniteliklerin toplam payı
	traceLogAttrVariantMax      = 3   // değişen öznitelikte yazılan ayrık değer
	traceLogStackFramesMax      = 40  // bölüm başına yazılan en çok frame
	traceLogStackHeadRunes      = 400 // bölüm başlığı (exception satırı)
)

// traceLogAnchor — yakınlık sırasının çapası: hata kaynağı span'inin (yoksa
// en büyük paylı adımın) zaman aralığı. Sıfır değer = çapa yok (sıra eskisi).
type traceLogAnchor struct{ From, To int64 }

// traceLogAnchorOf — SAF: verilen sırayla ilk bulunan span'in aralığı.
func traceLogAnchorOf(spans []chstore.SpanRow, ids ...string) traceLogAnchor {
	for _, id := range ids {
		if id == "" {
			continue
		}
		for _, sp := range spans {
			if sp.SpanID == id {
				return traceLogAnchor{From: sp.StartTime, To: sp.EndTime}
			}
		}
	}
	return traceLogAnchor{}
}

// dist — kaydın çapa aralığına uzaklığı (ns); aralığın içinde ya da çapa yokken 0.
func (a traceLogAnchor) dist(ts int64) int64 {
	switch {
	case a.From == 0 && a.To == 0:
		return 0
	case ts < a.From:
		return a.From - ts
	case ts > a.To:
		return ts - a.To
	}
	return 0
}

// traceLogAttrAgg — bir özniteliğin desen içindeki dağılımı.
type traceLogAttrAgg struct {
	rows     int                 // özniteliği taşıyan kayıt
	vals     []string            // ilk görülen ayrık değerler (≤ traceLogAttrVariantMax)
	distinct map[string]struct{} // ayrık değerlerin tamamı
}

// common — desenin her kaydında aynı tek değer.
func (a *traceLogAttrAgg) common(rows int) bool { return a.rows == rows && len(a.distinct) == 1 }

type traceLogAttrSet map[string]*traceLogAttrAgg

func (s traceLogAttrSet) add(k, v string) {
	a := s[k]
	if a == nil {
		a = &traceLogAttrAgg{distinct: map[string]struct{}{}}
		s[k] = a
	}
	a.rows++
	if _, ok := a.distinct[v]; !ok {
		a.distinct[v] = struct{}{}
		if len(a.vals) < traceLogAttrVariantMax {
			a.vals = append(a.vals, v)
		}
	}
}

// keys — exception.message önce, sonra exception.* / error.*, sonra alfabetik.
func (s traceLogAttrSet) keys() []string {
	rank := func(k string) int {
		switch {
		case k == "exception.message":
			return 0
		case strings.HasPrefix(k, "exception.") || strings.HasPrefix(k, "error."):
			return 1
		}
		return 2
	}
	out := make([]string, 0, len(s))
	for k := range s {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if ri, rj := rank(out[i]), rank(out[j]); ri != rj {
			return ri < rj
		}
		return out[i] < out[j]
	})
	return out
}

// addAttrs — kaydın özniteliklerini desene toplar. Satırda zaten yazan değer
// toplanmaz: stack'i taşıyan öznitelik (stack bölümünde), pod (satırda),
// mesajın / trace / span kimliğinin kopyası, kaynakta servis adı.
func (g *traceLogGroup) addAttrs(l *logstore.LogRecord, stackText string, stackFromBody bool) {
	if g.attrs == nil {
		g.attrs, g.res = traceLogAttrSet{}, traceLogAttrSet{}
	}
	pod := traceLogPod(l)
	dup := func(v string) bool {
		return v == pod || v == l.Body || (l.TraceID != "" && v == l.TraceID) || (l.SpanID != "" && v == l.SpanID)
	}
	for k, v := range l.Attributes {
		if strings.TrimSpace(v) == "" || dup(v) || (!stackFromBody && stackText != "" && v == stackText) {
			continue
		}
		g.attrs.add(k, v)
	}
	for k, v := range l.ResourceAttributes {
		if strings.TrimSpace(v) == "" || dup(v) || v == l.ServiceName {
			continue
		}
		g.res.add(k, v)
	}
}

// traceLogAttrOut — bir desenin öznitelik satırları.
type traceLogAttrOut struct {
	Text    string   // "\n  öznitelikler: …" + "\n  kaynak: …" ("" = yazacak öznitelik yok)
	Total   int      // yazılabilir öznitelik (Text yazılmazsa hepsi düşer)
	Dropped int      // satır payına sığmayan öznitelik
	Cut     int      // değeri kısaltılan öznitelik
	resSeen []string // yazılan ortak kaynak öznitelikleri (servis başına bir kez)
}

func (lim traceLogLimits) attrBytes() int {
	if lim.AttrBytes > 0 {
		return lim.AttrBytes
	}
	return traceExplainLogAttrBytes
}

// attrScale — değer tavanlarının çarpanı (satır payının tabana oranı).
func (lim traceLogLimits) attrScale() int {
	return max(lim.attrBytes()/traceExplainLogAttrBytes, 1)
}

// traceLogAttrItem — SAF: tek özniteliğin yazımı. Ortak değer "k=v"; değişen
// "k=[a | b | +M değer]" (+ kaç satırda bulunduğu). cut = bir değer kısaldı.
func traceLogAttrItem(k string, a *traceLogAttrAgg, rows int, lim traceLogLimits) (item string, cut bool) {
	runes := traceExplainLogAttrValRunes
	if k == "exception.message" {
		runes = traceExplainLogExMsgRunes
	}
	runes *= lim.attrScale()
	val := func(v string, n int) string {
		v = logOneLine(v)
		c := truncRunesN(v, n)
		cut = cut || c != v
		return c
	}
	if len(a.distinct) == 1 { // tek değer: her satırda ya da yalnız bir kısmında
		item = k + "=" + val(a.vals[0], runes)
		if a.rows < rows {
			item += fmt.Sprintf(" (%d/%d satırda)", a.rows, rows)
		}
		return item, cut
	}
	parts := make([]string, 0, len(a.vals)+1)
	for _, v := range a.vals {
		parts = append(parts, val(v, runes/traceLogAttrVariantMax))
	}
	if more := len(a.distinct) - len(a.vals); more > 0 {
		parts = append(parts, fmt.Sprintf("+%d değer", more))
	}
	item = k + "=[" + strings.Join(parts, " | ") + "]"
	if a.rows < rows {
		item += fmt.Sprintf(" (%d/%d satırda)", a.rows, rows)
	}
	return item, cut
}

// traceLogAttrsOf — SAF: desenin öznitelik + kaynak satırları, satır payıyla.
// inline: anahtar alanlara (mesajdan önce) yazılmış öznitelikler — desende
// ortaksa yinelenmez. seenRes: bu serviste daha önce yazılmış ortak kaynak
// öznitelikleri (çağıran, satır gerçekten yazılırsa resSeen'i işler).
func traceLogAttrsOf(g *traceLogGroup, inline, seenRes map[string]bool, lim traceLogLimits) traceLogAttrOut {
	var out traceLogAttrOut
	// Kaynak satırının payı önce ayrılır (satır payının dörtte biri): çok
	// öznitelikli satırda sürüm / namespace bilgisi düşmez; kullanmadığı pay
	// öznitelik satırına kalır. Yazım sırası: öznitelikler, sonra kaynak.
	used := 0
	line := func(label string, set traceLogAttrSet, res bool, budget int) string {
		var items []string
		for _, k := range set.keys() {
			a := set[k]
			rk := ""
			switch {
			case !res && inline[k] && a.common(g.count):
				continue
			case res && a.common(g.count):
				if rk = g.first.ServiceName + "\x00" + k + "\x00" + a.vals[0]; seenRes[rk] {
					continue
				}
			}
			out.Total++
			item, cut := traceLogAttrItem(k, a, g.count, lim)
			if used+len(item)+len(" · ") > budget {
				out.Dropped++ // küçük olan yine girebilir
				continue
			}
			used += len(item) + len(" · ")
			items = append(items, item)
			if cut {
				out.Cut++
			}
			if rk != "" {
				out.resSeen = append(out.resSeen, rk)
			}
		}
		if len(items) == 0 {
			return ""
		}
		return "\n  " + label + ": " + strings.Join(items, " · ")
	}
	resLine := line("kaynak", g.res, true, lim.attrBytes()/4)
	out.Text = line("öznitelikler", g.attrs, false, lim.attrBytes()) + resLine
	if out.Dropped > 0 {
		out.Text += traceLogAttrsDroppedMark(out.Dropped)
	}
	return out
}

// traceLogAttrsDroppedMark — satırın kendi kesim işareti.
func traceLogAttrsDroppedMark(n int) string {
	return fmt.Sprintf("\n  (+%d öznitelik yazılmadı)", n)
}

// traceLogAttrsNote — SAF: bloğun sonundaki toplam kesim satırı ("" = kesim yok).
func traceLogAttrsNote(dropped, cut int) string {
	if dropped == 0 && cut == 0 {
		return ""
	}
	return fmt.Sprintf("\nÖZNİTELİK KESİMİ: gösterilen satırlarda %d öznitelik yazılmadı, %d değer kısaltıldı (\"…\" ile biter); öznitelik listesi tam değil.", dropped, cut)
}

// traceLogStackCut — SAF: uzun stack'i SATIR bazında keser. Her bölümün (ilk
// satır + her "Caused by:" / "Suppressed:") başlığı ve üst frame'leri kalır;
// atlanan frame'ler bölümün sonunda "… +N frame" ile sayılır. Bölüm başına
// frame sayısı, çıktı maxBytes'a sığan en büyük değerdir (kök neden çoğu
// zaman son "Caused by:" bölümündedir — hiçbir bölüm bütünüyle düşmez).
func traceLogStackCut(stack string, maxBytes int) string {
	stack = strings.TrimSpace(strings.ReplaceAll(stack, "\r", ""))
	// v0.10.2678 — kendini tekrarlayan yığın: tek kopya + sayı, sonunda not.
	if note := stackparse.RepeatNote(stack); note != "" && len(note) < maxBytes/2 {
		return traceLogStackCutFolded(stackparse.FoldRepeats(stack), maxBytes-len(note)-2) + "\n\t" + note
	}
	return traceLogStackCutFolded(stackparse.FoldRepeats(stack), maxBytes)
}

func traceLogStackCutFolded(stack string, maxBytes int) string {
	if len(stack) <= maxBytes {
		return stack
	}
	type seg struct {
		head   string
		frames []string
	}
	var segs []seg
	for _, ln := range strings.Split(stack, "\n") {
		t := strings.TrimSpace(ln)
		isFrame := strings.HasPrefix(t, "at ") || strings.HasPrefix(t, `File "`) || strings.HasPrefix(ln, "\t") || strings.HasPrefix(ln, "  ")
		switch {
		case t == "":
		case len(segs) == 0 || strings.HasPrefix(t, "Caused by:") || strings.HasPrefix(t, "Suppressed:"):
			segs = append(segs, seg{head: truncRunesN(ln, traceLogStackHeadRunes)})
		case strings.HasPrefix(t, "... ") && strings.HasSuffix(t, " more"):
			// JVM'in kendi "... N more" satırı: frame değil, sayıma girmez.
		case !isFrame && len(segs[len(segs)-1].frames) == 0:
			// çok satırlı exception mesajı: başlığın devamı
			s := &segs[len(segs)-1]
			s.head = truncRunesN(s.head+"\n"+ln, traceLogStackHeadRunes)
		default:
			s := &segs[len(segs)-1]
			s.frames = append(s.frames, ln)
		}
	}
	build := func(k int) string {
		var b strings.Builder
		for i, s := range segs {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(s.head)
			n := min(k, len(s.frames))
			for _, f := range s.frames[:n] {
				b.WriteByte('\n')
				b.WriteString(f)
			}
			rest := 0
			for _, f := range s.frames[n:] {
				c, _ := stackparse.FoldedFrames(f)
				rest += c
			}
			if rest > 0 {
				fmt.Fprintf(&b, "\n\t… +%d frame", rest)
			}
		}
		return b.String()
	}
	for k := traceLogStackFramesMax; k >= 1; k-- {
		if out := build(k); len(out) <= maxBytes {
			return out
		}
	}
	return truncate(build(1), maxBytes)
}

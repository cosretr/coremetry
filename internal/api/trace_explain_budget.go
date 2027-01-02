package api

// trace_explain_budget.go — v0.10.2505 (operatör-bildirimli, prod ölçümü: tek
// bir "Bu trace'i açıkla" turunda istem 184.208 karakter / 74.247 girdi
// tokenı): trace açıklaması kanıtının (traceExplainInput.User) BAYT BÜTÇESİ.
//
// Kanıt ölçeği (evidence_scale.go, v0.10.2378) geniş pencereli modelde span
// tavanını, log bloğunu, event ve Oracle tavanlarını çarpar; büyük bir trace'te
// toplam hiçbir tavana bağlı değildi. Bütçe TOPLAMA konur; altında kalan
// kanıt bayt bayt eskisidir (küçük trace hiç değişmez).
//
// Bütçe aşılınca (fitTraceEvidence, SAF):
//   - HATA ZİNCİRİ ve KRİTİK YOL blokları AYNEN kalır (24 sa p50 kıyası
//     zincirin içindedir) — karar bu iki bloğa dayanır, kesilmezler.
//   - SPAN EVENT'LERİ (exception tipi, mesajı, stack başı) ve Oracle satırları
//     taban (ölçek 1) tavanlarına iner; exception mesajı kesilmez.
//   - LOGLAR taban (ölçek 1) gövde / öznitelik / stack tavanlarıyla, span
//     listesinden artan payda yeniden seçilir (sıra aynı: ERROR/WARN, odak
//     span'lerin logu, hata kaynağına zamanca yakın olanlar); gösterilmeyen
//     kayıtlar bloğun GÖSTERİLMEYEN, yazılmayan öznitelikler ÖZNİTELİK KESİMİ
//     satırında (v0.10.2506, explain_trace_log_attrs.go).
//   - Span listesi: yinelenen kardeş span'ler (aynı ebeveyn, servis, ad, tür)
//     en yavaşları üstünde tek satıra iner ("same": "×N; toplam …"); sonra
//     öncelik sırasıyla sığdığı kadar span: kök + zincir halkaları + kritik yol
//     adımları, hatalı span'ler, en yavaşlar. Sıra yine kronolojik.
//   - Kesim kanıtın SONUNDA "KANIT BÜTÇESİ" satırıyla modele söylenir.
//
// Bu, v0.10.2378 / v0.10.2456'nın "geniş pencerede daha çok kanıt" kararını
// tek trace'in TOPLAMI için sınırlar (DECISIONS 2026-11-29).

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

const (
	// traceExplainEvidenceBudgetBytes — tek trace'in kanıt metninin bayt
	// bütçesi, ölçek 1'de (~8 bin token). v0.10.2524 (operatör: "Sınırlama
	// kendini"; prod modelleri yerel, token maliyet değil — sınır bağlam
	// penceresi ve cevap süresi): ölçekle büyür, en çok traceEvidenceBudgetMaxX
	// katına dek (traceEvidenceBudgetFor). Önce ölçekten bağımsızdı.
	traceExplainEvidenceBudgetBytes = 24_000
	// traceEvidenceBudgetMaxX — ölçekli bütçenin taban katı tavanı (ölçek 8'de
	// 4 × 24 000 = 96 000 bayt ≈ 32 bin token; 262 144 pencerede rahat).
	traceEvidenceBudgetMaxX = 4
	// traceBudgetSpanSharePct — bütçe aşıldığında span listesinin ilk payı
	// (zincir, kritik yol, event ve Oracle düşüldükten sonra kalanın yüzdesi);
	// loglar kalanı alır, logların kullanmadığı pay span listesine döner.
	traceBudgetSpanSharePct = 45
	// traceBudgetSiblingMin — bu kadar ya da daha çok aynı kardeş tek satır olur.
	traceBudgetSiblingMin = 3
	// traceBudgetMinSpanBytes — span listesine her durumda bırakılan pay
	// (korunan span'ler bu payı aşsa da yazılır).
	traceBudgetMinSpanBytes = 2_000
)

// traceEvidenceParts — bütçe sığdırmanın girdisi (hepsi okunmuş / kurulmuş;
// sığdırma ek okuma yapmaz).
type traceEvidenceParts struct {
	ID         string
	TotalSpans int
	Scale      int
	// Identity — v0.10.2511: İSTEK KİMLİĞİ bloğu (explain_trace_identity.go;
	// ≤600 bayt, AYNEN kalır; "" = iş kimliği yok, kanıt bayt bayt eski).
	Identity   string
	ChainBlock string // AYNEN kalır
	// OkUnderFail — v0.10.2519: "ALT ÇAĞRI BAŞARILI, ÜST İSTEK HATALI" satırı
	// (explain_trace_flow.go; "" = yok). Zincir bloğunun altında, AYNEN kalır.
	OkUnderFail string
	CritHead    string // AYNEN kalır
	Spans       []chstore.SpanRow
	// Keep — her durumda yazılan span kimlikleri (kök, zincir halkaları,
	// kritik yol adımları).
	Keep   map[string]bool
	Totals map[string]traceSiblingTotal // kardeş grupları, BÜTÜN span'lerden
	// Events / EventsBase — yürürlükteki blok ve taban tavanlarıyla kurulanı
	// (nil = yeniden kurulamaz, blok aynen).
	Events     string
	EventsBase func() string
	// LogsPrefix — KORELASYON KİMLİKLERİ bloğu (seçimden bağımsız).
	// Logs — yürürlükteki tam log bölümü (önek dahil); Reselect nil ise aynen.
	LogsPrefix string
	Logs       string
	Reselect   func(lim traceLogLimits) traceLogSelection
	Oracle     string
	OracleBase func() string
	Tail       string // loglardan sonraki sabit kuyruk (yaygınlık satırı)
}

// traceEvidenceFit — sığdırılmış kanıt.
type traceEvidenceFit struct {
	Compact []traceLite
	Payload string
	Tail    string // event + log + Oracle + kuyruk + bütçe notu
	User    string
	// Sel — loglar yeniden seçildiyse yeni seçim (künye ve sayımlar için).
	Sel *traceLogSelection
}

// traceEvidenceUser — SAF: kanıt metninin tek montajı (bütçeli ve bütçesiz).
func traceEvidenceUser(p traceEvidenceParts, analyzed int, payload, tail string) string {
	return p.Identity + p.ChainBlock + p.OkUnderFail + p.CritHead + traceExplainUser(p.ID, analyzed, p.TotalSpans, payload, tail)
}

// traceEvidenceBudget — yürürlükteki bütçe. TEST DİKİŞİ: prod'da hep
// traceExplainEvidenceBudgetBytes; kanıt ölçeğinin kendi tavanlarını sınayan
// testler bütçeyi kaldırır (0 = bütçe yok).
var traceEvidenceBudget = traceExplainEvidenceBudgetBytes

// traceEvidenceBudgetFor — SAF (v0.10.2524): kanıt ölçeğine göre bütçe —
// taban × min(ölçek, traceEvidenceBudgetMaxX); ölçek 1'de taban (küçük
// pencereli profil bugünkü gibi sığar). 0 = bütçe yok (test dikişi).
func traceEvidenceBudgetFor(scale int) int {
	return scaleCap(traceEvidenceBudget, min(scale, traceEvidenceBudgetMaxX))
}

// fitTraceEvidence — SAF: kanıt bütçeyi aşıyorsa sığdırır (dosya başlığı).
// ok=false: bütçenin altında — çağıran elindeki kanıtı AYNEN kullanır.
func fitTraceEvidence(p traceEvidenceParts, current string, budget int) (traceEvidenceFit, bool) {
	if budget <= 0 || len(current) <= budget {
		return traceEvidenceFit{}, false
	}
	events := p.Events
	if p.EventsBase != nil && p.Scale > 1 {
		events = p.EventsBase()
	}
	oracle := p.Oracle
	if p.OracleBase != nil && p.Scale > 1 {
		oracle = p.OracleBase()
	}
	// Sabit kısım: zincir + kritik yol + başlık / çit + event + Oracle + kuyruk + not.
	fixed := len(p.Identity) + len(p.ChainBlock) + len(p.OkUnderFail) + len(p.CritHead) + len(events) + len(oracle) + len(p.Tail) + len(traceBudgetNoteFmt) + 320
	rest := max(budget-fixed, traceBudgetMinSpanBytes)
	out := traceEvidenceFit{}
	logs := p.Logs
	spanBudget := max(rest-len(logs), traceBudgetMinSpanBytes)
	if p.Reselect != nil {
		spanBudget = max(rest*traceBudgetSpanSharePct/100, traceBudgetMinSpanBytes)
	}
	compact, collapsed := fitTraceSpans(p.Spans, p.Totals, p.Keep, p.Scale, spanBudget)
	if p.Reselect != nil {
		// Loglar taban (ölçek 1) gövde / stack tavanlarıyla, span listesinden
		// artan payın tamamında yeniden seçilir; satır sayısı payla sınırlanır.
		sel := p.Reselect(traceLogLimits{
			Entries:      scaleCap(traceExplainLogLines, p.Scale),
			BodyBytes:    traceExplainLogBodyBytes,
			ErrBodyBytes: traceExplainLogErrBodyBytes,
			StackFirst:   traceExplainLogStackFirst,
			StackRest:    traceExplainLogStackRest,
			Budget:       max(rest-traceLiteBytes(compact)-len(p.LogsPrefix), traceBudgetMinSpanBytes),
		})
		logs, out.Sel = p.LogsPrefix+sel.Block, &sel
		// Logların kullanmadığı pay span listesine döner.
		if spare := rest - len(logs); spare > spanBudget {
			spanBudget = spare
			compact, collapsed = fitTraceSpans(p.Spans, p.Totals, p.Keep, p.Scale, spanBudget)
		}
	}
	for {
		payload, _ := json.Marshal(compact)
		note := fmt.Sprintf(traceBudgetNoteFmt, budget/1000, len(compact), p.TotalSpans, collapsed)
		out.Compact, out.Payload = compact, string(payload)
		out.Tail = events + logs + oracle + p.Tail + note
		out.User = traceEvidenceUser(p, len(compact), out.Payload, out.Tail)
		over := len(out.User) - budget
		if over <= 0 || spanBudget <= traceBudgetMinSpanBytes {
			break
		}
		// Çit kaçışı / başlık payı tahmini tutmadı: span payını aşım kadar daralt.
		spanBudget = max(spanBudget-over-64, traceBudgetMinSpanBytes)
		compact, collapsed = fitTraceSpans(p.Spans, p.Totals, p.Keep, p.Scale, spanBudget)
	}
	return out, true
}

// traceBudgetNoteFmt — kesimin modele söylenen hâli. %d'ler: bütçe (KB),
// yazılan span, trace'in span sayısı, tek satıra inen kardeş span.
const traceBudgetNoteFmt = "\n\nKANIT BÜTÇESİ: bu trace'in kanıtı %d KB sınırına sığdırıldı. Span listesinde %d / %d span var " +
	"(kök, hata zinciri, kritik yol, hatalı ve en yavaş span'ler korundu; %d yinelenen kardeş span \"same\" alanıyla tek satıra indi); " +
	"log gövdeleri, öznitelikleri ve stack'ler kısaltıldı. HATA ZİNCİRİ ve KRİTİK YOL blokları tamdır. " +
	"Kesilen kısım hakkında sayım ya da çıkarım yapma; gerekiyorsa kanıtın kısaltıldığını cevapta söyle."

// traceLiteBytes — SAF: span listesinin JSON baytı.
func traceLiteBytes(c []traceLite) int {
	b, _ := json.Marshal(c)
	return len(b)
}

// fitTraceSpans — SAF: span listesini bayt payına sığdırır. Önce yinelenen
// kardeşler tek satıra iner (korunan ve hatalı span'ler hariç), sonra öncelik
// sırasıyla (korunan → hatalı → en yavaş) pay dolana kadar span alınır; çıktı
// girdinin (kronolojik) sırasındadır. collapsed = tek satıra inen span sayısı.
func fitTraceSpans(spans []chstore.SpanRow, totals map[string]traceSiblingTotal, keep map[string]bool, scale, budget int) (compact []traceLite, collapsed int) {
	type cand struct {
		idx   int
		lite  traceLite
		prio  int // 0 korunan, 1 hatalı, 2 diğer
		durNs int64
		size  int
	}
	groups := map[string][]int{}
	for i, sp := range spans {
		if keep[sp.SpanID] || sp.StatusCode == "error" || sp.ParentSpanID == "" {
			continue
		}
		k := traceSiblingKey(sp)
		groups[k] = append(groups[k], i)
	}
	drop := map[int]bool{}
	same := map[int]string{}
	for k, idxs := range groups {
		if len(idxs) < traceBudgetSiblingMin {
			continue
		}
		rep, total := idxs[0], int64(0)
		for _, i := range idxs {
			d := tracechain.SpanDurNs(spans[i])
			total += d
			if d > tracechain.SpanDurNs(spans[rep]) {
				rep = i
			}
		}
		for _, i := range idxs {
			if i != rep {
				drop[i] = true
			}
		}
		collapsed += len(idxs) - 1
		n := len(idxs)
		if t := totals[k]; t.N > n { // seçime girmeyenler de sayılır
			n, total = t.N, t.TotalNs
		}
		same[rep] = fmt.Sprintf("×%d aynı kardeş span; toplam %s, en yavaşı bu", n, tracechain.FmtMs(float64(total)/1e6))
	}
	gone := map[string]bool{}
	for i := range drop {
		gone[spans[i].SpanID] = true
	}
	cands := make([]cand, 0, len(spans))
	for i, sp := range spans {
		// Tek satıra inen kardeşin alt çağrısı da yinelenendir: ebeveyni
		// listede yok, payı boşa harcar. Hatalı ve korunan span kalır.
		if !drop[i] && gone[sp.ParentSpanID] && !keep[sp.SpanID] && sp.StatusCode != "error" {
			drop[i], gone[sp.SpanID] = true, true
			collapsed++
		}
		if drop[i] {
			continue
		}
		l := traceLiteOfScaled(sp, scale)
		l.Same = same[i]
		c := cand{idx: i, lite: l, prio: 2, durNs: tracechain.SpanDurNs(sp)}
		switch {
		case keep[sp.SpanID]:
			c.prio = 0
		case sp.StatusCode == "error":
			c.prio = 1
		}
		b, _ := json.Marshal(l)
		c.size = len(b) + 1
		cands = append(cands, c)
	}
	order := make([]int, len(cands))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		ca, cb := cands[order[a]], cands[order[b]]
		if ca.prio != cb.prio {
			return ca.prio < cb.prio
		}
		return ca.durNs > cb.durNs
	})
	used := 2 // "[]"
	picked := make([]bool, len(cands))
	for _, ci := range order {
		c := cands[ci]
		if c.prio > 0 && used+c.size > budget {
			continue // korunan span her durumda; ötekiler sığdıkça (küçük olan yine girebilir)
		}
		picked[ci] = true
		used += c.size
	}
	for ci, c := range cands {
		if picked[ci] {
			compact = append(compact, c.lite)
		}
	}
	return compact, collapsed
}

// traceBudgetKeep — SAF: her durumda yazılan span'ler (kök, hata zinciri
// halkaları, kritik yol adımları).
func traceBudgetKeep(spans []chstore.SpanRow, chain tracechain.Chain, crit tracechain.CriticalPath) map[string]bool {
	keep := map[string]bool{}
	if len(spans) > 0 {
		keep[traceRootSpan(spans).SpanID] = true
	}
	for _, h := range chain.Hops {
		keep[h.Span.SpanID] = true
	}
	for _, st := range crit.Steps {
		keep[st.SpanID] = true
	}
	return keep
}

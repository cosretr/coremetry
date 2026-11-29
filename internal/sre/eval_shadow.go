package sre

// eval_shadow.go — v0.10.2494 (sre-investigation-audit, gölge kaydı onaylı
// vakalarda ölçülür).
//
// SÖZLEŞME: değerlendirme koşusu shadowVerdict bayrağıyla başlatılırsa her
// tekrarın gölge kaydı (Investigation.Shadow) birleştirmede vakaya KOPYALANIR
// (sınıf, liste başına eşleşen terim SAYISI — metin değil —, tavanlı bant,
// tavan nedeni, adım başına erişim notu). Puanlama (scoreEval: top-1 / top-3
// paydaları, etiketler) bu alanları OKUMAZ; özet ayrı ve saf
// (evalShadowSummary). includeUnmapped açıkken eşlenmeyen kategorili vakalar
// (infra / data / noise / other) GÖLGE-YALNIZ satır olarak tekrar edilir:
// ShadowOnly=true, hiçbir paydada yok, yalnız karışıklık tablosunda.
// Oylar ve ekip düğmeleri girdi değil.

// evalReasonShadowOnly — gölge-yalnız satırın neden öneki.
const evalReasonShadowOnly = "gölge-yalnız (puanlanmaz): "

// evalUnmappedReasonOf — SAF: eşlenmeyen kategorinin vaka nedeni.
func evalUnmappedReasonOf(cat string) string {
	return "kategori hipotez türlerine eşlenmiyor: " + firstNonEmpty(evalUnmappedCategories[cat], cat)
}

// EvalCaseShadow — vakanın gölge alanları (EvalCase'e gömülü; hepsi
// omitempty → gölgesiz koşuda satır bayt bayt eski).
type EvalCaseShadow struct {
	// ShadowOnly — eşlenmeyen kategorili vaka includeUnmapped ile tekrar
	// edildi; hiçbir puan paydasına girmez.
	ShadowOnly bool `json:"shadowOnly,omitempty"`
	// ShadowClass — gölge mesaj sınıfı (errors okunmadıysa boş).
	ShadowClass string `json:"shadowClass,omitempty"`
	// ShadowMatched — liste → eşleşen terim sayısı (terim / mesaj metni yok).
	ShadowMatched map[string]int `json:"shadowMatched,omitempty"`
	// ShadowInspected / ShadowUnmatched — sınıflanan istisna grubu ve hiçbir
	// terime uymayan grup sayısı.
	ShadowInspected *int `json:"shadowInspected,omitempty"`
	ShadowUnmatched *int `json:"shadowUnmatched,omitempty"`
	// CappedBand / CapReason — güven tavanıyla en olası hipotezin bandı ne
	// OLURDU (gerçek bant Top[0].Band'de).
	CappedBand string `json:"cappedBand,omitempty"`
	CapReason  string `json:"capReason,omitempty"`
	// ShadowReach — no_data adımlarının notu (adım → true_negative |
	// empty_source | unknown).
	ShadowReach map[string]string `json:"shadowReach,omitempty"`
}

// caseShadowOf — SAF: tekrar kaydının gölgesi → vaka alanları.
func caseShadowOf(inv Investigation, shadowOnly bool) EvalCaseShadow {
	out := EvalCaseShadow{ShadowOnly: shadowOnly}
	sh := inv.Shadow
	if sh == nil {
		return out
	}
	out.ShadowClass, out.CappedBand, out.CapReason = sh.MessageClass, sh.CappedBand, sh.CapReason
	for list, terms := range sh.Matched {
		if out.ShadowMatched == nil {
			out.ShadowMatched = map[string]int{}
		}
		out.ShadowMatched[list] = len(terms)
	}
	if sh.MessagesInspected != nil {
		n := *sh.MessagesInspected
		out.ShadowInspected = &n
	}
	if sh.MessagesUnmatched != nil {
		n := *sh.MessagesUnmatched
		out.ShadowUnmatched = &n
	}
	if len(sh.Reach) > 0 {
		out.ShadowReach = make(map[string]string, len(sh.Reach))
		for k, v := range sh.Reach {
			out.ShadowReach[k] = v
		}
	}
	return out
}

// ShadowNotRead — karışıklık tablosunda errors okunmamış (sınıfsız) vaka.
const ShadowNotRead = "not_read"

// EvalShadowCap — tavan yüksek bandı ne sıklıkla indirirdi. "Etiket tuttu"
// = en olası hipotezin kategorisi onaylı vakanın kategorisi (indirilen bant
// doğru bir hipotezin bandıydı); gölge-yalnız satırın etiketi hiçbir türe
// eşlenmez, ayrı sayılır.
type EvalShadowCap struct {
	High                int `json:"high"`    // biten tekrarda en olası hipotez yüksek
	Lowered             int `json:"lowered"` // tavan yüksek → orta yapardı
	LoweredLabelMatched int `json:"loweredLabelMatched"`
	LoweredLabelMissed  int `json:"loweredLabelMissed"`
	LoweredShadowOnly   int `json:"loweredShadowOnly"`
}

// EvalShadowSummary — koşunun gölge özeti (yalnız shadowVerdict koşusunda).
type EvalShadowSummary struct {
	Cases      int `json:"cases"` // biten (done / partial) tekrar
	ShadowOnly int `json:"shadowOnly"`
	// Confusion — etiket kategorisi → gölge sınıfı (ya da not_read) → sayı.
	Confusion map[string]map[string]int `json:"confusion"`
	Cap       EvalShadowCap             `json:"cap"`
	// MessagesInspected / MessagesUnmatched / UnmatchedShare — sınıflanan
	// istisna grubu, hiçbir terime uymayan grup ve payı (0..1; payda 0 → null).
	MessagesInspected int      `json:"messagesInspected"`
	MessagesUnmatched int      `json:"messagesUnmatched"`
	UnmatchedShare    *float64 `json:"unmatchedShare"`
}

// evalShadowSummary — SAF toplama. Gölgesiz koşu → nil.
func evalShadowSummary(run EvalRun) *EvalShadowSummary {
	if !run.ShadowVerdict {
		return nil
	}
	out := &EvalShadowSummary{Confusion: map[string]map[string]int{}}
	for _, c := range run.Cases {
		if c.State != StateDone && c.State != StatePartial {
			continue
		}
		out.Cases++
		if c.ShadowOnly {
			out.ShadowOnly++
		}
		class := firstNonEmpty(c.ShadowClass, ShadowNotRead)
		if out.Confusion[c.Category] == nil {
			out.Confusion[c.Category] = map[string]int{}
		}
		out.Confusion[c.Category][class]++
		if c.ShadowInspected != nil {
			out.MessagesInspected += *c.ShadowInspected
		}
		if c.ShadowUnmatched != nil {
			out.MessagesUnmatched += *c.ShadowUnmatched
		}
		if len(c.Top) == 0 || c.Top[0].Band != BandHigh {
			continue
		}
		out.Cap.High++
		if c.CappedBand == "" || c.CappedBand == BandHigh {
			continue
		}
		out.Cap.Lowered++
		switch {
		case c.ShadowOnly:
			out.Cap.LoweredShadowOnly++
		case c.Top[0].Category == c.Category:
			out.Cap.LoweredLabelMatched++
		default:
			out.Cap.LoweredLabelMissed++
		}
	}
	out.UnmatchedShare = ratio(out.MessagesUnmatched, out.MessagesInspected)
	return out
}

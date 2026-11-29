package sre

// shadow.go — v0.10.2493 (sre-investigation-audit R3/R4, GÖLGE KAYDI).
//
// SÖZLEŞME (operatör onayı: yalnız gölge): sre_agent.shadowVerdict açıkken
// araştırma kaydına YENİ alan (Investigation.Shadow) yazılır. Hiçbir şey bu
// alanı okumaz: Score, bant, sıra, kategori sözlüğü, kanıt kapısı, anlatım
// girdisi, Problem sayfası ve bildirim özeti bayt bayt aynı kalır
// (shadow_test.go). Kapalı → alan yok, kayıt bayt bayt eski. Model çağrısı
// yok; oylar ve ekip düğmeleri (HumanState) girdi DEĞİL (S4 a).
//
// Mesaj sınıfı (S2 a): saf classifyErrorMessage — istisna grubunun türü +
// mesajı, ayardaki terim listeleriyle (VERİ) büyük/küçük harf duyarsız
// eşleşir. Kısa terim (≤ shortTermRunes) kelime sınırıyla: önü ve arkası
// harf/rakam olmamalı ("oom" "room"da, "eof" "geoff"ta, "503" "15030"da,
// "dns" "dnssec"te eşleşmez). Uzun terimler alt dize ("rate limit" →
// "rate limited"). Birden çok listeden eşleşme → unclear + her listenin
// eşleşen terimleri (çakışma gölge veride görünsün); hiç eşleşme → unclear.

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Mesaj sınıfları.
const (
	ClassBusinessRule   = "business_rule"
	ClassTechnicalFault = "technical_fault"
	ClassInfra          = "infra"
	ClassUnclear        = "unclear"
)

// Terim listesi sınırları (ValidateMessageTerms).
const (
	shortTermRunes  = 4  // ≤ bu uzunluk: kelime sınırıyla eşleşir
	maxTermsPerList = 64 // liste başına terim
	minTermRunes    = 2
	maxTermRunes    = 64
)

// MessageTerms — sre_agent.messageTerms: sınıf başına terim listesi.
type MessageTerms struct {
	BusinessRule   []string `json:"businessRule"`
	TechnicalFault []string `json:"technicalFault"`
	Infra          []string `json:"infra"`
}

// DefaultMessageTerms — operatörün tohum listesi (2026-11-29). Satıcı hata
// kodu önekleri BİLEREK yok: operatörün listesindeki önek kendi örneğini
// yanlış sınıfa düşürüyordu (DECISIONS v0.10.2493).
func DefaultMessageTerms() MessageTerms {
	return MessageTerms{
		BusinessRule: []string{"insufficient funds", "insufficient balance", "debit rejected", "legal hold", "quota exceeded",
			"rate limit", "unauthorized", "forbidden", "validation error", "conflict", "already exists", "duplicate",
			"not found", "policy", "compliance"},
		TechnicalFault: []string{"timeout", "connection refused", "connection reset", "econnrefused", "deadlock", "lock wait",
			"out of memory", "oom", "panic", "nil pointer", "socket", "eof", "broken pipe", "i/o error",
			"circuit breaker open", "upstream connect error", "503", "no healthy upstream", "dns", "tls handshake"},
		Infra: []string{"cpu throttling", "memory pressure", "disk full", "pod evicted", "oomkilled", "node notready",
			"replica unavailable"},
	}
}

func (m MessageTerms) clone() MessageTerms {
	return MessageTerms{BusinessRule: append([]string(nil), m.BusinessRule...),
		TechnicalFault: append([]string(nil), m.TechnicalFault...), Infra: append([]string(nil), m.Infra...)}
}

// lists — sabit sıra: business_rule, technical_fault, infra.
func (m MessageTerms) lists() [][2]any {
	return [][2]any{{ClassBusinessRule, m.BusinessRule}, {ClassTechnicalFault, m.TechnicalFault}, {ClassInfra, m.Infra}}
}

// normTerm — SAF: küçük harf, kırpılmış, iç boşluk tek.
func normTerm(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

// normalizeMessageTerms — SAF: terimleri normalleştirir, boşları ve
// tekrarları atar (sıra korunur). Sınır denetimi ValidateMessageTerms'te.
func normalizeMessageTerms(m MessageTerms) MessageTerms {
	norm := func(in []string) []string {
		out := []string{}
		seen := map[string]bool{}
		for _, t := range in {
			t = normTerm(t)
			if t != "" && !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
		return out
	}
	return MessageTerms{BusinessRule: norm(m.BusinessRule), TechnicalFault: norm(m.TechnicalFault), Infra: norm(m.Infra)}
}

// ValidateMessageTerms — SAF: admin PUT sınırları (normalleştirmeden sonra):
// liste başına ≤ maxTermsPerList terim, terim minTermRunes–maxTermRunes rune.
func ValidateMessageTerms(m MessageTerms) error {
	n := normalizeMessageTerms(m)
	for _, l := range n.lists() {
		name, terms := l[0].(string), l[1].([]string)
		if len(terms) > maxTermsPerList {
			return fmt.Errorf("messageTerms.%s: en çok %d terim (%d)", name, maxTermsPerList, len(terms))
		}
		for _, t := range terms {
			if r := utf8.RuneCountInString(t); r < minTermRunes || r > maxTermRunes {
				return fmt.Errorf("messageTerms.%s: %q %d–%d karakter olmalı", name, t, minTermRunes, maxTermRunes)
			}
		}
	}
	return nil
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// termMatches — SAF: text ve term küçük harf. Kısa terim kelime sınırıyla.
func termMatches(text, term string) bool {
	if term == "" {
		return false
	}
	if utf8.RuneCountInString(term) > shortTermRunes {
		return strings.Contains(text, term)
	}
	for i := 0; i <= len(text)-len(term); {
		j := strings.Index(text[i:], term)
		if j < 0 {
			return false
		}
		s, e := i+j, i+j+len(term)
		before, after := true, true
		if s > 0 {
			r, _ := utf8.DecodeLastRuneInString(text[:s])
			before = !isWordRune(r)
		}
		if e < len(text) {
			r, _ := utf8.DecodeRuneInString(text[e:])
			after = !isWordRune(r)
		}
		if before && after {
			return true
		}
		i = s + 1
	}
	return false
}

// MessageClassResult — sınıf + liste başına eşleşen terimler (alfabetik).
type MessageClassResult struct {
	Class   string
	Matched map[string][]string
}

// classifyErrorMessage — SAF: mesaj metinleri × terim listeleri → sınıf.
// Tek listeden eşleşme → o sınıf; birden çok liste → unclear (hepsi
// Matched'de); hiç → unclear.
func classifyErrorMessage(texts []string, lists MessageTerms) MessageClassResult {
	lower := make([]string, 0, len(texts))
	for _, t := range texts {
		lower = append(lower, strings.ToLower(t))
	}
	out := MessageClassResult{Class: ClassUnclear}
	hit := 0
	for _, l := range normalizeMessageTerms(lists).lists() {
		name, terms := l[0].(string), l[1].([]string)
		var got []string
		for _, term := range terms {
			for _, tx := range lower {
				if termMatches(tx, term) {
					got = append(got, term)
					break
				}
			}
		}
		if len(got) == 0 {
			continue
		}
		sort.Strings(got)
		if out.Matched == nil {
			out.Matched = map[string][]string{}
		}
		out.Matched[name] = got
		out.Class = name
		hit++
	}
	if hit != 1 {
		out.Class = ClassUnclear
	}
	return out
}

// unmatchedMessages — SAF: hiçbir listenin hiçbir terimine uymayan metin
// sayısı (classifyErrorMessage ile aynı eşleşme kuralı).
func unmatchedMessages(texts []string, lists MessageTerms) int {
	n := normalizeMessageTerms(lists)
	all := append(append(append([]string(nil), n.BusinessRule...), n.TechnicalFault...), n.Infra...)
	out := 0
	for _, t := range texts {
		lt, hit := strings.ToLower(t), false
		for _, term := range all {
			if termMatches(lt, term) {
				hit = true
				break
			}
		}
		if !hit {
			out++
		}
	}
	return out
}

// Shadow — Investigation.Shadow: gölge kaydı (yalnız shadowVerdict açıkken).
type Shadow struct {
	// MessageClass — errors adımı okunduysa (checked / partial) istisna
	// gruplarının sınıfı; okunmadıysa ya da hata verisi yoksa alan YOK.
	MessageClass string              `json:"messageClass,omitempty"`
	Matched      map[string][]string `json:"matched,omitempty"`
	// MessagesInspected — sınıflanan istisna grubu sayısı (metin
	// kopyalanmaz; metin facts.errors.groups'ta). Sınıf yoksa alan yok.
	MessagesInspected *int `json:"messagesInspected,omitempty"`
	// MessagesUnmatched — v0.10.2494: hiçbir listenin hiçbir terimine
	// uymayan istisna grubu sayısı. YALNIZ değerlendirme tekrarında yazılır
	// (eval özeti "terim boşluğu" payı); canlı kayıt bayt bayt v0.10.2493.
	MessagesUnmatched *int `json:"messagesUnmatched,omitempty"`
	// Reach — erişim beyanındaki no_data satırlarının notu (adım →
	// true_negative | empty_source | unknown; shadow_reach.go). Erişim
	// durumu, kör nokta listesi ve bildirim kör noktaları DEĞİŞMEZ.
	Reach map[string]string `json:"reach,omitempty"`
	// BandCap / CappedBand / CapReason / Note — güven tavanı kuralı
	// (shadow_cap.go): en olası hipotezin bandı tavanla ne OLURDU. Gerçek
	// Band değişmez. Hipotez yoksa alanlar yok.
	BandCap    string `json:"bandCap,omitempty"`
	CappedBand string `json:"cappedBand,omitempty"`
	CapReason  string `json:"capReason,omitempty"`
	Note       string `json:"note,omitempty"`
}

// shadowFor — canlı koşuda sre_agent.shadowVerdict, tekrarda kayıttaki
// varyant (errorDetailFor deseni; canlı ayar tekrarı DEĞİŞTİRMEZ).
func shadowFor(rd readers, inv *Investigation) (bool, MessageTerms) {
	get := CurrentSettings
	if rd.settings != nil {
		get = rd.settings
	}
	c := get()
	if inv.Kind == KindReplay {
		return inv.ShadowVerdict, c.Terms()
	}
	return c.ShadowVerdictOn(), c.Terms()
}

// errorTexts — SAF: istisna gruplarının "tür mesaj" metinleri.
func errorTexts(ef *ErrorFacts) []string {
	out := make([]string, 0, len(ef.Groups))
	for _, g := range ef.Groups {
		out = append(out, strings.TrimSpace(g.Type+" "+g.Message))
	}
	return out
}

// errorsRead — SAF: errors adımı bu koşuda okundu mu (checked / partial).
func errorsRead(inv *Investigation) bool {
	st := reachOf(inv.Reach, stepErrors)
	return (st == ReachChecked || st == ReachPartial) && inv.Facts != nil && inv.Facts.Errors != nil
}

// computeShadow — SAF: kayıttan gölge alanları. Kaydın başka hiçbir alanına
// dokunmaz.
func computeShadow(inv *Investigation, terms MessageTerms) *Shadow {
	sh := &Shadow{}
	if errorsRead(inv) {
		texts := errorTexts(inv.Facts.Errors)
		r := classifyErrorMessage(texts, terms)
		n := len(texts)
		sh.MessageClass, sh.Matched, sh.MessagesInspected = r.Class, r.Matched, &n
		if inv.Kind == KindReplay {
			u := unmatchedMessages(texts, terms)
			sh.MessagesUnmatched = &u
		}
	}
	sh.Reach = shadowReachOf(inv)
	if len(inv.Hypotheses) > 0 {
		c := capBand(inv.Hypotheses[0].Band, reachOf(inv.Reach, stepErrors), sh.MessageClass)
		sh.BandCap, sh.CappedBand, sh.CapReason, sh.Note = c.Cap, c.Capped, c.Reason, c.Note
	}
	return sh
}

// applyShadow — açıkken gölgeyi hesaplar, kapalıyken alanı siler (önceki
// açık koşunun gölgesi kapalı koşuda kalmasın).
func applyShadow(rd readers, inv *Investigation) {
	on, terms := shadowFor(rd, inv)
	inv.ShadowVerdict = on
	if !on {
		inv.Shadow = nil
		return
	}
	inv.Shadow = computeShadow(inv, terms)
}

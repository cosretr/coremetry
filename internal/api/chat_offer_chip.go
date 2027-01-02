package api

// chat_offer_chip.go — v0.10.2550 (operatör 2026-12-04, prod cevabı): modelin
// cevabın sonunda önerdiği sonraki adım ("İstersen svc-a'nın hangi
// endpoint'te hata aldığına ineyim.") TIKLANABİLİR çip olur.
//
// Yeni algı yok: öneri bugünkü gibi kayıtlı asistan cevabından okunur
// (detectOffer / detectOfferExt; model çağrısı yok) ve konuşma durumuna yazılır.
// Tanınan öneri (kapalı küme offerKinds + pencere önerisi) için cevabın
// followups'ının BAŞINA tek çip eklenir: etiket Türkçe ve kısa ("Evet,
// svc-a hatalarına bak"), gönderdiği metin "evet" — yazıyla "evet" demekle
// AYNI yol (chat_state_resolve.go isOfferAccept → offerPrompt). Tanınmayan
// öneri çip almaz (uydurma yok). Soru çipi tavanı (nextStepMax = 3) korunur.
//
// Çip önyüzde statik / öneri çiplerinin ÖNÜNE çizilir (FollowupChips: tür
// "offer" ek çiptir; yalnız ek çip varsa öneri / statik liste arkasından gelir).
//
// Öneri cümlesi servis adı taşıyor ve konuşma durumunda servis yoksa (filo /
// takım sıralaması), cümledeki TEK canlı servis adı önerinin öznesi olur.
//
// Yalnız v2 (konuşma durumu açık): v1 yolunda chatStateTurn yok, cevap aynen.
// Cevabın sunucu eki (chat_loopfirst_tail.go) öneri algısından ÇIKARILIR:
// eki modelin son paragrafı sanmak tablonun son satırını öneri sayardı.

import (
	"strings"
)

// fuKindOffer — öneri kabul çipinin türü (önyüz aynı adı okur).
const fuKindOffer = "offer"

// offerAcceptText — çipin gönderdiği metin (offerAcceptPhrases'ta).
const offerAcceptText = "evet"

// offerChipLabelTR — SAF: çipin görünen etiketi ("" = çip yok).
func offerChipLabelTR(o *chatOffer) string {
	if o == nil {
		return ""
	}
	if o.Kind == offerKindWindow && o.ToMs > 0 {
		return "Evet, " + o.Label + " arasına bak"
	}
	if o.Kind == offerKindWindow {
		if w := windowDativeTR(o.RangeS); w != "" {
			return "Evet, " + w + " bak"
		}
		return ""
	}
	if offerKinds[o.Kind] == "" {
		return ""
	}
	if o.Ask != "" {
		return "Evet, önerdiğine bak"
	}
	if strings.TrimSpace(o.Service) == "" {
		return "Evet, " + offerKinds[o.Kind] + " göster"
	}
	return "Evet, " + offerPrompt(*o)
}

// withOfferChip — cevap olayına öneri çipi (başa); tanınmayan öneride aynen.
// Mevcut followups yoksa öneriler (suggestions) dokunulmaz: önyüz onları çipin
// arkasından çizer.
func withOfferChip(ans map[string]any, o *chatOffer) {
	label := offerChipLabelTR(o)
	if ans == nil || label == "" {
		return
	}
	chip := chatFollowup{Kind: fuKindOffer, Label: label, Text: offerAcceptText}
	existing, _ := ans["followups"].([]chatFollowup)
	out := []chatFollowup{chip}
	questions := 1
	for _, c := range existing {
		if c.Kind == fuKindOffer {
			continue
		}
		if isQuestionChip(c) {
			if questions >= nextStepMax {
				continue
			}
			questions++
		}
		out = append(out, c)
	}
	ans["followups"] = out
}

// offerSentence — SAF: öneri dilinin geçtiği cümle (son paragraf; yoksa "").
func offerSentence(answer string) string {
	t := normalizeGuidedMsg(strings.TrimSpace(answer))
	if i := strings.LastIndex(t, "\n\n"); i >= 0 {
		t = t[i+2:]
	}
	loc := offerCueExtRe.FindStringIndex(t)
	if loc == nil {
		return ""
	}
	start := 0
	for _, m := range offerSentenceStopRe.FindAllStringIndex(t[:loc[0]], -1) {
		start = m[1]
	}
	end := len(t)
	if m := offerSentenceStopRe.FindStringIndex(t[loc[1]:]); m != nil {
		end = loc[1] + m[1]
	}
	return t[start:end]
}

// offerPlainStems — hazır öneri isteminin zaten söylediği sözcüklerin kökleri.
var offerPlainStems = []string{"ister", "sonraki", "adım", "log", "hata", "exception", "istisna", "trace", "deploy", "rollout", "sürüm", "pod", "bak", "göster", "incele", "kontrol",
	"getir", "aç", "listele", "çıkar", "genişlet", "karşılaştır", "birlikte", "hemen", "şimdi", "yavaş", "servis", "için", "son", "saat", "gün", "dakika", "hafta", "detay", "ayrıntı",
	"daha", "doğrudan", "biraz", "olan", "ilgili", "mısın", "misin", "ederim", "edeyim", "tarafı", "durum", "var", "hangi", "endpoint", "aldığ", "nın", "nin", "nun", "nün", "lar", "ler"}

// offerAskText — SAF: öneri cümlesi hazır isteme sığmıyorsa cümlenin kendisi
// ("" = sığıyor). En az iki ek sözcük aranır; servis adı ek sözcük sayılmaz.
func offerAskText(answer string, services []string) string {
	sent := offerSentence(answer)
	if sent == "" {
		return ""
	}
	rest := sent
	for _, s := range services {
		if n := strings.ToLower(strings.TrimSpace(s)); n != "" && containsWord(rest, n) {
			rest = strings.ReplaceAll(rest, n, " ")
		}
	}
	extra := 0
	for _, t := range guidedTokens(rest) {
		if len([]rune(t)) >= 3 && !tokenHasPrefix([]string{t}, offerPlainStems...) && strings.IndexFunc(t, func(r rune) bool { return r >= '0' && r <= '9' }) < 0 {
			extra++
		}
	}
	if extra < 2 {
		return ""
	}
	return clipRunes(oneLine(sent), 300)
}

// offerNamedService — SAF: öneri cümlesindeki TEK canlı servis adı (yoksa ya
// da birden çok ad varsa ""). Ad sınırı: ASCII harf / rakam / - / _ / . değil
// (kesme işareti ve Türkçe ek sınırdır: "svc-a'nın").
func offerNamedService(answer string, services []string) string {
	sent := offerSentence(answer)
	if sent == "" {
		return ""
	}
	found := ""
	for _, svc := range services {
		n := strings.ToLower(strings.TrimSpace(svc))
		if n == "" || !containsWord(sent, n) {
			continue
		}
		if found != "" && !strings.EqualFold(found, svc) {
			return ""
		}
		found = svc
	}
	return found
}

func containsWord(s, w string) bool {
	edge := func(r byte) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.')
	}
	for i := 0; ; {
		j := strings.Index(s[i:], w)
		if j < 0 {
			return false
		}
		a, b := i+j, i+j+len(w)
		if (a == 0 || edge(s[a-1])) && (b == len(s) || edge(s[b]) || (s[b] == '.' && (b+1 == len(s) || s[b+1] == ' '))) {
			return true
		}
		i = a + 1
	}
}

package api

// chat_unread_fallback.go — ek turda da araç çağırmayan modelin cevabı teslim
// edilmez; soruyu sunucu okur.
//
// Gerçek model turu (2027-01-01): düzeltme notundan sonra model aynı cevabı
// araçsız tekrarladı ve ek tur hakkı bittiği için tekrar kullanıcıya gitti.
// tool_choice=required kullanılmaz: kendi barındırılan uç noktanın onu
// destekleyip desteklemediği istekten önce bilinemez, reddi de ek bir tur
// yakar. Onun yerine soru sınıfının tek okuması sunucuda koşar ve model bir kez
// o kanıtla anlatır. Okuma da olmazsa dürüst cümle gider.

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	unreadSeedCallID    = "server-read-id"
	chatServerReadLabel = "model veri okumadı, soruyu sunucu okuyor"
	// Servis belliyse adı geçer; bilinen şey yeniden sorulmaz.
	chatUnreadKnownTR      = "%s için bu sorunun verisini bu turda okuyamadım, o yüzden değer yazmıyorum. Aynı soruyu bir kez daha %s yeniden okurum."
	chatUnreadAnswerTR     = "Bu sorunun verisini bu turda okuyamadım, o yüzden değer yazmıyorum. Servis adını ve zaman aralığını yazıp yeniden sorarsan okurum."
	chatUnreadAnswerSizTR  = "Bu sorunun verisini bu turda okuyamadım, o yüzden değer yazmıyorum. Servis adını ve zaman aralığını yazıp yeniden sorarsanız okurum."
	unreadHuntBreakdownDef = "operations"
)

// unreadFallbackCall — SAF: soru sınıfının tek okuması. Önce ön okuma planı
// (kıyas, "neden yavaş", dış hedefler), sonra sınıf: hata sorusu → hatalı
// operasyonlar, gerisi → servis sağlığı. Servis bilinmiyorsa koşmaz.
func unreadFallbackCall(in subjectPrefetchIn, st ChatContext) (string, json.RawMessage, bool) {
	if tool, args, ok := subjectPrefetchPlan(in); ok {
		return tool, args, true
	}
	if in.Blocked || in.Offered == nil || pastedErrorAsk(in.Question) || smallTalkAsk(in.Question) || namesIdentifier(in.Question) && in.Service == "" {
		return "", nil, false
	}
	service := in.Service
	if service == "" {
		service = in.PageService
	}
	if service == "" || scopeWiderThanPage(in.Question) {
		return "", nil, false
	}
	rangeS := in.RangeS
	if rangeS <= 0 {
		rangeS = subjectPrefetchDefault
	}
	tool, v := mcptools.LFServiceHealthName, map[string]any{"service": service, "range_s": rangeS}
	low := normalizeGuidedMsg(in.Question)
	switch toks := guidedTokens(low); {
	case hasDeploySignal(toks):
		tool, v["baseline"] = mcptools.LFCompareWindowsName, "deploy"
	case hasProblemSignal(toks):
		tool, v = mcptools.LFProblemsName, map[string]any{"service": service, "view": "open"}
	case hasLogSignal(toks), hasDBSignal(toks), hasMessagingSignal(toks), tokenHasPrefix(toks, "trace", "span", "istek"), externalSubjectRe.MatchString(low):
		return "", nil, false // servis sağlığı bu sorunun cevabı değil
	case hasErrorSignal(toks), answerClassHint(in.Question, st, false) == classErrorHunt:
		tool, v["breakdown"] = mcptools.LFTopErrorsName, unreadHuntBreakdownDef
	}
	if !in.Offered(tool) {
		return "", nil, false
	}
	args, _ := json.Marshal(v)
	return tool, args, true
}

// stillUnread — ek turdan sonra gelen cevap da okunmamış veri iddiası mı.
func (u *ungroundedRetry) stillUnread(ctx context.Context, in ungroundedIn) bool {
	return u.used && !u.served && u.draft != nil && unreadNote(ctx, in) != ""
}

// serve — sunucu okudu (ya da okuyamadı): taslaklar bir daha teslim edilmez.
func (u *ungroundedRetry) serve() { u.served, u.draft = true, nil }

func unreadAnswerTR(siz bool, service string) string {
	if service != "" {
		verb := "gönderirsen"
		if siz {
			verb = "gönderirseniz"
		}
		return fmt.Sprintf(chatUnreadKnownTR, service, verb)
	}
	if siz {
		return chatUnreadAnswerSizTR
	}
	return chatUnreadAnswerTR
}

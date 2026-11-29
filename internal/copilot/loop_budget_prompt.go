package copilot

// loop_budget_prompt.go — v0.10.2493 (docs/audit/cosre-convergence-audit.md
// C2, karar K10 a): döngü çekirdeğinin SORGU HİJYENİ tavan cümlesi gerçek
// bütçeyi taşır. Eskiden sabit "bir turda en çok 6 tool çağrısı" yazıyordu;
// kod tabanı 8 çağrı / 5 tur, ölçekli ve Derin kipte 14'e kadar (api
// chat_deep.go). Model istemdeki küçük sayıya bakıp bütçenin altında
// duruyordu (audit Risk 3).
//
// Sabit metin varsayılan bütçeyi (8 / 5) taşır: bütçe bilinmeyen yüzeyler
// (evalset tek çağrısı) doğru varsayılanı görür. Canlı döngü alışverişin
// gerçek tavanını bildikten sonra cümleyi WithLoopBudget ile değiştirir.

import (
	"fmt"
	"strings"
)

// LoopPromptDefaultCalls / LoopPromptDefaultRounds — chatAgentLoopCapDefault'un
// sayıları; api'deki taban bütçeyle eşitliği api testinde (loopBudgetAt).
const (
	LoopPromptDefaultCalls  = 8
	LoopPromptDefaultRounds = 5
)

// chatAgentLoopCapTmpl — tavan cümlesi; chatAgentLoopCapDefault onun varsayılan
// sayılarla basılmış hâli (eşitlik testte).
const (
	chatAgentLoopCapTmpl    = "Bu soruda en çok %d tool çağrısı ve %d tur hakkın var; yetmezse eldekini raporla ve sor."
	chatAgentLoopCapDefault = "Bu soruda en çok 8 tool çağrısı ve 5 tur hakkın var; yetmezse eldekini raporla ve sor."
)

// LoopCallCapSentence — SAF: verilen bütçeyle tavan cümlesi.
func LoopCallCapSentence(calls, rounds int) string {
	return fmt.Sprintf(chatAgentLoopCapTmpl, calls, rounds)
}

// WithLoopBudget — SAF: istemdeki varsayılan tavan cümlesini alışverişin gerçek
// bütçesiyle değiştirir (tek geçiş). Cümle yoksa ya da bütçe geçersizse metin
// aynen döner.
func WithLoopBudget(prompt string, calls, rounds int) string {
	if calls <= 0 || rounds <= 0 {
		return prompt
	}
	return strings.Replace(prompt, chatAgentLoopCapDefault, LoopCallCapSentence(calls, rounds), 1)
}

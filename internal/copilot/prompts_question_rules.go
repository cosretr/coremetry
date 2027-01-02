package copilot

// prompts_question_rules.go — yalnız sorunun şekli gerektirince eklenen tek
// satırlık kurallar (v2 sohbet; api/chat_question_rules.go seçer). Değişmeyen
// istem büyümez.

import "strings"

// QuestionRule — bir soru şeklinin kuralı.
type QuestionRule int

const (
	RuleCompareWords QuestionRule = iota
	RuleThreshold
	RuleRepeat
	RuleSlowTrace
	RuleWhoDeployed
)

var questionRules = map[QuestionRule]string{
	RuleCompareWords: `Kıyasta yalnız okuduğun sayıları yaz. "İsteklerin üçte biri" gibi pay söyleme: p99 en yavaş %1'in sınırıdır, kaç isteğin yavaş olduğunu vermez.`,
	RuleThreshold:    `Kullanıcı bir süre eşiği söyledi. Her değeri o eşikle karşılaştır; eşiği aşan değeri "altında" diye yazma.`,
	RuleRepeat: `Tekrar sorusu: önceki günlerin aynı saatini oku. Okumadıysan "olur" ya da "olmaz" deme, hangi günlere bakmadığını söyle. ` +
		`Cevabın kendisiyle çelişmesin.`,
	RuleSlowTrace:   `Yavaşlığın nedeni için en yavaş trace'i oku (find_traces sort_by=slowest). Hatalı trace gecikmenin kanıtı değildir.`,
	RuleWhoDeployed: `Deploy'u kimin yaptığı Coremetry'de tutulmaz: bunu açıkça söyle, sonra sürümü ve saatini ver.`,
}

// QuestionRules — seçilen kuralların eki ("" = kural yok).
func QuestionRules(rules []QuestionRule) string {
	if len(rules) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nBU SORU İÇİN:")
	for _, r := range rules {
		b.WriteString("\n- " + questionRules[r])
	}
	return b.String()
}

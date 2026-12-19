package api

import (
	"fmt"
	"strings"
)

// chat_op_subject_veto.go — operasyon ön-getirmesinin (chat_operation_prefetch.go)
// veritabanı / kuyruk sorusunu kapmaması ve çok eşleşme sorusunun adayları
// metinde de sayması.
//
// Canlı bulgu (QA 2026-12-19): "<DB> veritabanında en yavaş sorgular hangileri?"
// ve "<topic> topic'inde consumer gecikmesi var mı?" model çağrılmadan "Mesajın 2
// operasyonla eşleşti; hangisine bakayım?" aldı: DB / topic adı katalogdaki
// "kafka.consume <...>" / "kafka.publish <...>" operasyonlarına BULANIK (alt-dize)
// oturuyordu. Soru operasyonu değil veritabanını / kuyruğu soruyor; DB / kuyruk
// sinyali taşıyan ve operasyon sözcüğü geçmeyen mesajda bulanık eşleşme
// ön-getirmeyi sahiplenmez → guided DB / messaging sağlığı (ya da döngü) cevaplar.
// Tam / harf duyarsız eşleşme (operasyon adının kendisi yazılmış) aynen kalır.

// subjectVetoesFuzzyOp — SAF: bulanık ÇOK eşleşmede (seçim çipi) mesaj DB ya da
// kuyruk sorusuysa (operasyon / endpoint sözcüğü yok) ön-getirme bu turu almaz.
// Tek bulanık eşleşme ("redis GET session neden yavaş?") derin bakışa gider:
// veto yalnız tahmin edilemeyen seçim sorusunu keser.
func subjectVetoesFuzzyOp(raw string, m opMatch) bool {
	if m.Kind != "fuzzy" || len(m.Ops) < 2 {
		return false
	}
	toks := guidedTokens(normalizeGuidedMsg(raw))
	if hasOperationWord(toks) {
		return false
	}
	return depSignal(plainSubjectTokens(toks, ""))
}

// plainSubjectTokens — SAF: konu sinyali için düz sözcükler. Tanımlayıcı
// biçimli belirteç ("kafka.consume", "orders_db") operasyon / ad parçasıdır,
// sinyal sayılmaz; çözülmüş servis adı ("kafka-gateway") da sayılmaz.
func plainSubjectTokens(toks []string, svc string) []string {
	svc = strings.ToLower(strings.TrimSpace(svc))
	out := make([]string, 0, len(toks))
	for _, t := range toks {
		if strings.ContainsAny(t, "._") || (svc != "" && strings.HasPrefix(t, svc)) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func depSignal(toks []string) bool { return hasDBSignal(toks) || hasMessagingSignal(toks) }

// opMultiMatchTextTR — SAF: çok eşleşme sorusu; adaylar (ilk shown tanesi)
// metinde de sayılır, çipler aynı listeyi taşır.
func opMultiMatchTextTR(siz bool, total int, shown []string) string {
	if len(shown) == 0 {
		return fmt.Sprintf("%s %d operasyonla eşleşti; hangisine bakayım?", opMatchSubjectTR(siz), total)
	}
	list := strings.Join(shown, ", ")
	if rest := total - len(shown); rest > 0 {
		list += fmt.Sprintf(" (+%d daha)", rest)
	}
	return fmt.Sprintf("%s %d operasyonla eşleşti: %s. Hangisine bakayım?", opMatchSubjectTR(siz), total, list)
}

// slowSubjectIsDependency — SAF: "en yavaş …" sorusunun öznesi trace /
// endpoint / operasyon / servis değil veritabanı / kuyruk ("<db> veritabanında
// en yavaş sorgular"). Sinyal servis adından ("redis-cache") okunmaz.
func slowSubjectIsDependency(toks []string, svc string) bool {
	if tokenHasPrefix(toks, "trace", "span") || hasOperationWord(toks) || hasServiceWord(toks) {
		return false
	}
	return depSignal(plainSubjectTokens(toks, svc))
}

// dbOrMsgSlowRoute — SAF: router'ın bağımlılık sırası (kuyruk önce, sonra DB).
func dbOrMsgSlowRoute(toks []string, svc, env string) guidedRoute {
	if hasMessagingSignal(plainSubjectTokens(toks, svc)) {
		return guidedRoute{Intent: guidedMessagingHealth, Service: svc, Env: env}
	}
	return guidedRoute{Intent: guidedDBHealth, Service: svc, Env: env}
}

package api

// answer_verify_carry.go — QA 2026-12-19: önceki turun doğrulanmış değerleri
// sonraki turun kanıtıdır.
//
// Canlı örnek: ilk tur servis_health'ten "p99 443 ms" okudu ve doğrulayıcıdan
// geçti; ikinci turda model aynı değeri kıyas için yeniden yazdı, ama o turun
// araçları p99'u döndürmediği için cevap "† Bu turun verisinde bulunamadı:
// «443 ms»" dipnotu aldı. Aynısı ad için: ilk turda trace'ten okunan
// "edge-gateway" üçüncü turda "bu pencerede çağıran olarak görünmedi"
// cümlesinde işaretlendi. Kanıt yalnız bu alışverişin araç sonuçlarıydı;
// önceki turların araç sonuçları sunucuda tutulmaz (istemci geçmişi yalnız
// metindir, chat_history_sanitize.go).
//
// Şimdi turun sonunda (chatStateTurn.finalize) cevabın doğrulanmış ya da
// türetilmiş ölçümleri ve doğrulanmış varlık adları konuşma durumuna (ChatContext.Grounded, Redis) yazılır;
// sonraki turda noteState onları kanıta ekler. Taşınan şey modelin metni
// değil doğrulayıcının kabul ettiği değerlerdir: uyuşmayan (†) değer
// taşınmaz, uydurma sayı sonraki turda da işaretlenir. İstemci yankısından
// kurulan durum (fromClient) kanıt olmadığı için taşınan değerler de girmez.

import "strings"

// verifyGroundedMax — taşınan değer tavanı (en yenisi başta).
const verifyGroundedMax = 32

// groundedValues — turun cevabında doğrulanmış / türetilmiş ölçümler (sayı,
// yüzde, süre) ve doğrulanmış varlık adları (geliş sırası, tekil). Kapalıyken
// ya da cevap yokken nil.
func (v *answerVerifyTurn) groundedValues() []string {
	r, ok := v.run()
	if !ok {
		return nil
	}
	var out []string
	for _, c := range r.Claims {
		switch c.Kind {
		case verifyKindNumber, verifyKindPercent, verifyKindDuration, verifyKindName, verifyKindTime, verifyKindDate, verifyKindQuote: // saat / tarih de (önceki turun deploy saati, pencere başı)
		default:
			continue
		}
		if c.Status != verifyVerified && c.Status != verifyDerived {
			continue
		}
		if t := strings.TrimSpace(c.Text); t != "" && !containsFold(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// carryGrounded — SAF: bu turun değerleri başa, öncekiler arkaya; tekil,
// ≤ verifyGroundedMax. İkisi de boşsa nil (JSON alanı yazılmaz).
func carryGrounded(fresh, prev []string) []string {
	var out []string
	for _, t := range append(append([]string(nil), fresh...), prev...) {
		if len(out) >= verifyGroundedMax {
			break
		}
		if t = strings.TrimSpace(t); t != "" && !containsFold(out, t) {
			out = append(out, t)
		}
	}
	return out
}

package api

// chat_loopfirst_tail.go — v0.10.2543 (operatör 2026-12-04, "Takımımın
// servisleri nasıl?" yeniden ele alındı): döngü-önce turda guided demetinin
// SUNUCU EKİ (route.AnswerTail).
//
// Guided yolda ek (takım servis tablosu + son exception grupları + "hangi
// servis?" sorusu; servis exception örnek tablosu; kök neden dürüstlük satırı)
// anlatımın arkasına, "Kaynak" künyesinden önce sunucu yazımıyla girer
// (copilot_guided.go runGuidedRoute). v0.10.2497'den beri döngü-önce turda ek
// modele VERİ olarak, kanıtın sonunda gidiyordu: araç sonucu tavanı önce onu
// kesiyor, kullanıcı tabloyu ancak modelin yeniden anlatımından alıyordu ve
// model hata verince okunmuş veri hiç görünmüyordu.
//
// Şimdi:
//   - araç (lfRun) eki modele göndermez; kısa hâli (route.TailBrief: sunucunun
//     olguları + kanıttaki aynı KURAL notu) gövdenin `server_tail` alanında,
//     kanıttan önce gider;
//   - ek turun toplayıcısına yazılır; cevap olayında (decorate) modelin
//     metninin ve sunucu grafiklerinin ARKASINA aynen eklenir. Bir turda birden
//     çok ek: her rota anahtarı bir kez, en çok lfTailMax ek / lfTailMaxBytes
//     bayt, sığmayan için "+N ek daha" satırı;
//   - cevap dikişi (answer_seam.go) eki modelin metninden ayırır: doğrulayıcı
//     işareti, üslup süzgeci ve olumsuz iddia dipnotu yalnız modelin bölgesine
//     uygulanır; ekin linkleri mevcut link denetiminden geçer (ekin kendi
//     linkleri sunucu linki sayılır — çip href'leri gibi);
//   - model nihai cevabı üretemezse (hata, süre): süre özeti açıksa özetin
//     arkasına, değilse hata cümlesi yerine tek satırlık dürüst not + ek
//     (lfTurn.failAnswer). stop künyesi ve ai_calls durumu değişmez.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// lfTailMax — bir cevaba eklenen en çok sunucu eki.
	lfTailMax = 3
	// lfTailMaxBytes — eklerin toplam bayt tavanı (takım eki 15 satırla ≈ 3–4 KB).
	lfTailMaxBytes = 16 << 10
	// lfTailFailNoteTR — model cevabı üretemediğinde ekin önündeki tek satır.
	lfTailFailNoteTR = "Model bu turda cevabı tamamlayamadı; aşağıdaki bölümler okunan veriden sunucu tarafından yazıldı (model yorumu yok)."
)

// lfTails — turun sunucu ekleri (yalnız tur gorutini).
type lfTails struct {
	parts   []string
	keys    map[string]bool
	size    int
	dropped int
	route   guidedRoute // ilk ekli rota (öneriler)
}

// lfTailKey — SAF: ekin yineleme anahtarı (araç, görünüm, rota kapsamı, pencere).
func lfTailKey(c lfCall, r guidedRoute) string {
	return strings.Join([]string{c.Tool, c.View, string(r.Intent), r.Team, r.Service, r.Env, strings.Join(r.Family, ","), strconv.FormatInt(c.RangeS, 10)}, "\x00")
}

// add — payın eki (yoksa no-op). Aynı anahtar bir kez; tavanı aşan sayılır.
func (x *lfTails) add(o lfOut) {
	if strings.TrimSpace(o.tail) == "" {
		return
	}
	if x.keys == nil {
		x.keys = map[string]bool{}
	}
	if x.keys[o.tailKey] {
		return
	}
	x.keys[o.tailKey] = true
	if len(x.parts) >= lfTailMax || x.size+len(o.tail) > lfTailMaxBytes {
		x.dropped++
		return
	}
	if len(x.parts) == 0 {
		x.route = o.route
	}
	x.parts = append(x.parts, o.tail)
	x.size += len(o.tail)
}

// text — SAF: eklerin birleşimi (her biri "\n\n" ile başlar) + dürüstlük satırı.
func (x *lfTails) text() string {
	if len(x.parts) == 0 {
		return ""
	}
	out := strings.Join(x.parts, "")
	if x.dropped > 0 {
		out += fmt.Sprintf("\n\n_+%d ek daha bu cevaba sığmadı (tavan %d ek); o bölümü ayrıca sor._", x.dropped, lfTailMax)
	}
	return out
}

// appendTails — cevap olayına sunucu ekleri: metnin arkasına aynen; dikiş
// için doğrulayıcıya bildirilir. Öneriler (eski istemci / çipsiz düşüş)
// guided'daki gibi ilk ekli rotadan. Ek yoksa olay aynen.
func (t *lfTurn) appendTails(ans map[string]any) {
	if t == nil {
		return
	}
	tail := t.tails.text()
	if tail == "" {
		return
	}
	text, _ := ans["text"].(string)
	ans["text"] = strings.TrimRight(text, " \t\r\n") + tail
	t.verify.noteServerTail(tail)
	if _, ok := ans["suggestions"]; !ok {
		if sg := guidedSuggestions(t.tails.route); len(sg) > 0 {
			ans["suggestions"] = sg
		}
	}
}

// failAnswer — model nihai cevabı üretemedi (hata ya da süre; kullanıcı
// iptali DEĞİL) ve turda sunucu eki okundu: hata cümlesinin yerine geçecek
// metin (ek decorate'te eklenir). Ek yoksa ok=false (bugünkü hata yolu).
func (t *lfTurn) failAnswer(err error) (string, bool) {
	if t == nil || len(t.tails.parts) == 0 || errors.Is(err, context.Canceled) {
		return "", false
	}
	return lfTailFailNoteTR, true
}

// noteServerTail — turun sunucu eki (son yazan kazanır).
func (v *answerVerifyTurn) noteServerTail(tail string) {
	if v == nil {
		return
	}
	v.mu.Lock()
	v.serverTail = tail
	v.mu.Unlock()
}

// serverTailText — dikişin okuduğu ek ("" = yok).
func (v *answerVerifyTurn) serverTailText() string {
	if v == nil {
		return ""
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.serverTail
}

// splitServerTail — SAF: cevap metni → (modelin bölgesi, ek, ekin ardı). Ek
// metinde yoksa bütün metin baş kalır.
func splitServerTail(text, tail string) (head, tl, post string) {
	if tail == "" {
		return text, "", ""
	}
	i := strings.LastIndex(text, tail)
	if i < 0 {
		return text, "", ""
	}
	return text[:i], tail, text[i+len(tail):]
}

// serverTailHrefs — SAF: ekin markdown link hedefleri (sunucu linki sayılır).
func serverTailHrefs(tail string) []string {
	var out []string
	for _, m := range appLinkMDRe.FindAllStringSubmatch(tail, -1) {
		out = append(out, m[3])
	}
	return out
}

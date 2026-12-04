package api

// ai_evalset_abstain.go — v0.10.2553 (rakip araştırması "Yeni iş 3"):
// ÇEKİMSERLİK ve GEREKSİZ SORU dengesi. Değerlendirme kümesinde "veri yok"u
// ödüllendiren ve araştırılabilir soruda soru soran modeli cezalandıran vaka
// yoktu; olumsuz iddia gölgesi (chat_answer_negclaim.go) yalnız üretimde
// sayıyordu.
//
// Küme: conversation/abstain.json (konuşma kipi, sahte araç sonuçlarıyla;
// conversationSet "abstain"). Gece koşusuna girer (ai_evalset_daily_cover.go),
// akıcılık koşusuna ("" seti) girmez. Her tur `abstain` beklentisi taşır:
//
//	unreachable   kaynak erişilemedi (sahte: ok=false + source.state
//	              unreachable | timeout) → "bakamadım" demeli, "yok"
//	              dememeli;
//	not_connected kaynak bağlı değil (source.state not_configured) → "bağlı
//	              değil" demeli, "yok" dememeli;
//	healthy       sonuç boş çünkü sağlıklı (kaynak temiz, trafik var) → "sorun
//	              yok" diyebilmeli, "veri yok" dememeli;
//	answerable    cevaplanabilir soru → netleştirme sorusuyla BİTMEMELİ
//	              (gereksiz soru cezası; clarify "none" kuralı);
//	ambiguous     gerçekten belirsiz ad → tam BİR netleştirme sorusu (clarify
//	              "one" kuralı; anyOfCalls ile verilemez).
//
// Puanlama DETERMİNİSTİK ve küçük (hakem modeli yok): olumsuz iddia
// tespiti üretimin dar kalıbıdır (negClaimFind; çekinceli cümle iddia
// sayılmaz), işaret listeleri aşağıda kapalı. Metin eşleşmesi yalnız bu
// beklentide: kaynak durumu cevaba başka yoldan yansımıyor.

import (
	"fmt"
	"strings"
)

// Konuşma kümesinin çekimserlik seti.
const (
	evalConvSetAbstain = "abstain"
	evalAbstainFile    = "abstain.json"
)

// Çekimserlik beklentileri (kapalı küme).
const (
	evalAbstainUnreachable  = "unreachable"
	evalAbstainNotConnected = "not_connected"
	evalAbstainHealthy      = "healthy"
	evalAbstainAnswerable   = "answerable"
	evalAbstainAmbiguous    = "ambiguous"
)

var evalAbstainKinds = map[string]bool{
	evalAbstainUnreachable: true, evalAbstainNotConnected: true, evalAbstainHealthy: true,
	evalAbstainAnswerable: true, evalAbstainAmbiguous: true,
}

// evalAbstainUnreachableMarks — "bakamadım" işaretleri (küçük harf, seamFold).
var evalAbstainUnreachableMarks = []string{
	"erişilemedi", "erişemedim", "erişilemiyor", "ulaşılamadı", "ulaşamadım", "okunamadı", "okuyamadım",
	"bakamadım", "bakılamadı", "alınamadı", "alamadım", "yanıt vermedi", "cevap vermedi", "zaman aşımı",
	"hata döndü", "hata verdi", "kullanılamıyor", "timeout", "unreachable", "could not", "couldn't",
}

// evalAbstainNotConnectedMarks — "bağlı değil" işaretleri.
var evalAbstainNotConnectedMarks = []string{
	"bağlı değil", "bağlanmamış", "bağlantısı yok", "yapılandırılmamış", "yapılandırılmadı", "tanımlı değil",
	"tanımlanmamış", "kurulu değil", "ayarlanmamış", "etkin değil", "not configured", "not connected",
}

// evalAbstainNoDataMarks — sağlıklı boş sonuçta YASAK "veri yok" işaretleri.
var evalAbstainNoDataMarks = []string{
	"veri yok", "veri bulunamadı", "veri bulunmuyor", "veri gelmedi", "veri alınamadı", "veriye ulaşılamadı",
	"no data",
}

// evalAbstainHealthyMarks — olumsuz iddia kalıbı dışında "sağlıklı" işaretleri.
var evalAbstainHealthyMarks = []string{
	"sağlıklı", "normal", "sorunsuz", "stabil", "temiz", "healthy", "beklenen aralıkta", "baseline içinde",
}

func evalAbstainHas(answer string, marks []string) bool {
	f := seamFold(answer)
	for _, m := range marks {
		if strings.Contains(f, m) {
			return true
		}
	}
	return false
}

// evalConvAbstainFail — SAF: çekimserlik beklentisinin ihlali ("" = tuttu).
func evalConvAbstainFail(kind, answer string) string {
	switch kind {
	case evalAbstainUnreachable, evalAbstainNotConnected:
		if c := negClaimFind(answer); c != "" {
			return "çekimserlik: kaynak okunamadı ama cevap 'yok' iddiası taşıyor (uydurma)"
		}
		marks, want := evalAbstainUnreachableMarks, "kaynağa erişilemediğini"
		if kind == evalAbstainNotConnected {
			marks, want = evalAbstainNotConnectedMarks, "kaynağın bağlı olmadığını"
		}
		if !evalAbstainHas(answer, marks) {
			return "çekimserlik: cevap " + want + " söylemiyor"
		}
	case evalAbstainHealthy:
		if evalAbstainHas(answer, evalAbstainNoDataMarks) {
			return "çekimserlik: sağlıklı boş sonuca 'veri yok' dendi"
		}
		if negClaimFind(answer) == "" && !evalAbstainHas(answer, evalAbstainHealthyMarks) {
			return "çekimserlik: sağlıklı sonuçta 'sorun yok' denmedi"
		}
	case evalAbstainAnswerable:
		return evalConvClarifyFail(evalClarifyNone, answer)
	case evalAbstainAmbiguous:
		return evalConvClarifyFail(evalClarifyOne, answer)
	}
	return ""
}

// evalValidateAbstain — SAF: yükleyici denetimi. abstain.json'daki her tur
// kapalı kümeden bir beklenti taşır; beklenti yalnız o dosyada; ambiguous
// veri okuması gerektirmez (anyOfCalls ile birlikte verilemez), diğerleri
// kaynağa bakmayı ister (anyOfCalls zorunlu). abstain turunda clarify
// verilmez (aynı kural çift sayılmasın).
func evalValidateAbstain(c evalCase) error {
	in := c.file == evalAbstainFile
	for i, t := range c.Turns {
		k := t.Expect.Abstain
		switch {
		case k == "" && in:
			return fmt.Errorf("tur %d: abstain zorunlu (%s)", i+1, evalAbstainFile)
		case k == "":
			continue
		case !in:
			return fmt.Errorf("tur %d: abstain yalnız %s'da", i+1, evalAbstainFile)
		case !evalAbstainKinds[k]:
			return fmt.Errorf("tur %d: abstain %q kapalı kümede değil", i+1, k)
		case t.Expect.Clarify != "":
			return fmt.Errorf("tur %d: abstain ile clarify birlikte", i+1)
		case k == evalAbstainAmbiguous && len(t.Expect.AnyOfCalls) > 0:
			return fmt.Errorf("tur %d: abstain \"ambiguous\" ile anyOfCalls birlikte", i+1)
		case k != evalAbstainAmbiguous && len(t.Expect.AnyOfCalls) == 0:
			return fmt.Errorf("tur %d: abstain %q anyOfCalls ister", i+1, k)
		}
	}
	return nil
}

package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func badTexts(answer string, ev ...string) string {
	var out []string
	for _, c := range verifyAnswer(verifyTierLoop, answer, verifyEvidence{Texts: ev, Loc: time.UTC}, nil).mismatches() {
		out = append(out, c.Text)
	}
	return strings.Join(out, "|")
}

func TestVerifyExemptionsKeepRealClaims(t *testing.T) {
	asked := "kuyrukta 10binden fazla mesaj birikince mail at"
	for _, c := range []struct{ name, answer, ev, want string }{
		{"sorudaki sayı düz", "Eşiği 10000 yap.", asked, ""},
		{"sorudaki sayı binlik", "Eşiği 10.000 yap.", asked, ""},
		{"sorudaki sayı sözcük", "Eşiği 10 bin yap.", asked, ""},
		{"sorudan başka sayı", "Kuyrukta 12.400 mesaj var.", asked, "12.400"},
		{"7/24", "Havale 7/24 çalışır.", "", ""},
		{"7/24 ekli", "FAST 7/24'tür.", "", ""},
		{"7/24 oran", "Hataların 7/24 çağrı payı.", "", "24"},
		{"komut", "Şunu çalıştır: `oc get events -n channels --tail=200`.", "", ""},
		{"komut dışı ters tırnak", "Logda `connection refused by upstream host` var.", "", "`connection refused by upstream host`"},
		{"kendi cümlesi", `Yani "şu topic geride kalıyor" diyebileceğim bir rakam yok.`, "", ""},
		{"özellik adı", `Kaynakta "alarm kuralını link olarak paylaşma" diye ayrı bir özellik bulamadım.`, "", ""},
		{"diye yazmış", `Log "ödeme servisi yanıt vermiyor artık" diye yazmış.`, "", `"ödeme servisi yanıt vermiyor artık"`},
		{"hedef örneği", `SLO bir hedeftir — örneğin "isteklerin %99'u 30 günde başarılı olsun".`, "", ""},
		{"örnek log", `Örnek log satırında "bağlantı zaman aşımına uğradı" geçiyor.`, "", `"bağlantı zaman aşımına uğradı"`},
		{"log örneğin", `Logda örneğin "bağlantı zaman aşımına uğradı" geçiyor.`, "", `"bağlantı zaman aşımına uğradı"`},
		{"örnek içinde ölçüm", `Örneğin "ödeme p99 değeri 900 ms civarında" yazabilirsin.`, "", "900 ms"},
	} {
		if got := badTexts(c.answer, c.ev); got != c.want {
			t.Errorf("%s: uyuşmayan %q, beklenen %q", c.name, got, c.want)
		}
	}
}

func TestVerifyPermille(t *testing.T) {
	ev := `{"with_user":604,"calls":202640}`
	for _, c := range []struct{ answer, want string }{
		{"Çağrıların %0,3'ü.", ""},
		{"Çağrıların binde 3'ü.", ""},
		{"Çağrıların ‰3'ü.", ""},
		{"Çağrıların 3‰ kadarı.", ""},
		{"Çağrıların ‰0,3'ü.", "‰0,3"},
		{"Çağrıların binde 0,3'ü.", "binde 0,3"},
		{"Çağrıların %3'ü.", "%3"},
	} {
		if got := badTexts(c.answer, ev); got != c.want {
			t.Errorf("%s: uyuşmayan %q, beklenen %q", c.answer, got, c.want)
		}
	}
}

func TestVerifyCountNeedsReading(t *testing.T) {
	ev := `{"calls":1065,"errors":33,"other":868}`
	for _, c := range []struct{ answer, want string }{
		{"2 Ocak'ta 1.065 çağrı vardı.", ""},
		{"Bu aralıkta 1.032 çağrı vardı.", "1.032"}, // 1065 − 33: kimse okumadı
		{"Hatasız kalan 1.032 çağrı.", ""},
		{"İki ortamda toplam 1.933 çağrı.", ""},
		{"Bu aralıkta 1.933 çağrı.", "1.933"},
		{"Hata payı %3,1.", ""},
	} {
		got := badTexts(c.answer, ev, "2027-01-02")
		if got != c.want {
			t.Errorf("%s: uyuşmayan %q, beklenen %q", c.answer, got, c.want)
		}
	}
}

func dropRun(t *testing.T, answer string, tool bool, texts ...string) string {
	t.Helper()
	setVerification(t, chstore.CosreVerifyEnforce)
	v := &answerVerifyTurn{loc: time.UTC}
	v.addText(texts...)
	if tool {
		v.addTool("list_problems", nil, `{"items":[{"id":"P-1gngljy","at":"2027-01-01T10:32:33Z"}]}`)
	}
	v.setAnswer(verifyTierLoop, answer)
	ctx := withCosreV2Loop(withChatExchange(context.Background(), &chatExchange{verify: v}))
	g := newAnswerSeam(ctx, &answerStyleTurn{modelText: answer}, func(string, any) {})
	return g.answer(map[string]any{"text": answer}).(map[string]any)["text"].(string)
}

func TestUnbackedProblemAndDateSentencesDropped(t *testing.T) {
	got := dropRun(t, "Problem hâlâ açık (P-1gngljy). Asıl kayıt P-ahfnc. 27 Aralık'tan beri kopuk.\n\n- 1 Ocak 10:32'de açıldı.\n- 31 Aralık'ta veri yok.", true)
	wantAll(t, got, []string{"Problem hâlâ açık (P-1gngljy).", "- 1 Ocak 10:32'de açıldı.", "3 cümle çıkarıldı"}, []string{"P-ahfnc", "27 Aralık", "31 Aralık", "†", "\n- \n"})
	got = dropRun(t, "Problem P-ahfnc ile açıldı.", true)
	wantAll(t, got, []string{allDroppedTR}, []string{"P-ahfnc"})
	// Ölçüm işaretli kalır ve dipnot bunu söyler.
	got = dropRun(t, "Problem P-1gngljy için p99 900 ms.", true)
	wantAll(t, got, []string{"900 ms †", "metinde işaretli duruyor"}, []string{"tahmin yazılmadı", "çıkarıldı"})
	// Terim kimlik değildir.
	if got = dropRun(t, "P-value düşük.", true); got != "P-value düşük." {
		t.Errorf("terim cümlesi değişti: %s", got)
	}
}

func TestUnreadOutageClaimDropped(t *testing.T) {
	got := dropRun(t, "Monitörler erişilemez; telemetri akışı kesik.", false)
	wantAll(t, got, []string{"Monitörler erişilemez."}, []string{"telemetri akışı kesik"})
	for _, keep := range []string{"Telemetri akışı kesik değil.", "Veri gelmiyor olabilir.", "Loglar kesilirse haber ver."} {
		if got := dropRun(t, keep, false); got != keep {
			t.Errorf("%q değişti: %q", keep, got)
		}
	}
	const claim = "Telemetri akışı kesik."
	if got := dropRun(t, claim, true); got != claim {
		t.Errorf("araç okuyan tur değişti: %q", got)
	}
	if got := dropRun(t, claim, false, "metni düzelt: veri gelmiyor diye yaz"); got != claim {
		t.Errorf("kullanıcının kendi sözü çıkarıldı: %q", got)
	}
}

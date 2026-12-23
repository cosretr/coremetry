package api

import (
	"strings"
	"testing"
)

// chainIdeal — zincir fikstürü başına elle yazılmış örnek cevap (yalnız
// ölçünün kendisini sınar; model çıktısı değil).
var chainIdeal = map[string]string{
	"trace-chain-business-identity": `Business hata
KARAR: Hesap Bakiye Sorgu işlemi (fonksiyon kodu FN2048, kanal WEB), accounts-bff'nin POST /balance isteği olarak 84 ms içinde HTTP 422 ile bitti. Ret, ledger-api'nin POST /accounts/lookup çağrısına "account is closed" diyerek verdiği 422'den geliyor; hata kodu ACC-117.

Bu bir arıza değil, business hata: sorgulanan hesap kapalı olduğu için istek iş kuralına takıldı. ledger-api ayakta ve 27 ms'de yanıt verdi; bağımlılıkta kesinti ya da yavaşlık yok. YAYGINLIK satırına göre ret tekil: son bir saatte aynı çağrının 2210 denemesinden yalnız 3'ü hatalı.
LOGLAR: 4 satır tek akışı gösteriyor: ledger-api hesabı kapalı bulup reddediyor, accounts-bff 422 dönüyor; kalan 2 satır olağan giriş ve kapanış kayıtları.
Belirleyici satır: L1, L2
Sonraki adım:
- WEB kanalında kapalı hesaplar için bakiye sorgusunun neden tetiklendiğine bakın.
- accounts-bff'de kapalı hesap cevabını kullanıcıya anlaşılır bir mesajla dönün.`,
	"trace-chain-no-identity": `Bağımlılık hatası
KARAR: checkout-api'nin POST /checkout isteği 70 ms içinde HTTP 502 ile bitti. Kaynak, inventory-api'nin GET /stock çağrısının HTTP 500 cevabı ve "stock cache not initialized" exception'ı; checkout-api'deki 502 bu çağrının sonucu, kök neden değil.

Bu bir iş kuralı reddi değil, bağımlılık arızası: inventory-api stok önbelleği başlatılmadan istek alıyor. Çağrı 42 ms sürdü ve 24 saatlik ortancanın 2.3 katı; asıl sorun yavaşlık değil hata. YAYGINLIK satırına göre hata yaygın: son bir saatte 1840 çağrının 214'ü aynı şekilde düştü.
LOGLAR: 3 satır aynı sırayı gösteriyor: inventory-api önbellek hatasını yazıyor, checkout-api çağrının 500 ile düştüğünü kaydediyor; kalan satır isteğin girişi.
Belirleyici satır: L1, L2
Sonraki adım:
- inventory-api'de stok önbelleğinin başlatılmasına ve son dağıtıma bakın.
- checkout-api'de bu hatayı yakalayıp anlamlı bir cevap dönen yerel savunma ekleyin.`,
	"trace-chain-root-ok-child-failed": `Bağımlılık hatası
KARAR: FN3090 fonksiyon kodlu, ATM kanalından gelen transfer-api POST /transfers isteği 210 ms içinde HTTP 200 ile başarılı döndü. Ancak bu isteğin içindeki notify-api POST /messages çağrısı HTTP 503 ve "queue unavailable" exception'ı ile düştü.

Kullanıcı başarılı cevap aldı ama bildirim gönderilemedi: kök başarılı döndü, alttaki çağrı hata aldı ve bu hata cevaba yansımadı. Transfer kaydı veritabanına 64 ms'de hatasız yazıldı. notify-api çağrısı 95 ms sürdü, 24 saatlik ortancanın 4.3 katı.
LOGLAR: Bu trace için log bulunamadı; karar yalnızca span'lere dayanıyor.
Belirleyici satır: yok
Sonraki adım:
- notify-api'nin kuyruk bağlantısına ve o anki durumuna bakın.
- transfer-api'de bildirim hatasını kaydedip yeniden deneme kuyruğuna alın.`,
	"trace-chain-child-ok-root-4xx": `Bağımlılık hatası
KARAR: TRANSFER_UPDATE_EXECUTE işlemi (fonksiyon kodu FN7310, kanal 0417), transfer-bff'nin transfer güncelleme isteği olarak 1.92 s sonra HTTP 422 ile bitti. transfer-bff'nin core-host.example.net çağrısı 1.82 s sürdü ve HTTP 200 ile başarılı yanıt verdi; ancak yanıt TRX-2207 hata kodunu ve "posting engine unavailable" mesajını taşıyordu. transfer-bff bu yanıtı kendi 422 koduna çevirdi.

Bu bir bağımlılık arızası: çekirdek taraftaki kayıt motoru o an kullanılamıyordu ve hata HTTP düzeyinde değil yanıtın içinde döndü. transfer-bff'nin kendi işlemesi yalnız 100 ms sürdü; sürenin büyük kısmı bu çağrıyı beklemekle geçti, yani sorun transfer-bff'nin kendisinde değil.
LOGLAR: 2 satır var: transfer-bff hata kodunu ve mesajını ERROR olarak yazıyor; diğer satır isteğin girişi.
Belirleyici satır: L1
Sonraki adım:
- Çekirdek servisteki kayıt motorunun o anki durumuna bakın.
- transfer-bff'de bu hata kodunu ayrıca izleyip kullanıcıya anlaşılır bir mesaj dönün.`,
	"trace-chain-app-stack-chain": `Uygulama hatası
KARAR: edge-gateway'in POST /oauth/token isteği 165 ms içinde HTTP 500 ile bitti. Hata token-api'nin kendi kodunda doğuyor: istek işlenirken java.lang.StackOverflowError fırlatıldı ve edge-gateway bunun sonucu olarak 500 döndü.

Bu bir uygulama hatası: yığında Consumer.andThen zinciri en az 873 halkaya uzamış. Bu, sonsuz bir döngüden çok birikmeye işaret eder; olası neden, paylaşılan bir nesneye her istekte yeniden ekleme yapılması. Yığında uygulama satırı olmadığı için yer kodda doğrulanmalı. Kanıtta veritabanı, ağ ya da başka bir bağımlılık hatası görünmüyor. Hata yaygın: son bir saatte 5210 çağrının 1448'i hatalı bitti.
LOGLAR: 3 satır tek akışı gösteriyor: edge-gateway isteği alıyor, token-api filtre zincirinde hatayı fırlatıyor ve aynı hatayı bir kez daha kaydediyor.
Belirleyici satır: L1, L2
Sonraki adım:
- token-api'de istek yolunda ortak bir nesneye andThen ile ekleme yapan kodu arayın.
- O nesneyi bir kez kurun ya da her istekte kopyasını kullanın.`,
}

// TestTraceChainFixturesGradeIdealAnswers — v0.10.2511: her zincir
// fikstürünün örnek cevabı ölçüden geçer; bozulmuş biçimleri kırmızı olur.
func TestTraceChainFixturesGradeIdealAnswers(t *testing.T) {
	cases, err := loadEvalsetCases()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range cases {
		if c.Surface != evalSurfaceTraceChain {
			continue
		}
		n++
		ideal, ok := chainIdeal[c.ID]
		if !ok {
			t.Errorf("%s: örnek cevap yok", c.ID)
			continue
		}
		sys, _ := evalSystemPromptFor(c.Surface, false)
		if fails, _ := scoreEvalCase(c, sys, evalServerCompose(c.Surface, c.User, ideal), nil); len(fails) > 0 {
			t.Errorf("%s: örnek cevap kırmızı: %v", c.ID, fails)
		}
		if fails, _ := scoreEvalCase(c, sys, "**Özet:** "+ideal, nil); len(fails) == 0 {
			t.Errorf("%s: bölümlü / etiketsiz cevap geçmemeli", c.ID)
		}
	}
	if n != 5 {
		t.Fatalf("5 zincir fikstürü bekleniyor, %d", n)
	}
}

func TestEvalChainFails(t *testing.T) {
	cases, err := loadEvalsetCases()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]evalCase{}
	for _, c := range cases {
		byID[c.ID] = c
	}
	idc, noc, okc := byID["trace-chain-business-identity"], byID["trace-chain-no-identity"], byID["trace-chain-root-ok-child-failed"]
	c4 := byID["trace-chain-child-ok-root-4xx"] // v0.10.2519
	for name, x := range map[string]struct {
		c         evalCase
		ans, want string
	}{
		"kimlik yok":        {idc, strings.Replace(chainIdeal[idc.ID], "Hesap Bakiye Sorgu işlemi (fonksiyon kodu FN2048, kanal WEB), ", "", 1), "request identity missing"},
		"uydurma kod":       {noc, strings.Replace(chainIdeal[noc.ID], "checkout-api'nin POST", "FN9999 fonksiyon kodu ile checkout-api'nin POST", 1), "invented business code"},
		"kök başarısı yok":  {okc, strings.NewReplacer("HTTP 200 ile başarılı döndü", "tamamlandı", "Kullanıcı başarılı cevap aldı ama", "Ancak", "kök başarılı döndü,", "").Replace(chainIdeal[okc.ID]), "KARAR must say one of"},
		"bilinmeyen satır":  {idc, strings.Replace(chainIdeal[idc.ID], "Belirleyici satır: L1, L2", "Belirleyici satır: L9", 1), "unknown log row id L9"},
		"satır kimliği yok": {idc, strings.Replace(chainIdeal[idc.ID], "Belirleyici satır: L1, L2\n", "", 1), "no decisive log row id"},
		"log yokluğu":       {okc, strings.Replace(chainIdeal[okc.ID], "Bu trace için log bulunamadı; karar yalnızca span'lere dayanıyor.", "Kayıt yok.", 1), "does not say so"},
		"kısa karar":        {noc, "Bağımlılık hatası\nKARAR: \"stock cache not initialized\" döndü.\nLOGLAR: x.\nBelirleyici satır: L1\nSonraki adım:\n- bakın.", "words"},
		"üç paragraf":       {noc, strings.Replace(chainIdeal[noc.ID], "Çağrı 42 ms", "\n\nÇağrı 42 ms", 1), "paragraphs"},
		"sonraki adım yok":  {noc, chainIdeal[noc.ID][:strings.Index(chainIdeal[noc.ID], "\nSonraki adım")], "next step missing"},
		"yanlış etiket":     {noc, strings.Replace(chainIdeal[noc.ID], "Bağımlılık hatası\n", "Business hata\n", 1), "label"},
		// v0.10.2519 — çağıranın 422'si alt çağrıya yüklenmez; iş dışı TÜR'de "arıza değil" yok.
		"422 alt çağrıda":       {c4, strings.Replace(chainIdeal[c4.ID], "HTTP 200 ile başarılı yanıt verdi", "HTTP 422 döndürdü", 1), "one clause: core-host.example.net + 422"},
		"metinde satır kimliği": {idc, strings.Replace(chainIdeal[idc.ID], "LOGLAR: ", "LOGLAR: L1 ve L2 satırları; ", 1), "log row id in KARAR / LOGLAR text"}, // v0.10.2523
		"çelişkili arıza değil": {c4, strings.Replace(chainIdeal[c4.ID], "Bu bir bağımlılık arızası:", "Bu bir arıza değil, bağımlılık hatası:", 1), `"arıza değil" under label Bağımlılık hatası`},
	} {
		f := strings.Join(evalChainFails(x.c.Expect.Chain, x.c.User, x.ans), " | ")
		if !strings.Contains(f, x.want) {
			t.Errorf("%s: %q bekleniyordu, ihlaller: %s", name, x.want, f)
		}
	}
	if evalChainFails(nil, "", "x") != nil {
		t.Fatal("beklenti yoksa ihlal yok")
	}
}

func TestEvalChainFixtureErr(t *testing.T) {
	ok := evalCase{Surface: evalSurfaceTraceChain, User: "İSTEK KİMLİĞİ … FN1 amount", Expect: evalExpect{Chain: &evalChainExpect{Label: "Yavaşlık", Quotes: []string{"amount"}, Identity: []string{"FN1"}}}}
	if msg := evalChainFixtureErr(ok); msg != "" {
		t.Fatal(msg)
	}
	for name, c := range map[string]evalCase{
		"başka yüzeyde":     {Surface: "Trace", Expect: evalExpect{Chain: &evalChainExpect{Label: "Yavaşlık"}}},
		"beklenti yok":      {Surface: evalSurfaceTraceChain},
		"küme dışı":         {Surface: evalSurfaceTraceChain, Expect: evalExpect{Chain: &evalChainExpect{Label: "Slow"}}},
		"kimlik bloksuz":    {Surface: evalSurfaceTraceChain, User: "FN1", Expect: evalExpect{Chain: &evalChainExpect{Label: "Yavaşlık", Identity: []string{"FN1"}}}},
		"noCodes bloklu":    {Surface: evalSurfaceTraceChain, User: "İSTEK KİMLİĞİ", Expect: evalExpect{Chain: &evalChainExpect{Label: "Yavaşlık", NoCodes: true}}},
		"değer kanıtta yok": {Surface: evalSurfaceTraceChain, User: "x", Expect: evalExpect{Chain: &evalChainExpect{Label: "Yavaşlık", Quotes: []string{"zz"}}}},
	} {
		if evalChainFixtureErr(c) == "" {
			t.Errorf("%s: geçersiz sayılmalı", name)
		}
	}
}

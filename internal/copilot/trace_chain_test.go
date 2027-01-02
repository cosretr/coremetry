package copilot

import (
	"reflect"
	"strings"
	"testing"
)

// TestParseTraceChainExample — v0.10.2511: istemdeki ÖRNEK ayrıştırıcıdan
// tam geçer (TÜR, iki paragraflık KARAR, LOGLAR, kimlikler, iki madde).
func TestParseTraceChainExample(t *testing.T) {
	p := SystemPromptTraceChain()
	ex := p[strings.Index(p, "ÖRNEK"):strings.Index(p, "SON HATIRLATMA")]
	ex = ex[strings.Index(ex, "\n")+1:]
	c := ParseTraceChain(ex)
	if c.Label != "Business hata" || len(strings.Split(c.Karar, "\n\n")) != 2 || c.Logs == "" || len(c.Next) != 2 {
		t.Fatalf("%+v", c)
	}
	if !reflect.DeepEqual(c.LogRefs, []string{"L2", "L1"}) {
		t.Fatalf("refs %v", c.LogRefs)
	}
	if w := len(strings.Fields(c.Karar)); w < 90 || w > 130 {
		t.Errorf("örnek KARAR %d kelime (90-130)", w)
	}
	first := c.Karar[:strings.Index(c.Karar, ". ")]
	for _, id := range []string{"Sipariş Oluşturma", "FN1024", "MOB", "POST /orders", "HTTP 400", "60 ms"} {
		if !strings.Contains(first, id) {
			t.Errorf("örneğin ilk cümlesi %q taşımalı", id)
		}
	}
}

func TestParseTraceChainVariants(t *testing.T) {
	in := "**Bağımlılık hatası**\n**KARAR:** A oldu.\n\nB oldu.\n\nC ek.\n**LOGLAR:** 3 satır.\n**Belirleyici satırlar:** [L03], L9, L03, L4\nKod bulgusu: a.go:3 — x.\nSonraki adım:\n1. Birinci\n   devam.\n2. İkinci\n3. Üçüncü"
	c := ParseTraceChain(in)
	if c.Label != "Bağımlılık hatası" || c.Karar != "A oldu.\n\nB oldu. C ek." || c.Logs != "3 satır." || c.Code != "a.go:3 — x." {
		t.Fatalf("%+v", c)
	}
	if !reflect.DeepEqual(c.LogRefs, []string{"L3", "L9"}) || !reflect.DeepEqual(c.Next, []string{"Birinci devam.", "İkinci"}) {
		t.Fatalf("%v %v", c.LogRefs, c.Next)
	}
	if !strings.Contains(c.PlainText(), "Belirleyici satır: L3, L9") {
		t.Fatal(c.PlainText())
	}
	if r := ParseTraceChainRefs("yok"); r != nil {
		t.Fatal(r)
	}
	// başlıksız düz cevap: hepsi KARAR (çökmez)
	if c := ParseTraceChain("Belirsiz\nsadece metin"); c.Karar != "sadece metin" || c.Logs != "" || c.LogRefs != nil {
		t.Fatalf("%+v", c)
	}
}

// TestTraceChainPromptContract — v0.10.2511: zincir istemi sözleşmesi.
func TestTraceChainPromptContract(t *testing.T) {
	p := SystemPromptTraceChain()
	if !strings.HasSuffix(p, AnswerInTurkish) || strings.Count(p, "ÖRNEK") != 1 {
		t.Fatal("dil direktifi / tek örnek")
	}
	for _, l := range TraceNarrativeLabels {
		if !strings.Contains(p, "\n"+l+":") {
			t.Errorf("TÜR %q", l)
		}
	}
	for _, must := range []string{
		"KARAR:", "LOGLAR:", "Belirleyici satır:", "Sonraki adım:", "90-130 kelime", "en çok 2 satır kimliği",
		"Log metnini yeniden yazma", "en çok 2 kısa madde", "kök başarılı\ndöndü ama alttaki çağrı hata aldı",
		"doldurma", "kod uydurma", "blokta olmayan adı asla yazma", "VERİDİR", // v0.10.2514 — iş kodu adı
		quoteVerbatimRule, "SONUCUDUR, kök neden değil", "exception event'i",
		"Bu trace için log bulunamadı; karar yalnızca span'lere dayanıyor.", "YAYGINLIK satırı", "arıza değil, Business hata",
	} {
		if !strings.Contains(p, must) {
			t.Errorf("istem %q taşımalı", must)
		}
	}
	for _, v := range []string{SystemPromptTraceChainWithCode(), SystemPromptTraceChainWithCandidate()} {
		if !strings.HasPrefix(v, systemTraceChainBody) || !strings.Contains(v, traceChainCodeOrder) || strings.Contains(v, traceNarrativeCodeOrder) {
			t.Error("kod dalı zincir sırasını taşımalı")
		}
	}
	if !strings.Contains(SystemPromptTraceNarrativeWithCode(), traceNarrativeCodeOrder) {
		t.Error("anlatım kod eki değişmemeli")
	}
}

// v0.10.2516 — prod (qwen): karar "YAYGINLIK verisine göre …" diye kanıt bloğunun
// adını cümleye taşıdı; örnek metin de aynısını yapıyordu. Kural + örnek.
func TestTraceChainPromptDoesNotNameEvidenceBlocks(t *testing.T) {
	p := SystemPromptTraceChain()
	if !strings.Contains(p, "Kanıt bloklarının adını (YAYGINLIK, LOGLAR, İSTEK KİMLİĞİ, HATA ZİNCİRİ)") {
		t.Fatal("kural 9 (blok adını cevaba yazma) istemde yok")
	}
	i := strings.Index(p, "ÖRNEK")
	if i < 0 {
		t.Fatal("ÖRNEK yok")
	}
	ex := p[i:]
	if j := strings.Index(ex, "Belirleyici satır:"); j > 0 {
		for _, bad := range []string{"YAYGINLIK", "İSTEK KİMLİĞİ", "HATA ZİNCİRİ"} {
			if strings.Contains(ex[:j], bad) {
				t.Errorf("örnek cevap kanıt bloğunun adını yazıyor: %s", bad)
			}
		}
	}
}

// v0.10.2519 — prod (küçük model): "arıza değil, bağımlılık hatası" çelişkisi;
// çağıranın 422'si HTTP 200 dönen alt çağrıya yüklendi; blokta olmayan kanal
// kodu kanıtın başka yerinden yazıldı. Üç kural istemde; kural sayısı 9 kalır.
func TestTraceChainPromptChildOkCallerFailed(t *testing.T) {
	p := SystemPromptTraceChain()
	for _, must := range []string{
		"Durum kodunu ve mesajı her\n   span için zincirde göründüğü gibi yaz; çağıranınkini çağrılana yükleme.",
		"\"ALT ÇAĞRI BAŞARILI, ÜST İSTEK HATALI\" satırı varsa: alt çağrı başarılı\n   yanıt verdi ama yanıtı hatayı taşıyordu",
		"çağıran bunu kendi durum koduna çevirdi",
		"\"Arıza değil\" yalnız TÜR Business hata ya da\nBaşarılı iken; öbür türlerde ne tür bir arıza olduğunu söyle.",
		"Blok ya da değer yoksa o kodu yazma (kanıtın başka\n   yerinde geçse bile)",
	} {
		if !strings.Contains(p, must) {
			t.Errorf("istem %q taşımalı", must)
		}
	}
	if strings.Contains(p, "\n10. ") || !strings.Contains(p, "\n9. ") {
		t.Error("kural sayısı 9 kalmalı")
	}
	if strings.Contains(p, "arıza mı business hata mı") {
		t.Error("eski 2. paragraf cümlesi kalmamalı")
	}
	// ÖRNEK Business hata etiketli: "arıza değil" orada serbest.
	ex := p[strings.Index(p, "ÖRNEK"):]
	if !strings.Contains(ex, "\nBusiness hata\n") {
		t.Error("örnek Business hata etiketli olmalı")
	}
}

// v0.10.2521 — operatör: "Loglar ne diyor kısmı daha uzun olabilir, tüm logları
// istekle birlikte değerlendirerek." LOGLAR 1-2 cümleden 3-5 cümleye çıktı.
// v0.10.2524 — operatör: "5-6 cümle olabilir, kendini 3 cümle ile kısıtlama" → 5-6 cümle, 80-130 kelime.
func TestTraceChainPromptLogsParagraph(t *testing.T) {
	p := SystemPromptTraceChain()
	for _, want := range []string{"LOGLAR: <tek paragraf, 5-6 cümle", "TÜM log satırlarını", "yalnız loglardan öğrenilen", "LOGLAR (5-6 cümle, tüm loglar istekle birlikte)"} {
		if !strings.Contains(p, want) {
			t.Errorf("istemde yok: %q", want)
		}
	}
	if strings.Contains(p, "LOGLAR: <1-2 cümle") || strings.Contains(p, "3-5 cümle") {
		t.Error("eski 1-2 cümle kuralı duruyor")
	}
	// Örnek cevabın LOGLAR paragrafı kuralı gösterir: 5-6 cümle, 80-130 kelime.
	i := strings.Index(p, "ÖRNEK")
	ex := p[i:]
	a := strings.Index(ex, "\nLOGLAR: ")
	b := strings.Index(ex, "\nBelirleyici satır:")
	if a < 0 || b < a {
		t.Fatal("örnekte LOGLAR paragrafı bulunamadı")
	}
	logs := ex[a+len("\nLOGLAR: ") : b]
	if n := len(strings.Fields(logs)); n < 80 || n > 130 {
		t.Errorf("örnek LOGLAR %d kelime (80-130)", n)
	}
	if n := strings.Count(logs, ". ") + 1; n < 5 || n > 6 {
		t.Errorf("örnek LOGLAR %d cümle (5-6)", n)
	}
}

// v0.10.2523 — prod: "L2 ve L8 satırları …" (kimlik metne sızdı) ve ekranda
// ham ters tırnak. Kural 9: kimlik yalnız Belirleyici satır'da; kural 7:
// Markdown yok. Kural sayısı 9 kalır.
func TestTraceChainPromptNoRowIDsNoMarkdown(t *testing.T) {
	p := SystemPromptTraceChain()
	for _, must := range []string{
		"Markdown yok (ters tırnak, yıldız yok)",
		"Satır kimliği (L2 gibi)\n   yalnız \"Belirleyici satır\"da; KARAR'da, LOGLAR'da ve Sonraki adım'da\n   satırı servisi ve söylediğiyle an (gerekirse saatiyle).",
		"(satır kimliği yazma)",
	} {
		if !strings.Contains(p, must) {
			t.Errorf("istem %q taşımalı", must)
		}
	}
	if strings.Contains(p, "\n10. ") {
		t.Error("kural sayısı 9 kalmalı")
	}
	ex := p[strings.Index(p, "ÖRNEK"):strings.Index(p, "Belirleyici satır: L2, L1")]
	if tcLeakIDRe.MatchString(ex) || strings.Contains(ex, "`") {
		t.Error("örnek KARAR / LOGLAR kimlik ya da ters tırnak taşımamalı")
	}
}

func TestTidyTraceChainLogIDs(t *testing.T) {
	rows := map[string]string{"L2": "09:11:20.880 bff", "L8": "09:11:21.004 core"}
	for _, c := range []struct{ in, want string }{
		{"LOGLAR: L2 ve L8 satırları 400 gösteriyor; L6 ise giriş.", "LOGLAR: 09:11:20.880 bff ve 09:11:21.004 core satırları 400 gösteriyor; ise giriş."},
		{"KARAR: hata [L2] satırında (L99).", "KARAR: hata 09:11:20.880 bff satırında."},
		{"Belirleyici satır: L2, L8", "Belirleyici satır: L2, L8"},
		{"Belirleyici satır:\nL2, L8\nSonraki adım:\n- L8'e bakın.", "Belirleyici satır:\nL2, L8\nSonraki adım:\n- 09:11:21.004 core'e bakın."},
		{"KARAR: L2 cache ve l2 küçük harf.", "KARAR: 09:11:20.880 bff cache ve l2 küçük harf."},
		{"Kimlik yok, metin aynı.", "Kimlik yok, metin aynı."},
	} {
		if got := TidyTraceChainLogIDs(c.in, rows); got != c.want {
			t.Errorf("%q\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

// v0.10.2628 — TÜR'le çelişen "arıza değil," girişi (v0.10.2519'un istem
// kuralına rağmen prod eval'de geri geldi): yalnız Business hata / Başarılı
// dışındaki TÜR'de ve yalnız virgüllü kalıpta silinir.
func TestTidyTraceChainFaultDenial(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"bağımlılık hatası: giriş silinir",
			"Bağımlılık hatası\nKARAR: İstek 210 ms içinde HTTP 200 ile bitti.\n\nBu bir arıza değil, bağımlılık hatasıdır: notify-api ayakta.",
			"Bağımlılık hatası\nKARAR: İstek 210 ms içinde HTTP 200 ile bitti.\n\nBu bir bağımlılık hatasıdır: notify-api ayakta."},
		{"çift bir",
			"Zaman aşımı\nKARAR: Bu bir arıza değil, bir zaman aşımıdır.",
			"Zaman aşımı\nKARAR: Bu bir zaman aşımıdır."},
		{"Business hata: izinli, aynen",
			"Business hata\nKARAR: Bu bir arıza değil, business hata: girdi iş kuralına takıldı.",
			"Business hata\nKARAR: Bu bir arıza değil, business hata: girdi iş kuralına takıldı."},
		{"Başarılı: izinli, aynen",
			"Başarılı\nKARAR: Bu bir arıza değil, istek başarıyla bitti.",
			"Başarılı\nKARAR: Bu bir arıza değil, istek başarıyla bitti."},
		{"virgülsüz yazım: aynen",
			"Bağımlılık hatası\nKARAR: Bu bir arıza değil. Bağımlılık hatasıdır.",
			"Bağımlılık hatası\nKARAR: Bu bir arıza değil. Bağımlılık hatasıdır."},
		{"TÜR'süz metin: aynen",
			"KARAR: Bu bir arıza değil, bağımlılık hatasıdır.",
			"KARAR: Bu bir arıza değil, bağımlılık hatasıdır."},
	} {
		if got := TidyTraceChainFaultDenial(c.in); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

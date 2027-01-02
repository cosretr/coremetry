package copilot

import (
	"strings"
	"testing"
)

const gNoLogs = "Bu trace için log bulunamadı; karar yalnızca span'lere dayanıyor."

// Apply tablo testi; her satır ayrıca parça parça akıtılır: akan metin,
// Apply'ın sonradan eklediği bölümler dışında, aynı olmalı.
func TestTraceChainGuardApply(t *testing.T) {
	long := "LOGLAR: Bu trace için log bulunamadı; karar yalnızca span'lere dayanıyor. Span verileri zinciri anlatıyor.\nİkinci satır.\n\n"
	for _, c := range []struct {
		name, in, want string
		g              TraceChainGuard
	}{
		{"boş koruma: bayt bayt aynı", "Zaman aşımı\nKARAR: x.\n" + long, "Zaman aşımı\nKARAR: x.\n" + long, TraceChainGuard{}},
		{"tür sunucudan", "**Bağımlılık hatası**\nKARAR: x.", "Business hata\nKARAR: x.", TraceChainGuard{Label: "Business hata"}},
		{"tür satırı yoksa eklenir", "KARAR: x.", "Business hata\nKARAR: x.", TraceChainGuard{Label: "Business hata"}},
		{"biçimsiz cevap aynen", "Hayır, log yok.\nBu kadar.", "Hayır, log yok.\nBu kadar.", TraceChainGuard{Label: "Business hata", NoLogs: gNoLogs}},
		{"mekanik satırdan sonra tür", "dış bağımlılık bekleme: db 3 ms\n\nYavaşlık\nKARAR: x.", "dış bağımlılık bekleme: db 3 ms\n\nBaşarılı\nKARAR: x.", TraceChainGuard{Label: "Başarılı"}},
		{"log yok: fazlası atılır", "Belirsiz\nKARAR: a.\n\nb.\n" + long + "Belirleyici satır: L1\nSonraki adım:\n- z.",
			"Belirsiz\nKARAR: a.\n\nb.\nLOGLAR: " + gNoLogs + "\nBelirleyici satır: yok\nSonraki adım:\n- z.", TraceChainGuard{NoLogs: gNoLogs}},
		{"log yok: bölüm hiç yazılmadıysa eklenir", "Belirsiz\nKARAR: a.\nSonraki adım:\n- z.",
			"Belirsiz\nKARAR: a.\nLOGLAR: " + gNoLogs + "\nSonraki adım:\n- z.", TraceChainGuard{NoLogs: gNoLogs}},
		{"kod dalı: Kod bulgusu korunur", "Belirsiz\nKARAR: a.\n" + long + "Belirleyici satır: yok\nKod bulgusu: f.go\n```go\nLOGLAR: y\n```\nSonraki adım:\n- z.",
			"Belirsiz\nKARAR: a.\nLOGLAR: " + gNoLogs + "\nBelirleyici satır: yok\nKod bulgusu: f.go\n```go\nLOGLAR: y\n```\nSonraki adım:\n- z.", TraceChainGuard{NoLogs: gNoLogs}},
		{"metin türle çelişmez: iş hatası", "Bağımlılık hatası\nKARAR: Bu bir bağımlılık hatasıdır, arıza değil.", "Business hata\nKARAR: Bu bir business hatasıdır, arıza değil.", TraceChainGuard{Label: "Business hata"}},
		{"metin türle çelişmez: başarılı istek", "Zaman aşımı\nKARAR: Bu bir zaman aşımı hatasıdır. Bu bir arıza değil.", "Başarılı\nKARAR: Alttaki çağrıdaki sorun bir zaman aşımı hatasıdır. Bu bir arıza değil.", TraceChainGuard{Label: "Başarılı"}},
		{"başarı cümlesi yoksa eklenir", "Başarılı\nKARAR: pricing hata aldı.", "Başarılı\nKARAR: İstek başarılı bitti. pricing hata aldı.", TraceChainGuard{Lead: "İstek başarılı bitti."}},
		{"başarı cümlesi varsa eklenmez", "Başarılı\nKARAR: İstek HTTP 200 ile başarıyla bitti.", "Başarılı\nKARAR: İstek HTTP 200 ile başarıyla bitti.", TraceChainGuard{Lead: "İstek başarılı bitti."}},
		{"doğrulama cümlesi yoksa KARAR sonuna", "Başarılı\nKARAR: a.\n\nb normal.\n\nLOGLAR: y.\nSonraki adım:\n- z.", "Başarılı\nKARAR: a.\n\nb normal. Doğrulanmalı.\n\nLOGLAR: y.\nSonraki adım:\n- z.", TraceChainGuard{Check: "Doğrulanmalı."}},
		{"doğrulama cümlesi varsa eklenmez", "Başarılı\nKARAR: a. Doğrulanmalı.", "Başarılı\nKARAR: a. Doğrulanmalı.", TraceChainGuard{Check: "Doğrulanmalı."}},
		{"doğrulama: biçimsiz cevap aynen", "Evet, normal.", "Evet, normal.", TraceChainGuard{Check: "Doğrulanmalı."}},
		{"doğrulama: Öneriler başlığından önce", "Başarılı\nKARAR: a.\nÖneriler:\n- m1", "Başarılı\nKARAR: a. Doğrulanmalı.\nÖneriler:\n- m1", TraceChainGuard{Check: "Doğrulanmalı."}},
		{"doğrulama: iki nokta almayan başlıktan önce", "Başarılı\nKARAR: a.\n\n**Sonraki adım**\n- m1", "Başarılı\nKARAR: a. Doğrulanmalı.\n\n**Sonraki adım**\n- m1", TraceChainGuard{Check: "Doğrulanmalı."}},
		{"doğrulama: kod bloğundan sonra", "Başarılı\nKARAR: a.\n```\nÖneriler:\n```\nLOGLAR: y.", "Başarılı\nKARAR: a.\n```\nÖneriler:\n```\n\nDoğrulanmalı.\nLOGLAR: y.", TraceChainGuard{Check: "Doğrulanmalı."}},
		{"doğrulama: kapanmamış kod bloğu", "Başarılı\nKARAR: a.\n```\nkod", "Başarılı\nKARAR: a.\n```\nkod\n```\n\nDoğrulanmalı.", TraceChainGuard{Check: "Doğrulanmalı."}},
		{"doğrulama: tablodan sonra", "Başarılı\nKARAR: a.\n| x |\n\nLOGLAR: y.", "Başarılı\nKARAR: a.\n| x |\n\nDoğrulanmalı.\n\nLOGLAR: y.", TraceChainGuard{Check: "Doğrulanmalı."}},
		{"sabit LOGLAR: Etki satırı kalır", "Belirsiz\nKARAR: a.\nLOGLAR: y.\n\nEtki: 69 istek.\nSonraki adım:\n- z.", "Belirsiz\nKARAR: a.\nLOGLAR: " + gNoLogs + "\n\nEtki: 69 istek.\nSonraki adım:\n- z.", TraceChainGuard{NoLogs: gNoLogs}},
		{"sabit LOGLAR: Belirleyici satırdan sonraki Kapsam kalır", "Belirsiz\nKARAR: a.\nLOGLAR: y.\nBelirleyici satır: L1\n**Kapsam:** 69 istek.", "Belirsiz\nKARAR: a.\nLOGLAR: " + gNoLogs + "\nBelirleyici satır: yok\n\n**Kapsam:** 69 istek.", TraceChainGuard{NoLogs: gNoLogs}},
		{"kopyalanan kanıt satırı", "TÜR (sunucu saptadı): Business hata.\nKARAR: a.", "Business hata\nKARAR: a.", TraceChainGuard{Label: "Business hata"}},
		{"kanıt satırı gerekçesiyle kopyalandı", "**TÜR (sunucu saptadı):** Business hata. ORA-20012 uygulamanın kendi attığı iş kuralı hatası.\n\nKARAR: a.", "Business hata\n\nKARAR: a.", TraceChainGuard{Label: "Business hata"}},
		{"tür ile KARAR aynı satırda", "TÜR: Zaman aşımı hatası KARAR: a.", "Business hata\nKARAR: a.", TraceChainGuard{Label: "Business hata"}},
		{"listeye uymayan tür", "Zaman aşımı hatası\nKARAR: a.", "Business hata\nKARAR: a.", TraceChainGuard{Label: "Business hata"}},
		{"türe eklenen söz", "Bağımlılık hatası - arıza\nKARAR: a.", "Business hata\nKARAR: a.", TraceChainGuard{Label: "Business hata"}},
		{"tür satırı başlık, tür altında", "TÜR:\nZaman aşımı\nKARAR: a.", "Business hata\nKARAR: a.", TraceChainGuard{Label: "Business hata"}},
		{"kısa giriş sözü korunur", "İşte açıklama\nKARAR: a.", "Business hata\nİşte açıklama\nKARAR: a.", TraceChainGuard{Label: "Business hata"}},
		{"uzun giriş sözü korunur", "Bu trace için kanıtı inceledim ve aşağıdaki sonuca vardım.\nKARAR: a.", "Business hata\nBu trace için kanıtı inceledim ve aşağıdaki sonuca vardım.\nKARAR: a.", TraceChainGuard{Label: "Business hata"}},
		{"biçimsiz cevap türle başlasa da aynen", "Zaman aşımı yok.\n\nÇağrı 3 ms sürdü.", "Zaman aşımı yok.\n\nÇağrı 3 ms sürdü.", TraceChainGuard{Label: "Business hata"}},
		{"biçimsiz tek satır", "Zaman aşımı yok.", "Zaman aşımı yok.", TraceChainGuard{Label: "Business hata"}},
		{"olumsuz cümle başarı sayılmaz", "Başarılı\nKARAR: İstek başarılı olmadı, müşteri hata aldı.", "Başarılı\nKARAR: İstek başarılı bitti. İstek başarılı olmadı, müşteri hata aldı.", TraceChainGuard{Lead: "İstek başarılı bitti."}},
		{"olumsuz cümle başarı sayılmaz", "Başarılı\nKARAR: Çağrı başarılı değil.", "Başarılı\nKARAR: İstek başarılı bitti. Çağrı başarılı değil.", TraceChainGuard{Lead: "İstek başarılı bitti."}},
		{"olumsuz cümle başarı sayılmaz", "Başarılı\nKARAR: İstek başarılı bir şekilde tamamlanamadı.", "Başarılı\nKARAR: İstek başarılı bitti. İstek başarılı bir şekilde tamamlanamadı.", TraceChainGuard{Lead: "İstek başarılı bitti."}},
		{"olumsuz cümle başarı sayılmaz", "Başarılı\nKARAR: İstek başarıyla sonuçlanmadı.", "Başarılı\nKARAR: İstek başarılı bitti. İstek başarıyla sonuçlanmadı.", TraceChainGuard{Lead: "İstek başarılı bitti."}},
		{"olumlu cümle, sonra olumsuz yan cümle", "Başarılı\nKARAR: İstek başarılı bitti, çağrı tamamlanmadı.", "Başarılı\nKARAR: İstek başarılı bitti, çağrı tamamlanmadı.", TraceChainGuard{Lead: "İstek başarılı bitti."}},
		{"log yok: öneriler silinmez Sonraki adımlar:", "Belirsiz\nKARAR: a.\nLOGLAR: uzun.\nBelirleyici satır: yok\nSonraki adımlar:\n- m1\n- m2", "Belirsiz\nKARAR: a.\nLOGLAR: " + gNoLogs + "\nBelirleyici satır: yok\nSonraki adımlar:\n- m1\n- m2", TraceChainGuard{NoLogs: gNoLogs}},
		{"log yok: öneriler silinmez Öneriler:", "Belirsiz\nKARAR: a.\nLOGLAR: uzun.\nBelirleyici satır: yok\nÖneriler:\n- m1\n- m2", "Belirsiz\nKARAR: a.\nLOGLAR: " + gNoLogs + "\nBelirleyici satır: yok\nÖneriler:\n- m1\n- m2", TraceChainGuard{NoLogs: gNoLogs}},
		{"log yok: öneriler silinmez **Sonraki adım**", "Belirsiz\nKARAR: a.\nLOGLAR: uzun.\nBelirleyici satır: yok\n**Sonraki adım**\n- m1\n- m2", "Belirsiz\nKARAR: a.\nLOGLAR: " + gNoLogs + "\nBelirleyici satır: yok\n**Sonraki adım**\n- m1\n- m2", TraceChainGuard{NoLogs: gNoLogs}},
		{"log yok: öneriler silinmez **Yapılması gerekenler**", "Belirsiz\nKARAR: a.\nLOGLAR: uzun.\nBelirleyici satır: yok\n**Yapılması gerekenler**\n- m1\n- m2", "Belirsiz\nKARAR: a.\nLOGLAR: " + gNoLogs + "\nBelirleyici satır: yok\n**Yapılması gerekenler**\n- m1\n- m2", TraceChainGuard{NoLogs: gNoLogs}},
		{"log yok: öneriler silinmez Kontrol listesi:", "Belirsiz\nKARAR: a.\nLOGLAR: uzun.\nBelirleyici satır: yok\nKontrol listesi:\n- m1\n- m2", "Belirsiz\nKARAR: a.\nLOGLAR: " + gNoLogs + "\nBelirleyici satır: yok\nKontrol listesi:\n- m1\n- m2", TraceChainGuard{NoLogs: gNoLogs}},
		{"log yok: Belirleyici satır hiç yoksa da öneriler kalır", "Belirsiz\nKARAR: a.\nLOGLAR: uzun.\nÖneriler:\n- m1", "Belirsiz\nKARAR: a.\nLOGLAR: " + gNoLogs + "\nÖneriler:\n- m1", TraceChainGuard{NoLogs: gNoLogs}},
	} {
		got := c.g.Apply(c.in)
		if got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
		if again := c.g.Apply(got); again != got {
			t.Errorf("%s: ikinci uygulama değiştirdi: %q", c.name, again)
		}
		for _, n := range []int{1, 3, 7, 1000} {
			var b strings.Builder
			w, done := c.g.Stream(func(s string) { b.WriteString(s) })
			for in := c.in; in != ""; {
				k := min(n, len(in))
				w(in[:k])
				in = in[k:]
			}
			done()
			if full := c.g.Apply(b.String()); full != c.want {
				t.Errorf("%s: akan (%d): %q", c.name, n, full)
			}
			if c.g.NoLogs != "" && strings.Contains(b.String(), "Span verileri") {
				t.Errorf("%s: akan cevapta fazlalık: %q", c.name, b.String())
			}
		}
	}
}

// KARAR paragrafı satır sonunu beklemeden akar.
func TestTraceChainGuardStreamsWithinLine(t *testing.T) {
	var b strings.Builder
	w, _ := TraceChainGuard{Label: "Business hata", NoLogs: gNoLogs}.Stream(func(s string) { b.WriteString(s) })
	w("Zaman aşımı\nKARAR: uzun bir cümle yazılıyor ve henüz satır bitmedi")
	if !strings.HasPrefix(b.String(), "Business hata\nKARAR: uzun bir cümle") {
		t.Fatalf("%q", b.String())
	}
}

func TestTidyTraceChainInternalNames(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"KARAR: x. YAYGINLIK verisi, 182 hata gösteriyor.", "KARAR: x. Çağrı sayımı, 182 hata gösteriyor."},
		{"Yaygınlık verisine göre yaygın; yaygınlık verisinin özeti.", "Çağrı sayımına göre yaygın; çağrı sayımının özeti."},
		{"hata ucu (span id 3a4a4f4b4a45fadf) teyit ediyor", "hata ucu teyit ediyor"},
		{"web-bff'deki öz süre 150 ms; servis içi öz süreye ait", "web-bff'deki servis içi süre 150 ms; servis içi süreye ait"},
		{"söz süresi doldu", "söz süresi doldu"},
		{"Yaygınlık satırına göre 84 hatalı çağrı var.", "Çağrı sayımına göre 84 hatalı çağrı var."},
		{"Sunucu notuna göre bu kaydın bağı kesin değil.", "Bu kaydın bağı kesin değil."},
		{"Ancak sunucu hesaplamalarına göre bu hatanın bağı yok.", "Ancak bu hatanın bağı yok."},
		{"ancak süre çelişkisi nedeniyle bu bekleme yaşanmadı", "ancak bu bekleme yaşanmadı"},
		{"Sunucu hesabına göre istek başarılı.", "İstek başarılı."},
		{"web sunucusuna göre ayarlayın", "web sunucusuna göre ayarlayın"},
		{"KARAR: a.\n```\nöz süre\n```", "KARAR: a.\n```\nöz süre\n```"},
	} {
		if got := TidyTraceChainInternalNames(c.in); got != c.want {
			t.Errorf("%q\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

func TestDropTraceStepsAbout(t *testing.T) {
	q := []string{"fraud decision DECLINE: rule HIGH_VELOCITY tripped"}
	in := "LOGLAR: fraud decision kaydı var.\nSonraki adım:\n- partner-two 502 hatalarını incele.\n- Fraud decision logunun ilgisizliğini teyit et."
	want := "LOGLAR: fraud decision kaydı var.\nSonraki adım:\n- partner-two 502 hatalarını incele."
	if got := DropTraceStepsAbout(in, q); got != want {
		t.Errorf("got %q", got)
	}
	// Tek madde çıkarılmaz; alıntı yoksa metin aynen kalır.
	only := "Sonraki adım:\n- Fraud decision logunu incele."
	if got := DropTraceStepsAbout(only, q); got != only {
		t.Errorf("tek madde: %q", got)
	}
	if got := DropTraceStepsAbout(in, nil); got != in {
		t.Errorf("alıntısız: %q", got)
	}
}

func TestFixTraceSingleClaim(t *testing.T) {
	const fact = "Hata yaygın: 84 hatalı çağrı / 836 çağrı."
	for _, c := range []struct{ in, want string }{
		{"Çağrı 1.15 s sürdü. Hata yaygın değil tekil görünüyor olsa da log var. Son.", "Çağrı 1.15 s sürdü. " + fact + " Son."},
		{"Sorun tekil değil, yaygın (84/836).", "Sorun tekil değil, yaygın (84/836)."},
		{"Sorunun tekil olmadığı görülüyor.", "Sorunun tekil olmadığı görülüyor."},
		{"Bu tekil bir hata değil.", "Bu tekil bir hata değil."},
	} {
		if got := FixTraceSingleClaim(c.in, fact); got != c.want {
			t.Errorf("%q\n got %q\nwant %q", c.in, got, c.want)
		}
	}
	if in := "Hata tekil."; FixTraceSingleClaim(in, "") != in {
		t.Error("sayım yokken metin değişti")
	}
}

func TestTraceChainCheckNotRepeated(t *testing.T) {
	g := TraceChainGuard{Label: "Başarılı", Check: "Kontrol reddetti ama istek başarılı döndü (HTTP 200); bu beklenen mi, doğrulanmalı."}
	in := "Başarılı\nKARAR: İstek başarılı bitti. Bu durum beklenen akış mı doğrulanmalı; ret geldi.\nSonraki adım:\n- x"
	if got := g.Apply(in); strings.Contains(got, g.Check) {
		t.Errorf("iki kez: %q", got)
	}
	if got := g.Apply("Başarılı\nKARAR: İstek başarılı bitti.\nSonraki adım:\n- x"); !strings.Contains(got, g.Check) {
		t.Errorf("eksik: %q", got)
	}
}

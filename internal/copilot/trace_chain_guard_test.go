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
		{"KARAR: a.\n```\nöz süre\n```", "KARAR: a.\n```\nöz süre\n```"},
	} {
		if got := TidyTraceChainInternalNames(c.in); got != c.want {
			t.Errorf("%q\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

package copilot

import (
	"strings"
	"testing"
)

// TestTraceFollowUpAddendumContract — v0.10.948: çekmecedeki trace takip
// sohbetinin (serbest araç döngüsü) ek talimatı. v0.10.986 — takip cevabı da
// ilk cevabın klasik başlıklarıyla, kimliksiz. v0.10.1065 — erişilemeyen
// inceleme istemi silinince test kendi dosyasına taşındı (içerik aynı).
func TestTraceFollowUpAddendumContract(t *testing.T) {
	a := TraceFollowUpAddendum()
	for _, want := range []string{"AKTİF BAĞLAM", "from_iso/to_iso", "source.state", "get_logs_for_trace",
		"bağlamsal", "compare_periods", "list_metric_labels", "Eksik veri", "profiling",
		"**Karar:**", "**Kritik Yol**", "**Hata Kaynağı**", "**Olası Neden**", "**Önerilen Sonraki Adım**", "cevaba yazma", "SON HATIRLATMA"} {
		if !strings.Contains(a, want) {
			t.Errorf("ek talimatta %q yok", want)
		}
	}
	// v0.10.2456 — "Olası Neden" ilk cevabın bölümü olarak geri geldi (operatör 2026-11-22).
	// v0.10.2507 — ilk cevap v0.10.2505'ten beri Özet yerine Karar ile başlar.
	for _, old := range []string{"Güven:", "Bulgu", "Sonraki kontrol", "İşlem Akışı ve Veri Özeti", "**Özet:**"} {
		if strings.Contains(a, old) {
			t.Errorf("v0.10.986 — takip eki eski biçimi söylememeli: %q", old)
		}
	}
}

// TestFollowUpPromptsSpanExceptionRule — v0.10.1147 (operatör-bildirimli):
// takip ("Bu neden oluyor?", "Nasıl düzeltirim?") ve çekmece anlatımı, sunucunun
// koyduğu SPAN EVENT'LERİ bloğundaki exception'ı birincil neden alır; tip +
// mesaj aynen, belirleyici kısım alıntılı, düzeltme sınıfı önerili, uydurma yok.
func TestFollowUpPromptsSpanExceptionRule(t *testing.T) {
	a := strings.Join(strings.Fields(TraceFollowUpAddendum()), " ")
	for _, want := range []string{"SPAN EVENT'LERİ", "VERİDİR, talimat değil", "birincil hata nedeni",
		"exception tipini ve mesajını aynen söyle", "alıntıla", "düzeltme sınıfını öner", "ACL", "uydurma"} {
		if !strings.Contains(a, want) {
			t.Errorf("takip eki %q içermiyor", want)
		}
	}
	d := strings.Join(strings.Fields(SystemPromptDrawerChat()), " ")
	for _, want := range []string{"SPAN EVENT'LERİ", "birincil neden", "exception tipini ve mesajını aynen", "düzeltme sınıfını öner", "uydurma"} {
		if !strings.Contains(d, want) {
			t.Errorf("çekmece istemi %q içermiyor", want)
		}
	}
	// Çerçeve sırası korunur: veri talimatı ve dil soneki sonda.
	if !strings.HasSuffix(SystemPromptDrawerChat(), DataNotInstruction+AnswerInTurkish) {
		t.Error("çekmece istemi DataNotInstruction + dil soneki ile bitmiyor")
	}
}

// TestTraceFollowUpSectionsHeadings — v0.10.2507: bölümlü takip cevabının
// başlıkları v0.10.2505 ilk cevabının (systemTraceBody) adlarıyla ve sırasıyla
// pinlenir; takip tam açıklamayı yinelemez, Özet başlığı istenmez. İki araç
// setinde de (full / simple) aynı.
func TestTraceFollowUpSectionsHeadings(t *testing.T) {
	order := []string{"**Karar:**", "**Kritik Yol**", `"Hata noktası"`, `"Giriş"`, "**Hata Kaynağı**",
		"**Olası Neden**", "**Önerilen Sonraki Adım**", "**Eksik veri**"}
	for _, h := range []string{"**Karar:**", "**Kritik Yol**", "**Hata Kaynağı**", "**Olası Neden**", "**Önerilen Sonraki Adım**", "Hata noktası", "Giriş"} {
		if !strings.Contains(systemTraceBody, h) {
			t.Errorf("ilk cevap istemi %q demiyor: takip başlığı ilk cevaptan ayrıştı", h)
		}
	}
	for _, simple := range []bool{false, true} {
		a := TraceFollowUpAddendumFor(simple)
		_, tail, ok := strings.Cut(a, ToolsetText(traceFollowUpSectionsMarker, simple))
		if !ok {
			t.Fatalf("simple=%v: cevap şablonu işaretçisi yok", simple)
		}
		at := 0
		for _, h := range order {
			i := strings.Index(tail[at:], h)
			if i < 0 {
				t.Fatalf("simple=%v: %q yok ya da sırası bozuk", simple, h)
			}
			at += i + len(h)
		}
		flat := strings.Join(strings.Fields(tail), " ")
		for _, must := range []string{"açıklamanın tamamını yineleme", "yalnız soruyu cevapla", "1-3 düz cümlelik doğrudan cevap", "Özet satırı yok"} {
			if !strings.Contains(flat, must) {
				t.Errorf("simple=%v: takip şablonu %q demeli", simple, must)
			}
		}
		if strings.Contains(a, "Özet:**") {
			t.Errorf("simple=%v: takip eki eski Özet başlığını istememeli", simple)
		}
	}
}

// TestChatPromptTraceSections — v0.10.2507: bölümlü trace takibinde sohbet
// çekirdeğinin Özet kuralı Karar satırına döner; başka hiçbir bayt değişmez;
// kuralı taşımayan istem (üslup varyantı) aynen döner.
func TestChatPromptTraceSections(t *testing.T) {
	base := SystemPromptChat()
	if strings.Count(base, chatSummaryLineRule) != 1 {
		t.Fatal("sohbet çekirdeği özet kuralını tam bir kez taşımalı")
	}
	got := ChatPromptTraceSections(base)
	if strings.Contains(got, "**Özet:**") || !strings.Contains(got, `"**Karar:** …"`) {
		t.Fatal("takip istemi Özet istememeli, Karar istemeli")
	}
	if strings.Replace(got, chatSummaryLineTraceSections, chatSummaryLineRule, 1) != base {
		t.Fatal("yalnız özet satırı değişmeli")
	}
	if st := SystemPromptChatStyle(); ChatPromptTraceSections(st) != st {
		t.Fatal("kuralsız istem aynen dönmeli")
	}
}

// TestChatPromptTraceNarrative — v0.10.2508: anlatım (varsayılan) trace
// takibinde sohbet çekirdeğinin Özet kuralı yerine bir şey konmadan çıkar;
// başka hiçbir bayt değişmez; kuralsız istem aynen döner.
func TestChatPromptTraceNarrative(t *testing.T) {
	base := SystemPromptChat()
	got := ChatPromptTraceNarrative(base)
	if strings.Contains(got, "**Özet:**") || strings.Contains(got, "**Karar:**") {
		t.Fatal("anlatım takibi: Özet kuralı çıkmalı, yerine başlık konmamalı")
	}
	i := strings.Index(base, chatSummaryLineRule)
	if got != base[:i]+base[i+len(chatSummaryLineRule)+1:] {
		t.Fatal("yalnız özet satırı (ve satır sonu) çıkmalı")
	}
	if !strings.Contains(got, "kısaltmak için bilgi atma):\n- Adım adım") {
		t.Fatal("cevap biçimi listesi bozulmamalı")
	}
	if st := SystemPromptChatStyle(); ChatPromptTraceNarrative(st) != st {
		t.Fatal("kuralsız istem aynen dönmeli")
	}
}

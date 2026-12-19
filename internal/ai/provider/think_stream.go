package provider

import "strings"

// think_stream.go — v0.10.1273 (CoSRE adım 4): akan metinden düşünce
// bloklarını PARÇA SINIRINDAN BAĞIMSIZ soyan küçük durum makinesi.
//
// Buffered yolun kuralı StripThinking'dir: SON `</think>` öncesindeki her
// şey düşer. Akışta bunun karşılığı iki parçalı:
//
//   - `<think>…</think>` içi HİÇ yayınlanmaz; etiketin yarısı bir parçada,
//     yarısı ötekinde gelebilir (`<thi` + `nk>`), bu yüzden etiket öneki
//     olabilecek kuyruk karar verilene dek TUTULUR.
//   - bir `</think>` tüketildiğinde ondan ÖNCE yayınlanmış görünür metin
//     varsa buffered yol onu da gizlerdi → reset=true (çağıran önceki
//     parçaları geri alır). Ortadaki tek düşünce bloğu da bu yüzden
//     güvenli: blok kapanınca öncesi geri alınır.
//
// Gemma kanal biçimi (`<|channel>thought … <channel|>`) ve `<thinking>…
// </thinking>` (QA 2026-12-19) da gizlenir.
//
// Kapanmamış blok (akış `<think>…` ortasında bitti): içi gizli kalır.
//
// v0.10.1285 — buffered yol AYNI makineyi kullanır (thinkVisible →
// StripThinking): eskiden buffered metin Gemma bloğunu ve kapanmamış
// bloğu ham bırakıyordu; akış gizlerken `answer` uzlaştırması düşünceyi
// geri getiriyordu. Etiket tablosu (thinkTagPairs) iki yolun TEK
// kaynağı; parite think_parity_test.go'da her bölme noktasında çivili.

type thinkTagPair struct {
	open, close string
	// resetOnClose — kapanış, buffered StripThinking'in "son </think>
	// sonrası" kuralını tetikler (öncesi geri alınır).
	resetOnClose bool
	// noSalvage — blok yalnız ÇALIŞMA NOTUDUR: metin yalnız bu bloktan
	// oluşuyorsa ThinkingContent onu cevap diye kurtarmaz → boş cevap
	// (çağıranın mevcut boş-cevap yolu: EmptyAnswerError / döngünün boş tur
	// işlemi). QA 2026-12-19: Qwen sınıfı model `<thinking>I have all the
	// data… Let me now create the response…</thinking>` yazıyor; bu İngilizce
	// plan notu kurtarılırsa nihai cevap kılığına girer.
	noSalvage bool
	// leadingOnly — QA 2026-12-19 (inceleme): etiket yalnız içeriğin / akışın
	// BAŞINDA (öncesinde yalnız boşluk, henüz görünür metin yok) açılırsa
	// düşüncedir. Düzyazıda, satır içi kodda (`<thinking>`) ya da çitli kod
	// bloğunda geçen anma düz metin kalır: aksi hâlde kapanmamış "blok"
	// cevabın geri kalanını gizler, iki anma arası silinirdi.
	leadingOnly bool
}

var thinkTagPairs = []thinkTagPair{
	{open: thinkOpen, close: thinkClose, resetOnClose: true},
	{open: "<|channel>thought", close: "<channel|>"},
	// QA 2026-12-19 (tune koşusu, q05) — `<thinking>…</thinking>` nihai
	// cevaba sızıyordu (tablo yalnız <think> ve Gemma kanalını tanıyordu).
	// Kapanışı öncesini geri ALMAZ (</think>'in "son kapanış sonrası" kuralı
	// yalnız <think> içindir): yalnız bloğun içi düşer.
	{open: "<thinking>", close: "</thinking>", noSalvage: true, leadingOnly: true},
}

// thinkStripper — sıfır değeri kullanıma hazır.
type thinkStripper struct {
	buf string // henüz karar verilmemiş kuyruk (etiket öneki olabilir)
	in  int    // 0 = dışarıda; aksi hâlde thinkTagPairs indeksi+1
	// seen — boşluk dışı görünür metin yayınlandı (leadingOnly etiketler artık
	// açılmaz). Bir reset (</think>) öncesini geri aldığı için sıfırlar.
	seen bool
}

// Feed bir içerik parçasını tüketir. out: şimdi yayınlanabilecek görünür
// metin; reset: out'tan ÖNCE yayınlanmış her şey geri alınmalı.
func (t *thinkStripper) Feed(s string) (out string, reset bool) {
	t.buf += s
	var vis strings.Builder
	for {
		if t.in > 0 {
			p := thinkTagPairs[t.in-1]
			if i := strings.Index(t.buf, p.close); i >= 0 {
				t.buf = t.buf[i+len(p.close):]
				t.in = 0
				if p.resetOnClose {
					reset = true
					vis.Reset()
					t.seen = false
				}
				continue
			}
			// kapanış öneki olabilecek kuyruğu tut, gerisi düşünce — at
			t.buf = t.buf[len(t.buf)-heldPrefixLen(t.buf, []string{p.close}):]
			break
		}
		// dışarıda: en erken açılış (ya da başıboş </think>) etiketini bul
		at, which, stray := -1, 0, false
		for k, p := range thinkTagPairs {
			i := strings.Index(t.buf, p.open)
			if i >= 0 && p.leadingOnly && (t.seen || strings.TrimSpace(vis.String()+t.buf[:i]) != "") {
				continue // başta değil: düz metin
			}
			if i >= 0 && (at < 0 || i < at) {
				at, which, stray = i, k+1, false
			}
		}
		if i := strings.Index(t.buf, thinkClose); i >= 0 && (at < 0 || i < at) {
			at, stray = i, true
		}
		if at < 0 {
			keep := heldPrefixLen(t.buf, thinkWatchTags())
			vis.WriteString(t.buf[:len(t.buf)-keep])
			t.buf = t.buf[len(t.buf)-keep:]
			break
		}
		if stray {
			// Açılışsız </think>: buffered StripThinking yine de öncesini atar.
			t.buf = t.buf[at+len(thinkClose):]
			reset = true
			vis.Reset()
			t.seen = false
			continue
		}
		vis.WriteString(t.buf[:at])
		t.buf = t.buf[at+len(thinkTagPairs[which-1].open):]
		t.in = which
	}
	out = vis.String()
	if strings.TrimSpace(out) != "" {
		t.seen = true
	}
	return out, reset
}

// Flush akışın sonunda tutulan kuyruğu boşaltır. Blok içindeysek (kapanmamış
// düşünce) hiçbir şey dönmez.
func (t *thinkStripper) Flush() string {
	if t.in > 0 {
		t.buf = ""
		return ""
	}
	out := t.buf
	t.buf = ""
	return out
}

// thinkVisible — tam metnin (tek parça) görünür kısmı: buffered yolun
// düşünce kuralı. Tek Feed içinde reset görünür tamponu zaten temizler.
func thinkVisible(s string) string {
	var t thinkStripper
	out, _ := t.Feed(s)
	return out + t.Flush()
}

// hasThinkTag — metin bir düşünce etiketi (açılış ya da </think>) taşıyor mu.
func hasThinkTag(s string) bool {
	for _, tag := range thinkWatchTags() {
		if strings.Contains(s, tag) {
			return true
		}
	}
	return false
}

func thinkWatchTags() []string {
	tags := make([]string, 0, len(thinkTagPairs)+1)
	for _, p := range thinkTagPairs {
		tags = append(tags, p.open)
	}
	return append(tags, thinkClose)
}

// heldPrefixLen — s'nin sonunda, verilen etiketlerden birinin ÖZ öneki olan
// en uzun kuyruğun uzunluğu (tam etiket değil; o zaten bulunurdu).
func heldPrefixLen(s string, tags []string) int {
	best := 0
	for _, tag := range tags {
		for n := len(tag) - 1; n > best; n-- {
			if n <= len(s) && strings.HasSuffix(s, tag[:n]) {
				best = n
				break
			}
		}
	}
	return best
}

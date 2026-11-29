package styledialogs

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// TestLoopFirstSet — v0.10.2497 (docs/cosre/loop-first-spec.md Bölüm 2):
// döngü-önce isteminin dört sabit örneği. Dosya sırası ve bayt toplamı
// pinlidir (v0.10.2501 iş arkadaşı üslubu: 207 + 229 + 232 + 379 = 1.047 B;
// spec'in ilk hesabı 926 B'tı); hitap "sen"; CoSRE
// satırındaki her rakam olgu notunda geçer; üslup seti (All / ByID / Select)
// onları görmez.
func TestLoopFirstSet(t *testing.T) {
	ds := LoopFirst()
	var ids []string
	total := 0
	numRe := regexp.MustCompile(`\d+(?:[.,:]\d+)*`)
	for _, d := range ds {
		ids = append(ids, d.ID)
		total += len(d.Text)
		if len(d.Text) == 0 || len(d.Text) > MaxDialogBytes {
			t.Errorf("%s: %d B (tavan %d)", d.ID, len(d.Text), MaxDialogBytes)
		}
		if d.Address != AddressSen || len(d.Classes) == 0 || d.Shows == "" || d.Facts == "" {
			t.Errorf("%s: hitap %q, sınıf %v, gösterir / olgular dolu olmalı", d.ID, d.Address, d.Classes)
		}
		who, _ := turns(d.Text)
		if len(who) < 2 || who[0] != "K" || who[len(who)-1] != "C" {
			t.Errorf("%s: K ile başlamalı, C ile bitmeli: %v", d.ID, who)
		}
		for _, c := range cosreTurns(d) {
			for _, n := range numRe.FindAllString(c, -1) {
				if !strings.Contains(d.Facts, n) {
					t.Errorf("%s: %q olgularda yok", d.ID, n)
				}
			}
		}
		if _, ok := ByID(d.ID); ok {
			t.Errorf("%s üslup setinde görünmemeli (ByID)", d.ID)
		}
	}
	if !reflect.DeepEqual(ids, []string{"lf-takip", "lf-belirsiz", "lf-sonuc-yok", "lf-konu-degisimi"}) {
		t.Fatalf("dosya sırası: %v", ids)
	}
	if total != 1047 {
		t.Errorf("dört örnek %d B; pin 1.047 B", total)
	}
	// v0.10.2501 — üslup: rapor başlığı, "Özet", özür, övgü ve emoji yok;
	// CoSRE satırı kısa cümlelerle konuşur (cümle başına en çok 160 B).
	for _, d := range ds {
		for _, c := range cosreTurns(d) {
			low := foldTR(c)
			for _, banned := range []string{"özet", "üzgünüm", "maalesef", "özür", "harika", "güzel soru", "tabii ki", "elbette", "#", "**"} {
				if strings.Contains(low, banned) {
					t.Errorf("%s: CoSRE satırında %q olmamalı: %q", d.ID, banned, c)
				}
			}
			for _, r := range c {
				if r >= 0x1F000 || (r >= 0x2600 && r <= 0x27BF) {
					t.Errorf("%s: emoji olmamalı: %q", d.ID, c)
				}
			}
			for _, sent := range regexp.MustCompile(`[.?!]\s+`).Split(c, -1) {
				if len(sent) > 160 {
					t.Errorf("%s: cümle %d B (kısa cümle bekleniyor): %q", d.ID, len(sent), sent)
				}
			}
		}
	}
	for _, d := range All() {
		if strings.HasPrefix(d.ID, LoopFirstPrefix) {
			t.Errorf("üslup seti döngü-önce örneği taşıyor: %s", d.ID)
		}
	}
	if !reflect.DeepEqual(LoopFirstTexts(), []string{ds[0].Text, ds[1].Text, ds[2].Text, ds[3].Text}) {
		t.Error("LoopFirstTexts dosya sırasıyla metinleri vermeli")
	}
}

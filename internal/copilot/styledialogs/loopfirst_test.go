package styledialogs

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// TestLoopFirstSet — v0.10.2497 (docs/cosre/loop-first-spec.md Bölüm 2):
// döngü-önce isteminin dört sabit örneği. Dosya sırası ve bayt toplamı
// spec'in hesabıdır (178 + 207 + 199 + 342 = 926 B); hitap eki yok; CoSRE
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
		if d.Address != AddressNeutral || len(d.Classes) == 0 || d.Shows == "" || d.Facts == "" {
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
	if total != 926 {
		t.Errorf("dört örnek %d B; spec'in hesabı 926 B", total)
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

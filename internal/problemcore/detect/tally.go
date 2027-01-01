package detect

// tally.go — arıza boyunca başarısız istek (§2.5a). Ekrandaki sayı 5 dakikalık
// pencerenin değil bütün arızanındır: ilk ihlalden son ihlale kadar ölçülen
// dakikaların toplamı. Ölçülemeyen dakika tahmin edilmez, toplama girmez.

const settleMin = 5 // bu kadar eski dakika artık değişmez (geri tamamlama 2 dakika)

// Tally — sıfır değeri kullanıma hazır; her dakika Add ile sürülür.
type Tally struct {
	old  float64
	upTo int64 // dakika sonu; buraya kadar old'da
}

// Add — samples son dakikası end'de biten halkadır; start arızanın başı, clean
// sondaki temiz dakika (hepsi dakika sayısı). worst: en kötü dakikada başarısız.
func (t *Tally) Add(samples []Sample, start, end int64, clean int) (total, worst float64) {
	if t.upTo == 0 {
		t.upTo = start
	}
	settled, last := end-settleMin, end-int64(clean)
	total = t.old
	for i, s := range samples {
		at := end - int64(len(samples)-1-i) // dakikanın sonu
		if at <= start || at > last || !s.OK {
			continue
		}
		worst = max(worst, s.Failed)
		if at <= t.upTo {
			continue
		}
		total += s.Failed
		if at <= settled {
			t.old += s.Failed
		}
	}
	t.upTo = max(t.upTo, min(settled, last))
	return total, worst
}

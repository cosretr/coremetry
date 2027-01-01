package problemdetect

// explain.go — "yeni motor neden açmadı": son tikin servis kararlarından düz
// cümle. Yalnız bellekteki ölçüm kullanılır, sorgu atılmaz.

import (
	"fmt"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
)

// note — bir serinin son tikteki kararı.
type note struct {
	v        detect.Verdict
	load     float64 // istek/dk; lag'de 0
	failed   float64 // son 5 dakikada
	learning bool    // olağan henüz öğreniliyor
	weak     bool    // olağan bilinmiyor, mutlak kural geçerli
	lag      bool
}

func (d *Detector) note(k epKey, x *reading, load float64) {
	n := note{load: load, learning: x == nil}
	if x != nil {
		n.v, n.failed, n.learning, n.weak = x.v, x.pool.Failed, x.learning, x.absolute
	}
	n.lag = k.measure == pc.MLag
	d.notes[k] = n
}

// Explain — servisin ölçüsü (pc.MErr, pc.MMedian, pc.MP90, pc.MLag) bu dakika
// neden olay değil. false: söylenecek bir şey yok.
func (d *Detector) Explain(svc, measure string) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.notes) == 0 {
		return "", false
	}
	if measure == pc.MLag {
		best, found := note{}, false
		for k, n := range d.notes {
			if k.svc == svc && n.lag && (!found || n.v.Observed > best.v.Observed) {
				best, found = n, true
			}
		}
		if !found {
			return "bu servisin Kafka birikmesi ölçülemiyor", true
		}
		return best.why(measure)
	}
	n, ok := d.notes[svcKey(svc, measure)]
	if !ok {
		if _, known := d.notes[svcKey(svc, pc.MErr)]; known {
			return "servisin yanıt süresi ölçülemiyor", true
		}
		return "servisten ölçüm gelmiyor", true
	}
	return n.why(measure)
}

var whyNames = map[string]string{pc.MErr: "hata oranı", pc.MMedian: "yanıt süresi", pc.MP90: "en yavaş %10'un süresi", pc.MLag: "birikme"}

func (n note) why(measure string) (string, bool) {
	val := func(v float64) string {
		switch measure {
		case pc.MErr:
			return "%" + pc.Num(100*v)
		case pc.MLag:
			return pc.Num(v) + " kayıt"
		}
		return pc.Num(v) + " ms"
	}
	v := n.v
	switch {
	case v.Fire || v.Sure:
		return "", false // olay açıldı; nedeni motorun kendisi söyler
	case !n.lag && n.load < lowLoad:
		return fmt.Sprintf("dakikada %s istek var, karar için en az %d gerekir", pc.Num(n.load), lowLoad), true
	case n.learning && !n.weak:
		return "servisin olağan değeri henüz öğreniliyor", true
	case n.weak:
		return fmt.Sprintf("servisin olağan değeri bilinmiyor; bu durumda en az %%20 hata ve 30 başarısız istek aranır (şimdi %s, %s istek)",
			val(v.Observed), pc.Num(n.failed)), true
	case measure == pc.MLag && v.Observed >= v.Threshold:
		return fmt.Sprintf("birikme %s; 10 dakika kesintisiz sürmedi ya da eriyor", val(v.Observed)), true
	case v.Observed < v.Threshold:
		return fmt.Sprintf("%s %s, açma sınırı %s", whyNames[measure], val(v.Observed), val(v.Threshold)), true
	case measure == pc.MErr && n.failed < 5:
		return fmt.Sprintf("son 5 dakikada %s başarısız istek var, en az 5 gerekir", pc.Num(n.failed)), true
	case v.Violations >= 3 && measure == pc.MErr:
		return fmt.Sprintf("son 5 dakikadaki %s başarısız istek servisin olağan oynaklığı içinde", pc.Num(n.failed)), true
	case v.Violations > 0:
		return fmt.Sprintf("sınır son 5 dakikanın %d'inde aşıldı, en az 3 gerekir", v.Violations), true
	}
	return "", false
}

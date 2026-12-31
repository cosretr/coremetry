package problemcore

import "fmt"

// Öncelik eşikleri (§2.5).
const (
	p1Failed      = 300.0
	p1FailedRate  = 0.05
	p1LowFailed   = 30.0
	p1LowRate     = 0.50
	p1SlowRel     = 3.0
	p1SlowAbsMs   = 1000.0
	p1SlowLoad    = 300.0
	p1Services    = 5
	p1ServicesReq = 300.0
)

// prioRank — büyük değer daha ağır; bilinmeyen 0.
func prioRank(p string) int {
	switch p {
	case "P1":
		return 3
	case "P2":
		return 2
	case "P3":
		return 1
	}
	return 0
}

// requests — olayın son 5 dakikadaki istek etkisi.
func requests(e *Event) float64 {
	if e.Affected > 0 {
		return e.Affected
	}
	if e.Class == ClsError {
		return e.Failed
	}
	return 5 * e.Load
}

// Priority — etkiye göre tek değer. evs: yalnız açık ve GÜÇLÜ bağlı üyeler;
// adım işlevi zayıf bağlı üyeyi ayrıca, tek başına sorar.
func Priority(_ *Problem, evs []*Event) (prio, reason string) {
	prio, reason = basePriority(evs)
	if prio == "" || prio == "P1" {
		return prio, reason
	}
	for _, e := range evs {
		if isLoadDrop(e) {
			up := map[string]string{"P2": "P1", "P3": "P2"}[prio]
			return up, reason + "; istek gelmiyor, bir kademe artırıldı"
		}
	}
	return prio, reason
}

func basePriority(evs []*Event) (prio, reason string) {
	type hit struct{ own, dep float64 }
	svc := map[string]*hit{}
	mild, light := false, false
	for _, e := range evs {
		if e.Class == ClsUnavail {
			return "P1", "erişilemezlik"
		}
		if e.Measure == MNameErr && opens(e) {
			return "P1", "bir bağımlılığın adı çözülemiyor"
		}
		dep := isDep(e)
		if e.Class == ClsError && !dep && e.Kind != "db" && e.Kind != "ext" {
			if e.Failed >= p1Failed && e.Observed >= p1FailedRate {
				return "P1", fmt.Sprintf("5 dakikada %.0f başarısız istek", e.Failed)
			}
			if e.Failed >= p1LowFailed && e.Observed >= p1LowRate {
				return "P1", "isteklerin en az yarısı başarısız"
			}
		}
		if e.Measure == MMedian && e.Observed >= p1SlowRel*e.Base && e.Observed >= e.Base+p1SlowAbsMs && requests(e) >= p1SlowLoad {
			return "P1", "medyan yanıt süresi en az 3 katına çıktı"
		}
		if isSymptom(e) && (e.Kind == "service" || e.Kind == "endpoint") {
			key := e.Service
			if key == "" {
				key = e.Entity
			}
			h := svc[key]
			if h == nil {
				h = &hit{}
				svc[key] = h
			}
			if dep {
				h.dep = max(h.dep, requests(e))
			} else {
				h.own = max(h.own, requests(e))
			}
		}
		if opens(e) {
			if e.Class == ClsResource {
				light = true
			} else {
				mild = true
			}
		}
	}
	total := 0.0
	for _, h := range svc {
		if h.own > 0 {
			total += h.own
		} else {
			total += h.dep
		}
	}
	switch {
	case len(svc) >= p1Services && total >= p1ServicesReq:
		return "P1", fmt.Sprintf("%d servis etkileniyor", len(svc))
	case mild || len(svc) > 0:
		return "P2", "hata, yavaşlama ya da birikme"
	case light:
		return "P3", "servis belirtisi yok"
	}
	return "", ""
}

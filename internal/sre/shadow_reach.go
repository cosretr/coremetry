package sre

// shadow_reach.go — v0.10.2493 (sre-investigation-audit R4, GÖLGE KAYDI):
// "hata yok" (gerçek negatif) ile "kaynak boş" ayrımı.
//
// Bugün boş okuma her durumda erişim beyanında no_data olur; kör nokta
// listesi, kanıt kapısının blind_source eksiği ve bildirimin kör noktaları
// bundan türer ve DEĞİŞMEZ. Gölge, yalnız no_data satırlarına bir not ekler
// (shadow.reach[adım]):
//
//	empty_source  — kaynağın bu servis / pencere için hiç verisi yok
//	true_negative — kaynak bu servis / pencere için veri taşıyor, aranan şey yok
//	unknown       — kayıttaki yapıdan karar verilemiyor
//
// Karar YAPISALDIR ve okuyucuların zaten döndürdüğü şeyden (ek okuma YOK):
//   - sweep no_data (taramanın hiçbir bölümünde veri yok) → servisin bu
//     pencerede telemetrisi yok: sweep dahil HER no_data satırı empty_source.
//   - pivot no_data → empty_source (aday trace yok ya da trace'in hiçbir
//     halkasında veri yok: saklama / toplama boşluğu).
//   - log_spike no_data → okuyucu iki durumu aynı Empty bayrağıyla döndürür;
//     ayıran yapı histogram halkasının künyesindeki seri sayısı: 0 seri →
//     empty_source (pencerede log yok), >0 → true_negative (log var, artış
//     yok), künye yok → unknown.
//   - errors no_data → tarama aynı pencerede operasyon saydıysa (sweep
//     checked / partial, scanned.operations > 0: servisin span telemetrisi
//     var) → true_negative (hatalı operasyon / istisna grubu yok);
//     aksi unknown.
//   - diğerleri (deps, events, node, baseline, anomalies, …) → unknown.

import "encoding/json"

// Gölge erişim notları.
const (
	ShadowTrueNegative = "true_negative"
	ShadowEmptySource  = "empty_source"
	ShadowUnknown      = "unknown"
)

// sweepSawOperations — SAF: tarama okundu ve pencerede ≥1 operasyon saydı.
func sweepSawOperations(inv *Investigation) bool {
	if st := reachOf(inv.Reach, stepSweep); st != ReachChecked && st != ReachPartial {
		return false
	}
	s := inv.step(stepSweep)
	if s == nil || len(s.Payload) == 0 {
		return false
	}
	var p sweepPayload
	if json.Unmarshal(s.Payload, &p) != nil {
		return false
	}
	return p.Scanned.Operations > 0
}

// logSeriesOf — SAF: log artışı adımının histogram halkasının seri sayısı
// (künye yoksa ok=false).
func logSeriesOf(inv *Investigation) (int, bool) {
	s := inv.step(stepLogSpike)
	if s == nil {
		return 0, false
	}
	for _, e := range s.Evidence {
		if e.Hop == "histogram" && e.Series != nil {
			return *e.Series, true
		}
	}
	return 0, false
}

// emptyKindOf — SAF: tek no_data satırının notu.
func emptyKindOf(inv *Investigation, source string, sweepEmpty bool) string {
	switch {
	case sweepEmpty:
		return ShadowEmptySource
	case source == stepPivot:
		return ShadowEmptySource
	case source == stepLogSpike:
		n, ok := logSeriesOf(inv)
		switch {
		case !ok:
			return ShadowUnknown
		case n == 0:
			return ShadowEmptySource
		}
		return ShadowTrueNegative
	case source == stepErrors && sweepSawOperations(inv):
		return ShadowTrueNegative
	}
	return ShadowUnknown
}

// shadowReachOf — SAF: no_data erişim satırları → not. Yoksa nil.
func shadowReachOf(inv *Investigation) map[string]string {
	sweepEmpty := reachOf(inv.Reach, stepSweep) == ReachNoData
	var out map[string]string
	for _, r := range inv.Reach {
		if r.Status != ReachNoData {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[r.Source] = emptyKindOf(inv, r.Source, sweepEmpty)
	}
	return out
}

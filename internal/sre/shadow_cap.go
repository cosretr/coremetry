package sre

// shadow_cap.go — v0.10.2493 (sre-investigation-audit R4b, GÖLGE KAYDI):
// güven tavanı kuralı. Üç bant sözlüğü aynı (S1 a); gerçek Band DEĞİŞMEZ —
// yalnız "bant ne OLURDU" kayda yazılır (shadow.cappedBand).
//
// Kural (saf capBand; girdi: en olası hipotezin bandı, errors adımının
// erişim durumu, gölge mesaj sınıfı):
//   - errors adımı okunmadıysa (checked / partial dışı: not_run, error,
//     timed_out, no_data; ve not_configured) → tavan orta;
//     capReason = "error_detail_<durum>".
//   - okunduysa ve sınıf business_rule → tavan yok, note =
//     metric_inflated_by_business_rule (hata oranı beklenen retlerle
//     açıklanıyor).
//   - aksi → tavan yok.
// Hipotez yoksa alanlar yok. Ekip kararı (HumanState) ve oylar girdi değil.

// NoteMetricInflatedByBusinessRule — gölge notu.
const NoteMetricInflatedByBusinessRule = "metric_inflated_by_business_rule"

// bandLevel — bant sırası (düşük < orta < yüksek).
var bandLevel = map[string]int{BandLow: 0, BandMedium: 1, BandHigh: 2}

// BandCapResult — capBand çıktısı.
type BandCapResult struct {
	Cap    string // tavan bandı (yoksa boş)
	Capped string // tavan uygulansaydı bant
	Reason string
	Note   string
}

// capBand — SAF.
func capBand(topBand, errorsStatus, class string) BandCapResult {
	if topBand == "" {
		return BandCapResult{}
	}
	out := BandCapResult{Capped: topBand}
	if errorsStatus != ReachChecked && errorsStatus != ReachPartial {
		out.Cap, out.Reason = BandMedium, "error_detail_"+errorsStatus
		if bandLevel[topBand] > bandLevel[BandMedium] {
			out.Capped = BandMedium
		}
		return out
	}
	if class == ClassBusinessRule {
		out.Note = NoteMetricInflatedByBusinessRule
	}
	return out
}

package api

// inbox_view_priority.go — Problemler listesinin satır önceliği.
//
// Operatör (2027-01-01): "aynı Problem listede P3, detayda P2 çıkıyor" →
// KAYNAĞIN önceliği geçerlidir. Problem, incident, exception ve HTTP hatası
// satırı kendi merdiveninin önceliğini taşır; liste, detay, servis noktası,
// menü rozeti ve CoSRE düğmesi aynı değeri okur. Tek kural kaldı: Problem
// olmayan anomali OLAY satırı P3'tür (P1/P2'ye ancak Problem'e terfi ederek
// çıkar). Eski "exception dışı her şey P3 + istisna listesi" kuralı (v0.9.487,
// v0.10.1072) ekrandan kalktı; yalnız BİLDİRİM önceliğinde yaşar
// (chstore.NotifyViewPriority, DECISIONS 2027-01-01).

import "github.com/cilcenk/coremetry/internal/chstore"

// applyInboxViewPriority — SAF: anomali olay satırlarını P3'e indirir, öteki
// türlere dokunmaz. Zaten P3 olan satırın gerekçesi korunur.
func applyInboxViewPriority(items []InboxItem) {
	for i := range items {
		it := &items[i]
		if it.Kind != "anomaly" || it.Priority == "P3" {
			continue
		}
		orig := it.Priority
		it.Priority = "P3"
		it.PriorityReason = "anomali olayı Problem değil: listede P3 (olayın önceliği " + orig + ")"
		it.PriorityReasonMsg = chstore.NewStdMsg("prio.forceP3", "orig", orig)
	}
}

// linkedReasonMsg — v0.10.2300 (S3): "bağlı problem: <iç gerekçe>" anahtarı. İç
// gerekçenin anahtarı yoksa nil: EN arayüz bütün cümleyi sunucu metniyle
// çizer (yarım çeviri yok).
func linkedReasonMsg(inner *chstore.StdMsg) *chstore.StdMsg {
	if inner == nil {
		return nil
	}
	return chstore.NewStdMsg("prio.linked", "rM", inner)
}

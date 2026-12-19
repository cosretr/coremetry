package healthverdict

// ErrorRising — SAF (2026-12-19, CoSRE hata oranı grafiği): hata kolunun
// "artıyor" okuması — cari oran ≥ baseline + ErrWarnPt (errorArm'ın uyarı
// eşiği). Hükmü DEĞİŞTİRMEZ; yalnız cevaba hata oranı grafiği eklenip
// eklenmeyeceğini söyler. İki pencerede de hacim tabanı (> VolumeFloor span;
// satır hükmünün tabanı) olmalı: az örnekte oran gürültüdür, baseline yoksa
// "artış" iddia edilmez (veri yok → grafik yok). Düşen ya da düz oran false.
func ErrorRising(cur, base RED) bool {
	return cur.Spans > VolumeFloor && base.Spans > VolumeFloor && cur.ErrorRate-base.ErrorRate >= ErrWarnPt
}

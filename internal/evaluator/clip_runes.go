package evaluator

// clipRunes — SAF: metni en çok n HARFE kısaltır. Eskiden uzunluk baytla
// ölçülüp harfle kesiliyordu: 160 bayttan uzun, 160 harften kısa Türkçe
// metinde dizi sınırı aşılıp tik düşüyordu.
func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

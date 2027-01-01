package chstore

import "log"

// noteSection — bir yanıtın OKUNAMAYAN bölümünü listeye yazar; hata yoksa
// dokunmaz. true = okunamadı. Ham hata yalnız loga gider: cevapta bölümün adı
// yeter, ekran "0" ya da "yok" yerine "okunamadı" der.
func noteSection(dst *[]string, scope, section string, err error) bool {
	if err == nil {
		return false
	}
	log.Printf("[%s] %s okunamadı: %v", scope, section, err)
	*dst = append(*dst, section)
	return true
}

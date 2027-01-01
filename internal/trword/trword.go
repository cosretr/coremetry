// Package trword — Türkçe harf kullanmadan yazılmış soruyu ("neden yavas",
// "dune gore nasil") Türkçe yazımına getirir.
//
// Sohbetin sözcük listeleri Türkçe harflerle yazılı ("yavaş", "nasıl", "dün");
// kullanıcılar ise çoğu kez aksansız yazıyor. Listeleri ikilemek ya da iki
// tarafı birden katlamak yerine ("aç" → "ac", "account" ile çakışırdı) soru tek
// yerde, kapalı bir kök sözlüğüyle düzeltilir. Sözlükte yalnız İngilizce /
// teknik bir sözcüğün başı olmayan kökler vardır.
//
// Yalnız düz sözcüğe dokunur: '-', '_', '.', '/', ':' , '=' ya da rakamla
// bitişik belirteç (servis, konu, kod, yol adı) aynen kalır.
package trword

import (
	"sort"
	"strings"
	"unicode"
)

// exact — yalnız sözcüğün tamamı eşleşirse.
var exact = map[string]string{
	"dun": "dün", "dunku": "dünkü", "dunle": "dünle", "dunden": "dünden", "dune": "düne", "dunun": "dünün",
	"gore": "göre", "gun": "gün", "gunde": "günde", "gundur": "gündür", "gunluk": "günlük", "gunler": "günler", "gunku": "günkü",
	"cok": "çok", "kac": "kaç", "kaci": "kaçı", "kacinci": "kaçıncı", "kactir": "kaçtır", "hic": "hiç", "sik": "sık",
	"dis": "dış", "disari": "dışarı", "disaridan": "dışarıdan", "distaki": "dıştaki",
	"tum": "tüm", "once": "önce", "icin": "için", "sali": "salı", "kasim": "kasım", "suresi": "süresi", "sureleri": "süreleri",
	"surmus": "sürmüş", "suruyor": "sürüyor", "donen": "dönen", "donuyor": "dönüyor", "ogle": "öğle", "ogleden": "öğleden",
	"takim": "takım", "takimi": "takımı", "takimin": "takımın", "takimim": "takımım", "takimimin": "takımımın", "takimlar": "takımlar", "takiminin": "takımının",
}

// stems — sözcük bu kökle başlıyorsa kök değişir, ek aynen kalır.
var stems = map[string]string{
	"yavas": "yavaş", "nasil": "nasıl", "bugun": "bugün", "saglik": "sağlık", "saglam": "sağlam",
	"tesekkur": "teşekkür", "sagol": "sağol", "gunaydin": "günaydın", "aksam": "akşam",
	"calis": "çalış", "cagir": "çağır", "cagri": "çağrı", "bagli": "bağlı", "baglan": "bağlan", "bagimli": "bağımlı",
	"karsilastir": "karşılaştır", "kiyas": "kıyas", "ozet": "özet", "acikla": "açıkla", "acik": "açık",
	"dusuk": "düşük", "dusus": "düşüş", "dustu": "düştü", "yuksek": "yüksek", "yuksel": "yüksel", "artis": "artış",
	"uyari": "uyarı", "esik": "eşik", "esig": "eşiğ", "surum": "sürüm", "degisik": "değişik", "degisti": "değişti", "degil": "değil",
	"basarisiz": "başarısız", "basarili": "başarılı", "basladi": "başladı", "baslamis": "başlamış", "baslay": "başlay",
	"coktu": "çöktü", "cokuyor": "çöküyor", "goster": "göster", "gorunuyor": "görünüyor", "goruluyor": "görülüyor", "gorebil": "görebil",
	"goruyor": "görüyor", "gorulm": "görülm", "gorurum": "görürüm", "ornek": "örnek", "onceki": "önceki", "oneri": "öneri",
	"gecen": "geçen", "gecmis": "geçmiş", "carsamba": "çarşamba", "persembe": "perşembe", "subat": "şubat", "simdi": "şimdi",
	"nicin": "niçin", "ulasi": "ulaşı", "baska": "başka", "dogru": "doğru", "yanlis": "yanlış",
	"icinde": "içinde", "iceren": "içeren", "cozer": "çözer", "cozul": "çözül", "cozum": "çözüm", "cozeb": "çözeb",
	"hatali": "hatalı", "hatasi": "hatası", "hatalari": "hataları", "olustu": "oluştu", "tuketi": "tüketi", "uretici": "üretici",
	"musteri": "müşteri", "kullanici": "kullanıcı", "ayni": "aynı", "butun": "bütün", "buyuk": "büyük", "kucuk": "küçük",
	"dagilim": "dağılım", "yogun": "yoğun", "kotu": "kötü", "veritabani": "veritabanı", "ariza": "arıza", "yuzde": "yüzde",
	"yapilir": "yapılır", "ayarlanir": "ayarlanır", "aliyor": "alıyor", "aliniyor": "alınıyor", "yasaniyor": "yaşanıyor",
	"cikiyor": "çıkıyor", "zamandir": "zamandır", "sikinti": "sıkıntı", "sicrama": "sıçrama", "aralig": "aralığ",
	"suren": "süren", "surer": "sürer", "gunun": "günün",
}

// order — uzun kök önce: "gecmis" "gecm…" ile yarışmaz, sonuç sıraya bağlı olmaz.
var order = func() []string {
	out := make([]string, 0, len(stems))
	for k := range stems {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) > len(out[j])
		}
		return out[i] < out[j]
	})
	return out
}()

// Restore — SAF: küçük harfli metinde aksansız Türkçe sözcükleri düzeltir.
func Restore(s string) string {
	var b strings.Builder
	changed := false
	rs := []rune(s)
	for i := 0; i < len(rs); {
		if unicode.IsSpace(rs[i]) {
			b.WriteRune(rs[i])
			i++
			continue
		}
		j := i
		for j < len(rs) && !unicode.IsSpace(rs[j]) {
			j++
		}
		chunk := string(rs[i:j])
		if w := restoreChunk(chunk); w != chunk {
			changed = true
			b.WriteString(w)
		} else {
			b.WriteString(chunk)
		}
		i = j
	}
	if !changed {
		return s
	}
	return b.String()
}

// restoreChunk — SAF: boşluksuz parça; kenar noktalaması ve kesme eki dışında
// yalnız küçük ASCII harften oluşuyorsa sözlüğe bakılır.
func restoreChunk(c string) string {
	start := strings.IndexFunc(c, func(r rune) bool { return !strings.ContainsRune(`"'“”‘’(«[*`, r) })
	if start < 0 {
		return c
	}
	end := start
	for end < len(c) && c[end] >= 'a' && c[end] <= 'z' {
		end++
	}
	if end == start {
		return c
	}
	// Sözcüğün ardı: boş, noktalama ya da kesme eki. Başka her şey ("-", "_",
	// rakam, "/", ".ad") ad parçasıdır.
	tail := c[end:]
	if tail != "" && !strings.HasPrefix(tail, "'") && !strings.HasPrefix(tail, "’") && strings.Trim(tail, `.,;:!?)"'”’»]*…`) != "" {
		return c
	}
	if w := word(c[start:end]); w != c[start:end] {
		return c[:start] + w + tail
	}
	return c
}

func word(w string) string {
	if t, ok := exact[w]; ok {
		return t
	}
	for _, k := range order {
		if strings.HasPrefix(w, k) {
			return stems[k] + w[len(k):]
		}
	}
	return w
}

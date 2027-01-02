package mcptools

// service_threshold.go — "hata oranı %5 üstü servisler", "en az 200 hata veren
// servisler", "p99'u 2 saniyeyi geçen servisler". Model hata SAYISINA göre ilk
// 10 servisi okuyup eşiği oradan uyguluyordu: 9 servisin 3'ünü söyledi. Eşiği
// sunucu bütün servisler üzerinde uygular.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/trword"
)

// ServiceThreshold — sorudaki eşik. Key: error_rate (yüzde) | error_count | p99_ms.
type ServiceThreshold struct {
	Key string
	Min float64
}

const thresholdLowCalls = 100 // bundan az çağrıda oran tek başına anlamlı değildir

var (
	thrPluralRe = regexp.MustCompile(`(?:^|[^\pL])(?:servis(?:ler|leri|lerin)?|services?)(?:[^\pL]|$)`)
	thrListRe   = regexp.MustCompile(`servisler|services|hangi\s+servis|kaç\s+servis|which\s+service`)
	thrOverRe   = regexp.MustCompile(`üst(?:ü|ünde|ündeki|üne)|üzeri|geç(?:en|iyor|ti|miş)|aş(?:an|ıyor|tı|mış)|fazla|büyük|yüksek|en\s+az|over|above|more\s+than|at\s+least`)
	thrUnderRe  = regexp.MustCompile(`alt(?:ı|ında|ındaki|ına)(?:[^\pL]|$)|düşük|küçük|below|under|less\s+than|en\s+çok\s+%?\s*\d`)
	thrPctRe    = regexp.MustCompile(`(?:%\s*|yüzde\s+)(\d+(?:[.,]\d+)?)|(\d+(?:[.,]\d+)?)\s*%`)
	thrTimeRe   = regexp.MustCompile(`(\d+(?:[.,]\d+)?)\s*(ms|milisaniye\pL*|sn|saniye\pL*|seconds?|s)(?:[^\pL]|$)`)
	thrCountRe  = regexp.MustCompile(`(\d+)(?:['’]?[dt][ae]n)?\s+(?:fazla\s+)?(?:hata|error)`)
	thrErrRe    = regexp.MustCompile(`hata|error`)
	thrLatRe    = regexp.MustCompile(`p99|yavaş|gecik|latency|yanıt|süre`)
)

// ServiceThresholdAsk — SAF: servis listesine eşik koyan soru. Alt eşik
// ("%1 altında"), p95 / ortalama ve birden çok yüzde bu okumanın konusu değil.
func ServiceThresholdAsk(question string) (ServiceThreshold, bool) {
	q := trword.Restore(strings.ReplaceAll(strings.ToLower(question), "̇", ""))
	if !thrPluralRe.MatchString(q) || !thrListRe.MatchString(q) || !thrOverRe.MatchString(q) || thrUnderRe.MatchString(q) {
		return ServiceThreshold{}, false
	}
	num := func(s string) float64 {
		f, _ := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
		return f
	}
	if m := thrPctRe.FindAllStringSubmatch(q, -1); len(m) > 0 {
		v := num(m[0][1] + m[0][2])
		return ServiceThreshold{"error_rate", v}, len(m) == 1 && v > 0 && v < 100 && thrErrRe.MatchString(q)
	}
	if thrLatRe.MatchString(q) && !strings.Contains(q, "p95") && !strings.Contains(q, "p50") && !strings.Contains(q, "ortalama") {
		if m := thrTimeRe.FindStringSubmatch(q); m != nil {
			v := num(m[1])
			if !strings.HasPrefix(m[2], "m") {
				v *= 1000
			}
			return ServiceThreshold{"p99_ms", v}, v > 0
		}
		return ServiceThreshold{}, false
	}
	if m := thrCountRe.FindStringSubmatch(q); m != nil {
		v := num(m[1])
		return ServiceThreshold{"error_count", v}, v > 0
	}
	return ServiceThreshold{}, false
}

func (t ServiceThreshold) value(r chstore.ServiceSummary) float64 {
	switch t.Key {
	case "p99_ms":
		return r.P99Ms
	case "error_count":
		return float64(r.ErrorCount)
	}
	return r.ErrorRate
}

// servicesOver — SAF: eşiği geçenler, büyükten küçüğe. Az çağrılılar sona:
// 4 çağrının 2'si hatalı servis listenin başında %50 diye durmasın.
func servicesOver(rows []chstore.ServiceSummary, t ServiceThreshold) (out []chstore.ServiceSummary, low int) {
	for _, r := range rows {
		if v := t.value(r); v > t.Min || v == t.Min && t.Key == "error_count" {
			out = append(out, r)
			if r.SpanCount < thresholdLowCalls {
				low++
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := out[i].SpanCount < thresholdLowCalls, out[j].SpanCount < thresholdLowCalls; a != b {
			return b
		}
		return t.value(out[i]) > t.value(out[j])
	})
	return out, low
}

// thresholdNoteTR — SAF: kaç servis okundu, kaçı geçti, liste tam mı.
func thresholdNoteTR(t ServiceThreshold, read, over, shown, low int, cut bool) string {
	what := map[string]string{"error_rate": "hatalı span payı %%%g üstü", "error_count": "en az %g hatalı span", "p99_ms": "p99 %g ms üstü"}[t.Key]
	n := fmt.Sprintf("Eşiği sunucu uyguladı ("+what+"): %d servis okundu, %d servis geçti.", t.Min, read, over)
	switch {
	case cut:
		n += " Servis listesi okuma tavanında kesildi; sayı en az budur."
	case over > shown:
		n += fmt.Sprintf(" İlk %d tanesi listede; toplamı söyle.", shown)
	case over > 0:
		n += " Hepsi listede; eksiltme."
	}
	if low > 0 {
		n += fmt.Sprintf(" Sondaki %d servis %d çağrıdan az aldı; oranları tek başına anlamlı değil, bunu söyle.", low, thresholdLowCalls)
	}
	return n
}

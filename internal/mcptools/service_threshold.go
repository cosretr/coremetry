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
	// Üst sınır, olumsuzluk ve DEĞİŞİM ("%50'den fazla artan") bu okumanın konusu değil.
	thrStopRe = regexp.MustCompile(`alt(?:ı|ında|ındaki|ına)(?:[^\pL]|$)|düşük|küçük|below|under|less\s+than|no\s+more|at\s+most|en\s+(?:çok|fazla)\s+%?\s*\d|` +
		`olmayan|değil|geçmeyen|aşmayan|(?:^|[^\pL])art(?:an|tı|ış|ıyor|mış)|yüksel(?:en|di|iyor|miş)|düş(?:en|tü|üyor|müş)|kötüleş|iyileş|göre|kıyas|increas|decreas`)
	thrErrRe = regexp.MustCompile(`hata|error`)
	thrLatRe = regexp.MustCompile(`p99|yavaş|gecik|latency|yanıt|süre`)
	// Eşik sözü sayıya BİTİŞİK aranır: "geçen hafta 500 hatası veren" eşik değildir.
	thrBeforeRe = regexp.MustCompile(`(?:en\s+az|over|above|more\s+than|at\s+least)\s+$`)
	thrAfterRe  = regexp.MustCompile(`^['’]?\pL{0,4}\s*(?:daha\s+)?(?:üst(?:ü|ünde|ündeki|üne)|üzeri\pL*|geç(?:en|iyor|ti|miş)|aş(?:an|ıyor|tı|mış)|fazla|büyük|yüksek|uzun|yavaş)(?:[^\pL]|$)`)
	thrPctRe    = regexp.MustCompile(`(?:%\s*|yüzde\s+)(` + thrNum + `)|(` + thrNum + `)\s*%`)
	thrTimeRe   = regexp.MustCompile(`(` + thrNum + `)\s*(ms|milisaniye\pL*|sn|saniye\pL*|seconds?|s)(?:[^\pL]|$)`)
	thrCountRe  = regexp.MustCompile(`(?:^|[^\d.,])(?:` +
		`(?:en\s+az|over|above|more\s+than|at\s+least)\s+(` + thrNum + `)\s+(?:hata(?:lı|ya)?|errors?)` +
		`|(` + thrNum + `)(?:['’]?[dt][ae]n)?\s+(?:daha\s+)?(?:fazla|üstü|üzeri|üstünde|üzerinde)\s+(?:hata(?:lı|sı)?|errors?)` +
		`|(` + thrNum + `)\s+hata(?:dan|nın)\s+(?:daha\s+)?(?:fazla|üstü|üzeri|üstünde|üzerinde)` +
		`)(?:[^\pL]|$)`)
	thrThousandRe = regexp.MustCompile(`^\d{1,3}(?:\.\d{3})+(?:,\d+)?$`)
	thrScopeRe    = regexp.MustCompile(`takım|ekip|ekib|team|cluster|küme|namespace|(?:^|[^\pL])ad[ıi]nda`)
)

const thrNum = `\d{1,3}(?:\.\d{3})+(?:,\d+)?|\d+(?:[.,]\d+)?`

func thresholdText(question string) string {
	return trword.Restore(strings.ReplaceAll(strings.ToLower(question), "̇", ""))
}

// thresholdNumber — SAF: "1.500" bin beş yüz, "2,5" ve "2.5" iki buçuk.
func thresholdNumber(s string) float64 {
	if thrThousandRe.MatchString(s) {
		s = strings.ReplaceAll(s, ".", "")
	}
	f, _ := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
	return f
}

// ServiceThresholdAsk — SAF: servis listesine eşik koyan soru. Üst sınır
// ("%1 altında"), değişim, p95 / ortalama ve birden çok yüzde girmez.
func ServiceThresholdAsk(question string) (ServiceThreshold, bool) {
	q := thresholdText(question)
	no := ServiceThreshold{}
	if !thrPluralRe.MatchString(q) || !thrListRe.MatchString(q) || thrStopRe.MatchString(q) {
		return no, false
	}
	near := func(from, to int) bool { return thrBeforeRe.MatchString(q[:from]) || thrAfterRe.MatchString(q[to:]) }
	lat := thrLatRe.MatchString(q)
	if m := thrPctRe.FindAllStringSubmatchIndex(q, -1); len(m) > 0 {
		x := m[0]
		v := thresholdNumber(thrGroup(q, x, 1) + thrGroup(q, x, 2))
		if len(m) > 1 || v <= 0 || v >= 100 || lat || !thrErrRe.MatchString(q) || !near(x[0], x[1]) {
			return no, false
		}
		return ServiceThreshold{"error_rate", v}, true
	}
	if lat {
		if strings.Contains(q, "p95") || strings.Contains(q, "p50") || strings.Contains(q, "ortalama") {
			return no, false
		}
		for _, x := range thrTimeRe.FindAllStringSubmatchIndex(q, -1) { // "son 30 saniyede" eşik değildir
			if v := thresholdNumber(thrGroup(q, x, 1)); v > 0 && near(x[0], x[5]) {
				if !strings.HasPrefix(thrGroup(q, x, 2), "m") {
					v *= 1000
				}
				return ServiceThreshold{"p99_ms", v}, true
			}
		}
		return no, false
	}
	if x := thrCountRe.FindStringSubmatchIndex(q); x != nil {
		v := thresholdNumber(thrGroup(q, x, 1) + thrGroup(q, x, 2) + thrGroup(q, x, 3))
		return ServiceThreshold{"error_count", v}, v > 0
	}
	return no, false
}

func thrGroup(q string, x []int, n int) string {
	if x[2*n] < 0 {
		return ""
	}
	return q[x[2*n]:x[2*n+1]]
}

// ThresholdScoped — SAF: soru takım, cluster, namespace ya da ad parçasıyla
// daraltılmış; eşik okuması bunları süzmez.
func ThresholdScoped(question string) bool { return thrScopeRe.MatchString(thresholdText(question)) }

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
func thresholdNoteTR(t ServiceThreshold, read, over, shown, low int, cut, scoped bool) string {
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
	if scoped {
		n += " Takım, cluster ve namespace süzgeci UYGULANMADI: sayı bütün servislerindir, kapsamın sayısı diye yazma."
	}
	return n
}

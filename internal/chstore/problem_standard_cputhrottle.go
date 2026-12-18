package chstore

// problem_standard_cputhrottle.go — uzun süren CPU throttle (operatör
// onaylı spec 2026-12-05; dilim 1 yalnız sinyal; dilim 2 Problem kipi,
// operatör onayı 2026-12-18). ml pod_cpu_throttle dedektörünün ayarı, öncelik
// kuralı (TEK TANIM), Problem ölçüsü ve cümlesi (tek tanım; İngilizce arayüz
// için cümle anahtara geri okunur → h.mlCPUThrottle*, pod_mem_leak'in
// MLPodMemLeakSentence / mlMemLeakMsg düzeniyle aynı).
//
// Problem ölçüsü (Metric cpu_throttle): Value = iş yükünün son 120 dakikada
// oranın ≥ %90 olduğu dakika sayısı (podlarının en büyüğü), Threshold =
// CPUThrottleHighMinMinutes (100). Oran (Value / Threshold) şiddetle BÜYÜR:
// açık satırın tazelemesi yalnız büyüyen oranda ölçüyü kopyalar ve servis
// manşeti en büyük oranlı olaydır — P3 → P2 terfisi buna dayanır. Oran ≥ 1
// ⇔ P2. computePriorityMsg kendi dalından okur, büyük ihlal merdivenine
// girmez. Şimdiki throttle oranı (%) açıklama cümlesinde.
//
// Kural (ml/pod_cpu_throttle.go): throttle oranı = kısılan periyot / toplam
// periyot, container başına; pod değeri = en kötü container'ı. Son 30 bir
// dakikalık noktanın en az 25'inde oran ≥ %50 → eşleşir. Periyodu olmayan
// dakika (container çalışmıyor) ihlal sayılmaz.

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// MLDetPodCPUThrottle — uzun süren CPU throttle dedektörü.
const MLDetPodCPUThrottle = "pod_cpu_throttle"

// Kural sabitleri (spec karar 1 ve 4).
const (
	CPUThrottleRatio         = 0.5 // dakika ihlali: oran ≥ %50
	CPUThrottleWindowMin     = 30  // son 30 bir dakikalık nokta
	CPUThrottleMinMinutes    = 25  // en az 25'i ihlal
	CPUThrottleHighRatio     = 0.9 // P2 kolu: oran ≥ %90 …
	CPUThrottleHighWindowMin = 120 // … 2 saat boyunca
	// CPUThrottleHighMinMinutes — "2 saat boyunca" = 120 noktanın en az 100'ü
	// (ana kuralın 25/30 toleransıyla aynı oran, 5/6).
	CPUThrottleHighMinMinutes = 100
)

// MLCPUThrottleMetric — uzun süren CPU throttle Problem'inin ölçüsü.
const MLCPUThrottleMetric = "cpu_throttle"

// pod_cpu_throttle kipleri. Dilim 2 (operatör onayı 2026-12-18): alan yok /
// boş / tanınmayan = problem; açıkça seçilmiş yalnız-sinyal kalır.
//
// Yalnız-sinyalin KAYITLI değeri "signal_only", "signal" DEĞİL: dilim 1
// (v0.10.2566) her ML ayarı kaydında kipi "signal"e zorluyordu — o sürümden
// beri bir kez ML ayarı kaydetmiş her kurulumda "signal" yazılı ve bu bir
// operatör seçimi değil (o gün seçenek yoktu). Eski "signal" bu yüzden
// tanınmayan değer sayılır ve problem'e döner; Settings › ML'den seçilen
// yalnız-sinyal "signal_only" olarak yazılır ve korunur.
const (
	CPUThrottleModeSignal  = "signal_only" // yalnız sinyal: Problem, üyelik, bildirim YOK
	CPUThrottleModeProblem = "problem"     // kurala uyan iş yükü servis Problem'ine girer (varsayılan)
)

// MLCPUThrottleSettings — pod_cpu_throttle ayarı (ml.cpuThrottle). Sıfır değer = varsayılan.
type MLCPUThrottleSettings struct {
	// Mode — signal_only | problem; alan yok / tanınmayan (dilim 1'in "signal"i dahil) = problem.
	Mode string `json:"mode"`
	// EvalEveryMin — değerlendirme aralığı (5..120, varsayılan 15; pod_mem_leak
	// ile aynı); ara tiklerde süren olaylar bellekten sunulur.
	EvalEveryMin int `json:"evalEveryMin"`
}

// DefaultMLCPUThrottle — spec varsayılanları.
func DefaultMLCPUThrottle() MLCPUThrottleSettings {
	return MLCPUThrottleSettings{Mode: CPUThrottleModeProblem, EvalEveryMin: 15}
}

// NormalizeMLCPUThrottle — SAF: sınır dışı alan varsayılana; kip signal
// değilse problem (boş / tanınmayan dahil).
func NormalizeMLCPUThrottle(c MLCPUThrottleSettings) MLCPUThrottleSettings {
	if c.Mode != CPUThrottleModeSignal {
		c.Mode = CPUThrottleModeProblem
	}
	c.EvalEveryMin = clampInt(c.EvalEveryMin, 5, 120, DefaultMLCPUThrottle().EvalEveryMin)
	return c
}

// ProblemMode — SAF: kurala uyan iş yükü Problem açar mı (signal dışında).
func (c MLCPUThrottleSettings) ProblemMode() bool { return c.Mode != CPUThrottleModeSignal }

// ModeLabel — öz rapor ve olay kanıtındaki kısa ad ("signal" | "problem").
func (c MLCPUThrottleSettings) ModeLabel() string {
	if c.ProblemMode() {
		return "problem"
	}
	return "signal"
}

// cpuThrottleProblemFacts — SAF: ≥ %90 dakika (Value); ok=false: CPU
// throttle satırı değil.
func cpuThrottleProblemFacts(p Problem) (highMin int, ok bool) {
	if p.Metric != MLCPUThrottleMetric || !strings.HasPrefix(p.RuleID, PromotedAnomalyRulePrefix) {
		return 0, false
	}
	return int(math.Round(math.Max(p.Value, 0))), true
}

// cpuThrottleProblemPriority — SAF: kendi kuralı (CPUThrottlePriority; P3 /
// P2, asla P1 — açık kalma terfisi yok: neden sinyali, belirti değil).
func cpuThrottleProblemPriority(p Problem) (string, string, *StdMsg, bool) {
	high, ok := cpuThrottleProblemFacts(p)
	if !ok {
		return "", "", nil, false
	}
	prio, why, msg := CPUThrottlePriority(high)
	return prio, why, msg, true
}

// cpuThrottleImpact — SAF: "Kim etkileniyor" — throttle kullanıcı etkisini
// kendisi doğrulamaz (neden sinyali); değer / eşik satırı dakika sayısını
// yüzde sanırdı. Mevcut "doğrulanmadı" ölçüsü (imp.unverified), sayısız.
func cpuThrottleImpact(p Problem) (StdMeasure, bool) {
	if _, ok := cpuThrottleProblemFacts(p); !ok {
		return StdMeasure{}, false
	}
	return StdMeasure{Text: StdImpactUnverified, Msg: stdM("imp.unverified")}, true
}

// CPUThrottlePriority — SAF (TEK TANIM): P3; son 120 dakikanın en az 100'ünde
// oran ≥ %90 → P2; asla P1. highMinutes = son 120 noktada ≥ %90 olan dakika.
func CPUThrottlePriority(highMinutes int) (string, string, *StdMsg) {
	if highMinutes >= CPUThrottleHighMinMinutes {
		n := strconv.Itoa(highMinutes)
		return "P2", "throttle oranı son " + strconv.Itoa(CPUThrottleHighWindowMin) + " dakikanın " + n + " dakikasında %90 ve üstü",
			stdM("prio.cpuThrottleHigh", "n", highMinutes, "win", CPUThrottleHighWindowMin)
	}
	return "P3", "CPU throttle son " + strconv.Itoa(CPUThrottleWindowMin) + " dakikanın en az " + strconv.Itoa(CPUThrottleMinMinutes) + " dakikasında %50 ve üstü",
		stdM("prio.cpuThrottle", "n", CPUThrottleMinMinutes, "win", CPUThrottleWindowMin)
}

// CPUThrottleFacts — cümlenin gerçekleri (öncü pod).
type CPUThrottleFacts struct {
	Pod, Container, Service, Namespace, Cluster string
	RatioPct                                    float64 // şu anki oran, yüzde
	OverMin                                     int     // son 30 dakikada ≥ %50 dakika
	SinceMin                                    int     // kaç dakikadır sürüyor
	SinceAtLeast                                bool    // okuma penceresinin başına dayandı ("en az")
}

// cpuThrottleDur — SAF: "45 dakikadır", "2,5 saattir" (< 60 dk dakika).
func cpuThrottleDur(min int) string {
	if min < 60 {
		return strconv.Itoa(max(min, 1)) + " dakikadır"
	}
	return trDec1(float64(min)/60) + " saattir"
}

// MLPodCPUThrottleSentence — SAF (TEK TANIM): "<pod>: <container> container'ı
// CPU limitine takılıyor — throttle oranı şu an %87; son 30 dakikanın 27
// dakikasında %50 ve üstü, 45 dakikadır sürüyor (servis …, namespace …,
// cluster …)." Pencere başına dayanan süre "en az …".
func MLPodCPUThrottleSentence(f CPUThrottleFacts) string {
	dur := cpuThrottleDur(f.SinceMin)
	if f.SinceAtLeast {
		dur = "en az " + dur
	}
	return f.Pod + ": " + f.Container + " container'ı CPU limitine takılıyor — throttle oranı şu an %" +
		strconv.Itoa(int(math.Round(f.RatioPct))) + "; son " + strconv.Itoa(CPUThrottleWindowMin) + " dakikanın " +
		strconv.Itoa(f.OverMin) + " dakikasında %50 ve üstü, " + dur + " sürüyor (servis " + f.Service +
		", namespace " + f.Namespace + ", cluster " + f.Cluster + ")."
}

var mlCPUThrottleRe = regexp.MustCompile(`^(.+?): (.+?) container'ı CPU limitine takılıyor — throttle oranı şu an %([0-9]+); son 30 dakikanın ([0-9]+) dakikasında %50 ve üstü, (en az )?([0-9]+(?:,[0-9])?) (dakikadır|saattir) sürüyor \(servis (.+?), namespace (.+?), cluster (.+)\)\.$`)

// mlCPUThrottleMsg — SAF: metin TAM olarak MLPodCPUThrottleSentence ise
// anahtar (h.mlCPUThrottle | h.mlCPUThrottleAtLeast; EN katalog i18n.common).
func mlCPUThrottleMsg(s string) *StdMsg {
	m := mlCPUThrottleRe.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	ratio, _ := strconv.ParseFloat(m[3], 64)
	n, _ := strconv.Atoi(m[4])
	v, _ := strconv.ParseFloat(strings.Replace(m[6], ",", ".", 1), 64)
	sec := v * 60
	if m[7] == "saattir" {
		sec = v * 3600
	}
	key := "h.mlCPUThrottle"
	if m[5] != "" {
		key = "h.mlCPUThrottleAtLeast"
	}
	return stdM(key, "pod", m[1], "ctr", m[2], "ratioPct", ratio, "n", n, "durSec", math.Round(sec), "svc", m[8], "ns", m[9], "cl", m[10])
}

// CPUThrottleMsg — SAF: gerçeklerin anahtarı (cümleden; tek yol).
func CPUThrottleMsg(f CPUThrottleFacts) *StdMsg { return mlCPUThrottleMsg(MLPodCPUThrottleSentence(f)) }

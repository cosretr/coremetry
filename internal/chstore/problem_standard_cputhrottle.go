package chstore

// problem_standard_cputhrottle.go — uzun süren CPU throttle (operatör
// onaylı spec 2026-12-05; dilim 1 = YALNIZ SİNYAL). ml pod_cpu_throttle
// dedektörünün ayarı, öncelik kuralı (TEK TANIM; dilim 2 Problem kipi
// kullanır) ve cümlesi (tek tanım; İngilizce arayüz için cümle anahtara geri
// okunur → h.mlCPUThrottle*, pod_mem_leak'in MLPodMemLeakSentence /
// mlMemLeakMsg düzeniyle aynı).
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

// pod_cpu_throttle kipi. Dilim 1: yalnız signal; problem değeri kabul edilmez,
// signal'a normalize edilir (etkisiz). Dilim 2 Problem kipini ekler.
const CPUThrottleModeSignal = "signal"

// MLCPUThrottleSettings — pod_cpu_throttle ayarı (ml.cpuThrottle). Sıfır değer = varsayılan.
type MLCPUThrottleSettings struct {
	// Mode — dilim 1'de yalnız signal (başka değer signal'a döner).
	Mode string `json:"mode"`
	// EvalEveryMin — değerlendirme aralığı (5..120, varsayılan 15; pod_mem_leak
	// ile aynı); ara tiklerde süren olaylar bellekten sunulur.
	EvalEveryMin int `json:"evalEveryMin"`
}

// DefaultMLCPUThrottle — spec varsayılanları.
func DefaultMLCPUThrottle() MLCPUThrottleSettings {
	return MLCPUThrottleSettings{Mode: CPUThrottleModeSignal, EvalEveryMin: 15}
}

// NormalizeMLCPUThrottle — SAF: sınır dışı alan varsayılana; kip her zaman signal (dilim 1).
func NormalizeMLCPUThrottle(c MLCPUThrottleSettings) MLCPUThrottleSettings {
	c.Mode = CPUThrottleModeSignal
	c.EvalEveryMin = clampInt(c.EvalEveryMin, 5, 120, DefaultMLCPUThrottle().EvalEveryMin)
	return c
}

// ProblemMode — SAF: dilim 1'de daima false (Problem açılmaz).
func (c MLCPUThrottleSettings) ProblemMode() bool { return false }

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

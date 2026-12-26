package chstore

// problem_standard_memleak.go — v0.10.2515 (operatör 2026-11-30: "memory
// leak olan pod olursa onu da tespit et — düzenli memory'si artan. Sadece
// OOM killed gibi düşünme."). ml pod_mem_leak dedektörünün ayarı, manşet
// cümlesi (tek tanım; ML tiki Problem açıklamasına bununla yazar, standart
// açıklamadan geri okur → h.mlMemLeak* anahtarı), Problem ölçüsü ve etki /
// sonraki adım. Öncelik kuralı TEK TANIM: MemLeakPriority
// (problem_standard_oom.go, OOMPriority'nin yanında).
//
// Problem ölçüsü (Metric mem_leak): Value = limitin dolu yüzdesi, Threshold
// = bu hızla limite kalan saat (oran DEĞİL; computePriorityMsg kendi
// dalından okur, büyük ihlal merdivenine girmez).

import (
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/cilcenk/coremetry/internal/trend"
)

// MLMemLeakMetric — bellek sızıntısı Problem'inin ölçüsü.
const MLMemLeakMetric = "mem_leak"

// MLDetPodMemLeak — v0.10.2515: belleği düzenli artan pod dedektörü.
const MLDetPodMemLeak = "pod_mem_leak"

// pod_mem_leak kipleri (v0.10.2517, operatör kararı 2026-11-30: önce sinyal).
const (
	MemLeakModeSignal  = "signal"  // yalnız sinyal: Problem, üyelik, bildirim YOK (varsayılan)
	MemLeakModeProblem = "problem" // v0.10.2516 davranışı: kurala uyan iş yükü Problem
)

// MLMemLeakSettings — pod_mem_leak eşikleri (ml.memLeak). Sıfır değer =
// varsayılan (Normalize).
type MLMemLeakSettings struct {
	// Mode — signal | problem; alan yok / tanınmayan = signal (v0.10.2517).
	Mode string `json:"mode"`
	// LookbackHours — eğilim penceresi L (2..48, varsayılan 6).
	LookbackHours int `json:"lookbackHours"`
	// EvalEveryMin — değerlendirme aralığı (5..120, varsayılan 15); ara
	// tiklerde son sonuç bellekten sunulur.
	EvalEveryMin int `json:"evalEveryMin"`
	// MinGrowthPct / MinGrowthMiB — pencerede en az büyüme (ikisi birden;
	// varsayılan %20 ve 100 MiB).
	MinGrowthPct float64 `json:"minGrowthPct"`
	MinGrowthMiB float64 `json:"minGrowthMiB"`
	// MinR2 — doğrusal uyum (0.5..0.999, varsayılan 0.85).
	MinR2 float64 `json:"minR2"`
	// HorizonHours — limite kalan süre bundan kısaysa Problem (1..168, varsayılan 24).
	HorizonHours float64 `json:"horizonHours"`
}

// DefaultMLMemLeak — operatör isteğindeki varsayılanlar.
func DefaultMLMemLeak() MLMemLeakSettings {
	return MLMemLeakSettings{Mode: MemLeakModeSignal, LookbackHours: 6, EvalEveryMin: 15, MinGrowthPct: 20, MinGrowthMiB: 100, MinR2: 0.85, HorizonHours: 24}
}

// NormalizeMLMemLeak — SAF: sınır dışı alan varsayılana.
func NormalizeMLMemLeak(c MLMemLeakSettings) MLMemLeakSettings {
	d := DefaultMLMemLeak()
	if c.Mode != MemLeakModeProblem {
		c.Mode = MemLeakModeSignal
	}
	c.LookbackHours = clampInt(c.LookbackHours, 2, 48, d.LookbackHours)
	c.EvalEveryMin = clampInt(c.EvalEveryMin, 5, 120, d.EvalEveryMin)
	in := func(v, lo, hi, def float64) float64 {
		if v < lo || v > hi || math.IsNaN(v) {
			return def
		}
		return v
	}
	c.MinGrowthPct = in(c.MinGrowthPct, 1, 1000, d.MinGrowthPct)
	c.MinGrowthMiB = in(c.MinGrowthMiB, 1, 1e6, d.MinGrowthMiB)
	c.MinR2 = in(c.MinR2, 0.5, 0.999, d.MinR2)
	c.HorizonHours = in(c.HorizonHours, 1, 168, d.HorizonHours)
	return c
}

// ProblemMode — SAF: kurala uyan iş yükü Problem açar mı (yalnız "problem" kipinde).
func (c MLMemLeakSettings) ProblemMode() bool { return c.Mode == MemLeakModeProblem }

// TrendLimits — ayardaki eşikler ortak eğilim kuralına (dedektör ve pod sayfası).
func (c MLMemLeakSettings) TrendLimits() trend.LeakLimits {
	return trend.LeakLimits{MinR2: c.MinR2, MinGrowthPct: c.MinGrowthPct, MinGrowthB: c.MinGrowthMiB * (1 << 20)}
}

// ── biçim (SAF; TR) ─────────────────────────────────────────────────────

// trDec1 — SAF: tek ondalık, ",0" atılır, TR virgül ("1,5", "5").
func trDec1(v float64) string {
	s := strconv.FormatFloat(v, 'f', 1, 64)
	s = strings.TrimSuffix(s, ".0")
	return strings.Replace(s, ".", ",", 1)
}

// MemLeakBytes — SAF: IEC bayt, TR ondalık ("780 MiB", "1 GiB", "1,5 GiB",
// "640 KiB"). GiB altı tam MiB.
func MemLeakBytes(b float64) string {
	switch {
	case b >= 1<<30:
		return trDec1(b/(1<<30)) + " GiB"
	case b >= 1<<20:
		return strconv.FormatInt(int64(math.Round(b/(1<<20))), 10) + " MiB"
	default:
		return strconv.FormatInt(int64(math.Round(math.Max(b, 0)/(1<<10))), 10) + " KiB"
	}
}

// memLeakDur — SAF: süre ve birimi ("40", "dakika"); < 1 sa dakika, < 10 sa
// tek ondalıklı saat, < 48 sa tam saat, üstü gün.
func memLeakDur(h float64) (string, string) {
	switch {
	case h < 1:
		return strconv.Itoa(max(1, int(math.Round(h*60)))), "dakika"
	case h < 10:
		return trDec1(h), "saat"
	case h < 48:
		return strconv.Itoa(int(math.Round(h))), "saat"
	default:
		return strconv.Itoa(int(math.Round(h / 24))), "gün"
	}
}

// memLeakETA — SAF: "40 dakikada", "1,5 saatte", "18 saatte", "3 günde".
func memLeakETA(h float64) string {
	v, u := memLeakDur(h)
	return v + " " + map[string]string{"dakika": "dakikada", "saat": "saatte", "gün": "günde"}[u]
}

// memLeakDurText — SAF: "5 saat", "40 dakika".
func memLeakDurText(h float64) string {
	v, u := memLeakDur(h)
	return v + " " + u
}

// memLeakPct — SAF: yüzde tam sayı ("86").
func memLeakPct(p float64) string { return strconv.Itoa(int(math.Round(p))) }

// MemLeakFacts — manşetin gerçekleri (öncü pod'un ölçüsü; pod sayıları iş yükünden).
type MemLeakFacts struct {
	Workload            string
	LeakPods, TotalPods int
	WindowH             int
	FromB, ToB          float64 // pencere başı / şimdi (bayt)
	RateBPerH           float64 // uyum eğimi, bayt / saat
	LimitB              float64 // 0 = limit yok
	ETAH                float64 // limite kalan saat (limit varken)
	UsedPct             float64 // limitin dolu yüzdesi (limit varken)
}

// MemLeakFullPct — limitin bu kadarı doluysa cümle süre değil doluluk söyler
// (ve Problem kuralının doluluk kolu).
const MemLeakFullPct = 80

// MLPodMemLeakSentence — SAF (TEK TANIM): "<iş yükü>: pod belleği düzenli
// artıyor — 6 saatte 512 MiB → 780 MiB (saatte +45 MiB); bu hızla 1 GiB
// limitine yaklaşık 5 saatte ulaşır." Varyantlar: çok pod'lu iş yükü ("3
// pod'un 2'sinde bellek …"), limit ≥ %80 dolu ("limitin %86'sı dolu (limit
// 1 GiB)"), limit yok ("bellek limiti tanımlı değil").
func MLPodMemLeakSentence(f MemLeakFacts) string {
	s := f.Workload + ": "
	if f.TotalPods > 1 && f.LeakPods > 0 {
		n := strconv.Itoa(f.LeakPods)
		s += strconv.Itoa(f.TotalPods) + " pod'un " + n + trPossessive(n) + "nde bellek"
	} else {
		s += "pod belleği"
	}
	s += " düzenli artıyor — " + strconv.Itoa(f.WindowH) + " saatte " + MemLeakBytes(f.FromB) + " → " + MemLeakBytes(f.ToB) +
		" (saatte +" + MemLeakBytes(f.RateBPerH) + "); "
	switch {
	case f.LimitB <= 0:
		s += "bellek limiti tanımlı değil"
	case f.UsedPct >= MemLeakFullPct:
		p := memLeakPct(f.UsedPct)
		s += "limitin %" + p + trPossessive(p) + " dolu (limit " + MemLeakBytes(f.LimitB) + ")"
	default:
		s += "bu hızla " + MemLeakBytes(f.LimitB) + " limitine yaklaşık " + memLeakETA(f.ETAH) + " ulaşır"
	}
	return s + "."
}

const memLeakB = `([0-9]+(?:,[0-9])? [KMG]iB)`

var mlMemLeakRe = regexp.MustCompile(`^(.+?): (?:([0-9]+) pod'un ([0-9]+)'\pL+ bellek|pod belleği) düzenli artıyor — ([0-9]+) saatte ` +
	memLeakB + ` → ` + memLeakB + ` \(saatte \+` + memLeakB + `\); (?:bu hızla ` + memLeakB +
	` limitine yaklaşık ([0-9]+(?:,[0-9])?) (dakikada|saatte|günde) ulaşır|limitin %([0-9]+)'\pL+ dolu \(limit ` + memLeakB +
	`\)|bellek limiti tanımlı değil)\.$`)

// parseMemLeakBytes — SAF: MemLeakBytes'ın tersi.
func parseMemLeakBytes(s string) float64 {
	num, unit, _ := strings.Cut(s, " ")
	v, _ := strconv.ParseFloat(strings.Replace(num, ",", ".", 1), 64)
	switch unit {
	case "GiB":
		return v * (1 << 30)
	case "MiB":
		return v * (1 << 20)
	}
	return v * (1 << 10)
}

// enBytes — EN metin için TR ondalığı noktaya.
func enBytes(s string) string { return strings.Replace(s, ",", ".", 1) }

// mlMemLeakMsg — SAF: manşet TAM olarak MLPodMemLeakSentence ise anahtar.
// Sayılar hem EN metin (from/to/rate/lim) hem ham (…B bayt, etaSec, usedPct)
// olarak taşınır: önyüzün düz cümlesi kendi biçimleyicisiyle yazar.
func mlMemLeakMsg(headline string) *StdMsg {
	m := mlMemLeakRe.FindStringSubmatch(headline)
	if m == nil {
		return nil
	}
	who := stdM("memLeak.one")
	n, tot := 1, 1
	if m[2] != "" {
		tot, _ = strconv.Atoi(m[2])
		n, _ = strconv.Atoi(m[3])
		who = stdM("memLeak.many", "n", n, "tot", tot)
	}
	kv := []any{"wl", m[1], "whoM", who, "n", n, "tot", tot, "win", m[4],
		"from", enBytes(m[5]), "to", enBytes(m[6]), "rate", enBytes(m[7]),
		"fromB", parseMemLeakBytes(m[5]), "toB", parseMemLeakBytes(m[6]), "rateB", parseMemLeakBytes(m[7])}
	switch {
	case m[8] != "":
		v, _ := strconv.ParseFloat(strings.Replace(m[9], ",", ".", 1), 64)
		sec := v * 3600
		switch m[10] {
		case "dakikada":
			sec = v * 60
		case "günde":
			sec = v * 86400
		}
		return stdM("h.mlMemLeak", append(kv, "lim", enBytes(m[8]), "limB", parseMemLeakBytes(m[8]), "etaSec", sec)...)
	case m[11] != "":
		p, _ := strconv.ParseFloat(m[11], 64)
		return stdM("h.mlMemLeakFull", append(kv, "lim", enBytes(m[12]), "limB", parseMemLeakBytes(m[12]), "usedPct", p)...)
	}
	return stdM("h.mlMemLeakNoLim", kv...)
}

// ── Problem ölçüsü, etki, sonraki adım ──────────────────────────────────

// memLeakProblemFacts — SAF: (limitin dolu yüzdesi, limite kalan saat);
// ok=false: bellek sızıntısı satırı değil.
func memLeakProblemFacts(p Problem) (usedPct, etaH float64, ok bool) {
	if p.Metric != MLMemLeakMetric || !strings.HasPrefix(p.RuleID, PromotedAnomalyRulePrefix) {
		return 0, 0, false
	}
	return p.Value, math.Max(p.Threshold, 0), true
}

// memLeakProblemPriority — SAF: kendi kuralı; açık kalma (StaleCriticalHours)
// P1 yolu YOK (bu dedektör asla P1 değil — gerçek kill pod_oom'un işi).
func memLeakProblemPriority(p Problem) (string, string, *StdMsg, bool) {
	used, eta, ok := memLeakProblemFacts(p)
	if !ok {
		return "", "", nil, false
	}
	prio, why, msg := MemLeakPriority(eta, used)
	return prio, why, msg, true
}

// memLeakImpact — SAF: "Kim etkileniyor" ölçüsü (oran yok).
func memLeakImpact(p Problem) (StdMeasure, bool) {
	used, eta, ok := memLeakProblemFacts(p)
	if !ok {
		return StdMeasure{}, false
	}
	pc := memLeakPct(used)
	return StdMeasure{Text: "bellek limitin %" + pc + trPossessive(pc) + " dolu, limite yaklaşık " + memLeakDurText(eta),
		Value: p.Value, Normal: p.Threshold, Msg: stdM("imp.memLeak", "usedPct", used, "etaSec", eta*3600)}, true
}

// mlMemLeakNextStep — SAF: manşet bellek sızıntısı cümlesiyse sonraki adım
// (servisin Altyapı sekmesi: pod tablosu + bellek grafiği; OOM ile aynı yer).
func mlMemLeakNextStep(p Problem) (StdNextStep, bool) {
	h, ok := MLPromotedHeadline(p)
	if !ok {
		return StdNextStep{}, false
	}
	m := mlMemLeakRe.FindStringSubmatch(h)
	if m == nil {
		return StdNextStep{}, false
	}
	q := url.Values{}
	q.Set("name", p.Service)
	q.Set("tab", "infra")
	return StdNextStep{Text: "Belleği artan pod'lar (" + m[1] + "): bellek grafiğini ve limiti gözden geçirin",
		Href: "/service?" + q.Encode(), Msg: stdM("rec.sat.memLeak", "pods", m[1])}, true
}

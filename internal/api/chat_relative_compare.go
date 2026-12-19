package api

// chat_relative_compare.go — canlı QA 2026-12-19 (operatör onayı): TEK servisin
// RED ölçüsünü GÖRELİ bir önceki pencereyle kıyaslayan soru ("X'in son 1
// saatteki hata oranını önceki saatle karşılaştır", "p95'i dünkü aynı saatle
// kıyasla", "compare error rate with the previous hour") servis sağlığı
// süpürmesine (17-21 araç: sweep, log, grafik) ve ardından döngü tırmanmasına
// (chat_guided_escalate.go, v0.10.2473) gitmiyordu — doğrudan iki pencerelik
// RED kıyas demetine (guidedWindowCompareBundle, v0.10.437 D6: yalnız
// service_summary_5m / service_env_summary_5m, pencere başına tek satır) gider.
// window_compare guidedEscAnswersCompare'de: kıyas işareti tırmandırmaz.
//
// Pencere: şimdiki = sorunun açık penceresi (yoksa "saat" anılmışsa 1 sa, yoksa
// ekran / varsayılan aralık) çıpaya biten; taban = aynı uzunluk, kayma
// lfBaselineShift (previous = bir pencere önce, yesterday = 24 sa, last_week =
// 7 gün) — döngü aracı compare_windows'un aynı çekirdeği (lfCompareWindows).
//
// Dokunulmayanlar: "neden" soruları (kök neden), deploy öncesi / sonrası
// (deploy etkisi), birden çok servis, mutlak pencereler (applyAbsoluteWindows),
// servis sağlığı dışı rotalar (log, trace, problem …) ve 24 saati aşan pencere.

import (
	"strings"
	"time"
)

// relCompareOverridable — göreli kıyasın ezebileceği rotalar: sağlık süpürmesi
// ve rotasız soru. Daha özel rotalar (log, trace, kök neden, deploy) aynen.
var relCompareOverridable = map[guidedIntent]bool{guidedNone: true, guidedServiceHealth: true}

// relCompareMetricStems — RED ölçüsü sözcükleri (jeton öneki; öneki başka
// sözcüğe taşmayanlar). "red", "süre" ÖNEK DEĞİL: redis / reddedildi, süreç /
// sürekli yakalanırdı — relCompareMetricWords tam jeton.
var relCompareMetricStems = []string{"hata", "error", "gecikme", "latency", "p50", "p90", "p95", "p99",
	"yanıt", "response", "trafik", "traffic", "istek", "request", "throughput", "rps", "çağrı"}

// relCompareMetricWords — tam jeton ölçü sözcükleri.
var relCompareMetricWords = []string{"süre", "süresi", "süreleri", "süresini", "sürelerini"}

// relCompareRateStems — oran / ölçü adı (yalın "hata" değil): "önceki saatte
// hata var mıydı" evet/hayır sorusudur, kıyas değil.
var relCompareRateStems = []string{"oran", "rate", "p50", "p90", "p95", "p99", "gecikme", "latency", "trafik", "traffic", "throughput", "rps"}

// relCompareVerbStems — açık kıyas sözcükleri (öneki güvenli olanlar). "dün" /
// "geçen hafta" tek başına kıyas değildir: "dün gece neler oldu" vardiya özeti.
var relCompareVerbStems = []string{"karşılaştır", "kıyas", "compar", "versus"}

// relCompareVerbWords — tam jeton kıyas sözcükleri ("farklı", "göreli",
// "thanks" yakalanmasın).
var relCompareVerbWords = []string{"göre", "oranla", "fark", "farkı", "farkını", "than", "vs"}

func hasAnyToken(toks []string, words []string) bool {
	for _, w := range words {
		if containsToken(toks, w) {
			return true
		}
	}
	return false
}

// relCompareComitative — SAF: "saatle / pencereyle / günle / dönemle" (ile
// eki) kıyasın kendisidir.
func relCompareComitative(t string) bool {
	for _, suf := range []string{"le", "la", "yle", "yla"} {
		if strings.HasSuffix(t, suf) {
			return true
		}
	}
	return false
}

// relCompareBaseline — SAF: sorudaki göreli taban ("" = yok) ve "saat" anıldı mı.
func relCompareBaseline(toks []string) (base string, hour bool) {
	hasVerb := tokenHasPrefix(toks, relCompareVerbStems...) || hasAnyToken(toks, relCompareVerbWords)
	rate := tokenHasPrefix(toks, relCompareRateStems...)
	hour = tokenHasPrefix(toks, "saat", "hour")
	for i, t := range toks {
		// nextTok — i'den sonraki ≤2 jetondan stems'le başlayan ilki.
		nextTok := func(stems ...string) (string, bool) {
			for j := i + 1; j < len(toks) && j <= i+2; j++ {
				if tokenHasPrefix(toks[j:j+1], stems...) {
					return toks[j], true
				}
			}
			return "", false
		}
		prevWord := t == "önceki" || t == "previous" || t == "prior" || t == "preceding"
		// Yalın "önceki/geçen saat|pencere|gün" biçimi ancak kıyas fiili, oran /
		// ölçü adı ya da ile eki ("saatle") taşıyorsa kıyastır.
		bare := func(noun string) bool { return hasVerb || rate || relCompareComitative(noun) }
		if t == "geçen" || t == "last" || prevWord {
			if n, ok := nextTok("hafta", "week"); ok && (hasVerb || prevWord && bare(n)) {
				return "last_week", hour
			}
		}
		if prevWord {
			if n, ok := nextTok("gün", "day"); ok && bare(n) {
				return "yesterday", hour
			}
		}
		if prevWord || t == "geçen" {
			if n, ok := nextTok("saat", "pencere", "dönem", "periyo", "aralı", "hour", "window", "period", "interval"); ok && bare(n) {
				return "previous", hour
			}
		}
		switch {
		case t == "hour" && i+1 < len(toks) && toks[i+1] == "before":
			return "previous", hour
		case (strings.HasPrefix(t, "dün") || t == "yesterday" || t == "yesterday's") && hasVerb:
			return "yesterday", hour
		}
		if t == "aynı" && tokenHasPrefix(toks, "dün") && (hasVerb || rate) {
			if n, ok := nextTok("saat"); ok && (hasVerb || rate || relCompareComitative(n)) {
				return "yesterday", true
			}
		}
	}
	return "", hour
}

// relativeCompareRoute — SAF: göreli önceki pencere kıyası → window_compare
// rotası + çıpa + uzunluk + bağlam etiketi. ok=false → rota aynen.
func relativeCompareRoute(route guidedRoute, norm, ctxService string, svcNames []string, anchorTo time.Time, rangeS int64, explicitRange bool, loc *time.Location) (guidedRoute, time.Time, int64, string, bool) {
	if !relCompareOverridable[route.Intent] {
		return route, anchorTo, rangeS, "", false
	}
	toks := guidedTokens(norm)
	if hasWhySignal(toks) || hasDeploySignal(toks) || hasLogSignal(toks) {
		return route, anchorTo, rangeS, "", false
	}
	base, hour := relCompareBaseline(toks)
	if base == "" {
		return route, anchorTo, rangeS, "", false
	}
	if !tokenHasPrefix(toks, relCompareMetricStems...) && !hasAnyToken(toks, relCompareMetricWords) && !tokenHasPrefix(toks, "karşılaştır", "kıyas", "compar") {
		return route, anchorTo, rangeS, "", false
	}
	svc := route.Service
	if svc == "" {
		svc = ctxService
	}
	if svc == "" || len(extractServiceEntities(norm, svcNames)) > 1 {
		return route, anchorTo, rangeS, "", false
	}
	if !explicitRange && (hour || rangeS <= 0) {
		rangeS = 3600
	}
	if rangeS <= 0 || rangeS > 86400 {
		return route, anchorTo, rangeS, "", false
	}
	if loc == nil {
		loc = time.UTC
	}
	to := anchorTo
	if to.IsZero() {
		to = time.Now()
	}
	wins := lfCompareWindows(base, to.Add(-time.Duration(rangeS)*time.Second), to, rangeS, loc)
	r := guidedRoute{Intent: guidedWindowCompare, Service: svc, Env: route.Env, EnvInherited: route.EnvInherited, Windows: wins}
	label := "kıyas: " + absWindowLabel(wins[0], loc) + " ↔ " + absWindowLabel(wins[1], loc) + " (" + loc.String() + ", " + relCompareBaseTR(base) + ")"
	return r, to, rangeS, label, true
}

func relCompareBaseTR(base string) string {
	switch base {
	case "yesterday":
		return "dünün aynı penceresi"
	case "last_week":
		return "geçen haftanın aynı penceresi"
	}
	return "bir önceki pencere"
}

func containsToken(toks []string, w string) bool {
	for _, t := range toks {
		if t == w {
			return true
		}
	}
	return false
}

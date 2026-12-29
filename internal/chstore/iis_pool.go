package chstore

import "strings"

// iis_pool.go — IIS uygulama havuzu Problem'inin kimliği (evaluator/iis_pool.go):
// "iis-pool:<sunucu>:<havuz>"; sunucu "*" = aynı havuz birçok sunucuda.
const (
	RuleIISPool = "iis-pool"
	// Neyin olduğu ölçüden okunur: aynı satır çökmeden duruşa geçebilir.
	IISPoolStoppedMetric = "iis.pool_stopped"
	IISPoolCrashesMetric = "iis.pool_crashes"
	IISPoolFleet         = "*"
)

func IISPoolProblemID(host, pool string) string { return RuleIISPool + ":" + host + ":" + pool }

// ParseIISPoolID — SAF: IISPoolProblemID'nin tersi. Sunucu adında ":" olmaz.
func ParseIISPoolID(id string) (host, pool string, ok bool) {
	rest, ok := strings.CutPrefix(id, RuleIISPool+":")
	if !ok {
		return "", "", false
	}
	return strings.Cut(rest, ":")
}

// iisPoolHeadline — SAF: Türkçe metin ve arayüz kataloğunun anahtarı.
func iisPoolHeadline(p Problem) (string, *StdMsg) {
	host, pool, _ := ParseIISPoolID(p.ID)
	if host == IISPoolFleet {
		return pool + " havuzu " + trNum(p.Value) + " sunucuda durdu ya da çöküyor", stdM("h.iisPools", "name", pool, "cNum", p.Value)
	}
	sp := subjectPrefix(host)
	if p.Metric == IISPoolCrashesMetric {
		return sp + pool + " havuzu art arda çöküyor", stdM("h.iisPoolCrashes", "sp", sp, "name", pool)
	}
	return sp + pool + " havuzu durdu", stdM("h.iisPool", "sp", sp, "name", pool)
}

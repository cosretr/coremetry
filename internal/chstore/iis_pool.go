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

// iisPoolHeadline — SAF. Anahtar (HeadlineMsg) bilerek yok: katalog arayüzde,
// eklenene kadar İngilizce arayüz bu metni "(TR)" işaretiyle gösterir.
func iisPoolHeadline(p Problem) string {
	host, pool, _ := ParseIISPoolID(p.ID)
	what := " havuzu durdu"
	if p.Metric == IISPoolCrashesMetric {
		what = " havuzu art arda çöküyor"
	}
	if host == IISPoolFleet {
		return pool + " havuzu " + trNum(p.Value) + " sunucuda durdu ya da çöküyor"
	}
	return subjectPrefix(host) + pool + what
}

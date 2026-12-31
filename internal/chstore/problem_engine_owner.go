package chstore

// problem_engine_owner.go — Problem motoru v2'nin satırları ve sahiplendiği
// eski aileler (docs/anomaly/problem-motoru-v2.md §5). `on` kipinin dokunduğu
// her yer bu iki yüklemden geçer.

import "strings"

// EngineProblemPrefix — v2 Problem satırının hem kimliği hem kuralı bununla
// başlar ("pm:<sınıf>").
const EngineProblemPrefix = "pm:"

// IsEngineProblem — SAF: satırı (kimliği ya da kuralı) v2 mi yazdı. Yaşam
// döngüsü yalnız motordadır: bayat süpürme ve yaşla yükseltme dokunmaz.
func IsEngineProblem(ruleOrID string) bool { return strings.HasPrefix(ruleOrID, EngineProblemPrefix) }

// engineOwnsExceptions — exception gruplarının kendi P1/P2 bildirimi ve P1 maili
// `on` kipinde kapansın mı. Operatörün son kararı bekleniyor (2026-12-31): kapalı,
// yani bugünkü gibi gider. Karar değişirse yalnız bu değer değişir.
var engineOwnsExceptions = false

// EngineOwnsRule — SAF: eski kuralı `on` kipinde v2 sahiplenir mi: kendi
// bildirimi düşer, Problems listesinin varsayılanında görünmez. Yalnız olayı v2'ye
// verilen aileler sayılır; ötekini susturmak arızayı bildirimsiz bırakırdı.
// Kullanıcı kuralı, ES log kuralı, watcher, hedefli kural, builtin-*, slo:* ve
// self-* hiç değişmez.
func EngineOwnsRule(ruleID string) bool {
	switch ruleID {
	case "exception-storm", "db-slow-stmt", RuleHostDisk, RuleHostService, RuleIISPool:
		return true
	}
	if strings.HasPrefix(ruleID, ExceptionGroupRulePrefix) {
		return engineOwnsExceptions
	}
	if IsMLLiveProblem(ruleID) {
		return true
	}
	for _, p := range engineOwnedPrefixes {
		if strings.HasPrefix(ruleID, p) {
			return true
		}
	}
	return false
}

var engineOwnedPrefixes = []string{
	"exception:",
	RuleDBHealthPrefix, RuleDBCapacityPrefix, "runtime:", "monitor:",
	RuleExtDownPrefix, RuleExtCapPrefix, RuleExtSeriesPrefix, RuleExtClusterPrefix,
}

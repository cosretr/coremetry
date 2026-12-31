package chstore

// problem_engine_row.go — Problem motoru v2'nin `on` kipinde yazdığı `pm:`
// satırının biçimi (docs/anomaly/problem-motoru-v2.md §4.1, §5). Yeni kolon yok:
// önceliği ve kapanış nedenini açıklamanın kendi satırları taşır; yazan da
// okuyan da bu dosyadır.
//
//	rule_id      "pm:<sınıf>"; kimlik "pm:<özet>:<başlangıç dakikası>"
//	rule_name    motorun düz cümlesi (başlık)
//	severity     P1 / P2 → critical, P3 → warning
//	description  başlık, kök neden, etkilenenler, "Öncelik P2: <gerekçe>",
//	             kapanınca "Kapandı: <neden>"

import "strings"

// pm: satırının sınıfları.
const (
	EngineClassUnavail  = "unavail"
	EngineClassError    = "error"
	EngineClassSlow     = "slow"
	EngineClassResource = "resource"
)

// Bildirimsiz kapanışlar: arıza bitmedi, satır bitti. ÇÖZÜLDÜ gitmez.
const (
	EngineClosedOff     = "motor kapatıldı"
	EngineClosedMerged  = "başka bir Problemle birleşti"
	EngineClosedDropped = "motorun tavanına takıldı, artık izlenmiyor"
)

const (
	enginePriorityMark = "Öncelik "
	engineClosedMark   = "Kapandı: "
)

// EngineSeverity — SAF: önceliğin satırdaki şiddeti. Eski motorun P1 ve P2
// satırları da critical'dır: kanal eşiği ve bakım penceresi aynı kalır.
func EngineSeverity(prio string) string {
	if prio == "P1" || prio == "P2" {
		return "critical"
	}
	return "warning"
}

// EnginePriorityLine — SAF: açıklamadaki öncelik satırı.
func EnginePriorityLine(prio, reason string) string {
	return enginePriorityMark + prio + ": " + strings.ReplaceAll(reason, "\n", " ")
}

// EngineClosedLine — SAF: açıklamadaki kapanış satırı.
func EngineClosedLine(reason string) string {
	return engineClosedMark + strings.ReplaceAll(reason, "\n", " ")
}

// engineProblemPriority — SAF: motorun verdiği öncelik aynen okunur; oran ve yaş
// merdiveni uygulanmaz. Satır okunamazsa şiddetten.
func engineProblemPriority(p Problem) (prio, reason string, ok bool) {
	if !IsEngineProblem(p.RuleID) {
		return "", "", false
	}
	for line := range strings.SplitSeq(p.Description, "\n") {
		rest, found := strings.CutPrefix(line, enginePriorityMark)
		if !found {
			continue
		}
		if prio, reason, found = strings.Cut(rest, ": "); found && (prio == "P1" || prio == "P2" || prio == "P3") {
			return prio, reason, true
		}
	}
	if p.Severity == "critical" {
		return "P2", "", true
	}
	return "P3", "", true
}

// EngineQuietClosed — SAF: kapanmış pm: satırı, arıza bittiği için mi kapandı
// (false) yoksa motorun kendi nedeniyle mi (true).
func EngineQuietClosed(p Problem) bool {
	if !IsEngineProblem(p.RuleID) || p.Status != "resolved" {
		return false
	}
	for line := range strings.SplitSeq(p.Description, "\n") {
		if why, ok := strings.CutPrefix(line, engineClosedMark); ok &&
			(why == EngineClosedOff || why == EngineClosedMerged || why == EngineClosedDropped) {
			return true
		}
	}
	return false
}

// engineCategory — SAF: ProblemCategory'nin pm: dalı.
func engineCategory(ruleID string) string {
	switch strings.TrimPrefix(ruleID, EngineProblemPrefix) {
	case EngineClassUnavail:
		return CategoryAvailability
	case EngineClassError:
		return CategoryError
	case EngineClassSlow:
		return CategorySlowdown
	case EngineClassResource:
		return CategoryResource
	}
	return CategoryCustom
}

// engineStdKind — SAF: classifyProblem'in pm: dalı. Güven kapıları uygulanmaz:
// teyidi ve bağları motor kurmuştur.
func engineStdKind(p Problem, k stdKindInfo) stdKindInfo {
	k.kind, k.dwell = "engine", "pass"
	switch strings.TrimPrefix(p.RuleID, EngineProblemPrefix) {
	case EngineClassUnavail:
		k.family = StdFamilyAvailability
	case EngineClassError:
		k.family = StdFamilyError
	case EngineClassSlow:
		k.family = StdFamilyLatency
	default:
		k.family = StdFamilyRuntime
	}
	return k
}

// engineImpactText — SAF: etki, açıklamanın "Etkilenen" satırından.
func engineImpactText(p Problem) string {
	for line := range strings.SplitSeq(p.Description, "\n") {
		if strings.HasPrefix(line, "Etkilenen: ") {
			return line
		}
	}
	return "başka bir varlık etkilenmiyor"
}

const engineEntityMark = "Varlık: "

// EngineEntityLine — SAF: kök varlığın kimliği; sık tekrar geçmişi bununla bağlanır.
func EngineEntityLine(entity string) string { return engineEntityMark + entity }

// EngineRowEntity — SAF: satırdaki kök varlık; yoksa "".
func EngineRowEntity(p Problem) string {
	for line := range strings.SplitSeq(p.Description, "\n") {
		if id, ok := strings.CutPrefix(line, engineEntityMark); ok {
			return id
		}
	}
	return ""
}

// EngineRowPriority — SAF: satırdaki öncelik.
func EngineRowPriority(p Problem) string {
	prio, _, _ := engineProblemPriority(p)
	return prio
}

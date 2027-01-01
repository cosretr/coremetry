package chstore

// alert_target_vm.go — VictoriaMetrics'teki HERHANGİ bir metriğe sabit eşikli
// kural (docs/DECISIONS.md 2026-12-29 "Herhangi bir metriğe alarm"). Tanım var
// olan alert_rules.target_json alanında yaşar; eşik, karşılaştırma, pencere,
// for ve bekleme (cooldown) kuralın kendi kolonlarındadır.
//
// Serbest PromQL YOK: ad + "=" / "!=" süzgeçleri + beş toplama. Sorguyu
// vmetrics/alert_rule.go kurar, kararı evaluator/vm_rule_state.go verir.
//
// Eski sürüm bu türü tanımaz: Target dolu olduğu için servis yoluna düşmez,
// evaluateTargetRule'un switch'inde karşılığı olmadığı için kural sessiz kalır.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	RuleTargetVMMetric = "vm_metric"
	// VMRuleMetric — bu türün AlertRule.Metric değeri ("log_query" / "watcher" emsali).
	VMRuleMetric = "vm_metric"
	// VMProblemMetricPrefix — Problem.Metric = "vm:<metrik adı>" (dış serilerin
	// "ext:" öneki emsali): operatörün metriği Coremetry'nin kendi metrik
	// adlarıyla (error_rate, p99_ms…) karışıp yanlış aile / birim almasın.
	VMProblemMetricPrefix = "vm:"

	VMNoDataKeep    = "keep"    // varsayılan: açık Problem açık kalır, yenisi açılmaz; yalnız bir grubu kaybolan 1 saat sonra kapanır (cluster'ı ölçülüyorsa)
	VMNoDataResolve = "resolve" // veri yoksa açık Problem kapanır

	VMRuleMaxFilters  = 10
	VMRuleMaxGroupBy  = 2
	VMRuleMinWindow   = 120  // sn; dakikada bir yazılan metrik her pencerede en az bir örnek taşısın
	VMRuleMaxWindow   = 3600 // sn
	vmRuleMaxDuration = 86400
	vmRuleMaxName     = 300
	vmRuleMaxValue    = 500
)

// VMRuleAggregations — desteklenen toplamalar.
var VMRuleAggregations = []string{"avg", "sum", "max", "min", "rate"}

// RuleMetricFilter — tek etiket süzgeci; Op "=" ya da "!=".
type RuleMetricFilter struct {
	Key   string `json:"key"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

var (
	vmRuleKeyRe      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.:/-]{0,199}$`)
	vmRuleKeyInvalid = regexp.MustCompile(`[^A-Za-z0-9_]`)
)

// cleanRuleText — SAF: boş değil, geçerli UTF-8, denetim karakteri yok.
func cleanRuleText(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= limit && utf8.ValidString(s) &&
		strings.IndexFunc(s, unicode.IsControl) < 0
}

// VMLabelName — SAF: süzgeç / gruplama adı → VictoriaMetrics etiketi. "resource."
// ve "span." öznitelliğin OTLP'deki yerini söyler, VM'de karşılığı yoktur: atılır.
// Sorgu (vmetrics promLabel) ve doğrulama AYNI dönüşümü kullanır; ayrı olsalardı
// sorgunun gördüğü ad doğrulanmamış olurdu.
func VMLabelName(k string) string {
	k = strings.TrimSpace(k)
	for _, p := range []string{"resource.", "span."} {
		if rest, ok := strings.CutPrefix(k, p); ok {
			k = rest
			break
		}
	}
	k = vmRuleKeyInvalid.ReplaceAllString(k, "_")
	if k != "" && k[0] >= '0' && k[0] <= '9' {
		k = "_" + k
	}
	return k
}

func checkVMRuleKey(field, k string) error {
	name := VMLabelName(k)
	if !vmRuleKeyRe.MatchString(k) || name == "" {
		return fmt.Errorf("target.%s: %q is not a valid label name", field, k)
	}
	if name == "__name__" {
		return fmt.Errorf("target.%s: use target.metricName instead of __name__", field)
	}
	return nil
}

// validateVMMetricTarget — SAF. Alan adları hata metninde geçer.
func validateVMMetricTarget(r AlertRule) error {
	t := r.Target
	switch {
	case r.Metric != VMRuleMetric:
		return fmt.Errorf("vm_metric target requires metric %q, got %q", VMRuleMetric, r.Metric)
	case r.LogQuery != "" || r.WatcherJSON != "":
		return fmt.Errorf("vm_metric target cannot be combined with logQuery or watcherJson")
	case strings.TrimSpace(r.Service) != "" || t.Service != "":
		return fmt.Errorf("service is not used by a vm_metric rule; add a service.name filter to target.metricFilters")
	case t.DBSystem != "" || t.DBName != "" || t.StmtHash != "" || t.Topic != "" || t.ClientID != "" || t.Route != "":
		return fmt.Errorf("vm_metric target carries fields of another target kind")
	case r.MinSamples != 0:
		return fmt.Errorf("minSamples is not supported by a vm_metric rule")
	case !cleanRuleText(t.MetricName, vmRuleMaxName) || t.MetricName != strings.TrimSpace(t.MetricName):
		return fmt.Errorf("target.metricName is required (max %d bytes, no control characters)", vmRuleMaxName)
	case !slices.Contains(VMRuleAggregations, t.Aggregation):
		return fmt.Errorf("target.aggregation must be one of %s, got %q", strings.Join(VMRuleAggregations, " | "), t.Aggregation)
	case !slices.Contains([]string{">", ">=", "<", "<="}, r.Comparator):
		return fmt.Errorf("comparator must be one of > | >= | < | <=, got %q", r.Comparator)
	case !slices.Contains([]string{"info", "warning", "critical"}, r.Severity):
		return fmt.Errorf("severity must be one of info | warning | critical, got %q", r.Severity)
	case r.WindowSec < VMRuleMinWindow || r.WindowSec > VMRuleMaxWindow:
		return fmt.Errorf("windowSec must be between %d and %d", VMRuleMinWindow, VMRuleMaxWindow)
	case r.ForSec > vmRuleMaxDuration || r.CooldownSec > vmRuleMaxDuration:
		return fmt.Errorf("forSec and cooldownSec must be at most %d", vmRuleMaxDuration)
	case t.NoData != "" && t.NoData != VMNoDataKeep && t.NoData != VMNoDataResolve:
		return fmt.Errorf("target.noData must be %s | %s, got %q", VMNoDataKeep, VMNoDataResolve, t.NoData)
	case len(t.MetricFilters) > VMRuleMaxFilters:
		return fmt.Errorf("target.metricFilters: at most %d filters", VMRuleMaxFilters)
	case len(t.GroupBy) > VMRuleMaxGroupBy:
		return fmt.Errorf("target.groupBy: at most %d labels", VMRuleMaxGroupBy)
	}
	narrowed := false
	for _, f := range t.MetricFilters {
		if err := checkVMRuleKey("metricFilters", f.Key); err != nil {
			return err
		}
		if f.Op != "=" && f.Op != "!=" {
			return fmt.Errorf("target.metricFilters: operator must be = or !=, got %q", f.Op)
		}
		if !cleanRuleText(f.Value, vmRuleMaxValue) {
			return fmt.Errorf("target.metricFilters: %q needs a value (max %d bytes, no control characters)", f.Key, vmRuleMaxValue)
		}
		narrowed = narrowed || f.Op == "="
	}
	seen := map[string]bool{}
	for _, g := range t.GroupBy {
		if err := checkVMRuleKey("groupBy", g); err != nil {
			return err
		}
		n := VMLabelName(g)
		if seen[n] {
			return fmt.Errorf("target.groupBy: %q is repeated", g)
		}
		seen[n] = true
	}
	// Kova serisi le sayısı kadar çoğalır: süzgeçsiz okunmaz (vmetrics kova koruması emsali).
	if strings.HasSuffix(t.MetricName, "_bucket") && !narrowed {
		return fmt.Errorf("a histogram bucket metric needs at least one = filter in target.metricFilters")
	}
	return nil
}

// ── Kararlı kimlik ──────────────────────────────────────────────────────────
//
// Problem.ID = "vmrule:<kural>:<imza>:<grup>:<açılış>". İlk üç parça kural +
// grubun kimliğidir (açık Problem bununla bulunur); açılış anı ayrı bölümlere
// ayrı satır verir, geçmiş ezilmez. İmza ölçülen ŞEYİN özetidir: metrik, süzgeç,
// toplama ya da gruplama değişince eski Problem'in grubu artık ölçülmez ve
// kapatılır. Eşik ve süreler imzaya girmez.

const vmProblemIDPrefix = "vmrule:"

func shortDigest(n int, parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))[:n]
}

// VMRuleSignature — SAF: kural tanımının özeti; süzgeç sırası önemsiz.
func VMRuleSignature(t RuleTarget) string {
	fs := make([]string, 0, len(t.MetricFilters))
	for _, f := range t.MetricFilters {
		fs = append(fs, shortDigest(64, f.Key, f.Op, f.Value))
	}
	slices.Sort(fs)
	return shortDigest(8, t.MetricName, t.Aggregation, strings.Join(fs, ","), shortDigest(64, t.GroupBy...))
}

// VMRuleGroupKey — SAF: imza + grup değerleri; ihlal damgalarının da anahtarı.
func VMRuleGroupKey(sig string, group []string) string { return sig + ":" + shortDigest(16, group...) }

// VMRuleProblemID — SAF.
func VMRuleProblemID(ruleID, groupKey string, startedNs int64) string {
	return vmProblemIDPrefix + shortDigest(10, ruleID) + ":" + groupKey + ":" + strconv.FormatInt(startedNs, 36)
}

// ParseVMRuleProblemID — SAF: Problem id'sinden grup anahtarı (imza:grup).
func ParseVMRuleProblemID(id string) (groupKey string, ok bool) {
	parts := strings.Split(id, ":")
	if len(parts) != 5 || parts[0]+":" != vmProblemIDPrefix {
		return "", false
	}
	return parts[2] + ":" + parts[3], true
}

// vmRuleGroupText — SAF: metrik kuralının grubu ("pod=x"), Problem açıklamasından
// (evaluator describeVMRule: "<ad> · k=v — <metrik> (…"). Aynı kuralın Problem'leri listede
// yalnız grupla ayrılır. Değeri zaten servis olan grup yinelenmez.
func vmRuleGroupText(p Problem) string {
	if _, ok := ParseVMRuleProblemID(p.ID); !ok {
		return ""
	}
	rest, ok := strings.CutPrefix(StripProblemHold(p.Description), p.RuleName+" · ")
	if !ok {
		return ""
	}
	groups, _, ok := strings.Cut(rest, " — "+strings.TrimPrefix(p.Metric, VMProblemMetricPrefix)+" (")
	if !ok {
		return ""
	}
	var keep []string
	for _, g := range strings.Split(groups, " · ") {
		if _, v, _ := strings.Cut(g, "="); p.Service == "" || v != p.Service {
			keep = append(keep, g)
		}
	}
	return strings.Join(keep, " · ")
}

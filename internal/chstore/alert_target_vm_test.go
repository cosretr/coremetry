package chstore

import (
	"strings"
	"testing"
)

func vmRule() AlertRule {
	return AlertRule{ID: "r1", Name: "Kuyruk", Metric: VMRuleMetric, Comparator: ">", Threshold: 0, WindowSec: 300, Severity: "warning",
		Target: &RuleTarget{Kind: RuleTargetVMMetric, MetricName: "queue_depth", Aggregation: "max",
			MetricFilters: []RuleMetricFilter{{"service.name", "=", "checkout"}, {"env", "!=", "test"}}, GroupBy: []string{"k8s.pod.name"}}}
}

func TestValidateVMMetricTarget(t *testing.T) {
	if err := ValidateRuleTarget(vmRule()); err != nil { // eşik 0 geçerli
		t.Fatalf("geçerli kural reddedildi: %v", err)
	}
	for _, c := range []struct {
		name string
		mut  func(*AlertRule)
		want string
	}{
		{"hedefsiz", func(r *AlertRule) { r.Target = nil }, "vm_metric target"},
		{"başka metrik", func(r *AlertRule) { r.Metric = "error_rate" }, "requires metric"},
		{"log sorgusuyla birlikte", func(r *AlertRule) { r.LogQuery = "x" }, "logQuery"},
		{"kural servisi", func(r *AlertRule) { r.Service = "a" }, "service.name filter"},
		{"başka türün alanı", func(r *AlertRule) { r.Target.Topic = "t" }, "another target kind"},
		{"minSamples", func(r *AlertRule) { r.MinSamples = 3 }, "minSamples"},
		{"ad yok", func(r *AlertRule) { r.Target.MetricName = "" }, "metricName"},
		{"adda satır sonu", func(r *AlertRule) { r.Target.MetricName = "a\nb" }, "metricName"},
		{"ad uzun", func(r *AlertRule) { r.Target.MetricName = strings.Repeat("a", 301) }, "metricName"},
		{"toplama", func(r *AlertRule) { r.Target.Aggregation = "p99" }, "aggregation"},
		{"karşılaştırma", func(r *AlertRule) { r.Comparator = "==" }, "comparator"},
		{"şiddet", func(r *AlertRule) { r.Severity = "P1" }, "severity"},
		{"pencere kısa", func(r *AlertRule) { r.WindowSec = 60 }, "windowSec"},
		{"pencere uzun", func(r *AlertRule) { r.WindowSec = 7200 }, "windowSec"},
		{"for uzun", func(r *AlertRule) { r.ForSec = 90000 }, "forSec"},
		{"noData", func(r *AlertRule) { r.Target.NoData = "alert" }, "noData"},
		{"süzgeç sayısı", func(r *AlertRule) { r.Target.MetricFilters = make([]RuleMetricFilter, 11) }, "at most 10"},
		{"regex süzgeç", func(r *AlertRule) { r.Target.MetricFilters[0].Op = "=~" }, "operator"},
		{"boş değer", func(r *AlertRule) { r.Target.MetricFilters[0].Value = "" }, "needs a value"},
		{"etiket kaçışı", func(r *AlertRule) { r.Target.MetricFilters[0].Key = `a="x"} or b{c` }, "valid label"},
		{"__name__ süzgeci", func(r *AlertRule) { r.Target.MetricFilters[0].Key = "__name__" }, "metricName"},
		{"grup sayısı", func(r *AlertRule) { r.Target.GroupBy = []string{"a", "b", "c"} }, "at most 2"},
		{"aynı grup iki yazımla", func(r *AlertRule) { r.Target.GroupBy = []string{"pod.name", "pod_name"} }, "repeated"},
		{"önekten sonra boş süzgeç adı", func(r *AlertRule) { r.Target.MetricFilters[0].Key = "resource." }, "valid label"},
		{"önekten sonra boş grup adı", func(r *AlertRule) { r.Target.GroupBy = []string{"span."} }, "valid label"},
		{"önekli __name__", func(r *AlertRule) {
			r.Target.MetricFilters = []RuleMetricFilter{{"resource.__name__", "=", "a_bucket"}}
		}, "metricName"},
		{"aynı grup önekli ve öneksiz", func(r *AlertRule) { r.Target.GroupBy = []string{"resource.pod", "pod"} }, "repeated"},
		{"süzgeçsiz kova", func(r *AlertRule) {
			r.Target.MetricName, r.Target.MetricFilters = "x_bucket", []RuleMetricFilter{{"le", "!=", "1"}}
		}, "bucket"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := vmRule()
			c.mut(&r)
			if err := ValidateRuleTarget(r); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("beklenen %q, gelen %v", c.want, err)
			}
		})
	}
}

// Eski hedeflerin saklanan metni bayt bayt aynı; yeni tür gidip gelir; bu
// sürümün tanımadığı tür de çözülür (çökmez) ve reddedilir.
func TestRuleTargetStorageCompat(t *testing.T) {
	for want, in := range map[string]RuleTarget{
		`{"kind":"db_statement","dbSystem":"oracle","stmtHash":"42"}`:              {Kind: RuleTargetDBStatement, DBSystem: "oracle", StmtHash: "42"},
		`{"kind":"kafka_client","service":"loan-svc","topic":"orders"}`:            {Kind: RuleTargetKafkaClient, Service: "loan-svc", Topic: "orders"},
		`{"kind":"http_route","service":"checkout","route":"/api/pay/{id}"}`:       {Kind: RuleTargetHTTPRoute, Service: "checkout", Route: "/api/pay/{id}"},
		`{"kind":"vm_metric","metricName":"up","aggregation":"min"}`:               {Kind: RuleTargetVMMetric, MetricName: "up", Aggregation: "min"},
		`{"kind":"vm_metric","metricName":"q","groupBy":["a"],"noData":"resolve"}`: {Kind: RuleTargetVMMetric, MetricName: "q", GroupBy: []string{"a"}, NoData: VMNoDataResolve},
	} {
		if got := encodeRuleTarget(&in); got != want {
			t.Errorf("saklanan metin\n got %s\nwant %s", got, want)
		}
		if back := decodeRuleTarget(want); back == nil || encodeRuleTarget(back) != want {
			t.Errorf("gidip gelmedi: %s", want)
		}
	}
	future := decodeRuleTarget(`{"kind":"yarin","metricName":"x","yeniAlan":{"a":1}}`)
	if future == nil || ValidateRuleTarget(AlertRule{Metric: "x", Target: future}) == nil {
		t.Fatalf("bilinmeyen tür çözülüp reddedilmeliydi: %+v", future)
	}
}

func TestVMRuleIdentity(t *testing.T) {
	base := *vmRule().Target
	sig := VMRuleSignature(base)
	swapped := base
	swapped.MetricFilters = []RuleMetricFilter{base.MetricFilters[1], base.MetricFilters[0]}
	swapped.NoData = VMNoDataResolve
	if VMRuleSignature(swapped) != sig {
		t.Error("süzgeç sırası ve noData imzayı değiştirmemeli")
	}
	for name, mut := range map[string]func(*RuleTarget){
		"metrik":   func(x *RuleTarget) { x.MetricName = "other" },
		"toplama":  func(x *RuleTarget) { x.Aggregation = "avg" },
		"süzgeç":   func(x *RuleTarget) { x.MetricFilters = x.MetricFilters[:1] },
		"gruplama": func(x *RuleTarget) { x.GroupBy = nil },
	} {
		x := base
		mut(&x)
		if VMRuleSignature(x) == sig {
			t.Errorf("%s değişince imza değişmeli", name)
		}
	}
	if VMRuleGroupKey(sig, []string{"ab", "c"}) == VMRuleGroupKey(sig, []string{"a", "bc"}) {
		t.Error("grup değerleri birbirine karışıyor")
	}
	key := VMRuleGroupKey(sig, []string{"pod-1"})
	if got, ok := ParseVMRuleProblemID(VMRuleProblemID("kural:1/x", key, 1_700_000_000_000_000_000)); !ok || got != key {
		t.Fatalf("id çözülemedi: %q %v", got, ok)
	}
	for _, id := range []string{"", "abc123", "iis-pool:h:p", "vmrule:x"} {
		if _, ok := ParseVMRuleProblemID(id); ok {
			t.Errorf("%q bu türün id'si değil", id)
		}
	}
}

// Metrik adı "latency" / "error" geçse de birim ve aile tahmin edilmez.
func TestVMRuleProblemIsNotGuessed(t *testing.T) {
	p := Problem{RuleID: "r1", RuleName: "Yavaş", Metric: "vm:http_error_latency_p99_seconds", Value: 3, Threshold: 2}
	if k := classifyProblem(p); k.family != StdFamilyRule || k.kind != "rule.user" || k.source != StdSourceVM || k.traffic {
		t.Fatalf("sınıf: %+v", k)
	}
	if u := guessRuleUnit(p.Metric); u != "" {
		t.Fatalf("birim uyduruldu: %q", u)
	}
	if c := ProblemCategory(p); c != CategoryCustom {
		t.Fatalf("kategori: %s", c)
	}
	p.Metric = "http_p99_ms" // eski kurallar aynı
	if k := classifyProblem(p); k.family != StdFamilyLatency || guessRuleUnit(p.Metric) != "ms" {
		t.Fatalf("eski kuralın sınıfı değişti: %+v", k)
	}
}

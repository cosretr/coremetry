package chstore

// problem_standard_cputhrottle_test.go — CPU throttle dedektörü (dilim 1 +
// dilim 2 Problem kipi) sözleşmesi: öncelik (P3; ≥ %90 2 saat → P2; asla P1),
// kip (boş / tanınmayan → problem, signal korunur), cümle + İngilizce anahtar.
// Ad / cluster değerleri uydurmadır.

import (
	"strings"
	"testing"
)

func TestCPUThrottlePriority(t *testing.T) {
	cases := []struct {
		high int
		want string
	}{
		{-5, "P3"}, {0, "P3"}, {CPUThrottleHighMinMinutes - 1, "P3"},
		{CPUThrottleHighMinMinutes, "P2"}, {CPUThrottleHighWindowMin, "P2"}, {1 << 20, "P2"},
	}
	for _, c := range cases {
		p, why, msg := CPUThrottlePriority(c.high)
		if p != c.want || why == "" || msg == nil || !strings.HasPrefix(msg.K, "prio.cpuThrottle") {
			t.Errorf("high=%d → %s %q %+v, istenen %s", c.high, p, why, msg, c.want)
		}
		if p == "P1" {
			t.Errorf("asla P1: high=%d", c.high)
		}
	}
	if _, why, _ := CPUThrottlePriority(105); why != "throttle oranı son 120 dakikanın 105 dakikasında %90 ve üstü" {
		t.Errorf("P2 gerekçesi %q", why)
	}
}

func TestNormalizeMLCPUThrottle(t *testing.T) {
	// dilim 2 (operatör onayı 2026-12-18): alan yok / boş → problem
	if c := NormalizeMLCPUThrottle(MLCPUThrottleSettings{}); c != DefaultMLCPUThrottle() || c.Mode != CPUThrottleModeProblem || c.EvalEveryMin != 15 || !c.ProblemMode() {
		t.Errorf("varsayılan %+v", c)
	}
	// açıkça seçilmiş yalnız-sinyal kalır
	if c := NormalizeMLCPUThrottle(MLCPUThrottleSettings{Mode: "signal_only", EvalEveryMin: 1}); c.Mode != CPUThrottleModeSignal || c.EvalEveryMin != 15 || c.ProblemMode() || c.ModeLabel() != "signal" {
		t.Errorf("signal_only korunmalı: %+v", c)
	}
	// dilim 1'in zorla yazdığı "signal" operatör seçimi değildir → problem;
	// tanınmayan değer → problem
	for _, m := range []string{"signal", "problem", "garbage", "SIGNAL", " signal"} {
		if c := NormalizeMLCPUThrottle(MLCPUThrottleSettings{Mode: m}); c.Mode != CPUThrottleModeProblem || !c.ProblemMode() {
			t.Errorf("%q → problem olmalı: %+v", m, c)
		}
	}
	if c := NormalizeMLCPUThrottle(MLCPUThrottleSettings{EvalEveryMin: 30}); c.EvalEveryMin != 30 {
		t.Errorf("geçerli aralık korunur: %+v", c)
	}
	if NormalizeMLConfig(MLConfig{}).CPUThrottle != DefaultMLCPUThrottle() || !MLDetectorDefaultOn(MLDetPodCPUThrottle) ||
		MLDetectorSignal(MLDetPodCPUThrottle) != MLSignalMetric {
		t.Error("MLConfig bağlantısı")
	}
}

func TestMLPodCPUThrottleSentence(t *testing.T) {
	base := CPUThrottleFacts{Pod: "cart-7f9c-a1", Container: "app", Service: "cart-api", Namespace: "shop", Cluster: "test-cluster",
		RatioPct: 87.4, OverMin: 27}
	cases := []struct {
		sinceMin int
		atLeast  bool
		want     string
		key      string
		durSec   float64
	}{
		{45, false, "cart-7f9c-a1: app container'ı CPU limitine takılıyor — throttle oranı şu an %87; son 30 dakikanın 27 dakikasında %50 ve üstü, 45 dakikadır sürüyor (servis cart-api, namespace shop, cluster test-cluster).",
			"h.mlCPUThrottle", 2700},
		{150, false, "cart-7f9c-a1: app container'ı CPU limitine takılıyor — throttle oranı şu an %87; son 30 dakikanın 27 dakikasında %50 ve üstü, 2,5 saattir sürüyor (servis cart-api, namespace shop, cluster test-cluster).",
			"h.mlCPUThrottle", 9000},
		{180, true, "cart-7f9c-a1: app container'ı CPU limitine takılıyor — throttle oranı şu an %87; son 30 dakikanın 27 dakikasında %50 ve üstü, en az 3 saattir sürüyor (servis cart-api, namespace shop, cluster test-cluster).",
			"h.mlCPUThrottleAtLeast", 10800},
	}
	for _, c := range cases {
		f := base
		f.SinceMin, f.SinceAtLeast = c.sinceMin, c.atLeast
		got := MLPodCPUThrottleSentence(f)
		if got != c.want {
			t.Errorf("cümle\n got %q\nwant %q", got, c.want)
		}
		m := mlCPUThrottleMsg(got)
		if m == nil || m.K != c.key || m.A["pod"] != "cart-7f9c-a1" || m.A["ctr"] != "app" || m.A["ratioPct"] != 87.0 || m.A["n"] != 27 ||
			m.A["durSec"] != c.durSec || m.A["svc"] != "cart-api" || m.A["ns"] != "shop" || m.A["cl"] != "test-cluster" {
			t.Errorf("anahtar %+v", m)
		}
		if pm := mlPromotedMsg(got); pm == nil || pm.K != c.key {
			t.Errorf("manşet okuyucusu cümleyi tanımalı: %+v", pm)
		}
		if CPUThrottleMsg(f) == nil || CPUThrottleMsg(f).K != c.key {
			t.Errorf("CPUThrottleMsg %+v", CPUThrottleMsg(f))
		}
	}
	if mlCPUThrottleMsg("serbest metin") != nil {
		t.Error("serbest metin anahtar almaz")
	}
}

// Problem önceliği (dilim 2): computePriorityMsg kendi dalından okur —
// Value = son 120 dakikada ≥ %90 dakika, Threshold = 100 (oran şiddetle
// büyür); 99 → P3, 100 → P2; asla P1
// (kritik şiddet ve büyük oran merdiveni de P1 yapmaz).
func TestCPUThrottleProblemPriority(t *testing.T) {
	cfg := DefaultProblemPriority()
	now := int64(1_800_000_000) * 1e9
	for _, c := range []struct {
		high float64
		want string
	}{{0, "P3"}, {99, "P3"}, {100, "P2"}, {120, "P2"}} {
		p := Problem{RuleID: MLSvcRulePrefix + "checkout", Severity: "critical", Service: "checkout", Metric: MLCPUThrottleMetric,
			Value: c.high, Threshold: CPUThrottleHighMinMinutes, Status: "open", StartedAt: now - int64(48*3600)*1e9}
		got, why, msg := computePriorityMsg(p, now, cfg)
		want, wwhy, _ := CPUThrottlePriority(int(c.high))
		if got != c.want || got != want || why != wwhy || msg == nil {
			t.Errorf("high=%v: %s %q (beklenen %s)", c.high, got, why, c.want)
		}
	}
	// ölçü başka ya da kural öneki yoksa dal devreye girmez
	if _, _, _, ok := cpuThrottleProblemPriority(Problem{RuleID: "anomaly:x", Metric: MLCPUThrottleMetric}); ok {
		t.Error("önek yokken dal girmemeli")
	}
	// etki: doğrulanmadı (Value dakika sayısı, yüzde değil)
	std := StandardizeProblem(Problem{RuleID: MLSvcRulePrefix + "checkout", Severity: "critical", Service: "checkout", Metric: MLCPUThrottleMetric,
		Value: 40, Threshold: CPUThrottleHighMinMinutes, Status: "open", StartedAt: now}, StdFacts{})
	if std.Impact.Known || std.Impact.Primary.Text != StdImpactUnverified || std.Impact.Primary.Unit == "%" {
		t.Errorf("etki %+v", std.Impact)
	}
}

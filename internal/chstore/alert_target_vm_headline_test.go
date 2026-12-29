package chstore

import "testing"

// Aynı metrik kuralının iki pod için açtığı Problem listede aynı başlıkla görünüyordu.
func TestVMRuleHeadlineNamesGroup(t *testing.T) {
	const id = "vmrule:0a6bba3da9:aa646a1a:8c07ef9e845f8db5:dnxkjbfta9j4"
	const tail = " — queue_depth (ortalama) 95, eşik > 90, 120 sn pencere"
	for _, c := range []struct{ name, id, service, desc, want string }{
		{"pod", id, "", "Kuyruk · pod=a-1" + tail, "pod=a-1: kural ihlali — Kuyruk"},
		{"iki grup", id, "", "Kuyruk · cluster=c1 · pod=a-1" + tail, "cluster=c1 · pod=a-1: kural ihlali — Kuyruk"},
		{"servis yinelenmez", id, "odeme", "Kuyruk · service_name=odeme" + tail, "odeme: kural ihlali — Kuyruk"},
		{"servis + pod", id, "odeme", "Kuyruk · service_name=odeme · pod=a-1" + tail, "odeme · pod=a-1: kural ihlali — Kuyruk"},
		{"grupsuz", id, "", "Kuyruk" + tail, "kural ihlali — Kuyruk"},
		{"başka kural", "alert:1:odeme", "odeme", "Kuyruk · pod=a-1" + tail, "odeme: kural ihlali — Kuyruk"},
	} {
		got := StandardizeProblem(Problem{ID: c.id, RuleID: "r1", RuleName: "Kuyruk", Service: c.service, Metric: "vm:queue_depth", Description: c.desc}, StdFacts{}).Headline
		if got != c.want {
			t.Errorf("%s: %q, beklenen %q", c.name, got, c.want)
		}
	}
}

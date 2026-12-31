package chstore

import "testing"

// §5 tablosu: `on` kipinde hangi eski aile v2'nindir.
func TestEngineOwnsRule(t *testing.T) {
	for rule, want := range map[string]bool{
		"anomaly-auto:svc:orders": true, "anomaly-auto:group:x": true,
		"exception-storm": true, "exception:shared-dependency": true, "exception:fatal-infrastructure:orders": true,
		"db-health:a@b/c": true, "db-capacity:tablespace": true, "db-slow-stmt": true, "runtime:jvm-gc": true, "monitor:site": true,
		"anomaly:ext-down:ext:src": true, "anomaly:ext-cap:src": true, "anomaly:ext:src/a:ext:error_count": true, "anomaly-cluster:ext:src/a": true,
		RuleHostDisk: true, RuleHostService: true, RuleIISPool: true,

		// Hiç değişmeyenler.
		"": false, "my-rule": false, "builtin-http-p99-5s": false, "slo:orders:burn": false, "self-ingest-stall": false, "self-disk-eta": false,
		"incident:1": false, "watcher-1": false,
		"exception-group:ab": false, // operatör kararı 2026-12-31: bugünkü gibi bildirir
		// v2'ye verilmeyen aileler: susturulsa arıza bildirimsiz kalırdı.
		"anomaly:orders:error_rate": false, "anomaly-cluster:orders": false, "svc-slowdown:orders": false,
		"anomaly-auto:fp": false, "anomaly-auto:subject:x": false,
		"pm:error": false,
	} {
		if got := EngineOwnsRule(rule); got != want {
			t.Errorf("%q: %v", rule, got)
		}
	}
	if !IsEngineProblem("pm:1a:2") || IsEngineProblem("anomaly:pm:x") || IsEngineProblem("") {
		t.Error("IsEngineProblem")
	}
}

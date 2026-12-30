package chstore

import (
	"strings"
	"testing"
)

// Durum tablosu FINAL ile okunur; host başına tek satır, tavanlı, süre sınırlı;
// pod içindeki ajan (host.name = pod adı) sunucu sayılmaz.
func TestOpampHostOSSQLShape(t *testing.T) {
	for _, want := range []string{"FROM opamp_agents FINAL", "host_name != ''", "k8s_pod = ''", "forgotten = 0",
		"'non_identifying', 'os.description'", "GROUP BY host_name",
		// İşletim sistemi son kayıttan, sürüm yalnız ajanın kendi kaydından.
		"argMax(description_json, last_seen)", "argMaxIf(service_version, last_seen, agent_kind = 'windows-agent')", "LIMIT 5000", "max_execution_time = 5"} {
		if !strings.Contains(opampHostOSSQL, want) {
			t.Errorf("%q yok:\n%s", want, opampHostOSSQL)
		}
	}
}

func TestAgentVersionText(t *testing.T) {
	for in, want := range map[string]string{"v1.0.26": "1.0.26", "1.0.26": "1.0.26", " v1.0.26 ": "1.0.26", "dev": "dev", "v": "v", "vnext": "vnext", "": ""} {
		if got := agentVersionText(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestHostOSHasOS(t *testing.T) {
	for _, tc := range []struct {
		h    HostOS
		want bool
	}{{HostOS{Type: "windows"}, true}, {HostOS{Text: "Windows Server 2022"}, true}, {HostOS{Host: "a", AgentVersion: "1.0.26"}, false}} {
		if tc.h.HasOS() != tc.want {
			t.Errorf("%+v: want %v", tc.h, tc.want)
		}
	}
}

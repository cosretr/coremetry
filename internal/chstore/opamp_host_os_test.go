package chstore

import (
	"strings"
	"testing"
)

// Durum tablosu FINAL ile okunur; host başına tek satır, tavanlı, süre sınırlı;
// pod içindeki ajan (host.name = pod adı) sunucu sayılmaz.
func TestOpampHostOSSQLShape(t *testing.T) {
	for _, want := range []string{"FROM opamp_agents FINAL", "host_name != ''", "k8s_pod = ''", "forgotten = 0",
		"'non_identifying', 'os.description'", "LIMIT 1 BY host_name", "LIMIT 5000", "max_execution_time = 5"} {
		if !strings.Contains(opampHostOSSQL, want) {
			t.Errorf("%q yok:\n%s", want, opampHostOSSQL)
		}
	}
}

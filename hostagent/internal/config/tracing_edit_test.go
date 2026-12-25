package config

import (
	"strings"
	"testing"
)

const editBase = `# our server
gateway:
  endpoint: gw.example.internal:4317   # the central one
environment: prep
`

func TestSetTracing(t *testing.T) {
	names := func(n ...string) Tracing { return Tracing{Pools: PoolChoice{Names: n}} }
	cases := []struct {
		name, src string
		want      Tracing
		out       string
	}{
		{"no block yet", editBase, names("OrdersPool", "Payments Api", "2024", "true", "a: b # c"),
			editBase + "\n" + tracingHeader + `tracing:
  iis_pools:
    - OrdersPool
    - Payments Api
    - "2024"
    - "true"
    - 'a: b # c'
`},
		{"no newline at the end", strings.TrimSuffix(editBase, "\n"), Tracing{Pools: PoolChoice{All: true}},
			editBase + "\n" + tracingHeader + "tracing:\n  iis_pools: all\n"},
		{"none", editBase, Tracing{}, editBase + "\n" + tracingHeader + "tracing:\n  iis_pools: []\n"},
		{"a name", editBase, Tracing{Pools: PoolChoice{Names: []string{"OrdersPool"}}, ServiceNames: map[string]string{"OrdersPool": "siparis"}},
			editBase + "\n" + tracingHeader + "tracing:\n  iis_pools:\n    - OrdersPool\n  service_names:\n    OrdersPool: siparis\n"},
		{"comments and order stay", editBase + `
# pools of the web team
tracing:   # ask the web team first
  # the important one
  iis_pools: [ordersPool, OldPool]
  service_names:
    OldPool: old
    OrdersPool: orders   # agreed in March

# opamp:                 # later
#   endpoint: https://x
log_dir: 'E:\Logs'       # big disk
`, Tracing{Pools: PoolChoice{Names: []string{"OrdersPool", "NewPool"}}, ServiceNames: map[string]string{"OrdersPool": "orders", "NewPool": "new"}},
			editBase + `
# pools of the web team
tracing: # ask the web team first
  # the important one
  iis_pools: [ordersPool, NewPool]
  service_names:
    OrdersPool: orders # agreed in March
    NewPool: new

# opamp:                 # later
#   endpoint: https://x
log_dir: 'E:\Logs'       # big disk
`},
		{"last in the file", editBase + "tracing:\n  iis_pools: all\n\n# the end\n", names("A"), editBase + "tracing:\n  iis_pools:\n    - A\n\n# the end\n"},
		{"empty key", editBase + "tracing:\nservice_namespace: x\n", names("A"), editBase + "tracing:\n  iis_pools:\n    - A\nservice_namespace: x\n"},
		{"braces over lines", editBase + "tracing: {iis_pools: [A,\nB]}\nservice_namespace: x\n", names("B"), editBase + "tracing: {iis_pools: [B]}\nservice_namespace: x\n"},
	}
	for _, c := range cases {
		for _, nl := range []string{"\n", "\r\n"} {
			got, err := SetTracing([]byte(strings.ReplaceAll(c.src, "\n", nl)), c.want)
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
				continue
			}
			if want := strings.ReplaceAll(c.out, "\n", nl); string(got) != want {
				t.Errorf("%s (%q):\n%s\nwant\n%s", c.name, nl, got, want)
			}
			again, err := SetTracing(got, c.want)
			if err != nil || string(again) != string(got) {
				t.Errorf("%s: a second time changes it: %v\n%s", c.name, err, again)
			}
		}
	}
}

// What cannot be changed without touching something else is refused.
func TestSetTracingRefuses(t *testing.T) {
	for name, src := range map[string]string{
		"not valid":        "gateway: 1\n",
		"in braces":        `{gateway: {endpoint: "gw.example.internal:4317"}, environment: prep, tracing: {iis_pools: [A]}, service_namespace: x}`,
		"braces, no block": `{gateway: {endpoint: "gw.example.internal:4317"}, environment: prep}`,
		"indented":         "  gateway:\n    endpoint: gw.example.internal:4317\n  environment: prep\n",
	} {
		if out, err := SetTracing([]byte(src), Tracing{Pools: PoolChoice{Names: []string{"B"}}}); err == nil {
			t.Errorf("%s: accepted:\n%s", name, out)
		}
	}
	if _, err := SetTracing([]byte(editBase), Tracing{Pools: PoolChoice{Names: []string{"A", "a"}}}); err == nil {
		t.Error("a pool twice")
	}
	if _, err := SetTracing([]byte(editBase), Tracing{ServiceNames: map[string]string{"A": "a b"}}); err == nil {
		t.Error("a bad name")
	}
}

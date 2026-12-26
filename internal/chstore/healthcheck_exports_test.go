package chstore

import "testing"

func TestParseDistributedShardKey(t *testing.T) {
	cases := map[string]string{
		"Distributed('c1', 'db', 'spans_local', cityHash64(service_name))":                                "cityHash64(service_name)",
		"Distributed('c1', 'db', 'spans_local', cityHash64(trace_id, toString(x)), 'pol') SETTINGS a = 1": "cityHash64(trace_id, toString(x))",
		"Distributed(`c,1`, 'd)b', 'spans_local', rand())":                                                "rand()",
		"Distributed('c1', 'db', 'spans_local')":                                                          "",
		"ReplicatedMergeTree('/x/{shard}', '{replica}') ORDER BY (a, b)":                                  "",
	}
	for in, want := range cases {
		if got := ParseDistributedShardKey(in); got != want {
			t.Errorf("%s → %q, beklenen %q", in, got, want)
		}
	}
}

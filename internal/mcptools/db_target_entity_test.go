package mcptools

import "testing"

// resolve_entity "redis@redis" veriyor, get_db_health aynı ada "böyle bir
// veritabanı yok" diyordu.
func TestMatchDBTargetsTakesEntityName(t *testing.T) {
	rows := []DBHealthRow{{System: "redis", Instance: "redis"}, {System: "oracle", Instance: "CORE", DBName: "ops@core"}}
	for raw, want := range map[string]string{"redis@redis": "redis://redis", "db:redis@redis": "redis://redis", "ops@core": "oracle://CORE/ops@core"} {
		got := MatchDBTargets(rows, raw)
		if len(got) != 1 || got[0].String() != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
	if got := MatchDBTargets(rows, "mysql@redis"); len(got) != 0 {
		t.Errorf("başka sistem eşleşti: %v", got)
	}
}

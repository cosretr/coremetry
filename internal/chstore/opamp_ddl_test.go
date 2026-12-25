// OpAMP dilim 1a — altı tablonun DDL sözleşmesi (docs/agent/opamp-server-design.md
// K5): `tables` diliminde satır içi, motor ve ORDER BY = dedup anahtarı, RMT'de
// PARTITION yok (P1), olay tablosunda TTL tek sabitten.
package chstore

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func TestOpampTablesDDL(t *testing.T) {
	want := map[string]struct {
		engine, orderBy string
		partition       bool
	}{
		"opamp_agents":       {"ReplacingMergeTree(version)", "instance_uid", false},
		"opamp_agent_events": {"MergeTree", "(instance_uid, time)", true},
		"opamp_config_blobs": {"ReplacingMergeTree(version)", "hash", false},
		"opamp_agent_tokens": {"ReplacingMergeTree(version)", "id", false},

		"opamp_config_layers":    {"ReplacingMergeTree(version)", "layer_id", false},
		"opamp_config_revisions": {"MergeTree", "(layer_id, revision)", false},
	}
	all := append(append([]string{}, OpampTables...), OpampConfigTables...)
	if len(want) != len(all) {
		t.Fatalf("OpampTables + OpampConfigTables %d tablo, test %d", len(all), len(want))
	}
	found := map[string]string{}
	for _, stmt := range migrateDDLSlice(t, "tables") {
		m := createTableRe.FindStringSubmatch(stmt)
		if m != nil && strings.HasPrefix(m[1], "opamp_") {
			found[m[1]] = stmt
		}
	}
	ws := regexp.MustCompile(`\s+`)
	for _, name := range all {
		w, ok := want[name]
		if !ok {
			t.Fatalf("%s test tablosunda yok", name)
		}
		stmt, ok := found[name]
		if !ok {
			t.Errorf("%s `tables` diliminde satır içi CREATE olarak yok", name)
			continue
		}
		flat := ws.ReplaceAllString(stmt, " ")
		if !strings.Contains(flat, "ENGINE = "+w.engine+" ") {
			t.Errorf("%s motoru %s değil", name, w.engine)
		}
		if !strings.Contains(flat, "ORDER BY "+w.orderBy) {
			t.Errorf("%s ORDER BY %s değil", name, w.orderBy)
		}
		if got := strings.Contains(flat, "PARTITION BY"); got != w.partition {
			t.Errorf("%s PARTITION BY var=%v, istenen %v", name, got, w.partition)
		}
	}
}

// TTL tek sabitten gelir; DDL dize sabitinde sayı değil yer tutucu durur.
func TestOpampEventTTLFromConstant(t *testing.T) {
	if OpampEventRetentionDays != 90 {
		t.Fatalf("karar 7: 90 gün, sabit %d", OpampEventRetentionDays)
	}
	for _, stmt := range migrateDDLSlice(t, "tables") {
		if !strings.Contains(stmt, "opamp_agent_events") {
			continue
		}
		if !strings.Contains(stmt, "INTERVAL %d DAY") {
			t.Fatal("opamp_agent_events TTL'i OpampEventRetentionDays'ten gelmeli")
		}
		got := fmt.Sprintf(stmt, OpampEventRetentionDays)
		if !strings.Contains(got, "INTERVAL 90 DAY") {
			t.Fatalf("TTL çözümü: %s", got)
		}
		return
	}
	t.Fatal("opamp_agent_events DDL'i bulunamadı")
}

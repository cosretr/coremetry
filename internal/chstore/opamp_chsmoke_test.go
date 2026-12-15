//go:build chsmoke

// OpAMP dilim 1a — dört tablo gerçek ClickHouse'ta boot DDL'iyle kuruluyor
// ve probe onları görüyor; olay tablosunun TTL'i sabitten geliyor.
package chstore

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestCHSmokeOpampTables(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	ok, err := st.OpampTablesReady(ctx)
	if err != nil || !ok {
		t.Fatalf("OpampTablesReady = %v, %v", ok, err)
	}
	var ddl string
	if err := st.conn.QueryRow(ctx, "SHOW CREATE TABLE opamp_agent_events").Scan(&ddl); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ddl, fmt.Sprintf("toIntervalDay(%d)", OpampEventRetentionDays)) {
		t.Fatalf("TTL sabitten gelmedi:\n%s", ddl)
	}
}

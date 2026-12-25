//go:build chsmoke

// OpAMP dilim 2a — konfig tabloları gerçek ClickHouse'ta: katman tam satır
// değişimi, değişmez revizyon geçmişi, gövde okuması.
package chstore

import (
	"context"
	"testing"
	"time"
)

func TestCHSmokeOpampConfig(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	if ok, err := st.OpampConfigTablesReady(ctx); err != nil || !ok {
		t.Fatalf("OpampConfigTablesReady = %v, %v", ok, err)
	}
	for _, tb := range append([]string{"opamp_agent_events"}, OpampConfigTables...) {
		if err := st.conn.Exec(ctx, "TRUNCATE TABLE "+tb); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	l := OpampConfigLayer{ID: "l1", Name: "test", Scope: "env", SelectorJSON: `{"env":"test"}`, FileKey: "20-env-test.yaml",
		UpdatedBy: "a@example.invalid", UpdatedAt: now, PendingJSON: `{"id":"p1"}`}
	if err := st.WriteOpampConfigLayer(ctx, l); err != nil {
		t.Fatal(err)
	}
	if got, err := st.ListOpampConfigLayers(ctx, true); err != nil || len(got) != 0 {
		t.Fatalf("onay bekleyen katman yayında göründü: %+v %v", got, err)
	}
	if err := st.InsertOpampBlobs(ctx, []OpampConfigBlob{{Hash: "h1", ContentType: "x", Body: "agent: on\n"}, {Hash: "h2", Body: "agent: off\n"}}); err != nil {
		t.Fatal(err)
	}
	for i, h := range []string{"h1", "h2", "h1"} {
		r := OpampConfigRevision{LayerID: "l1", Revision: uint32(i + 1), Action: "publish", BodyHash: h, Author: "a@example.invalid", CreatedAt: now}
		if i == 2 {
			r.Action, r.SourceRev, r.ApprovedBy = "rollback", 1, "b@example.invalid"
		}
		if err := st.InsertOpampConfigRevision(ctx, r); err != nil {
			t.Fatal(err)
		}
		l.Revision, l.BodyHash, l.Active, l.PendingJSON, l.LastAction = r.Revision, h, true, "", r.Action
		if err := st.WriteOpampConfigLayer(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	got, ok, err := st.GetOpampConfigLayer(ctx, "l1")
	if err != nil || !ok || got.Revision != 3 || got.BodyHash != "h1" || !got.Active || got.PendingJSON != "" || got.LastAction != "rollback" || !got.UpdatedAt.Equal(now) {
		t.Fatalf("katman = %+v %v %v", got, ok, err)
	}
	if _, ok, err := st.GetOpampConfigLayer(ctx, "yok"); ok || err != nil {
		t.Fatalf("olmayan katman: %v %v", ok, err)
	}
	if all, err := st.ListOpampConfigLayers(ctx, true); err != nil || len(all) != 1 {
		t.Fatalf("yayındaki katmanlar = %+v %v", all, err)
	}
	revs, err := st.ListOpampConfigRevisions(ctx, "l1")
	if err != nil || len(revs) != 3 || revs[0].Action != "rollback" || revs[0].SourceRev != 1 || revs[2].BodyHash != "h1" {
		t.Fatalf("revizyonlar = %+v %v", revs, err)
	}
	blobs, err := st.LoadOpampBlobs(ctx, []string{"h1", "h2", "yok"})
	if err != nil || len(blobs) != 2 || blobs["h2"] != "agent: off\n" {
		t.Fatalf("gövdeler = %v %v", blobs, err)
	}
	if err := st.InsertOpampEvents(ctx, []OpampAgentEvent{
		{Time: now.Add(-time.Minute), InstanceUID: "u", Kind: "config_status", DetailJSON: `{"status":"applied"}`},
		{Time: now, InstanceUID: "u", Kind: "config_status", DetailJSON: `{"status":"failed"}`},
		{Time: now.Add(time.Second), InstanceUID: "u", Kind: "health", DetailJSON: `{}`},
	}); err != nil {
		t.Fatal(err)
	}
	if e, ok, err := st.OpampLastConfigStatus(ctx, "u"); err != nil || !ok || e.DetailJSON != `{"status":"failed"}` {
		t.Fatalf("son durum = %+v %v %v", e, ok, err)
	}
}

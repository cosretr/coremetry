package chstore

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestReplicaHostVerdict(t *testing.T) {
	up := func(f func(*ReplicaHealthHost)) ReplicaHealthHost {
		h := ReplicaHealthHost{Host: "ch-0", Reachable: true, Tables: 12}
		f(&h)
		return h
	}
	cases := []struct {
		name   string
		h      ReplicaHealthHost
		state  string
		issues []string
	}{
		{"healthy", up(func(*ReplicaHealthHost) {}), ReplicaHostOK, []string{}},
		{"unreachable", ReplicaHealthHost{Host: "ch-1"}, ReplicaHostBad, []string{ReplicaIssueUnreachable}},
		{"readonly", up(func(h *ReplicaHealthHost) { h.ReadOnly = 3 }), ReplicaHostBad, []string{ReplicaIssueReadOnly}},
		{"session expired", up(func(h *ReplicaHealthHost) { h.SessionExpired = 1 }), ReplicaHostBad, []string{ReplicaIssueSessionExpired}},
		{"delay 59 ok", up(func(h *ReplicaHealthHost) { h.MaxDelayS = 59 }), ReplicaHostOK, []string{}},
		{"delay 60 warn", up(func(h *ReplicaHealthHost) { h.MaxDelayS = 60 }), ReplicaHostWarn, []string{ReplicaIssueDelay}},
		{"delay 299 warn", up(func(h *ReplicaHealthHost) { h.MaxDelayS = 299 }), ReplicaHostWarn, []string{ReplicaIssueDelay}},
		{"delay 300 bad", up(func(h *ReplicaHealthHost) { h.MaxDelayS = 300 }), ReplicaHostBad, []string{ReplicaIssueDelay}},
		{"inactive peers warn", up(func(h *ReplicaHealthHost) { h.InactivePeers = 4 }), ReplicaHostWarn, []string{ReplicaIssueInactivePeers}},
		{"queue alone ok", up(func(h *ReplicaHealthHost) { h.Queue = 5000 }), ReplicaHostOK, []string{}},
		{"warn then bad stays bad", up(func(h *ReplicaHealthHost) { h.InactivePeers = 1; h.ReadOnly = 1 }), ReplicaHostBad,
			[]string{ReplicaIssueReadOnly, ReplicaIssueInactivePeers}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, is := replicaHostVerdict(c.h)
			if st != c.state || !reflect.DeepEqual(is, c.issues) {
				t.Fatalf("got %s %v, want %s %v", st, is, c.state, c.issues)
			}
		})
	}
}

func TestReplicaHealthFor(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	expected := []clusterHostRow{
		{Shard: 1, Replica: 1, Host: "shard-1-replica-1"},
		{Shard: 1, Replica: 2, Host: "shard-1-replica-2"},
		{Shard: 2, Replica: 1, Host: "10.0.0.3", Addr: "10.0.0.3"},
		{Shard: 2, Replica: 2, Host: "shard-2-replica-2"},
	}

	t.Run("all healthy", func(t *testing.T) {
		got := replicaHealthFor(expected, []replicaHealthRaw{
			{Host: "shard-1-replica-1", Tables: 5},
			{Host: "shard-1-replica-2", Tables: 5},
			// IP ile yazılmış küme: hostName() OS adı, kimlikle eşlenir.
			{Host: "ch-os-name", Shard: 2, Replica: 1, IDKnown: true, Tables: 5},
			{Host: "shard-2-replica-2", Tables: 5},
		}, now)
		if got.State != ReplicaHealthOK || got.Total != 4 || got.Healthy != 4 || got.Attention != 0 || got.Shards != 2 {
			t.Fatalf("got %+v", got)
		}
		if got.Hosts[2].Host != "ch-os-name" || got.Hosts[2].Shard != 2 || got.Hosts[2].Replica != 1 {
			t.Fatalf("identity match lost: %+v", got.Hosts[2])
		}
		if got.CheckedAt != now.UnixMilli() {
			t.Fatalf("checkedAt %d", got.CheckedAt)
		}
	})

	t.Run("absent expected host is unreachable", func(t *testing.T) {
		got := replicaHealthFor(expected, []replicaHealthRaw{
			{Host: "shard-1-replica-1", Tables: 5, InactivePeers: 5},
			{Host: "shard-1-replica-2", Tables: 5},
			{Host: "10.0.0.3", Tables: 5},
		}, now)
		if got.State != ReplicaHealthAttention || got.Attention != 2 || got.Healthy != 2 {
			t.Fatalf("got %+v", got)
		}
		last := got.Hosts[3]
		if last.Host != "shard-2-replica-2" || last.Reachable || last.State != ReplicaHostBad ||
			!reflect.DeepEqual(last.Issues, []string{ReplicaIssueUnreachable}) {
			t.Fatalf("unreachable host: %+v", last)
		}
		if got.Hosts[0].State != ReplicaHostWarn {
			t.Fatalf("surviving peer should warn: %+v", got.Hosts[0])
		}
	})

	t.Run("identity-only host is not reported healthy", func(t *testing.T) {
		// ch-2 answered the identity query but is missing from the
		// system.replicas answer (dropped in between, or no Replicated
		// tables) while its peers reported tables.
		got := replicaHealthFor(expected[:2], []replicaHealthRaw{
			{Host: "shard-1-replica-1", Tables: 5, InReplicas: true},
			{Host: "shard-1-replica-2"},
		}, now)
		if got.State != ReplicaHealthAttention || got.Healthy != 1 || got.Attention != 1 {
			t.Fatalf("got %+v", got)
		}
		h := got.Hosts[1]
		if !h.MissingReplicas || h.State != ReplicaHostBad ||
			!reflect.DeepEqual(h.Issues, []string{ReplicaIssueNoReplicaStatus}) {
			t.Fatalf("identity-only host: %+v", h)
		}
	})

	t.Run("no host reports replicas: no false alarm", func(t *testing.T) {
		got := replicaHealthFor(expected[:2], []replicaHealthRaw{
			{Host: "shard-1-replica-1"}, {Host: "shard-1-replica-2"},
		}, now)
		if got.State != ReplicaHealthOK || got.Healthy != 2 {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("unexpected answering host is still listed", func(t *testing.T) {
		got := replicaHealthFor(expected[:1], []replicaHealthRaw{
			{Host: "shard-1-replica-1", Tables: 1},
			{Host: "stray", Tables: 1, ReadOnly: 1},
		}, now)
		if got.Total != 2 || got.Hosts[0].Host != "stray" || got.Hosts[0].Shard != 0 || got.Attention != 1 {
			t.Fatalf("got %+v", got)
		}
	})
}

func TestReplicaHealthSingleNodeAndUnknown(t *testing.T) {
	s := &Store{}
	got := s.ReplicaHealth(context.Background())
	if got.State != ReplicaHealthSingleNode || got.Hosts == nil {
		t.Fatalf("single node: %+v", got)
	}
	u := replicaHealthUnknown("timeout", time.Unix(0, 0))
	if u.State != ReplicaHealthUnknown || u.Reason != "timeout" || u.Healthy != 0 || u.Hosts == nil {
		t.Fatalf("unknown: %+v", u)
	}
}

// SQL sözleşmesi: tavan + skip_unavailable_shards, system.parts YOK.
func TestReplicaHealthSQLPins(t *testing.T) {
	for name, q := range map[string]string{
		"identity": replicaHealthIdentitySQL("main"),
		"replicas": replicaHealthReplicasSQL("main"),
	} {
		if !strings.Contains(q, "max_execution_time = ") {
			t.Errorf("%s: no max_execution_time", name)
		}
		if !strings.Contains(q, "skip_unavailable_shards = 1") {
			t.Errorf("%s: no skip_unavailable_shards = 1", name)
		}
		if strings.Contains(q, "system.parts") {
			t.Errorf("%s: reads system.parts", name)
		}
		if !strings.Contains(q, "clusterAllReplicas('main'") {
			t.Errorf("%s: cluster not interpolated", name)
		}
	}
	if !strings.Contains(replicaHealthReplicasSQL("main"), "system.replicas") {
		t.Error("replicas query must read system.replicas")
	}
}

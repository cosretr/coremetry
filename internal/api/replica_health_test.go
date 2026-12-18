package api

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestReplicaHealthKeyByScope(t *testing.T) {
	if replicaHealthKey(true) == replicaHealthKey(false) {
		t.Fatal("admin and limited responses must not share a cache key")
	}
	if k := replicaHealthKey(false); k != "system:replica-health:scope=limited" {
		t.Fatalf("limited key changed: %q", k)
	}
}

func TestViewerReplicaHealthDropsInfrastructure(t *testing.T) {
	in := &chstore.ReplicaHealth{
		State: chstore.ReplicaHealthAttention, Total: 2, Healthy: 1, Attention: 1, Shards: 1,
		Hosts: []chstore.ReplicaHealthHost{{Host: "shard-1-replica-2", Shard: 1, Replica: 2}},
	}
	got := viewerReplicaHealth(in)
	if len(got.Hosts) != 0 || got.Hosts == nil || !got.Limited {
		t.Fatalf("hosts leaked or nil: %+v", got)
	}
	if got.State != in.State || got.Total != 2 || got.Attention != 1 || got.Shards != 1 {
		t.Fatalf("counts lost: %+v", got)
	}
	if len(in.Hosts) != 1 {
		t.Fatal("input mutated")
	}
	u := viewerReplicaHealth(&chstore.ReplicaHealth{State: chstore.ReplicaHealthUnknown, Reason: "dial tcp ch-0:9000: timeout"})
	if u.Reason != "the replica status query failed" {
		t.Fatalf("raw reason leaked: %q", u.Reason)
	}
}

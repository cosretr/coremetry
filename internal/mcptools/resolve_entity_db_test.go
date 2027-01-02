package mcptools

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/entity"
)

func TestPreferDatabase(t *testing.T) {
	rows := []DBHealthRow{{System: "oracle", Instance: "ora-1", DBName: "SHOPDB"}, {System: "redis", Instance: "cache", DBName: "default"}}
	queue := EntityCandidate{Kind: entity.TypeQueue, Name: "kafka:cdc.shopdb.events", Score: 70, Match: "substring"}
	svc := EntityCandidate{Kind: entity.TypeService, Name: "shopdb", Score: 100, Match: "exact"}
	for _, c := range []struct {
		text  string
		in    []EntityCandidate
		first string
		n     int
	}{
		{"SHOPDB", []EntityCandidate{queue}, entity.TypeDatabase, 1},
		{"SHOPDB veritabanı", []EntityCandidate{queue, svc}, entity.TypeDatabase, 1},
		{"SHOPDB veritabanında", nil, entity.TypeDatabase, 1},
		{"SHOPDB", []EntityCandidate{svc}, entity.TypeService, 2},
		{"cdc.shopdb", []EntityCandidate{queue}, entity.TypeQueue, 1},
		{"default", []EntityCandidate{queue}, entity.TypeQueue, 1},
	} {
		got := preferDatabase(c.text, c.in, rows)
		if len(got) != c.n || got[0].Kind != c.first {
			t.Errorf("%q: %+v", c.text, got)
		}
	}
}

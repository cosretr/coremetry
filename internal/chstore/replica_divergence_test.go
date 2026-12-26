package chstore

import (
	"strings"
	"testing"
	"time"
)

func TestPartitionJudge(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse("2006-01-02 15:04", s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := []struct {
		name, part, now string
		judge           bool
		settle          time.Duration
	}{
		{"bugünün günü yazılıyor", "2026-12-26", "2026-12-26 23:59", false, divergeSettle},
		{"dün, pay dolmadı", "2026-12-25", "2026-12-26 02:59", false, divergeSettle},
		{"dün, pay doldu", "2026-12-25", "2026-12-26 03:00", true, divergeSettle},
		{"tırnaklı gün", "'2026-12-20'", "2026-12-26 03:00", true, divergeSettle},
		{"bitişik gün", "20261226", "2026-12-26 12:00", false, divergeSettle},
		{"bu saat", "2026-12-26 10:00:00", "2026-12-26 11:30", false, divergeSettle},
		{"geçen saat, pay doldu", "2026-12-26 10:00:00", "2026-12-26 12:00", true, divergeSettle},
		{"bu ay", "202612", "2026-12-31 23:00", false, divergeSettle},
		{"geçen ay, pay dolmadı", "202611", "2026-12-01 23:59", false, divergeSettle},
		{"geçen ay", "202611", "2026-12-02 00:00", true, divergeSettle},
		{"partition yok: yalnız eski parçaya bakılır", "tuple()", "2026-12-26 10:00", true, divergeSettleOpen},
		{"bilinmeyen ifade", "checkout", "2026-12-26 10:00", true, divergeSettleOpen},
	}
	for _, c := range cases {
		judge, settle := partitionJudge(c.part, at(c.now))
		if judge != c.judge || settle != c.settle {
			t.Errorf("%s: %v %v, beklenen %v %v", c.name, judge, settle, c.judge, c.settle)
		}
	}
}

func rp(name string, lo, hi int64, rows uint64) replicaPart {
	return replicaPart{Name: name, Min: lo, Max: hi, Rows: rows, AgeS: 7200}
}

func TestPartitionLoss(t *testing.T) {
	young := rp("d_11_11_0", 11, 11, 9000)
	young.AgeS = 30
	cases := []struct {
		name  string
		a, b  []replicaPart
		host  string
		parts int
		rows  uint64
	}{
		{"aynı liste", []replicaPart{rp("d_0_9_2", 0, 9, 100)}, []replicaPart{rp("d_0_9_2", 0, 9, 100)}, "", 0, 0},
		{"merge aşaması farklı: satır az ama aralık kapsanıyor",
			[]replicaPart{rp("d_0_9_2", 0, 9, 40000)},
			[]replicaPart{rp("d_0_4_1", 0, 4, 50000), rp("d_5_9_1", 5, 9, 50000)}, "", 0, 0},
		{"parça eksik", []replicaPart{rp("d_0_4_1", 0, 4, 60000)},
			[]replicaPart{rp("d_0_4_1", 0, 4, 60000), rp("d_5_9_1", 5, 9, 40000)}, "a", 1, 40000},
		{"bir taraf boş", nil, []replicaPart{rp("d_0_4_1", 0, 4, 60000), rp("d_5_9_1", 5, 9, 40000)}, "a", 2, 100000},
		{"aynı ad, boş parça konmuş", []replicaPart{rp("d_0_4_1", 0, 4, 0)}, []replicaPart{rp("d_0_4_1", 0, 4, 60000)}, "a", 1, 60000},
		{"eş aralığın yalnız bir kısmını tutuyor", []replicaPart{rp("d_0_4_1", 0, 4, 60000)}, []replicaPart{rp("d_0_9_2", 0, 9, 100000)}, "a", 1, 40000},
		{"Aggregating: birleşmiş eş az satır tutar", []replicaPart{rp("d_0_9_2", 0, 9, 900)}, []replicaPart{rp("d_0_4_1", 0, 4, 800), rp("d_5_9_1", 5, 9, 700)}, "", 0, 0},
		{"silen mutasyon eşte bitmiş", []replicaPart{rp("d_0_9_2_12", 0, 9, 10000)}, []replicaPart{rp("d_0_9_2", 0, 9, 100000)}, "", 0, 0},
		{"yeni parça henüz yerleşmedi", []replicaPart{rp("d_0_9_2", 0, 9, 100)}, []replicaPart{rp("d_0_9_2", 0, 9, 100), young}, "", 0, 0},
	}
	for _, c := range cases {
		l := partitionLoss("2026-12-20", map[string][]replicaPart{"a": c.a, "b": c.b}, divergeSettle)
		if c.host == "" {
			if l != nil {
				t.Errorf("%s: kayıp beklenmiyordu: %+v", c.name, l)
			}
			continue
		}
		if l == nil || l.Host != c.host || l.Peer != "b" || l.Parts != c.parts || l.Rows != c.rows {
			t.Errorf("%s: %+v", c.name, l)
		}
	}
}

func TestReplicaLossThresholds(t *testing.T) {
	cases := []struct {
		name string
		l    *ReplicaLoss
		want bool
	}{
		{"yok", nil, false},
		{"%2 altı", &ReplicaLoss{Rows: 1000, Pct: 1}, false},
		{"küçük partition", &ReplicaLoss{Rows: 100, Pct: 10}, false},
		{"gerçek kayıp", &ReplicaLoss{Rows: 40000, Pct: 40}, true},
	}
	for _, c := range cases {
		if got := c.l.significant(); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func divState(host string, rows, fp uint64, partition string) ReplicaState {
	return ReplicaState{Host: host, ZKPath: "/x/1", Shard: 1, TotalReplicas: 2, localTable: "spans_local",
		Rows: map[string]uint64{partition: rows}, partSet: map[string]uint64{partition: fp}}
}

func TestDivergeCandidates(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	mk := func(p string, fa, fb uint64) map[string][]ReplicaState {
		return map[string][]ReplicaState{"spans_local": {divState("a", 10, fa, p), divState("b", 90, fb, p)}}
	}
	if got := divergeCandidates(mk("2026-12-26", 1, 2), now); len(got) != 0 {
		t.Errorf("yazılan partition aday olmamalı: %+v", got)
	}
	if got := divergeCandidates(mk("2026-12-20", 7, 7), now); len(got) != 0 {
		t.Errorf("aynı parça listesi aday olmamalı: %+v", got)
	}
	got := divergeCandidates(mk("2026-12-20", 1, 2), now)
	if len(got) != 1 || got[0].gap != 80 || got[0].names["a"] != "spans_local" {
		t.Fatalf("aday beklenirdi: %+v", got)
	}
	late := mk("2026-12-20", 1, 2)
	late["spans_local"][0].DelayS = 500
	if got := divergeCandidates(late, now); len(got) != 0 {
		t.Errorf("geride kalan shard'da kıyas yapılmaz: %+v", got)
	}
}

func TestJudgeCandidates(t *testing.T) {
	const part, tbl = "2026-12-20", "spans_local"
	cand := []divergeCandidate{{key: divergeKey{tbl, 1}, partition: part, settle: divergeSettle,
		names: map[string]string{"a": tbl, "b": tbl}, had: map[string]bool{"a": true, "b": true}}}
	detail := func() divergeDetail {
		return divergeDetail{
			parts: map[string][]replicaPart{
				divergeID("a", tbl, part): {rp("20261220_0_4_1", 0, 4, 60000)},
				divergeID("b", tbl, part): {rp("20261220_0_4_1", 0, 4, 60000), rp("20261220_5_9_1", 5, 9, 40000)},
			},
			partID:   map[string]string{divergeID("a", tbl, part): "20261220", divergeID("b", tbl, part): "20261220"},
			queue:    map[string][]string{},
			answered: map[string]bool{"a": true, "b": true},
		}
	}
	got := judgeCandidates(cand, detail())
	if l := got.byShard[divergeKey{tbl, 1}]; l == nil || l.Host != "a" || l.Rows != 40000 || got.unjudged != 0 {
		t.Fatalf("gerçek kayıp görülmeli: %+v", got)
	}
	d := detail()
	d.queue["a\x00"+tbl] = []string{"20261226_1_2_1"} // başka partition'ın işi kaybı gizlemez
	if got := judgeCandidates(cand, d); len(got.byShard) != 1 {
		t.Error("başka partition'ın kuyruğu kaybı gizledi")
	}
	d = detail()
	d.queue["a\x00"+tbl] = []string{"20261220_5_9_1"}
	if got := judgeCandidates(cand, d); len(got.byShard) != 0 || got.unjudged != 1 || !strings.Contains(strings.Join(got.notes, ""), "hüküm verilmedi") {
		t.Errorf("kuyrukta iş varken hüküm verilmez: %+v", got)
	}
	d = detail()
	delete(d.answered, "a")
	if got := judgeCandidates(cand, d); len(got.byShard) != 0 || got.unjudged != 1 {
		t.Errorf("cevap vermeyen host kayıp da sağlam da sayılmaz: %+v", got)
	}
	d = detail()
	delete(d.parts, divergeID("a", tbl, part))
	if got := judgeCandidates(cand, d); len(got.byShard) != 0 || got.unjudged != 1 {
		t.Errorf("iki okuma arasında değişen partition'a hüküm verilmez: %+v", got)
	}
}

func TestReplicaVerdictDivergent(t *testing.T) {
	rs := []ReplicaState{divState("ch-01", 60000, 1, "2026-12-20"), divState("ch-02", 100000, 2, "2026-12-20")}
	loss := &ReplicaLoss{Partition: "2026-12-20", Host: "ch-01", Peer: "ch-02", Parts: 1, Rows: 40000, Pct: 40}
	v, hint, div := replicaVerdict(rs, loss)
	if v != ReplicaDivergent || div != loss {
		t.Fatalf("%s %+v", v, div)
	}
	for _, want := range []string{"ch-01", "ch-02", "2026-12-20", "40000", "bekleyen iş yok"} {
		if !strings.Contains(hint, want) {
			t.Errorf("ipucu %q içermeli: %s", want, hint)
		}
	}
	if v, _, _ := replicaVerdict(rs, nil); v != ReplicaOK {
		t.Errorf("yalnız satır farkı ıraksama değildir: %s", v)
	}
	rs[0].DelayS = 500
	if v, _, _ := replicaVerdict(rs, loss); v != ReplicaLagging {
		t.Errorf("gecikme ıraksamadan önce gelir: %s", v)
	}
	rsh, _ := shardDecision("spans_local", "", "", 1, nil, []ReplicaState{divState("ch-01", 6, 1, "p"), divState("ch-02", 9, 2, "p")}, nil, loss)
	if rsh.DivergentHost != "ch-01" || rsh.DivergentPartition != "2026-12-20" {
		t.Errorf("shard satırı eksik host'u taşımalı: %+v", rsh)
	}
}

func TestDivergeDetailQueriesAreBounded(t *testing.T) {
	for _, q := range []string{divergePartsSQL("c1"), divergeQueueSQL("c1")} {
		for _, want := range []string{"clusterAllReplicas('c1'", "LIMIT", "max_execution_time", "skip_unavailable_shards = 1", "table IN (?)"} {
			if !strings.Contains(q, want) {
				t.Errorf("sorguda %q yok: %s", want, q)
			}
		}
	}
}

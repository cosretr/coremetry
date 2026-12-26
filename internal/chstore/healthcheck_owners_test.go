package chstore

import "testing"

// Aynı view'ın uuid'si düğümler arasında farklı olabilir; view'ı olmayan ama
// cevap veren düğüm haritada boş durur, cevap vermeyen hiç durmaz.
func TestInnerOwnersOfAnswered(t *testing.T) {
	const a, b = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"
	mv := func(h, id string) mvTableRow {
		return mvTableRow{Host: h, Name: "db_summary_5m", UUID: id, Engine: "MaterializedView", CreateQuery: "CREATE MATERIALIZED VIEW x.db_summary_5m (`a` String) ENGINE = MergeTree"}
	}
	got := innerOwnersOfAnswered([]mvTableRow{mv("ch-01", a), mv("ch-02", b), {Host: "ch-03", Name: innerTableName(a), Engine: "MergeTree"}})
	if got["ch-01"][innerTableName(a)] != "db_summary_5m" || got["ch-02"][innerTableName(b)] != "db_summary_5m" || got["ch-02"][innerTableName(a)] != "" {
		t.Errorf("view adı düğüm başına çözülmeli: %v", got)
	}
	if m, ok := got["ch-03"]; !ok || len(m) != 0 {
		t.Errorf("cevap veren düğüm boş haritayla durmalı: %v", got)
	}
	if _, ok := got["ch-04"]; ok {
		t.Error("cevap vermeyen düğüm haritada olmamalı")
	}
}

func TestSpansRetentionUnits(t *testing.T) {
	for _, c := range []struct {
		set  string
		def  int
		want int
	}{{"", 30, 30}, {"31d", 30, 31}, {"240h", 30, 10}, {"36h", 30, 2}} {
		if got, err := retentionDaysFor(c.set, c.def); err != nil || got != c.want {
			t.Errorf("%q → %d %v, beklenen %d", c.set, got, err, c.want)
		}
	}
	if _, err := retentionDaysFor("bozuk", 30); err == nil {
		t.Error("bozuk ayar varsayılana dönmemeli")
	}
}

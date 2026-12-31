package api

import (
	"encoding/json"
	"reflect"
	"testing"
)

var svcSearchNames = []string{"orders-api", "shop-overview-bff", "shop-bff", "overdraft-worker", "stock_sync"}

func svcSearch(q string, limit int) ([]string, int) {
	mem := memServiceNames(svcSearchNames)
	names, total, _ := mem(q, limit)
	return appendFuzzyServiceNames(mem, q, limit, names, total)
}

// Operatör: "overview ya da içindeki harfler yazılınca bulunsun".
func TestServiceNameSearch(t *testing.T) {
	cases := []struct {
		q     string
		limit int
		want  []string
		total int
	}{
		{"overview", 10, []string{"shop-overview-bff"}, 1},
		{"OverView", 10, []string{"shop-overview-bff"}, 1},
		{"shpovw", 10, []string{"shop-overview-bff"}, 1},
		{"overview bff", 10, []string{"shop-overview-bff"}, 1},
		{"shpbff", 10, []string{"shop-bff", "shop-overview-bff"}, 2}, // dar eşleşme önce
		{"shop-b", 10, []string{"shop-bff", "shop-overview-bff"}, 2}, // alt-dize önce
		{"shpbff", 1, []string{"shop-bff"}, 2},                       // kesik ama toplam doğru
		{"ov", 10, []string{"shop-overview-bff", "overdraft-worker"}, 2},
		{"shop*", 10, []string{"shop-overview-bff", "shop-bff"}, 2},
		{"weivrevo", 10, nil, 0}, // sıra önemli
	}
	for _, c := range cases {
		got, total := svcSearch(c.q, c.limit)
		if len(got) == 0 {
			got = nil
		}
		if !reflect.DeepEqual(got, c.want) || total != c.total {
			t.Errorf("%q: %v (%d), beklenen %v (%d)", c.q, got, total, c.want, c.total)
		}
	}
}

func TestServiceListNameMatch(t *testing.T) {
	for q, want := range map[string]string{
		"overview": "overview",      // alt-dize var → harf eşleşmesi karışmaz
		"shpovw":   "*s*h*p*o*v*w*", // alt-dize yok, harfler uyuyor
		"zzzz":     "zzzz", "ov": "ov", "shop*": "shop*", "": "",
	} {
		if got := serviceListNameMatch(svcSearchNames, q); got != want {
			t.Errorf("%q → %q, beklenen %q", q, got, want)
		}
	}
	if got := serviceListNameMatch(nil, "shpovw"); got != "shpovw" {
		t.Errorf("ad kümesi yokken: %q", got)
	}
}

// 2026-12-31 (operatör: Services sayfası "Cannot read properties of null
// (reading 'length')") — uyan servis yokken names null gidiyordu.
func TestNamePageNeverNull(t *testing.T) {
	mem := memServiceNames([]string{"orders-api"})
	names, total, _ := mem("no-such-service", 200)
	names, total = appendFuzzyServiceNames(mem, "no-such-service", 200, names, total)
	b, err := json.Marshal(namePage(names, total, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"hasMore":false,"names":[],"total":0}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if p := namePage([]string{"a", "b"}, 5, 2); p["hasMore"] != true {
		t.Fatalf("hasMore = %v, want true", p["hasMore"])
	}
}

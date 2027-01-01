package sim

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// docTable — §7.1'den elle yazıldı (katalogdan türetilmez): anahtar →
// Problem sayısı, kök, güven, öncelik, bildirim. bildirim −1 = belgede ayrıca
// yazmıyor; §7.2 "arıza başına 1 açılış" gereği Problem sayısına eşit olmalı.
var docTable = map[string]struct {
	problems   int
	root       string
	confidence string
	priority   string
	notif      int
}{
	"1": {1, "svc:siparis", "", "P2", -1}, "2": {1, "svc:siparis", "", "P1", -1}, "2b": {1, "svc:siparis", "", "P1", -1},
	"3": {1, "db:ortak", "", "P1", -1}, "3b": {1, "db:ortak", "", "P1", -1}, "3c": {1, "db:ortak", "", "P1", -1},
	"4": {1, "db:ortak", "", "P1", 1}, "4b": {1, "db:ortak", "weak", "", -1}, "5": {1, "db:ortak", "", "P1", -1},
	"6": {1, "svc:odeme", "", "P2", -1}, "7": {1, "svc:odeme", "", "", -1}, "8": {1, "queue:stok/hareket", "", "P2", -1},
	"9": {1, "ext:api.ornek.test", "", "", -1}, "10": {1, "pod:sepet-3", "", "", -1}, "11": {1, "node:cluster-a/n1", "", "", -1},
	"12": {1, "workload:cluster-a/rapor", "", "", -1}, "13": {1, "workload:cluster-a/fatura", "", "P1", -1},
	"14": {1, "svc:arama@cluster-b", "", "", -1}, "15": {1, "host:win-01", "", "P1", -1}, "16": {1, "svc:katalog", "", "", -1},
	"17": {1, "svc:c", "", "", -1}, "17b": {1, "svc:c", "", "", -1}, "17c": {1, "svc:c", "weak", "", -1},
	"18": {2, "svc:iade|svc:kupon", "", "", -1}, "18b": {2, "svc:iade|svc:kupon", "", "", -1}, "19": {2, "svc:a|svc:b", "", "", -1},
	"20": {2, "svc:teklif", "", "P2", -1}, "20b": {2, "svc:teklif", "", "P2", 2}, "20c": {1, "svc:teklif", "", "P2", -1},
	"21": {1, "db:ortak", "", "", -1}, "22": {1, "svc:gece-batch", "", "", -1}, "23": {1, "svc:puan", "", "", 0},
	"24": {1, "db:ortak", "", "", 0}, "25": {3, "svc:servis-0200|svc:servis-0600|svc:servis-1000", "", "", -1},
	"33b": {1, "svc:profil", "", "P2", -1}, "39": {1, "svc:stok", "", "P1", -1}, "40": {2, "queue:stok/hareket|svc:stok", "", "", 2},
	"41": {1, "svc:b", "", "", -1}, "42": {1, "queue:stok/hareket", "", "P2", -1}, "43": {4, "svc:puan", "", "P2", 4},
	"44": {1, "svc:cekirdek", "", "P1", -1}, "45": {1, "svc:yeni", "", "P1", -1}, "46": {2, "*|svc:arama", "", "", -1},
	// Bağımsız incelemenin senaryoları.
	"103": {1, "svc:kesik", "", "", -1}, "103b": {1, "svc:kesik", "", "", -1},
	"104": {2, "db:x|db:y", "", "", 2}, "150": {2, "db:x|db:y", "", "", 2}, "151": {2, "db:x|db:y", "", "", 2},
	"106": {2, "svc:a|svc:d", "", "", 2}, "152": {2, "svc:a|svc:d", "", "", 2},
	"111": {1, "node:cluster-a/n1", "", "", 1}, "118": {1, "host:db-01", "", "P1", 1},
	"120": {1, "db:ozel", "weak", "", -1}, "148": {1, "db:ozel", "weak", "", -1},
	"134": {1, "svc:oynak", "", "", -1}, "145": {1, "db:ortak", "", "", -1}, "145b": {1, "db:ortak", "", "", -1}, "145c": {1, "db:ortak", "weak", "", -1},
	"146-5": {1, "svc:s0", "", "", -1}, "146-6": {1, "svc:s0", "", "", -1}, "146-9": {1, "svc:s0", "", "", -1},
}

var docNoise = []string{"26", "27", "28", "29", "30", "31", "31b", "32", "33", "34", "35", "36", "37", "38", "48",
	"47-20-0.5", "47-20-2", "47-20-5", "47-100-0.5", "47-100-2", "47-100-5", "47-200-0.5", "47-200-2", "47-200-5",
	"130", "130b", "131", "133", "47-oynak-0.3-200", "47-oynak-0.3-500", "47-oynak-0.5-200", "47-oynak-0.5-500", "47-oynak-0.8-200", "47-oynak-0.8-500"}

func key(s Scenario) string { return fmt.Sprint(s.ID) + s.Variant }

func scenario(t testing.TB, k string) Scenario {
	t.Helper()
	for _, s := range Catalog() {
		if key(s) == k {
			return s
		}
	}
	t.Fatalf("katalogda %s yok", k)
	return Scenario{}
}

func TestCatalogMatchesDocument(t *testing.T) {
	seen, seeds := map[string]bool{}, map[int64]bool{}
	for _, s := range Catalog() {
		k := key(s)
		if seen[k] || seeds[s.Seed] {
			t.Errorf("%s: anahtar ya da tohum yineleniyor", k)
		}
		seen[k], seeds[s.Seed] = true, true
		if s.Noise {
			if !slices.Contains(docNoise, k) {
				t.Errorf("%s belgede gürültü değil", k)
			}
			if s.Expect != (Expect{}) && s.Expect != (Expect{Brief: -1}) {
				t.Errorf("%s: gürültüde beklenti 0 olmalı: %+v", k, s.Expect)
			}
			continue
		}
		d, ok := docTable[k]
		if !ok {
			t.Errorf("%s belgede yok", k)
			continue
		}
		if d.notif < 0 {
			d.notif = d.problems
		}
		e := s.Expect
		if e.Problems != d.problems || e.Root != d.root || e.RootConfidence != d.confidence || e.Priority != d.priority || e.Notifications != d.notif {
			t.Errorf("%s: %+v, belge %+v", k, e, d)
		}
		detect, closing := 10, 20 // §7.2: hata, yavaşlama, hız ölçülü lag
		switch k {
		case "11", "13", "15", "42", "111", "118":
			detect, closing = 16, 25
		case "103":
			detect = 16
		case "12":
			detect, closing = 6, 45
		}
		if e.DetectMaxMin != detect || e.CloseMaxMin != closing {
			t.Errorf("%s: süreler %d/%d, belge %d/%d", k, e.DetectMaxMin, e.CloseMaxMin, detect, closing)
		}
	}
	for k := range docTable {
		if !seen[k] {
			t.Errorf("katalogda %s eksik", k)
		}
	}
	for _, k := range docNoise {
		if !seen[k] {
			t.Errorf("katalogda gürültü %s eksik", k)
		}
	}
	for id := 1; id <= 48; id++ {
		if !seen[fmt.Sprint(id)] && id != 47 {
			t.Errorf("numara %d eksik", id)
		}
	}
	needs := map[string]string{"42": "10", "44": "4", "45": "4"}
	for _, s := range Catalog() {
		if s.Needs != needs[key(s)] || s.ExpectDenied != (Expect{}) {
			t.Errorf("%s: karar %q, onaysız %+v", key(s), s.Needs, s.ExpectDenied)
		}
	}
}

// 20 dakikadan kısa her arıza altı kaymayla koşar; adı geçenler ayrıca sabit.
func TestShortScenariosCarrySixOffsets(t *testing.T) {
	six := []int{0, 10, 20, 30, 45, 59}
	for _, k := range []string{"31", "31b", "32", "20b", "20c"} {
		if got := scenario(t, k).OffsetsSec; !slices.Equal(got, six) {
			t.Errorf("%s: kaymalar %v", k, got)
		}
	}
	for _, s := range Catalog() {
		if s.ID == 25 {
			continue // 25 dk; büyük dünya
		}
		short := false
		for _, in := range Build(s, 0).Incidents() {
			short = short || in.End-in.Start < 20
		}
		if short && !slices.Equal(s.OffsetsSec, six) {
			t.Errorf("%s: kısa arıza, kaymalar %v", key(s), s.OffsetsSec)
		}
		if len(s.OffsetsSec) == 0 {
			t.Errorf("%s: kayma yok", key(s))
		}
	}
}

// Arızalar beklenen köklerle aynı varlıklarda, dünya içinde ve kapanışı
// görecek kadar erken bitiyor.
func TestIncidentsAgreeWithExpectations(t *testing.T) {
	for _, s := range Catalog() {
		w := Build(s, 0)
		ids := map[string]bool{}
		for _, e := range w.Entities() {
			ids[e.ID] = true
		}
		in := w.Incidents()
		if s.Noise {
			if len(in) != 0 {
				t.Errorf("%s: gürültüde arıza var", key(s))
			}
			continue
		}
		roots := strings.Split(s.Expect.Root, "|")
		hit := map[string]bool{}
		for _, i := range in {
			name := i.Root
			if name == "" {
				name = "*"
			} else if !ids[name] {
				t.Errorf("%s: kök varlık %s dünyada yok", key(s), name)
			}
			if !slices.Contains(roots, name) {
				t.Errorf("%s: arıza kökü %s beklentide yok", key(s), name)
			}
			hit[name] = true
			if i.End < float64(s.Minutes) && i.End+float64(s.Expect.CloseMaxMin) > float64(s.Minutes) {
				t.Errorf("%s: dünya %d dk, kapanış sınırı %v", key(s), s.Minutes, i.End+float64(s.Expect.CloseMaxMin))
			}
		}
		if len(hit) != len(roots) {
			t.Errorf("%s: kökler %v, arızalar %v", key(s), roots, hit)
		}
		if len(in) != s.Expect.Problems {
			t.Errorf("%s: %d arıza, %d Problem", key(s), len(in), s.Expect.Problems)
		}
		for _, f := range w.facts {
			if f.Kind != FactSourceCut && !ids[f.Entity] {
				t.Errorf("%s: olgu varlığı %s dünyada yok", key(s), f.Entity)
			}
		}
	}
}

package chstore

import "testing"

// trend_density_test.go — /endpoint detay ızgarası: 10 sn kademesi en çok 1 saat
// (operatör, 2027-01-01: 3 saatte 1080 nokta "sıkışık duruyor").

func TestEndpointsDetailGrid(t *testing.T) {
	const h = int64(3600)
	cases := []struct {
		name        string
		window, age int64
		sparse      bool
		mv          string
		sec         int64
		n           int
		fine        bool
	}{
		{"3 sa canlı", 3 * h, 3 * h, false, "spanmetrics_1m", 60, 180, false},
		{"3 sa, dakikaya inmiş baş (+59 sn)", 3*h + 59, 3*h + 59, false, "spanmetrics_1m", 60, 181, false},
		{"1 sa canlı", h, h, false, "spanmetrics_10s", 10, 360, true},
		{"3 sa seyrek → 1 dk", 3 * h, 3 * h, true, "spanmetrics_1m", 60, 180, false},
		{"1 sa seyrek → tablo ızgarası (30 sn)", h, h, true, "spanmetrics_10s", 30, 120, false},
		{"başı 24 sa'ten eski → tablo ızgarası", h, 25 * h, false, "spanmetrics_1m", 60, 60, false},
		{"6 sa → tablo ızgarası", 6 * h, 6 * h, false, "spanmetrics_1m", 180, 120, false},
	}
	for _, c := range cases {
		mv, sec, n, fine := endpointsDetailGrid(c.window, c.age, c.sparse)
		if mv != c.mv || sec != c.sec || n != c.n || fine != c.fine {
			t.Errorf("%s: %s/%d/%d/%v, beklenen %s/%d/%d/%v", c.name, mv, sec, n, fine, c.mv, c.sec, c.n, c.fine)
		}
	}
	// Seyrek dönüş hiçbir pencerede tablo ızgarasından kaba değildir.
	for w := int64(60); w <= 3*h+59; w += 60 {
		_, sec, _, _ := endpointsDetailGrid(w, w, true)
		if _, today, _ := endpointsSparkGrid(w, w); sec > today {
			t.Fatalf("pencere %d sn: seyrek ızgara %d sn, tablo %d sn", w, sec, today)
		}
	}
}

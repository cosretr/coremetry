package chstore

import (
	"testing"
	"time"
)

// Her saate hizalı kova (SQL toStartOfInterval) kendi sütununa düşer ve sütunun
// saati kovanın gerçek başıdır. Eski eksen from'dan başlıyordu: hizasız
// pencerede ilk iki kova aynı sütuna iniyordu.
func TestHeatmapTimeAxisMatchesClockBuckets(t *testing.T) {
	base := time.Unix(1_800_000_000, 0) // 60'a hizalı
	cases := []struct {
		name     string
		from, to time.Time
		buckets  int
		step     int64
	}{
		{"hizasız 1 sa", base.Add(37 * time.Second), base.Add(time.Hour + 37*time.Second), 60, 60},
		{"hizalı 1 sa", base, base.Add(time.Hour), 60, 60},
		{"bölünmeyen adım", base.Add(11 * time.Second), base.Add(100 * time.Minute), 60, 100},
		{"kısa pencere", base.Add(3 * time.Second), base.Add(33 * time.Second), 40, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			start, step, cols := heatmapTimeAxis(c.from, c.to, c.buckets)
			if step != c.step {
				t.Fatalf("step = %d, want %d", step, c.step)
			}
			if cols > c.buckets+1 {
				t.Fatalf("cols = %d, want <= %d", cols, c.buckets+1)
			}
			seen := map[int64]int64{}
			for s := c.from.Unix(); s <= c.to.Unix(); s++ {
				bucket := s / step * step
				col := (bucket - start) / step
				if col < 0 || col >= int64(cols) {
					t.Fatalf("t=%d sütun dışı (%d/%d)", s, col, cols)
				}
				if prev, ok := seen[col]; ok && prev != bucket {
					t.Fatalf("sütun %d iki kova alıyor: %d, %d", col, prev, bucket)
				}
				seen[col] = bucket
				if start+col*step != bucket {
					t.Fatalf("sütun saati %d, kova %d", start+col*step, bucket)
				}
			}
		})
	}
}

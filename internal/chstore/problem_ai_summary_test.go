package chstore

import (
	"regexp"
	"testing"
)

// Denetim 2026-12-19 S3 (B4): istem blok adı kullanıcıya gitmez.
func TestSanitizeAISummary(t *testing.T) {
	leak := regexp.MustCompile(`KÖK-NEDEN HİPOTEZİ|SORUŞTURMA (listesi|bloğu)|[Gg]irdide`)
	cases := []struct{ in, want string }{
		{
			"Olası neden: Girdide KÖK-NEDEN HİPOTEZİ bloğu bulunmuyor. Hata oranı %1.33 ile eşiğin 2.7 katı.\nKanıt:\n- error_rate %1.33\n- KÖK-NEDEN HİPOTEZİ bloğu yok\nİlk kontroller:\n1. Son deploy'u kontrol et.",
			"Olası neden: Hata oranı %1.33 ile eşiğin 2.7 katı.\nKanıt:\n- error_rate %1.33\nİlk kontroller:\n1. Son deploy'u kontrol et.",
		},
		{
			"Olası neden: SORUŞTURMA listesinde kanıt yok.\nKanıt:\n- p99 1.2 s",
			"Olası neden:\nKanıt:\n- p99 1.2 s",
		},
		// Sızıntısız metin bayt bayt aynı; "girdiği" gibi Türkçe ek eşleşmez.
		{"Olası neden: deploy devreye girdiği an hata 1.33 oldu.", "Olası neden: deploy devreye girdiği an hata 1.33 oldu."},
	}
	for _, c := range cases {
		got := SanitizeAISummary(c.in)
		if got != c.want {
			t.Errorf("SanitizeAISummary(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
		if leak.MatchString(got) {
			t.Errorf("sızıntı kaldı: %q", got)
		}
	}
}

// Ölçü değişince özet düşer; aynı ölçüde kalır.
func TestSetProblemMeasure(t *testing.T) {
	q := Problem{Metric: "p50_ms", Value: 242.6, Threshold: 135, AISummary: "p50 latency", AISummaryAt: 1}
	SetProblemMeasure(&q, 250, 135, "p50_ms")
	if q.AISummary == "" || q.Value != 250 {
		t.Fatalf("aynı ölçü: %+v", q)
	}
	SetProblemMeasure(&q, 0.0133, 0.005, "error_rate")
	if q.AISummary != "" || q.AISummaryAt != 0 || q.Metric != "error_rate" {
		t.Fatalf("ölçü değişti: %+v", q)
	}
}

// leakSummaryScanner — namedColScanner + ai_summary kolonuna sızıntılı metin.
type leakSummaryScanner struct {
	namedColScanner
	summary string
}

func (s leakSummaryScanner) Scan(dst ...any) error {
	if err := s.namedColScanner.Scan(dst...); err != nil {
		return err
	}
	for i, c := range s.cols {
		if c == "ai_summary" {
			*(dst[i].(*string)) = s.summary
		}
	}
	return nil
}

// Okuma-anı korkuluğu: eski satır okunurken süzülür (UI, MCP, istem).
func TestScanProblemRowSanitizesAISummary(t *testing.T) {
	c := problemCols{Comparator: true, Kind: true}
	cols := projectionColumns(t, problemSelectExprFor(c))
	p, err := scanProblemRow(leakSummaryScanner{namedColScanner{cols: cols},
		"Olası neden: Girdide KÖK-NEDEN HİPOTEZİ bloğu bulunmuyor. Hata arttı."}, c)
	if err != nil {
		t.Fatal(err)
	}
	if p.AISummary != "Olası neden: Hata arttı." {
		t.Fatalf("AISummary = %q", p.AISummary)
	}
}

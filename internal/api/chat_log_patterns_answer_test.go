package api

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestLFPlanLogPatterns(t *testing.T) {
	c, err := lfPlanTopErrors(mcptools.LFTopErrorsArgs{Service: "orders-api", Breakdown: "log_patterns", RangeS: 3600})
	if err != nil || c.Answer != lfAnswerLogPatterns || c.RangeS != 3600 {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err = lfPlanTopErrors(mcptools.LFTopErrorsArgs{Breakdown: "log_patterns"}); err == nil {
		t.Fatal("servis gerekli")
	}
}

func TestRenderLogPatterns(t *testing.T) {
	to := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	ns := func(m int) int64 { return from.Add(time.Duration(m) * time.Minute).UnixNano() }
	groups := []logstore.SignatureGroup{
		{Template: "ORA-00060 deadlock", Count: 28, FirstSeen: ns(1), LastSeen: ns(50), New: true},
		{Template: "insufficient funds", Count: 66, FirstSeen: ns(2), LastSeen: ns(59), PrevCount: 60},
		{Template: "loan declined", Count: 59, FirstSeen: ns(3), LastSeen: ns(58), PrevCount: 10},
	}
	full := &logstore.PatternsResult{Groups: groups, Sampled: 153, Total: 153, Cap: 2000, Distinct: 3}
	cut := &logstore.PatternsResult{Groups: groups, Sampled: 2000, Total: 9000, Cap: 2000, Distinct: 3, CoveredFromNs: ns(40), CoveredToNs: ns(60)}
	for _, c := range []struct {
		name      string
		v         logPatternsView
		want, not []string
	}{
		{"tam", logPatternsView{Res: full, HasBase: true}, []string{"son 1sa", "153 hata logu", "66 kez (%43,1)", "önceki eşit süre 60", "önceki eşit sürede yok", "ilk 2026-11-01T11:02:00Z"}, []string{"örnek"}},
		{"kesik", logPatternsView{Res: cut}, []string{"en yeni 2.000", "2026-11-01T11:40:00Z"}, []string{"önceki"}},
		{"taban okunamadı", logPatternsView{Res: full, BaseErr: errors.New("x")}, []string{"Önceki eşit süre okunamadı"}, []string{"sürede yok"}},
		{"hata yok", logPatternsView{Res: &logstore.PatternsResult{Cap: 2000}}, []string{"hata seviyesinde log satırı yok"}, nil},
		{"düzey düştü", logPatternsView{Res: full, AllLevels: true}, []string{"hata seviyesinde log yok; bütün düzeyler okundu"}, nil},
	} {
		c.v.Service, c.v.From, c.v.To = "orders-api", from, to
		got := renderFrequentPatternsTR(c.v)
		if i, j := strings.Index(got, "insufficient"), strings.Index(got, "ORA-00060"); i > j {
			t.Errorf("%s: en sık desen önce gelmeli\n%s", c.name, got)
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q yok\n%s", c.name, w, got)
			}
		}
		for _, w := range c.not {
			if strings.Contains(got, w) {
				t.Errorf("%s: %q olmamalı\n%s", c.name, w, got)
			}
		}
		if len(got) > logPatternsMaxBytes {
			t.Errorf("%s: %d B", c.name, len(got))
		}
	}
}

func TestLogAnalysisAsk(t *testing.T) {
	svcs := []string{"orders-api", "billing-api"}
	for q, want := range map[string]string{
		"orders-api loglarını analiz et":                "orders-api",
		"orders-api son 1 saat loglarını incele":        "orders-api",
		"orders-api log desenleri neler":                "orders-api",
		"orders-api loglarında timeout ara":             "",
		"loglarını analiz et":                           "",
		"orders-api ve billing-api loglarını analiz et": "",
		"orders-api'yi analiz et":                       "",
	} {
		if got := logAnalysisAsk(q, svcs); got != want {
			t.Errorf("%q → %q, beklenen %q", q, got, want)
		}
	}
}

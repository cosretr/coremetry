package mcptools

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
)

// v0.10.2665 — "seviye bilinmiyor ≠ hata yok": araç sonucu (açıklaması değil)
// kapsamın çoğunluğu seviyesizken bunu düz Türkçe söyler.

func TestLogSeverityCoverageNote(t *testing.T) {
	if logSeverityCoverageNote(3, 0.9) != "" {
		t.Error("ERROR sayıldıysa not yok")
	}
	if logSeverityCoverageNote(0, logstore.UnknownSeverityNoteThreshold-0.01) != "" {
		t.Error("eşik altında not yok")
	}
	if n := logSeverityCoverageNote(0, logstore.UnknownSeverityNoteThreshold); !strings.Contains(n, "seviye bilgisi yok") {
		t.Errorf("eşikte not: %q", n)
	}
}

func TestLogHistogramPayload_SeverityCoverage(t *testing.T) {
	series := []logstore.LogSeries{
		{Name: "INFO", Points: []logstore.LogPoint{{T: 1, V: 30}}},
		{Name: "OTHER", Points: []logstore.LogPoint{{T: 1, V: 70}}},
	}
	out := logHistogramPayload("svc-a", "", "elasticsearch", 3600, 60, series)
	if out["unknown_severity_share"] != 0.7 {
		t.Errorf("pay = %v", out["unknown_severity_share"])
	}
	if n, _ := out["severity_coverage"].(string); !strings.Contains(n, "%70'inde seviye bilgisi yok") {
		t.Errorf("not = %q", n)
	}
	series = append(series, logstore.LogSeries{Name: "ERROR", Points: []logstore.LogPoint{{T: 1, V: 1}}})
	if _, ok := logHistogramPayload("svc-a", "", "elasticsearch", 3600, 60, series)["severity_coverage"]; ok {
		t.Error("ERROR varken not olmamalı")
	}
	if _, ok := logHistogramPayload("svc-a", "", "elasticsearch", 3600, 60, series[:1])["unknown_severity_share"]; ok {
		t.Error("OTHER yokken pay alanı olmamalı")
	}
}

type covStore struct {
	logstore.Store
	c     logstore.SeverityCoverage
	calls int
	got   logstore.Filter
}

func (s *covStore) SeverityCoverage(_ context.Context, f logstore.Filter) (logstore.SeverityCoverage, error) {
	s.calls++
	s.got = f
	return s.c, nil
}

func TestProbeLogSeverityCoverage(t *testing.T) {
	st := &covStore{c: logstore.NewSeverityCoverage(100, 90)}
	if n := probeLogSeverityCoverage(context.Background(), st, logstore.Filter{SeverityMin: 17, Service: "svc-a"}, time.Second); !strings.Contains(n, "%90'") {
		t.Errorf("not = %q", n)
	}
	if st.got.Service != "svc-a" {
		t.Error("kapsam aynen iletilmeli")
	}
	calls := st.calls
	if probeLogSeverityCoverage(context.Background(), st, logstore.Filter{}, time.Second) != "" || st.calls != calls {
		t.Error("seviye süzgeci yokken okuma yok")
	}
	if probeLogSeverityCoverage(context.Background(), st, logstore.Filter{SeverityMin: 17}, time.Millisecond) != "" || st.calls != calls {
		t.Error("bütçe yetmezse okuma yok")
	}
	st.c = logstore.NewSeverityCoverage(100, 10)
	if probeLogSeverityCoverage(context.Background(), st, logstore.Filter{SeverityMin: 17}, time.Second) != "" {
		t.Error("eşik altında not yok")
	}
}

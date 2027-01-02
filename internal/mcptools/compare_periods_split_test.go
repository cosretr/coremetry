package mcptools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestComparePeriodsSplitsByEnvInChat(t *testing.T) {
	f := &cpFakeReader{names: []string{"checkout"}, envs: map[time.Time][]string{cpT0: {"int", "uat", "prod", "prep"}},
		raw: chstore.PeriodCompareRaw{RED: [2]chstore.PeriodRED{{Requests: 900, Errors: 9, P95Ms: 120, Buckets: 12}, {}}}}
	out, err := runComparePeriods(WithChatReads(cpAnchoredCtx()), Deps{}, f, cpArgs(), cpWall)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	s := string(b)
	m := out.(cpEnvelope)
	rows := m["environments"].([]map[string]any)
	if f.reads != cpSplitEnvMax || len(rows) != cpSplitEnvMax || rows[0]["env"] != "prod" || f.gotScope.Env == "" {
		t.Fatalf("okuma=%d %s", f.reads, s)
	}
	if rows[0]["deltas"] != nil || !strings.Contains(s, `"no_data":true`) || !strings.Contains(s, `"envs_not_read":["uat"]`) || strings.Contains(s, "env zorunlu") {
		t.Errorf("%s", s)
	}
	f.readErr = errors.New("dial tcp: connection refused")
	out, err = runComparePeriods(WithChatReads(cpAnchoredCtx()), Deps{}, f, cpArgs(), cpWall)
	b, _ = json.Marshal(out)
	if err != nil || !strings.Contains(string(b), "veri yok denemez") {
		t.Errorf("%v %s", err, b)
	}
	if _, err = runComparePeriods(context.WithValue(cpAnchoredCtx(), chatReadsKey{}, false), Deps{}, f, cpArgs(), cpWall); err == nil {
		t.Error("v1 ve dış istemci reddi almalı")
	}
}

type cpGapReader struct {
	cpFakeReader
	cov float64
	err error
}

func (g *cpGapReader) FleetDataCoverage(context.Context, time.Time, time.Time) (float64, time.Time, error) {
	return g.cov, time.Time{}, g.err
}

func TestComparePeriodsNamesFleetGap(t *testing.T) {
	for want, g := range map[string]*cpGapReader{
		"toplama boşluğu":               {},
		"öbür servislerden veri var":    {cov: 3600},
		"filonun verisi var mı okunama": {err: errors.New("zaman aşımı")},
	} {
		g.names = []string{"checkout"}
		g.raw.RED[0] = chstore.PeriodRED{Requests: 900, Buckets: 12}
		out, err := runComparePeriods(WithChatReads(cpAnchoredCtx()), Deps{}, g, cpArgs(), cpWall)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Join(out.(cpEnvelope)["notes"].([]string), "\n"); !strings.Contains(n, "referans penceresinde") || !strings.Contains(n, want) || strings.Contains(n, "sorun penceresinde HİÇBİR") {
			t.Errorf("%q yok:\n%s", want, n)
		}
	}
}

// Ortamların hepsi boşsa neden çok ortamlı serviste de söylenir.
func TestComparePeriodsSplitNamesFleetGap(t *testing.T) {
	for want, g := range map[string]*cpGapReader{"toplama boşluğu": {}, "öbür servislerden veri var": {cov: 3600}} {
		g.names = []string{"checkout"}
		g.envs = map[time.Time][]string{cpT0: {"prod", "uat"}}
		g.raw.RED[0] = chstore.PeriodRED{Requests: 900, Buckets: 12}
		out, err := runComparePeriods(WithChatReads(cpAnchoredCtx()), Deps{}, g, cpArgs(), cpWall)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Join(out.(cpEnvelope)["notes"].([]string), "\n"); strings.Count(n, "referans penceresinde") != 1 || !strings.Contains(n, want) || strings.Contains(n, "sorun penceresinde") {
			t.Errorf("%q yok:\n%s", want, n)
		}
	}
}

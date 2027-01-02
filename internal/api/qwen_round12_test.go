package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

var r12Loc = time.FixedZone("TRT", 3*3600)

// Problem satırında kayıttaki değer ile şu anki ölçüm ayrı adla, yan yana.
func TestProblemLineRecordAndNow(t *testing.T) {
	now := time.Date(2027, 1, 2, 7, 15, 0, 0, time.UTC)
	p := chstore.Problem{ID: "a", Service: "orders", RuleName: "Critical error rate (5 min)", Metric: "error_rate",
		Value: 23.4, Threshold: 15, Status: "open", Severity: "critical", StartedAt: now.Add(-3 * time.Hour).UnixNano()}
	stamp := func(x time.Time) string { return stampIn(x, "15:04", r12Loc) }
	cur := mcptools.ProblemNowTR(p, chstore.ProblemNow{Value: 7.8, HasData: true, From: now.Add(-10 * time.Minute), To: now}, true, stamp)
	got := renderProblemsEvidenceTR([]chstore.Problem{p}, "", "", now, problemsTotal{n: 1, known: true}, map[string]string{"a": cur})
	for _, want := range []string{"kayıttaki değer %23.40 / eşik %15.00", "şu an %7.80 (10:05 – 10:15, eşiğin altında)",
		"kural: Critical error rate (5 dk'lık ölçüm)", "Problem'in süresi DEĞİLDİR", "şu an ölçülmedi de"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q yok:\n%s", want, got)
		}
	}
	if old := renderProblemsEvidenceTR([]chstore.Problem{p}, "", "", now, problemsTotal{n: 1, known: true}); strings.Contains(old, "kayıttaki") || strings.Contains(old, "kural:") {
		t.Errorf("v1 satırı değişti: %s", old)
	}
}

func TestRelativeTimesCarryLocalClock(t *testing.T) {
	now := time.Date(2027, 1, 1, 22, 30, 0, 0, time.UTC) // yerelde 02.01 01:30
	at := now.Add(-3 * time.Hour).UnixNano()             // yerelde 01.01 22:30
	const want = "3sa önce, 01.01 22:30"
	sum := teamSummary{DeploysOK: true, Deploys: []chstore.RecentDeployEntry{{Service: "orders", Version: "v2", FirstSeenNs: at}}}
	dep := []guidedDeployRef{{Service: "orders", Version: "v2", TimeNs: at, At: agoClockTR(at, r12Loc)}}
	for name, got := range map[string]string{
		"takım deploy":    renderTeamSummaryTR("t", 1, sum, 3600, "", now, r12Loc),
		"deploy":          renderDeployEvidenceTR(dep, nil, 24*time.Hour, now),
		"takım exception": teamOverviewExcLineTR(1, exGroupLine{Type: "X", LastSeen: at}, now, r12Loc),
		"monitör":         monitorResultTR(chstore.MonitorResult{Time: at, Status: "up"}, now, r12Loc),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%s: %s", name, got)
		}
	}
	if got := renderTeamSummaryTR("t", 1, sum, 3600, "", now, nil); !strings.Contains(got, "(3sa önce)") {
		t.Errorf("v2 dışı değişti: %s", got)
	}
}

func TestOperationMessagesSayShorterWindow(t *testing.T) {
	to := time.Date(2027, 1, 2, 7, 0, 0, 0, time.UTC)
	prof := chstore.ErrorProfile{From: to.Add(-time.Hour), To: to, TotalErrors: 371,
		Rows: []chstore.ErrorProfileRow{{Messages: []chstore.ErrorMessageCount{{Message: "boom", Count: 371}}}}}
	if got := opErrMessagesTR(prof, r12Loc, 3*3600); !strings.Contains(got, "YALNIZ son 1sa; üstteki toplamlar son 3sa;") {
		t.Errorf("%s", got)
	}
	if got := opErrMessagesTR(prof, r12Loc, 3600); strings.Contains(got, "YALNIZ") {
		t.Errorf("aynı pencere: %s", got)
	}
}

func TestHealthEvidenceWindowOnlyV2(t *testing.T) {
	r := mcptools.ServiceHealthReport{WindowS: 3 * 3600}
	r.ErrorOps = mcptools.HROps{Status: mcptools.HRStatusOK, Source: "spans", WindowS: 3600, Rows: []mcptools.HROp{{Operation: "a", Errors: 1}}}
	if got := composeServiceHealthEvidenceTR(svcHealthParts{Report: &r, V2: true}); !strings.Contains(got, "YALNIZ son 1 sa") {
		t.Errorf("v2: %s", got)
	}
	if got := composeServiceHealthEvidenceTR(svcHealthParts{Report: &r}); strings.Contains(got, "YALNIZ") {
		t.Errorf("v1 değişti: %s", got)
	}
}

type excReaderWithRED struct {
	*fakeExcDetailReader
	red chstore.ServiceWindowRED
	err error
}

func (f excReaderWithRED) ServiceWindowRED(context.Context, string, time.Time, time.Time) (chstore.ServiceWindowRED, error) {
	return f.red, f.err
}

// "Bu grup exception'ların %80'i" toplam hatanın %80'i demek değildir.
func TestExceptionShareOfAllErrors(t *testing.T) {
	prev := excDetailReadFn
	t.Cleanup(func() { excDetailReadFn = prev })
	run := func(red chstore.ServiceWindowRED, err error) string {
		excDetailReadFn = func(*Server) excDetailReader { return excReaderWithRED{excDetailFixture(), red, err} }
		res, rerr := runExcDetail(t, mcptools.LFTopErrorsArgs{Service: "orders", Exception: "IllegalStateException"})
		if rerr != nil {
			t.Fatal(rerr)
		}
		return res.Evidence
	}
	if got := run(chstore.ServiceWindowRED{Errors: 1000}, nil); !strings.Contains(got, "toplam hatanın yaklaşık %12'i, hataların ÇOĞU bu exception değil") {
		t.Errorf("%s", got)
	}
	if got := run(chstore.ServiceWindowRED{Errors: 130}, nil); strings.Contains(got, "ÇOĞU") || !strings.Contains(got, "hatalı span toplamı 130") {
		t.Errorf("%s", got)
	}
	if got := run(chstore.ServiceWindowRED{Errors: 20}, nil); strings.Contains(got, "%100") || !strings.Contains(got, "payı hesaplanamaz") {
		t.Errorf("exception hatalı span'den çok: %s", got)
	}
	if got := run(chstore.ServiceWindowRED{Errors: 118}, nil); !strings.Contains(got, "yaklaşık %100") {
		t.Errorf("kova farkı: %s", got)
	}
	if got := run(chstore.ServiceWindowRED{}, errors.New("boom")); !strings.Contains(got, "payı ölçülemedi") {
		t.Errorf("%s", got)
	}
}

// Dünkü exception saatleri gün yazılmadan anlatılıyordu.
func TestToolResultMarksOtherDay(t *testing.T) {
	now := time.Date(2027, 1, 2, 7, 15, 0, 0, time.UTC)
	in := `{"evidence":"13 kez, ilk 2026-12-30T10:39:00+03:00, son 2027-01-01T12:17:37+03:00, yeni; son 2027-01-02T09:00:00+03:00","from_iso":"2027-01-01T10:00:00+03:00"}`
	want := `{"evidence":"13 kez, ilk 2026-12-30T10:39:00+03:00 (30 Aralık), son 2027-01-01T12:17:37+03:00 (dün), yeni; son 2027-01-02T09:00:00+03:00","from_iso":"2027-01-01T10:00:00+03:00"}`
	if got := markOtherDayTR(in, now, r12Loc); got != want {
		t.Errorf("%s", got)
	}
	ctx := withViewerLoc(withCosreV2Loop(context.Background()), r12Loc)
	at := time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)
	if got := localizeToolResultForModel(ctx, "son "+at, "son "+at, false); !strings.Contains(got, "(dün)") {
		t.Errorf("modele giden kopya: %s", got)
	}
	if got := localizeToolResultForModel(context.Background(), "son "+at, "son "+at, false); got != "son "+at {
		t.Errorf("v2 dışı değişti: %s", got)
	}
}

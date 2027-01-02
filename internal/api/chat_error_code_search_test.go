package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

type fakeCodeLogs struct {
	logstore.Store
	series []logstore.LogSeries
	err    error
	part   bool // kısmi yanıt
	filter logstore.Filter
}

func (f *fakeCodeLogs) Search(context.Context, logstore.Filter) (*logstore.Page, error) {
	return &logstore.Page{}, nil
}

func (f *fakeCodeLogs) Histogram(ctx context.Context, fl logstore.Filter, _ int, g string) ([]logstore.LogSeries, error) {
	f.filter = fl
	if g != "service" {
		return nil, errors.New("servis kırılımı beklenir")
	}
	if f.part {
		logstore.NotePartialHistogram(ctx, "soft timeout")
	}
	return f.series, f.err
}

type fakeCodeSpans struct {
	res     chstore.ErrorMessageResult
	wideErr error
	queries []chstore.ErrorMessageQuery
}

func (f *fakeCodeSpans) ErrorMessageSearch(_ context.Context, q chstore.ErrorMessageQuery) (chstore.ErrorMessageResult, error) {
	f.queries = append(f.queries, q)
	if q.Wide && f.wideErr != nil {
		return chstore.ErrorMessageResult{}, f.wideErr
	}
	r := f.res
	r.From, r.To, r.Clamped = q.From, q.To, !q.Wide && q.To.Sub(q.From) > time.Hour
	if r.Clamped {
		r.From = q.To.Add(-time.Hour)
	}
	return r, nil
}
func (f *fakeCodeSpans) ServiceWindowRED(context.Context, string, time.Time, time.Time) (chstore.ServiceWindowRED, error) {
	return chstore.ServiceWindowRED{}, nil
}

func TestSpecificErrorCode(t *testing.T) {
	for q, want := range map[string]string{
		"ORA-00060 ne zaman başladı": "ORA-00060", "ora-01555'i araştır": "ORA-01555", "TNS-12541 var mı?": "TNS-12541",
		"timeout var mı": "", "INC-00060": "", "FLORA-00060": "", "ORA-000601234": "",
	} {
		if got := specificErrorCode(q); got != want {
			t.Errorf("%q → %q, beklenen %q", q, got, want)
		}
	}
}

// Takımı bilinmeyen kullanıcı özgül kodu sorduğunda takım sorulmaz; kod filoda,
// istenen pencerede hem span'lerde hem loglarda aranır.
func TestErrorCodeSearchFleetWide(t *testing.T) {
	old := errSearchReadFn
	t.Cleanup(func() { errSearchReadFn = old })
	to := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	from := to.Add(-24 * time.Hour)
	at := func(h int) int64 { return from.Add(time.Duration(h) * time.Hour).UnixNano() }
	logs := []logstore.LogSeries{
		{Name: "orders-api", Points: []logstore.LogPoint{{T: at(8), V: 5}, {T: at(20), V: 2}}},
		{Name: "billing-api", Points: []logstore.LogPoint{{T: at(7), V: 0}, {T: at(9), V: 9}}},
		{Name: "OTHER", Points: []logstore.LogPoint{{T: at(9), V: 4}}},
	}
	spans := chstore.ErrorMessageResult{Total: 3, GroupCount: 1, FirstSeen: at(10), LastSeen: at(11), Groups: []chstore.ErrorMessageGroup{{Service: "orders-api", Count: 3, Message: "ORA-00060"}}}
	for _, c := range []struct {
		name      string
		logs      *fakeCodeLogs
		sp        *fakeCodeSpans
		want, not []string
	}{
		{"loglarda", &fakeCodeLogs{series: logs}, &fakeCodeSpans{}, []string{"20 log satırı", "en az 2 servis", "billing-api 9", "orders-api 7", "diğer servisler 4", "Hatalı span'lerde geçmiyor"}, nil},
		{"ikisinde", &fakeCodeLogs{series: logs}, &fakeCodeSpans{res: spans}, []string{"20 log satırı", "3 hatalı span", "orders-api 3"}, nil},
		{"span geniş okunamadı", &fakeCodeLogs{series: logs}, &fakeCodeSpans{res: spans, wideErr: errors.New("timeout")}, []string{"Span'lerde yalnız 01/11"}, nil},
		{"log okunamadı", &fakeCodeLogs{err: errors.New("timeout")}, &fakeCodeSpans{}, []string{"Loglar okunamadı"}, []string{"Loglarda geçmiyor", "hiçbir yerde"}},
		{"kısmi ve boş", &fakeCodeLogs{part: true}, &fakeCodeSpans{}, []string{"tamamlanamadı", "bilinmiyor"}, []string{"Loglarda geçmiyor"}},
		{"kısmi ve sayılı", &fakeCodeLogs{series: logs, part: true}, &fakeCodeSpans{}, []string{"en az 20 log satırı", "en az 2 servis", "alt sınırdır"}, nil},
		{"geçmiş pencere", &fakeCodeLogs{}, &fakeCodeSpans{}, []string{"01/11", "Loglarda geçmiyor"}, []string{"son 1gün", "son 1sa"}},
		{"yok", &fakeCodeLogs{}, &fakeCodeSpans{}, []string{"Loglarda geçmiyor", "Hatalı span'lerde geçmiyor"}, []string{"okunamadı"}},
	} {
		errSearchReadFn = func(*Server) errSearchReader { return c.sp }
		s := &Server{logs: c.logs}
		cp := &lfRecorder{}
		ctx := withV2LoopPlan(context.Background(), &v2LoopPlan{Scope: userScope{Reason: scopeReasonNoTeam}})
		ok, err := s.lfErrorSearch(ctx, cp, guidedRoute{}, "ora-00060", from, to)
		if !ok || err != nil {
			t.Fatalf("%s: %v %v", c.name, ok, err)
		}
		if c.logs.filter.Search != `"ORA-00060"` || !c.logs.filter.From.Equal(from) {
			t.Errorf("%s: log süzgeci %+v", c.name, c.logs.filter)
		}
		for _, w := range c.want {
			if !strings.Contains(cp.text, w) {
				t.Errorf("%s: %q yok\n%s", c.name, w, cp.text)
			}
		}
		for _, w := range c.not {
			if strings.Contains(cp.text, w) {
				t.Errorf("%s: %q olmamalı\n%s", c.name, w, cp.text)
			}
		}
	}
}

// testWinLabel — saati sabit pencere etiketi.
func testWinLabel(now time.Time) func(from, to time.Time) string {
	return func(from, to time.Time) string { return slowWindowTR(from, to, now, time.UTC) }
}

// ClickHouse kırılımı 20 serviste kesilir: toplam ve servis sayısı kesin yazılmaz.
func TestErrorCodeCountsAreLowerBoundWhenCut(t *testing.T) {
	l := errCodeLogs{Total: 20, First: 1, Last: 2}
	for i := 0; i < errCodeCHGroups; i++ {
		l.Services = append(l.Services, excNamedCount{Name: "svc", Count: 1})
	}
	got := renderErrorCodeTR("ORA-00060", "bütün servisler", l, chstore.ErrorMessageResult{}, nil, time.Unix(0, 0), time.Unix(86400, 0), testWinLabel(time.Unix(86400, 0)))
	if !strings.Contains(got, "en az 20 log satırı, en az 20 servis") {
		t.Fatal(got)
	}
}

func TestErrorCodeDefaultsToADay(t *testing.T) {
	c, err := lfPlanTopErrors(mcptools.LFTopErrorsArgs{Contains: "ORA-00060"})
	if err != nil || c.RangeS != 86400 {
		t.Fatalf("%d %v", c.RangeS, err)
	}
	if c, _ = lfPlanTopErrors(mcptools.LFTopErrorsArgs{Contains: "ORA-00060", RangeS: 3600}); c.RangeS != 3600 {
		t.Fatalf("yazılmış pencere korunur: %d", c.RangeS)
	}
	if c, _ = lfPlanTopErrors(mcptools.LFTopErrorsArgs{Contains: "timeout"}); c.RangeS != 3600 {
		t.Fatalf("genel sözcük 1 saat kalır: %d", c.RangeS)
	}
}

func TestErrorCodeAsk(t *testing.T) {
	for q, want := range map[string]bool{
		"ORA-00060 ne zaman başladı, hangi servislerde kaç kez?": true,
		"ORA-00060 hatası var mı?":                               true,
		"ORA-00060 nedir?":                                       false,
		"ORA-00060 ne anlama geliyor?":                           false,
		"ORA-00060 nasıl çözülür?":                               false,
		"timeout ne zaman başladı?":                              false,
	} {
		if _, ok := errorCodeAsk(q); ok != want {
			t.Errorf("%q: %v", q, ok)
		}
	}
}

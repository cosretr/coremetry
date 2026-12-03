package mcptools

// query_logs_test.go — query_logs derinleştirmesi: pod, order, match, exclude,
// data.summary / totalMatched, süzgeçli boş sonuçta kapsam yoklaması ve
// parametresiz çağrının geriye uyumluluğu.

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logql"
	"github.com/cilcenk/coremetry/internal/logstore"
)

// qlSeqStore — her Search çağrısının süzgecini kaydeder ve sıradaki sayfayı
// döner (son sayfa tekrar eder).
type qlSeqStore struct {
	*stubLogStore
	pages   []*logstore.Page
	filters []logstore.Filter
}

func (s *qlSeqStore) Search(_ context.Context, f logstore.Filter) (*logstore.Page, error) {
	s.filters = append(s.filters, f)
	i := len(s.filters) - 1
	if i >= len(s.pages) {
		i = len(s.pages) - 1
	}
	return s.pages[i], nil
}

func newQLSeq(pages ...*logstore.Page) *qlSeqStore {
	return &qlSeqStore{stubLogStore: &stubLogStore{}, pages: pages}
}

func TestQLBuildSearch(t *testing.T) {
	cases := []struct {
		name, plain, match, excl string
		want                     string
		words                    int
		warn                     bool
	}{
		{"empty", "", qlMatchPhrase, "", "", 0, false},
		{"phrase default = legacy", "connection refused", qlMatchPhrase, "", `"connection refused"`, 0, false},
		{"all words", "connection refused pool", qlMatchAllWords, "", `"connection" AND "refused" AND "pool"`, 3, false},
		{"any word", "timeout refused", qlMatchAnyWord, "", `"timeout" OR "refused"`, 2, false},
		{"single word = phrase", "timeout", qlMatchAnyWord, "", `"timeout"`, 0, false},
		{"dedupe", "a a b", qlMatchAllWords, "", `"a" AND "b"`, 2, false},
		{"cap 6 words", "w1 w2 w3 w4 w5 w6 w7 w8", qlMatchAnyWord, "", `"w1" OR "w2" OR "w3" OR "w4" OR "w5" OR "w6"`, 6, true},
		{"exclude only", "", qlMatchPhrase, "health check", `NOT "health check"`, 0, false},
		{"phrase + exclude", "timeout", qlMatchPhrase, "health", `"timeout" AND NOT "health"`, 0, false},
		{"all + exclude", "a b", qlMatchAllWords, "c", `"a" AND "b" AND NOT "c"`, 2, false},
		{"any + exclude parenthesised", "a b", qlMatchAnyWord, "c", `("a" OR "b") AND NOT "c"`, 2, false},
		{"syntax stays literal", "level:error* OR x?", qlMatchAnyWord, "", `"level:error*" OR "OR" OR "x?"`, 3, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, words, warn := qlBuildSearch(c.plain, c.match, c.excl)
			if got != c.want || len(words) != c.words || (warn != "") != c.warn {
				t.Fatalf("qlBuildSearch = %q words=%v warn=%q; want %q words=%d warn=%v", got, words, warn, c.want, c.words, c.warn)
			}
			if got == "" {
				return
			}
			// İki arka uç da mevcut arama yolundan aynı ifadeyi kurar: logql ayrıştırır,
			// ES'e KQL olarak (Lucene'e özgü sözdizimi yok) gider, CH'de joker (ilike)
			// yüklemi DOĞMAZ — her parça literal.
			if _, err := logql.Parse(got); err != nil {
				t.Fatalf("logql.Parse(%q): %v", got, err)
			}
			tr, pe := logql.ToES(got, false)
			if pe != nil || tr.Lang != logql.LangKQL || tr.Query != got {
				t.Fatalf("ToES(%q) = %+v, %v", got, tr, pe)
			}
			sql, _ := chstore.LogSearchConjunct(got)
			if sql == "" || strings.Contains(sql, "ilike") || strings.Contains(sql, "like(") {
				t.Fatalf("CH conjunct(%q) = %q", got, sql)
			}
			if c.excl != "" && !strings.Contains(sql, "NOT ") {
				t.Fatalf("CH conjunct lacks NOT: %q", sql)
			}
		})
	}
}

func TestQLSummarize(t *testing.T) {
	if qlSummarize(nil) != nil {
		t.Fatal("boş satır → nil özet")
	}
	var rows []qlRow
	for i, p := range []string{"p-a", "p-b", "p-a", "", "p-c", "p-d", "p-e", "p-f", "p-a", "p-b"} {
		sev := "ERROR"
		if i%3 == 0 {
			sev = "WARN"
		}
		rows = append(rows, qlRow{TsMs: int64(100 - i), Severity: sev, Pod: p})
	}
	s := qlSummarize(rows)
	if s.Rows != 10 || s.FirstTsMs != 91 || s.LastTsMs != 100 || !strings.HasPrefix(s.Of, "returned_rows_only") {
		t.Fatalf("summary = %+v", s)
	}
	if s.Severity["ERROR"] != 6 || s.Severity["WARN"] != 4 {
		t.Fatalf("severity = %v", s.Severity)
	}
	want := []qlPodCount{{"p-a", 3}, {"p-b", 2}, {"p-c", 1}, {"p-d", 1}, {"p-e", 1}}
	if !reflect.DeepEqual(s.TopPods, want) {
		t.Fatalf("topPods = %v", s.TopPods)
	}
}

func qlLogs(n int) []*logstore.LogRecord {
	out := make([]*logstore.LogRecord, n)
	for i := range out {
		out[i] = &logstore.LogRecord{Timestamp: int64(i+1) * 1e9, Severity: 17, Body: "boom", ServiceName: "svc-a",
			ResourceAttributes: map[string]string{"k8s.pod.name": "pod-1"}}
	}
	return out
}

func TestQueryLogsNewParams(t *testing.T) {
	cases := []struct {
		name  string
		args  map[string]any
		pages []*logstore.Page
		check func(t *testing.T, r cosreResult, fs []logstore.Filter)
	}{
		{"pod alone is enough", map[string]any{"pod": "pod-1", "cluster": "c-1"}, []*logstore.Page{{Logs: qlLogs(2)}}, func(t *testing.T, r cosreResult, fs []logstore.Filter) {
			if !r.OK || fs[0].Pod != "pod-1" || fs[0].Service != "" || fs[0].Cluster != "c-1" || r.Request["pod"] != "pod-1" {
				t.Fatalf("r=%+v f=%+v", r, fs[0])
			}
			if !strings.Contains(r.Evidence.Query, "pod='pod-1'") {
				t.Fatalf("evidence = %s", r.Evidence.Query)
			}
		}},
		{"pod unapplied is reported", map[string]any{"pod": "pod-1"}, []*logstore.Page{{Logs: qlLogs(1), UnappliedFilters: []string{"pod"}}}, func(t *testing.T, r cosreResult, _ []logstore.Filter) {
			if d := r.Data.(qlData); len(d.Unapplied) == 0 || d.Unapplied[0] != "pod" || !strings.Contains(strings.Join(r.Warnings, "|"), "pod filtresi uygulanamadı") {
				t.Fatalf("unapplied=%v warnings=%v", d.Unapplied, r.Warnings)
			}
		}},
		{"order oldest", map[string]any{"service": "svc-a", "order": "first"}, []*logstore.Page{{Logs: qlLogs(1)}}, func(t *testing.T, r cosreResult, fs []logstore.Filter) {
			if !fs[0].Ascending || r.Request["order"] != qlOrderOldest || !strings.Contains(r.Evidence.Query, "ORDER BY time ASC") {
				t.Fatalf("f=%+v req=%v q=%s", fs[0], r.Request, r.Evidence.Query)
			}
		}},
		{"order unknown → newest + warning", map[string]any{"service": "svc-a", "order": "random"}, []*logstore.Page{{Logs: qlLogs(1)}}, func(t *testing.T, r cosreResult, fs []logstore.Filter) {
			if fs[0].Ascending || r.Request["order"] != nil || len(r.Warnings) != 1 {
				t.Fatalf("f=%+v warnings=%v", fs[0], r.Warnings)
			}
		}},
		{"match any_word + exclude", map[string]any{"service": "svc-a", "text": "timeout refused", "match": "any", "exclude": `health"check`}, []*logstore.Page{{Logs: qlLogs(1)}}, func(t *testing.T, r cosreResult, fs []logstore.Filter) {
			if fs[0].Search != `("timeout" OR "refused") AND NOT "health check"` || r.Request["match"] != qlMatchAnyWord || r.Request["exclude"] != "health check" {
				t.Fatalf("search=%q req=%v", fs[0].Search, r.Request)
			}
			if !strings.Contains(r.Evidence.Query, `body:(("timeout" OR "refused") AND NOT "health check")`) {
				t.Fatalf("evidence = %s", r.Evidence.Query)
			}
		}},
		{"match without text ignored", map[string]any{"service": "svc-a", "match": "all_words"}, []*logstore.Page{{Logs: qlLogs(1)}}, func(t *testing.T, r cosreResult, fs []logstore.Filter) {
			if fs[0].Search != "" || r.Request["match"] != nil || len(r.Warnings) != 1 {
				t.Fatalf("search=%q warnings=%v", fs[0].Search, r.Warnings)
			}
		}},
		{"summary + totalMatched before logs", map[string]any{"service": "svc-a"}, []*logstore.Page{{Logs: qlLogs(3), Total: 10000, TotalIsLowerBound: true}}, func(t *testing.T, r cosreResult, _ []logstore.Filter) {
			d := r.Data.(qlData)
			if d.Summary == nil || d.Summary.Rows != 3 || d.Summary.Severity["ERROR"] != 3 || d.Summary.FirstTsMs != 1000 || d.Summary.LastTsMs != 3000 ||
				len(d.Summary.TopPods) != 1 || d.Summary.TopPods[0] != (qlPodCount{"pod-1", 3}) {
				t.Fatalf("summary = %+v", d.Summary)
			}
			if d.TotalMatched == nil || *d.TotalMatched != 10000 || !d.TotalIsLowerBound {
				t.Fatalf("total = %v lb=%v", d.TotalMatched, d.TotalIsLowerBound)
			}
			b, _ := json.Marshal(d)
			if s := string(b); strings.Index(s, `"summary"`) > strings.Index(s, `"logs"`) || strings.Index(s, `"totalMatched"`) > strings.Index(s, `"logs"`) {
				t.Fatalf("özet satırlardan önce gelmeli: %s", s)
			}
		}},
		{"empty filtered, scope has logs", map[string]any{"service": "svc-a", "text": "nope", "severity": "error"}, []*logstore.Page{{}, {Logs: qlLogs(1)}}, func(t *testing.T, r cosreResult, fs []logstore.Filter) {
			if len(fs) != 2 {
				t.Fatalf("yoklama tek ek sorgu olmalı: %d", len(fs))
			}
			p := fs[1]
			if p.Search != "" || p.SeverityMin != 0 || p.Limit != 1 || !p.SkipTotal || p.Service != "svc-a" || !p.From.Equal(fs[0].From) || !p.To.Equal(fs[0].To) {
				t.Fatalf("probe filter = %+v", p)
			}
			d := r.Data.(qlData)
			if !r.Empty || d.ScopeCheck == nil || d.ScopeCheck.HasLogs == nil || !*d.ScopeCheck.HasLogs ||
				!strings.HasPrefix(r.Message, "veri yok: ") || !strings.Contains(r.Message, "kapsamda log VAR") {
				t.Fatalf("r=%+v sc=%+v", r, d.ScopeCheck)
			}
		}},
		{"empty filtered, scope empty", map[string]any{"pod": "pod-9", "exclude": "noise"}, []*logstore.Page{{}, {}}, func(t *testing.T, r cosreResult, fs []logstore.Filter) {
			d := r.Data.(qlData)
			if len(fs) != 2 || fs[1].Pod != "pod-9" || d.ScopeCheck.HasLogs == nil || *d.ScopeCheck.HasLogs || !strings.Contains(r.Message, "HİÇ log yok") ||
				!strings.Contains(r.Message, "pod=pod-9") || !strings.Contains(r.Message, "hariç=noise") {
				t.Fatalf("r=%+v", r)
			}
		}},
		{"empty unfiltered → no probe", map[string]any{"service": "svc-a"}, []*logstore.Page{{}}, func(t *testing.T, r cosreResult, fs []logstore.Filter) {
			if len(fs) != 1 || r.Data.(qlData).ScopeCheck != nil {
				t.Fatalf("filters=%d", len(fs))
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := newQLSeq(tc.pages...)
			r, err := runQueryLogs(cqCtx(), st, cqRaw(t, tc.args))
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, r, st.filters)
		})
	}
}

// Bütçe yetmezse yoklama koşmaz ve bu söylenir.
func TestQueryLogsProbeSkippedOnBudget(t *testing.T) {
	old := searchLogsTimeout
	searchLogsTimeout = qlProbeMinBudget / 2
	defer func() { searchLogsTimeout = old }()
	st := newQLSeq(&logstore.Page{})
	r, err := runQueryLogs(cqCtx(), st, cqRaw(t, map[string]any{"service": "svc-a", "text": "x"}))
	if err != nil {
		t.Fatal(err)
	}
	d := r.Data.(qlData)
	if len(st.filters) != 1 || d.ScopeCheck == nil || d.ScopeCheck.Skipped != "budget" || !strings.Contains(r.Message, "yoklaması atlandı") {
		t.Fatalf("filters=%d sc=%+v msg=%s", len(st.filters), d.ScopeCheck, r.Message)
	}
}

// Geriye uyumluluk: yeni parametresiz çağrının süzgeci, isteği, kanıt sorgusu,
// mesajı ve satırları eski sözleşmenin AYNISI (ek alanlar yalnız ekleme).
func TestQueryLogsBackwardCompatible(t *testing.T) {
	args := map[string]any{"service": "svc-a", "severity": "error", "text": "connection refused", "env": "prod", "cluster": "c-1", "limit": 5}
	st := newQLSeq(&logstore.Page{Logs: qlLogs(2)})
	r, err := runQueryLogs(cqCtx(), st, cqRaw(t, args))
	if err != nil {
		t.Fatal(err)
	}
	f := st.filters[0]
	if f.Pod != "" || f.Ascending || f.Search != `"connection refused"` || f.SeverityMin != qlOTelErrorFloor || f.Limit != 5 ||
		f.SoftTimeout != searchLogsTimeout-searchLogsSoftMargin || f.SkipTotal {
		t.Fatalf("filter = %+v", f)
	}
	keys := sortedKeys(r.Request)
	if want := []string{"cluster", "env", "from_ms", "limit", "service", "severity", "text", "to_ms", "window"}; !reflect.DeepEqual(keys, want) {
		t.Fatalf("request keys = %v", keys)
	}
	wantQ := "logs[stub] WHERE service='svc-a' AND env='prod' AND cluster='c-1' AND severity_number>=17 AND body:\"connection refused\" AND time>=" +
		sqlLiteral(f.From) + " AND time<" + sqlLiteral(f.To) + " ORDER BY time DESC LIMIT 5"
	if r.Evidence.Query != wantQ || len(r.Warnings) != 0 {
		t.Fatalf("evidence query = %s warnings=%v", r.Evidence.Query, r.Warnings)
	}
	d := r.Data.(qlData)
	if d.HasMore || len(d.Logs) != 2 || d.Logs[0].Pod != "pod-1" || d.Unapplied != nil {
		t.Fatalf("data = %+v", d)
	}
	// Süzgeçsiz boş sonucun mesajı da değişmedi (yoklama yok).
	st2 := newQLSeq(&logstore.Page{})
	r2, _ := runQueryLogs(cqCtx(), st2, cqRaw(t, map[string]any{"service": "svc-a", "env": "prod"}))
	from, to := st2.filters[0].From, st2.filters[0].To
	if want := "veri yok: servis=svc-a, env=prod için " + windowTR(from, to) + " penceresinde log bulunamadı (ClickHouse)"; r2.Message != want {
		t.Fatalf("message = %q\nwant      %q", r2.Message, want)
	}
	// Eski hata yolu: kapsam yoksa bad_args, need=service.
	r3, _ := runQueryLogs(cqCtx(), newQLSeq(&logstore.Page{}), cqRaw(t, map[string]any{"text": "x"}))
	if r3.OK || r3.Error.Code != cosreErrBadArgs || !reflect.DeepEqual(r3.Error.Need, []string{"service"}) {
		t.Fatalf("error = %+v", r3.Error)
	}
}

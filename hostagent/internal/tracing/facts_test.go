package tracing

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

func TestOwnName(t *testing.T) {
	for _, c := range []struct {
		pool  string
		sites []string
		want  string
	}{
		{"OrdersPool", nil, "orderspool"},
		{"Payments  Api (v2)", nil, "payments-api-v2"},
		{"Şube İşlemleri ÇĞÖÜ ıI", nil, "sube-islemleri-cgou-ii"},
		{"a.b_c-d", nil, "a.b_c-d"},
		{".hidden", nil, "hidden"},
		{"支付", nil, "web-01-iis"},
		{"defaultapppool", []string{"Default Web Site"}, "default-web-site"},
		{"DefaultAppPool", []string{"A", "B"}, "web-01-defaultapppool"},
		{"DefaultAppPool", nil, "web-01-defaultapppool"},
		{".NET v4.5 Classic", nil, "web-01-.net-v4.5-classic"},
		{"OrdersPool", []string{"One Site"}, "orderspool"},
		{strings.Repeat("a", 127) + " b", nil, strings.Repeat("a", 127)},
	} {
		got := ownName(iispool.Pool{Name: c.pool, Sites: c.sites}, "WEB 01")
		if got != c.want || !config.ValidServiceName(got) {
			t.Errorf("%q %q: %q, want %q", c.pool, c.sites, got, c.want)
		}
	}
	if got := percent("Şu b,=%"); got != "%C5%9Eu%20b%2C%3D%25" {
		t.Error(got)
	}
}

func TestEvidence(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := t0.Add(time.Hour)
	w := func(after time.Duration, mods ...string) Worker {
		return Worker{PID: 1, Started: t0.Add(after), Modules: mods}
	}
	clr, prof := `C:\x\CLR.dll`, `D:\y\`+nativeDLL
	for name, c := range map[string]struct {
		ws       []Worker
		replaced bool
		state    State
		code     string
	}{
		"idle":                         {nil, false, Waiting, "çalışmıyor"},
		"old process":                  {[]Worker{w(-time.Minute, clr)}, false, Waiting, "yeniden-başlamadı"},
		"old process, old variables":   {[]Worker{w(-time.Minute, clr, prof)}, true, Waiting, "yeniden-başlamadı"},
		"too early to know":            {[]Worker{w(3*time.Second, clr)}, false, Waiting, "yeniden-başlamadı"},
		"early, but it is in there":    {[]Worker{w(3*time.Second, clr, prof)}, false, Active, ""},
		"early, may be the old values": {[]Worker{w(3*time.Second, clr, prof)}, true, Waiting, "yeniden-başlamadı"},
		"new":                          {[]Worker{w(-time.Minute, clr), w(time.Minute, clr, prof)}, true, Active, ""},
		"no request yet":               {[]Worker{w(time.Minute)}, false, Waiting, codeRequest},
		"just started":                 {[]Worker{w(55*time.Minute, clr)}, false, Waiting, "profiler-bekleniyor"},
		"profiler missing":             {[]Worker{w(time.Minute, clr)}, false, Failed, "profiler-yüklenmedi"},
		"cannot look":                  {[]Worker{{PID: 1, Started: t0.Add(time.Minute), Err: "x"}}, false, Waiting, "okunamadı"},
	} {
		if st, why := evidence(c.ws, t0, c.replaced, now); st != c.state || why.Code != c.code {
			t.Errorf("%s: %s %+v", name, st, why)
		}
	}
	if restarted(nil, t0) || restarted([]Worker{w(time.Minute), w(-time.Minute)}, t0) || !restarted([]Worker{w(time.Minute)}, t0) {
		t.Error("restarted")
	}
}

func TestForeignTool(t *testing.T) {
	for m, want := range map[string]string{
		`C:\Program Files\dynatrace\oneagentdotnet64.dll`:       "OneAgent",
		`C:\nr\NewRelic.Profiler.dll`:                           "New Relic",
		`C:\ad\AppDynamics.Profiler_x64.dll`:                    "AppDynamics",
		`C:\el\elastic_apm_profiler.dll`:                        "Elastic",
		`C:\in\InstanaProfiler.dll`:                             "Instana",
		`d:\coremetry\agent\DOTNET\1.20.0\win-x86\` + nativeDLL: "",
		`C:\other\` + nativeDLL:                                 "ayrı kurulmuş bir OpenTelemetry",
		`E:\before\` + nativeDLL:                                "",
		`C:\windows\system32\kernel32.dll`:                      "",
		testRoot + `-copy\1.21.0\win-x64\` + nativeDLL:          "ayrı kurulmuş bir OpenTelemetry",
	} {
		if got := foreignTool([]string{`C:\a.dll`, m}, testRoot, []string{`e:\BEFORE\` + nativeDLL}); got != want {
			t.Errorf("%s: %q, want %q", m, got, want)
		}
	}
}

func TestReleasable(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	traced := &record{Written: t0, Change: &iispool.Change{Keep: true, Vars: []iispool.Var{{Name: "A", Value: "1"}}}}
	bare := &record{Written: t0, Change: &iispool.Change{Keep: true}}
	at := func(d time.Duration, err string, modules ...string) Worker {
		return Worker{Started: t0.Add(d), Modules: modules, Err: err}
	}
	const clr, ours, other = `C:\Windows\clr.dll`, testRoot + `\1.21.0\win-x64\` + nativeDLL, `C:\otel\` + nativeDLL
	old, fresh := at(-time.Minute, ""), at(time.Minute, "")
	day := 24 * time.Hour
	for name, c := range map[string]struct {
		r     *record
		ws    []Worker
		after time.Duration
		want  bool
	}{
		"traced, not restarted":      {traced, []Worker{old}, day, false},
		"traced, one of two":         {traced, []Worker{old, fresh}, day, false},
		"traced, idle, early":        {traced, nil, guardHold - time.Second, false},
		"traced, idle":               {traced, nil, guardHold, true},
		"traced, restarted, early":   {traced, []Worker{fresh}, guardHold - time.Second, false},
		"traced, restarted":          {traced, []Worker{fresh}, guardHold, true},
		"traced, shows it":           {traced, []Worker{at(time.Minute, "", clr, ours)}, guardHold, true},
		"traced, shows the contrary": {traced, []Worker{at(time.Minute, "", clr)}, day, false},
		"started while IIS reads":    {traced, []Worker{at(settle, "")}, day, false},
		"unreadable":                 {traced, []Worker{at(time.Minute, "no access")}, day, false},
		"taken back, not restarted":  {bare, []Worker{old}, day, false},
		"taken back, early":          {bare, []Worker{fresh}, guardHold - time.Second, false},
		"taken back, restarted":      {bare, []Worker{fresh}, guardHold, true},
		"taken back, idle":           {bare, nil, guardHold, true},
		"taken back, still there":    {bare, []Worker{at(time.Minute, "", clr, ours)}, day, false},
		"taken back, not ours":       {bare, []Worker{at(time.Minute, "", clr, other)}, day, true},
		"nothing there":              {nil, []Worker{fresh}, day, false},
	} {
		w := world{now: t0.Add(c.after), root: testRoot}
		if got := w.releasable(c.r, c.ws); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
		for _, w := range []world{{now: w.now, root: testRoot, unread: true}, {now: w.now, root: testRoot, hidden: true}} {
			if w.releasable(c.r, c.ws) {
				t.Errorf("%s: released blindly", name)
			}
		}
	}
}

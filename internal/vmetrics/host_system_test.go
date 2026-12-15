package vmetrics

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestResolveHostSysLabels(t *testing.T) {
	for _, tc := range []struct {
		name, metric string
		present      []string
		host, state  string
		ok           bool
		noteHas      string
	}{
		{"otlp alt çizgili", chstore.HostSysCPUUtil, []string{"cpu", "host_name", "state"}, "host_name", "state", true, ""},
		{"semconv cpu.mode", chstore.HostSysCPUUtil, []string{"cpu_logical_number", "cpu_mode", "host_name"}, "host_name", "cpu_mode", true, ""},
		{"bellek semconv", chstore.HostSysMemUse, []string{"host_name", "system_memory_state"}, "host_name", "system_memory_state", true, ""},
		{"cpu_mode bellekte aday değil", chstore.HostSysMemUse, []string{"host_name", "cpu_mode"}, "host_name", "", false, "durum etiketi yok"},
		{"host_name instance'tan önce", chstore.HostSysMemUse, []string{"instance", "host_name", "state"}, "host_name", "state", true, ""},
		{"yalnız instance", chstore.HostSysMemUse, []string{"instance", "job", "state"}, "instance", "state", true, "instance etiketinden"},
		{"noktalı host düşmez", chstore.HostSysMemUse, []string{"host.name", "instance", "state"}, "", "state", false, "noktalı (host.name)"},
		{"noktalı durum", chstore.HostSysCPUUtil, []string{"host_name", "cpu.mode"}, "host_name", "", false, "noktalı (cpu.mode)"},
		{"yalnız target_info'da kimlik", chstore.HostSysMemUse, []string{"job", "state"}, "", "state", false, "target_info"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveHostSysLabels(tc.metric, tc.present)
			if got.Host != tc.host || got.State != tc.state || got.OK() != tc.ok {
				t.Fatalf("got %+v", got)
			}
			if tc.noteHas == "" && got.Note != "" {
				t.Fatalf("beklenmeyen not: %q", got.Note)
			}
			if !strings.Contains(got.Note, tc.noteHas) {
				t.Fatalf("not %q, %q içermeli", got.Note, tc.noteHas)
			}
		})
	}
}

// stripName — ad adayı alternasyonunu (names.go'da testli) kısaltır.
func stripName(q string) string {
	i := strings.Index(q, `{__name__=~"`)
	if i < 0 {
		return q
	}
	j := strings.Index(q[i+12:], `"`)
	return q[:i] + "{NAME" + q[i+12+j+1:]
}

func TestHostSysPromQL(t *testing.T) {
	to := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	l := HostSysLabels{Host: "host_name", State: "state"}
	lm := HostSysLabels{Host: "host_name", State: "system_memory_state"}
	for _, tc := range []struct {
		name string
		f    chstore.MetricQueryFilter
		want string
	}{
		{"cpu host başına ort. idle", HostSysCPUFilter(l, "", true, from, to, 60, 60),
			`avg by (host_name) ({NAME, state="idle"})`},
		{"cpu tek host trend", HostSysCPUFilter(l, "web-01", false, from, to, 60, 0),
			`avg({NAME, state="idle", host_name="web-01"})`},
		{"bellek host × durum", HostSysMemFilter(lm, "", false, from, to, 60, 60),
			`max by (host_name, system_memory_state) (last_over_time({NAME, system_memory_state=~"used|free|buffered|cached"}[300s]))`},
		{"bellek used trend", HostSysMemFilter(l, "web-01", true, from, to, 60, 0),
			`max(last_over_time({NAME, state="used", host_name="web-01"}[300s]))`},
		{"bellek oranı", HostSysUtilFilter(l, from, to, 60, 60),
			`max by (host_name) (last_over_time({NAME, state="used"}[300s]))`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, err := buildPromQL(tc.f, promOpts{})
			if err != nil {
				t.Fatal(err)
			}
			if got := stripName(q); got != tc.want {
				t.Fatalf("\n got %s\nwant %s", got, tc.want)
			}
			// Ad: noktalı, alt çizgili ve birim ekli yazımlar aday listesinde.
			san := strings.ReplaceAll(tc.f.Name, ".", "_")
			for _, c := range []string{strings.ReplaceAll(tc.f.Name, ".", `\\.`), san + "|", san + "_ratio", san + "_bytes"} {
				if !strings.Contains(q, c) {
					t.Fatalf("ad adayı %q yok: %s", c, q)
				}
			}
		})
	}
}

func TestEntitySystemHostQueries(t *testing.T) {
	l := HostSysLabels{Host: "host_name", State: "state"}
	first, last := EntitySystemHostQueries(l, "service_name", 15*time.Minute, 20000)
	if got := stripName(first); got != `topk(20000, min by (host_name, service_name) (tfirst_over_time({NAME, host_name!=""}[900s])))` {
		t.Fatal(got)
	}
	if got := stripName(last); got != `topk(20000, max by (host_name, service_name) (tlast_over_time({NAME, host_name!=""}[900s])))` {
		t.Fatal(got)
	}
	f, la, h := SystemHostProofQueries(l, []string{"db.02", "web-01"}, 25*time.Hour)
	for got, want := range map[string]string{
		f:  `min by (host_name) (tfirst_over_time({NAME, host_name=~"db\\.02|web-01"}[90000s]))`,
		la: `max by (host_name) (tlast_over_time({NAME, host_name=~"db\\.02|web-01"}[90000s]))`,
		h:  `max by (host_name) (count_over_time({NAME, host_name=~"db\\.02|web-01"}[1h]))`,
	} {
		if stripName(got) != want {
			t.Fatalf("\n got %s\nwant %s", stripName(got), want)
		}
	}
}

func TestMergeSystemHostSamples(t *testing.T) {
	t0 := float64(time.Date(2026, 12, 15, 11, 45, 0, 0, time.UTC).Unix())
	t1 := t0 + 600
	firsts := []hostSample{{Labels: map[string]string{"host_name": "web-01", "service_name": ""}, Value: t0}}
	lasts := []hostSample{
		{Labels: map[string]string{"host_name": "web-01"}, Value: t1},
		{Labels: map[string]string{"host_name": "app-02", "service_name": "agent"}, Value: t1},
		{Labels: map[string]string{"service_name": "x"}, Value: t1}, // hostsuz
	}
	rows := MergeSystemHostSamples("host_name", "service_name", firsts, lasts)
	if len(rows) != 2 || rows[0].Name != "app-02" || rows[1].Name != "web-01" {
		t.Fatalf("rows %+v", rows)
	}
	if !rows[1].First.Equal(unixSec(t0)) || !rows[1].Last.Equal(unixSec(t1)) {
		t.Fatalf("web-01 aralığı %+v", rows[1])
	}
	if !rows[0].First.Equal(rows[0].Last) || rows[0].Service != "agent" {
		t.Fatalf("app-02 ilk = son olmalı: %+v", rows[0])
	}
}

func TestDecodeHourCounts(t *testing.T) {
	data := json.RawMessage(`{"resultType":"matrix","result":[
	 {"metric":{"host_name":"web-01"},"values":[[1,"4"],[3601,"0"],[7201,"2"]]},
	 {"metric":{"host_name":"db-02"},"values":[[1,"1"]]}]}`)
	got, err := decodeHourCounts("host_name", data)
	if err != nil {
		t.Fatal(err)
	}
	if got["web-01"] != 2 || got["db-02"] != 1 {
		t.Fatalf("got %v", got)
	}
}

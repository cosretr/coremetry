package vmetrics

import (
	"strings"
	"testing"
)

// v0.10.2608 — yalın metrik adı bütün yazılışlarına genişler; seçici dokunulmaz.
func TestDiscoverySelector(t *testing.T) {
	got := DiscoverySelector("http_server_request_duration_seconds")
	if !strings.HasPrefix(got, "{__name__=~") || !strings.Contains(got, "http_server_request_duration_seconds_count") {
		t.Fatalf("yalın ad _count kardeşini kapsamalı: %s", got)
	}
	for _, sel := range []string{`{__name__="x"}`, `up{job="a"}`, ""} {
		if DiscoverySelector(sel) != "" || (sel != "" && IsBareMetricName(sel)) {
			t.Errorf("%q seçici: dokunulmamalı", sel)
		}
	}
	if !IsBareMetricName("http.server.request.duration") {
		t.Error("noktalı OTel adı yalın ad sayılmalı")
	}
}

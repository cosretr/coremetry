package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Skipf("tzdata yok: %v", err)
	}
	return loc
}

// Canlı QA (2026-12-19): araç "son deploy … (2026-12-19T17:57:26Z)" yazdı,
// model "17:57" dedi; Istanbul'da 20:57.
func TestLocalizeToolISOClocks_IstanbulFromUTC(t *testing.T) {
	ist := mustLoc(t, "Europe/Istanbul")
	in := `Bağlam: açık problem 0; son deploy release.r1 (2026-12-19T17:57:26Z). bitiş 2026-12-19T20:14:00Z`
	got := localizeToolISOClocks(in, ist)
	want := `Bağlam: açık problem 0; son deploy release.r1 (2026-12-19T20:57:26+03:00). bitiş 2026-12-19T23:14:00+03:00`
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	// JSON alanı, kesirli ve dakika hassasiyetli damga; gün sınırı geçer.
	js := `{"time_iso":"2026-12-19T22:30:00.123Z","at":"2026-12-19T21:05Z","time_unix_ns":1797710000000000000}`
	got = localizeToolISOClocks(js, ist)
	if !strings.Contains(got, `"time_iso":"2026-12-20T01:30:00.123+03:00"`) || !strings.Contains(got, `"at":"2026-12-20T00:05+03:00"`) {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(got, `1797710000000000000`) {
		t.Fatalf("epoch alanı değişmemeli: %q", got)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(got), &v); err != nil {
		t.Fatalf("JSON bozuldu: %v", err)
	}
	if _, err := time.Parse(time.RFC3339Nano, v["time_iso"].(string)); err != nil {
		t.Fatalf("RFC3339 olarak çözülmeli: %v", err)
	}
}

func TestLocalizeToolISOClocks_Untouched(t *testing.T) {
	ist := mustLoc(t, "Europe/Istanbul")
	for _, in := range []string{
		`/logs?from=2026-12-19T17:57:26Z&to=x`, // URL sorgusu: "+" boşluk olur
		`/trace/2026-12-19T17:57:26Z`,          // yol parçası
		`id2026-12-19T17:57:26Zabc`,            // bitişik kimlik
		`hiç damga yok`,
	} {
		if got := localizeToolISOClocks(in, ist); got != in {
			t.Errorf("%q değişti: %q", in, got)
		}
	}
	in := `x 2026-12-19T17:57:26Z`
	if got := localizeToolISOClocks(in, nil); got != in {
		t.Errorf("loc nil → aynen; got %q", got)
	}
	if got := localizeToolISOClocks(in, time.UTC); got != in {
		t.Errorf("UTC → aynen; got %q", got)
	}
}

// Canlı QA: trace_stats / get_blast_radius yalnız window_s döndürdü, model
// pencereyi "18:19–19:19" diye uydurdu (gerçek: 22:14–23:14 Istanbul).
func TestToolWindowLocalLabel(t *testing.T) {
	ist := mustLoc(t, "Europe/Istanbul")
	to := time.Date(2026, 12, 19, 20, 14, 45, 0, time.UTC) // 23:14 Istanbul
	win := func(rangeS int) (time.Time, time.Time) {
		return to.Add(-time.Duration(rangeS) * time.Second), to
	}
	raw := `{"callers":[],"service":"svc-a","window_s":3600}`
	label := toolWindowLocalLabel(raw, win, to, ist)
	if label != "22:14–23:14 (Europe/Istanbul)" {
		t.Fatalf("label %q", label)
	}
	got := prependWindowLocal(raw, label)
	if !strings.HasPrefix(got, `{"window_local":"22:14–23:14 (Europe/Istanbul)","callers"`) {
		t.Fatalf("got %q", got)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(got), &v); err != nil {
		t.Fatalf("JSON bozuldu: %v", err)
	}
	if prependWindowLocal(`{}`, label) != `{"window_local":"22:14–23:14 (Europe/Istanbul)"}` {
		t.Fatal("boş nesne")
	}
	for _, r := range []string{
		`{"service":"svc-a"}`, // window_s yok
		`{"window_s":3600,"from_iso":"2026-12-19T19:14:00Z"}`, // pencere zaten açık
		`{"window_s":3600,"window_local":"x"}`,                // zaten etiketli
		`metin sonucu window_s: 3600`,                         // nesne değil
		`{"window_s":0}`,
	} {
		if l := toolWindowLocalLabel(r, win, to, ist); l != "" {
			t.Errorf("%q → %q, boş olmalı", r, l)
		}
	}
	if l := toolWindowLocalLabel(raw, win, to, nil); l != "" {
		t.Errorf("loc nil → boş; %q", l)
	}
}

// v2 dışı sohbet (dilim yok) bayt aynı; v2'de Istanbul.
func TestLocalizeToolResultForModel_V2Only(t *testing.T) {
	ist := mustLoc(t, "Europe/Istanbul")
	in := `{"version":"r1","time_iso":"2026-12-19T17:57:24Z"}`
	if got := localizeToolResultForModel(context.Background(), in, in, false); got != in {
		t.Fatalf("v2 dışı değişti: %q", got)
	}
	ctx := withViewerLoc(withCosreV2Loop(context.Background()), ist)
	got := localizeToolResultForModel(ctx, in, in, false)
	if !strings.Contains(got, `"time_iso":"2026-12-19T20:57:24+03:00"`) {
		t.Fatalf("got %q", got)
	}
}

package chstore

import (
	"os"
	"strings"
	"testing"
	"time"
)

// endpoints_round1_test.go — 2026-12-18 (Endpoints tur 1).
//
//   - EP-1: ham yolun durum hapları http_status KOLONUNU okur (sidecar ve
//     Status hunisiyle aynı kaynak); eski 'http.status_code' öznitelik
//     okuması yeni semconv servislerinde hapları boşaltıyordu.
//   - EP-5: sidecar ağırlık açıkken ağırlıklı sayar (Calls ile aynı ölçek),
//     kapalıyken metni aynen bırakır.

func TestEndpointsRawStatusPillsReadHTTPStatusColumn(t *testing.T) {
	src, err := os.ReadFile("endpoints.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	i := strings.Index(s, "func (s *Store) getEndpointsRaw(")
	if i < 0 {
		t.Fatal("getEndpointsRaw bulunamadı")
	}
	body := s[i:]
	if j := strings.Index(body[1:], "\nfunc "); j > 0 {
		body = body[:j+1]
	}
	if strings.Contains(body, "'http.status_code'") {
		t.Error("ham yol hâlâ 'http.status_code' özniteliğini okuyor; http_status kolonu olmalı")
	}
	for _, c := range []string{"200 AND 299", "300 AND 399", "400 AND 499", "500 AND 599"} {
		if !strings.Contains(body, "countIf(http_status BETWEEN "+c+")") {
			t.Errorf("ham yolda countIf(http_status BETWEEN %s) yok", c)
		}
	}
}

func TestEndpointStatusSidecarSQLWeighted(t *testing.T) {
	off := endpointStatusSidecarSQL("http_route", false)
	if !strings.Contains(off, "countIf(http_status BETWEEN 500 AND 599)") || strings.Contains(off, "sample_weight") {
		t.Fatalf("ağırlık kapalı metin değişmemeli:\n%s", off)
	}
	on := endpointStatusSidecarSQL("http_route", true)
	for _, c := range []string{"200 AND 299", "300 AND 399", "400 AND 499", "500 AND 599"} {
		want := "toUInt64(round(sumIf(" + rawWeight + ", http_status BETWEEN " + c + ")))"
		if !strings.Contains(on, want) {
			t.Errorf("ağırlıklı sidecar %q içermeli:\n%s", want, on)
		}
	}
	if strings.Contains(on, "countIf(") {
		t.Errorf("ağırlıklı sidecarda ağırlıksız countIf kaldı:\n%s", on)
	}
	// Bağ sırası değişmez: ? sayısı aynı.
	if strings.Count(on, "?") != strings.Count(off, "?") {
		t.Errorf("? sayısı değişti: %d → %d", strings.Count(off, "?"), strings.Count(on, "?"))
	}
}

func TestEndpointPillsWeightedFollowsMVRead(t *testing.T) {
	prevS := CurrentIngestSampling()
	prevM := WeightedSinceMarkers()
	t.Cleanup(func() { SetIngestSampling(prevS); setWeightedSince(prevM) })
	from := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	st := &Store{}
	st.hasSampleWeightCol.Store(true)
	on := prevS
	on.Mode = SamplingModeOn
	off := prevS
	off.Mode = SamplingModeOff
	marked := map[string]time.Time{"spanmetrics_1m": from.Add(-24 * time.Hour)}
	for _, c := range []struct {
		name    string
		mode    IngestSampling
		markers map[string]time.Time
		col     bool
		want    bool
	}{
		{"kapalı", off, marked, true, false},
		{"açık, MV işaretsiz (Calls ağırlıksız)", on, map[string]time.Time{}, true, false},
		{"açık, MV işaretli", on, marked, true, true},
		{"açık, kolon yok", on, marked, false, false},
	} {
		SetIngestSampling(c.mode)
		setWeightedSince(c.markers)
		st.hasSampleWeightCol.Store(c.col)
		if got := st.endpointPillsWeighted(from, "spanmetrics_1m"); got != c.want {
			t.Errorf("%s: %v, beklenen %v", c.name, got, c.want)
		}
	}
}

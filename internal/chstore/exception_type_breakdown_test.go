package chstore

import (
	"slices"
	"strings"
	"testing"
)

// exceptionTypeBreakdownSQL — spans kuralı (zaman sınırlı WHERE + LIMIT +
// max_execution_time), servis ve tip bağı, kolonlu / kolonsuz şema ve
// pod'suz yedek.
func TestExceptionTypeBreakdownSQL(t *testing.T) {
	for _, hasCols := range []bool{true, false} {
		for _, withPod := range []bool{true, false} {
			q := exceptionTypeBreakdownSQL(exFragments(hasCols), withPod)
			for _, want := range []string{"FROM spans", "service_name = ?", "time >= ? AND time <= ?",
				"LIMIT 200", "SETTINGS max_execution_time = 10", "GROUP BY name, pod", "argMax(trace_id, time)"} {
				if !strings.Contains(q, want) {
					t.Errorf("cols=%v pod=%v: %q yok", hasCols, withPod, want)
				}
			}
			if strings.Count(q, "?") != 4 {
				t.Errorf("bind sayısı 4 olmalı (service, from, to, type): %d", strings.Count(q, "?"))
			}
			if got := strings.Contains(q, "k8s_pod"); got != withPod {
				t.Errorf("pod=%v: k8s_pod kolonu %v", withPod, got)
			}
			if hasCols && (!strings.Contains(q, "ex_match = 1") || strings.Contains(q, "JSONExtractArrayRaw")) {
				t.Errorf("kolonlu şemada MATERIALIZED ex_* kolonları okunmalı")
			}
		}
	}
}

// errorMessageSearchSQL — ham spans kuralı + bind sayısı + exception kolonu dalı.
func TestErrorMessageSearchSQL(t *testing.T) {
	for _, hasCols := range []bool{true, false} {
		for _, n := range []int{0, 1, 3} {
			q := errorMessageSearchSQL(hasCols, n)
			for _, want := range []string{"FROM spans", "PREWHERE status_code = 'error'", "WHERE time >= ? AND time < ?",
				"multiSearchAnyCaseInsensitive(status_msg, ?)", "LIMIT 300", "SETTINGS max_execution_time = 15", "sum(count()) OVER () AS total"} {
				if !strings.Contains(q, want) {
					t.Errorf("cols=%v n=%d: %q yok", hasCols, n, want)
				}
			}
			binds := n + 3
			if hasCols {
				binds += 2
			}
			if got := strings.Count(q, "?"); got != binds {
				t.Errorf("cols=%v n=%d: bind %d, want %d", hasCols, n, got, binds)
			}
			if (n > 0) != strings.Contains(q, "service_name IN (") {
				t.Errorf("n=%d: servis süzgeci", n)
			}
			if hasCols != strings.Contains(q, "ex_match = 1") || strings.Contains(q, "JSONExtract") {
				t.Errorf("cols=%v: exception dalı yalnız MATERIALIZED kolonlarla", hasCols)
			}
		}
	}
}

// QA 2026-12-20 tur 7: "timeout" araması "timed out" yazımını da kapsar.
func TestErrorSearchVariants(t *testing.T) {
	got := ErrorSearchVariants("Timeout")
	for _, want := range []string{"timeout", "timed out", "time out", "zaman aşımı"} {
		if !slices.Contains(got, want) {
			t.Errorf("%q yok: %v", want, got)
		}
	}
	if got := ErrorSearchVariants("JWT"); len(got) != 1 || got[0] != "jwt" {
		t.Errorf("ailesiz metin tek kalmalı: %v", got)
	}
	if !strings.Contains(errorMessageSearchSQL(true, 1), "multiSearchAnyCaseInsensitive(status_msg, ?)") {
		t.Error("çoklu yazım eşleşmesi SQL'de yok")
	}
}

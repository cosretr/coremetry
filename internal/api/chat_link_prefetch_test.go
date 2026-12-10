package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestPastedExceptionFingerprint(t *testing.T) {
	cases := map[string]string{
		"https://apm.example.internal/problems?exc=e112d07d8045a589  buradaki uyarıdan aldım": "e112d07d8045a589",
		"şuna bak /problems?tab=exceptions&exc=ABCDEF0123456789&ai=exception":                 "abcdef0123456789",
		"https://apm.example.internal/problems?exc=zzzz":                                      "",
		"https://apm.example.internal/problems?problem=42":                                    "",
		"https://apm.example.internal/traces?service=orders-api&exc=e112d07d8045a589":         "",
		"exc=e112d07d8045a589 nedir":                                                          "",
	}
	for q, want := range cases {
		if got := pastedExceptionFingerprint(q); got != want {
			t.Fatalf("%q: got %q want %q", q, got, want)
		}
	}
}

func TestPastedLinkAddendum(t *testing.T) {
	t.Cleanup(func() { pastedExcGroupSeam = nil })
	const q = "https://apm.example.internal/problems?exc=e112d07d8045a589 buradaki uyarıdan aldım"
	var steps []string
	emit := func(kind string, _ any) { steps = append(steps, kind) }
	s := &Server{}

	seen := time.Date(2026, 12, 9, 10, 30, 0, 0, time.UTC).UnixNano()
	pastedExcGroupSeam = func(_ context.Context, fp string) (*chstore.ExceptionGroup, error) {
		return &chstore.ExceptionGroup{Fingerprint: fp, Type: "java.lang.ArithmeticException", Message: "Overflow occurred\nat line 3",
			Service: "orders-api", State: "open", Occurrences: 412, LastSeen: seen}, nil
	}
	got := s.pastedLinkAddendum(context.Background(), emit, q)
	for _, want := range []string{"YAPIŞTIRILAN BAĞLANTI", "`e112d07d8045a589`", "java.lang.ArithmeticException", "Overflow occurred at line 3",
		"orders-api", "toplam: 412", "son görülme: 2026-12-09"} {
		if !strings.Contains(got, want) {
			t.Fatalf("blokta %q yok:\n%s", want, got)
		}
	}
	if len(steps) == 0 {
		t.Fatal("okuma adımı olay basmalı")
	}

	pastedExcGroupSeam = func(context.Context, string) (*chstore.ExceptionGroup, error) { return nil, nil }
	if got := s.pastedLinkAddendum(context.Background(), emit, q); !strings.Contains(got, "eşleşmedi") {
		t.Fatalf("bulunamayan grup açıkça söylenmeli:\n%s", got)
	}

	pastedExcGroupSeam = func(context.Context, string) (*chstore.ExceptionGroup, error) { return nil, errors.New("timeout") }
	if got := s.pastedLinkAddendum(context.Background(), emit, q); got != "" {
		t.Fatalf("okuma hatasında ek yok: %q", got)
	}

	called := false
	pastedExcGroupSeam = func(context.Context, string) (*chstore.ExceptionGroup, error) { called = true; return nil, nil }
	if got := s.pastedLinkAddendum(context.Background(), emit, "orders-api nasıl?"); got != "" || called {
		t.Fatalf("bağlantı yokken okuma yok: %q %v", got, called)
	}
}

package api

import "testing"

// v0.10.2506 — hazır "Ask CoSRE" soruları (guided'a oturan telemetri soruları)
// döngü-önce turda kaynak sorusuna girmez; guided'a oturmayan telemetri adlı
// soru bugünkü gibi sorulur.
func TestLoopFirstSourceAskOnlyWhenNotGuidedShaped(t *testing.T) {
	services := []string{"checkout", "payments-api"}
	for _, c := range []struct {
		q, ctxService string
		shaped        bool
	}{
		{"checkout servisinin sağlığı nasıl", "", true},
		{"servis sağlığı nasıl", "checkout", true},
		{"checkout servisinde en yavaş endpoint hangisi", "", true},
		{"payments-api hataları neler", "", true},
		{"servis sahipliği politikası", "", false},
		{"merhaba", "", false},
		{"", "", false},
	} {
		got := guidedShapedQuestion(c.q, services, nil, nil, c.ctxService, false)
		if got != c.shaped {
			t.Errorf("%q (ctx=%q): shaped=%v, want %v", c.q, c.ctxService, got, c.shaped)
		}
	}
	if !sourceAmbiguous("servis sahipliği politikası") {
		t.Fatal("guided'a oturmayan telemetri adlı soru kaynak sorusuna aday kalmalı")
	}
}

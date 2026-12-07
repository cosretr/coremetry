package api

import (
	"context"
	"strings"
	"testing"
)

// v0.10.2621 — log satırı öznesi kanıt adımı ve dürüst dipnot taşır; kurulamayan
// özne (geçersiz gövde) metin tabanlı anlatıma düşer.
func TestDrawerLogSubjectEvidence(t *testing.T) {
	if drawerEvidenceStep("log") == "" {
		t.Fatal("log evidence step missing")
	}
	if !strings.Contains(drawerSourceNote("log"), "log satırı") {
		t.Fatalf("note: %q", drawerSourceNote("log"))
	}
	var s Server
	if ev := s.drawerLogEvidence(context.Background(), drawerSubject{Kind: "log"}, 1); ev != "" {
		t.Fatalf("invalid subject should soft-fail, got %q", ev)
	}
}

package api

import (
	"strings"
	"testing"
)

// Herkese açık durum sayfası üstlenilmiş Problem'i arıza sayar (operatör
// kararı 2026-12-31): "gördüm" demek servisi "çalışıyor" göstermez.
func TestPublicStatusCountsAcknowledged(t *testing.T) {
	body := funcBody(readSourceFile(t, "api.go"), "collectPublicStatus")
	if body == "" {
		t.Fatal("collectPublicStatus bulunamadı: test bayat")
	}
	if !strings.Contains(body, ".Ongoing()") || !strings.Contains(body, "publicComponents(") || strings.Contains(body, `Status: "open"`) {
		t.Error("durum sayfası çözülmemiş her Problem'i okumalı (ProblemFilter.Ongoing)")
	}
}

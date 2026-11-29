package mcptools

// tool_guidance_test.go — v0.10.2493 (docs/audit/cosre-convergence-audit.md,
// dilim C3): sohbetin görebildiği her yerli araçta "ne zaman / ne zaman
// değil" (mcp.Tool.WhenToUse / WhenNot) dolu, kısa ve İngilizce; işlenmiş
// metinde ⟦ kalmaz; cümlenin andığı araç o katalogda GERÇEKTEN var (simple
// ve v2 varyantında gizlenen kardeşe yönlendirme yok).

import (
	"regexp"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/mcp"
)

// guidanceMaxBytes — cümle başına tavan (katalog her turda yeniden okunur).
const guidanceMaxBytes = 120

var toolNameToken = regexp.MustCompile(`[a-z0-9]+(?:_[a-z0-9]+)+`)

func TestEveryChatToolHasGuidance(t *testing.T) {
	d := goldenConditionalDeps()
	known := map[string]bool{}
	for _, tl := range append(ToolList(d), V2OnlyTools(d)...) {
		known[tl.Name] = true
	}
	for _, v := range []struct {
		name   string
		tools  []mcp.Tool
		simple bool
	}{
		{"v1 full", ChatToolListFor(d, "full"), false},
		{"v1 simple", ChatToolListFor(d, "simple"), true},
		{"v2 ekleri", V2OnlyTools(d), false},
		{"v2 görünümü", V2ToolList(d, "full"), false},
		{"v2 görünümü simple", V2ToolList(d, "simple"), true},
	} {
		in := map[string]bool{}
		for _, tl := range v.tools {
			in[tl.Name] = true
		}
		if v.name == "v2 ekleri" { // v2 araçları v2 görünümünün kardeşlerini anar
			for _, tl := range V2ToolList(d, "full") {
				in[tl.Name] = true
			}
		}
		for _, tl := range v.tools {
			for field, raw := range map[string]string{"WhenToUse": tl.WhenToUse, "WhenNot": tl.WhenNot} {
				if strings.TrimSpace(raw) == "" {
					t.Errorf("%s: %s.%s BOŞ — toolDescriptions=v2 bu araç için rehber göndermez", v.name, tl.Name, field)
					continue
				}
				got := mcp.RenderToolsetMarkers(raw, v.simple)
				if strings.ContainsAny(got, "⟦⟧\n") {
					t.Errorf("%s: %s.%s işaret/satır sonu taşıyor: %q", v.name, tl.Name, field, got)
				}
				if len(got) > guidanceMaxBytes {
					t.Errorf("%s: %s.%s %d B > %d B: %q", v.name, tl.Name, field, len(got), guidanceMaxBytes, got)
				}
				if !strings.HasSuffix(got, ".") {
					t.Errorf("%s: %s.%s nokta ile bitmeli: %q", v.name, tl.Name, field, got)
				}
				for _, ch := range got {
					if strings.ContainsRune("çğıöşüÇĞİÖŞÜ", ch) {
						t.Errorf("%s: %s.%s İngilizce olmalı (mevcut Description gibi): %q", v.name, tl.Name, field, got)
						break
					}
				}
				for _, tok := range toolNameToken.FindAllString(got, -1) {
					if known[tok] && !in[tok] {
						t.Errorf("%s: %s.%s bu katalogda olmayan %s aracını anıyor: %q", v.name, tl.Name, field, tok, got)
					}
				}
			}
			// Rehberli açıklama = bugünkü açıklama + sabit iki satır.
			want := tl.ChatDescriptionFor(v.simple) + "\nUse when: " + mcp.RenderToolsetMarkers(tl.WhenToUse, v.simple) + "\nNot for: " + mcp.RenderToolsetMarkers(tl.WhenNot, v.simple)
			if got := tl.ChatDescriptionGuidedFor(v.simple); got != want {
				t.Errorf("%s: %s rehberli açıklama biçimi: %q", v.name, tl.Name, got)
			}
		}
	}
}

// Rehber yalnız sohbet görünümünde: MCP tools/list Description'ı servis eder,
// rehber alanları dış istemciye gitmez.
func TestGuidanceNotInExternalDescription(t *testing.T) {
	for _, tl := range ToolList(goldenConditionalDeps()) {
		if tl.WhenToUse != "" && strings.Contains(tl.Description, tl.WhenToUse) {
			t.Errorf("%s: WhenToUse tam açıklamaya sızmış", tl.Name)
		}
	}
}

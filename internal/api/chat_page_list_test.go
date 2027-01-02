package api

import (
	"strings"
	"testing"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestChatListPageTR(t *testing.T) {
	for _, tc := range []struct {
		name         string
		page, pinned *agentctx.PageContext
		want         string
	}{
		{"problemler listesi", &agentctx.PageContext{Page: "problems"}, nil, "açık Problemleri"},
		{"endpoint listesi", &agentctx.PageContext{Page: "endpoints"}, nil, "endpoint'leri"},
		{"aranmış liste", &agentctx.PageContext{Page: "databases", Search: "ledger"}, nil, "(SÜZÜLMÜŞ): ekranda veritabanları var"},
		{"cluster süzgeçli", &agentctx.PageContext{Page: "problems", Cluster: "c1"}, nil, "süzgeçsiz olduğunu yaz"},
		{"servis seçili", &agentctx.PageContext{Page: "problems", Service: "a"}, nil, ""},
		{"Problem açık", &agentctx.PageContext{Page: "problems", ProblemID: "p1"}, nil, ""},
		{"veritabanı açık", &agentctx.PageContext{Page: "databases", Database: "x"}, nil, ""},
		{"sabitlenmiş bağlam", &agentctx.PageContext{Page: "problems"}, &agentctx.PageContext{Page: "service", Service: "a"}, ""},
		{"liste değil", &agentctx.PageContext{Page: "trace"}, nil, ""},
		{"sayfa yok", nil, nil, ""},
	} {
		got := chatListPageTR(tc.page, tc.pinned)
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q", tc.name, got)
		}
	}
}

// "hangisinde sorun var" Mesajlaşma sayfasında kuyruk araçlarını ÖNE alır.
func TestChatListAskPutsPageSkillFirst(t *testing.T) {
	first := func(q string, p *agentctx.PageContext) string {
		if got := rankChatSkills(skillSelectIn{Question: q, Page: p}); len(got) > 0 {
			return got[0]
		}
		return ""
	}
	for _, tc := range []struct{ q, page, want string }{
		{"hangisinde sorun var", "messaging", mcptools.SkillTopology},
		{"bunlardan hangisi riskli", "databases", mcptools.SkillTopology},
		{"hangisine önce bakayım?", "problems", mcptools.SkillProblems},
		{"hangileri hata veriyor", "endpoints", mcptools.SkillHealth},
	} {
		if got := first(tc.q, &agentctx.PageContext{Page: tc.page}); got != tc.want {
			t.Errorf("%s / %q: ilk grup %q, beklenen %q", tc.page, tc.q, got, tc.want)
		}
	}
	// Özne seçiliyken ya da ekranı göstermeyen soruda sıra değişmez.
	if chatListAsk("hangisinde sorun var", &agentctx.PageContext{Page: "messaging", Topic: "a"}) ||
		chatListAsk("açık problemler neler", &agentctx.PageContext{Page: "messaging"}) {
		t.Error("liste sorusu sanıldı")
	}
}

// Sayfa satırındaki araç adı katalogda olmalı; yazım hatası modele olmayan araç söyletir.
func TestChatListToolsExist(t *testing.T) {
	known := map[string]bool{}
	for _, tool := range append(mcptools.ChatToolListFor(mcptools.Deps{}, "full"), mcptools.V2OnlyTools(mcptools.Deps{})...) {
		known[tool.Name] = true
	}
	for page, tool := range chatListTools {
		if chatListPages[page] == "" {
			t.Errorf("%s liste sayfası değil", page)
		}
		if !known[tool] && tool != mcptools.LFProblemsName {
			t.Errorf("%s: %q katalogda yok", page, tool)
		}
	}
	if got := chatListPageTR(&agentctx.PageContext{Page: "exceptions"}, nil); !strings.Contains(got, "önce list_exception_groups çağır") || !strings.Contains(got, "Problem değil") {
		t.Errorf("Hatalar sayfası: %q", got)
	}
}

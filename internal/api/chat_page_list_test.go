package api

import (
	"strings"
	"testing"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
)

func TestChatListPageTR(t *testing.T) {
	for _, tc := range []struct {
		name         string
		page, pinned *agentctx.PageContext
		want         string
	}{
		{"problemler listesi", &agentctx.PageContext{Page: "problems"}, nil, "açık Problemleri"},
		{"endpoint listesi", &agentctx.PageContext{Page: "endpoints"}, nil, "endpoint'leri"},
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

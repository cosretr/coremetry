package api

// copilot_code_pattern_test.go — v0.10.2683: uygulama çerçevesi olmayan
// StackOverflowError'da kod bağlamı deposundan OLASI yeri getirir (operatörün
// gerçek vakası, nötr adlarla); deseni olmayan yığında eski cevap aynen.

import (
	"context"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/devops"
)

func TestBuildCodeContextPatternFallback(t *testing.T) {
	const path = "/src/main/java/com/acme/orders/OrderClient.java"
	const src = `package com.acme.orders;

@Service
public class OrderClient {

    private final RestClient.Builder restClientBuilder;

    public Order get(String id) {
        return restClientBuilder.configureMessageConverters(c -> {}).build().get().body(Order.class);
    }
}
`
	frame := "\tat java.base/java.util.function.Consumer.lambda$andThen$0(Consumer.java:65)\n"
	soe := "java.lang.StackOverflowError: null\n" + strings.Repeat(frame, 873)

	setup := func(codeSearch bool) (*Server, *scGit) {
		llm := newLoopLLM(t, func(int, map[string]any) map[string]any { return answerMsg("tamam") })
		s, _ := newLoopTestServer(t, llm, "u-a")
		g, dv := newSCGit(t)
		g.tree, g.files, g.search = []string{path}, map[string]string{path: src}, []string{path}
		cfg := dv.CurrentSettings()
		cfg.CodeSearch = codeSearch
		dv.Configure(cfg)
		s.devops = dv
		return s, g
	}

	s, _ := setup(true)
	cc := s.buildCodeContext(context.Background(), "orders-api-prod", soe, "")
	if len(cc.Windows) != 1 || !cc.Windows[0].Pattern || cc.Source != devops.RepoSourceConvention {
		t.Fatalf("olası yer gelmedi: %s / %s", cc.Outcome, cc.Reason)
	}
	p := codePayload(cc, true)
	if len(p.Files) != 1 || p.Files[0].Kind != "pattern" || p.Files[0].Line != 9 {
		t.Fatalf("yanıt: %+v", p.Files)
	}
	if st := s.devops.CodeObservability(); st.Attempts != 1 || st.LastOutcome != string(devops.CodeNoStack) {
		t.Fatalf("istek bir kez, no-stack sayılmalı: %+v", st)
	}

	s, g := setup(false)
	if cc := s.buildCodeContext(context.Background(), "orders-api", soe, ""); !cc.Empty() || cc.Reason != devops.PatternSearchOffNote || len(g.requests()) != 0 {
		t.Fatalf("Code Search kapalı: %q, %d istek", cc.Reason, len(g.requests()))
	}

	s, g = setup(true)
	other := "java.lang.IllegalStateException: x\n" + strings.Repeat(frame, 873)
	if cc := s.buildCodeContext(context.Background(), "orders-api", other, ""); !cc.Empty() || cc.Outcome != devops.CodeNoStack || len(g.requests()) != 0 {
		t.Fatalf("deseni olmayan yığın depoya gitmemeli: %q", cc.Reason)
	}
}

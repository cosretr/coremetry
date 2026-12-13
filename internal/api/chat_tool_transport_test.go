package api

// chat_tool_transport_test.go — v0.10.2495 (loop-first audit dilim 1, B):
// cosre_conversation.toolTransport. Sözleşme:
//   - v1 (varsayılan) ve açık "v1": istek gövdeleri ve akış A commit'iyle bayt
//     aynı (TestToolTransportParity altınları + burada açık v1 ayarıyla aynı
//     altın);
//   - v2: kesik argümanlı çağrı yürütülmez, bir ek tur (istemde not), o da
//     kesilirse dürüst cümle + "truncated"; kesik final metin notla teslim,
//     "truncated"; boş final bir yeniden deneme, sonra dürüst cümle + "empty";
//     tamponlu yol nesne arguments kabul eder; araç sunulan turda sınıf
//     tavanı yok.

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

func setToolTransport(t *testing.T, v string) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.ToolTransport = v
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

// Açık "v1" ayarı varsayılanla aynı altını üretir (tüm senaryolar, iki uç, iki arayüz).
func TestToolTransportExplicitV1Parity(t *testing.T) {
	withLoopSettingsOff(t)
	setToolTransport(t, chstore.CosreToolTransportV1)
	for _, sc := range transportScenarios() {
		for _, sse := range []bool{false, true} {
			for _, v2 := range []bool{false, true} {
				name := fmt.Sprintf("%s_%s_%s", sc.name, map[bool]string{false: "json", true: "sse"}[sse], map[bool]string{false: "v1ui", true: "v2ui"}[v2])
				t.Run(name, func(t *testing.T) {
					compareChatGolden(t, "../chat_transport/"+name+".golden", runTransportScenario(t, sc, sse, v2))
				})
			}
		}
	}
}

// transportRun — v2 ayarıyla bir koşu: akış, model istek sayısı, araç çağrıları, loop_stop.
type transportRun struct {
	stream   string
	requests [][]byte
	tools    []fakeToolCall
	loopStop string
	answer   string
}

func runTransportV2(t *testing.T, sse bool, steps ...transportStep) transportRun {
	t.Helper()
	setToolTransport(t, chstore.CosreToolTransportV2)
	llm := newTransportLLM(t, sse, steps...)
	s, _ := newLoopTestServer(t, &loopLLM{srv: llm.srv}, "u-golden")
	ft := &fakeTools{}
	ft.install(t)
	var out transportRun
	r := chatGoldenRequest("/api/cosre/v2/chat", chatGoldenLoopBody(), true)
	chatEvalModeFrom(r.Context()).Sink = func(o evalAgentOutcome) { out.loopStop, out.answer = o.LoopStop, o.Answer }
	setCosreV2(t, s, true)
	w := serveV2(s, r)
	out.stream = normalizeChatStream(w.Body.String())
	llm.mu.Lock()
	out.requests = append(out.requests, llm.raw...)
	llm.mu.Unlock()
	out.tools = ft.snapshot()
	return out
}

func toolStep(args any, finish string) transportStep {
	return transportStep{msg: map[string]any{"content": "", "tool_calls": []any{map[string]any{
		"id": "call_1", "type": "function", "function": map[string]any{"name": "get_service_health", "arguments": args}}}}, finish: finish}
}

func TestToolTransportV2TruncatedCallRetried(t *testing.T) {
	for _, sse := range []bool{false, true} {
		t.Run(fmt.Sprintf("sse=%v", sse), func(t *testing.T) {
			run := runTransportV2(t, sse,
				toolStep(`{"service":"orde`, "length"),
				toolStep(`{"service":"orders-api"}`, "tool_calls"),
				transportStep{answerMsg("orders-api p95 yükseldi."), "stop"})
			if len(run.requests) != 3 {
				t.Fatalf("model isteği %d, beklenen 3 (kesik + ek tur + cevap)", len(run.requests))
			}
			if len(run.tools) != 1 || run.tools[0].args["service"] != "orders-api" {
				t.Fatalf("yalnız tam argümanlı çağrı yürümeli: %+v", run.tools)
			}
			if strings.Contains(string(run.requests[0]), "uzunluk sınırında kesildi") || !strings.Contains(string(run.requests[1]), "uzunluk sınırında kesildi") {
				t.Fatal("kesilme notu yalnız ek turun isteminde olmalı")
			}
			if strings.Contains(string(run.requests[2]), "uzunluk sınırında kesildi") {
				t.Fatal("not bir kez gider")
			}
			if !strings.Contains(run.stream, chatTruncatedRetryLabel) || !strings.Contains(run.stream, `"reason":"stop"`) {
				t.Fatalf("akış: %s", run.stream)
			}
			if !strings.Contains(run.loopStop, "length_rounds=1") || !strings.HasPrefix(run.loopStop, "stop=stop ") {
				t.Fatalf("loop_stop: %q", run.loopStop)
			}
		})
	}
}

func TestToolTransportV2TruncatedTwiceEndsHonestly(t *testing.T) {
	for _, sse := range []bool{false, true} {
		t.Run(fmt.Sprintf("sse=%v", sse), func(t *testing.T) {
			run := runTransportV2(t, sse, toolStep(`{"service":"orde`, "length"), toolStep(`{"serv`, "length"))
			if len(run.requests) != 2 || len(run.tools) != 0 {
				t.Fatalf("istek %d, araç %+v", len(run.requests), run.tools)
			}
			if !strings.HasPrefix(run.answer, chatTruncatedAnswerTR) {
				t.Fatalf("dürüst cümle yok: %q", run.answer)
			}
			if !strings.Contains(run.stream, `"reason":"truncated"`) || !strings.HasPrefix(run.loopStop, "stop=truncated ") {
				t.Fatalf("durma nedeni: %q", run.loopStop)
			}
		})
	}
}

func TestToolTransportV2TruncatedFinalMarked(t *testing.T) {
	run := runTransportV2(t, true, toolStep(`{"service":"orders-api"}`, "tool_calls"),
		transportStep{answerMsg("orders-api p95 yükseldi ve hata oranı"), "length"})
	if !strings.Contains(run.answer, "orders-api p95 yükseldi ve hata oranı") || !strings.Contains(run.answer, "uzunluk sınırında kesildi; eksik olabilir") {
		t.Fatalf("kesik final notsuz: %q", run.answer)
	}
	if !strings.Contains(run.stream, `"reason":"truncated"`) {
		t.Fatalf("durma nedeni truncated değil")
	}
}

func TestToolTransportV2EmptyFinal(t *testing.T) {
	for _, sse := range []bool{false, true} {
		t.Run(fmt.Sprintf("retry_sse=%v", sse), func(t *testing.T) {
			run := runTransportV2(t, sse, toolStep(`{"service":"orders-api"}`, "tool_calls"),
				transportStep{answerMsg(""), "stop"}, transportStep{answerMsg("orders-api p95 yükseldi."), "stop"})
			if len(run.requests) != 3 || !strings.Contains(string(run.requests[2]), "Önceki turun boş döndü") {
				t.Fatalf("yeniden deneme: istek %d", len(run.requests))
			}
			if !strings.HasPrefix(run.answer, "orders-api p95 yükseldi.") || !strings.Contains(run.stream, chatEmptyRetryLabel) {
				t.Fatalf("cevap: %q", run.answer)
			}
		})
		t.Run(fmt.Sprintf("twice_sse=%v", sse), func(t *testing.T) {
			run := runTransportV2(t, sse, toolStep(`{"service":"orders-api"}`, "tool_calls"),
				transportStep{answerMsg(""), "stop"}, transportStep{answerMsg("  "), "stop"})
			// v0.10.2628 — turda araç koştuysa boş cevap cümlesi yerine modelsiz
			// kanıt özeti (chat_deadline_summary.go forEmpty); durma nedeni aynen.
			if !strings.HasPrefix(run.answer, chatEmptySummaryHeadTR) || strings.Contains(run.answer, chatEmptyAnswerTR) ||
				!strings.Contains(run.answer, "\n- **") || !strings.Contains(run.stream, `"reason":"empty"`) ||
				!strings.HasPrefix(run.loopStop, "stop=empty ") {
				t.Fatalf("cevap %q loop_stop %q", run.answer, run.loopStop)
			}
		})
	}
}

func TestToolTransportV2ObjectArgsBuffered(t *testing.T) {
	run := runTransportV2(t, false, toolStep(map[string]any{"service": "orders-api"}, "tool_calls"),
		transportStep{answerMsg("orders-api p95 yükseldi."), "stop"})
	if len(run.tools) != 1 || run.tools[0].args["service"] != "orders-api" {
		t.Fatalf("nesne arguments yürümedi: %+v (akış %s)", run.tools, run.stream)
	}
	// İkinci istekte asistan turunun arguments alanı DİZE olarak geri gider.
	if !strings.Contains(string(run.requests[1]), `"arguments":"{\"service\":\"orders-api\"}"`) {
		t.Fatalf("yeniden oynatma dize değil: %s", run.requests[1])
	}
}

// Sınıf tavanı yalnız araç sunulan normal turda kalkar; tavan turu, yineleme
// yeniden denemesi ve v1 aynen.
func TestToolTransportLiftAnswerCap(t *testing.T) {
	specs := []copilot.ToolSpec{{Name: "get_service_health"}}
	capped := copilot.WithAnswerCap(context.Background(), 512)
	var v1 *chatToolTransport
	if copilot.AnswerCapOf(v1.liftAnswerCap(capped, stepInput{Kind: stepNormal}, specs)) != 512 {
		t.Fatal("v1 tavanı kaldırdı")
	}
	v2 := &chatToolTransport{}
	if copilot.AnswerCapOf(v2.liftAnswerCap(capped, stepInput{Kind: stepNormal}, specs)) != 0 {
		t.Fatal("araç sunulan turda tavan kalktı değil")
	}
	for _, k := range []stepKind{stepCap, stepDegenRetry} {
		if copilot.AnswerCapOf(v2.liftAnswerCap(capped, stepInput{Kind: k}, specs)) != 512 {
			t.Fatalf("tür %d tavanı kaldırdı", k)
		}
	}
	if copilot.AnswerCapOf(v2.liftAnswerCap(capped, stepInput{Kind: stepNormal}, nil)) != 512 {
		t.Fatal("araçsız turda tavan kalktı")
	}
	if copilot.AnswerCapOf(v2.liftAnswerCap(copilot.WithNoToolCalls(capped), stepInput{Kind: stepNormal}, specs)) != 512 {
		t.Fatal("çağrı yasaklı turda tavan kalktı")
	}
}

func TestCompleteArgs(t *testing.T) {
	for in, want := range map[string]bool{`{"a":1}`: true, ` {} `: true, `{"a":`: false, `[]`: false, ``: false, `"x"`: false} {
		if completeArgs([]byte(in)) != want {
			t.Fatalf("%q → %v", in, !want)
		}
	}
}

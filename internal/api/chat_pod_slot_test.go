package api

// v0.10.2628 — pod yuvası olan turda pod alan araçlar sunulmuyordu (prod eval
// ev-mxl9kuql detail-page-entity-errors: pod sayfasında "hata var mı" yalnız
// health + metrics kümesini açıyor, öneri satırı modele verilmemiş
// find_traces / search_logs'u öneriyor, cevap servis düzeyinde kalıyordu).
// Üç saf parça: turnPodSlot, skill seçiminin PodSlot sinyali, podBlindNote.

import (
	"encoding/json"
	"strings"
	"testing"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const testPodName = "kasa-api-7d9f8-x2k4p"

func TestTurnPodSlot(t *testing.T) {
	for _, c := range []struct {
		name, q, screen, want string
	}{
		{"soruda pod adı", testPodName + " pod'unda ne oluyor", "", testPodName},
		{"pod sayfasında hata sorusu", "hata var mı", testPodName, testPodName},
		{"pod sayfasında yuvasız soru", "merhaba", testPodName, ""},
		{"ekran pod'u yok", "hata var mı", "", ""},
	} {
		if got := turnPodSlot(c.q, c.screen); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRankChatSkillsPodSlot(t *testing.T) {
	in := skillSelectIn{Question: "hata var mı", Page: &agentctx.PageContext{Page: "entity"}}
	before := rankChatSkills(in)
	if containsStr(before, mcptools.SkillTraces) || containsStr(before, mcptools.SkillLogs) {
		t.Fatalf("ön koşul: pod yuvası yokken traces / logs seçilmemeli: %v", before)
	}
	in.PodSlot = true
	after := rankChatSkills(in)
	for _, want := range []string{mcptools.SkillTraces, mcptools.SkillLogs} {
		if !containsStr(after, want) {
			t.Errorf("pod yuvası varken %s seçilmeli: %v", want, after)
		}
	}
	for _, keep := range before {
		if !containsStr(after, keep) {
			t.Errorf("pod yuvası mevcut seçimi düşürmemeli (%s): %v", keep, after)
		}
	}
	if len(after) > mcptools.SkillMaxActive {
		t.Errorf("küme tavanı aşıldı: %v", after)
	}
}

func TestPodBlindNote(t *testing.T) {
	obj := func(props ...string) map[string]any {
		p := map[string]any{}
		for _, k := range props {
			p[k] = map[string]any{"type": "string"}
		}
		return map[string]any{"type": "object", "properties": p}
	}
	schemas := map[string]map[string]any{
		mcptools.LFServiceHealthName: obj("service", "aspect"),
		mcptools.LFProblemsName:      obj("service", "view"),
		mcptools.FindTracesName:      obj("service", "pod", "status"),
		mcptools.SearchLogsV2Name:    obj("service", "pod", "words"),
		"cluster_metric":             obj("kind", "cluster", "pod"),
		"resolve_entity":             obj("text"),
	}
	sc := toolScreenScope{ArgFill: true, Pod: testPodName, PodService: "kasa-api"}
	const body = `{"view":"general","error_rate_pct":0.4}`

	t.Run("kurulmaz", func(t *testing.T) {
		off := sc
		off.ArgFill = false
		noPod := sc
		noPod.Pod = ""
		for name, n := range map[string]*podBlindNote{
			"argFill kapalı":        newPodBlindNote(testPodName, off, schemas),
			"doğrulanmış pod yok":   newPodBlindNote(testPodName, noPod, schemas),
			"öneri satırında yok":   newPodBlindNote("", sc, schemas),
			"başka pod":             newPodBlindNote("sepet-svc-5c6b7d8f9-q2w4z", sc, schemas),
			"pod alan araç yok":     newPodBlindNote(testPodName, sc, map[string]map[string]any{mcptools.LFServiceHealthName: obj("service")}),
			"şema haritası hiç yok": newPodBlindNote(testPodName, sc, nil),
		} {
			if n != nil {
				t.Errorf("%s: not kurulmamalı", name)
			}
			if got := n.annotate(mcptools.LFServiceHealthName, json.RawMessage(`{"service":"kasa-api"}`), body, false); got != body {
				t.Errorf("%s: nil alıcı içeriği değiştirmemeli: %s", name, got)
			}
		}
	})

	type call struct {
		tool, args, content string
		isErr, warned       bool
	}
	for _, c := range []struct {
		name  string
		calls []call
	}{
		{"servis düzeyi araç: bir kez uyarı", []call{
			{mcptools.LFServiceHealthName, `{"service":"kasa-api"}`, body, false, true},
			{mcptools.LFProblemsName, `{"service":"kasa-api"}`, body, false, false},
		}},
		{"pod'lu okuma önce geldiyse hiç", []call{
			{"cluster_metric", `{"kind":"pod","cluster":"c1","pod":"KASA-API-7D9F8-X2K4P"}`, body, false, false},
			{mcptools.LFServiceHealthName, `{"service":"kasa-api"}`, body, false, false},
		}},
		{"başka servis, hata, servissiz ve pod alan araç uyarı almaz; sonra gelen alır", []call{
			{mcptools.LFServiceHealthName, `{"service":"sepet-svc"}`, body, false, false},
			{mcptools.LFServiceHealthName, `{"service":"kasa-api"}`, `{"error":"zaman aşımı"}`, true, false},
			{"resolve_entity", `{"text":"kasa"}`, body, false, false},
			{mcptools.FindTracesName, `{"service":"kasa-api"}`, body, false, false},
			{mcptools.LFServiceHealthName, `{"service":"kasa-api"}`, "düz metin", false, false},
			{mcptools.LFProblemsName, `{"service":"Kasa-API"}`, body, false, true},
		}},
	} {
		n := newPodBlindNote(testPodName, sc, schemas)
		if n == nil {
			t.Fatalf("%s: not kurulmalı", c.name)
		}
		for i, k := range c.calls {
			got := n.annotate(k.tool, json.RawMessage(k.args), k.content, k.isErr)
			if !k.warned {
				if got != k.content {
					t.Errorf("%s #%d: içerik değişmemeli: %s", c.name, i, got)
				}
				continue
			}
			var r struct {
				View     string   `json:"view"`
				Warnings []string `json:"warnings"`
			}
			if err := json.Unmarshal([]byte(got), &r); err != nil || r.View != "general" || len(r.Warnings) != 1 {
				t.Fatalf("%s #%d: uyarılı geçerli JSON bekleniyordu: %s", c.name, i, got)
			}
			for _, want := range []string{"pod kapsamı uygulanmadı", "pod=" + testPodName,
				mcptools.FindTracesName + " / " + mcptools.SearchLogsV2Name} {
				if !strings.Contains(r.Warnings[0], want) {
					t.Errorf("%s #%d: uyarıda %q yok: %s", c.name, i, want, r.Warnings[0])
				}
			}
		}
	}

	t.Run("pod'un servisi bilinmiyorsa herhangi bir servis çağrısı", func(t *testing.T) {
		unk := sc
		unk.PodService = ""
		n := newPodBlindNote(testPodName, unk, schemas)
		if got := n.annotate(mcptools.LFServiceHealthName, json.RawMessage(`{"service":"kasa-api"}`), body, false); got == body {
			t.Error("uyarı bekleniyordu")
		}
	})
}

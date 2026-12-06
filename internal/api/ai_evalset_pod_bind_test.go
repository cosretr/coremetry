package api

import (
	"testing"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
)

func TestEvalPodBind(t *testing.T) {
	c := evalCase{
		User: "KASA-API-7D9F8-X2K4P nasıl, kasa-api-7d9f8-x2k4p ile sepet-svc-5c6b7d8f9-q2w4z karşılaştır",
		Page: &agentctx.PageContext{Page: "pod", Pod: "kasa-api-7d9f8-x2k4p"},
	}
	c.Expect.ExpectArgs = []evalArgExpect{{Tools: []string{"query_logs"}, Args: map[string]string{"pod": "kasa-api-7d9f8-x2k4p", "severity": "error"}}}
	pods := evalCasePods(c)
	if len(pods) != 2 || pods[0] != "kasa-api-7d9f8-x2k4p" || pods[1] != "sepet-svc-5c6b7d8f9-q2w4z" {
		t.Fatalf("fikstür pod'ları: %v", pods)
	}
	if evalBindPods(pods, nil) != nil {
		t.Fatal("canlı pod yoksa bağlama yok")
	}
	if evalBindPods(pods, []string{"tek-pod-1-ab3cd"}) != nil {
		t.Fatal("canlı pod fikstürden azsa bağlama yok")
	}
	b := evalBindPods(pods, []string{"magaza-api-2-zz9kq", "magaza-api-1-ab3cd"})
	if b["kasa-api-7d9f8-x2k4p"] != "magaza-api-1-ab3cd" || b["sepet-svc-5c6b7d8f9-q2w4z"] != "magaza-api-2-zz9kq" {
		t.Fatalf("sıralı eşleme: %v", b)
	}
	got := evalApplyPodBinds(c, b)
	want := "MAGAZA-API-1-AB3CD nasıl, magaza-api-1-ab3cd ile magaza-api-2-zz9kq karşılaştır"
	if got.User != want {
		t.Errorf("soru:\n%s\n%s", got.User, want)
	}
	if got.Page.Pod != "magaza-api-1-ab3cd" || c.Page.Pod != "kasa-api-7d9f8-x2k4p" {
		t.Errorf("ekran pod'u: %q (özgün %q)", got.Page.Pod, c.Page.Pod)
	}
	if a := got.Expect.ExpectArgs[0].Args; a["pod"] != "magaza-api-1-ab3cd" || a["severity"] != "error" {
		t.Errorf("beklenen argüman: %v", a)
	}
	if c.Expect.ExpectArgs[0].Args["pod"] != "kasa-api-7d9f8-x2k4p" {
		t.Error("özgün vaka değişmemeli")
	}
}

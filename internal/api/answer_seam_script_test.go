package api

import (
	"strings"
	"testing"
)

// QA 2026-12-19 — Türkçe cevaptaki Çince belirteç silinmez, tek dipnotla
// görünür kılınır; kanıtta geçen ya da zaten CJK olan cevap işaretlenmez.
func TestForeignScriptRuns(t *testing.T) {
	cases := []struct {
		name, text string
		ev         []string
		want       []string
	}{
		{"temiz", "orders-api p95 yükseldi.", nil, nil},
		{"türkçede çince", "iki BFF'in de当前 image tag'i aynı; el sıkışması来源ı olabilir; yine当前.", nil, []string{"当前", "来源"}},
		{"kanıtta geçen", "log satırı: 连接超时 görüldü.", []string{"error: 连接超时"}, nil},
		{"cevap zaten çince", "服务延迟升高，原因是数据库连接池耗尽。", nil, nil},
		{"japonca ve korece", "durum: エラー ve 오류 görüldü, servis yavaş.", nil, []string{"エラー", "오류"}},
	}
	for _, c := range cases {
		got := foreignScriptRuns(c.text, c.ev)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestWithForeignScriptNote(t *testing.T) {
	text := "iki BFF'in de当前 image tag'i aynı."
	got := withForeignScriptNote(text, []string{"当前"})
	if !strings.HasPrefix(got, text+"\n\n") || !strings.Contains(got, "«当前»") || !strings.Contains(got, "metin değiştirilmedi") {
		t.Fatalf("dipnot: %q", got)
	}
	if again := withForeignScriptNote(got, []string{"当前"}); again != got {
		t.Fatalf("dipnot iki kez eklendi: %q", again)
	}
	if same := withForeignScriptNote(text, nil); same != text {
		t.Fatalf("koşusuz metin değişti: %q", same)
	}
}

func TestSeamLoopForeignScriptNote(t *testing.T) {
	setConversationStyle(t, true)
	body := seamLoopRun(t, "orders-api p95 yükseldi; deploy当前 sürümle aynı.")
	got := v2AnswerText(body)
	if !strings.Contains(got, "deploy当前 sürümle") || !strings.Contains(got, "«当前»") {
		t.Fatalf("otoriter cevap: %q", got)
	}
}

// Kullanıcının sorusunda geçen yabancı yazı modelin uydurması sayılmaz.
func TestForeignScriptRunsExcludesQuestion(t *testing.T) {
	q := "loglarda 连接超时 hatası ne demek?"
	if got := foreignScriptRuns("连接超时 bağlantı zaman aşımı demek; servis yeniden dener.", []string{q}); len(got) != 0 {
		t.Fatalf("sorudaki metin işaretlendi: %q", got)
	}
	st := &answerStyleTurn{}
	st.setQuestion(q)
	if st.questionText() != q || (*answerStyleTurn)(nil).questionText() != "" {
		t.Fatal("soru turda tutulmadı")
	}
}

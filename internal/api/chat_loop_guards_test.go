package api

// v0.10.2580 — prod eval 2026-12-05 (v0.10.2562) model-tarafı düzeltmeleri:
// döngü-önce kapıları (araç başına tavan, yalnız tekrar turu, cevap konusu,
// "kanıt yeter" eki) ve tek çağrılı yüzeylerin sunucu toparlaması. Gerçek
// model koşmaz: kayıtlı araç dizisi sahte sağlayıcıyla yeniden oynatılır.

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAnswerSubjectService(t *testing.T) {
	cases := []struct {
		name, q string
		svcs    []string
		want    string
	}{
		{"soruda geçen tek ad", "svc-alpha-prod servisi neden yavaş?", []string{"svc-alpha-prod"}, "svc-alpha-prod"},
		{"kısaltılmış ad, tek servis çözüldü", "alpha neden yavaş?", []string{"svc-alpha-prod"}, "svc-alpha-prod"},
		{"iki servis, soruda biri", "svc-a ile ilgili ne var? svc-b de baktım", []string{"svc-a", "svc-b-x"}, "svc-a"},
		{"iki servis, soruda ikisi de", "svc-a ve svc-b kıyasla", []string{"svc-a", "svc-b"}, ""},
		{"iki servis, soruda hiçbiri", "servislerim nasıl?", []string{"svc-a", "svc-b"}, ""},
		{"önek eşi sayılmaz", "payments-api nasıl?", []string{"payments", "payments-api"}, "payments-api"},
		{"araç yok", "svc-a nasıl?", nil, ""},
	}
	for _, c := range cases {
		if got := answerSubjectService(c.q, c.svcs); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestEnsureAnswerNamesService(t *testing.T) {
	cases := []struct{ answer, svc, want string }{
		{"Hata oranı %0,2; son bir saatte artış yok.", "svc-a", "`svc-a`: Hata oranı %0,2; son bir saatte artış yok."},
		{"SVC-A sağlıklı.", "svc-a", "SVC-A sağlıklı."},
		{"- hata yok\n- gecikme normal", "svc-a", "`svc-a`:\n\n- hata yok\n- gecikme normal"},
		{"", "svc-a", ""},
		{"Sağlıklı.", "", "Sağlıklı."},
	}
	for _, c := range cases {
		if got := ensureAnswerNamesService(c.answer, c.svc); got != c.want {
			t.Errorf("%q / %q → %q, want %q", c.answer, c.svc, got, c.want)
		}
	}
	var a answerSubject
	a.note(json.RawMessage(`{"service":"svc-a"}`))
	a.note(json.RawMessage(`{"service":"SVC-A"}`))
	a.note(json.RawMessage(`{"view":"services"}`))
	if len(a.svcs) != 1 {
		t.Fatalf("tekil servis listesi: %v", a.svcs)
	}
	if got := a.ensureNamed(false, "svc-a?", "Sağlıklı."); got != "Sağlıklı." {
		t.Errorf("v1 turunda cevap aynen kalmalı: %q", got)
	}
}

// Prod eval trace-critical-path-downstream-server-no-prefix: en büyük pay
// "servis içi süre" iken modelin yazdığı mekanik dış bekleme satırı düşer;
// dış bekleme varken satır kural gereği kalır (eski pinler aynen).
func TestLatencyOwnerDropsWrongExternalWaitLine(t *testing.T) {
	c := evalCaseByID(t, "trace-critical-path-downstream-server-no-prefix")
	_, user := evalCaseInput(c, "")
	model := "dış bağımlılık bekleme: https://gateway.ext.example/v1/score 12.21 s\n\n**Karar:** orders-api isteği 12.46 s sürdü; sürenin %97'si scoring-svc'de geçti."
	got := evalServerCompose(c.Surface, user, model)
	if strings.Contains(got, "dış bağımlılık bekleme") || !strings.HasPrefix(got, "**Karar:**") {
		t.Fatalf("yanlış satır düşmeli: %q", got)
	}
	if fails, _ := scoreEvalCase(c, "", got, nil); evalHasFailPrefix(fails, "forbidden") {
		t.Errorf("puan: %v", fails)
	}
	if out, ok := dropExternalWaitLines("Karar: x"); ok || out != "Karar: x" {
		t.Error("satır yoksa cevap aynen")
	}
}

// Puanlayıcı: ondalık olgu Türkçe virgülle de karşılanır; başka olgu gevşemez.
func TestEvalFactPresentDecimalComma(t *testing.T) {
	if !evalFactPresent("hata oranı %0,2", "0.2") || !evalFactPresent("hata oranı 0.2%", "0.2") {
		t.Fatal("0.2 ↔ 0,2")
	}
	if evalFactPresent("hata oranı %2", "0.2") || evalFactPresent("bqrz0o1", "bqrz001") {
		t.Fatal("başka biçim karşılamamalı")
	}
	c := evalCaseByID(t, "bizcode-function-code-single")
	if fails := evalTextGateFails(c, "BQRZ001 acm-wallet-core servisinde; hata oranı %0,2."); len(fails) != 0 {
		t.Errorf("Türkçe ondalıklı cevap geçmeli: %v", fails)
	}
}

// Niyet puanı: knownEnvs verilince env slotlu sınıflandırma çözülür
// (intent-service-health-hash-env-suffix); servissiz root_cause sunucuda
// sorulan niyet olarak kabul (v0.10.2564 puanlayıcısı; prod koşusu 2562'ydi).
func TestEvalIntentEnvAndAskedRootCause(t *testing.T) {
	c := evalCaseByID(t, "intent-service-health-hash-env-suffix")
	raw := `{"intent":"service_health","service":"svc-a","env":"prod","rangeS":0,"traceId":"","spanId":"","team":""}`
	if fails, _ := scoreEvalCase(c, "", raw, nil); len(fails) != 0 {
		t.Errorf("env slotlu doğru sınıflandırma geçmeli: %v", fails)
	}
	c = evalCaseByID(t, "intent-problems-root-cause-chip")
	raw = `{"complexity":"orta","env":"","intent":"root_cause","logField":"","logValue":"","namespace":"","rangeS":0,"searchText":"","service":"","spanId":"","subQuestions":["a","b"],"team":"","traceId":""}`
	if fails, _ := scoreEvalCase(c, "", raw, nil); len(fails) != 0 {
		t.Errorf("prod 2562 ham cevabı bugünkü puanlayıcıda geçmeli: %v", fails)
	}
}

// RCA şeması: nedensel zincir halkası da katalog varlığı (uydurma birleşik ad
// şemada seçilemez; prod eval rca-rival-candidates).
func TestRCAVerdictSchemaChainEntityEnum(t *testing.T) {
	sc := rcaVerdictSchema([]string{"svc-a", "svc-b"}, []string{"svc-b"})
	chain := sc["properties"].(map[string]any)["causal_chain"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)["entity"].(map[string]any)
	if enum, _ := chain["enum"].([]string); len(enum) != 2 {
		t.Fatalf("causal_chain.entity enum: %v", chain)
	}
}

func evalCaseByID(t *testing.T, id string) evalCase {
	t.Helper()
	cases, err := loadEvalsetCases()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("vaka yok: %s", id)
	return evalCase{}
}

func evalHasFailPrefix(fails []string, p string) bool {
	for _, f := range fails {
		if strings.HasPrefix(f, p) {
			return true
		}
	}
	return false
}

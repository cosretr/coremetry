package api

// ai_evalset_fluency_golden_test.go — v0.10.2496 (döngü-önce ölçüm seti,
// dilim 2): mevcut bir akıcılık koşusunun raporu bayt bayt AYNI kalır.
// Altın dosya v0.10.2493 koduyla üretildi (karne eklenmeden önce); koşu
// ai_eval_runs.cases JSON'u gibi saklı biçimden okunur (evalCasesFromRow),
// yani yeni tur alanları eski satırda yokken de rapor değişmez.
//
// Yeniden üretmek (yalnız raporun kendisi bilerek değiştiğinde):
//
//	COREMETRY_UPDATE_GOLDEN=1 go test ./internal/api -run TestEvalFluencyReportGoldenUnchanged

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const evalFluencyGoldenRun = `[
 {"id":"conv-x@profil-hizli","surface":"ChatConversation","why":"neden conv-x","profileId":"profil-hizli","model":"model-a","mode":"conversation","turns":[
  {"i":1,"user":"checkout nasıl?","class":"status","answer":"Tabii! checkout sağlıklı. p95 310 ms.\n\nKaynak: service_health","tier":"guided","route":"service_health","ok":true,"fails":[],"calls":[{"name":"service_health","args":{"service":"checkout","range":"1h"}}],"services":["checkout"],"windows":["1h0m0s"],"rounds":0,"toolCalls":0,"modelCalls":1,"inputTokens":900,"outputTokens":40,"latencyMs":1200,"ttftMs":300,"style":"off","verification":"shadow","verify":{"checked":2,"verified":1,"derived":1,"mismatch":0}},
  {"i":2,"user":"peki dün?","class":"followup","answer":"Dün de aynıydı.","tier":"loop","ok":false,"fails":["pencere \"yesterday\" çözülmedi"],"calls":[],"rounds":9,"toolCalls":5,"modelCalls":2,"inputTokens":3000,"outputTokens":60,"latencyMs":5000,"loopRounds":2,"loopToolCalls":1,"loopModelMs":1200,"loopToolMs":80,"style":"off","verification":"shadow","verify":{"checked":1,"verified":0,"derived":0,"mismatch":1,"mismatches":["duration:999 ms"]}}
 ]},
 {"id":"Problem-1","surface":"Problem","why":"","ok":true,"fails":[]},
 {"id":"conv-x@profil-buyuk","surface":"ChatConversation","why":"neden conv-x","profileId":"profil-buyuk","model":"model-b","mode":"conversation","turns":[
  {"i":1,"user":"checkout nasıl?","class":"status","answer":"- p95 310 ms\n- hata | %0,8\nBaşka bir sorunuz var mı?","tier":"guided","ok":true,"fails":[],"calls":[],"rounds":0,"toolCalls":0,"modelCalls":1,"inputTokens":800,"outputTokens":90,"latencyMs":900,"answerClass":"status","style":"on","styleForced":true,"verification":"enforce","verificationForced":true,"enforce":"annotated"},
  {"i":2,"user":"peki dün?","class":"followup","answer":"","tier":"loop","ok":false,"fails":["no answer (error)"],"calls":[],"rounds":0,"toolCalls":0,"modelCalls":0,"inputTokens":0,"outputTokens":0,"latencyMs":0}
 ]}
]`

func TestEvalFluencyReportGoldenUnchanged(t *testing.T) {
	row := chstore.EvalRun{Cases: evalFluencyGoldenRun}
	cases := evalCasesFromRow(row)
	if len(cases) != 3 {
		t.Fatalf("fikstür çözülmedi: %d vaka", len(cases))
	}
	got := evalFluencyReport(evalRunSummary{ID: "ev-golden", StartedAt: "2026-11-17T10:00:00Z", Status: "done", StartedBy: "admin@example.test",
		AppVersion: "v0.10.2493", PromptVersion: "p1", Path: "v2"}, cases)
	golden := filepath.Join("testdata", "evalset_fluency_report.golden.md")
	if os.Getenv("COREMETRY_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("akıcılık raporu değişti (bayt eşitliği bozuldu); fark için %s ile karşılaştır", golden)
	}
}

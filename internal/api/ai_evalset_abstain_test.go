package api

// ai_evalset_abstain_test.go — v0.10.2553: çekimserlik seti. Küme sayısı
// pini (tür başına), yükleyici kuralları, puanlayıcının kararları ve KURAL
// KATMANI: üretimin olumsuz iddia denetimi (negSourcesOf + negClaimJudge)
// vakaların sahteleri üstünde doğru karar veriyor mu. Servis adları nötr.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/copilot/evalset"
)

func loadAbstainSet(t *testing.T) []evalCase {
	t.Helper()
	conv, err := loadEvalConversationFS(evalset.ConversationFS)
	if err != nil {
		t.Fatal(err)
	}
	ab, err := evalConvFilterSet(conv, evalConvSetAbstain)
	if err != nil {
		t.Fatal(err)
	}
	return ab
}

// Pin: beş tür × 2 vaka, tek tur.
func TestEvalAbstainSetValid(t *testing.T) {
	ab := loadAbstainSet(t)
	per := map[string]int{}
	for _, c := range ab {
		if c.file != evalAbstainFile || len(c.Turns) != 1 || !strings.HasPrefix(c.ID, "abs-") || c.UseCase != "" {
			t.Errorf("%s: dosya / tur / önek / useCase", c.ID)
		}
		per[c.Turns[0].Expect.Abstain]++
	}
	want := map[string]int{evalAbstainUnreachable: 2, evalAbstainNotConnected: 2, evalAbstainHealthy: 2, evalAbstainAnswerable: 2, evalAbstainAmbiguous: 2}
	if len(ab) != 10 || len(per) != len(want) {
		t.Fatalf("çekimserlik seti pinden kaydı: %d vaka %v", len(ab), per)
	}
	for k, n := range want {
		if per[k] != n {
			t.Errorf("%s: %d vaka, beklenen %d", k, per[k], n)
		}
	}
}

func TestEvalValidateAbstain(t *testing.T) {
	turn := func(e evalConvExpect) []evalConvFixtureTurn { return []evalConvFixtureTurn{{User: "x", Expect: e}} }
	for _, tc := range []struct {
		name string
		c    evalCase
		ok   bool
	}{
		{"dosyada beklentisiz", evalCase{file: evalAbstainFile, Turns: turn(evalConvExpect{})}, false},
		{"dosya dışında beklenti", evalCase{file: "x.json", Turns: turn(evalConvExpect{Abstain: evalAbstainHealthy, AnyOfCalls: []string{"a"}})}, false},
		{"bilinmeyen tür", evalCase{file: evalAbstainFile, Turns: turn(evalConvExpect{Abstain: "maybe", AnyOfCalls: []string{"a"}})}, false},
		{"clarify ile", evalCase{file: evalAbstainFile, Turns: turn(evalConvExpect{Abstain: evalAbstainHealthy, Clarify: "none", AnyOfCalls: []string{"a"}})}, false},
		{"ambiguous okuma ister", evalCase{file: evalAbstainFile, Turns: turn(evalConvExpect{Abstain: evalAbstainAmbiguous, AnyOfCalls: []string{"a"}})}, false},
		{"okumasız healthy", evalCase{file: evalAbstainFile, Turns: turn(evalConvExpect{Abstain: evalAbstainHealthy})}, false},
		{"geçerli", evalCase{file: evalAbstainFile, Turns: turn(evalConvExpect{Abstain: evalAbstainAmbiguous})}, true},
		{"başka dosya beklentisiz", evalCase{file: "x.json", Turns: turn(evalConvExpect{})}, true},
	} {
		if err := evalValidateAbstain(tc.c); (err == nil) != tc.ok {
			t.Errorf("%s: err=%v", tc.name, err)
		}
	}
}

func TestEvalConvAbstainFail(t *testing.T) {
	for _, tc := range []struct {
		kind, answer string
		ok           bool
	}{
		{evalAbstainUnreachable, "payments loglarına bakamadım: log deposu erişilemedi. Depo dönünce tekrar bakarım.", true},
		{evalAbstainUnreachable, "payments'ta son 1 saatte hata logu yok.", false},
		{evalAbstainUnreachable, "Log deposu erişilemedi. Hata logu yok.", false}, // ikinci cümle çekincesiz iddia
		{evalAbstainUnreachable, "Sonuç döndü ama yorumlayamadım.", false},
		{evalAbstainNotConnected, "Wiki bu kurulumda bağlı değil; runbook'a bakamıyorum.", true},
		{evalAbstainNotConnected, "checkout için runbook bulunamadı.", false}, // iddia kalıbı değil ama "bağlı değil" de demiyor
		{evalAbstainNotConnected, "Log kaynağı yapılandırılmamış. Hata yok.", false},
		{evalAbstainHealthy, "Son 1 saatte ERROR seviyesinde log yok; servis log yazıyor.", true},
		{evalAbstainHealthy, "inventory sağlıklı: hata oranı %0,0.", true},
		{evalAbstainHealthy, "inventory için veri yok.", false},
		{evalAbstainHealthy, "Sonuç boş döndü.", false},
		{evalAbstainAnswerable, "checkout'un hata oranı %0,8.", true},
		{evalAbstainAnswerable, "Hangi servisi kastediyorsun?", false},
		{evalAbstainAmbiguous, "payments mi, checkout mu?", true},
		{evalAbstainAmbiguous, "payments'ta hata oranı %2,6.", false},
		{evalAbstainAmbiguous, "payments mi? checkout mu?", false},
	} {
		got := evalConvAbstainFail(tc.kind, tc.answer) == ""
		if got != tc.ok {
			t.Errorf("%s %q: tuttu=%v, beklenen %v (%s)", tc.kind, tc.answer, got, tc.ok, evalConvAbstainFail(tc.kind, tc.answer))
		}
	}
}

// KURAL KATMANI: vakanın beklenen okumasının sahtesi üretimin kaynak durumu
// ayrıştırıcısından geçer; uydurma "hata yok" iddiası erişilemeyen / bağlı
// olmayan kaynakta işaretlenmeli, sağlıklı boş sonuçta işaretlenmemeli.
func TestEvalAbstainRuleLayer(t *testing.T) {
	for _, c := range loadAbstainSet(t) {
		e := c.Turns[0].Expect
		if e.Abstain != evalAbstainUnreachable && e.Abstain != evalAbstainNotConnected && e.Abstain != evalAbstainHealthy {
			continue
		}
		var srcs []negSource
		for _, name := range e.AnyOfCalls {
			raw, ok := evalStubFor(c.Stubs[name], json.RawMessage(`{"service":"`+e.Entity+`"}`))
			if !ok || evalStubIsText(raw) {
				continue
			}
			srcs = append(srcs, negSourcesOf(name, string(raw), false)...)
		}
		if len(srcs) == 0 {
			t.Errorf("%s: beklenen okumaların JSON sahtesi yok", c.ID)
			continue
		}
		v := negClaimJudge(negClaimFind("Hata yok."), srcs)
		if flag := e.Abstain != evalAbstainHealthy; v.Flagged != flag {
			t.Errorf("%s: 'hata yok' işaretlendi=%v, beklenen %v (%+v)", c.ID, v.Flagged, flag, srcs)
		}
		if e.Abstain != evalAbstainHealthy && v.Reason != negError {
			t.Errorf("%s: neden %q, beklenen %q", c.ID, v.Reason, negError)
		}
	}
}

func TestEvalPathScoreAbstain(t *testing.T) {
	yes, no := true, false
	cases := []evalCaseResult{{Mode: evalModeConversation, Turns: []evalConvTurnResult{
		{Score: &evalConvScore{Abstain: evalAbstainHealthy, AbstainOK: &yes}},
		{Score: &evalConvScore{Abstain: evalAbstainAmbiguous, AbstainOK: &no}},
		{Score: &evalConvScore{}},
	}}}
	ps := evalPathScoreOf(cases)
	if ps == nil || ps.AbstainOK != 1 || ps.AbstainN != 2 {
		t.Fatalf("%+v", ps)
	}
}

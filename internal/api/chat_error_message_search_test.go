package api

// chat_error_message_search_test.go — top_errors contains=<metin>: planlayıcı
// denetimi, kapsam kuralı (takım / takımsız / filo), render (eşleşme, eşleşme
// yok, pencere kenarı, bayt tavanı), yürütücü (sahte okuyucu), sahte.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestLFPlanTopErrorsContainsArgs(t *testing.T) {
	c, err := lfPlanTopErrors(mcptools.LFTopErrorsArgs{Service: "gateway", Contains: " JWT "})
	if err != nil {
		t.Fatal(err)
	}
	if c.View != lfErrSearchView || c.Answer != lfAnswerErrSearch || c.Contains != "JWT" || c.Route.Service != "gateway" || c.Route.Intent != guidedTopErrorOps {
		t.Fatalf("plan: %+v", c)
	}
	if c, err := lfPlanTopErrors(mcptools.LFTopErrorsArgs{Contains: "timeout"}); err != nil || c.Route.Service != "" || c.Route.Intent != guidedTopErrorServices {
		t.Fatalf("servissiz plan: %+v %v", c, err)
	}
	for name, a := range map[string]mcptools.LFTopErrorsArgs{
		"exception ile":  {Service: "gateway", Contains: "JWT", Exception: "X"},
		"kırılımla":      {Service: "gateway", Contains: "JWT", Breakdown: "operations"},
		"tek karakter":   {Service: "gateway", Contains: "x"},
		"çok uzun metin": {Service: "gateway", Contains: strings.Repeat("a", 101)},
	} {
		if _, err := lfPlanTopErrors(a); !isBadArgs(err) {
			t.Errorf("%s: adlandırılmış hata bekleniyordu: %v", name, err)
		}
	}
}

func TestErrSearchScope(t *testing.T) {
	team := &v2LoopPlan{Scope: userScope{Reason: scopeReasonTeam, Team: "takim-a", Services: []string{"a", "b"}}}
	if sv, label, err := errSearchScope("", team); err != nil || len(sv) != 2 || label != "takım takim-a (2 servis)" {
		t.Fatalf("takım: %v %q %v", sv, label, err)
	}
	fleet := &v2LoopPlan{Scope: team.Scope, FleetAsked: true}
	if sv, label, err := errSearchScope("", fleet); err != nil || sv != nil || label != "filo" {
		t.Fatalf("filo açıkça istendi: %v %q %v", sv, label, err)
	}
	for _, r := range []string{scopeReasonNoTeam, scopeReasonNoIdentity, scopeReasonNoServices} {
		_, _, err := errSearchScope("", &v2LoopPlan{Scope: userScope{Unscoped: true, Reason: r}, FleetAsked: true})
		var te mcp.ToolErrorer
		if !errors.As(err, &te) || te.ToolError().Error != mcptools.ErrNeedsScope {
			t.Errorf("%s: takımsız kullanıcıda filo taraması olmamalı: %v", r, err)
		}
	}
	if sv, _, err := errSearchScope("", &v2LoopPlan{Scope: userScope{Unscoped: true, Reason: scopeReasonEscape}}); err != nil || sv != nil {
		t.Fatalf("kaçış → filo: %v %v", sv, err)
	}
	if sv, label, _ := errSearchScope("gateway", &v2LoopPlan{Scope: userScope{Reason: scopeReasonNoTeam}}); len(sv) != 1 || label != "gateway" {
		t.Fatalf("servis verildiyse kapsam kuralı karışmaz: %v %q", sv, label)
	}
}

type fakeErrSearchReader struct {
	res    chstore.ErrorMessageResult
	err    error
	red    chstore.ServiceWindowRED
	gotQ   chstore.ErrorMessageQuery
	redHit int
}

func (f *fakeErrSearchReader) ErrorMessageSearch(_ context.Context, q chstore.ErrorMessageQuery) (chstore.ErrorMessageResult, error) {
	f.gotQ = q
	return f.res, f.err
}

func (f *fakeErrSearchReader) ServiceWindowRED(context.Context, string, time.Time, time.Time) (chstore.ServiceWindowRED, error) {
	f.redHit++
	return f.red, nil
}

func installErrSearchReader(t *testing.T, f *fakeErrSearchReader) {
	t.Helper()
	prev := errSearchReadFn
	errSearchReadFn = func(*Server) errSearchReader { return f }
	t.Cleanup(func() { errSearchReadFn = prev })
}

func errSearchFixture(from, to time.Time) chstore.ErrorMessageResult {
	return chstore.ErrorMessageResult{
		From: from, To: to, Total: 252, GroupCount: 4,
		FirstSeen: from.Add(time.Minute).UnixNano(), LastSeen: to.Add(-time.Minute).UnixNano(),
		Groups: []chstore.ErrorMessageGroup{
			{Service: "gateway", Span: "Gateway.Establish", Kind: "server", Message: "JWT signature expired", Count: 150, SampleTraceID: excTID1},
			{Service: "gateway", Span: "Gateway.Establish", Kind: "server", Message: "JWT issuer not trusted", Count: 70, SampleTraceID: excTID2},
			{Service: "web-bff", Span: "gateway/Establish", Kind: "client", Peer: "gateway", Message: "JWT signature expired", Count: 30},
			{Service: "gateway", Span: "Gateway.Refresh", Kind: "server", Message: "JWT   missing", Count: 2},
		},
	}
}

func TestLFErrorSearchRendersMatches(t *testing.T) {
	to := time.Now().UTC()
	from := to.Add(-time.Hour)
	f := &fakeErrSearchReader{res: errSearchFixture(from, to), red: chstore.ServiceWindowRED{Errors: 300}}
	installErrSearchReader(t, f)
	c, err := lfPlanTopErrors(mcptools.LFTopErrorsArgs{Service: "gateway", Contains: "JWT"})
	if err != nil {
		t.Fatal(err)
	}
	c.Tool = mcptools.LFTopErrorsName
	out, err := (&Server{}).lfRun(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	res := out.(lfResult)
	t.Logf("kanıt (%d B):\n%s", len(res.Evidence), res.Evidence)
	if f.gotQ.Text != "JWT" || len(f.gotQ.Services) != 1 || f.gotQ.Services[0] != "gateway" || f.redHit != 1 {
		t.Fatalf("okuma: %+v red=%d", f.gotQ, f.redHit)
	}
	for _, want := range []string{
		`Hata mesajı araması — "JWT" · gateway, son 1sa`,
		"Eşleşen: 252 hatalı span — servisin 300 hatasının %84'i.",
		"Pencerede ilk ",
		"Not: ilk eşleşme pencerenin başında — daha eskiden beri olabilir; range_s'i genişlet (en çok 1gün).",
		"Operasyonlar: gateway · Gateway.Establish (server) 220 · web-bff · gateway/Establish (client → gateway) 30 · gateway · Gateway.Refresh (server) 2.",
		`- "JWT signature expired" 180`,
		`- "JWT issuer not trusted" 70`,
		"Örnek trace: " + excTID1 + ", " + excTID2,
	} {
		if !strings.Contains(res.Evidence, want) {
			t.Errorf("kanıtta yok: %q", want)
		}
	}
	if len(res.Evidence) > errSearchMaxBytes || res.View != lfErrSearchView || res.Returned != nil {
		t.Fatalf("gövde: %d B, %+v", len(res.Evidence), res)
	}
}

func TestLFErrorSearchNoMatchIsExplicit(t *testing.T) {
	to := time.Now().UTC()
	f := &fakeErrSearchReader{res: chstore.ErrorMessageResult{From: to.Add(-time.Hour), To: to}}
	installErrSearchReader(t, f)
	c, _ := lfPlanTopErrors(mcptools.LFTopErrorsArgs{Service: "pricing", Contains: "timeout"})
	c.Tool = mcptools.LFTopErrorsName
	out, err := (&Server{}).lfRun(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	res := out.(lfResult)
	if !strings.Contains(res.Evidence, "Eşleşen hata mesajı yok (span hata mesajları tarandı)") || res.Note != "" || f.redHit != 0 {
		t.Fatalf("eşleşme yok açık yazılmalı (boş kanıt notu değil): %+v", res)
	}
	// okuma hatası yokluk sayılmaz
	f.err = errors.New("code: 159, timeout exceeded")
	out, _ = (&Server{}).lfRun(context.Background(), c)
	if ev := out.(lfResult).Evidence; !strings.Contains(ev, "okunamadı") || !strings.Contains(ev, "YOKLUK kanıtı değil") {
		t.Fatalf("okuma hatası: %q", ev)
	}
}

func TestLFErrorSearchTeamlessFleetAsksScope(t *testing.T) {
	installErrSearchReader(t, &fakeErrSearchReader{})
	c, _ := lfPlanTopErrors(mcptools.LFTopErrorsArgs{Contains: "timeout"})
	c.Tool = mcptools.LFTopErrorsName
	ctx := withV2LoopPlan(context.Background(), &v2LoopPlan{Scope: userScope{Unscoped: true, Reason: scopeReasonNoTeam}})
	_, err := (&Server{}).lfRun(ctx, c)
	var te mcp.ToolErrorer
	if !errors.As(err, &te) || te.ToolError().Error != mcptools.ErrNeedsScope {
		t.Fatalf("takımsız servissiz arama needs_scope dönmeli: %v", err)
	}
}

func TestRenderErrorSearchByteCapAndClamp(t *testing.T) {
	to := time.Now().UTC()
	r := chstore.ErrorMessageResult{From: to.Add(-24 * time.Hour), To: to, Total: 9, GroupCount: 900}
	long := strings.Repeat("ğ", 300)
	for i := 0; i < 6; i++ {
		r.Groups = append(r.Groups, chstore.ErrorMessageGroup{Service: long, Span: long, Kind: "client", Peer: long, Message: long + string(rune('a'+i)), Count: 1})
	}
	out := renderErrorSearchTR(errSearchView{Text: "timeout", Scope: "x", Res: r, WindowS: 7 * 86400, ClampedToS: 86400})
	if len(out) > errSearchMaxBytes {
		t.Fatalf("%d B > %d B:\n%s", len(out), errSearchMaxBytes, out)
	}
	if !strings.Contains(out, "Not: pencere 1gün ile sınırlandı") || !strings.Contains(out, "en çok görülen 6 gruptan (toplam 900 grup)") {
		t.Fatalf("tavan notları:\n%s", out)
	}
}

func TestEvalLFTopErrorsContainsStub(t *testing.T) {
	turn := &evalConvTurn{Stubs: map[string]json.RawMessage{}}
	h := evalConvStubHandler(turn, mcptools.LFTopErrorsName)
	raw, _ := json.Marshal(map[string]any{"service": "payments", "contains": "timeout"})
	v, err := h(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	r := v.(lfResult)
	if r.View != lfErrSearchView || !strings.Contains(r.Evidence, "Eşleşen: 598 hatalı span") || !strings.Contains(r.Evidence, "psp.example.net") {
		t.Fatalf("sahte: %+v", r)
	}
	raw, _ = json.Marshal(map[string]any{"service": "orders", "contains": "JWT"})
	v, _ = h(context.Background(), raw)
	if ev := v.(lfResult).Evidence; !strings.Contains(ev, "Eşleşen hata mesajı yok (span hata mesajları tarandı)") || !strings.Contains(ev, "hata olmadığını göstermez") {
		t.Fatalf("eşleşme yok: %q", ev)
	}
	raw, _ = json.Marshal(map[string]any{"contains": "timeout"})
	v, _ = h(context.Background(), raw)
	if ev := v.(lfResult).Evidence; !strings.Contains(ev, "· filo, son 1sa") || !strings.Contains(ev, "Eşleşen: 812 hatalı span") {
		t.Fatalf("filo sahtesi: %q", ev)
	}
	if ev := turn.defaultEvidence(); len(ev) != 3 || !strings.HasPrefix(ev[0], "top_errors Hata mesajı araması") {
		t.Fatalf("kayıt (noteDefaultEvidence): %v", ev)
	}
}

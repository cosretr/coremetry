package api

// chat_error_message_prefetch_test.go — hata mesajı ön-getirmesi: soru
// tanıyıcısı (tablo), plan kapısı ve penceresi, okuma hatası tohumlanmaz,
// v2 ucundan uçtan uca tohumlama (gerçek top_errors işleyicisi, sahte okuyucu).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

var errMsgTestServices = []string{"quote-engine", "auth-gateway", "card-api", "checkout"}

func TestErrMsgAskDetect(t *testing.T) {
	for _, tc := range []struct {
		q, resolved string
		kw          string // "" = eşleşme yok
		since       bool
	}{
		// varlık (TR)
		{"quote-engine'de timeout var mı?", "quote-engine", "timeout", false},
		{"quote-engine'de timeout var mi", "quote-engine", "timeout", false},
		{"card-api'de fraud decline hataları var mı?", "card-api", "fraud decline", false},
		{"card-api servisinde connection refused hatası var mı", "card-api", "connection refused", false},
		{"quote-engine'de son 6 saatte timeout görülüyor mu?", "quote-engine", "timeout", false},
		{"quote-engine'de `deadline exceeded` var mı?", "quote-engine", "deadline exceeded", false},
		{`quote-engine'de "FX marks" var mı?`, "quote-engine", "FX marks", false},
		{"quote'ta timeout'lar var mı?", "quote-engine", "timeout", false},
		{"timeout var mı?", "quote-engine", "timeout", false}, // servis konuşma öznesinden
		// ne zamandan beri (TR)
		{"auth-gateway'de JWT hataları ne zamandan beri var?", "auth-gateway", "JWT", true},
		{"auth-gateway'de JWT hataları ne zamandır var", "auth-gateway", "JWT", true},
		{"JWT hataları ilk ne zaman başladı?", "auth-gateway", "JWT", true},
		// İngilizce
		{"any timeout errors in quote-engine?", "quote-engine", "timeout", false},
		{"are there JWT errors on auth-gateway", "auth-gateway", "JWT", false},
		{"auth-gateway JWT errors since when?", "auth-gateway", "JWT", true},
		{"when did JWT errors start in auth-gateway?", "auth-gateway", "JWT", true},
		// eşleşme yok: genel sözcük / ölçü / servis adı / boş
		{"quote-engine'de hata var mı?", "quote-engine", "", false},
		{"quote-engine'de sorun var mı?", "quote-engine", "", false},
		{"quote-engine'de exception var mı?", "quote-engine", "", false},
		{"any errors in quote-engine?", "quote-engine", "", false},
		{"quote-engine'de gecikme var mı?", "quote-engine", "", false},
		{"quote-engine'de p99 artışı var mı?", "quote-engine", "", false},
		{"quote-engine'de hata oranı yüksek mi var mı", "quote-engine", "", false},
		{"quote-engine'de 5xx var mı?", "quote-engine", "", false},
		{"quote-engine var mı?", "quote-engine", "", false},
		{"son 1 saatte hata var mı?", "", "", false},
		// eşleşme yok: sağlık / nasıl / neden / kıyas / log / hangi / şekilsiz
		{"quote-engine nasıl?", "quote-engine", "", false},
		{"quote-engine'de timeout neden var?", "quote-engine", "", false},
		{"quote-engine sağlığı nasıl, timeout var mı?", "quote-engine", "", false},
		{"quote-engine'de dünle kıyasla timeout var mı?", "quote-engine", "", false},
		{"quote-engine loglarında timeout var mı?", "quote-engine", "", false},
		{"hangi operasyonda timeout var?", "quote-engine", "", false},
		{"quote-engine'de timeout arttı mı?", "quote-engine", "", false},
		{"quote-engine'de timeout ya da JWT var mı?", "quote-engine", "", false}, // iki ayrı aday: model seçsin
		{"how many timeout errors in quote-engine?", "quote-engine", "", false},
	} {
		got, ok := errMsgAskDetect(tc.q, errMsgTestServices, tc.resolved)
		if tc.kw == "" {
			if ok {
				t.Errorf("%q: eşleşme beklenmiyordu, %+v", tc.q, got)
			}
			continue
		}
		if !ok || got.Keyword != tc.kw || got.SinceWhen != tc.since {
			t.Errorf("%q: %+v %v, istenen %q since=%v", tc.q, got, ok, tc.kw, tc.since)
		}
	}
	// "login" log sözcüğü değildir
	if got, ok := errMsgAskDetect("auth-gateway'de login failed var mı?", errMsgTestServices, "auth-gateway"); !ok || got.Keyword != "login failed" {
		t.Errorf("login: %+v %v", got, ok)
	}
}

func TestErrMsgPrefetchPlan(t *testing.T) {
	base := errMsgPrefetchIn{LoopFirst: true, Offered: true, Service: "quote-engine", Question: "quote-engine'de timeout var mı?"}
	plan := func(in errMsgPrefetchIn) (mcptools.LFTopErrorsArgs, bool) {
		raw, ok := errMsgPrefetchPlan(in, errMsgTestServices)
		var a mcptools.LFTopErrorsArgs
		if ok {
			_ = json.Unmarshal(raw, &a)
		}
		return a, ok
	}
	if a, ok := plan(base); !ok || a.Service != "quote-engine" || a.Contains != "timeout" || a.RangeS != 3600 || a.Breakdown != "" {
		t.Fatalf("varlık: %+v %v", a, ok)
	}
	since := base
	since.Question = "quote-engine'de timeout ne zamandan beri var?"
	if a, ok := plan(since); !ok || a.RangeS != 86400 {
		t.Fatalf("ne zamandan beri 24 sa: %+v %v", a, ok)
	}
	win := base
	win.Question = "quote-engine'de son 6 saatte timeout var mı?"
	if a, ok := plan(win); !ok || a.RangeS != 6*3600 {
		t.Fatalf("açık pencere: %+v %v", a, ok)
	}
	win.Question = "quote-engine'de son 3 günde timeout var mı?"
	if a, ok := plan(win); !ok || a.RangeS != 86400 {
		t.Fatalf("pencere aracın 24 sa tavanında: %+v %v", a, ok)
	}
	for name, in := range map[string]errMsgPrefetchIn{
		"döngü-önce değil": {Offered: true, Service: "quote-engine", Question: base.Question},
		"araç sunulmuyor":  {LoopFirst: true, Service: "quote-engine", Question: base.Question},
		"kapalı tur":       {LoopFirst: true, Offered: true, Blocked: true, Service: "quote-engine", Question: base.Question},
		"servis yok":       {LoopFirst: true, Offered: true, Question: "timeout var mı?"},
		"genel sözcük":     {LoopFirst: true, Offered: true, Service: "quote-engine", Question: "quote-engine'de hata var mı?"},
	} {
		if a, ok := plan(in); ok {
			t.Errorf("%s: koşmamalı: %+v", name, a)
		}
	}
}

func TestErrMsgSeedKeep(t *testing.T) {
	ok, _ := json.Marshal(lfResult{Tool: "top_errors", Evidence: "Hata mesajı araması — \"timeout\" · quote-engine"})
	bad, _ := json.Marshal(lfResult{Tool: "top_errors", Evidence: errSearchUnreadHead + " (\"timeout\" · quote-engine): code: 159"})
	if !errMsgSeedKeep(string(ok)) || errMsgSeedKeep(string(bad)) {
		t.Fatal("okuma hatası tohumlanmamalı, sonuç tohumlanmalı")
	}
}

// errMsgExchange — v2 ucundan tek tur; top_errors GERÇEK işleyiciyle (sahte okuyucu).
func errMsgExchange(t *testing.T, f *fakeErrSearchReader, question string) (lfRun, *verifyCapture) {
	t.Helper()
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	setVerification(t, chstore.CosreVerifyEnforce)
	vc := captureVerify(t)
	installErrSearchReader(t, f)
	l := newSplitLLM(t, func(_ string, _ int, _ map[string]any) (int, map[string]any) {
		return 200, answerMsg("checkout'ta son 1 saatte 23 timeout hatası var.")
	})
	s, _ := splitServer(t, l, nil, false)
	setCosreV2(t, s, true)
	chatLoopHandlerSeam = nil // gerçek araç işleyicileri
	raw, _ := json.Marshal(map[string]any{"messages": []map[string]any{{"role": "user", "text": question}}})
	r := httptest.NewRequest(http.MethodPost, "/api/cosre/v2/chat", bytes.NewReader(raw))
	r = r.WithContext(auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: "u1", Email: "u1@example.test", Role: auth.RoleViewer}))
	w := serveV2(s, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	return lfRun{bodies: l.bodies(), stream: w.Body.String()}, vc
}

func TestErrMsgPrefetchSeedsLoop(t *testing.T) {
	to := time.Now().UTC()
	f := &fakeErrSearchReader{res: chstore.ErrorMessageResult{From: to.Add(-time.Hour), To: to, Total: 23, GroupCount: 1,
		FirstSeen: to.Add(-30 * time.Minute).UnixNano(), LastSeen: to.Add(-time.Minute).UnixNano(),
		Groups: []chstore.ErrorMessageGroup{{Service: "checkout", Span: "Quote.Price", Kind: "server", Message: "valuation timed out waiting for marks", Count: 23}}}}
	run, vc := errMsgExchange(t, f, "checkout'ta timeout var mı?")
	if f.gotQ.Text != "timeout" || len(f.gotQ.Services) != 1 || f.gotQ.Services[0] != "checkout" {
		t.Fatalf("okuma: %+v", f.gotQ)
	}
	if got := f.gotQ.To.Sub(f.gotQ.From); got != time.Hour {
		t.Errorf("varlık penceresi 1 sa olmalı: %v", got)
	}
	if len(run.bodies) != 1 {
		t.Fatalf("tek model çağrısı (cevap) bekleniyordu: %d", len(run.bodies))
	}
	body := run.bodies[0]
	for _, want := range []string{errMsgPrefetchCallID, "valuation timed out waiting for marks", `\"contains\":\"timeout\"`} {
		if !bytes.Contains(body, []byte(want)) {
			t.Errorf("ilk model çağrısı tohumu taşımalı: %q yok", want)
		}
	}
	// tohum taslak denetiminin kanıtında: cevaptaki 23 doğrulanır
	if len(vc.rows) != 1 || !strings.HasSuffix(vc.rows[0].Verify, " enforce=pass") {
		t.Errorf("denetim tohum kanıtını görmeli: %+v", vc.rows)
	}
	// adım çipleri: dış top_errors + iç error_message_search
	for _, want := range []string{`"toolName":"top_errors"`, `"toolName":"error_message_search"`} {
		if !strings.Contains(run.stream, want) {
			t.Errorf("akışta adım çipi yok: %s", want)
		}
	}
}

func TestErrMsgPrefetchNegatives(t *testing.T) {
	for _, q := range []string{"checkout'ta hata var mı?", "timeout var mı?", "checkout nasıl?"} {
		f := &fakeErrSearchReader{}
		run, _ := errMsgExchange(t, f, q)
		if f.gotQ.Text != "" {
			t.Errorf("%q: ön-getirme koşmamalıydı: %+v", q, f.gotQ)
		}
		if len(run.bodies) > 0 && bytes.Contains(run.bodies[0], []byte(errMsgPrefetchCallID)) {
			t.Errorf("%q: tohum olmamalı", q)
		}
	}
}

func TestErrMsgPrefetchReadErrorSeedsNothing(t *testing.T) {
	f := &fakeErrSearchReader{err: errors.New("code: 159, timeout exceeded")}
	run, vc := errMsgExchange(t, f, "checkout'ta timeout var mı?")
	if f.gotQ.Text != "timeout" {
		t.Fatalf("okuma denenmeliydi: %+v", f.gotQ)
	}
	if len(run.bodies) == 0 || bytes.Contains(run.bodies[0], []byte(errMsgPrefetchCallID)) {
		t.Fatal("okuma hatası tohumlanmamalı (model aracı kendisi çağırabilir)")
	}
	if len(vc.rows) == 1 && strings.HasSuffix(vc.rows[0].Verify, " enforce=pass") {
		t.Errorf("tohumsuz turda 23 kanıtsız kalmalı (kontrol): %+v", vc.rows)
	}
}

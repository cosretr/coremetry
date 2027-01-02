package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestCodeAskConsent(t *testing.T) {
	for _, c := range []struct {
		q        string
		v2, pill bool
		want     bool
	}{
		{"LedgerService.java:214'te NullPointerException var. kodu incele, neden oluyor?", true, false, true},
		{"loan-service LoanService.Apply neden yavaş? koda da bak", true, false, true},
		{"kodu incele", false, false, false}, // klasik sohbet değişmez
		{"kodu incele", true, true, false},   // hap zaten açık
		{"koda bakma, metriklerden söyle", true, false, false},
		{"BQRZ001 koduna bak", true, false, false},
		{"hata koduna bak", true, false, false},
		{"500 koduna bak", true, false, false},
		{"ORA-00942 koduna bak", true, false, false},
		{"fonksiyon kodunu kontrol et", true, false, false},
		{"loan-service neden yavaş", true, false, false},
		// açık ret onay sayılmaz
		{"don't read the code", true, false, false},
		{"don’t read the code", true, false, false},
		{"do not check the code, just logs", true, false, false},
		{"you don't need to look at the code", true, false, false},
		{"don't guess, check the code", true, false, true},
		{"why don't you check the code", true, false, true},
		{"kodu kontrol etme, loglara bak", true, false, false},
		// iş kodu kaynak kod değildir
		{"şube koduna bak", true, false, false},
		{"ürün kodunu kontrol et", true, false, false},
		{"kampanya koduna bak", true, false, false},
		{"müşterinin kodunu kontrol et", true, false, false},
		{"müşteri kodu kontrol ediliyor mu", true, false, false},
		{"para birimi kodu kontrolü yapılıyor mu", true, false, false},
		{"kodu kontrol ediliyor mu", true, false, false},
		// kaynak kod
		{"loan-service'in kodunu incele", true, false, true},
		{"LoanService kodunu incele", true, false, true},
		{"servisin kodunu kontrol et", true, false, true},
		{"lütfen kodu incele", true, false, true},
		{"nedenini bulmak için kodu incele", true, false, true},
	} {
		if got := codeAskConsent(c.v2, c.pill, c.q); got != c.want {
			t.Errorf("%q v2=%v hap=%v → %v", c.q, c.v2, c.pill, got)
		}
	}
}

func TestCodeUsageAsk(t *testing.T) {
	for q, want := range map[string]bool{
		"LedgerService.post metodunu kimler kullanıyor":                              true,
		"ledger-service deposunda post metodunu hangi kodlar çağırıyor, hepsini bul": true,
		"CreditClient nerelerde kullanılıyor":                                        true,
		"who calls LedgerService.post?":                                              true,
		"where is CreditClient used":                                                 true,
		"hangi kütüphaneyi kullanıyor":                                               false,
		"kimlik doğrulama nasıl kullanılıyor":                                        false,
		"LedgerService.post neden yavaş":                                             false,
	} {
		if got := codeUsageAsk(q); got != want {
			t.Errorf("%q → %v", q, got)
		}
	}
}

func TestCodeSymbolAsk(t *testing.T) {
	for q, want := range map[string]bool{
		"LedgerService.post metodunu kimler kullanıyor": true,
		"ChargeHandler sınıfına bak":                    true,
		"PAYMENT_CREATE operasyonu neden yavaş":         false,
		"orders-api neden yavaş":                        false,
	} {
		if got := codeSymbolAsk(q); got != want {
			t.Errorf("%q → %v", q, got)
		}
	}
}

func TestCodeRefsIn(t *testing.T) {
	for _, c := range []struct {
		q    string
		want []codeFileRef
	}{
		{"ledger-service loglarında LedgerService.java:214'te NullPointerException var", []codeFileRef{{"LedgerService.java", 214}}},
		{"src/main/java/LoanService.java 88. satırda ne var", []codeFileRef{{"src/main/java/LoanService.java", 88}}},
		{"handler.go line 12 ile handler.go:12 aynı", []codeFileRef{{"handler.go", 12}}},
		{"A.java:1 B.java:2 C.java:3 D.java:4", []codeFileRef{{"A.java", 1}, {"B.java", 2}, {"C.java", 3}}},
		{"java.lang.NullPointerException: x\n\tat org.springframework.web.Foo.bar(Foo.java:10)\n\tat com.example.ledger.LedgerService.post(LedgerService.java:214)\n", []codeFileRef{{"LedgerService.java", 214}}},
		{"orders-api:8080 yanıt vermiyor", nil},
		{"LedgerService.java dosyasını aç", nil},
	} {
		if got := codeRefsIn(c.q); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q → %+v", c.q, got)
		}
	}
}

// Bulgu 76: gerçek kayıtta hap açılınca 81 araç, 93.323 B gidiyordu.
func TestCodeTurnCatalogIsShort(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	rg := newCoRig(t)
	withCodeSearch(rg.s.devops)
	rg.postV2(t, coUID, map[string]any{"code": true}, "ChargeHandler sınıfına bak")
	call := rg.llm.calls()[0]
	names := llmToolNames(call)
	for _, n := range []string{mcptools.SearchCodeToolName, mcptools.SourceCodeToolName, mcptools.RepoOverviewToolName, mcptools.LFTopErrorsName, mcptools.FindTracesName} {
		if !hasToolName(names, n) {
			t.Errorf("%s kısa katalogda yok", n)
		}
	}
	b, _ := json.Marshal(call["tools"])
	sys := llmSystem(call)
	t.Logf("%d araç, %d B araç tablosu, %d B istem", len(names), len(b), len(sys))
	if len(names) > 20 || len(b) > mcptools.SkillMaxBytes {
		t.Errorf("kod turu kataloğu uzun: %d araç, %d B", len(names), len(b))
	}
	if !strings.Contains(sys, copilot.CodeTurnShortAddendum()) || strings.Contains(sys, copilot.CodeReviewAddendum()) || len(sys) > 12000 {
		t.Errorf("kod turu istemi: %d B", len(sys))
	}
	// Kitle kapalıysa bugünkü katalog kalır.
	setLoopFirst(t, chstore.CosreLoopFirstOff)
	rg2 := newCoRig(t)
	rg2.postV2(t, coUID, map[string]any{"code": true}, "ChargeHandler sınıfına bak")
	if n := len(llmToolNames(rg2.llm.calls()[0])); n < 40 {
		t.Errorf("döngü-önce kapalıyken katalog değişmemeli: %d", n)
	}
}

// Bulgu 81: dosya:satır soruda → kod ilk model çağrısından ÖNCE okunur.
func TestCodeRefPrefetchBeforeModel(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	rg := newCoRig(t)
	body := rg.postV2(t, coUID, nil, "ChargeHandler.java:120'de hata var. kodu incele, neden oluyor?")
	first := llmMessagesText(rg.llm.calls()[0])
	if !strings.Contains(first, "ledger.post(card, 4711)") || !strings.Contains(first, mcptools.SourceCodeToolName) {
		t.Fatalf("kod önden okunmadı: %s\n%s", tailStr(first, 500), body)
	}
	if strings.Contains(body, scLeakMarker) {
		t.Fatal("kod tarayıcıya sızdı")
	}
	// Dosya yoksa çift konuşmaya girmez; model kendisi arar.
	rg2 := newCoRig(t)
	rg2.postV2(t, coUID, nil, "Yok.java:12'de hata var, kodu incele")
	if first := llmMessagesText(rg2.llm.calls()[0]); strings.Contains(first, "tool_call_id") {
		t.Fatalf("okunamayan dosya kanıt olarak girdi: %s", tailStr(first, 300))
	}
}

// Bulgu 80: kod turunda sembol adı operasyon seçtirip turu bitirmez.
func TestCodeTurnSkipsOperationChoice(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	rg := newCoRig(t)
	prev := opCatalogSeam
	opCatalogSeam = func(context.Context, []string, int) ([]chstore.CatalogOperation, error) {
		return []chstore.CatalogOperation{
			{Operation: "LedgerService.post", Source: "span", Service: "orders-api", CallCount: 9},
			{Operation: "LedgerService.postBatch", Source: "span", Service: "orders-api", CallCount: 5},
		}, nil
	}
	t.Cleanup(func() { opCatalogSeam = prev })
	for _, q := range []string{"LedgerService.post metodunu kimler kullanıyor", "LedgerService.post ve LedgerService.postBatch karşılaştır"} {
		n := len(rg.llm.calls())
		body := rg.postV2(t, coUID, map[string]any{"code": true}, q)
		if len(rg.llm.calls()) == n || strings.Contains(body, "operasyonla eşleşti") {
			t.Errorf("%q operasyon seçimiyle bitti:\n%s", q, tailStr(body, 400))
		}
	}
}

// usageGit — iki depolu sahte sunucu: süzgeçli arama kendi deposu, süzgeçsiz bütün depolar.
func usageGit(t *testing.T) *devops.Service {
	t.Helper()
	files := map[string]string{
		"orders-api/src/Ledger.java":  "class Ledger {\n  void post() {}\n}\n",
		"cards-api/src/CardPost.java": "class CardPost {\n  void go() {\n    ledger.post();\n  }\n}\n",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		enc := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch {
		case strings.HasSuffix(p, "/codesearchresults"):
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			row := func(repo, path string) map[string]any {
				return map[string]any{"path": "/" + path, "repository": map[string]string{"name": repo, "type": "git"}, "project": map[string]string{"name": "Payments"}}
			}
			res := []any{row("orders-api", "src/Ledger.java")}
			if f, _ := b["filters"].(map[string]any); len(f) == 0 {
				res = append(res, row("cards-api", "src/CardPost.java"))
			}
			enc(map[string]any{"results": res})
		case strings.HasSuffix(p, "/refs"):
			enc(map[string]any{"value": []map[string]string{{"name": "refs/heads/master"}}})
		case strings.HasSuffix(p, "/items"):
			for k, body := range files {
				repo, path, _ := strings.Cut(k, "/")
				if strings.Contains(p, "/"+repo+"/") && r.URL.Query().Get("path") == "/"+path {
					enc(map[string]any{"content": body})
					return
				}
			}
			w.WriteHeader(http.StatusNotFound)
		default:
			enc(map[string]any{"defaultBranch": "refs/heads/master"})
		}
	}))
	t.Cleanup(srv.Close)
	d := devops.New()
	d.Configure(devops.Settings{BaseURL: srv.URL, Collection: "DefaultCollection", Project: "Payments", PAT: "test-pat", Flavor: devops.FlavorServer, CodeSearch: true})
	return d
}

// Bulgu 77 ve 78: satır + metin, öteki depolar, telemetride çağıranlar.
func TestSearchCodeUsageAndLines(t *testing.T) {
	s := &Server{devops: usageGit(t)}
	prev := codeCallersSeam
	t.Cleanup(func() { codeCallersSeam = prev })
	var callers []chstore.BlastRadiusCaller
	var cerr error
	codeCallersSeam = func(context.Context, string) ([]chstore.BlastRadiusCaller, error) { return callers, cerr }
	base := auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: "u-usage"})
	run := func(ctx context.Context, q, query string) mcptools.CodeSearchResult {
		r, err := s.searchServiceCode(withCodeQuestion(ctx, true, q), "orders-api", query, 5)
		if err != nil || r.Outcome != "ok" {
			t.Fatalf("%+v %v", r, err)
		}
		return r
	}
	v2 := withCosreV2Loop(base)

	callers = []chstore.BlastRadiusCaller{{Service: "card-service", Calls: 40}}
	r := run(v2, "post metodunu kimler kullanıyor", "ref:post")
	if r.Hits[0].Line != 2 || r.Hits[0].Snippet != "void post() {}" {
		t.Errorf("kendi deposu satırı: %+v", r.Hits)
	}
	if len(r.Elsewhere) != 1 || r.Elsewhere[0].Repo != "cards-api" || r.Elsewhere[0].Line != 3 || r.Elsewhere[0].Snippet != "ledger.post();" {
		t.Errorf("öteki depo: %+v", r.Elsewhere)
	}
	if len(r.CallerServices) != 1 || !strings.Contains(r.CallersNote, "ölçülmedi") {
		t.Errorf("çağıran servis: %+v %q", r.CallerServices, r.CallersNote)
	}
	if got := scopeServicesFrom(mcptools.SearchCodeToolName, json.RawMessage(`{"service":"orders-api"}`), r); !reflect.DeepEqual(got, []string{"orders-api", "card-service"}) {
		t.Errorf("kapsam: %v", got)
	}
	callers, cerr = nil, errors.New("timeout")
	if r := run(v2, "post nerelerde kullanılıyor", "post"); !strings.Contains(r.CallersNote, "okunamadı") {
		t.Errorf("okunamadı: %q", r.CallersNote)
	}
	cerr = nil
	if r := run(v2, "post nerelerde kullanılıyor", "post"); !strings.Contains(r.CallersNote, "görülmedi") {
		t.Errorf("görülmedi: %q", r.CallersNote)
	}
	// Kullanım yeri sorulmadıysa ek arama yok; klasik sohbette hiçbiri yok.
	if r := run(v2, "post neden yavaş", "post"); len(r.Elsewhere) != 0 || r.CallersNote != "" || r.Hits[0].Line != 2 {
		t.Errorf("kullanım dışı: %+v", r)
	}
	if r := run(base, "post nerelerde kullanılıyor", "ref:post"); len(r.Elsewhere) != 0 || r.CallersNote != "" || r.Hits[0].Line != 0 {
		t.Errorf("klasik sohbet değişmemeli: %+v", r)
	}
}

// Bulgu 82: v2 eki eskisinden kısa; klasik ek aynen.
func TestCodeTurnShortPromptOnlyV2(t *testing.T) {
	v1 := chatCodeTurnPromptFor(context.Background(), true)
	v2 := chatCodeTurnPromptFor(withCosreV2Loop(context.Background()), true)
	if v1 != chatCodeTurnPromptTR(true) || chatCodeTurnPromptFor(withCosreV2Loop(context.Background()), false) != "" {
		t.Fatal("klasik ek / kapalı tur değişmemeli")
	}
	if len(v2) >= len(v1) {
		t.Errorf("v2 eki kısa olmalı: %d ≥ %d", len(v2), len(v1))
	}
	if a, b, c := strings.Index(v2, "1. Neden"), strings.Index(v2, "2. Satır"), strings.Index(v2, "3. Önerilen düzeltme"); a < 0 || b < a || c < b {
		t.Errorf("sıra neden, satır, düzeltme olmalı:\n%s", v2)
	}
}

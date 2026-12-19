package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestCodeScopeExtTriggers(t *testing.T) {
	cases := []struct {
		q         string
		ref, deep bool
		named     []string
	}{
		{q: "ledger-service'teki NPE'de ortak kütüphanedeki AccountGuard'a da bak", ref: true},
		{q: "ortak kütüphaneye de bak", ref: true},
		{q: "Bu çağrıyı yapan modülün koduna bak", ref: true},
		{q: "referans repoya bak", ref: true},
		{q: "bağımlı depoyu da incele", ref: true},
		{q: "look into the shared library too", ref: true},
		{q: "check the dependency repo as well", ref: true},
		{q: "bank-common reposuna da bak", named: []string{"bank-common"}},
		{q: "payment-service reposuna bak", named: []string{"payment-service"}},
		{q: "bu servisin deposuna bak"},
		{q: "daha derin incele", deep: true},
		{q: "detaylı incele", deep: true},
		{q: "tüm ilgili dosyaları oku", deep: true},
		{q: "take a deeper look at the code", deep: true},
		{q: "read all relevant files", deep: true},
		{q: "ortak kütüphaneye de bak ve derinlemesine incele", ref: true, deep: true},
		// negatifler
		{q: "kütüphane sürümü ne"},
		{q: "daha derin bir sorun var mı"},
		{q: "ortak kütüphane hangi sürümde"},
		{q: "ortak kütüphaneye bakma, yalnız servise bak"},
		{q: "detaylı bilgi ver"},
		{q: "bank-common reposu nerede"},
		{q: "ledger-service'teki NPE neden oluyor"},
		{q: "kodu incele"},
		{q: "ortak kütüphaneye bakmana gerek yok"},
		{q: "ortak kütüphaneye bakmak istemiyorum"},
		{q: "ortak kütüphaneye bakmayalım"},
		{q: "detaylı incele demedim"},
		{q: "no need to look at the shared library"},
		{q: "do not read the dependency repo"},
		{q: "ortak kütüphane bakiyesi ne"},
		{q: "ortak kütüphane okul projesi mi"},
		{q: "shared library access actually digital"},
		{q: "acil: ortak kütüphane sürümü"},
		{q: "give me a detailed analysis of the outage"},
		{q: "deep dive into the latency"},
		{q: "ortak kütüphaneye bakar mısın", ref: true},
		{q: "ortak kütüphaneyi de okuyabilir misin", ref: true},
		{q: "dig into the shared library code", ref: true},
		{q: "do a deep dive into the code", deep: true},
	}
	for _, c := range cases {
		named := namedRepoMentions(c.q)
		if got := isReferencedRepoAsk(c.q); got != c.ref {
			t.Errorf("ref(%q) = %v, want %v", c.q, got, c.ref)
		}
		if got := isDeepCodeAsk(c.q); got != c.deep {
			t.Errorf("deep(%q) = %v, want %v", c.q, got, c.deep)
		}
		if strings.Join(named, ",") != strings.Join(c.named, ",") {
			t.Errorf("named(%q) = %v, want %v", c.q, named, c.named)
		}
		x := decideCodeExt(c.q, 6, 10000)
		if (x != nil) != (c.ref || c.deep || len(c.named) > 0) || (x != nil && x.Ref != c.ref) {
			t.Errorf("decideCodeExt(%q) = %v", c.q, x)
		}
	}
}

func TestDeepCodeLimits(t *testing.T) {
	cases := []struct{ lookup, runes, files, max int }{
		{0, 0, 15, 30000},
		{6, 10000, 15, 30000},
		{4, 2000, 10, 6000},
		{30, 20000, 30, 60000},
		{13, 20000, 30, 60000},
	}
	for _, c := range cases {
		f, r := deepCodeLimits(c.lookup, c.runes)
		if f != c.files || r != c.max {
			t.Errorf("deepCodeLimits(%d,%d) = %d,%d want %d,%d", c.lookup, c.runes, f, r, c.files, c.max)
		}
	}
}

func TestCodeExtNilIsUnchanged(t *testing.T) {
	var x *codeExt
	if c, r := x.loopBudget(6, 4); c != 6 || r != 4 {
		t.Fatalf("nil loopBudget changed: %d %d", c, r)
	}
	if x.promptTR() != "" {
		t.Fatal("nil prompt not empty")
	}
	if got := withCodeExtAudit(`{"profile":"p"}`, nil); got != `{"profile":"p"}` {
		t.Fatalf("nil audit changed: %s", got)
	}
	byName := map[string]mcp.ToolHandler{mcptools.SourceCodeToolName: func(context.Context, json.RawMessage) (any, error) { return nil, nil }}
	wrapCodeExtReads(byName, nil)
	if byName[mcptools.SourceCodeToolName] == nil {
		t.Fatal("handler lost")
	}
	if refTargetFor(context.Background(), "bank-common") != nil {
		t.Fatal("ref target without ext")
	}
	// derin olmayan genişleme de döngü bütçesini değiştirmez
	ref := decideCodeExt("ortak kütüphaneye de bak", 6, 10000)
	if c, r := ref.loopBudget(6, 4); c != 6 || r != 4 {
		t.Fatalf("ref-only loopBudget changed: %d %d", c, r)
	}
	deep := decideCodeExt("daha derin incele", 6, 10000)
	if c, r := deep.loopBudget(6, 4); c != 18 || r != 6 {
		t.Fatalf("deep loopBudget = %d %d", c, r)
	}
	a := withCodeExtAudit(`{"profile":"p"}`, deep)
	if !strings.Contains(a, `"codeScopeExt":{"deep":true,"files":15,"refRepos":false,"runes":30000}`) {
		t.Fatalf("audit: %s", a)
	}
}

func fakeRead(repo, path string, code string) mcp.ToolHandler {
	return func(context.Context, json.RawMessage) (any, error) {
		return map[string]any{"outcome": "ok", "repo": repo, "path": path, "from_line": 1, "to_line": 2, "code": code}, nil
	}
}

func readArgs(svc, file string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"service": svc, "file": file})
	return b
}

func TestDeepCodeBudgetLedger(t *testing.T) {
	x := decideCodeExt("tüm ilgili dosyaları oku", 2, 2000) // 5 dosya / 6000 karakter
	var mu sync.Mutex
	var steps []string
	x.emit = func(_ string, v any) {
		mu.Lock()
		steps = append(steps, v.(map[string]string)["label"])
		mu.Unlock()
	}
	calls := 0
	path := "src/A.java"
	byName := map[string]mcp.ToolHandler{mcptools.SourceCodeToolName: func(ctx context.Context, a json.RawMessage) (any, error) {
		calls++
		return fakeRead("ledger-service", path, strings.Repeat("x", 100))(ctx, a)
	}}
	wrapCodeExtReads(byName, x)
	for i := 0; i < 4; i++ {
		x.files["r/f"+string(rune('a'+i))] = true // 4 dosya önceden
	}
	call := func(file string) error {
		_, err := byName[mcptools.SourceCodeToolName](context.Background(), readArgs("ledger-service", file))
		return err
	}
	// 5. dosya (4 → 5)
	if err := call("A.java"); err != nil {
		t.Fatalf("first read: %v", err)
	}
	// tavanda: okunmuş dosya yeniden okunabilir
	if err := call("com.example.A"); err != nil {
		t.Fatalf("re-read at file limit: %v", err)
	}
	// tavanda: yeni dosya okunmaz, okuyucu çağrılmaz
	if err := call("B.java"); err == nil || !strings.Contains(err.Error(), "derin kod bütçesi doldu") || !strings.Contains(err.Error(), "bu çağrı okunmadı") {
		t.Fatalf("want budget error, got %v", err)
	}
	if calls != 2 {
		t.Fatalf("reader called %d times, want 2", calls)
	}
	// taban adı eşleşti ama farklı yol çözüldü: pencere modele verilmez
	path = "src/other/A.java"
	if err := call("A.java"); err == nil || !strings.Contains(err.Error(), "modele verilmedi") {
		t.Fatalf("new path at limit: %v", err)
	}
	if len(steps) != 2 || !strings.Contains(steps[0], "Kod okundu: ledger-service/src/A.java:1-2") || !strings.Contains(steps[0], "derin bütçe 5/5 dosya") {
		t.Fatalf("steps %v", steps)
	}
	if !strings.Contains(x.finalAuditDetails(), `"denied":2`) {
		t.Fatalf("final audit: %s", x.finalAuditDetails())
	}
}

// Kalan karakter bütçesi çağrının kod tavanı olur: toplam tavanı aşmaz.
func TestDeepCodeBudgetRuneCapPassedToReader(t *testing.T) {
	y := decideCodeExt("daha derin incele", 6, 2000) // 6000 karakter
	y.runes = 5900
	var gotCap int
	byName := map[string]mcp.ToolHandler{mcptools.SourceCodeToolName: func(ctx context.Context, a json.RawMessage) (any, error) {
		gotCap, _ = mcptools.SourceCodeRuneCap(ctx)
		return fakeRead("r", "B.java", strings.Repeat("y", 100))(ctx, a)
	}}
	wrapCodeExtReads(byName, y)
	if _, err := byName[mcptools.SourceCodeToolName](context.Background(), readArgs("r", "B.java")); err != nil {
		t.Fatal(err)
	}
	if gotCap != 100 {
		t.Fatalf("rune cap = %v, want 100", gotCap)
	}
	if _, err := byName[mcptools.SourceCodeToolName](context.Background(), readArgs("r", "B.java")); err == nil {
		t.Fatal("rune ceiling not enforced")
	}
}

func TestCodeFileBase(t *testing.T) {
	for in, want := range map[string]string{"src/a/LedgerService.java": "LedgerService", "LedgerService.java": "LedgerService",
		"com.bank.LedgerService": "LedgerService", "handlers/charge.go": "charge", "Main": "Main"} {
		if got := codeFileBase(in); got != want {
			t.Errorf("codeFileBase(%q) = %q want %q", in, got, want)
		}
	}
}

func TestRefOnlyTurnListsReadsWithoutBudget(t *testing.T) {
	x := decideCodeExt("ortak kütüphaneye de bak", 6, 10000)
	var steps []string
	x.emit = func(_ string, v any) { steps = append(steps, v.(map[string]string)["label"]) }
	x.addRef(devops.ReferencedRepo{Repo: "Bank-Common", Project: "demo", Coord: "com.bank:bank-common"}, "ledger-service")
	byName := map[string]mcp.ToolHandler{mcptools.SourceCodeToolName: fakeRead("Bank-Common", "AccountGuard.java", strings.Repeat("z", 50000))}
	wrapCodeExtReads(byName, x)
	for i := 0; i < 3; i++ {
		if _, err := byName[mcptools.SourceCodeToolName](context.Background(), readArgs("bank-common", "AccountGuard.java")); err != nil {
			t.Fatalf("ref-only turn must not enforce a budget: %v", err)
		}
	}
	if len(steps) != 4 || !strings.HasPrefix(steps[0], "Referans depo açıldı (yalnız bu tur): Bank-Common ← ledger-service (com.bank:bank-common)") ||
		!strings.Contains(steps[1], "Bank-Common/AccountGuard.java:1-2 · referans depo") {
		t.Fatalf("steps %v", steps)
	}
}

// Kapsam: istek olmayan kod turunda kapsam dışı depo okunamaz; istekli turda
// YALNIZ açılmış referans depo okunur.
func TestCodeScopeRefEnforcement(t *testing.T) {
	s := &Server{}
	ctx := withResolvedCodeScope(context.Background())
	resolvedCodeScopeFrom(ctx).add("ledger-service")

	if v := s.sourceScopeFor(ctx, "bank-common"); v.miss != devops.SourceOutOfScope {
		t.Fatalf("un-asked turn: want out_of_scope, got %+v", v)
	}
	// İstek var ama depo açılmadı (DevOps yok → tembel çözüm yok): yine kapsam dışı.
	x := decideCodeExt("ortak kütüphaneye de bak", 6, 10000)
	ctx2 := withCodeExt(ctx, x)
	if v := s.sourceScopeFor(ctx2, "bank-common"); v.miss != devops.SourceOutOfScope {
		t.Fatalf("asked but unresolved: want out_of_scope, got %+v", v)
	}
	x.addRef(devops.ReferencedRepo{Repo: "bank-common", Project: "demo", Coord: "com.bank:bank-common"}, "ledger-service")
	v := s.sourceScopeFor(ctx2, "bank-common")
	if v.miss != "" || v.err != nil || !strings.Contains(v.basis, "referans depo (kullanıcı istedi): bank-common ← ledger-service") {
		t.Fatalf("asked + opened: %+v", v)
	}
	if v := s.sourceScopeFor(ctx2, "other-lib"); v.miss != devops.SourceOutOfScope {
		t.Fatalf("unopened repo must stay out of scope: %+v", v)
	}
	res, miss, _ := s.sourceRepoFor(ctx2, "bank-common")
	if miss != "" || res.Repo != "bank-common" || res.Project.Value != "demo" || res.Source != codeRefSource {
		t.Fatalf("repo resolution: %+v %s", res, miss)
	}
	// Aynı ext'in ctx'i olmadan (sonraki tur) hedef yok.
	if refTargetFor(ctx, "bank-common") != nil {
		t.Fatal("ref target leaked without ext")
	}
}

func TestCodeExtPrompt(t *testing.T) {
	x := decideCodeExt("ortak kütüphaneye de bak, daha derin incele", 6, 10000)
	p := x.promptTR()
	if !strings.Contains(p, "referenced_repos") || !strings.Contains(p, "en çok 15 dosya / 30000 karakter") {
		t.Fatalf("prompt: %s", p)
	}
	if codeExtIf(false, x).promptTR() != "" {
		t.Fatal("codeExtIf(false) must drop the addendum")
	}
}

// fakeCatalogDevOps — koleksiyonun depo listesini dönen sahte DevOps.
func fakeCatalogDevOps(t *testing.T, repos ...[2]string) *devops.Service {
	t.Helper()
	var vals []string
	for _, r := range repos {
		vals = append(vals, `{"name":"`+r[0]+`","project":{"name":"`+r[1]+`"}}`)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/_apis/git/repositories") {
			_, _ = w.Write([]byte(`{"value":[` + strings.Join(vals, ",") + `]}`))
			return
		}
		_, _ = w.Write([]byte(`{"value":[]}`))
	}))
	t.Cleanup(srv.Close)
	dv := devops.New()
	dv.Configure(devops.Settings{BaseURL: srv.URL, Collection: "DefaultCollection", Project: "demo", PAT: "test-pat", Flavor: devops.FlavorServer})
	return dv
}

// Bulgu 1: adıyla anılan depo Ref'i YALNIZ katalogda bulunup öznenin kendi
// deposu değilse açar.
func TestNamedRepoOpensOnlyWhenResolvedAndNotOwn(t *testing.T) {
	s := &Server{devops: fakeCatalogDevOps(t, [2]string{"ledger-service", "demo"}, [2]string{"bank-common", "demo"}, [2]string{"payment-service", "demo"})}
	ctx := context.Background()
	noop := func(string, any) {}

	// katalogda yok → genişleme yok
	if x := s.startCodeExt(ctx, decideCodeExt("ghost-lib reposuna bak", 6, 10000), noop, []string{"ledger-service"}); x != nil {
		t.Fatalf("unknown name opened ext: %+v", x)
	}
	// "bu servisin deposuna bak" → aday bile yok
	if x := decideCodeExt("bu servisin deposuna bak", 6, 10000); x != nil {
		t.Fatalf("generic phrase opened ext: %+v", x)
	}
	// öznenin kendi deposu → açılmaz
	if x := s.startCodeExt(ctx, decideCodeExt("ledger-service reposuna bak", 6, 10000), noop, []string{"ledger-service"}); x != nil {
		t.Fatalf("own repo opened ext: %+v", x)
	}
	// katalogda olan başka depo → açılır
	x := s.startCodeExt(ctx, decideCodeExt("bank-common reposuna da bak", 6, 10000), noop, []string{"ledger-service"})
	if x == nil || !x.Ref || x.target("BANK-COMMON") == nil || strings.Join(x.NamedOpened, ",") != "bank-common" {
		t.Fatalf("named repo not opened: %+v", x)
	}
	// derin + çözülmeyen ad → derin kalır, Ref kapalı
	y := s.startCodeExt(ctx, decideCodeExt("ghost-lib reposuna bak, daha derin incele", 6, 10000), noop, nil)
	if y == nil || y.Ref || !y.Deep {
		t.Fatalf("deep+unknown: %+v", y)
	}
}

func TestNamedRefsOutsideOwn(t *testing.T) {
	refs := []devops.ReferencedRepo{{Repo: "Ledger-Service"}, {Repo: "bank-common"}}
	got := namedRefsOutsideOwn(refs, map[string]bool{"ledger-service": true})
	if len(got) != 1 || got[0].Repo != "bank-common" {
		t.Fatalf("%+v", got)
	}
}

func TestOrderedBasesSubjectFirst(t *testing.T) {
	got := orderedBases([]string{"ledger-service", "not-in-scope"}, []string{"a-svc", "bank-common", "ledger-service"}, "bank-common")
	if strings.Join(got, ",") != "ledger-service,a-svc" {
		t.Fatalf("%v", got)
	}
}

// Tembel açılış: kapsam dışı depo adı, kapsamdaki servisin özetindeki
// koordinatla çözülürse sourceScopeFor onu açar; özet hatasında bir yeniden
// deneme hakkı kalır.
func TestSourceScopeLazyOpensReferencedRepo(t *testing.T) {
	s := &Server{devops: fakeCatalogDevOps(t, [2]string{"ledger-service", "demo"}, [2]string{"bank-common", "demo"})}
	fail := true
	overviews := 0
	prev := refOverviewSeam
	refOverviewSeam = func(_ context.Context, base string) devops.RepoOverview {
		overviews++
		if fail {
			return devops.RepoOverview{Outcome: devops.SourceRateLimited}
		}
		return devops.RepoOverview{Outcome: devops.SourceOK, Repo: base, Project: "demo",
			DepFiles: []devops.DepFile{{Path: "pom.xml", Read: true, Parsed: true, Deps: []devops.Dep{{Name: "com.bank:bank-common"}, {Name: "org.x:spring-core"}}}}}
	}
	t.Cleanup(func() { refOverviewSeam = prev })

	ctx := withResolvedCodeScope(context.Background())
	resolvedCodeScopeFrom(ctx).add("ledger-service")
	x := decideCodeExt("ortak kütüphanedeki AccountGuard'a da bak", 6, 10000)
	var steps []string
	x = s.startCodeExt(ctx, x, func(_ string, v any) { steps = append(steps, v.(map[string]string)["label"]) }, []string{"ledger-service"})
	ctx = withCodeExt(ctx, x)

	if v := s.sourceScopeFor(ctx, "bank-common"); v.miss != devops.SourceOutOfScope {
		t.Fatalf("failed overview must not open: %+v", v)
	}
	fail = false
	v := s.sourceScopeFor(ctx, "bank-common")
	if v.miss != "" || !strings.Contains(v.basis, "bank-common ← ledger-service (com.bank:bank-common)") {
		t.Fatalf("lazy open: %+v (steps %v)", v, steps)
	}
	if overviews != 2 {
		t.Fatalf("overviews = %d, want 2 (one retry)", overviews)
	}
	// başarılı özetten sonra yeniden okunmaz; listede olmayan ad kapalı kalır
	if v := s.sourceScopeFor(ctx, "spring-core"); v.miss != devops.SourceOutOfScope || overviews != 2 {
		t.Fatalf("unlisted: %+v overviews=%d", v, overviews)
	}
	if !strings.Contains(strings.Join(steps, "\n"), "Referans depo açıldı (yalnız bu tur): bank-common ← ledger-service") {
		t.Fatalf("steps %v", steps)
	}
}

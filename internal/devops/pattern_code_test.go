package devops

import (
	"context"
	"strings"
	"testing"
)

const patternPath = "/src/main/java/com/acme/orders/OrderClient.java"

var patternAccum = clientSrc("@Service", "    private final RestClient.Builder restClientBuilder;", `    public Order get(String id) {
        return restClientBuilder.configureMessageConverters(c -> {}).build().get().body(Order.class);
    }`)

func patternSetup(t *testing.T, tree map[string]string, search func(string) []CodeSearchHit) (*fakeTFS, *Service, PatternCodeRequest) {
	t.Helper()
	f := newFakeTFS(t)
	for p, body := range tree {
		f.tree = append(f.tree, p)
		f.files[p] = body
	}
	f.searchFor = search
	cfg := f.settings()
	cfg.CodeSearch = true
	svc := New()
	svc.Configure(cfg)
	p, ok := MatchStackPattern(soeStack(chainFrame, 873))
	if !ok {
		t.Fatal("desen tanınmadı")
	}
	return f, svc, PatternCodeRequest{Repo: "orders-api", Service: "orders-api", Pattern: p}
}

func hitsAt(cfgProject, repo string, paths ...string) []CodeSearchHit {
	var out []CodeSearchHit
	for _, p := range paths {
		out = append(out, CodeSearchHit{Path: p, Repository: repo, Project: cfgProject})
	}
	return out
}

func TestFetchPatternCodeFindsAccumulation(t *testing.T) {
	var queries []string
	f, svc, req := patternSetup(t, map[string]string{patternPath: patternAccum}, func(q string) []CodeSearchHit {
		queries = append(queries, q)
		return hitsAt("P", "orders-api", patternPath)
	})
	cc := svc.FetchPatternCode(context.Background(), req)
	if cc.Outcome != CodeOK || len(cc.Windows) != 1 {
		t.Fatalf("sınıf=%s pencere=%d (%s)", cc.Outcome, len(cc.Windows), cc.Reason)
	}
	w := cc.Windows[0]
	if !w.Pattern || w.Line != 0 || w.CallLine == 0 || w.Frame != "OrderClient.get" || w.WebURL == "" {
		t.Fatalf("pencere: %+v", w)
	}
	if len(queries) != 1 || queries[0] != "configureMessageConverters ext:java" {
		t.Fatalf("aramalar: %q", queries)
	}
	pb := cc.PromptBlock()
	for _, want := range []string{"olası yer 1/1", "DESEN BİLGİSİ: ", "builder.clone()", "alan bildirimi", "\"kesin\" deme", "derlenmedi"} {
		if !strings.Contains(pb, want) {
			t.Errorf("blokta %q yok:\n%s", want, pb)
		}
	}
	if strings.Contains(pb, frameMarker) {
		t.Errorf("desen penceresinde hata satırı işareti var:\n%s", pb)
	}
	// İkinci çağrı önbellekten: yeni arama yok, blok aynı.
	n := f.hits["search"]
	if again := svc.FetchPatternCode(context.Background(), req); again.PromptBlock() != pb || f.hits["search"] != n {
		t.Fatalf("önbellek: arama %d → %d", n, f.hits["search"])
	}
}

func TestFetchPatternCodeNoFalseEvidence(t *testing.T) {
	ctor := clientSrc("@Service", "    private final RestClient rc;", `    public OrderClient(RestClient.Builder b) { this.rc = b.configureMessageConverters(c -> {}).build(); }`)
	for _, tt := range []struct {
		name  string
		tree  map[string]string
		hits  []CodeSearchHit
		wants string
		max   int // arama tavanı
	}{
		{"kurucuda bir kez ayarlanan builder kanıt değil", map[string]string{patternPath: ctor}, hitsAt("P", "orders-api", patternPath), "istek başına ekleme görülmedi (src/main/java", 2},
		{"başka deponun isabeti elenir", map[string]string{patternPath: patternAccum}, hitsAt("P", "billing", patternPath), "eşleşen kaynak dosya bulunamadı", 2},
		{"çalışan ağaçta olmayan dosya", map[string]string{"/src/A.java": "class A {}"}, hitsAt("P", "orders-api", patternPath), "eşleşen kaynak dosya bulunamadı", 2},
		{"test dosyası", map[string]string{"/src/test/java/com/acme/OrderClientTest.java": patternAccum}, hitsAt("P", "orders-api", "/src/test/java/com/acme/OrderClientTest.java"), "eşleşen kaynak dosya bulunamadı", 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, svc, req := patternSetup(t, tt.tree, func(string) []CodeSearchHit { return tt.hits })
			cc := svc.FetchPatternCode(context.Background(), req)
			if !cc.Empty() || cc.Outcome != CodeTreeMiss || !strings.Contains(cc.Reason, tt.wants) {
				t.Fatalf("sınıf=%s gerekçe=%q", cc.Outcome, cc.Reason)
			}
			if cc.PromptBlock() != "" || f.hits["search"] > tt.max {
				t.Fatalf("kod sızdı ya da %d arama", f.hits["search"])
			}
		})
	}
}

func TestFetchPatternCodeCaps(t *testing.T) {
	tree := map[string]string{}
	var paths []string
	for _, n := range []string{"A", "B", "C", "D", "E", "F"} {
		p := "/src/main/java/com/acme/" + n + "Client.java"
		tree[p] = strings.ReplaceAll(patternAccum, "OrderClient", n+"Client")
		paths = append(paths, p)
	}
	_, svc, req := patternSetup(t, tree, func(string) []CodeSearchHit { return hitsAt("P", "orders-api", paths...) })
	cc := svc.FetchPatternCode(context.Background(), req)
	if len(cc.Windows) != patternWindowMax || cc.Stats.Fetched != patternFetchMax || !strings.Contains(cc.Reason, "olası yer daha gösterilmedi") {
		t.Fatalf("pencere=%d çekim=%d gerekçe=%q", len(cc.Windows), cc.Stats.Fetched, cc.Reason)
	}
}

func TestFetchPatternCodeSearchOff(t *testing.T) {
	f, svc, req := patternSetup(t, map[string]string{patternPath: patternAccum}, nil)
	cfg := f.settings()
	cfg.CodeSearch = false
	svc.Configure(cfg)
	cc := svc.FetchPatternCode(context.Background(), req)
	if cc.Reason != PatternSearchOffNote || cc.Outcome != CodeNoStack || len(f.seen) != 0 {
		t.Fatalf("%s / %q / %d istek", cc.Outcome, cc.Reason, len(f.seen))
	}
}

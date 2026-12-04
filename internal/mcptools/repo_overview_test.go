package mcptools

// repo_overview_test — v0.10.2540: özet biçimi, tavan, "+N daha" sayımı,
// argüman kapısı, tarayıcıya giden künye ve dış MCP'de yokluk.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/sourcestate"
)

// overviewSample — jenerik, küçük bir depo özeti.
func overviewSample() devops.RepoOverview {
	return devops.RepoOverview{
		Outcome: devops.SourceOK, Repo: "orders-api", Project: "Shop", Branch: "release",
		SourceFiles: 42, TestFiles: 12, TreePaths: 80,
		Languages:   []devops.LangCount{{Lang: "Java", Files: 40}, {Lang: "SQL", Files: 2}},
		Packages:    []devops.DirCount{{Dir: "com.example.orders.api", Files: 10}, {Dir: "com.example.orders.service", Files: 8}},
		EntryPoints: []devops.EntryPoint{{Kind: "Application", Path: "src/main/java/com/example/orders/OrdersApplication.java"}, {Kind: "Controller", Path: "src/main/java/com/example/orders/api/OrderController.java"}},
		EntryTotal:  2,
		DepFiles: []devops.DepFile{
			{Path: "pom.xml", Kind: devops.DepMaven, Read: true, Parsed: true, Total: 2,
				Deps: []devops.Dep{{Name: "org.example:core", Version: "1.2.0"}, {Name: "org.example:web-kit", Version: "4.1.0"}}},
			{Path: "web/package.json", Kind: devops.DepNPM, Read: true, Parsed: false, Note: "ayrıştırılamadı"},
		},
	}
}

func TestFormatRepoOverviewGolden(t *testing.T) {
	got := formatRepoOverview(overviewSample(), overviewShrink[0])
	want := strings.Join([]string{
		"dosya: 42 kaynak · 12 test",
		"diller: Java 40 · SQL 2",
		"giriş noktaları (2):",
		"- Application src/main/java/com/example/orders/OrdersApplication.java",
		"- Controller src/main/java/com/example/orders/api/OrderController.java",
		"bağımlılık pom.xml: 2 — org.example:core 1.2.0, org.example:web-kit 4.1.0",
		"bağımlılık web/package.json: ayrıştırılamadı",
		"paketler: com.example.orders.api 10 · com.example.orders.service 8",
	}, "\n")
	if got != want {
		t.Fatalf("biçim:\n%s\n--- beklenen ---\n%s", got, want)
	}
}

// Büyük depo: zarf tavanda kalır, kesilen bölümler "+N daha" ile sayılır,
// kaynak durumu kırpıldı der; kesik ağaç söylenir.
func TestRepoOverviewResultFitsCap(t *testing.T) {
	o := overviewSample()
	o.TreeCapped, o.TreeNote = true, "depo ağacı 60000 yolda kesildi (tavan 60000) — sayılar okunan bölümün"
	for i := 0; i < 40; i++ {
		o.EntryPoints = append(o.EntryPoints, devops.EntryPoint{Kind: "Controller", Path: fmt.Sprintf("module-%02d/src/main/java/com/example/very/long/package/name/segment/Generated%02dController.java", i, i)})
		o.Packages = append(o.Packages, devops.DirCount{Dir: fmt.Sprintf("com.example.pkg%02d", i), Files: 40 - i})
	}
	o.EntryTotal = len(o.EntryPoints)
	var deps []devops.Dep
	for i := 0; i < 40; i++ {
		deps = append(deps, devops.Dep{Name: fmt.Sprintf("org.example.group%02d:artifact-with-long-name-%02d", i, i), Version: "1.0.0"})
	}
	o.DepFiles[0].Deps, o.DepFiles[0].Total = deps, 55
	res := repoOverviewResultFor("orders-api", RepoOverviewRead{RepoOverview: o})
	b, _ := json.Marshal(res)
	if len(b) > RepoOverviewMaxBytes {
		t.Fatalf("zarf %d B > tavan %d B", len(b), RepoOverviewMaxBytes)
	}
	for _, want := range []string{"ağaç kesik:", "daha", "giriş noktaları (42):"} {
		if !strings.Contains(res.Overview, want) {
			t.Fatalf("%q yok:\n%s", want, res.Overview)
		}
	}
	if !stateTruncated(res.Source) {
		t.Fatalf("kaynak durumu kırpıldı demeli: %+v", res.Source)
	}
	if res.DataNote == "" || res.Repo != "orders-api" || res.Ref != "release (dal)" {
		t.Fatalf("künye: %+v", res)
	}
	t.Logf("büyük depo özeti %d B:\n%s", len(b), res.Overview)
}

func TestRepoOverviewResultSmallSample(t *testing.T) {
	res := repoOverviewResultFor("orders-api", RepoOverviewRead{RepoOverview: overviewSample()})
	b, _ := json.Marshal(res)
	if len(b) > RepoOverviewMaxBytes || stateTruncated(res.Source) {
		t.Fatalf("küçük özet tavanda kırpılmamalı: %d B %+v", len(b), res.Source)
	}
	t.Logf("örnek (%d B): %s", len(b), b)
}

func TestRepoOverviewFailureCarriesNoOverview(t *testing.T) {
	res := repoOverviewResultFor("x", RepoOverviewRead{RepoOverview: devops.RepoOverview{Outcome: devops.SourceOutOfScope, Reason: "servis bu turda çözülmedi"}})
	if res.Overview != "" || res.DataNote != "" || res.Source.State == "" || !strings.Contains(res.Hint, "çözülmedi") {
		t.Fatalf("%+v", res)
	}
}

func TestRepoOverviewArgsGate(t *testing.T) {
	for raw, ok := range map[string]bool{
		`{"service":"orders-api"}`:                true,
		`{"service":"orders-api","repo":"other"}`: false, // depo seçilemez
		`{"service":"orders-api","ref":"main"}`:   false,
		`{"service":""}`:                          false,
		`{"service":"../etc"}`:                    false,
		``:                                        false,
	} {
		_, err := decodeRepoOverviewArgs(json.RawMessage(raw))
		if (err == nil) != ok {
			t.Errorf("%s: err=%v", raw, err)
		}
	}
}

// Araç: okuyucu yoksa dürüst not_configured; okuyucunun argüman hatası aynen.
func TestRepoOverviewToolHandler(t *testing.T) {
	tl := repoOverviewTool(Deps{})
	out, err := tl.Handler(context.Background(), json.RawMessage(`{"service":"orders-api"}`))
	if err != nil {
		t.Fatal(err)
	}
	if r := out.(repoOverviewResult); r.Outcome != string(devops.SourceUnconfigured) {
		t.Fatalf("%+v", r)
	}
	tl = repoOverviewTool(Deps{RepoOverview: func(context.Context, string) (RepoOverviewRead, error) {
		return RepoOverviewRead{}, fmt.Errorf("service %q bu trace'te bulunamadı", "x")
	}})
	if _, err := tl.Handler(context.Background(), json.RawMessage(`{"service":"x"}`)); err == nil {
		t.Fatal("kapsam dışı servis argüman hatası olmalı")
	}
}

// Tarayıcıya giden künye yol / bağımlılık adı taşımaz.
func TestRepoOverviewReferenceIsMasked(t *testing.T) {
	res := repoOverviewResultFor("orders-api", RepoOverviewRead{RepoOverview: overviewSample()})
	b, _ := json.Marshal(res)
	ref := RepoOverviewReference(string(b))
	for _, leak := range []string{"OrderController", "web-kit", "com.example"} {
		if strings.Contains(ref, leak) {
			t.Fatalf("künye %q sızdırıyor: %s", leak, ref)
		}
	}
	if !strings.Contains(ref, "orders-api") || RepoOverviewRefLine(string(b)) != "depo özeti: orders-api · release (dal)" {
		t.Fatalf("künye: %q / %q", ref, RepoOverviewRefLine(string(b)))
	}
}

// Dış MCP sunucusunda kayıtlı değil (read_source_code gibi sohbet-yalnız).
func TestRepoOverviewNotOnMCPServer(t *testing.T) {
	d := Deps{RepoOverview: func(context.Context, string) (RepoOverviewRead, error) { return RepoOverviewRead{}, nil }}
	srv := mcp.New("t", "v0")
	Register(srv, d)
	if strings.Contains(mcpToolsListRaw(t, srv), RepoOverviewToolName) {
		t.Fatal("repo_overview dış MCP tools/list'te görünmemeli")
	}
	if !hasChatTool(ChatToolList(d), RepoOverviewToolName) || hasChatTool(ChatToolList(Deps{}), RepoOverviewToolName) {
		t.Fatal("sohbette yalnız okuyucu varken sunulmalı")
	}
}

func hasChatTool(tools []mcp.Tool, name string) bool {
	for _, t := range tools {
		if t.Name == name {
			return true
		}
	}
	return false
}

// stateTruncated — kaynak durumu kırpıldı bayrağını taşıyor mu.
func stateTruncated(st sourcestate.Status) bool {
	if st.State == sourcestate.Truncated {
		return true
	}
	for _, f := range st.Flags {
		if f == sourcestate.Truncated {
			return true
		}
	}
	return false
}

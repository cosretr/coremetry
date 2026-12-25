package main

// Operatör kararı (2026-12-15): all modunda OpAMP opt-in; opamp pod'unun
// /readyz'i dinleyiciye bağlı; kapanış bütçeleri chart korumasıyla eşli.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/cilcenk/coremetry/internal/api"
)

func TestWithOpAMPOptIn(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "COREMETRY_OPAMP_ENABLED" {
				return v
			}
			return ""
		}
	}
	cases := []struct {
		mode, flag string
		want       bool
	}{
		{"all", "", false}, {"", "", false}, {"all", "false", false}, {"all", "garbage", false},
		{"all", "true", true}, {"all", " 1 ", true}, {"all", "TRUE", true},
		{"opamp", "", true}, {"opamp", "false", true}, // rol her zaman açar
		{"ingest", "true", false}, {"api", "true", false}, {"worker", "true", false}, {"sre", "true", false},
	}
	for _, c := range cases {
		m, err := parseRunModeValue(c.mode)
		if err != nil {
			t.Fatal(err)
		}
		got := withOpAMPOptIn(m, env(c.flag))
		if got.opamp != c.want {
			t.Errorf("mode=%q COREMETRY_OPAMP_ENABLED=%q → opamp=%v, beklenen %v", c.mode, c.flag, got.opamp, c.want)
		}
		if got.headless() != m.headless() {
			t.Errorf("mode=%q: opt-in headless'ı değiştirmemeli", c.mode)
		}
	}
}

// TestOpAMPStartsOnlyUnderModeOpamp — go/ast: startOpAMP main.go'da tam bir
// kez ve yalnız `if mode.opamp` gövdesinde çağrılır. withOpAMPOptIn ile
// birlikte: bayraksız all modunda opamp'a ait hiçbir şey (dinleyici, token /
// kira / süpürücü / yazıcı döngüleri — hepsi startOpAMP içinde) başlamaz.
func TestOpAMPStartsOnlyUnderModeOpamp(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	var stack []ast.Node
	ast.Inspect(f, func(node ast.Node) bool {
		if node == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, node)
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if id, ok := call.Fun.(*ast.Ident); !ok || id.Name != "startOpAMP" {
			return true
		}
		n++
		var cond ast.Expr
		for i := len(stack) - 2; i >= 0; i-- {
			if is, ok := stack[i].(*ast.IfStmt); ok {
				cond = is.Cond
				break
			}
		}
		cs, ok := cond.(*ast.SelectorExpr)
		if !ok || cs.Sel.Name != "opamp" {
			t.Errorf("%s: startOpAMP `if mode.opamp` içinde olmalı", fset.Position(call.Pos()))
		} else if id, ok := cs.X.(*ast.Ident); !ok || id.Name != "mode" {
			t.Errorf("%s: koşul mode.opamp olmalı", fset.Position(call.Pos()))
		}
		return true
	})
	if n != 1 {
		t.Fatalf("startOpAMP main.go'da tam bir kez çağrılmalı, %d", n)
	}
	// parseRunMode opt-in'i uygular.
	src, _ := os.ReadFile("main.go")
	if !regexp.MustCompile(`return withOpAMPOptIn\(m, os\.Getenv\)`).Match(src) {
		t.Fatal("parseRunMode withOpAMPOptIn uygulamalı")
	}
}

func TestOpAMPReadyz(t *testing.T) {
	get := func(h http.Handler) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		return w.Code
	}
	var nilRunner *opampRunner
	if get(sreHealthHandler("opamp", nilRunner.Ready)) != http.StatusServiceUnavailable {
		t.Fatal("dinleyici yok (nil runner) → 503")
	}
	r := &opampRunner{}
	h := sreHealthHandler("opamp", r.Ready)
	if get(h) != http.StatusServiceUnavailable {
		t.Fatal("bağlanmadan önce 503")
	}
	r.ready.Store(true)
	if get(h) != http.StatusOK {
		t.Fatal("bağlandıktan sonra 200")
	}
	r.ready.Store(false) // Shutdown başı
	if get(h) != http.StatusServiceUnavailable {
		t.Fatal("drain'de 503")
	}
	if get(sreHealthHandler("sre", nil)) != http.StatusOK {
		t.Fatal("sre pod'u ready koşulsuz 200")
	}
}

// TestOpAMPChartGraceMatchesShutdownBudgets — chart'ın "grace >= spread + N"
// koruması ve drainSpreadSeconds varsayılanı koddaki sabitlerle aynı kalır.
func TestOpAMPChartGraceMatchesShutdownBudgets(t *testing.T) {
	tpl, err := os.ReadFile("charts/coremetry/templates/_helpers.tpl")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`if lt \$grace \(add \$spread (\d+)\)`).FindSubmatch(tpl)
	if m == nil {
		t.Fatal("chart koruması bulunamadı (coremetry.opamp.validate)")
	}
	if n, _ := strconv.Atoi(string(m[1])); n != opampChartGraceMarginSec {
		t.Fatalf("chart payı %d sn, kod bütçesi %d sn (flush %s + http %s)", n, opampChartGraceMarginSec, opampShutdownFlushBudget, httpShutdownBudget)
	}
	vals, err := os.ReadFile("charts/coremetry/values.yaml")
	if err != nil {
		t.Fatal(err)
	}
	v := regexp.MustCompile(`(?m)^\s+drainSpreadSeconds: (\d+)`).FindSubmatch(vals)
	if v == nil {
		t.Fatal("values.yaml drainSpreadSeconds yok")
	}
	if n, _ := strconv.Atoi(string(v[1])); n != int(opampRoleDrainSpread.Seconds()) {
		t.Fatalf("values drainSpreadSeconds %d, kod %s", n, opampRoleDrainSpread)
	}
}

// Settings › Agents boş durumu: all modunda opt-in yokken "dinleyici kapalı"
// der, :4320'ye yönlendirmez; ayrık rolde bilinemez.
func TestOpAMPListenerState(t *testing.T) {
	cases := []struct{ mode, flag, want string }{
		{"all", "", api.OpAMPListenerOff},
		{"all", "true", api.OpAMPListenerOn},
		{"opamp", "", api.OpAMPListenerOn},
		{"api", "true", api.OpAMPListenerUnknown},
		{"ingest", "", api.OpAMPListenerUnknown},
	}
	for _, c := range cases {
		m, err := parseRunModeValue(c.mode)
		if err != nil {
			t.Fatal(err)
		}
		m = withOpAMPOptIn(m, func(k string) string {
			if k == "COREMETRY_OPAMP_ENABLED" {
				return c.flag
			}
			return ""
		})
		if got := opampListenerState(m); got != c.want {
			t.Errorf("mode=%q flag=%q → %q, want %q", c.mode, c.flag, got, c.want)
		}
	}
}

// Dinleme adresi host içeriyorsa afiş "localhost127.0.0.1:4320" yazmaz.
func TestBannerAddr(t *testing.T) {
	for in, want := range map[string]string{
		":4320": "localhost:4320", "0.0.0.0:4320": "localhost:4320", "[::]:4320": "localhost:4320",
		"127.0.0.1:14320": "127.0.0.1:14320", "[::1]:4320": "[::1]:4320", "apm.example.invalid:80": "apm.example.invalid:80", "": "",
	} {
		if got := bannerAddr(in); got != want {
			t.Errorf("%q → %q, beklenen %q", in, got, want)
		}
	}
}

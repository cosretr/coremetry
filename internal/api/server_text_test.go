package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/logql"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// serverTextSource — internal/ altındaki test dışı Go kaynağı; bölünmüş dize
// literalleri birleştirilir, kaçışlar açılır.
func serverTextSource(t *testing.T) string {
	t.Helper()
	join := regexp.MustCompile("\"\\s*\\+\\s*(?://[^\n]*\n\\s*)?\"")
	var b strings.Builder
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || filepath.Base(p) == "server_text.go" {
			return err
		}
		raw, rerr := os.ReadFile(p)
		b.WriteString(strings.ReplaceAll(join.ReplaceAllString(string(raw), ""), `\"`, `"`))
		return rerr
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// Cümle Go kaynağında değişip tablo unutulursa burası kırılır.
func TestServerTextDefsMatchSource(t *testing.T) {
	src := serverTextSource(t)
	// Parçaları çalışma anında birleşen cümleler; üreticileriyle TestServerTextMsg'de.
	dyn := map[string]bool{
		"err.metricSource": true, "red.missing": true, "red.missingTried": true,
		"oc.colManyMore": true, "tl.looseSpan": true, "tl.loose": true, "tl.foundSpan": true,
		"red.status5xx": true, "red.statusSpan": true, "red.statusGrpc": true, "red.statusAbsent": true, "red.statusFail": true,
	}
	seen := map[string]bool{}
	for _, d := range serverTextDefs {
		if seen[d.K] {
			t.Errorf("anahtar iki kez: %s", d.K)
		}
		seen[d.K] = true
		if dyn[d.K] {
			continue
		}
		for _, piece := range serverTextPH.Split(d.T, -1) {
			// "%s Aile: …" gibi birleşimlerde uçlardaki tırnak ve nokta ayrı literaldir.
			piece = strings.Trim(piece, " .,'()\"")
			if len(piece) >= 4 && !strings.Contains(src, piece) {
				t.Errorf("%s: kaynakta yok: %q", d.K, piece)
			}
		}
	}
}

func msgKeys(m *chstore.StdMsg) string {
	if m == nil {
		return "-"
	}
	if y, ok := m.A["yM"].(*chstore.StdMsg); ok { // join.*
		return msgKeys(m.A["xM"].(*chstore.StdMsg)) + "," + msgKeys(y)
	}
	return m.K
}

func TestServerTextMsg(t *testing.T) {
	red := serviceMetricREDResponse{Source: "vm", MetricExists: true, Metric: "http_server_request_duration_seconds", MatchedBy: "service_name",
		LatencyUnitKnown: true, LatencyUnit: "s", LatencyUnitFrom: "name", InfraExcluded: true, EnvAmbiguous: true,
		StatusState: statusLabelPresent, StatusKey: "http.response.status_code"}
	missing := serviceMetricREDResponse{Source: "vm", Tried: []string{"a", "b"}}
	status := func(st statusLabelState, family string) string {
		fam, _ := redFamilyByID(family)
		return statusLabelNoteFamily(st, "k", "timeout", "vm", "Failure rate", "", fam)
	}
	id := traceLinkIdentity{Source: linkIdentitySourceLog, RequestIDLoose: true, SpanID: "s1", DistinctRequestIDs: 2}
	for _, c := range []struct{ name, text, want string }{
		{"düz", "problem bulunamadı", "err.problemMissing"},
		{"tanınmayan", "başka bir cümle", "-"},
		{"İngilizce", "service name required", "-"},
		{"boş", "", "-"},
		{"red notu", serviceMetricREDNote(red), "red.source,red.metric,red.status5xx,red.latencyNamed,red.infra,red.envAmbiguous"},
		{"durum: span", status(statusLabelPresent, redFamilySpanMetrics), "red.statusSpan"},
		{"durum: grpc", status(statusLabelPresent, redFamilyGRPCStable), "red.statusGrpc"},
		{"durum: yok", status(statusLabelAbsent, ""), "red.statusAbsent"},
		{"durum: okunamadı", status(statusLabelUnknown, ""), "red.statusFail"},
		{"red metrik yok", serviceMetricREDNote(missing), "red.source,red.missingTried"},
		{"kafka notu", kafkaClientsNote("vm", true, true, "", msgClientsScopeCaveat), "red.source,kc.ok,kc.scopeCaveat,red.envAmbiguous"},
		{"kimlik notu", linkIdentityDroppedNote(linkIdentityNote(id, 9), 3), "tl.looseSpan,tl.distinct,tl.scanned,tl.dropped"},
		{"kimlik: gevşek", linkIdentityNote(traceLinkIdentity{Source: linkIdentitySourceLog, RequestIDLoose: true}, 1), "tl.loose"},
		{"kimlik: span", linkIdentityNote(traceLinkIdentity{Source: linkIdentitySourceLog, SpanID: "s"}, 1), "tl.foundSpan"},
		{"red metrik yok, denenen yok", serviceMetricREDNote(serviceMetricREDResponse{Source: "vm"}), "red.source,red.missing"},
		{"kimlik span'den", linkIdentityNote(traceLinkIdentity{Source: linkIdentitySourceSpan}, 1), "tl.notFound"},
		{"çekmece notu", appendDetailNote("karşılaştırma penceresi: deploy sonrası ilk 6 sa", "servis listesi kesildi (ilk 20)"), "ro.window6h,ro.servicesCut"},
		{"yarısı tanınmayan", "servis listesi kesildi (ilk 20); bilinmeyen parça", "-"},
	} {
		if got := msgKeys(serverTextMsg(c.text)); got != c.want {
			t.Errorf("%s: %s, beklenen %s (%q)", c.name, got, c.want, c.text)
		}
	}
	if m := serverTextMsg("en çok 300 kayıt"); m.A != nil {
		t.Errorf("argümansız cümlede a olmamalı: %v", m.A)
	}
	if m := serverTextMsg("VictoriaMetrics bu API'yi sunmuyor (/api/v1/labels) — sürüm ya da proxy yolu"); m == nil || m.A["api"] != "/api/v1/labels" {
		t.Errorf("argüman: %+v", m)
	}
}

// Türkçe `error` bayt bayt aynı; anahtar yalnız EK alan.
func TestErrorBodyKeepsText(t *testing.T) {
	_, vmOff := resolveMetricSourceParam("vm", false)
	_, bad := resolveMetricSourceParam("prom", true)
	guard := upstream(fmt.Errorf("%w: %s", vmetrics.ErrUnfilteredBuckets, "Yüzdelik (p50/p95/p99) sorgusu servis ya da etiket filtresi olmadan bu VictoriaMetrics kurulumunda tüm kova serilerini taratır — sorguya bir servis ya da etiket filtresi ekleyin. Devredeki koruma: “Filtresiz yüzdeliklere izin ver” KAPALI (Settings → Metrik okuma backend’i); korumayı oradan açarak bu sorguyu olduğu gibi çalıştırabilirsiniz."))
	for _, c := range []struct {
		err    error
		status int
		key    string
	}{
		{vmOff, 400, "err.vmNotConfigured"},
		{bad, 400, "err.metricSource"},
		{guard, 400, "err.unfilteredBuckets"},
		{fmt.Errorf("%w: bu olay için kayıt yok", errNotFound), 404, "err.eventMissing"},
		{errors.New("clickhouse: dial tcp"), 500, ""},
	} {
		w := httptest.NewRecorder()
		writeErr(w, c.err)
		var b struct {
			Error    string          `json:"error"`
			ErrorMsg *chstore.StdMsg `json:"errorMsg"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil {
			t.Fatal(err)
		}
		got := ""
		if b.ErrorMsg != nil {
			got = b.ErrorMsg.K
		}
		if w.Code != c.status || b.Error != c.err.Error() || got != c.key {
			t.Errorf("%v → %d %q %q", c.err, w.Code, b.Error, got)
		}
	}
	w := httptest.NewRecorder()
	writeJSONError(w, 400, "service name required")
	if got := w.Body.String(); got != "{\"error\":\"service name required\"}\n" {
		t.Errorf("anahtarsız gövde değişti: %q", got)
	}
}

func TestLogQueryErrorBodyMsg(t *testing.T) {
	w := httptest.NewRecorder()
	writeLogQueryErrorBody(w, logQueryErrorBody{Error: "sorgu sözdizimi (konum 3): boş parantez", Detail: "boş parantez"})
	var b logQueryErrorBody
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	if b.Error != "sorgu sözdizimi (konum 3): boş parantez" || msgKeys(b.ErrorMsg) != "lq.syntax" || msgKeys(b.DetailMsg) != "lq.emptyParen" {
		t.Errorf("%+v", b)
	}
}

func TestEnvScopeReasonMsg(t *testing.T) {
	raw, _ := json.Marshal(httpEnvScope{Label: "env", Reason: httpEnvUnresolvedReason("env", "prod")})
	if !strings.Contains(string(raw), `"reasonMsg":{"k":"env.noMatch"`) {
		t.Errorf("%s", raw)
	}
	raw, _ = json.Marshal(httpEnvScope{Label: "env"})
	if strings.Contains(string(raw), "reason") {
		t.Errorf("boş gerekçede alan olmamalı: %s", raw)
	}
}

// serverTextSample — dize ifadesinden örnek cümle: literal aynen, tanınmayan
// parça "x". Bilinen yardımcılar kendi cümlesiyle.
func serverTextSample(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.BasicLit:
		if s, err := strconv.Unquote(v.Value); err == nil {
			return s
		}
	case *ast.ParenExpr:
		return serverTextSample(v.X)
	case *ast.BinaryExpr:
		return serverTextSample(v.X) + serverTextSample(v.Y)
	case *ast.CallExpr:
		name := ""
		switch f := v.Fun.(type) {
		case *ast.Ident:
			name = f.Name
		case *ast.SelectorExpr:
			name = f.Sel.Name
		}
		switch name {
		case "tokDesc":
			return "terim 'x'"
		case "closeHint":
			return "Sonuna ) ekleyin."
		case "Sprintf":
			return regexp.MustCompile(`%[+#]?[.\d]*[a-z]`).ReplaceAllString(serverTextSample(v.Args[0]), "x")
		}
	}
	return "x"
}

// Üreticinin yazdığı HER cümle tabloda olmalı: yeni bir ayrıştırıcı ya da
// operasyon kartı metni tabloya eklenmezse burası kırılır (harf taramasına
// bağlı değil — "'TO' bekleniyordu" gibi ASCII cümleler de yakalanır).
func TestServerTextCoversProducers(t *testing.T) {
	var files []string
	for _, g := range []string{"../logql/*.go", "../devops/operation_card.go", "../devops/method_usages.go"} {
		m, err := filepath.Glob(g)
		if err != nil || len(m) == 0 {
			t.Fatalf("%s: %v %v", g, m, err)
		}
		files = append(files, m...)
	}
	n := 0
	check := func(pos token.Position, e ast.Expr, suffix string) {
		s := serverTextSample(e) + suffix
		if strings.Trim(s, "x ") == "" || strings.HasPrefix(s, "x: ") { // yalnız değişken: cümle başka yerde üretiliyor
			return
		}
		n++
		if serverTextMsg(s) == nil {
			t.Errorf("%s: tabloda yok: %q", pos, s)
		}
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(af, func(nd ast.Node) bool {
			switch v := nd.(type) {
			case *ast.KeyValueExpr:
				if k, ok := v.Key.(*ast.Ident); ok && (k.Name == "Msg" || k.Name == "Reason") {
					check(fset.Position(v.Pos()), v.Value, "")
				}
			case *ast.AssignStmt:
				for i, l := range v.Lhs {
					if sel, ok := l.(*ast.SelectorExpr); ok && sel.Sel.Name == "Reason" && i < len(v.Rhs) {
						check(fset.Position(v.Pos()), v.Rhs[i], "")
					}
				}
			case *ast.CallExpr:
				if id, ok := v.Fun.(*ast.Ident); ok && len(v.Args) > 0 {
					switch id.Name {
					case "addNote":
						check(fset.Position(v.Pos()), v.Args[0], "")
					case "errNote":
						check(fset.Position(v.Pos()), v.Args[0], ": http 500")
						check(fset.Position(v.Pos()), v.Args[0], ": kart istek tavanı doldu (≤4 arama, ≤8 dosya)")
					}
				}
			}
			return true
		})
	}
	if n < 40 {
		t.Fatalf("yalnız %d cümle bulundu — tarama üreticileri görmüyor", n)
	}
}

// Gerçek hatalı sorgular: iki yol da (ayrıştırıcı, dostça Lint) anahtar verir.
func TestLogqlErrorsHaveKeys(t *testing.T) {
	for _, q := range []string{"a:[1 5]", "a:[1 TO 5", "a:[TO 5]", "a:>", "a]", "(a", "(a b:[1 TO 2]", ")", "a OR", "AND", "a:(b:c)", "*", "\"x", "a:)", "x >=", "TO", "}", "NOT", "_exists_:(", ">", "()", "a AND OR b", "a:("} {
		errs := []string{}
		if _, err := logql.Parse(q); err != nil {
			errs = append(errs, err.Error())
		}
		if pe := logql.Check(q); pe != nil {
			errs = append(errs, pe.Error(), pe.Msg)
		}
		if len(errs) == 0 {
			t.Errorf("%q hata vermedi", q)
		}
		for _, e := range errs {
			if serverTextMsg(e) == nil {
				t.Errorf("%q: anahtarsız: %q", q, e)
			}
		}
	}
}

func TestOperationCardMsgs(t *testing.T) {
	dead := devops.ResolveRepo("payments-api", "", devops.ResolveConfig{})
	for _, c := range []struct{ text, want string }{
		{"depo adı sunucudan düzeltildi: Pay → pay · giriş metodu bulunamadı", "oc.repoFixed,oc.noEntry"},
		{"RPC araması başarısız: http 401 — check the PAT and its scopes (Code: Read); giriş metodu bulunamadı", "oc.stepErr,oc.noEntry"},
		{"rota araması başarısız: kod arama http 500: boom", "oc.stepErr"},
		{"OrderDto araması başarısız: kart istek tavanı doldu (≤4 arama, ≤8 dosya)", "oc.cap"},
		{"çalışan sürüm 1.4 okunamadı (ref sorgusu başarısız: http 500), main dalından okundu", "oc.revFail"},
		{"DevOps 15s içinde yanıt vermedi — kodsuz analiz", "oc.deadline"},
		{`depo "pay" bulunamadı (sunucudaki en yakın adlar: pay-api, pay-web)`, "dv.near"},
		{"proje adı çözülemedi: Ayarlar → Kod entegrasyonu'nda Project boş, " + dead.Project.Reason + " — Project'i doldurun, katalogdaki depo pinini proje bileşeniyle yazın (SHOP/depo ya da tam URL) ya da servis önekini Ayarlar → Kod entegrasyonu'na ekleyin, koleksiyonun depo listesinde 'pay' adlı depo yok", "oc.deadCol"},
		{"koleksiyonda 'pay' adlı depo birden çok projede var (A, B ve 2 proje daha); hangisi olduğu seçilmedi, katalog pinini proje bileşeniyle yazın", "oc.colManyMore"},
		{"rota araması başarısız: tanınmayan Türkçe açıklama", "-"},
	} {
		if got := msgKeys(serverTextMsg(c.text)); got != c.want {
			t.Errorf("%s, beklenen %s (%q)", got, c.want, c.text)
		}
	}
	if m := serverTextMsg("rota araması başarısız: kod arama http 500: boom"); m == nil || msgKeys(m.A["xM"].(*chstore.StdMsg)) != "dv.searchHttp" {
		t.Errorf("iç hata çevrilmedi: %+v", m)
	}
	raw, _ := json.Marshal(opCardUsagesDTO{MethodUsages: devops.MethodUsages{Method: "approve", Reason: "r"}, ReasonMsg: chstore.NewStdMsg("oc.noUsage")})
	for _, w := range []string{`"method":"approve"`, `"reason":"r"`, `"reasonMsg":{"k":"oc.noUsage"}`} {
		if !strings.Contains(string(raw), w) {
			t.Errorf("%s yok: %s", w, raw)
		}
	}
}

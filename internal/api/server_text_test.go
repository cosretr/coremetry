package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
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
		"tl.looseSpan": true, "tl.loose": true, "tl.foundSpan": true,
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
			piece = strings.Trim(piece, " .'()\"")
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
	if x, ok := m.A["xM"].(*chstore.StdMsg); ok {
		return msgKeys(x) + "," + msgKeys(m.A["yM"].(*chstore.StdMsg))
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

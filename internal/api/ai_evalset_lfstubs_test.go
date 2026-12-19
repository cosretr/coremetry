package api

// ai_evalset_lfstubs_test.go — v0.10.2507: döngü-önce kataloğunun her aracı
// değerlendirmede sahtelenebilir (açık kapanmaz); varsayılan sahteler gerçek
// aracın gövdesini (lfResult) ve planlayıcısını kullanır, deterministiktir,
// vaka sahtesi her zaman kazanır.

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// Kataloğun 12 aracının her biri ya setin bir vakasında sahtelenir ya da
// varsayılan sahtesi vardır. Yeni araç eklenip sahtesiz kalırsa kırılır.
func TestLoopFirstCatalogEveryToolHasEvalStub(t *testing.T) {
	order := mcptools.LoopFirstOrder()
	if len(order) != mcptools.LoopFirstMaxTools {
		t.Fatalf("katalog %d araç, %d bekleniyor", len(order), mcptools.LoopFirstMaxTools)
	}
	inSet := map[string]bool{}
	for _, c := range loopFirstSet(t) {
		for k := range c.Stubs {
			inSet[k] = true
		}
		for _, tr := range c.Turns {
			for k := range tr.Stubs {
				inSet[k] = true
			}
		}
	}
	var missing []string
	for _, n := range order {
		if !inSet[n] && evalLFDefaultStub(n) == nil {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("döngü-önce araç(lar)ının değerlendirme sahtesi yok (loopfirst.json vakasına ya da evalLFDefaultStubs'a ekle): %v", missing)
	}
	var names []string
	for n := range evalLFDefaultStubs {
		if !mcptools.IsLoopFirstTool(n) {
			t.Errorf("%s: döngü-önce aracı değil, varsayılan sahte gereksiz", n)
		}
		names = append(names, n)
	}
	sort.Strings(names)
	want := []string{mcptools.LFCompareWindowsName, mcptools.LFDependenciesName, mcptools.LFMetricChartName, mcptools.LFTeamOverviewName, mcptools.LFTopErrorsName,
		mcptools.LFServiceHealthName, mcptools.LFProblemsName}
	sort.Strings(want)
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("varsayılan sahteli araçlar %v, %v bekleniyor", names, want)
	}
}

// Setin bir vakası bu beş aracın her birine yol açan bir beklenti taşır
// (adıyla ya da eşleme tablosundaki karşılığıyla).
func TestLoopFirstSetExercisesDefaultStubbedTools(t *testing.T) {
	hit := map[string]bool{}
	for _, c := range loopFirstSet(t) {
		for _, tr := range c.Turns {
			for _, n := range tr.Expect.AnyOfCalls {
				if mcptools.IsLoopFirstTool(n) {
					hit[n] = true
				}
				if r, ok := evalLFRow(n); ok {
					for _, a := range r.Alts {
						hit[a.Tool] = true
					}
				}
			}
		}
	}
	for n := range evalLFDefaultStubs {
		if !hit[n] {
			t.Errorf("%s: setin hiçbir turu bu araca yol açmıyor", n)
		}
	}
}

func lfStubCall(t *testing.T, turn *evalConvTurn, name, args string) (any, error) {
	t.Helper()
	return evalConvStubHandler(turn, name)(context.Background(), json.RawMessage(args))
}

func lfStubResult(t *testing.T, turn *evalConvTurn, name, args string) lfResult {
	t.Helper()
	v, err := lfStubCall(t, turn, name, args)
	if err != nil {
		t.Fatalf("%s %s: %v", name, args, err)
	}
	res, ok := v.(lfResult)
	if !ok {
		t.Fatalf("%s %s: gövde %T, lfResult bekleniyor", name, args, v)
	}
	return res
}

func TestEvalLFDefaultStubsShape(t *testing.T) {
	cases := []struct {
		name, args, view, svc string
		window                int64
	}{
		{mcptools.LFTeamOverviewName, `{}`, "services", "", 3600},
		{mcptools.LFTeamOverviewName, `{"view":"exceptions","range_s":21600}`, "exceptions", "", 21600},
		{mcptools.LFTeamOverviewName, `{"view":"problems"}`, "problems", "", 3600},
		{mcptools.LFTeamOverviewName, `{"view":"top_errors"}`, "top_errors", "", 3600},
		{mcptools.LFTopErrorsName, `{}`, "services", "", 3600},
		{mcptools.LFTopErrorsName, `{"service":"payments"}`, "operations", "payments", 3600},
		{mcptools.LFTopErrorsName, `{"service":"checkout","breakdown":"exceptions"}`, "exceptions", "checkout", 3600},
		{mcptools.LFMetricChartName, `{"service":"checkout","metric":"cpu"}`, "cpu", "checkout", 3600},
		{mcptools.LFMetricChartName, `{"service":"payments","metric":"http_p95","group_by":"pod"}`, "http_p95", "payments", 3600},
		{mcptools.LFMetricChartName, `{"promql":"sum(rate(x[5m]))"}`, "promql", "", 3600},
		{mcptools.LFCompareWindowsName, `{"service":"payments","baseline":"yesterday"}`, "yesterday", "payments", 3600},
		{mcptools.LFCompareWindowsName, `{"service":"orders"}`, "previous", "orders", 3600},
		{mcptools.LFCompareWindowsName, `{"service":"orders","baseline":"deploy"}`, "deploy", "orders", 3600},
		{mcptools.LFDependenciesName, `{"service":"checkout"}`, "topology", "checkout", 3600},
		{mcptools.LFDependenciesName, `{"service":"payments","view":"outbound","target":"psp.example.net"}`, "outbound", "payments", 3600},
		{mcptools.LFDependenciesName, `{"service":"checkout","view":"fanout","target":"payments","then":"payments-db"}`, "fanout", "checkout", 3600},
		{mcptools.LFDependenciesName, `{"service":"checkout","view":"call_period","target":"inventory"}`, "call_period", "checkout", 3600},
		{mcptools.LFDependenciesName, `{"service":"checkout","view":"trace_topology"}`, "trace_topology", "checkout", 3600},
	}
	for _, tc := range cases {
		turn := &evalConvTurn{}
		res := lfStubResult(t, turn, tc.name, tc.args)
		if res.Tool != tc.name || res.View != tc.view || res.Service != tc.svc || res.WindowS != tc.window {
			t.Errorf("%s %s: tool %q view %q service %q window %d", tc.name, tc.args, res.Tool, res.View, res.Service, res.WindowS)
		}
		if res.Evidence == "" || res.Returned != nil || res.Note != "" || !strings.Contains(res.Sources, "değerlendirme sahtesi") {
			t.Errorf("%s %s: boş ya da notlu sonuç %+v", tc.name, tc.args, res)
		}
		if (tc.svc != "") != (res.Telemetry == lfTelemetryPresent) {
			t.Errorf("%s %s: telemetry %q", tc.name, tc.args, res.Telemetry)
		}
		if tc.name == mcptools.LFTeamOverviewName && res.Team != "takim-a" {
			t.Errorf("%s: takım %q", tc.args, res.Team)
		}
		again := lfStubResult(t, &evalConvTurn{}, tc.name, tc.args)
		a, _ := json.Marshal(res)
		b, _ := json.Marshal(again)
		if string(a) != string(b) {
			t.Errorf("%s %s: deterministik değil", tc.name, tc.args)
		}
		calls := turn.snapshot()
		if len(calls) != 1 || calls[0].Name != tc.name || !calls[0].Stub || calls[0].Origin != "loop" {
			t.Errorf("%s: okuma kaydı %+v", tc.name, calls)
		}
	}
}

func TestEvalLFDefaultStubsCaseFirstAndReuse(t *testing.T) {
	deploy := `"orders: 14:40'ta sürüm 2.8.1 deploy edildi."`
	turn := &evalConvTurn{Stubs: map[string]json.RawMessage{
		"deploy_impact":        json.RawMessage(deploy),
		"get_topology":         json.RawMessage(`{"service":"checkout","downstream":["payments"],"upstream":[]}`),
		"top_error_operations": json.RawMessage(`"checkout en çok hata veren uç: POST /cart/submit."`),
		"problems":             json.RawMessage(`"orders: 1 açık problem."`),
		"list_my_services":     json.RawMessage(`{"team":"takim-b","services":["orders"]}`),
	}}
	if r := lfStubResult(t, turn, mcptools.LFCompareWindowsName, `{"service":"orders","baseline":"deploy"}`); r.Evidence != "orders: 14:40'ta sürüm 2.8.1 deploy edildi." {
		t.Errorf("deploy sahtesi devralınmadı: %q", r.Evidence)
	}
	if r := lfStubResult(t, turn, mcptools.LFCompareWindowsName, `{"service":"orders","baseline":"yesterday"}`); strings.Contains(r.Evidence, "deploy") {
		t.Errorf("dün kıyası deploy metnini aldı: %q", r.Evidence)
	}
	if r := lfStubResult(t, turn, mcptools.LFDependenciesName, `{"service":"checkout"}`); !strings.Contains(r.Evidence, `"downstream":["payments"]`) {
		t.Errorf("topoloji sahtesi devralınmadı: %q", r.Evidence)
	}
	if r := lfStubResult(t, turn, mcptools.LFTopErrorsName, `{"service":"checkout"}`); !strings.Contains(r.Evidence, "POST /cart/submit.") {
		t.Errorf("operasyon sahtesi devralınmadı: %q", r.Evidence)
	}
	if r := lfStubResult(t, turn, mcptools.LFTeamOverviewName, `{"view":"problems"}`); r.Team != "takim-b" || r.Evidence != "orders: 1 açık problem." {
		t.Errorf("takım / problem sahtesi devralınmadı: %+v", r)
	}
	// Vakanın aynı adlı sahtesi varsayılanı ezer.
	own := &evalConvTurn{Stubs: map[string]json.RawMessage{mcptools.LFMetricChartName: json.RawMessage(`{"tool":"metric_chart","evidence":"vaka"}`)}}
	v, err := lfStubCall(t, own, mcptools.LFMetricChartName, `{"service":"checkout","metric":"cpu"}`)
	if err != nil || string(v.(json.RawMessage)) != `{"tool":"metric_chart","evidence":"vaka"}` {
		t.Errorf("vaka sahtesi kazanmadı: %v %v", v, err)
	}
	// Varsayılanı olmayan ad bugünkü gibi "kayıt yok".
	v, err = lfStubCall(t, &evalConvTurn{}, "find_traces", `{}`)
	if err != nil || string(v.(json.RawMessage)) != evalConvNoStub {
		t.Errorf("sahtesiz araç: %v %v", v, err)
	}
}

// v0.10.2525 — vakanın guided paket METNİ (service_health / problems niyet
// adıyla) döngü aracında çıplak dizgi değil, gerçek gövde (lfResult) olur;
// metin kanıttır. Setin her döngü-önce sahtesi aynı kuralla gövde döner.
func TestEvalLFTextStubBecomesRealBody(t *testing.T) {
	turn := &evalConvTurn{Stubs: map[string]json.RawMessage{
		"service_health": json.RawMessage(`{"$byService":{"payments":"payments (son 1 saat): hata oranı %2,6.","*":"Servis için özet yok."}}`),
		"problems":       json.RawMessage(`"payments: 1 açık problem."`),
		"root_cause":     json.RawMessage(`"payments: kök neden adayı bağlantı havuzu."`),
	}}
	if r := lfStubResult(t, turn, mcptools.LFServiceHealthName, `{"service":"payments"}`); r.Tool != mcptools.LFServiceHealthName || r.View != "general" || r.Service != "payments" || r.Evidence != "payments (son 1 saat): hata oranı %2,6." {
		t.Errorf("service_health: %+v", r)
	}
	if r := lfStubResult(t, turn, mcptools.LFProblemsName, `{}`); r.View != "open" || r.Evidence != "payments: 1 açık problem." {
		t.Errorf("problems: %+v", r)
	}
	if r := lfStubResult(t, turn, mcptools.LFProblemsName, `{"service":"payments","view":"root_cause"}`); r.Evidence != "payments: kök neden adayı bağlantı havuzu." {
		t.Errorf("problems root_cause: %+v", r)
	}
	for _, c := range loopFirstSet(t) {
		all := []map[string]json.RawMessage{c.Stubs}
		for _, tr := range c.Turns {
			all = append(all, tr.Stubs)
		}
		for _, stubs := range all {
			for name := range stubs {
				if !mcptools.IsLoopFirstTool(name) || evalLFDefaultStub(name) == nil {
					continue
				}
				v, err := lfStubCall(t, &evalConvTurn{Stubs: stubs}, name, `{"service":"payments","metric":"cpu"}`)
				if raw, isRaw := v.(json.RawMessage); err == nil && isRaw && evalStubIsText(raw) {
					t.Errorf("%s / %s: döngü aracı çıplak metin döndü", c.ID, name)
				}
			}
		}
	}
}

func TestEvalLFDefaultStubsMirrorRealTool(t *testing.T) {
	// Katalog dışı servis: gerçek aracın telemetri yok gövdesi.
	r := lfStubResult(t, &evalConvTurn{}, mcptools.LFCompareWindowsName, `{"service":"shipping"}`)
	if r.Telemetry != lfTelemetryNone || r.Returned == nil || *r.Returned != 0 || r.Note != lfTelemetryNoneNote || r.Evidence != "" {
		t.Errorf("bilinmeyen servis: %+v", r)
	}
	// Başka takım: fikstürde yok → boş kanıt notu.
	r = lfStubResult(t, &evalConvTurn{}, mcptools.LFTeamOverviewName, `{"team":"takim-z"}`)
	if r.Team != "takim-z" || r.Evidence != "" || r.Note != lfEmptyEvidenceNote || r.Returned == nil {
		t.Errorf("bilinmeyen takım: %+v", r)
	}
	// Geçersiz argüman: gerçek planlayıcının adlandırılmış hatası.
	for name, args := range map[string]string{
		mcptools.LFCompareWindowsName: `{}`,
		mcptools.LFDependenciesName:   `{"service":"checkout","view":"outbound"}`,
		mcptools.LFMetricChartName:    `{"service":"checkout"}`,
		mcptools.LFTopErrorsName:      `{"breakdown":"operations"}`,
		mcptools.LFTeamOverviewName:   `{"team":"takim-z","view":"problems"}`,
	} {
		_, err := lfStubCall(t, &evalConvTurn{}, name, args)
		var te mcp.ToolErrorer
		if !errors.As(err, &te) || te.ToolError().Error != mcp.ToolErrBadArgs {
			t.Errorf("%s %s: adlandırılmış argüman hatası yok: %v", name, args, err)
		}
	}
}

// QA 2026-12-19 — varsayılan sahtenin kanıt metni sayı denetiminin kanıtına
// girer: Qwen deneyinde compare_windows / list_deploys / metric_chart turlarının
// çoğu, model sahtedeki sayıyı doğru aktardığı hâlde "sahte sonuçlarda olmayan
// sayı" diye düşüyordu.
func TestEvalLFDefaultStubEvidenceIsGrounding(t *testing.T) {
	turn := &evalConvTurn{Stubs: map[string]json.RawMessage{}}
	res := lfStubResult(t, turn, mcptools.LFCompareWindowsName, `{"service":"payments","baseline":"previous","range_s":3600}`)
	if res.Evidence == "" {
		t.Fatal("compare_windows varsayılan sahtesi boş kanıt döndü")
	}
	ev := strings.Join(turn.defaultEvidence(), "\n")
	if !strings.Contains(ev, res.Evidence) {
		t.Fatalf("kanıt kaydedilmedi: %q", ev)
	}
	if extra := ungroundedNumbers("payments p99 1430 ms, önce 980 ms; hata %2,6 (önce %0,9).", ev); len(extra) > 0 {
		t.Fatalf("sahtedeki sayılar kanıt sayılmadı: %v", extra)
	}
	// Vakanın kendi sahtesi kazanınca varsayılan kanıt eklenmez.
	own := &evalConvTurn{Stubs: map[string]json.RawMessage{mcptools.LFCompareWindowsName: json.RawMessage(`{"ok":true}`)}}
	lfStubCall(t, own, mcptools.LFCompareWindowsName, `{"service":"payments"}`)
	if n := len(own.defaultEvidence()); n != 0 {
		t.Fatalf("vaka sahtesi varken varsayılan kanıt kaydedildi (%d)", n)
	}
}

package logstore

import (
	"encoding/json"
	"strings"
	"testing"
)

// v0.10.2665 — prod biçimleri (operatör ölçümü 2026-12-20) ayarsız çalışır;
// ayarlar yalnız ek. Testler SAF.

func TestSeverityNumScalesTable(t *testing.T) {
	cases := []struct {
		scale string
		n     int
		want  string
	}{
		{SeverityScaleOTel, 17, "ERROR"}, {SeverityScaleOTel, 24, "ERROR"}, {SeverityScaleOTel, 13, "WARN"},
		{SeverityScaleOTel, 9, "INFO"}, {SeverityScaleOTel, 5, "DEBUG"}, {SeverityScaleOTel, 1, "TRACE"},
		{SeverityScaleOTel, 0, ""}, {SeverityScaleOTel, 25, ""},
		{SeverityScaleLogback, 40000, "ERROR"}, {SeverityScaleLogback, 50000, "ERROR"},
		{SeverityScaleLogback, 30000, "WARN"}, {SeverityScaleLogback, 39999, "WARN"},
		{SeverityScaleLogback, 20000, "INFO"}, {SeverityScaleLogback, 10000, "DEBUG"},
		{SeverityScaleLogback, 5000, "TRACE"}, {SeverityScaleLogback, 9999, "TRACE"},
		{SeverityScaleSyslog, 0, "ERROR"}, {SeverityScaleSyslog, 3, "ERROR"}, {SeverityScaleSyslog, 4, "WARN"},
		{SeverityScaleSyslog, 5, "INFO"}, {SeverityScaleSyslog, 6, "INFO"}, {SeverityScaleSyslog, 7, "DEBUG"},
		{SeverityScaleSyslog, 8, ""},
	}
	for _, c := range cases {
		if got := severityBandOfNumber(c.scale, c.n); got != c.want {
			t.Errorf("%s %d → %q, want %q", c.scale, c.n, got, c.want)
		}
	}
	// Her ölçek her bant adını yalnız severityBands'tan kullanır.
	names := map[string]bool{}
	for _, b := range severityBands {
		names[b.Name] = true
	}
	for sc, m := range severityNumScales {
		for band := range m {
			if !names[band] {
				t.Errorf("%s ölçeğinde bilinmeyen bant %q", sc, band)
			}
		}
	}
	if _, ok := severityNumScales[SeverityScaleSyslog]["TRACE"]; ok {
		t.Error("syslog'da TRACE yok")
	}
	// Açık uçlar JSON'da sınır taşımaz.
	b, _ := json.Marshal(severityNumRangeClause("level_value", severityNumScales[SeverityScaleLogback]["ERROR"]))
	if string(b) != `{"range":{"level_value":{"gte":40000}}}` {
		t.Errorf("logback ERROR = %s", b)
	}
	b, _ = json.Marshal(severityNumRangeClause("level_value", severityNumScales[SeverityScaleLogback]["TRACE"]))
	if string(b) != `{"range":{"level_value":{"lte":9999}}}` {
		t.Errorf("logback TRACE = %s", b)
	}
}

func TestNormalizeSeverityScale(t *testing.T) {
	for in, want := range map[string]string{"": "", " ": "", "otel": "otel", "Logback": "logback", " SYSLOG ": "syslog"} {
		got, err := NormalizeSeverityScale(in)
		if err != nil || got != want {
			t.Errorf("%q → %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := NormalizeSeverityScale("log4j"); err == nil {
		t.Error("bilinmeyen ölçek reddedilmeli")
	}
	if severityScaleOf("") != SeverityScaleOTel || severityScaleOf("bogus") != SeverityScaleOTel {
		t.Error("boş / geçersiz → otel")
	}
}

func TestSeverityCandidates_DefaultsAndSettings(t *testing.T) {
	sp := severitySpecFor(ESFieldMap{SeverityTx: "log.level"})
	want := []string{"log.level", "log.level.keyword", "level", "level.keyword", "severity_text", "severity_text.keyword",
		"severity", "severity.keyword", "Level", "Level.keyword", "LogLevel", "LogLevel.keyword"}
	if strings.Join(sp.TextFields, ",") != strings.Join(want, ",") {
		t.Errorf("varsayılan adaylar = %v", sp.TextFields)
	}
	// Ayar ekleri sona; yinelenen yerleşik tekilleşir; .keyword soneki atılır.
	sp = severitySpecFor(ESFieldMap{SeverityTx: "log.level", SeverityFields: "app.sev, Level, x.lvl.keyword"})
	got := strings.Join(sp.TextFields, ",")
	if !strings.HasSuffix(got, "LogLevel,LogLevel.keyword,app.sev,app.sev.keyword,x.lvl,x.lvl.keyword") {
		t.Errorf("ek adaylar = %v", sp.TextFields)
	}
	if strings.Count(got, "Level.keyword,") != 2 { // Level + LogLevel, Level bir kez
		t.Errorf("Level tekil olmalı: %v", sp.TextFields)
	}
	// Sayısal: yerleşik level_value logback; yapılandırılmış alan kendi ölçeğiyle önce.
	if p := severitySpecFor(ESFieldMap{}).Nums; len(p) != 1 || p[0] != (severityNumProbe{"level_value", SeverityScaleLogback}) {
		t.Errorf("yerleşik sayısal yoklama = %v", p)
	}
	p := severitySpecFor(ESFieldMap{SeverityNo: "severity_number"}).Nums
	if len(p) != 2 || p[0] != (severityNumProbe{"severity_number", SeverityScaleOTel}) || p[1].Field != "level_value" {
		t.Errorf("otel + yerleşik = %v", p)
	}
	p = severitySpecFor(ESFieldMap{SeverityNo: "level_value", SeverityNumScale: "syslog"}).Nums
	if len(p) != 1 || p[0].Scale != SeverityScaleSyslog {
		t.Errorf("aynı alan yapılandırılınca operatörün ölçeği kazanır: %v", p)
	}
	// İşaretler: yerleşik throwable; ek; "-" yerleşiği kapatır.
	if m := severitySpecFor(ESFieldMap{}).Markers; strings.Join(m, ",") != "throwable" {
		t.Errorf("yerleşik işaret = %v", m)
	}
	if m := severitySpecFor(ESFieldMap{ErrorMarkerFields: "exception.stacktrace"}).Markers; strings.Join(m, ",") != "throwable,exception.stacktrace" {
		t.Errorf("ek işaret = %v", m)
	}
	if m := severitySpecFor(ESFieldMap{ErrorMarkerFields: "-"}).Markers; len(m) != 0 {
		t.Errorf("\"-\" yerleşiği kapatmalı: %v", m)
	}
	if m := severitySpecFor(ESFieldMap{ErrorMarkerFields: "-, err.stack"}).Markers; strings.Join(m, ",") != "err.stack" {
		t.Errorf("\"-\" + ek = %v", m)
	}
}

func TestSeverityFieldSettingsValidation(t *testing.T) {
	if f, err := ParseSeverityFields(" Level , LogLevel,Level "); err != nil || strings.Join(f, ",") != "Level,LogLevel" {
		t.Errorf("geçerli liste: %v %v", f, err)
	}
	for _, bad := range []string{"le vel", "lvl*", "a:b", "a,b,c,d,e,f,g,h,i"} {
		if _, err := ParseSeverityFields(bad); err == nil {
			t.Errorf("%q reddedilmeli", bad)
		}
	}
	if c, err := CanonicalErrorMarkerFields(" throwable.keyword, - ,x "); err != nil || c != "-,throwable,x" {
		t.Errorf("kanonik işaret = %q %v", c, err)
	}
	if _, err := CanonicalErrorMarkerFields("a b"); err == nil {
		t.Error("boşluklu işaret reddedilmeli")
	}
	if _, err := CanonicalErrorMarkerFields("a,b,c,d,e"); err == nil {
		t.Error("tavan üstü işaret reddedilmeli")
	}
	// ParseTeamFields aynı doğrulamayı paylaşır; mesaj biçimi korunur.
	if _, err := ParseTeamFields("a,b,c,d"); err == nil || err.Error() != "at most 3 team fields (comma-separated), got 4" {
		t.Errorf("takım tavanı mesajı: %v", err)
	}
}

func TestErrorMarkerClauseGolden(t *testing.T) {
	b, _ := json.Marshal(errorMarkerClause("throwable"))
	want := `{"bool":{"filter":[{"exists":{"field":"throwable"}}],"must_not":[{"term":{"throwable.keyword":""}},{"term":{"throwable":""}}]}}`
	if string(b) != want {
		t.Errorf("işaret yan tümcesi:\n got %s\nwant %s", b, want)
	}
}

// Operatör kararı: AYARSIZ ERROR bandı Level / LogLevel önekleri, level_value
// ≥ 40000 aralığı ve throwable işaretini taşır; işaret yalnız ERROR'da.
func TestSeverityBandClause_EmptySettingsCarryProdShapes(t *testing.T) {
	c := ESConfig{}
	c.defaults()
	sp := severitySpecFor(c.Fields)
	errJSON, _ := json.Marshal(severityBandClause(errorBand(), sp))
	s := string(errJSON)
	for _, want := range []string{
		`{"prefix":{"Level":{"case_insensitive":true,"value":"err"}}}`,
		`{"prefix":{"LogLevel.keyword":{"case_insensitive":true,"value":"fatal"}}}`,
		`{"range":{"level_value":{"gte":40000}}}`,
		`{"exists":{"field":"throwable"}}`,
		`{"match_phrase_prefix":{"message":{"max_expansions":10,"query":"level err"}}}`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("ERROR bandında %s yok:\n%s", want, s)
		}
	}
	for _, b := range severityBands[1:] {
		bs, _ := json.Marshal(severityBandClause(b, sp))
		if strings.Contains(string(bs), "throwable") {
			t.Errorf("%s bandında işaret olmamalı", b.Name)
		}
	}
	warn, _ := json.Marshal(severityBandClause(severityBands[1], sp))
	if !strings.Contains(string(warn), `{"range":{"level_value":{"gte":30000,"lte":39999}}}`) {
		t.Errorf("WARN logback aralığı yok: %s", warn)
	}
}

// Prod benzeri ayarlarla ERROR bandının tam gövdesi (rapor ve gözden geçirme
// için sabit): severityFields=Level,LogLevel; level_value logback; throwable.
func TestSeverityBandClause_ProdLikeGolden(t *testing.T) {
	sp := severitySpecFor(ESFieldMap{
		SeverityTx: "log.level", Body: "message",
		SeverityFields: "Level,LogLevel", SeverityNo: "level_value", SeverityNumScale: "logback",
		ErrorMarkerFields: "throwable",
	})
	b, _ := json.Marshal(severityBandClause(errorBand(), sp))
	var fields []string
	for _, f := range []string{"log.level", "level", "severity_text", "severity", "Level", "LogLevel"} {
		fields = append(fields, f, f+".keyword")
	}
	var parts []string
	for _, f := range fields {
		for _, p := range []string{"fatal", "err"} {
			parts = append(parts, `{"prefix":{"`+f+`":{"case_insensitive":true,"value":"`+p+`"}}}`)
		}
	}
	parts = append(parts,
		`{"match_phrase_prefix":{"message":{"max_expansions":10,"query":"level fatal"}}}`,
		`{"match_phrase_prefix":{"message":{"max_expansions":10,"query":"level err"}}}`,
		`{"range":{"level_value":{"gte":40000}}}`,
		`{"bool":{"filter":[{"exists":{"field":"throwable"}}],"must_not":[{"term":{"throwable.keyword":""}},{"term":{"throwable":""}}]}}`,
	)
	want := `{"bool":{"minimum_should_match":1,"should":[` + strings.Join(parts, ",") + `]}}`
	if string(b) != want {
		t.Errorf("prod benzeri ERROR bandı:\n got %s\nwant %s", b, want)
	}
	t.Logf("ERROR band (prod-like): %s", b)
}

func TestSeverityCoverageBodyAndShare(t *testing.T) {
	sp := severitySpecFor(ESFieldMap{Body: "message"})
	body := buildSeverityCoverageBody(map[string]any{"match_all": map[string]any{}}, sp)
	if body["size"] != 0 || body["track_total_hits"] != false || body["timeout"] != severityCoverageTimeout ||
		body["terminate_after"] != severityCoverageTerminateAfter {
		t.Errorf("maliyet bekçileri: %v", body)
	}
	bs, _ := json.Marshal(body)
	for _, banned := range []string{"query_string", "wildcard", "regexp", "script"} {
		if strings.Contains(string(bs), banned) {
			t.Errorf("kapsam gövdesinde %s olmamalı", banned)
		}
	}
	if !strings.Contains(string(bs), `"unknown":{"filter":{"bool":{"must_not":[`) {
		t.Errorf("unknown agg bantların değili olmalı: %s", bs)
	}

	series := []LogSeries{
		{Name: "INFO", Points: []LogPoint{{T: 1, V: 30}, {T: 2, V: 10}}},
		{Name: "OTHER", Points: []LogPoint{{T: 1, V: 40}, {T: 2, V: 20}}},
	}
	if sh, tot := UnknownSeverityShare(series); tot != 100 || sh != 0.6 {
		t.Errorf("pay = %v / %d", sh, tot)
	}
	series[1].UnknownSeverityShare = 0.55 // ES damgası (gerçek toplama göre) kazanır
	if sh, _ := UnknownSeverityShare(series); sh != 0.55 {
		t.Errorf("damga kazanmalı: %v", sh)
	}
	if sh, tot := UnknownSeverityShare(nil); sh != 0 || tot != 0 {
		t.Error("boş seri")
	}
	if c := NewSeverityCoverage(0, 0); c.Share != 0 {
		t.Error("toplam 0 → pay 0")
	}
}

func TestUnknownSeverityNoteTR_Threshold(t *testing.T) {
	if UnknownSeverityNoteTR(0.49) != "" {
		t.Error("eşik altı not yok")
	}
	n := UnknownSeverityNoteTR(0.5)
	for _, want := range []string{"%50'inde seviye bilgisi yok", "hata logu sayılamıyor", "JSON açma", `"Hata yok" DEME`} {
		if !strings.Contains(n, want) {
			t.Errorf("not %q taşımıyor: %s", want, n)
		}
	}
	if !strings.Contains(UnknownSeverityNoteTR(0.874), "%87'") {
		t.Error("yuvarlama")
	}
}

func TestSeverityTextFallback(t *testing.T) {
	sp := severitySpecFor(ESFieldMap{})
	for _, c := range []struct {
		src  map[string]any
		want string
	}{
		{map[string]any{"level_value": float64(40000)}, "ERROR"},
		{map[string]any{"level_value": "20000"}, "INFO"},
		{map[string]any{"throwable": "java.lang.IllegalStateException: x"}, "ERROR"},
		{map[string]any{"throwable": ""}, ""},
		{map[string]any{"message": "{\"a\":1}"}, ""},
	} {
		if got := severityTextFallback(c.src, sp); got != c.want {
			t.Errorf("%v → %q, want %q", c.src, got, c.want)
		}
	}
}

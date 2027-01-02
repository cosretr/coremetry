package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/tempo"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

// vTrace — bff (kök) → api → ledger → db: kaynak en derindeki db çağrısı.
func vTrace(rootHTTP, apiHTTP uint16, dbMsg string, attrs map[string]string) []chstore.SpanRow {
	root := czSpan("r", "", "web-bff", "POST /pay", "server", 0, 500, nil)
	root.HTTPStatus = rootHTTP
	if rootHTTP == 0 || rootHTTP >= 400 {
		root = czFail(root, rootHTTP, "payment failed")
	}
	api := czFail(czSpan("a", "r", "pay-api", "POST /charge", "server", 10, 480, nil), apiHTTP, "rejected")
	db := czFail(czSpan("d", "a", "ledger", "BEGIN PKG.POST", "client", 20, 100, attrs), 0, dbMsg)
	return []chstore.SpanRow{root, api, db}
}

func vErr(sp chstore.SpanRow) chstore.SpanRow { return czFail(sp, sp.HTTPStatus, sp.StatusMessage) }

func TestTraceServerVerdictLabel(t *testing.T) {
	ora := "ORA-20012: PKG raised INSUFFICIENT_FUNDS"
	grpc := func(c string) map[string]string { return map[string]string{"rpc.grpc.status_code": c} }
	warn := func(body string) []*logstore.LogRecord {
		return []*logstore.LogRecord{{Severity: 17, SeverityText: "ERROR", Body: body}}
	}
	leaf := func(http uint16, msg string) []chstore.SpanRow {
		s := vTrace(http, http, msg, nil)
		s[2].HTTPStatus = http
		return s
	}
	// pay-api'nin CLIENT span'i, ledger'ın SERVER span'inin kardeşi (ikisinin de ebeveyni pay-api).
	mirrored := vTrace(422, 422, ora, nil) // zaman sırasıyla, okumadaki gibi
	mirrored[2].ParentSpanID = "l"
	mirrored = slices.Insert(mirrored, 2, vErr(czSpan("m", "a", "pay-api", "ledger/Debit", "client", 15, 110, nil)),
		vErr(czSpan("l", "a", "ledger", "Ledger.Debit", "server", 16, 108, nil)))
	other := vErr(czSpan("o", "a", "pay-api", "POST fraud", "client", 300, 20, nil))
	for _, c := range []struct {
		name  string
		src   traceVerdictSrc
		label string
	}{
		{"ORA-20xxx, uçta 422", traceVerdictSrc{Spans: vTrace(422, 422, ora, nil)}, "Business hata"},
		{"ORA-20xxx, HTTP kodu yok", traceVerdictSrc{Spans: vTrace(0, 0, ora+"\nORA-06512: at line 4", nil)}, "Business hata"},
		{"çağrının öteki ucu ayrı hata sayılmaz", traceVerdictSrc{Spans: mirrored}, "Business hata"},
		{"ayrı, nedeni bilinmeyen ikinci hata", traceVerdictSrc{Spans: append(vTrace(422, 422, ora, nil), other)}, ""},
		{"ORA-20xxx ama uçta 500", traceVerdictSrc{Spans: vTrace(500, 500, ora, nil)}, ""},
		{"ORA-20001 içine sarılmış sistem hatası", traceVerdictSrc{Spans: vTrace(422, 422, "ORA-20001: ORA-12170: TNS", nil)}, ""},
		{"ORA-20000 DBMS hatası", traceVerdictSrc{Spans: vTrace(422, 422, "ORA-20000: ORU-10027: buffer overflow", nil)}, ""},
		{"ORA-00060", traceVerdictSrc{Spans: vTrace(422, 422, "ORA-00060: deadlock detected", nil)}, ""},
		{"ORA-200123 o aralık değil", traceVerdictSrc{Spans: vTrace(422, 422, "ORA-200123: x", nil)}, ""},
		{"gRPC FAILED_PRECONDITION", traceVerdictSrc{Spans: vTrace(0, 0, "account closed", grpc("9"))}, "Business hata"},
		{"gRPC ABORTED, yazıyla", traceVerdictSrc{Spans: vTrace(0, 0, "limit check rejected", grpc("ABORTED"))}, "Business hata"},
		{"gRPC ABORTED, eşzamanlılık", traceVerdictSrc{Spans: vTrace(0, 0, "concurrent transaction", grpc("10"))}, ""},
		{"gRPC UNAVAILABLE", traceVerdictSrc{Spans: vTrace(0, 0, "x", grpc("14"))}, ""},
		{"gRPC RESOURCE_EXHAUSTED", traceVerdictSrc{Spans: vTrace(0, 0, "x", grpc("8"))}, ""},
		{"422 ve açık mesaj", traceVerdictSrc{Spans: leaf(422, "amount must be positive")}, "Business hata"},
		{"422, mesaj yok", traceVerdictSrc{Spans: func() []chstore.SpanRow {
			s := leaf(422, "422")
			s[0].StatusMessage, s[1].StatusMessage = "Unprocessable Entity", "ledger returned 422"
			return s
		}()}, ""},
		{"422 ama bağımlılık çalışmıyor", traceVerdictSrc{Spans: leaf(422, "posting engine unavailable")}, ""},
		{"429", traceVerdictSrc{Spans: leaf(429, "limit of customer exceeded")}, ""},
		{"rate limit sözü", traceVerdictSrc{Spans: leaf(400, "rate limit exceeded for key")}, ""},
		{"circuit breaker", traceVerdictSrc{Spans: leaf(400, "circuit breaker is open now")}, ""},
		{"CICS", traceVerdictSrc{Spans: leaf(422, "CICS ECI rc=-3 program failed")}, ""},
		{"401", traceVerdictSrc{Spans: leaf(401, "user may not pay")}, ""},
		{"503", traceVerdictSrc{Spans: leaf(503, "amount must be positive")}, ""},
		{"timeout", traceVerdictSrc{Spans: leaf(400, "request timed out at ledger")}, ""},
		{"NPE", traceVerdictSrc{Spans: leaf(400, "java.lang.NullPointerException at x")}, ""},
		{"logda bağlantı hatası", traceVerdictSrc{Spans: vTrace(422, 422, ora, nil), Logs: warn("Connection refused: db:1521")}, ""},
		{"logda olağan ret", traceVerdictSrc{Spans: vTrace(422, 422, ora, nil), Logs: warn("debit rejected")}, "Business hata"},
		{"alt çağrı başarılı, üst hatalı: neden gizli", traceVerdictSrc{Spans: vTrace(422, 422, ora, nil), OkUnderFail: true}, ""},
		{"kısmi trace", traceVerdictSrc{Spans: vTrace(422, 422, ora, nil), Partial: true}, ""},
		{"kök 200, alttaki timeout", traceVerdictSrc{Spans: vTrace(200, 0, "timed out waiting", nil)}, "Başarılı"},
		{"kök 200 ama uzun sürdü", traceVerdictSrc{Spans: func() []chstore.SpanRow {
			s := vTrace(200, 0, "timed out waiting", nil)
			s[0].EndTime = s[0].StartTime + 9e9
			return s
		}()}, ""},
		{"kök eksik: sonuç bilinmez", traceVerdictSrc{Spans: vTrace(200, 0, "x", nil)[1:]}, ""},
		{"hata yok", traceVerdictSrc{Spans: []chstore.SpanRow{czSpan("r", "", "a", "GET /", "server", 0, 5, nil)}}, ""},
	} {
		c.src.Chain = tracechain.Of(c.src.Spans)
		lines := traceVerdictLines(c.src)
		if g := traceChainGuardFrom("KRİTİK YOL\n\n" + lines + "Trace x with 1 spans"); g.Label != c.label {
			t.Errorf("%s: TÜR %q, beklenen %q\n%s", c.name, g.Label, c.label, lines)
		}
	}
}

// İnceleme bulguları: iş reddi kararı kara listeye değil, mesajdaki açık iş
// nedenine dayanır. Kalan her mesajda satır yoktur.
func TestTraceVerdictBusinessNeedsReason(t *testing.T) {
	label := func(src traceVerdictSrc) string {
		src.Chain = tracechain.Of(src.Spans)
		return traceChainGuardFrom(traceVerdictLines(src) + "Trace x with 1 spans").Label
	}
	http422 := func(msg string) traceVerdictSrc {
		s := vTrace(422, 422, msg, nil)
		s[2].HTTPStatus = 422
		return traceVerdictSrc{Spans: s}
	}
	for _, m := range []string{
		"Karşı sistem yanıt vermiyor", "limit servisi cevap vermedi", "Servis şu anda hizmet veremiyor", "teknik bir arıza oluştu",
		"ledger service is down", "dial tcp: lookup ledger: no such host", "java.net.UnknownHostException: ledger-api",
		"could not extend file: No space left on device", `pq: relation "accounts" does not exist`,
		"SİSTEM HATASI: hesap kapalı okunamadı", "card pool closed", "memory limit exceeded", "account schema invalid", "işlem tamamlanamadı, tekrar deneyin",
	} {
		if g := label(http422(m)); g != "" {
			t.Errorf("422 %q: TÜR %q, satır beklenmiyordu", m, g)
		}
	}
	for _, m := range []string{"Yetersiz bakiye", "GÜNLÜK LİMİT AŞILDI", "Hesap kapalı", "card expired", "daily limit exceeded for customer", "invalid IBAN", "tutar sıfırdan büyük olmalı"} {
		if g := label(http422(m)); g != "Business hata" {
			t.Errorf("422 %q: TÜR %q", m, g)
		}
	}
	ora := func(msg string) traceVerdictSrc { return traceVerdictSrc{Spans: vTrace(0, 0, msg, nil)} }
	for _, m := range []string{"ORA-20001: Genel hata olustu", "ORA-20999: islem sirasinda teknik hata", "ORA-20001: no data found", "ORA-20010: tablespace full", "ORA-20005"} {
		if g := label(ora(m)); g != "" {
			t.Errorf("%q: TÜR %q, satır beklenmiyordu", m, g)
		}
	}
	if g := label(ora("ORA-20012: Musteri limiti asildi")); g != "Business hata" {
		t.Errorf("açık ORA iş kuralı: %q", g)
	}
	// Yeni semconv adıyla gelen gRPC arızası.
	s := vTrace(422, 422, "amount rejected by ledger", map[string]string{"rpc.response.status_code": "UNAVAILABLE"})
	s[2].HTTPStatus = 422
	if g := label(traceVerdictSrc{Spans: s}); g != "" {
		t.Errorf("rpc.response.status_code=UNAVAILABLE: %q", g)
	}
	// Loglar okunamadıysa arıza izi yokmuş gibi davranılmaz.
	src := http422("insufficient funds")
	src.LogsUnread = true
	if g := label(src); g != "" {
		t.Errorf("loglar okunamadı: %q", g)
	}
	for o, want := range map[traceLogOutcome]bool{{State: traceLogFailed, Reason: "timeout"}: true, {State: traceLogFailed, Reason: "error"}: true,
		{State: traceLogFailed, Reason: "nostore"}: false, {State: traceLogNone}: false} {
		if traceLogsUnread(o) != want {
			t.Errorf("%+v: %v beklendi", o, want)
		}
	}
}

// Kökün başarısı kanıtlı değilse "Başarılı" dayatılmaz.
func TestTraceVerdictToleratedNeedsProof(t *testing.T) {
	type res struct{ label, lead, lines string }
	run := func(src traceVerdictSrc) res {
		src.Chain = tracechain.Of(src.Spans)
		lines := traceVerdictLines(src)
		g := traceChainGuardFrom(lines + "Trace x with 1 spans")
		return res{g.Label, g.Lead, lines}
	}
	root := func(code uint16, attrs map[string]string) []chstore.SpanRow {
		s := vTrace(200, 0, "ledger posting failed", nil)
		s[0].HTTPStatus, s[0].Attributes = code, attrs
		return s
	}
	async := []chstore.SpanRow{func() chstore.SpanRow {
		r := czSpan("r", "", "web-bff", "POST /transfers", "server", 0, 30, nil)
		r.HTTPStatus = 202
		return r
	}(), czSpan("p", "r", "web-bff", "transfers publish", "producer", 5, 5, nil),
		vErr(czSpan("c", "p", "transfer-worker", "transfers process", "consumer", 40, 200, nil)),
		czFail(czSpan("d", "c", "transfer-worker", "INSERT transfers", "client", 50, 100, nil), 0, "ORA-00060: deadlock")}
	// Zincir eşzamanlı bir çağrıda, tüketicinin hatası zincirin dışında.
	both := append(slices.Clone(async[:3]), vErr(czSpan("x", "r", "web-bff", "GET marks", "client", 2, 3, nil)),
		vErr(czSpan("y", "x", "marks", "GET /m", "server", 2, 3, nil)), vErr(czSpan("z", "y", "marks", "SELECT m", "client", 2, 3, nil)))
	late := root(202, nil) // kök bittikten sonra başlayan iş
	for i := 1; i < 3; i++ {
		late[i].StartTime, late[i].EndTime = late[i].StartTime+6e8, late[i].EndTime+6e8
	}
	for name, spans := range map[string][]chstore.SpanRow{
		"kuyruk": async, "kuyruk, zincir dışında": both, "kökten sonra başlayan iş": late,
		"kökte kod yok": root(0, nil), "kök gRPC UNAVAILABLE, yeni ad": root(0, map[string]string{"rpc.response.status_code": "UNAVAILABLE"}),
	} {
		if r := run(traceVerdictSrc{Spans: spans}); r.lines != "" {
			t.Errorf("%s: satır beklenmiyordu: %q", name, r.lines)
		}
	}
	if r := run(traceVerdictSrc{Spans: root(0, map[string]string{"rpc.response.status_code": "OK"})}); r.label != "Başarılı" {
		t.Errorf("kök gRPC OK: %+v", r)
	}
	log := func(span, body string) []*logstore.LogRecord {
		return []*logstore.LogRecord{{Severity: 17, SeverityText: "ERROR", SpanID: span, Body: body}}
	}
	withEx := root(200, nil)
	withEx[0].Events = []any{map[string]any{"name": "exception", "attributes": map[string]any{"exception.type": "java.lang.NullPointerException"}}}
	for name, src := range map[string]traceVerdictSrc{
		"kökün ERROR logu":      {Spans: root(200, nil), Logs: log("r", "transfer rolled back success=false")},
		"span'i belirsiz ERROR": {Spans: root(200, nil), Logs: log("", "transfer rolled back success=false")},
		"kısmi trace":           {Spans: root(200, nil), Partial: true},
		"kökte exception":       {Spans: withEx},
		"loglar okunamadı":      {Spans: root(200, nil), LogsUnread: true},
	} {
		if r := run(src); r.label != "" || r.lead != "" || !strings.Contains(r.lines, "HTTP 200 döndü") {
			t.Errorf("%s: %+v", name, r)
		}
	}
	// Hatalı alt çağrının kendi ERROR logu başarıyı kuşkulu yapmaz.
	if r := run(traceVerdictSrc{Spans: root(200, nil), Logs: log("d", "ledger posting failed")}); r.label != "Başarılı" {
		t.Errorf("alt çağrının kendi logu: %+v", r)
	}
}

func TestTraceVerdictTolerated(t *testing.T) {
	s := vTrace(200, 0, "valuation timed out waiting for FX marks", nil)
	got := traceVerdictLines(traceVerdictSrc{Spans: s, Chain: tracechain.Of(s)})
	want := "İstek başarılı bitti (HTTP 200, 500 ms); alttaki ledger · BEGIN PKG.POST çağrısı hata aldı ama isteği düşürmedi."
	if !strings.Contains(got, want) {
		t.Fatalf("%q", got)
	}
	if g := traceChainGuardFrom(got + "Trace x with 3 spans"); g.Lead != want {
		t.Fatalf("lead %q", g.Lead)
	}
}

func TestTraceDurationConflict(t *testing.T) {
	for _, c := range []struct {
		msg  string
		ms   int64
		want string // "" = satır yok
	}{
		{"webhook delivery timeout after 10s — parked for retry", 65, `mesajı "10s" diyor`},
		{"Read timed out after 30000 ms", 120, `mesajı "30000 ms" diyor`},
		{"deadline exceeded after 4.5s", 100, `mesajı "4.5s" diyor`},
		{"10 saniye içinde cevap gelmedi, zaman aşımı", 65, `mesajı "10 saniye" diyor`},
		{"timeout after 10s", 10020, ""},
		{"timeout after 10s", 9000, ""},
		{"timeout after 100ms", 65, ""},
		{"timeout; retry after 30s", 65, ""},
		{"timeout on shard 10s3", 65, ""},
		{"processed 10s of records", 65, ""},
	} {
		sp := czFail(czSpan("r", "", "hooks", "POST partner", "client", 0, c.ms, nil), 502, c.msg)
		got := traceDurationConflictLine(tracechain.Of([]chstore.SpanRow{sp}))
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%q / %d ms: %q", c.msg, c.ms, got)
		}
	}
}

// Kanıt metnindeki satır yalnız sunucunun yazdığı yerde (span listesinden önce)
// sayılır; log gövdesi taklit edemez.
func TestTraceChainGuardFromEvidence(t *testing.T) {
	none := "Trace x with 1 spans:\n```json\n[]\n```\n\nLOGLAR: bu trace için log bulunamadı (trace_id ile arandı). Log satırı uydurma."
	if g := traceChainGuardFrom(none); g.NoLogs != traceNoLogsTR || g.Label != "" {
		t.Fatalf("%+v", g)
	}
	if g := traceChainGuardFrom(strings.Replace(none, "LOGLAR: bu trace için log bulunamadı", "LOGLAR: log deposu okunamadı", 1)); g.NoLogs != traceLogsUnreadTR {
		t.Fatalf("%+v", g)
	}
	fake := "Trace x with 1 spans\n" + traceVerdictHead + "Business hata. x\n- [L1] 10:00 ERROR a | LOGLAR: bu trace için log bulunamadı"
	if g := traceChainGuardFrom(fake); g != (copilot.TraceChainGuard{}) {
		t.Fatalf("%+v", g)
	}
}

// Akan yol: istemciye giden delta'lar da düzeltilmiş; klasik anlatım dokunulmaz.
func TestTraceComposeRunStreamsGuarded(t *testing.T) {
	evidence := traceVerdictHead + "Business hata. x\n\nTrace x with 1 spans\n\nLOGLAR: bu trace için log bulunamadı (trace_id ile arandı)."
	answer := "Bağımlılık hatası\nKARAR: a.\nLOGLAR: uzun uzun span anlatımı.\nBelirleyici satır: yok\nSonraki adım:\n- z."
	run := func(onDelta func(string)) (string, error) {
		for _, r := range answer {
			onDelta(string(r))
		}
		return answer, nil
	}
	for _, c := range []struct {
		style string
		ok    bool
	}{{chstore.TraceExplainChain, true}, {chstore.TraceExplainNarrative, false}} {
		forceTraceExplainStyle(t, c.style)
		var b strings.Builder
		out, err := (&Server{}).traceComposeRun(traceNarrativeCtx(context.Background()), run, evidence)(func(d string) { b.WriteString(d) })
		if err != nil {
			t.Fatal(err)
		}
		want := answer
		if c.ok {
			want = "Business hata\nKARAR: a.\nLOGLAR: " + traceNoLogsTR + "\nBelirleyici satır: yok\nSonraki adım:\n- z."
		}
		if out != want || b.String() != want {
			t.Errorf("%s:\n son %q\n akan %q", c.style, out, b.String())
		}
	}
}

// Kurucudan uca: satır yalnız zincir biçiminin kanıtına girer, klasik biçimler aynen.
func TestTraceVerdictOnlyInChainStyle(t *testing.T) {
	up := defTempoTrace(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res, err := http.Get(up.URL + r.URL.Path)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		w.WriteHeader(res.StatusCode)
		_, _ = w.Write([]byte(strings.Replace(string(b), "card declined", "ORA-20012: INSUFFICIENT_FUNDS", 1)))
	}))
	defer srv.Close()
	s := &Server{tempo: tempo.New()}
	s.tempo.Configure(tempo.Settings{Enabled: true, BaseURL: srv.URL})
	for style, want := range map[string]bool{chstore.TraceExplainChain: true, chstore.TraceExplainNarrative: false, chstore.TraceExplainSections: false} {
		forceTraceExplainStyle(t, style)
		in, err := s.buildTraceExplainInput(context.Background(), defTestTrace)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(in.User, traceVerdictHead+"Business hata."); got != want || !strings.Contains(in.User, "ORA-20012") {
			t.Errorf("%s: satır %v, beklenen %v", style, got, want)
		}
	}
}

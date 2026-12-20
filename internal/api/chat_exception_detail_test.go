package api

// chat_exception_detail_test.go — top_errors exception=<ad>: planlayıcı
// argüman denetimi, ad eşleşmesi / yakın adlar, yürütücü + render (sahte
// okuyucuyla, lfRun uçtan uca), boyut tavanı, değerlendirme sahtesi.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func isBadArgs(err error) bool {
	var te mcp.ToolErrorer
	return errors.As(err, &te) && te.ToolError().Error == mcp.ToolErrBadArgs && te.ToolError().Hint != ""
}

func TestLFPlanTopErrorsExceptionArgs(t *testing.T) {
	c, err := lfPlanTopErrors(mcptools.LFTopErrorsArgs{Service: "orders", Exception: " java.lang.IllegalStateException "})
	if err != nil {
		t.Fatal(err)
	}
	if c.View != lfExcDetailView || c.Answer != lfAnswerExcDetail || c.Exception != "java.lang.IllegalStateException" ||
		c.Route.Service != "orders" || c.Route.Intent != guidedServiceExceptions || c.RangeS != 3600 {
		t.Fatalf("plan: %+v", c)
	}
	if _, err := lfPlanTopErrors(mcptools.LFTopErrorsArgs{Service: "orders", Breakdown: "exceptions", Exception: "X"}); err != nil {
		t.Fatalf("breakdown=exceptions + exception kabul edilmeli: %v", err)
	}
	for name, a := range map[string]mcptools.LFTopErrorsArgs{
		"servissiz":          {Exception: "X"},
		"başka kırılım":      {Service: "orders", Breakdown: "operations", Exception: "X"},
		"status kırılımıyla": {Service: "orders", Breakdown: "status", Exception: "X"},
	} {
		if _, err := lfPlanTopErrors(a); !isBadArgs(err) {
			t.Errorf("%s: adlandırılmış argüman hatası bekleniyordu, gelen %v", name, err)
		}
	}
	// exception boşsa eski davranış aynen.
	if c, _ := lfPlanTopErrors(mcptools.LFTopErrorsArgs{Service: "orders", Breakdown: "exceptions", Exception: "  "}); c.View != "exceptions" || c.Answer != lfAnswerNone {
		t.Fatalf("boş exception listeyi bozmamalı: %+v", c)
	}
}

func TestExcMatchGroupAndCloseNames(t *testing.T) {
	exs := []chstore.ExceptionRow{
		{Type: "java.net.SocketTimeoutException", Count: 90},
		{Type: "com.example.orders.StockException", Count: 40},
		{Type: "org.example.a.ConflictException", Count: 9},
		{Type: "org.example.b.ConflictException", Count: 3},
		{Type: "java.lang.NullPointerException", Count: 2},
		{Type: "java.lang.IllegalStateException", Count: 1},
	}
	cases := map[string]int{
		"java.net.SocketTimeoutException": 0,
		"JAVA.NET.SOCKETTIMEOUTEXCEPTION": 0,
		"StockException":                  1,  // tek kısa ad eşleşmesi
		"ConflictException":               -1, // iki kısa ad: belirsiz
		"Bilinmeyen":                      -1,
	}
	for in, want := range cases {
		if got := excMatchGroup(exs, in); got != want {
			t.Errorf("excMatchGroup(%q) = %d, want %d", in, got, want)
		}
	}
	got := excCloseNames(exs, "SocketTimeout", 5)
	if len(got) != 5 || got[0] != "java.net.SocketTimeoutException" {
		t.Fatalf("yakın adlar: %v", got)
	}
	if got := excCloseNames(exs, "ConflictException", 2); got[0] != "org.example.a.ConflictException" || got[1] != "org.example.b.ConflictException" {
		t.Fatalf("eşit puanda sayı sırası: %v", got)
	}
}

// fakeExcDetailReader — excDetailReader sahtesi: şimdiki / önceki pencere
// (From'a göre), hücreler ve stack.
type fakeExcDetailReader struct {
	fakeSvcExcReader
	cur, prev []chstore.ExceptionRow
	prevErr   error
	cells     []chstore.ExceptionTypeCell
	cellsErr  error
	curFrom   time.Time
	gotType   string
}

func (f *fakeExcDetailReader) GetExceptions(_ context.Context, fl chstore.ExceptionFilter) ([]chstore.ExceptionRow, error) {
	if f.curFrom.IsZero() || !fl.From.Before(f.curFrom) {
		if f.curFrom.IsZero() {
			f.curFrom = fl.From
		}
		return f.cur, nil
	}
	return f.prev, f.prevErr
}

func (f *fakeExcDetailReader) ExceptionTypeBreakdown(_ context.Context, _, exType string, _, _ time.Time) ([]chstore.ExceptionTypeCell, error) {
	f.gotType = exType
	return f.cells, f.cellsErr
}

func installExcDetailReader(t *testing.T, f *fakeExcDetailReader) {
	t.Helper()
	prev := excDetailReadFn
	excDetailReadFn = func(*Server) excDetailReader { return f }
	t.Cleanup(func() { excDetailReadFn = prev })
}

func excDetailFixture() *fakeExcDetailReader {
	first := time.Date(2026, 10, 23, 11, 5, 0, 0, time.UTC).UnixNano()
	last := time.Date(2026, 10, 23, 11, 58, 30, 0, time.UTC).UnixNano()
	return &fakeExcDetailReader{
		fakeSvcExcReader: fakeSvcExcReader{stacks: map[string]string{chstore.ExceptionSampleKey(excTID1, excSID1): excAppStack}},
		cur: []chstore.ExceptionRow{
			{Type: "java.lang.IllegalStateException", Message: "stok yok: sku=A-1001", Service: "orders", Count: 120,
				FirstSeen: first, LastSeen: last, SampleTraceID: excTID1, SampleSpanID: excSID1},
			{Type: "java.net.SocketTimeoutException", Service: "orders", Count: 30},
		},
		prev: []chstore.ExceptionRow{{Type: "java.lang.IllegalStateException", Count: 40}},
		cells: []chstore.ExceptionTypeCell{
			{Operation: "POST /api/orders", Pod: "orders-7f9c4-2", Count: 70, SampleTraceID: excTID1},
			{Operation: "POST /api/orders", Pod: "orders-7f9c4-0", Count: 30, SampleTraceID: excTID2},
			{Operation: "PUT /api/orders/{id}", Pod: "orders-7f9c4-2", Count: 12},
			{Operation: "GET /api/orders/list", Pod: "", Count: 5},
			{Operation: "DELETE /api/orders/{id}", Pod: "orders-7f9c4-1", Count: 2},
			{Operation: "GET /api/orders/{id}", Pod: "orders-7f9c4-3", Count: 1},
		},
	}
}

func runExcDetail(t *testing.T, args mcptools.LFTopErrorsArgs) (lfResult, error) {
	t.Helper()
	c, err := lfPlanTopErrors(args)
	if err != nil {
		t.Fatal(err)
	}
	c.Tool = mcptools.LFTopErrorsName
	out, err := (&Server{}).lfRun(context.Background(), c)
	if err != nil {
		return lfResult{}, err
	}
	return out.(lfResult), nil
}

func TestLFExceptionDetailRendersGroup(t *testing.T) {
	f := excDetailFixture()
	installExcDetailReader(t, f)
	res, err := runExcDetail(t, mcptools.LFTopErrorsArgs{Service: "orders", Exception: "IllegalStateException"})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("kanıt (%d B):\n%s", len(res.Evidence), res.Evidence)
	if f.gotType != "java.lang.IllegalStateException" {
		t.Fatalf("dağılım okuması grubun TAM tipiyle koşmalı: %q", f.gotType)
	}
	for _, want := range []string{
		"Exception detayı — orders · java.lang.IllegalStateException (son 1sa).",
		"Sayı: 120 — servisin exception toplamı 150, bu grup %80.",
		"önceki eşit pencerede 40 (×3)",
		"Pencerede ilk 2026-10-23T11:05:00Z · son 2026-10-23T11:58:30Z.",
		"Operasyonlar: POST /api/orders 100 · PUT /api/orders/{id} 12 · GET /api/orders/list 5 · +2.",
		"Podlar: orders-7f9c4-2 82 · orders-7f9c4-0 30 · orders-7f9c4-1 2 · +1 · pod bilgisi yok 5.",
		"Örnek mesaj: stok yok: sku=A-1001",
		"- com.example.orders.OrderService.reserve (OrderService.java:42)",
		"Örnek trace: " + excTID1 + ", " + excTID2,
	} {
		if !strings.Contains(res.Evidence, want) {
			t.Errorf("kanıtta yok: %q", want)
		}
	}
	if res.View != lfExcDetailView || res.Service != "orders" || res.Returned != nil || res.Note != "" {
		t.Fatalf("gövde alanları: %+v", res)
	}
	if len(res.Evidence) > excDetailMaxBytes {
		t.Fatalf("kanıt %d B > %d B", len(res.Evidence), excDetailMaxBytes)
	}
}

func TestLFExceptionDetailHonestGaps(t *testing.T) {
	f := excDetailFixture()
	f.prevErr, f.cellsErr, f.stackErr = errors.New("x"), errors.New("y"), errors.New("z")
	installExcDetailReader(t, f)
	res, err := runExcDetail(t, mcptools.LFTopErrorsArgs{Service: "orders", Exception: "java.lang.IllegalStateException"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"önceki pencere okunamadı (0 değil, ÖLÇÜLMEDİ)", "operasyon / pod dağılımı okunamadı", "Stack: okunamadı"} {
		if !strings.Contains(res.Evidence, want) {
			t.Errorf("kanıtta yok: %q\n%s", want, res.Evidence)
		}
	}
	// önceki pencerede grup yok → yeni başladı
	f2 := excDetailFixture()
	f2.prev = nil
	installExcDetailReader(t, f2)
	res, _ = runExcDetail(t, mcptools.LFTopErrorsArgs{Service: "orders", Exception: "java.lang.IllegalStateException"})
	if !strings.Contains(res.Evidence, "önceki eşit pencerede 0 (bu pencerede başladı)") {
		t.Errorf("yeni grup eğilimi:\n%s", res.Evidence)
	}
}

func TestLFExceptionDetailUnknownAndEmpty(t *testing.T) {
	installExcDetailReader(t, excDetailFixture())
	_, err := runExcDetail(t, mcptools.LFTopErrorsArgs{Service: "orders", Exception: "SocketTimeout"})
	if !isBadArgs(err) {
		t.Fatalf("bilinmeyen ad adlandırılmış hata olmalı: %v", err)
	}
	var te mcp.ToolErrorer
	errors.As(err, &te)
	if h := te.ToolError().Hint; !strings.HasPrefix(h, "yakın adlar: java.net.SocketTimeoutException, java.lang.IllegalStateException") {
		t.Fatalf("ipucu: %q", h)
	}
	installExcDetailReader(t, &fakeExcDetailReader{})
	res, err := runExcDetail(t, mcptools.LFTopErrorsArgs{Service: "orders", Exception: "X"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Evidence != "" || res.Note != lfEmptyEvidenceNote || res.Returned == nil || *res.Returned != 0 {
		t.Fatalf("boş pencere boş kanıt notuyla dönmeli: %+v", res)
	}
}

func TestRenderExceptionDetailByteCap(t *testing.T) {
	long := strings.Repeat("çok uzun ad ", 20)
	d := excDetail{Service: "orders", Type: long, Message: strings.Repeat("ğ", 500), Count: 5, ServiceTotal: 9, PrevKnown: true, Prev: 1,
		FirstSeen: 1, LastSeen: 2, Traces: []string{excTID1, excTID2}}
	for i := 0; i < 3; i++ {
		d.Ops = append(d.Ops, excNamedCount{long, 1})
		d.Pods = append(d.Pods, excNamedCount{long, 1})
	}
	for i := 0; i < 5; i++ {
		d.Frames = append(d.Frames, strings.Repeat("ş", excDetailFrameRunes))
	}
	out := renderExceptionDetailTR(d, 3600)
	if len(out) > excDetailMaxBytes {
		t.Fatalf("%d B > %d B", len(out), excDetailMaxBytes)
	}
	if !strings.Contains(out, "Örnek trace: ") {
		t.Fatalf("kırpma stack'ten yemeli, trace'ten değil:\n%s", out)
	}
}

func TestEvalLFTopErrorsExceptionStub(t *testing.T) {
	stub := evalLFDefaultStub(mcptools.LFTopErrorsName)
	raw, _ := json.Marshal(map[string]any{"service": "payments", "exception": "GatewayTimeoutException"})
	v, err := stub(nil, raw)
	if err != nil {
		t.Fatal(err)
	}
	r := v.(lfResult)
	if r.View != lfExcDetailView || !strings.Contains(r.Evidence, "Exception detayı — payments · GatewayTimeoutException") ||
		!strings.Contains(r.Evidence, "Sayı: 612 — servisin exception toplamı 700") || !strings.Contains(r.Evidence, "POST /payments/authorize") {
		t.Fatalf("sahte detay: %+v", r)
	}
	again, _ := stub(nil, raw)
	if again.(lfResult).Evidence != r.Evidence {
		t.Fatal("sahte deterministik olmalı")
	}
	raw, _ = json.Marshal(map[string]any{"service": "payments", "exception": "SocketTimeout"})
	if _, err := stub(nil, raw); !isBadArgs(err) || !strings.Contains(err.Error(), "payments") {
		t.Fatalf("fikstürde olmayan ad adlandırılmış hata olmalı: %v", err)
	}
	raw, _ = json.Marshal(map[string]any{"exception": "X"})
	if _, err := stub(nil, raw); !isBadArgs(err) {
		t.Fatalf("servissiz: %v", err)
	}
	// kanıt, diğer varsayılan sahteler gibi tura yazılır (noteDefaultEvidence).
	turn := &evalConvTurn{Stubs: map[string]json.RawMessage{}}
	raw, _ = json.Marshal(map[string]any{"service": "payments", "exception": "GatewayTimeoutException"})
	if _, err := evalConvStubHandler(turn, mcptools.LFTopErrorsName)(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	if ev := turn.defaultEvidence(); len(ev) != 1 || ev[0] != "top_errors "+r.Evidence {
		t.Fatalf("kayıt: %v", ev)
	}
}

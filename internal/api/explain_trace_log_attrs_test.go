package api

// v0.10.2506 — LOGLAR bloğunda satırın tam içeriği: bütün öznitelikler (payla,
// sayılan kesimle), desende ortak olanın bir kez yazılması, kaynak
// özniteliklerinin servis başına bir kez yazılması, satır bazında kesilen
// stack ("+N frame"), yakınlık sırası, okunmayan kayıt künyesi ve 24 KB kanıt
// bütçesinin içinde kalma. Adlar nötr (checkout / payments-api / orders-api).

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/logstore"
)

const laExMsg = "upstream payments-api did not answer in 500 ms (attempt 3 of 3)"

// laStack — 60 frame + 30 frame'lik "Caused by:" bölümü.
func laStack() string {
	var b strings.Builder
	b.WriteString("com.example.checkout.PaymentFailedException: charge failed")
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&b, "\n\tat com.example.checkout.Step%02d.run(Step%02d.java:%d)", i, i, 100+i)
	}
	b.WriteString("\nCaused by: java.net.SocketTimeoutException: Read timed out")
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "\n\tat com.example.net.Wire%02d.read(Wire%02d.java:%d)", i, i, 10+i)
	}
	b.WriteString("\n\t... 58 more")
	return b.String()
}

// laRichRow — çok öznitelikli, uzun stack'li tek ERROR satırı (48 öznitelik).
func laRichRow(i int) *logstore.LogRecord {
	attrs := map[string]string{
		"exception.type":       "com.example.checkout.PaymentFailedException",
		"exception.message":    laExMsg,
		"exception.stacktrace": laStack(),
		"error.code":           "PAY-504",
		"requestId":            "req-4471",
		"thread.name":          "http-nio-8080-exec-7",
		"logger.name":          "com.example.checkout.PaymentsClient",
	}
	for k := 0; k < 41; k++ {
		attrs[fmt.Sprintf("ctx.field%02d", k)] = fmt.Sprintf("value-%02d-", k) + strings.Repeat("x", 20)
	}
	r := tlRec(i, 17, "ERROR", "checkout", "checkout-0", "b000000000000002", "charge failed for basket 4471", attrs)
	r.ResourceAttributes["service.version"] = "1.4.2"
	r.ResourceAttributes["k8s.namespace.name"] = "shop"
	return r
}

var (
	laDropRowRe  = regexp.MustCompile(`\(\+(\d+) öznitelik yazılmadı\)`)
	laDropNoteRe = regexp.MustCompile(`ÖZNİTELİK KESİMİ: gösterilen satırlarda (\d+) öznitelik yazılmadı, (\d+) değer kısaltıldı`)
	laFrameRe    = regexp.MustCompile(`… \+(\d+) frame`)
)

func TestSelectTraceLogsFullRowContent(t *testing.T) {
	sel := selectTraceLogs([]*logstore.LogRecord{laRichRow(0)}, nil, tlLimits(traceExplainLogsBlockBytes), traceLogsHeader(1, 0, 0, nil, nil))
	b := sel.Block
	for _, want := range []string{
		"- 09:00:00.000 ERROR checkout pod=checkout-0 | exType=com.example.checkout.PaymentFailedException requestId=req-4471 | charge failed for basket 4471",
		"\n  öznitelikler: exception.message=" + laExMsg + " · error.code=PAY-504 · ctx.field00=value-00-",
		"\n  kaynak: k8s.namespace.name=shop · service.version=1.4.2",
		"\n  stack:\n    com.example.checkout.PaymentFailedException: charge failed\n    \tat com.example.checkout.Step00.run(Step00.java:100)",
		"Caused by: java.net.SocketTimeoutException: Read timed out\n    \tat com.example.net.Wire00.read(Wire00.java:10)",
	} {
		if !strings.Contains(b, want) {
			t.Errorf("blok %q içermiyor:\n%s", want, b)
		}
	}
	// Stack öznitelik satırında YİNELENMEZ; anahtar alana giren de (exType, requestId).
	if attrLine := b[strings.Index(b, "\n  öznitelikler:"):strings.Index(b, "\n  kaynak:")]; strings.Contains(attrLine, "Step00") ||
		strings.Contains(attrLine, "exception.type=") || strings.Contains(attrLine, "requestId=") {
		t.Errorf("öznitelik satırı satırda zaten yazanı yineliyor:\n%s", attrLine)
	}
	// Satır payı: 47 yazılabilir özniteliğin (45 + 2 kaynak) bir kısmı düşer; satırda ve toplamda sayılır.
	row := laDropRowRe.FindStringSubmatch(b)
	note := laDropNoteRe.FindStringSubmatch(b)
	if row == nil || note == nil || row[1] != note[1] || row[1] != strconv.Itoa(sel.AttrsDropped) || sel.AttrsDropped == 0 {
		t.Fatalf("kesim sayımı: satır %v, toplam %v, seçim %d", row, note, sel.AttrsDropped)
	}
	// ctx.* ×41 + logger.name + thread.name: yazılan + düşen = 43 (exception.* / error.* önce, hep yazılır).
	shown := strings.Count(b, " · ctx.field") + strings.Count(b, " · logger.name=") + strings.Count(b, " · thread.name=")
	if shown+sel.AttrsDropped != 43 || shown < 10 {
		t.Errorf("öznitelikler: %d yazıldı + %d düştü ≠ 43", shown, sel.AttrsDropped)
	}
	// Stack üst frame'lerle; iki bölümün de kesimi "+N frame" ile sayılır (90 frame'in tamamı hesapta).
	marks := laFrameRe.FindAllStringSubmatch(b, -1)
	if len(marks) != 2 {
		t.Fatalf("iki bölümün de \"+N frame\" işareti olmalı: %v", marks)
	}
	cutFrames := 0
	for _, m := range marks {
		n, _ := strconv.Atoi(m[1])
		cutFrames += n
	}
	if kept := strings.Count(b, "\n    \tat com.example."); kept+cutFrames != 90 || kept < 4 {
		t.Errorf("frame sayımı: %d yazıldı + %d kesildi ≠ 90", kept, cutFrames)
	}
	if strings.Contains(b, "58 more") || strings.Contains(b, "Step59") {
		t.Error("stack'in alt frame'leri yazılmamalı")
	}
	if st := b[strings.Index(b, "\n  stack:\n"):]; len(st) > traceExplainLogStackFirst+400 {
		t.Errorf("stack bölümü %d B (tavan %d)", len(st), traceExplainLogStackFirst)
	}
	if sel.RawStack != laStack() {
		t.Error("kod çekicinin ham stack'i kesilmemeli")
	}
}

func TestSelectTraceLogsCollapsedAttrsOnce(t *testing.T) {
	var logs []*logstore.LogRecord
	for i := 0; i < 5; i++ { // aynı desen ×5: channel ortak, order.id değişir, retry yalnız 2 satırda
		a := map[string]string{"channel": "mobile", "order.id": fmt.Sprintf("ord-%c", 'a'+i)}
		if i < 2 {
			a["retry"] = "true"
		}
		r := tlRec(i, 13, "WARN", "orders-api", "orders-0", "", fmt.Sprintf("slow reply from inventory in %d ms", 900+i), a)
		r.ResourceAttributes["service.version"] = "2.0.1"
		logs = append(logs, r)
	}
	other := tlRec(9, 9, "INFO", "orders-api", "orders-0", "", "order accepted", map[string]string{"channel": "mobile"})
	other.ResourceAttributes["service.version"] = "2.0.1"
	logs = append(logs, other)
	b := selectTraceLogs(logs, nil, tlLimits(traceExplainLogsBlockBytes), "").Block
	if !strings.Contains(b, "WARN orders-api ×5") ||
		!strings.Contains(b, "\n  öznitelikler: channel=mobile · order.id=[ord-a | ord-b | ord-c | +2 değer] · retry=true (2/5 satırda)") {
		t.Errorf("desen öznitelikleri: ortak bir kez, değişen [a | b] ile:\n%s", b)
	}
	// Kaynak öznitelikleri servis başına bir kez: ikinci satırda yinelenmez.
	if n := strings.Count(b, "service.version=2.0.1"); n != 1 {
		t.Errorf("kaynak özniteliği %d kez yazıldı (1 olmalı):\n%s", n, b)
	}
	if strings.Contains(b, "ÖZNİTELİK KESİMİ") || strings.Contains(b, "öznitelik yazılmadı") {
		t.Errorf("kesim yokken kesim satırı yazıldı:\n%s", b)
	}
}

// Toplam pay: öznitelikler blok bütçesinin yarısını aşamaz; sonraki satırlar
// özniteliksiz ama İŞARETLİ yazılır, desen çeşitliliği korunur.
func TestSelectTraceLogsAttrShareKeepsBreadth(t *testing.T) {
	var logs []*logstore.LogRecord
	for i := 0; i < 12; i++ {
		r := laRichRow(i)
		r.Body = fmt.Sprintf("charge failed at stage %c", 'a'+i)
		delete(r.Attributes, "exception.stacktrace")
		logs = append(logs, r)
	}
	const budget = 9000
	sel := selectTraceLogs(logs, nil, tlLimits(budget), "")
	if len(sel.Block) > budget {
		t.Fatalf("blok %d B > bütçe %d", len(sel.Block), budget)
	}
	if sel.Shown != 12 || sel.Omitted != 0 {
		t.Errorf("12 desenin hepsi yazılmalı: %d gösterildi, %d gösterilmedi", sel.Shown, sel.Omitted)
	}
	if n := strings.Count(sel.Block, "\n  öznitelikler:"); n == 0 || n == 12 {
		t.Errorf("öznitelik satırı %d desende (pay dolunca kesilmeli)", n)
	}
	if !strings.Contains(sel.Block, "\n  (+45 öznitelik yazılmadı)") { // kaynak öznitelikleri ilk satırda yazıldı; kalan 45
		t.Errorf("özniteliksiz satır işaretlenmeli:\n%s", sel.Block)
	}
	if m := laDropNoteRe.FindStringSubmatch(sel.Block); m == nil || m[1] != strconv.Itoa(sel.AttrsDropped) {
		t.Errorf("toplam kesim satırı: %v (beklenen %d)", m, sel.AttrsDropped)
	}
}

// Yakınlık: aynı seviyede, çapaya (hata kaynağı span'inin aralığı) zamanca
// yakın satır önce; çapa yokken sıra eskisi (adet ↓, ilk saat ↑).
func TestSelectTraceLogsNearAnchorFirst(t *testing.T) {
	logs := []*logstore.LogRecord{
		tlRec(0, 9, "INFO", "orders-api", "orders-0", "", "request received", nil),
		tlRec(400, 9, "INFO", "orders-api", "orders-0", "", "calling inventory", nil),
		tlRec(900, 9, "INFO", "orders-api", "orders-0", "", "response written", nil),
	}
	lim := tlLimits(traceExplainLogsBlockBytes)
	plain := selectTraceLogs(logs, nil, lim, "").Block
	if strings.Index(plain, "request received") > strings.Index(plain, "calling inventory") {
		t.Fatalf("çapasız sıra değişti:\n%s", plain)
	}
	spans := tlSpans()
	spans[1].StartTime, spans[1].EndTime = logs[1].Timestamp-1e6, logs[1].Timestamp+1e6
	lim.Near = traceLogAnchorOf(spans, "", "c")
	near := selectTraceLogs(logs, nil, lim, "").Block
	iCall, iResp, iRecv := strings.Index(near, "calling inventory"), strings.Index(near, "response written"), strings.Index(near, "request received")
	if iCall > iRecv || iRecv > iResp {
		t.Errorf("çapaya yakın satır önce olmalı (calling → received → response):\n%s", near)
	}
	// ERROR yine her şeyden önce.
	logs = append(logs, tlRec(2000, 17, "ERROR", "orders-api", "orders-0", "", "inventory rejected", nil))
	if b := selectTraceLogs(logs, nil, lim, "").Block; strings.Index(b, "inventory rejected") > strings.Index(b, "calling inventory") {
		t.Errorf("ERROR, yakın INFO'dan önce olmalı:\n%s", b)
	}
}

func TestTraceLogStackCut(t *testing.T) {
	short := "java.lang.IllegalStateException: boom\n\tat com.example.A.b(A.java:1)"
	if got := traceLogStackCut(short, 1500); got != short {
		t.Errorf("kısa stack'e dokunuldu: %q", got)
	}
	got := traceLogStackCut(laStack(), 900)
	if len(got) > 900 {
		t.Fatalf("kesik stack %d B > 900", len(got))
	}
	for _, want := range []string{"PaymentFailedException: charge failed\n\tat com.example.checkout.Step00.run", "Caused by: java.net.SocketTimeoutException: Read timed out\n\tat com.example.net.Wire00.read"} {
		if !strings.Contains(got, want) {
			t.Errorf("kesik stack %q taşımıyor:\n%s", want, got)
		}
	}
	if m := laFrameRe.FindAllString(got, -1); len(m) != 2 {
		t.Errorf("bölüm başına \"+N frame\": %v", m)
	}
}

// Okuma: Loglar sekmesiyle aynı satır sayısı; depo daha çok kayıt bildiriyorsa
// okunmayan sayı künyede.
func TestTraceExplainLogsFetchMatchesLogsTab(t *testing.T) {
	if traceExplainLogFetch != 500 { // FE Trace.tsx useCorrelatedLogs limit: 500
		t.Fatalf("okuma tavanı %d; Loglar sekmesi 500 satır okur", traceExplainLogFetch)
	}
	h := traceLogsHeader(500, 1234, 0, nil, nil)
	if !strings.Contains(h, "trace_id ile 500 kayıt (trace'in 1234 kaydından; kalan 734 kayıt OKUNMADI)") {
		t.Errorf("okunmayan kayıt künyede yok: %s", h)
	}
	if h = traceLogsHeader(40, 40, 0, nil, nil); strings.Contains(h, "OKUNMADI") {
		t.Errorf("tamamı okunmuşken künye: %s", h)
	}
	spans := tlSpans()
	st := &tlStore{traceRecs: []*logstore.LogRecord{laRichRow(150)}}
	out := (&Server{logs: st}).traceExplainLogs(context.Background(), "t1", spans, spans[0].StartTime, spans[0].EndTime, 1, "c", "")
	if len(st.filters) == 0 || st.filters[0].Limit != 500 {
		t.Fatalf("trace_id okuması 500 satır istemeli: %+v", st.filters)
	}
	for _, want := range []string{"exception.message=" + laExMsg, "error.code=PAY-504", "… +", "kaynak: k8s.namespace.name=shop"} {
		if !strings.Contains(out.Block, want) {
			t.Errorf("blok %q içermiyor", want)
		}
	}
}

// 24 KB kanıt bütçesi: çok öznitelikli, uzun stack'li satır KESİK biçimde
// kanıta girer; bütçe aşılmaz; düşen satır ve öznitelik sayıları yazılır.
func TestTraceEvidenceBudgetKeepsRichLogRow(t *testing.T) {
	all := bdLargeTrace()
	rich := laRichRow(1000)
	rich.Timestamp = tlT0.UnixNano() - 1e6 // ERROR'lar içinde ilk
	logs := append([]*logstore.LogRecord{rich}, bdLogs()...)
	p, compact, payload := bdParts(all, logs, bdScale)
	before := traceEvidenceUser(p, len(compact), payload, p.Events+p.Logs)
	fit, cut := fitTraceEvidence(p, before, traceExplainEvidenceBudgetBytes)
	if !cut || len(fit.User) > traceExplainEvidenceBudgetBytes {
		t.Fatalf("kanıt %d B (bütçe %d, sığdırıldı=%v)", len(fit.User), traceExplainEvidenceBudgetBytes, cut)
	}
	for _, want := range []string{
		"ERROR checkout pod=checkout-0 | exType=com.example.checkout.PaymentFailedException requestId=req-4471 | charge failed for basket 4471",
		"öznitelikler: exception.message=" + laExMsg + " · error.code=PAY-504",
		"kaynak: k8s.namespace.name=shop · service.version=1.4.2",
		"stack:\n    com.example.checkout.PaymentFailedException: charge failed",
		"Caused by: java.net.SocketTimeoutException: Read timed out",
		"GÖSTERİLMEYEN (sayımı yalnız bu satırdan yap): ",
		"log gövdeleri, öznitelikleri ve stack'ler kısaltıldı",
	} {
		if !strings.Contains(fit.User, want) {
			t.Errorf("sığdırılmış kanıt %q taşımıyor", want)
		}
	}
	if len(laFrameRe.FindAllString(fit.User, -1)) != 2 {
		t.Error("stack \"+N frame\" işaretiyle kesilmiş olmalı")
	}
	if fit.Sel == nil || fit.Sel.Omitted == 0 || fit.Sel.AttrsDropped == 0 {
		t.Fatalf("düşen satır ve öznitelik sayılmalı: %+v", fit.Sel)
	}
	if m := tlCountRe.FindStringSubmatch(fit.User); m == nil || m[1] != strconv.Itoa(fit.Sel.Omitted) {
		t.Errorf("düşen satır sayısı kanıtta yok: %v (beklenen %d)", m, fit.Sel.Omitted)
	}
	if m := laDropNoteRe.FindStringSubmatch(fit.User); m == nil || m[1] != strconv.Itoa(fit.Sel.AttrsDropped) {
		t.Errorf("düşen öznitelik sayısı kanıtta yok: %v (beklenen %d)", m, fit.Sel.AttrsDropped)
	}
	if fit.Sel.ShownRecords+fit.Sel.Omitted != len(logs) {
		t.Errorf("gösterilen %d + gösterilmeyen %d ≠ %d", fit.Sel.ShownRecords, fit.Sel.Omitted, len(logs))
	}
}

package api

// chat_exception_detail.go — top_errors exception=<ad>: TEK exception
// grubunun detayı (döngü-önce sohbeti).
//
// Canlı QA (2026-12-20): "o hataların sebebi ne?" sorusunda model
// breakdown=exceptions listesinden sonra exception'ı açacak bir yol
// bulamadı; 12–15 araç çağrısıyla trace ve log arasında dolaştı. Karar
// (operatör yönü): 13. araç yok, top_errors genişler. Liste
// breakdown=exceptions ile, tek grup exception=<listedeki ad> ile açılır.
//
// Okumalar (yeni sorgu yalnız operasyon × pod dağılımı):
//   - sayı, ilk / son görülme, mesaj, örnek trace/span: GetExceptions
//     (breakdown=exceptions'ın AYNI okuması, type-service gruplama) —
//     servisin bütün grupları okunur, pay ve yakın adlar oradan;
//   - eğilim: aynı okuma bir önceki eşit pencerede;
//   - operasyon / pod / ikinci örnek trace: chstore.ExceptionTypeBreakdown;
//   - stack: servis exception cevabının örnek stack okuması
//     (readServiceExcStacks → ExceptionSampleStacks, önbellekli).
//
// Saatler ISO "Z" yazılır; modele giden kopyada izleyicinin dilimine
// çevrilir (chat_tool_local_time.go). Gövde kısa tutulur (excDetailMaxBytes).

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const lfAnswerExcDetail lfAnswerKind = "exception_detail"

const (
	// lfExcDetailView — sonuçta yankılanan görünüm adı.
	lfExcDetailView = "exception_detail"

	excDetailGroupLimit = 100 // servisin okunan en çok grubu (pay ve yakın adlar)
	excDetailTopN       = 3   // operasyon ve pod satırı
	excDetailFrames     = 5   // stack çerçevesi
	excDetailFrameRunes = 110
	excDetailMsgRunes   = 200
	excDetailNameRunes  = 60
	excDetailTraces     = 2
	excDetailCloseNames = 5
	excDetailMaxBytes   = 1536
	excDetailBudget     = 12 * time.Second
)

// lfPlanExceptionDetail — SAF: top_errors exception=<ad> planı.
func lfPlanExceptionDetail(svc, exc string, a mcptools.LFTopErrorsArgs) (lfCall, error) {
	if strings.TrimSpace(svc) == "" {
		return lfCall{}, lfBadArgs("exception için service boş", "exception grubunun servisini tam adıyla ver; listeyi önce breakdown=exceptions ile al")
	}
	if bd := strings.TrimSpace(a.Breakdown); bd != "" && bd != "exceptions" {
		return lfCall{}, lfBadArgs(fmt.Sprintf("exception ile breakdown=%q", bd), "tek exception'ı açarken breakdown'ı boş bırak ya da exceptions ver")
	}
	return lfCall{
		View:      lfExcDetailView,
		RangeS:    int64(mcptools.LFRangeS(a.RangeS)),
		Route:     guidedRoute{Intent: guidedServiceExceptions, Service: svc},
		Answer:    lfAnswerExcDetail,
		Exception: exc,
	}, nil
}

// excDetailReader — detayın okumaları (test dikişi).
type excDetailReader interface {
	serviceExcReader
	ExceptionTypeBreakdown(ctx context.Context, service, exType string, from, to time.Time) ([]chstore.ExceptionTypeCell, error)
}

// excErrSpanReader — servisin hatalı span toplamı; exception taşımayan hatalar
// da vardır, pay onlara göre de söylenir.
type excErrSpanReader interface {
	ServiceWindowRED(ctx context.Context, service string, from, to time.Time) (chstore.ServiceWindowRED, error)
}

var excDetailReadFn = func(s *Server) excDetailReader {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store
}

// excShortName — SAF: "com.x.FooException" → "FooException".
func excShortName(t string) string {
	if i := strings.LastIndexAny(t, ".:$"); i >= 0 && i < len(t)-1 {
		return t[i+1:]
	}
	return t
}

// excMatchGroup — SAF: ad → grup. Sıra: tam eşleşme, büyük/küçük harf
// duyarsız, kısa adın TEK eşleşmesi. Bulunamazsa -1.
func excMatchGroup(exs []chstore.ExceptionRow, name string) int {
	name = strings.TrimSpace(name)
	for i, e := range exs {
		if e.Type == name {
			return i
		}
	}
	for i, e := range exs {
		if strings.EqualFold(e.Type, name) {
			return i
		}
	}
	hit := -1
	short := strings.ToLower(excShortName(name))
	for i, e := range exs {
		if strings.ToLower(excShortName(e.Type)) == short {
			if hit >= 0 {
				return -1 // belirsiz: yakın adlarla sorulsun
			}
			hit = i
		}
	}
	return hit
}

// excCloseNames — SAF: bilinmeyen ada en yakın en çok n grup adı. Puan:
// kısa ad / tam ad içerme önce, sonra kısa adların düzenleme uzaklığı;
// eşitlikte sayı sırası (exs zaten sayıya göre azalan).
func excCloseNames(exs []chstore.ExceptionRow, name string, n int) []string {
	q := strings.ToLower(strings.TrimSpace(name))
	qs := strings.ToLower(excShortName(name))
	type cand struct {
		name  string
		score int
		i     int
	}
	cs := make([]cand, 0, len(exs))
	for i, e := range exs {
		t := strings.ToLower(e.Type)
		ts := strings.ToLower(excShortName(e.Type))
		score := levenshteinRunes(qs, ts) + 2
		if strings.Contains(t, q) || strings.Contains(q, ts) || strings.Contains(ts, qs) {
			score = 0
		}
		cs = append(cs, cand{e.Type, score, i})
	}
	sort.SliceStable(cs, func(a, b int) bool {
		if cs[a].score != cs[b].score {
			return cs[a].score < cs[b].score
		}
		return cs[a].i < cs[b].i
	})
	out := []string{}
	for _, c := range cs {
		if len(out) >= n {
			break
		}
		out = append(out, c.name)
	}
	return out
}

// levenshteinRunes — SAF: rune düzenleme uzaklığı.
func levenshteinRunes(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

// excNamedCount — ad + sayı satırı.
type excNamedCount struct {
	Name  string
	Count uint64
}

// excDetail — render girdisi (saf hesap sonucu).
type excDetail struct {
	Service, Type, Message string
	Count, ServiceTotal    uint64
	TotalCapped            bool // servisin grup listesi tavanda (pay alt sınır)
	FirstSeen, LastSeen    int64
	ErrSpans               uint64 // servisin hatalı span'leri
	ErrSpansRead           bool   // okuma denendi
	ErrSpansKnown          bool
	Prev                   uint64
	PrevKnown              bool
	Ops, Pods              []excNamedCount
	OpsMore, PodsMore      int
	NoPod                  uint64
	CellsCapped            bool
	Frames                 []string
	FramesLibrary          bool
	StackNote              string // "" = çerçeve var ya da örnek yok
	Traces                 []string
	Notes                  []string
}

// excTopNamed — SAF: ad → sayı haritasından en çok n (azalan, eşitlikte ad).
func excTopNamed(m map[string]uint64, n int) ([]excNamedCount, int) {
	out := make([]excNamedCount, 0, len(m))
	for k, v := range m {
		out = append(out, excNamedCount{k, v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	more := 0
	if len(out) > n {
		more, out = len(out)-n, out[:n]
	}
	return out, more
}

// excApplyCells — SAF: operasyon × pod hücreleri → ilk n operasyon, pod,
// podsuz sayı ve (ilk örneğe ek) örnek trace'ler.
func excApplyCells(d *excDetail, cells []chstore.ExceptionTypeCell, capped bool) {
	ops, pods := map[string]uint64{}, map[string]uint64{}
	for _, c := range cells {
		ops[c.Operation] += c.Count
		if c.Pod == "" {
			d.NoPod += c.Count
		} else {
			pods[c.Pod] += c.Count
		}
	}
	d.Ops, d.OpsMore = excTopNamed(ops, excDetailTopN)
	d.Pods, d.PodsMore = excTopNamed(pods, excDetailTopN)
	d.CellsCapped = capped
	for _, c := range cells {
		if len(d.Traces) >= excDetailTraces {
			break
		}
		tid := strings.ToLower(strings.TrimSpace(c.SampleTraceID))
		if !fuTraceRe.MatchString(tid) || strings.Trim(tid, "0") == "" || containsString(d.Traces, tid) {
			continue
		}
		d.Traces = append(d.Traces, tid)
	}
}

// excISO — SAF: ns → ISO-8601 UTC (modele giden kopyada yerelleşir).
func excISO(ns int64) string { return time.Unix(0, ns).UTC().Format(time.RFC3339) }

// excTrendTR — SAF: şimdiki ve önceki pencere sayısı → kısa eğilim.
func excTrendTR(now, prev uint64, known bool) string {
	switch {
	case !known:
		return "önceki pencere okunamadı (0 değil, ÖLÇÜLMEDİ)"
	case prev == 0:
		return "önceki eşit pencerede 0 (bu pencerede başladı)"
	}
	return fmt.Sprintf("önceki eşit pencerede %s (×%s)", fmtCountTR(prev), evalLFNum(float64(now)/float64(prev)))
}

func excNamedTR(rows []excNamedCount, more int) string {
	parts := make([]string, 0, len(rows)+1)
	for _, r := range rows {
		parts = append(parts, truncateRunes(r.Name, excDetailNameRunes)+" "+fmtCountTR(r.Count))
	}
	if more > 0 {
		parts = append(parts, fmt.Sprintf("+%d", more))
	}
	return strings.Join(parts, " · ")
}

// renderExceptionDetailTR — SAF: modele giden kanıt (≤ excDetailMaxBytes;
// sığmazsa stack çerçeveleri sondan düşer).
func renderExceptionDetailTR(d excDetail, rangeS int64) string {
	out := excDetailText(d, rangeS)
	for len(out) > excDetailMaxBytes && len(d.Frames) > 0 {
		d.Frames = d.Frames[:len(d.Frames)-1]
		if len(d.Frames) == 0 {
			d.StackNote = "stack çerçeveleri sığmadı"
		}
		out = excDetailText(d, rangeS)
	}
	return out
}

// excShareSlack — exception sayısı hatalı span toplamını bu kattan çok aşarsa iki
// sayı aynı hataları saymıyordur.
const excShareSlack = 1.1

// excErrShareTR — SAF: grubun servisin BÜTÜN hatalarındaki payı. "Exception'ların
// %100'ü" cümlesi "hataların nedeni bu" diye anlatılıyordu; hataların çoğu
// exception kaydı taşımıyordu.
func excErrShareTR(d excDetail) string {
	switch {
	case !d.ErrSpansRead:
		return ""
	case !d.ErrSpansKnown:
		return "Servisin toplam hatasına payı ölçülemedi; exception payını toplam hata payı diye sunma.\n"
	case d.ErrSpans == 0:
		return ""
	}
	if float64(d.Count) > excShareSlack*float64(d.ErrSpans) {
		return fmt.Sprintf("Servisin hatalı span toplamı %s, bu grubun exception sayısı %s: exception'ların bir kısmı hatalı sayılmayan span'lerde ya da aynı span'de birden çok kez kayıtlı. Toplam hatadaki payı hesaplanamaz; tek neden diye sunma.\n",
			fmtCountTR(d.ErrSpans), fmtCountTR(d.Count))
	}
	// Küçük taşma sayaçların farkıdır (5 dk kova / kesin pencere): tamamıdır.
	pct := min(100*float64(d.Count)/float64(d.ErrSpans), 100)
	out := fmt.Sprintf("Servisin hatalı span toplamı %s; bu grup toplam hatanın yaklaşık %%%s'i", fmtCountTR(d.ErrSpans), evalLFNum(pct))
	if pct < 50 {
		out += ", hataların ÇOĞU bu exception değil"
	}
	return out + ".\n"
}

func excDetailText(d excDetail, rangeS int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Exception detayı — %s · %s (son %s).\n", d.Service, truncateRunes(d.Type, 120), fmtAgoTR(rangeS))
	share := ""
	if d.ServiceTotal > 0 {
		pre := ""
		if d.TotalCapped {
			pre = "≥"
		}
		share = fmt.Sprintf(" — servisin exception toplamı %s%s, bu grup %%%s", pre, fmtCountTR(d.ServiceTotal), evalLFNum(100*float64(d.Count)/float64(d.ServiceTotal)))
	}
	fmt.Fprintf(&b, "Sayı: %s%s. Eğilim: %s.\n", fmtCountTR(d.Count), share, excTrendTR(d.Count, d.Prev, d.PrevKnown))
	b.WriteString(excErrShareTR(d))
	if d.FirstSeen > 0 && d.LastSeen > 0 {
		fmt.Fprintf(&b, "Pencerede ilk %s · son %s.\n", excISO(d.FirstSeen), excISO(d.LastSeen))
	}
	if len(d.Ops) > 0 {
		b.WriteString("Operasyonlar: " + excNamedTR(d.Ops, d.OpsMore) + ".\n")
	}
	switch {
	case len(d.Pods) > 0:
		b.WriteString("Podlar: " + excNamedTR(d.Pods, d.PodsMore))
		if d.NoPod > 0 {
			fmt.Fprintf(&b, " · pod bilgisi yok %s", fmtCountTR(d.NoPod))
		}
		b.WriteString(".\n")
	case d.NoPod > 0:
		b.WriteString("Podlar: span'ler pod bilgisi taşımıyor (pod kırılımı YOK).\n")
	}
	if d.CellsCapped {
		b.WriteString("Not: operasyon / pod sayıları en çok görülen 200 hücreden.\n")
	}
	if d.Message != "" {
		b.WriteString("Örnek mesaj: " + truncateRunes(strings.Join(strings.Fields(d.Message), " "), excDetailMsgRunes) + "\n")
	}
	switch {
	case len(d.Frames) > 0:
		head := "Stack (ilk uygulama çerçeveleri, örnek oluşum):"
		if d.FramesLibrary {
			head = "Stack (uygulama çerçevesi yok; fırladığı yer, kütüphane):"
		}
		b.WriteString(head + "\n")
		for _, f := range d.Frames {
			b.WriteString("- " + f + "\n")
		}
	case d.StackNote != "":
		b.WriteString("Stack: " + d.StackNote + ".\n")
	}
	if len(d.Traces) > 0 {
		b.WriteString("Örnek trace: " + strings.Join(d.Traces, ", ") + "\n")
	}
	for _, n := range d.Notes {
		b.WriteString("Not: " + n + "\n")
	}
	return strings.TrimSpace(b.String())
}

// lfExceptionDetail — top_errors exception=<ad>: okur, kanıtı kaydediciye
// yazar. Bilinmeyen ad → adlandırılmış argüman hatası (yakın adlarla). Servisin
// pencerede hiç grubu yoksa kanıt boş kalır (boş kanıt notu).
func (s *Server) lfExceptionDetail(ctx context.Context, cp *lfRecorder, route guidedRoute, name string, from, to time.Time) (bool, error) {
	rd := excDetailReadFn(s)
	if rd == nil {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, excDetailBudget)
	defer cancel()
	svc := route.Service
	n := emitGuidedStep(cp.emit, "exception_detail", fmt.Sprintf(`{"service":%s,"exception":%s}`, jsonStr(svc), jsonStr(name)))
	f := chstore.ExceptionFilter{Services: []string{svc}, GroupBy: "type-service", From: from, To: to, Limit: excDetailGroupLimit}
	exs, err := rd.GetExceptions(ctx, f)
	if err != nil {
		emitGuidedStepResult(cp.emit, n, "exception_detail", "", err)
		return false, err
	}
	if len(exs) == 0 {
		emitGuidedStepResult(cp.emit, n, "exception_detail", "", nil)
		return true, nil
	}
	i := excMatchGroup(exs, name)
	if i < 0 {
		emitGuidedStepResult(cp.emit, n, "exception_detail", "", nil)
		return false, lfBadArgs(fmt.Sprintf("exception=%q %s servisinde bu pencerede yok", name, svc),
			"yakın adlar: "+strings.Join(excCloseNames(exs, name, excDetailCloseNames), ", ")+
				" — adı breakdown=exceptions çıktısından aynen kopyala ya da range_s'i genişlet")
	}
	row := exs[i]
	d := excDetail{Service: svc, Type: row.Type, Message: row.Message, Count: row.Count, FirstSeen: row.FirstSeen, LastSeen: row.LastSeen,
		TotalCapped: len(exs) >= excDetailGroupLimit}
	for _, e := range exs {
		d.ServiceTotal += e.Count
	}
	if tid, _ := excSampleRef(row); tid != "" {
		d.Traces = []string{tid}
	}

	span := to.Sub(from)
	pf := f
	pf.From, pf.To = from.Add(-span), from
	if prev, perr := rd.GetExceptions(ctx, pf); perr == nil {
		d.PrevKnown = true
		if j := excMatchGroup(prev, row.Type); j >= 0 && prev[j].Type == row.Type {
			d.Prev = prev[j].Count
		}
	}

	if rr, ok := rd.(excErrSpanReader); ok {
		d.ErrSpansRead = true
		if red, rerr := rr.ServiceWindowRED(ctx, svc, from, to); rerr == nil {
			d.ErrSpans, d.ErrSpansKnown = red.Errors, true
		}
	}

	if cells, cerr := rd.ExceptionTypeBreakdown(ctx, svc, row.Type, from, to); cerr == nil {
		excApplyCells(&d, cells, len(cells) >= chstore.ExceptionTypeBreakdownLimit)
	} else {
		d.Notes = append(d.Notes, "operasyon / pod dağılımı okunamadı (ÖLÇÜLMEDİ)")
	}

	refs := excSampleRefs([]chstore.ExceptionRow{row})
	if len(refs) == 0 {
		d.StackNote = "örnek span işaretçisi yok"
	} else if stacks, serr := s.readServiceExcStacks(ctx, rd, svc, refs); serr != nil {
		d.StackNote = "okunamadı (zaman aşımı / okuma hatası; stack yok DEĞİL)"
	} else {
		st := stacks[chstore.ExceptionSampleKey(refs[0].TraceID, refs[0].SpanID)]
		d.Frames, d.FramesLibrary, _ = excStackExcerptN(st, excDetailFrames, excDetailFrameRunes, s.serviceExcAppPrefixes())
		if len(d.Frames) == 0 {
			d.StackNote = "örnek span'de stacktrace alanı boş"
		}
	}

	cp.text = renderExceptionDetailTR(d, int64(span.Seconds()))
	for _, tid := range d.Traces {
		cp.links = append(cp.links, guidedAnswerLink{Label: "Örnek trace · " + truncateRunes(excShortName(row.Type), 40), Href: excTraceHref(tid, "")})
	}
	emitGuidedStepResult(cp.emit, n, "exception_detail", cp.text, nil)
	return true, nil
}

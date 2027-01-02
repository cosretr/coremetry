package api

// chat_service_slow.go — "X neden yavaş" sorusunun düz cümleli okuması.
//
// Gerçek model turu (2027-01-01): soru iki kez araçsız, önceki cevabın
// tekrarıyla cevaplandı. Kök neden demetinin önüne artık üç ölçülmüş cümle
// gelir: en yavaş bir iki istek süreyi nerede geçirdi, servisin en yavaş
// veritabanı çağrısı hangisi. Hatalı span'lerin dağılımı (BubbleUp) bu soruda
// okunmaz: hata yoğunlaşması yavaşlığın nedeni değildir.
//
// Maliyet: servisin en yavaş span'inin trace'i (spanmetrics ön toplamı), bir trace
// listesi, en çok iki trace (süreç içi bellekli), bir veritabanı özeti = en çok slowReadsMax okuma, slowReadBudget süre, en çok
// son 24 saat.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/sourcestate"
)

const (
	slowTracesMax   = 2
	slowReadsMax    = 3 + slowTracesMax
	slowReadBudget  = 8 * time.Second
	slowDBMinCalls  = 3
	slowDBRows      = 5
	slowStmtRunes   = 120
	slowTargetRunes = 90
)

// slowTrace — bir yavaş isteğin servise düşen kısmı.
type slowTrace struct {
	Row   chstore.TraceRow
	OwnNs int64 // servisin giriş span'inin süresi
	Entry string
	Pick  drillPick // o kısmın içinde en çok süren adım
	Peer  peerRef
	Err   error
}

// serviceSubtree — SAF: servisin trace içindeki en uzun giriş span'i ve
// altındaki span'ler. Giriş = ebeveyni yok ya da başka serviste.
func serviceSubtree(spans []chstore.SpanRow, service string) (chstore.SpanRow, []chstore.SpanRow) {
	byID, kids := make(map[string]int, len(spans)), map[string][]int{}
	for i, sp := range spans {
		byID[sp.SpanID] = i
		if sp.ParentSpanID != "" && sp.ParentSpanID != sp.SpanID {
			kids[sp.ParentSpanID] = append(kids[sp.ParentSpanID], i)
		}
	}
	best := -1
	for i, sp := range spans {
		if !strings.EqualFold(sp.ServiceName, service) {
			continue
		}
		if p, ok := byID[sp.ParentSpanID]; ok && p != i && strings.EqualFold(spans[p].ServiceName, service) {
			continue
		}
		if best < 0 || spanDurNs(sp) > spanDurNs(spans[best]) {
			best = i
		}
	}
	if best < 0 {
		return chstore.SpanRow{}, nil
	}
	seen, queue := map[int]bool{best: true}, []int{best}
	out := make([]chstore.SpanRow, 0, len(spans))
	for len(queue) > 0 {
		i := queue[0]
		queue = queue[1:]
		sp := spans[i]
		if i == best {
			sp.ParentSpanID = ""
		}
		out = append(out, sp)
		for _, k := range kids[spans[i].SpanID] {
			if !seen[k] {
				seen[k] = true
				queue = append(queue, k)
			}
		}
	}
	return spans[best], out
}

// slowTraceOf — SAF: trace'in servise düşen kısmının baskın adımı.
func slowTraceOf(row chstore.TraceRow, spans []chstore.SpanRow, service string) slowTrace {
	out := slowTrace{Row: row}
	if row.DurationMs <= 0 && len(spans) > 0 { // örnek trace yalnız kimlikle gelir
		lo, hi := spans[0].StartTime, spans[0].EndTime
		for _, sp := range spans {
			lo, hi = min(lo, sp.StartTime), max(hi, sp.EndTime)
		}
		out.Row.DurationMs, out.Row.StartTime, out.Row.SpanCount = float64(hi-lo)/1e6, lo, uint64(len(spans))
		for _, sp := range spans {
			out.Row.HasError = out.Row.HasError || sp.StatusCode == "error"
		}
	}
	entry, sub := serviceSubtree(spans, service)
	if len(sub) == 0 {
		return out
	}
	out.OwnNs, out.Entry = spanDurNs(entry), entry.Name
	if out.Row.RootName == "" { // servis süzgeçli liste satırı gibi: servisin giriş span'i
		out.Row.RootName, out.Row.ServiceName = entry.Name, entry.ServiceName
	}
	out.Pick = dominantSpan(sub, chstore.BuildTraceAnalysis(sub, false))
	if out.Pick.OK {
		out.Peer = peerOf(out.Pick.Span)
	}
	return out
}

func slowMsTR(ms float64) string {
	switch {
	case ms >= 1000:
		return trDec(ms/1000, 2) + " sn"
	case ms < 10:
		return trDec(ms, 1) + " ms"
	}
	return trDec(ms, 0) + " ms"
}

// slowTraceLineTR — SAF: tek isteğin düz cümlesi.
func slowTraceLineTR(t slowTrace, service string) string {
	head := fmt.Sprintf("%s süren istek (trace %s)", slowMsTR(t.Row.DurationMs), t.Row.TraceID)
	if t.Row.DurationMs <= 0 {
		head = "En yavaş istek (trace " + t.Row.TraceID + ")"
	}
	if t.Err != nil {
		return head + ": adımları okunamadı (" + string(sourcestate.Classify(t.Err)) + "); nerede beklediği bilinmiyor."
	}
	if !t.Pick.OK {
		return head + ": adımları bulunamadı; nerede beklediği bilinmiyor."
	}
	own := float64(t.OwnNs) / 1e6
	var b strings.Builder
	b.WriteString(head)
	if t.Entry != "" {
		b.WriteString(", " + clipRunes(t.Entry, 80))
	}
	b.WriteString(": ")
	if own < 0.8*t.Row.DurationMs {
		fmt.Fprintf(&b, "%s servisindeki kısmı %s. ", service, slowMsTR(own))
	}
	sp := t.Pick.Span
	d := slowMsTR(float64(t.Pick.SelfNs) / 1e6)
	pct := fmt.Sprintf("%%%.0f", t.Pick.Share*100)
	switch k := strings.ToLower(sp.Kind); {
	case k == "client" || k == "producer":
		fmt.Fprintf(&b, "Sürenin en büyük parçası bir bekleme: %s, %s çağrısını %s bekledi (%s).", sp.ServiceName,
			clipRunes(drillCallLabel(sp.Name, t.Peer), slowTargetRunes), d, pct)
	case strings.EqualFold(sp.ServiceName, service):
		fmt.Fprintf(&b, "Sürenin en büyük parçası %s servisinin kendi işinde geçti: %s, %s (%s). Alt çağrı beklemesi değil.", service, clipRunes(sp.Name, 80), d, pct)
	default:
		fmt.Fprintf(&b, "Sürenin en büyük parçası çağrılan %s servisinin içinde geçti: %s, %s (%s).", sp.ServiceName, clipRunes(sp.Name, 80), d, pct)
	}
	return b.String()
}

// slowestDBRow — SAF: p95'e göre sıralı satırlardan tek seferlik olmayan ilki.
func slowestDBRow(rows []chstore.SlowQueryRow) (chstore.SlowQueryRow, bool) {
	for _, r := range rows {
		if r.Count >= slowDBMinCalls {
			return r, true
		}
	}
	if len(rows) > 0 {
		return rows[0], true
	}
	return chstore.SlowQueryRow{}, false
}

func slowDBLineTR(rows []chstore.SlowQueryRow, err error, service string) string {
	if err != nil {
		return "Servisin veritabanı çağrıları okunamadı (" + string(sourcestate.Classify(err)) + ")."
	}
	r, ok := slowestDBRow(rows)
	if !ok {
		return fmt.Sprintf("%s bu pencerede veritabanı çağrısı kaydetmemiş.", service)
	}
	where := strings.TrimSpace(r.DBSystem + " " + r.DBName)
	if where != "" {
		where = " (" + where + ")"
	}
	return fmt.Sprintf("Servisin en yavaş veritabanı çağrısı%s: `%s`. p95 %s, ortalama %s, %s çağrı.", where,
		strings.ReplaceAll(clipRunes(strings.Join(strings.Fields(r.Statement), " "), slowStmtRunes), "`", "'"), slowMsTR(r.P95Ms), slowMsTR(r.AvgMs), trThousands(uint64(max(r.Count, 0))))
}

const slowRuleTR = "KURAL: \"neden yavaş\" sorusunun cevabı bu satırlardır: önce sürenin nerede geçtiğini düz cümleyle söyle. Bunlar en yavaş örneklerdir, bütün isteklerin ortalaması değil. Hataların bir pod ya da sürümde yoğunlaşması yavaşlığın nedeni diye sunulmaz.\n"

// slowWindowTR — SAF: okunan pencere; geçmişte bittiyse saatleriyle.
func slowWindowTR(from, to, now time.Time, loc *time.Location) string {
	if now.Sub(to) <= pastWindowSlack {
		return "son " + fmtAgoTR(int64(to.Sub(from)/time.Second))
	}
	if loc == nil {
		loc = time.UTC
	}
	return clockLabel(from, to, loc)
}

// chatWindowLabel — turun saati ve dilimiyle slowWindowTR: kanıt metinleri
// geçmişte biten pencereyi "son 24 saat" diye yazmasın.
func chatWindowLabel(ctx context.Context) func(from, to time.Time) string {
	now, loc := chatClockNow(ctx, chatStateNow), chatLoc(ctx)
	return func(from, to time.Time) string { return slowWindowTR(from, to, now, loc) }
}

// slowServiceTextTR — SAF: okumanın tam metni. window: slowWindowTR.
func slowServiceTextTR(service, window string, traces []slowTrace, listErr error, db []chstore.SlowQueryRow, dbErr error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "SÜRE NEREDE GEÇTİ — %s, %s\n", service, window)
	switch {
	case listErr != nil && len(traces) > 0:
		b.WriteString("- Kanıt EKSİK: en yavaş istekler listesi okunamadı (" + string(sourcestate.Classify(listErr)) + "). Aşağıdaki tek örnek servisin kendi en yavaş isteğidir; daha yavaş ya da başka örnek olup olmadığı bilinmiyor, bunu söyle.\n")
	case listErr != nil:
		b.WriteString("- En yavaş istekler okunamadı (" + string(sourcestate.Classify(listErr)) + "); nerede beklediği bilinmiyor.\n")
	case len(traces) == 0:
		b.WriteString("- Bu pencerede servise ait istek kaydı (trace) yok.\n")
	}
	for _, t := range traces {
		b.WriteString("- " + slowTraceLineTR(t, service) + "\n")
	}
	b.WriteString("- " + slowDBLineTR(db, dbErr, service) + "\n")
	b.WriteString(slowRuleTR)
	return b.String()
}

// slowGapsTR — SAF: okumanın söylenmesi gereken eksikleri.
func slowGapsTR(service, env string, ownErr error) string {
	out := ""
	if ownErr != nil {
		out += "- Kanıt EKSİK: " + service + " servisinin kendi en yavaş isteği okunamadı (" + string(sourcestate.Classify(ownErr)) + "); yukarıdaki örnekler toplam süreye göre seçildi, süre başka serviste geçmiş olabilir.\n"
	}
	if env != "" {
		out += "- Veritabanı satırı bütün ortamları kapsar; yalnız " + env + " ortamının değildir.\n"
	}
	return out
}

// pickSlowTraces — SAF: önce servisin KENDİ en yavaş span'inin trace'i (own),
// sonra toplam süreye göre en yavaşlar. Yalnız toplam süre, zamanı başka
// serviste geçen istekleri seçiyordu.
func pickSlowTraces(own string, rows []chstore.TraceRow) []chstore.TraceRow {
	in := append([]chstore.TraceRow(nil), rows...)
	sort.SliceStable(in, func(i, j int) bool { return in[i].DurationMs > in[j].DurationMs })
	var out []chstore.TraceRow
	if own != "" {
		first := chstore.TraceRow{TraceID: own}
		for _, r := range in {
			if r.TraceID == own {
				first = r
			}
		}
		out = append(out, first)
	}
	for _, r := range in {
		if len(out) == slowTracesMax {
			break
		}
		if len(out) == 0 || r.TraceID != out[0].TraceID {
			out = append(out, r)
		}
	}
	return out
}

// slowReads — test dikişi (nil → gerçek okuma).
type slowReads struct {
	own   func(ctx context.Context, service string, from, to time.Time) (string, error)
	list  func(ctx context.Context, f chstore.TraceFilter) ([]chstore.TraceRow, error)
	spans func(ctx context.Context, id string) ([]chstore.SpanRow, error)
	db    func(ctx context.Context, from, to time.Time, service string) ([]chstore.SlowQueryRow, error)
}

var slowReadsSeam *slowReads

func (s *Server) slowServiceReads() slowReads {
	if slowReadsSeam != nil {
		return *slowReadsSeam
	}
	return slowReads{
		own: func(ctx context.Context, service string, from, to time.Time) (string, error) {
			ex, err := s.store.FindExemplarRollup(ctx, chstore.ExemplarReq{Service: service, From: from, To: to, Kind: chstore.ExemplarSlow})
			if err != nil || ex == nil {
				return "", err
			}
			return ex.TraceID, nil
		},
		list: func(ctx context.Context, f chstore.TraceFilter) ([]chstore.TraceRow, error) {
			rows, _, _, err := s.store.GetTraces(ctx, f)
			return rows, err
		},
		spans: func(ctx context.Context, id string) ([]chstore.SpanRow, error) {
			spans, _, err := s.resolveTraceSpans(ctx, id)
			return spans, err
		},
		db: func(ctx context.Context, from, to time.Time, service string) ([]chstore.SlowQueryRow, error) {
			p, err := s.store.GetDBStatements(ctx, from, to, "", "", service, "", slowDBRows, 0, chstore.DBStatementsSort{Key: "p95Ms", Desc: true})
			return p.Rows, err
		},
	}
}

// slowServiceEvidence — okuma + metin; en çok slowReadsMax okuma.
func (s *Server) slowServiceEvidence(ctx context.Context, emit func(string, any), service, env string, from, to time.Time) string {
	if d := time.Duration(guidedDrillMaxRangeS) * time.Second; to.Sub(from) > d {
		from = to.Add(-d)
	}
	rd := s.slowServiceReads()
	ctx, cancel := context.WithTimeout(ctx, slowReadBudget)
	defer cancel()
	args, _ := json.Marshal(map[string]any{"service": service, "sort": "duration", "limit": slowTracesMax})
	n := emitGuidedStep(emit, "slow_traces", withEnvArg(string(args), env))
	var (
		db              []chstore.SlowQueryRow
		dbErr, listErr  error
		rows            []chstore.TraceRow
		picked          []chstore.TraceRow
		traces          []slowTrace
		dbDone, readers sync.WaitGroup
	)
	dbDone.Add(1)
	go func() {
		defer dbDone.Done()
		db, dbErr = rd.db(ctx, from, to, service)
	}()
	own, ownErr := "", error(nil)
	if env == "" { // ön toplamda ortam boyutu yok
		own, ownErr = rd.own(ctx, service, from, to)
	}
	rows, listErr = rd.list(ctx, guidedTraceFilter(service, env, from, to))
	if listErr == nil || own != "" {
		picked = pickSlowTraces(own, rows)
		traces = make([]slowTrace, len(picked))
		for i, r := range picked {
			readers.Add(1)
			go func(i int, r chstore.TraceRow) {
				defer readers.Done()
				spans, err := rd.spans(ctx, r.TraceID)
				if err != nil {
					traces[i] = slowTrace{Row: r, Err: err}
					return
				}
				traces[i] = slowTraceOf(r, spans, service)
			}(i, r)
		}
		readers.Wait()
	}
	dbDone.Wait()
	text := slowServiceTextTR(service, slowWindowTR(from, to, time.Now(), viewerLocFrom(ctx)), traces, listErr, db, dbErr) + slowGapsTR(service, env, ownErr)
	stepErr := listErr
	if len(traces) > 0 { // kısmi okuma: eksik olduğu metinde yazılı
		stepErr = nil
	}
	emitGuidedStepResult(emit, n, "slow_traces", text, stepErr)
	shown := picked[:0:0]
	for _, t := range traces {
		if t.Row.DurationMs > 0 { // okunamayan örnek karta boş satır olarak girmez
			shown = append(shown, t.Row)
		}
	}
	if len(shown) > 0 {
		emit("trace_list", endpointTraceListPayload("en yavaş istekler", shown, from, to, "/traces?service="+url.QueryEscape(service)+"&sort=duration"))
	}
	return text
}

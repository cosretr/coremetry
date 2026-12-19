package api

// chat_error_rate_chart.go — 2026-12-19 (operatör isteği: "hata oranı
// artıyorsa CoSRE bunu cevapta grafik olarak göstersin").
//
// Deterministik `chart` bloğu (source "error_rate"): servis hata oranının
// sorulan pencerede 5 dk kova çizgisi + önceki eşit pencere (zamanı
// kaydırılmış, kesikli). Model YALNIZ metin yazar; blok sunucu verisinden.
//
// Tetik (modelin metninden DEĞİL): healthverdict.ErrorRising — iki pencerenin
// MV toplamlarından (Σhata / Σspan) cari ≥ baseline + ErrWarnPt. Düz / düşen /
// verisiz → blok yok. Cevap başına EN ÇOK bir grafik (errRateChartTurn).
//
// Kaynak: service_summary_5m (ortam verilip service_env_summary_5m pencereyi
// kapsıyorsa o) — S4 adı "hatalı span payı (4xx dahil)". VM 5xx serisi
// OKUNMAZ (demet okuduysa kendi grafiği zaten çizili; ikinci okuma yok).
// İki pencere okuması tek önbellek girdisinde (anahtar tüm girdileri özetler).

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/url"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/agent/blocks"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/healthverdict"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	errRateChartSource    = "error_rate"
	errRateChartStepS     = 300
	errRateChartMaxWindow = 24 * time.Hour
	errRateChartTTL       = 60 * time.Second
	// errRateChartEvidenceTR — modele tek satır: grafik var, anlatma.
	errRateChartEvidenceTR = "GRAFİK: %s için %s çizgisi (önceki pencere kesikli) cevabın altında sunucu verisiyle çizildi — grafiği anlatma, grafik bloğu yazma.\n"
	// errRateChartLoopNoteTR — döngü yolu: pencere span çevresi, sorulan pencere DEĞİL.
	errRateChartLoopNoteTR = "GRAFİK: %s için %s çizgisi (span çevresi ±%d dk; sorulan pencere değil; önceki eşit pencere kesikli) cevabın altında çizildi — grafiği anlatma, aynı seri için render_chart çağırma."
)

// errRatePoint — çizgi noktası (time = unix ns, value = yüzde).
type errRatePoint struct {
	Time  int64   `json:"time"`
	Value float64 `json:"value"`
}

// errRateChartPayload — `chart` bloğunun gövdesi (FE CosreChartSpecLike;
// source "error_rate" → CosreErrorRateChart, veri gömülü, istemci okuma yapmaz).
type errRateChartPayload struct {
	Source  string `json:"source"`
	Service string `json:"service"`
	Agg     string `json:"agg"`
	Env     string `json:"env,omitempty"`
	FromNs  int64  `json:"fromNs"`
	ToNs    int64  `json:"toNs"`
	StepS   int64  `json:"stepS"`
	// Points — cari pencere; Baseline — önceki pencere, cari pencereye kaydırılmış.
	Points   []errRatePoint `json:"points"`
	Baseline []errRatePoint `json:"baseline"`
	// Current / BaselineValue — pencere düzeyi oran (Σhata / Σspan, %); DeltaPt puan.
	Current       float64 `json:"current"`
	BaselineValue float64 `json:"baselineValue"`
	DeltaPt       float64 `json:"deltaPt"`
	Href          string  `json:"href"`
	// AllEnvs — ortam soruldu ama UYGULANMADI (hükümle aynı kapsam: tüm ortamlar).
	AllEnvs bool `json:"allEnvs,omitempty"`
	// SpanHalfS — döngü yolu: pencere bir span'in çevresi (±s), sorulan pencere değil.
	SpanHalfS int64 `json:"spanHalfS,omitempty"`
	// Unequal — kıyas penceresinin boyu cari pencereden farklı (kesikli çizgi
	// cari pencerenin sonunda kırpılır; oranlar pencerenin tamamından).
	Unequal bool `json:"unequal,omitempty"`
}

// errRateWindows — cari pencere + kıyas penceresi (+ grafik kapsamı).
type errRateWindows struct {
	CurFrom, CurTo, BaseFrom, BaseTo time.Time
	// SpanHalfS — >0: döngü yolu, pencere span çevresi (etiket için).
	SpanHalfS int64
}

// errRateScope — grafiğin ortam kapsamı, ÜSTÜNDEKİ hükümle aynı: Env okumaya
// verilen ortam ("" = tüm ortamlar; hükmün okuması ortam-körse burada da ""),
// Asked = kullanıcının sorduğu ortam (uygulanmadıysa grafik "tüm ortamlar" der).
type errRateScope struct {
	Env, Asked string
}

// priorErrRateWindows — SAF: [from, to) + chstore.PriorWindow (hükmün baseline'ı).
func priorErrRateWindows(from, to time.Time) *errRateWindows {
	bf, bt := chstore.PriorWindow(from, to)
	return &errRateWindows{CurFrom: from, CurTo: to, BaseFrom: bf, BaseTo: bt}
}

// compareErrRateWindows — SAF: pencere kıyası; geç başlayan cari, erken olan kıyas.
func compareErrRateWindows(wins []absWindow) *errRateWindows {
	if len(wins) != 2 {
		return nil
	}
	ws := append([]absWindow(nil), wins...)
	sort.SliceStable(ws, func(i, j int) bool { return ws[i].From.Before(ws[j].From) })
	return &errRateWindows{CurFrom: ws[1].From, CurTo: ws[1].To, BaseFrom: ws[0].From, BaseTo: ws[0].To}
}

// valid — SAF: iki pencere dolu, boyları ≤ errRateChartMaxWindow (okuma sınırı).
func (w errRateWindows) valid() bool {
	ok := func(a, b time.Time) bool { return !a.IsZero() && b.After(a) && b.Sub(a) <= errRateChartMaxWindow }
	return ok(w.CurFrom, w.CurTo) && ok(w.BaseFrom, w.BaseTo)
}

// errRateChartKey — SAF: TÜM girdiler tek FNV özetinde (NUL ayraçlı); zamanlar
// dakikaya yuvarlanır (önbellek isabeti), adım da anahtarda.
func errRateChartKey(service, env string, w errRateWindows, stepS int64) string {
	h := fnv.New64a()
	parts := []string{service, env,
		fmt.Sprint(w.CurFrom.Unix() / 60), fmt.Sprint(w.CurTo.Unix() / 60),
		fmt.Sprint(w.BaseFrom.Unix() / 60), fmt.Sprint(w.BaseTo.Unix() / 60),
		fmt.Sprint(stepS)}
	for _, p := range parts {
		_, _ = h.Write([]byte(p))
		_, _ = h.Write([]byte{0})
	}
	return fmt.Sprintf("cosre:errratechart:v1:%x", h.Sum64())
}

// errRateBuckets — önbelleğe yazılan okuma (Env = UYGULANAN ortam, "" = tümü).
type errRateBuckets struct {
	Env  string                `json:"env"`
	Cur  []chstore.ErrorBucket `json:"cur"`
	Base []chstore.ErrorBucket `json:"base"`
}

// errRateBucketReader — *chstore.Store (testte sahte).
type errRateBucketReader interface {
	ServiceErrorBuckets5m(ctx context.Context, service, env string, from, to time.Time) ([]chstore.ErrorBucket, error)
	EnvSummaryCovers(ctx context.Context, from time.Time) bool
}

// readErrRateBuckets — iki pencere; ortam yalnız MV iki pencereyi de kapsıyorsa
// (pencere kıyası demetinin kuralı). env "" → tüm ortamlar.
func readErrRateBuckets(ctx context.Context, rd errRateBucketReader, service, env string, w errRateWindows) (errRateBuckets, error) {
	e := ""
	if env != "" && rd.EnvSummaryCovers(ctx, w.BaseFrom) {
		e = env
	}
	cur, err := rd.ServiceErrorBuckets5m(ctx, service, e, w.CurFrom, w.CurTo)
	if err != nil {
		return errRateBuckets{}, err
	}
	base, err := rd.ServiceErrorBuckets5m(ctx, service, e, w.BaseFrom, w.BaseTo)
	if err != nil {
		return errRateBuckets{}, err
	}
	return errRateBuckets{Env: e, Cur: cur, Base: base}, nil
}

// bucketsRED — SAF: kovaların pencere RED'i (ServiceWindowRED'in bölmesi).
func bucketsRED(bs []chstore.ErrorBucket) healthverdict.RED {
	var r healthverdict.RED
	var errs uint64
	for _, b := range bs {
		r.Spans += b.Spans
		errs += b.Errors
	}
	if r.Spans > 0 {
		r.ErrorRate = float64(errs) / float64(r.Spans) * 100
	}
	return r
}

// bucketPoints — SAF: kova → nokta (span'siz kova düşer; shift = ns kaydırma;
// limitNs > 0 → kaydırılmış zamanı limitNs ve sonrası olan nokta kırpılır).
func bucketPoints(bs []chstore.ErrorBucket, shift, limitNs int64) []errRatePoint {
	out := make([]errRatePoint, 0, len(bs))
	for _, b := range bs {
		t := b.T*int64(time.Second) + shift
		if b.Spans == 0 || (limitNs > 0 && t >= limitNs) {
			continue
		}
		out = append(out, errRatePoint{Time: t, Value: float64(b.Errors) / float64(b.Spans) * 100})
	}
	return out
}

// buildErrRateChart — SAF: tetik + yük. Artış yoksa (düz / düşen / veri yok) false.
func buildErrRateChart(service string, w errRateWindows, asked string, d errRateBuckets) (errRateChartPayload, bool) {
	cur, base := bucketsRED(d.Cur), bucketsRED(d.Base)
	if service == "" || !healthverdict.ErrorRising(cur, base) {
		return errRateChartPayload{}, false
	}
	shift := chstore.AlignBucketStart(w.CurFrom).Sub(chstore.AlignBucketStart(w.BaseFrom)).Nanoseconds()
	path := "/service?name=" + url.QueryEscape(service)
	if d.Env != "" {
		path += "&env=" + url.QueryEscape(d.Env)
	}
	diff := w.CurTo.Sub(w.CurFrom) - w.BaseTo.Sub(w.BaseFrom)
	return errRateChartPayload{
		Source: errRateChartSource, Service: service, Agg: "error_rate", Env: d.Env,
		FromNs: w.CurFrom.UnixNano(), ToNs: w.CurTo.UnixNano(), StepS: errRateChartStepS,
		Points: bucketPoints(d.Cur, 0, 0), Baseline: bucketPoints(d.Base, shift, w.CurTo.UnixNano()),
		Current: cur.ErrorRate, BaselineValue: base.ErrorRate, DeltaPt: cur.ErrorRate - base.ErrorRate,
		Href:    linkWindowBetween(w.CurFrom, w.CurTo).apply(path),
		AllEnvs: asked != "" && d.Env == "", SpanHalfS: w.SpanHalfS,
		Unequal: diff >= errRateChartStepS*time.Second || -diff >= errRateChartStepS*time.Second,
	}, true
}

// errRateChartTurn — cevap başına tek grafik (döngü-önce araçları eşzamanlı).
type errRateChartTurn struct{ done atomic.Bool }

type errRateChartTurnKey struct{}

// withErrRateChartTurn — turun bekçisi (chat işleyicisi kurar).
func withErrRateChartTurn(ctx context.Context) context.Context {
	return context.WithValue(ctx, errRateChartTurnKey{}, &errRateChartTurn{})
}

// claimErrRateChart — ilk çağrı true; bekçisiz bağlam (tek atış yollar) her zaman true.
func claimErrRateChart(ctx context.Context) bool {
	t, _ := ctx.Value(errRateChartTurnKey{}).(*errRateChartTurn)
	return t == nil || t.done.CompareAndSwap(false, true)
}

// errRateChart — önbellekli okuma + tetik.
func (s *Server) errRateChart(ctx context.Context, service string, sc errRateScope, w errRateWindows) (errRateChartPayload, bool) {
	if s == nil || s.store == nil || service == "" || !w.valid() {
		return errRateChartPayload{}, false
	}
	key := errRateChartKey(service, sc.Env, w, errRateChartStepS)
	raw, _, err := s.cachedJSON(ctx, key, errRateChartTTL, false, func(ctx context.Context) (any, error) {
		return readErrRateBuckets(ctx, s.store, service, sc.Env, w)
	})
	if err != nil {
		return errRateChartPayload{}, false
	}
	var d errRateBuckets
	if json.Unmarshal(raw, &d) != nil {
		return errRateChartPayload{}, false
	}
	return buildErrRateChart(service, w, sc.Asked, d)
}

// emitErrRateChart — artış varsa bloğu yayınlar (withBlockSeq `ev_block` →
// `block{type:"chart"}`) ve kanıta eklenecek tek satırı döner; yoksa "".
func (s *Server) emitErrRateChart(ctx context.Context, emit func(string, any), service string, sc errRateScope, w *errRateWindows) string {
	if w == nil {
		return ""
	}
	p, ok := s.errRateChart(ctx, service, sc, *w)
	if !ok || !claimErrRateChart(ctx) {
		return ""
	}
	emit("ev_block", mcptools.EvidenceBlock{Type: blocks.TypeChart, Payload: p})
	if w.SpanHalfS > 0 {
		return fmt.Sprintf(errRateChartLoopNoteTR, service, mcptools.ErrNameSpanTR, (w.SpanHalfS+59)/60)
	}
	return fmt.Sprintf(errRateChartEvidenceTR, service, mcptools.ErrNameSpanTR)
}

// errRateChartSeenKey — SAF: render_chart'ın chartSeen anahtarıyla AYNI biçim
// (chatChartBlock: service, operation, agg, groupBy) — servis hata oranı serisi.
func errRateChartSeenKey(service string) string {
	return service + "\x00\x00error_rate\x00"
}

// loopErrRateChartStep — SAF çekirdek (döngü kablosu): get_metrics_for_span
// sonucu → produce (grafik + model notu). Aynı seri bu turda çizildiyse
// (render_chart ya da önceki çağrı) çizilmez; çizilirse anahtar işaretlenir
// ki sonraki render_chart aynı seriyi ikinci kez çizmesin. Dönen not araç
// sonucuna eklenir (annotateErrRateChart); "" = grafik yok.
func loopErrRateChartStep(tool, content string, isErr bool, chartSeen map[string]bool, produce func(service string, w *errRateWindows) string) string {
	if tool != "get_metrics_for_span" || isErr {
		return ""
	}
	svc, w, ok := errRateWindowsFromREDTool(content)
	if !ok || chartSeen[errRateChartSeenKey(svc)] {
		return ""
	}
	note := produce(svc, w)
	if note != "" {
		chartSeen[errRateChartSeenKey(svc)] = true
	}
	return note
}

// annotateErrRateChart — SAF: modele giden JSON araç sonucunun başına
// "chart_note" alanı (annotateEnvBlind kalıbı). JSON nesnesi değilse aynen.
func annotateErrRateChart(content, note string) string {
	t := strings.TrimSpace(content)
	if note == "" || !strings.HasPrefix(t, "{") || !strings.HasSuffix(t, "}") {
		return content
	}
	n, _ := json.Marshal(note)
	rest := strings.TrimSpace(t[1:])
	if rest == "}" {
		return `{"chart_note":` + string(n) + `}`
	}
	return `{"chart_note":` + string(n) + `,` + rest
}

// errRateWindowsFromREDTool — SAF: get_metrics_for_span sonucu (servis RED
// serisi) → servis + pencere (kıyas = PriorWindow). Biçimsiz → false.
func errRateWindowsFromREDTool(content string) (string, *errRateWindows, bool) {
	var v struct {
		Service string `json:"service"`
		FromNs  int64  `json:"from_ns"`
		ToNs    int64  `json:"to_ns"`
		WindowS int64  `json:"window_s"`
	}
	if json.Unmarshal([]byte(content), &v) != nil || v.Service == "" || v.FromNs <= 0 || v.ToNs <= v.FromNs {
		return "", nil, false
	}
	w := priorErrRateWindows(time.Unix(0, v.FromNs), time.Unix(0, v.ToNs))
	w.SpanHalfS = v.WindowS
	if w.SpanHalfS <= 0 {
		w.SpanHalfS = (v.ToNs - v.FromNs) / 2 / int64(time.Second)
	}
	return v.Service, w, true
}

// appendErrRateChart — SAF kablo (guidedBundle): demet başarılı, kanıt dolu,
// rota netleştirme istemiyor ve aday pencere varsa grafiği dene; notu kanıtın
// SONUNA ekle.
func appendErrRateChart(evidence string, err error, w *errRateWindows, route guidedRoute, produce func() string) string {
	if err != nil || w == nil || route.DirectAnswer != "" || evidence == "" {
		return evidence
	}
	return evidence + produce()
}

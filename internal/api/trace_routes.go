package api

// trace_routes.go — v0.10.275 (trace view Dilim 1b): GET /api/traces/{id}
// api.go'dan buraya TAŞINDI (route_registry.go defteri, init kaydı; api.go
// kısaldı). Yanıta `analysis` (chstore.TraceAnalysis) eklendi —
// docs/audit/trace-view.md §4: ağaç iki kez istemcide kuruluyor ve iki
// farklı öz-süre tanımı yaşıyordu; tek kaynak burada. Alan EKLEME, sürüm
// DEĞİL: eski istemci alanı yok sayar; cache anahtarı v3.
//
// v0.10.671 — gövde traceDetailPayload'a ayrıldı: /api/traces/{id}/bundle
// (trace_bundle.go, kiosk modu) aynı span çözümlemesini + analysis'i
// kullanır. İki uç tek gövdeyi paylaşır; bu ucun tel şekli ve cache
// anahtarı AYNEN.

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/servertiming"
)

// traceTimingAnalysis — Server-Timing adı: kimlik damgası + tel dönüşümü +
// ağaç analizi + başlık kodları (CH okuması sonrası, JSON öncesi Go işi).
const traceTimingAnalysis = "analysis"

func init() { registerRoutesExtra("trace", (*Server).registerTraceRoutes) }

func (s *Server) registerTraceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/traces/{id}", s.getTrace)
}

func (s *Server) getTrace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		http.Error(w, "trace id required", http.StatusBadRequest)
		return
	}
	// 30s cache. A trace is immutable once stored, but a
	// just-flipped Tempo backend setting should rescue stale
	// "not found" entries within a short window — hence the
	// short TTL. `source` distinguishes CH-resident vs Tempo-
	// fallback so the frontend can banner-tag the result.
	// v0.10.275 — analysis alanı eklendi; eski gövde yeni FE'ye servis edilmesin.
	// v0.10.1525 — v4: DB span'leri Databases kimliğiyle damgalı (dbInstance /
	// dbName / dbStmtHash); v3 gövdesi linksiz span'ler servis ederdi.
	// v0.10.2525 — v5: gövdede headerCodes (başlık çipleri sunucuda seçilir);
	// v4 gövdesi alansız olurdu ve çipler boş çizilirdi.
	// v0.10.2544 — v6: çok büyük trace kısmi (partial künyesi + analysis.totals);
	// v5 gövdesi kısmi trace'i bilmezdi.
	// v0.10.2546 — v7: kaynak öznitelikleri tekilleştirildi (resources + resIdx).
	// v0.10.2548 — v8: kısmi künyede dilim (partial.page); `cursor` (yalnız
	// kısmi trace'te önyüz gönderir) anahtarda — küçük trace'in isteği aynı.
	var cur *chstore.TraceCursor
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		c, err := chstore.ParseTraceCursor(raw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		cur = &c
	}
	key := traceDetailKey(id, cur)
	// v0.10.2546 — Server-Timing (pencere / toplam / dar / geniş / analiz /
	// json) + kısmi trace'te adım süreleri tek log satırında.
	r = withServerTiming(r)
	start := time.Now()
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		out, _, err := s.traceDetailPayloadCursor(ctx, id, time.Time{}, cur)
		return out, err
	})
	logTraceTimings(r.Context(), id, time.Since(start))
}

// traceDetailKey — SAF: id + imleç (girdinin tamamı; imleç doğrulanmış biçim).
func traceDetailKey(id string, cur *chstore.TraceCursor) string {
	if cur == nil {
		return "trace:v8:" + id
	}
	return "trace:v8:" + id + ":c=" + cur.String()
}

// logTraceTimings — kaydedicide kısmi okuma adımı varsa (bu istek kısmi
// trace'i GERÇEKTEN okudu; önbellek isabeti değil) tek satır:
// `[trace] <id> kısmi yanıt adımları: window=…ms totals=…ms … total=…ms`.
func logTraceTimings(ctx context.Context, id string, total time.Duration) {
	rec := servertiming.From(ctx)
	if rec == nil {
		return
	}
	d := rec.Durations()
	if _, partial := d[chstore.TraceTimingNarrow]; !partial {
		return
	}
	log.Printf("[trace] %s kısmi yanıt adımları: %s total=%dms", id, servertiming.FormatMs(d), total.Milliseconds())
}

// traceDetailResolution — v0.10.2201: trace DETAY çözümünün sonucu. Sayfa
// (GET /api/traces/{id}, bundle) ve CoSRE açıklama turu (buildTraceExplainInput)
// AYNI çözümü kullanır.
//
// Operator-reported (prod, 7 gün): "Bu trace'i açıkla" turlarının 43'ü
// "bulunamadı" ile bitti — trace ekranda AÇIKKEN. Sayfa Distributed okuma 0
// span döndüğünde MV stub'ından pencereyi alıp TÜM replikalardan okuyor
// (v0.10.810 replika ıraksaması yedeği); açıklama yalnız resolveTraceSpans
// çağırıyordu → aynı trace sayfada var, açıklamada yok.
type traceDetailResolution struct {
	Spans  []chstore.SpanRow
	Source string
	// Partial — v0.10.2544: çok büyük trace kısmi okundu (nil = tam).
	Partial *chstore.TraceDetailPartial
	// Stub — span okunamadı ama MV trace'i biliyor (StubReason dolu).
	Stub       *chstore.TraceAggregateStub
	StubReason string // "" | traceStubReplicaMiss | traceStubAgedOut
}

const (
	traceStubReplicaMiss = "replica_miss"
	traceStubAgedOut     = "aged_out"
)

// traceDetailDeps — çözümün dört okuması. Prod'da Server'ın kendisi;
// testte traceDetailDepsSeam ("sayfa bulur, açıklama bulamaz" yeniden üretimi).
type traceDetailDeps struct {
	Primary     func(ctx context.Context, id string, hint time.Time) (chstore.TraceRead, string, error)
	Stub        func(ctx context.Context, id string) (chstore.TraceAggregateStub, bool)
	AgedOut     func(ctx context.Context, startNs int64) bool
	AllReplicas func(ctx context.Context, id string, stub chstore.TraceAggregateStub) (chstore.TraceRead, error)
	// Page — v0.10.2548: imleçli okuma (yalnız CH; Tempo kırpmasında gezinme yok).
	Page func(ctx context.Context, id string, cur chstore.TraceCursor) (chstore.TraceRead, error)
}

// traceDetailDepsSeam — TEST DİKİŞİ (prod'da nil).
var traceDetailDepsSeam func() traceDetailDeps

func (s *Server) traceDetailDeps() traceDetailDeps {
	if traceDetailDepsSeam != nil {
		return traceDetailDepsSeam()
	}
	return traceDetailDeps{
		Primary: func(ctx context.Context, id string, hint time.Time) (chstore.TraceRead, string, error) {
			return s.resolveTraceReadNear(ctx, id, hint)
		},
		Stub:        s.store.GetTraceAggregateStub,
		AgedOut:     s.traceAgedOut,
		AllReplicas: s.store.GetTraceAllReplicasRead, // v0.10.2544 — kısmi kip
		Page:        s.store.GetTracePage,            // v0.10.2548 — dilim
	}
}

// resolveTraceDetail — sayfanın ve açıklamanın ORTAK trace çözümü:
// Tempo → CH (resolveTraceSpansNear, ipucu ilk pencere) → 0 span ise MV
// stub → TTL içindeyse tüm replikalar → yoksa dürüst stub nedeni.
func (s *Server) resolveTraceDetail(ctx context.Context, id string, hint time.Time) (traceDetailResolution, error) {
	return resolveTraceDetailWith(ctx, s.traceDetailDeps(), id, hint)
}

func resolveTraceDetailWith(ctx context.Context, d traceDetailDeps, id string, hint time.Time) (traceDetailResolution, error) {
	// v0.9.632 — çözümleme TEK yerde (trace_resolve.go) ve sırası
	// operatör kararıyla ÖNCE TEMPO; Tempo yapılandırılmamışsa / bütçeyi
	// aşarsa / bulamazsa ClickHouse'a düşülür.
	read, src, err := d.Primary(ctx, id, hint)
	if err != nil {
		return traceDetailResolution{}, err
	}
	if len(read.Spans) > 0 {
		return traceDetailResolution{Spans: read.Spans, Source: src, Partial: read.Partial}, nil
	}
	// v0.6.34 — trace_summary_5m'in TTL'i ham spans'tan uzun: MV trace'i
	// biliyorsa dürüst "aged out" künyesi. v0.10.810 — TTL içindeyse
	// replika ıraksaması: tüm replikalardan yedek okuma.
	stub, ok := d.Stub(ctx, id)
	if !ok {
		return traceDetailResolution{Source: traceSourceCH}, nil
	}
	if d.AgedOut(ctx, stub.StartTimeNs) {
		return traceDetailResolution{Stub: &stub, StubReason: traceStubAgedOut}, nil
	}
	rr, rerr := d.AllReplicas(ctx, id, stub)
	if rerr == nil && len(rr.Spans) > 0 {
		log.Printf("[trace] %s: Distributed okuma 0 span, tüm replikalardan %d span — replika ıraksaması (Admin → Replika tutarlılığı)", id, len(rr.Spans))
		return traceDetailResolution{Spans: rr.Spans, Source: traceSourceAllReplicas, Partial: rr.Partial}, nil
	}
	if rerr != nil {
		log.Printf("[trace] %s: tüm-replika yedek okuması başarısız: %v", id, rerr)
	}
	return traceDetailResolution{Stub: &stub, StubReason: traceStubReplicaMiss}, nil
}

// traceDetailPayload — GET /api/traces/{id} gövdesi (v0.10.671'de ayrıldı;
// trace_bundle.go da çağırır). Dönen span dilimi bundle'ın log penceresini
// kurmak için; map istemciye giden gövdenin kendisi. v0.10.1889 — `hint`
// (sıfır = yok): bundle'ın log zamanı ipucu, yalnız CH pencere aramasını
// hızlandırır. v0.10.2201 — çözüm resolveTraceDetail'de (açıklamayla ortak).
func (s *Server) traceDetailPayload(ctx context.Context, id string, hint time.Time) (map[string]any, []chstore.SpanRow, error) {
	return s.traceDetailPayloadCursor(ctx, id, hint, nil)
}

// traceDetailPayloadCursor — v0.10.2548: imleçli dilim (cur nil = bugünkü
// çözüm, bayt aynı). İmleçli okuma doğrudan CH'den (Tempo-önce yok); dilim
// boşsa (son sayfanın ötesi) gövde yine künyeyi taşır.
func (s *Server) traceDetailPayloadCursor(ctx context.Context, id string, hint time.Time, cur *chstore.TraceCursor) (map[string]any, []chstore.SpanRow, error) {
	d := s.traceDetailDeps()
	var res traceDetailResolution
	var err error
	if cur != nil && d.Page != nil {
		var read chstore.TraceRead
		read, err = d.Page(ctx, id, *cur)
		res = traceDetailResolution{Spans: read.Spans, Source: traceSourceCH, Partial: read.Partial}
	} else {
		res, err = resolveTraceDetailWith(ctx, d, id, hint)
	}
	if err != nil {
		return nil, nil, err
	}
	if spans, src := res.Spans, res.Source; len(spans) > 0 || res.Partial != nil {
		// v0.10.1525 — DB span → Databases / ifade detayı linkleri için kimlik
		// sunucuda, MV kurallarıyla (chstore/db_span_identity.go).
		at := time.Now()
		chstore.StampDBSpanIdentity(spans)
		out := map[string]any{"traceId": id, "source": src}
		setTraceWireSpans(out, spans) // v0.10.2546 — kaynak öznitelikleri tekil (trace_wire.go)
		if src == traceSourceAllReplicas {
			out["replicaMiss"] = true
		}
		// v0.9.457 (dürüstlük A2) — 50k tavanına çarpan trace "tam"
		// diye render ediliyordu; tavan dolunca söyle, gerçek span sayısı
		// MV stub'ından (best-effort). Tavan yalnız ClickHouse yolunda.
		capped := src == traceSourceCH && res.Partial == nil && len(spans) >= chstore.TraceFullReadMax
		if capped {
			out["spanCapped"] = true
			if stub, ok := d.Stub(ctx, id); ok {
				out["spanTotal"] = stub.SpanCount
			}
		}
		// v0.10.2544 — kısmi trace: künye + bayrak (bundle truncated.spans ve
		// FE dürüstlük çipi spanCapped'i okur). Toplamlar MV'den.
		if p := res.Partial; p != nil {
			capped = true
			out["partial"] = p
			out["spanCapped"] = true
			if p.Total > 0 {
				out["spanTotal"] = p.Total
			}
		}
		// v0.10.275 (Dilim 1b) — ağaç + kritik yol + öz süre + servis özeti Go'da.
		an := chstore.BuildTraceAnalysis(spans, capped)
		if res.Partial != nil {
			an.Totals = res.Partial.Totals // kırpılmış kümeden HESAPLANMAZ
		}
		out["analysis"] = an
		out["headerCodes"] = buildTraceHeaderCodes(spans) // v0.10.2525
		servertiming.Add(ctx, traceTimingAnalysis, time.Since(at))
		return out, spans, nil
	}
	if res.Stub != nil {
		return map[string]any{"traceId": id, "spans": []any{}, "source": "mv_only", "stub": *res.Stub, "stubReason": res.StubReason}, nil, nil
	}
	return map[string]any{"traceId": id, "spans": []chstore.SpanRow{}, "source": "clickhouse"}, nil, nil
}

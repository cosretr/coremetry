package api

// dashboards_data.go — v0.10.146 (perf bütçesi P5: bundle 1.6 MB / 12 panel,
// cache'siz).
//
// POST /api/dashboards/data api.go'dan buraya taşındı (api.go BÜYÜMEYECEK
// kuralı; rota kaydı orada tek satır). Değişenler:
//
//   - Panel-başı cache. Tekil /api/spans/metric ve /api/metrics/query 30 s
//     SWR cache'liyken bundle CACHE'SİZDİ: auto-refresh tick'i (v0.9.779)
//     ve ikinci operatör her seferinde CH'ye iniyordu. Her slot
//     dashPanelKey (saf, TÜM girdileri hash'ler; pencere 30 s kovaya
//     oturur çünkü FE her tick'te from/to'yu yeniden hesaplar) ile
//     cachedJSON'dan (serveCached çekirdeği) geçer; TTL tekil uçla aynı.
//   - Hata slot'u CACHE'LENMEZ: CH timeout'u bir paneli 30 s (SWR ile 90 s)
//     boyunca hatada dondurmasın; bir sonraki tick yeniden dener.
//   - Boş sonuç `"series": []` (eskiden omitempty ile düşerdi): FE
//     `series === undefined`'ı "henüz bundle'lanmadı → kendi fetch'ini yap"
//     sayıyor (PanelDataOverride) — boş panel bundle'a rağmen bir kez daha
//     sorguluyordu.
//
// v0.10.147 — top-N (chstore.DashboardTopN=16) + KUYRUK ÖN-TOPLAMI. v0.10.146'da
// tail'siz top-N reddedilmişti: dashboard'ın "others" katlaması (foldTopN,
// v0.9.946) kuyruğu tam seriden toplar, kırpılmış girdiyle kuyruk kütlesi
// sessizce kaybolurdu. Şimdi sunucu kırpılan serilerin zaman-başı ham
// sum/count'unu (tail) yollar; FE kendi kuyruğuna ekler → others çizgisi ve
// notu TAM seriyle katlamaya eşit (eşdeğerlik testi chstore'da). Gövde:
// 95 seri → 16 + tail (≈%80 küçülme, ölçüm budget doc P5).
//
// Request body:
//
//	{ "from": <unix ns>, "to": <unix ns>,
//	  "requests": [
//	    { "id": "p1", "type": "metric",
//	      "name": "...", "service": "...", "agg": "...",
//	      "groupBy": [...], "step": 60 },
//	    { "id": "p2", "type": "spanMetric",
//	      "agg": "p99", "field": "duration_ms",
//	      "filters": "<json>", "dsl": "...",
//	      "groupBy": [...], "step": 60 },
//	  ] }
//
// Response:
//
//	{ "p1": { "series": [...] },
//	  "p2": { "series": [], "error": "..." } }

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// dashPanelTTL — tekil /api/spans/metric ve /api/metrics/query ile aynı
// (30 s). Farklı bir TTL, aynı panelin iki yoldan farklı tazelikte
// görünmesi demek olurdu.
const dashPanelTTL = 30 * time.Second

// Seri tavanı chstore.DashboardTopN (16) — gerekçesi ve eşdeğerlik testi orada.

// bundleReq — bundle gövdesindeki tek panel isteği. Adlandırıldı çünkü
// dashPanelKey (saf) ve bundleSlot onu paylaşıyor.
type bundleReq struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// metric
	Name    string `json:"name"`
	Service string `json:"service"`
	// shared
	Agg     string   `json:"agg"`
	Field   string   `json:"field"`
	GroupBy []string `json:"groupBy"`
	Step    int      `json:"step"`
	// span metric
	Filters json.RawMessage `json:"filters"`
	DSL     string          `json:"dsl"`
	// v0.10.186 — gövde düzeyi opt-in'in slot'a kopyası (anahtara srcTag ile girer; JSON'a girmez).
	Enc string `json:"-"`
	// v0.10.1838 — sunucu tarafı top-N (metric_topn.go), yalnız metric dalı.
	// Limit 0 = kapalı (anahtar bayt-aynı).
	Limit int    `json:"limit,omitempty"`
	Rank  string `json:"rank,omitempty"`
	// v0.10.2003 (Dashboards Faz 3 dilim 3.6) — bundle'a promql slotu ve
	// slot başına pencere. Query: MetricsQL / PromQL metni (değişkenler FE'de
	// genişletilmiş). MaxDataPoints: panelin piksel bütçesi (VM adımı
	// ceil(aralık/mdp)); tekil /promql ile aynı 0..4000 kelepçesi. From/To
	// (unix ns, ikisi birlikte): stat / gauge'un iki kat penceresi gibi
	// gövdeden farklı pencere. Hepsi yalnız doluyken anahtara girer (eski
	// slotların anahtarı bayt-aynı).
	Query         string `json:"query,omitempty"`
	MaxDataPoints int    `json:"maxDataPoints,omitempty"`
	From          int64  `json:"from,omitempty"`
	To            int64  `json:"to,omitempty"`
}

// window — SAF: slotun penceresi; geçerli (From < To) override yoksa gövdeninki.
func (q bundleReq) window(from, to time.Time) (time.Time, time.Time) {
	if q.From > 0 && q.To > q.From {
		return time.Unix(0, q.From), time.Unix(0, q.To)
	}
	return from, to
}

// maxDP — SAF: tekil /promql kelepçesi.
func (q bundleReq) maxDP() int {
	switch {
	case q.MaxDataPoints < 0:
		return 0
	case q.MaxDataPoints > 4000:
		return 4000
	}
	return q.MaxDataPoints
}

// bundleSlot — tek panelin yanıtı.
type bundleSlot struct {
	// Series omitempty DEĞİL — boş sonuç `[]` yazılır (dosya başlığı).
	Series []chstore.SpanMetricSeries `json:"series"`
	// v0.10.186 — sütunsal kodlama: Enc=="col" ise Series nil, Cols dolu
	// (series_compact.go; FE lib/seriesCompact.ts çözer).
	Enc  string          `json:"enc,omitempty"`
	Cols []compactSeries `json:"cols,omitempty"`
	// TotalSeries + Tail (v0.10.147) — tekil spanMetricResponse ile aynı:
	// kırpma öncesi seri sayısı ve kırpılan kuyruğun zaman-başı ham
	// sum/count'u; yalnız kırpma olduysa yazılır.
	TotalSeries int                 `json:"totalSeries,omitempty"`
	Tail        []chstore.TailPoint `json:"tail,omitempty"`
	// RowsCapped (v0.9.459, dürüstlük A1b) — 50k satır tavanı doldu:
	// alfabetik-son seriler eksik olabilir. Bundle yolu tekil
	// endpoint'lerin v0.9.458 zarfını atlıyordu.
	RowsCapped bool   `json:"rowsCapped,omitempty"`
	Error      string `json:"error,omitempty"`
	// Note (v0.9.1157, VM Faz 2) — bu slot neden BOŞ döndü. Tekil
	// handler'ın zarfıyla aynı alan, aynı gerekçeyle: VM yolunda bir
	// yüzdelik, operatörün yazmadığı `<ad>_bucket` serisini sorguyor.
	// Notu tekil uca koyup burada atlamak, aynı yüzdeliğin Explore'da
	// SEBEBİYLE, dashboard panelinde SESSİZCE boş görünmesi demekti.
	Note string `json:"note,omitempty"`
	// Meta (v0.10.1835) — tekil /api/metrics/query'nin meta zarfının AYNISI
	// (metric_meta.go); yalnız metric slot'unda. spanMetric slot'unda yok:
	// orada kırpılan kuyruk Tail ile "others" çizgisine katlanıyor, yani
	// "truncated" sözcüğü yanlış bir şey söylerdi.
	Meta *metricMeta `json:"meta,omitempty"`
	// FAZ 1 (span_metric.go) — tekil uçla aynı ilk-N/Diğer alanları; yalnız
	// spanMetric slot'unda ve ayar açıkken dolar.
	topNExactFields
}

// dashPanelKey — SAF: panel isteğinin cache anahtarı. Regresyon testi
// (dashboards_data_test.go) bunu doğrudan pinler.
//
// Anahtara giren HER şey yanıtı değiştirir (v0.5.187 kuralı): panel
// türü, metrik adı/servis, agg/field, groupBy (SIRALI — sunucu
// tuple sırasını korur), step, filtreler (json.Compact — FE'nin
// boşluk farkı ayrı girdi üretmesin), DSL, kaynak damgası (metric
// dalında backend adı + ad-kuralı damgası + dışlama özeti; spanMetric
// dalında boş — tekil uç da kaynağa bağlı değil) ve 30 s'lik pencere
// kovası (cacheBucket). Kova, tekil uçtan bilinçli fark: FE tekil
// istekte from/to'yu memoize eder, bundle'da her tick yeniden hesaplar;
// kovasız anahtar hiç isabet almazdı. Bedel ≤ 30 s'lik pencere kayması —
// SWR'ın zaten kabul ettiği bayatlık.
func dashPanelKey(srcTag string, q bundleReq, from, to time.Time) string {
	var filt string
	if len(bytes.TrimSpace(q.Filters)) > 0 {
		var buf bytes.Buffer
		if err := json.Compact(&buf, q.Filters); err == nil {
			filt = buf.String()
		} else {
			filt = string(q.Filters)
		}
		// null / [] = filtre yok — parseFilters ikisini de boş derler,
		// ayrı girdi açmak aynı sorguyu iki kez hesaplatırdı.
		if filt == "null" || filt == "[]" {
			filt = ""
		}
	}
	field := q.Field
	if q.Type == "metric" {
		field = "" // metric dalı Field okumaz (bundleSlot); anahtara girmesin.
	}
	// Parçalar UZUNLUK-önekli: çıplak ayırıcıyla ("a\x00b","c") ve
	// ("a","b\x00c") aynı ön-görüntüyü üretirdi (inceleme, v0.10.146).
	h := fnv.New64a()
	from, to = q.window(from, to) // v0.10.2003 — slot penceresi kovaya
	for _, part := range []string{
		q.Type, q.Name, q.Service, q.Agg, field,
		strconv.Itoa(len(q.GroupBy)), strings.Join(q.GroupBy, "\x1f"), strconv.Itoa(q.Step),
		filt, q.DSL, srcTag, cacheBucket(from, to),
	} {
		h.Write([]byte(strconv.Itoa(len(part))))
		h.Write([]byte{':'})
		h.Write([]byte(part))
	}
	// v0.10.1838 — top-N YALNIZ açıkken anahtara girer: kapalı panelin anahtarı
	// dünkünün aynısı (deploy'da soğuk okuma dalgası yok).
	if q.Type == "metric" && (q.Limit > 0 || q.Rank != "") {
		for _, part := range []string{"topn", strconv.Itoa(q.Limit), q.Rank} {
			h.Write([]byte(strconv.Itoa(len(part))))
			h.Write([]byte{':'})
			h.Write([]byte(part))
		}
	}
	// v0.10.2003 — promql metni + piksel bütçesi yalnız doluyken.
	if q.Query != "" || q.MaxDataPoints != 0 {
		for _, part := range []string{"pq", q.Query, strconv.Itoa(q.maxDP())} {
			h.Write([]byte(strconv.Itoa(len(part))))
			h.Write([]byte{':'})
			h.Write([]byte(part))
		}
	}
	return fmt.Sprintf("dash-panel:v3:%s:%x", q.Type, h.Sum64()) // v2: v0.10.147 tail/totalSeries · v3: v0.10.186 sütunsal (enc anahtarda, srcTag üzerinden)
}

func (s *Server) dashboardsData(w http.ResponseWriter, r *http.Request) {
	// v0.9.1151 — backend seçimi bundle'ın BAŞINDA, gövdeyi okumadan
	// ÖNCE. İki sebep: (a) geçersiz bir ?metricsrc= 50 panellik gövdeyi
	// ayrıştırmadan reddedilir, (b) seçim bundle başına TEK kalır — 50
	// panelin yarısı CH yarısı VM'den okunmuş bir dashboard, ayarın tam
	// ortasında değiştiği tek bir istekte üretilebilirdi ve hangi panelin
	// nereden geldiği ekranda görünmezdi.
	//
	// POST olduğu için param SORGU DİZESİNDE taşınıyor (gövdede değil):
	// istemci tarafında tek merkezî yardımcı (lib/metricSource.ts) hem
	// GET hem POST uçlarına aynı işareti basıyor, ve sayfanın URL'si
	// zaten kaynak-of-truth.
	metricSrc, srcErr := s.metricSourceFor(r)
	if srcErr != nil {
		writeErr(w, srcErr)
		return
	}
	var body struct {
		From     int64       `json:"from"`
		To       int64       `json:"to"`
		Requests []bundleReq `json:"requests"`
		// v0.10.186 — istemci opt-in: "col" → sütunsal seriler (series_compact.go).
		// Eski sekme göndermez → düz şekil (boş panel yerine doğru veri).
		Enc string `json:"enc"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if len(body.Requests) == 0 {
		writeJSON(w, map[string]any{})
		return
	}
	if len(body.Requests) > 50 {
		http.Error(w, "too many requests (max 50 per bundle)", http.StatusBadRequest)
		return
	}
	from := time.Unix(0, body.From)
	to := time.Unix(0, body.To)
	bypass := r.URL.Query().Get("refresh") == "1"

	// metricSrc (v0.9.1150) handler'ın en başında bir kez çözülüyor —
	// gerekçesi ve v0.9.1151'in istek-başı override'ı orada. Damga,
	// tekil /api/metrics/query anahtarının (metric-query:v4) kaynak
	// bileşenleriyle aynı: backend adı, ad-kuralı damgası (VM'de adın
	// çözüldüğü seri değişebilir, istek bayt-aynı kalır), dışlama özeti.
	metricTag := metricSrc.Name() + "|" + s.metricNameRuleTag(metricSrc) + "|" + s.store.MetricExclusions().Digest()
	// v0.10.1839 — ?cluster= (sorgu dizesinde, metricsrc gibi) bundle'ın
	// metric slot'larını kapsar; damga yalnız uygulanınca (anahtar bayt-aynı).
	cs := s.clusterScopeFor(r, metricSrc)
	metricTag += cs.keyTag(false)

	out := make(map[string]json.RawMessage, len(body.Requests))
	var mu sync.Mutex
	var wg sync.WaitGroup
	served := true // her slot cache'ten geldi mi (X-Cache özeti)

	for _, req := range body.Requests {
		req := req
		wg.Add(1)
		go func() {
			defer wg.Done()
			tag := ""
			if req.Type == "metric" || req.Type == "promql" {
				tag = metricTag
			}
			if req.Type == "spanMetric" {
				// FAZ 1 — ilk-N ayarı yanıtı değiştirir (kapalıyken boş: anahtar eski).
				tag = chstore.SpanMetricTopNKeyTag(chstore.CurrentSpanMetricTopN())
			}
			req.Enc = body.Enc
			if req.Enc != "" {
				tag += "|enc=" + req.Enc // kodlama önbellek anahtarında (#2)
			}
			key := dashPanelKey(tag, req, from, to)
			raw, tier, err := s.cachedJSON(r.Context(), key, dashPanelTTL, bypass, func(ctx context.Context) (any, error) {
				return s.bundleSlot(ctx, metricSrc, req, from, to, cs)
			})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				// Hata slot'u cache DIŞI (dosya başlığı): gövdede yerini
				// alır, bir sonraki tick yeniden dener.
				b, _ := json.Marshal(bundleSlot{Series: []chstore.SpanMetricSeries{}, Error: err.Error()})
				out[req.ID] = b
				served = false
				return
			}
			if tier == "MISS" || tier == "BYPASS" {
				served = false
			}
			out[req.ID] = raw
		}()
	}
	wg.Wait()
	// Slot gövdeleri cachedJSON'da zaten NaN/Inf'ten temizlenip
	// marshal'landı; writeJSON'un sanitizeFloats'unu ham baytlar üzerinde
	// yeniden koşturmamak için doğrudan yazılıyor.
	w.Header().Set("Content-Type", "application/json")
	switch {
	case bypass:
		w.Header().Set("X-Cache", "BYPASS")
	case served:
		w.Header().Set("X-Cache", "HIT") // her slot bir cache katmanından (taze ya da SWR-bayat)
	default:
		w.Header().Set("X-Cache", "MISS")
	}
	json.NewEncoder(w).Encode(out)
}

// bundleSlot — tek panelin verisini hesaplar (cache miss yolu). metric →
// queryMetricNoted (tekil /api/metrics/query ile AYNI seam; ayrışma bu
// dalın bilinen bug sınıfı, v0.9.566), spanMetric → QuerySpanMetric (tam
// seri; dosya başlığı). Kaynak-tarama testi (dashboards_data_test.go)
// çağrı adlarını pinler.
func (s *Server) bundleSlot(ctx context.Context, metricSrc metricSource, req bundleReq, from, to time.Time, cs clusterScope) (*bundleSlot, error) {
	slot := &bundleSlot{}
	from, to = req.window(from, to) // v0.10.2003 — stat / gauge iki kat penceresi
	switch req.Type {
	case "promql":
		// v0.10.2003 (dilim 3.6) — tekil /api/metrics/promql'in aralık yolu:
		// aynı sözdizimi kapısı, aynı 8 KiB tavanı, aynı hata sınıflaması.
		q := strings.TrimSpace(req.Query)
		if q == "" {
			return nil, fmt.Errorf("%w: query is required", errBadRequest)
		}
		if len(q) > maxPromQLQueryLen {
			return nil, fmt.Errorf("%w: query too long", errBadRequest)
		}
		if verr := metricSrc.ValidatePromQL(q); verr != nil {
			return nil, verr
		}
		ctx, mrun := beginMetricMeta(cs.withCtx(ctx), metricSrc)
		res, err := metricSrc.QueryPromQLRange(ctx, q, from, to, req.Step, req.maxDP())
		if err != nil {
			return nil, classifyPromQLEvalErr(err)
		}
		slot.Series = res
		slot.Meta = mrun.finish(len(res), chMetaHints{Executed: q, StepSec: observedStepSec(res)}, "")
		slot.Meta.Cluster = cs.metaCluster(true)
	case "metric":
		// v0.10.118 — derlenemeyen filtre bu panelde HATA olur (slot
		// Error), sessiz "filtresiz seri" değil — parseFilters sözleşmesi.
		mfilters, ferr := parseFilters(string(req.Filters))
		if ferr != nil {
			return nil, ferr
		}
		// v0.9.566 — FİLTRELER SQL'e iner (bu dal bir kez atlamıştı:
		// jvm.memory.type="heap" filtresi uygulanmayınca panel heap +
		// non-heap toplamını "heap" diye çiziyordu — yanlış ama makul
		// görünen sayı, boş panelden tehlikelidir).
		topn, tnErr := parseTopN(strconv.Itoa(req.Limit), req.Rank, req.Limit != 0, req.Rank != "")
		if tnErr != nil {
			return nil, tnErr
		}
		ctx, mrun := beginMetricMeta(cs.withCtx(ctx), metricSrc) // v0.10.1835
		mfilters = cs.chFilters(mfilters)                        // v0.10.1839
		rd, err := readMetric(ctx, metricSrc, chstore.MetricQueryFilter{
			Name:        req.Name,
			Service:     req.Service,
			Aggregation: req.Agg,
			GroupBy:     req.GroupBy,
			Filters:     mfilters,
			From:        from,
			To:          to,
			StepSeconds: req.Step,
		}, topn)
		if err != nil {
			return nil, err
		}
		slot.Series = rd.Series
		slot.RowsCapped = rd.Capped || chstore.SeriesRowsCapped(rd.Series) // v0.10.1838 — kesimden önceki tavan
		slot.Note = rd.Note
		slot.Meta = mrun.finish(len(rd.Series), chMetaHints{Truncated: rd.Capped, StepSec: observedStepSec(rd.Series)}, rd.Note)
		applyTopNMeta(slot.Meta, topn, rd.Total, rd.Capped)
		slot.Meta.Cluster = cs.metaCluster(false)
	case "spanMetric":
		filters, ferr := parseFiltersAndDSL(string(req.Filters), req.DSL)
		if ferr != nil {
			return nil, ferr
		}
		// v0.10.147 — top-N (chstore.DashboardTopN) + kuyruk ön-toplamı: panel 8 +
		// "others" çizer; tail sayesinde others çizgisi ve notu TAM seriyle
		// katlamaya eşit (v0.10.146'da tail'siz top-N bu yüzden reddedilmişti).
		// FAZ 1 — ayar açıkken iki aşama: panelin çizdiği 8 seri sunucuda
		// seçilen metriğe göre seçilir, Diğer doğru gelir (FE yeniden
		// katlamaz; chstore.DashboardExactTopN gerekçesi).
		n := chstore.DashboardTopN
		if chstore.CurrentSpanMetricTopN().Exact {
			n = chstore.DashboardExactTopN
		}
		res, err := s.store.QuerySpanMetricTopNResult(ctx, chstore.SpanMetricFilter{
			Filters:     filters,
			Aggregation: req.Agg,
			Field:       req.Field,
			GroupBy:     req.GroupBy,
			From:        from,
			To:          to,
			StepSeconds: req.Step,
		}, n)
		if err != nil {
			return nil, err
		}
		slot.Series = res.Series
		slot.RowsCapped = res.Capped
		if res.Total > len(res.Series) {
			slot.TotalSeries = res.Total
			slot.Tail = res.Tail
		}
		slot.topNExactFields = topNExactEnvelope(res)
	default:
		return nil, fmt.Errorf("unknown panel type %q", req.Type)
	}
	if slot.Series == nil {
		slot.Series = []chstore.SpanMetricSeries{}
	}
	// v0.10.186 — P5 nokta kodlaması: istemci enc:"col" dediyse seriler
	// sütunsal (series_compact.go; düzenli → t0/step, düzensiz → t[]); FE
	// api.dashboardData çözer, tüketiciler {time,value} görmeye devam eder.
	if req.Enc == seriesEncColumnar && len(slot.Series) > 0 {
		slot.Enc, slot.Cols, slot.Series = seriesEncColumnar, compactSeriesSet(slot.Series), nil
	}
	return slot, nil
}

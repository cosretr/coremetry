package vmetrics

// v0.10.944 (CoSRE araştırma asistanı) — query_metric / list_metric_labels
// araçlarının VictoriaMetrics kabiliyetleri.
//
// Neden ayrı yöntemler, neden QueryMetric'i genişletmek değil: QueryMetric'in
// imzası *chstore.Store ile BİREBİR aynı (api seam'i; sapma derleme hatası).
// Araç ise cevabın veri DIŞI yarısını ister — VM `isPartial`, 1000 seri
// tavanı, kullanılan adım, cevabın alındığı an (gecikme tespiti) — ve
// pencereye bağlı (sohbet çıpası) etiket keşfi. Bunlar İSTEĞE BAĞLI
// kabiliyetler: mcptools tip-iddiasıyla arar, ClickHouse kaynağı taşımaz,
// araç o zaman konvansiyon yoluna düşer. metricNoteSource (v0.9.1157) ile
// aynı desen.
//
// Hepsi SALT-OKUNUR ve hepsi mevcut uçları kullanır (/api/v1/labels,
// /api/v1/label/<k>/values, /api/v1/query_range) — yeni bir VM yüzeyi yok.

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
)

// BackendName — sourcestate.Status.Backend değeri.
const BackendName = "victoriametrics"

// QueryDetail — QueryMetricDetailed'ın sonucu.
type QueryDetail struct {
	Series []chstore.SpanMetricSeries
	// Step — query_range'e giden adım (saniye); noktalar kova BAŞLANGICIYLA
	// damgalı, kova sonu = Time + Step.
	Step int
	// Partial — VM `isPartial:true` (bazı vmstorage düğümleri cevap vermedi).
	Partial bool
	// Truncated — promapi.MaxSeriesParsed (1000) tavanı; Series kesik.
	Truncated bool
	// TotalSeries — tavandan ÖNCE VM'in döndürdüğü seri sayısı.
	TotalSeries int
	// AnsweredAt — cevabın alındığı an (UTC). Gecikme tespiti duvar saatine
	// göre yapılır; araç paketi pencere kurmak için time.Now() okuyamaz
	// (anchor kapısı), cevabın damgası adaptörün kenarında basılır.
	AnsweredAt time.Time
	// Note — boş sonucun açıklaması (QueryMetricNoted ile AYNI kural).
	Note string
}

// MetricBackend — okumanın gittiği depo adı.
func (s *Service) MetricBackend() string { return BackendName }

// MetricLabelMap — canlı yapılandırmanın etiket eşlemesi (kırpılmış).
func (s *Service) MetricLabelMap() LabelMap {
	if s == nil {
		return LabelMap{}
	}
	return s.CurrentSettings().LabelMap.Normalized()
}

// MetricLabelNamesIn — metriğin [from, to] penceresinde taşıdığı GERÇEK
// etiket adları (sıralı, __name__ hariç, TAVANSIZ). MetricAttrKeys'in 100
// tavanı bir seçici sınırıdır; doğrulama tam kümeye karşı yapılmalı (101.
// etiketi "yok" diye reddetmek MetricPresentKeys'in v0.9.1268 dersi).
//
// v0.10.944 — partial = VM `isPartial` (vmselect etiket uçlarında da
// döndürür): küme EKSİK olabilir; araç görülmeyen etiketi reddetmez, kısmi
// işaretler.
func (s *Service) MetricLabelNamesIn(ctx context.Context, metric string, from, to time.Time) ([]string, bool, error) {
	if strings.TrimSpace(metric) == "" {
		return nil, false, nil
	}
	cfg, err := s.ready()
	if err != nil {
		return nil, false, err
	}
	// v0.10.2592 — prod (Settings › ML "Yeniden ölç", 2026-12-06): HTTP
	// ailesinin filo çapı /api/v1/labels'ı (≈ 230 bin _count serisi, 20,6 M
	// aktif seri) 5 sn'de bitmiyor: "context deadline exceeded" → HTTP sunucu
	// "ölçülemedi", etki kuralı kör. labels uç noktası eşleşen HER serinin
	// adını yükler. Tam küme önce, kısa bütçeyle; düşerse örnekten
	// (labelSampleVector) birleşim, KISMİ işaretli (çağıranlar kısmi kümede
	// görülmeyen etiketi reddetmez — v0.10.944 sözleşmesi).
	lctx, cancel := context.WithTimeout(ctx, labelNamesFullBudget)
	names, partial, err := s.labelNamesBetween(lctx, cfg, metric, "", from, to)
	cancel()
	if err == nil || ctx.Err() != nil {
		return names, partial, err
	}
	// v0.10.2596 — prod: /api/v1/series?limit= de düştü (HTTP 422 "cannot
	// fetch time series": VM eşleşen seri sayısını limit'ten ÖNCE
	// -search.maxSeries'e göre denetler). Sorgu ucu tik sorgularının yoludur
	// ve bu ailede çalışıyor: limitk anlık sorgusu N seriyi etiketleriyle döndürür.
	sample, serr := s.labelSampleVector(ctx, cfg, metric, to)
	if serr != nil {
		return nil, false, fmt.Errorf("%w; örnek seri de okunamadı: %v", err, serr)
	}
	return labelNamesOfSample(sample), true, nil
}

// labelSampleQuery — SAF: ailenin adlarından N serilik örnek (anlık).
func labelSampleQuery(metric string) string {
	return fmt.Sprintf("limitk(%d, {%s})", labelNamesSampleLimit, nameMatcher(discoveryNameCandidates(metric)))
}

// labelSampleVector — örnek sorgusu; yalnız etiket kümeleri.
func (s *Service) labelSampleVector(ctx context.Context, cfg Settings, metric string, at time.Time) ([]map[string]string, error) {
	data, _, err := promapi.QueryData(ctx, s.requestCtx(ctx, "/api/v1/query", url.Values{"query": {labelSampleQuery(metric)}, "time": {promTime(at)}}, cfg))
	if err != nil {
		return nil, err
	}
	return decodeEntityVector(data)
}

const (
	// labelNamesFullBudget — tam etiket kümesine ayrılan süre (çağıranın
	// bütçesi daha kısaysa o geçerli). Kaynak yoklaması 8 sn: 2 + örnek sığar.
	labelNamesFullBudget = 2 * time.Second
	// labelNamesSampleLimit — yedek örneğin seri sayısı (limitk; promapi'nin
	// gövde tavanına sığar).
	labelNamesSampleLimit = 500
)

// labelNamesOfSample — SAF: örnek serilerin etiket adları birleşimi (sıralı, __name__ hariç).
func labelNamesOfSample(sample []map[string]string) []string {
	seen := map[string]bool{}
	for _, m := range sample {
		for k := range m {
			if k != "" && k != "__name__" {
				seen[k] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// MetricLabelNamesForServiceIn — v0.10.1574 (prod: /red-family HTTP ailesi
// "okunamadı (timeout)"): MetricLabelNamesIn'in SERVİSE kapsanmış hâli —
// {__name__=~…, <svcLabel>="<service>"}. Filonun tamamının HTTP histogramını
// 24 sa taramak 2 sn bütçeyi aşıyordu; tek servisin serileri ucuz. svcLabel
// geçerli bir Prometheus etiket adı değilse varsayılan servis etiketi.
func (s *Service) MetricLabelNamesForServiceIn(ctx context.Context, metric, svcLabel, service string, from, to time.Time) ([]string, bool, error) {
	if strings.TrimSpace(metric) == "" || strings.TrimSpace(service) == "" {
		return nil, false, nil
	}
	cfg, err := s.ready()
	if err != nil {
		return nil, false, err
	}
	if !validPromLabelName(svcLabel) {
		svcLabel = serviceLabel()
	}
	return s.labelNamesBetweenSvc(ctx, cfg, metric, svcLabel, service, from, to)
}

// validPromLabelName — SAF: [a-zA-Z_][a-zA-Z0-9_]*.
func validPromLabelName(l string) bool {
	if l == "" {
		return false
	}
	for i, r := range l {
		ok := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return true
}

// MetricLabelValuesIn — bir etiketin [from, to] penceresindeki değerleri
// (sıralı, en çok limit; limit 1..1000). Çağıran `limit+1` isteyip fazlalığı
// has_more olarak okuyabilir. v0.10.944 — ikinci dönüş VM `isPartial`.
func (s *Service) MetricLabelValuesIn(ctx context.Context, metric, label string, from, to time.Time, limit int) ([]string, bool, error) {
	if strings.TrimSpace(metric) == "" || strings.TrimSpace(label) == "" {
		return nil, false, nil
	}
	cfg, err := s.ready()
	if err != nil {
		return nil, false, err
	}
	return s.labelValuesBetween(ctx, cfg, metric, label, from, to, "", limit)
}

// QueryMetricDetailed — QueryMetricNoted'ın bayraklı hâli: aynı çeviri
// (buildPromQL), aynı pencere normalizasyonu, aynı not kuralı; artı isPartial,
// seri tavanı, adım ve cevap anı.
func (s *Service) QueryMetricDetailed(ctx context.Context, f chstore.MetricQueryFilter) (QueryDetail, error) {
	cfg, err := s.ready()
	if err != nil {
		return QueryDetail{}, err
	}
	f = normalizeQueryWindow(f)
	q, err := buildPromQL(f, promOptions(cfg))
	if err != nil {
		return QueryDetail{}, err
	}
	d, err := s.runRangeQueryDetailed(ctx, cfg, q, f)
	if err != nil {
		return QueryDetail{}, err
	}
	d.Note = emptyResultNote(f, len(d.Series))
	return d, nil
}

// ResultUnit — v0.10.944 — sorgu SONUCUNUN birimi (ad + agregasyon birlikte).
// Açıkça seçilmiş `_count` / `_bucket` serisi gözlem SAYISI taşır; ailenin
// `_seconds` eki ona birim veremez (v0.9.1274 sınıfı). Yalnız kova + yüzdelik
// ailenin birimini taşır. Katalog birimi (describeMetricName) BİLEREK
// değişmedi: orada `_count` ailenin adıdır, burada ise okunan değerdir.
func ResultUnit(name, agg string) string {
	n := strings.TrimSpace(name)
	_, pct := promPercentile(agg)
	switch {
	case strings.HasSuffix(n, histogramCountSuffix):
		return ""
	case strings.HasSuffix(n, bucketSuffix) && !pct:
		return ""
	}
	u, _ := describeMetricName(n)
	return u
}

// bareMetricNameRe — yalın metrik adı (seçici değil): Prometheus adı ya da
// OTel noktalı adı.
var bareMetricNameRe = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:.]*$`)

// DiscoverySelector — v0.10.2608: yalın metrik adı → bütün yazılışlarının
// (birim ekleri, noktalı ad, histogramın _count kardeşi) seçicisi; seçiciyse "".
// Operatör (2026-12-07, Metrics "sum by" seçicisi): histogramın yalın adının
// serisi yok, etiket / değer araması 0 dönüyordu.
func DiscoverySelector(match string) string {
	m := strings.TrimSpace(match)
	if !bareMetricNameRe.MatchString(m) {
		return ""
	}
	return "{" + nameMatcher(discoveryNameCandidates(m)) + "}" // _count kardeşi dahil (etiketleri _bucket'la aynı, le hariç)
}

// IsBareMetricName — SAF: match yalın metrik adı mı.
func IsBareMetricName(match string) bool {
	return bareMetricNameRe.MatchString(strings.TrimSpace(match))
}

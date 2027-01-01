package api

// messaging_metric.go — v0.10.550 (docs/audit/messaging-kafka-metrics-2026-09-08.md,
// Faz 1: Messaging hibrit — client sağlığı VictoriaMetrics'ten).
//
// api.go BÜYÜMEYECEK kuralı: rotalar burada, kayıt route_registry defteriyle
// (init → registerRoutesExtra), api.go'ya satır girmez.
//
//   GET /api/messaging/clients?system=&cluster=&destination=&set=&from=&to=&env=&maxDataPoints=
//       (+ v0.10.1097, yalnız set=clients: &topicFilter=&clientFilter=&view=toplam|pod —
//        messaging_kafka_tab.go)
//   GET /api/services/{name}/kafka-clients?from=&to=&env=&maxDataPoints=
//
// v0.10.575 — ?set= SORU SETİ. Topic detay sayfası üç ayrı yerde metrik
// gösteriyor; hepsini bir kerede çekmek 12 VM range sorgusu demek. Set, VM
// maliyetini istenen bloğa daraltır (ES/VM disiplini: açılışta yalnız üst
// grafik, ağır bloklar sekme seçilince):
//
//   set=topic   (VARSAYILAN, bugünkü davranış) — KafkaTopicQuestions, 5 soru,
//               kapsam TOPIC: her sorguda topic süzgeci var.
//   set=chart   — KafkaTopicChartQuestions, 2 soru (üst grafik), kapsam TOPIC.
//   set=clients — KafkaClientHealthQuestions, 9 soru, kapsam SERVİSLER: bu
//               metrikler `topic` label'ı TAŞIMAZ, topic'e göre süzülemez.
//               Sorgular Topic BOŞ gider, yanıt scope="services" der ve Note
//               bunu yazar — sessiz daraltma / yanlış okuma yasak.
//
// Bilinmeyen set 400'dür (varsayılana sessizce düşmek yanlış paneli çizer).
// Set cache anahtarına GİRER — girmezse iki set aynı gövdeyi alır (v0.5.187).
//
// Kaynak seam'dir (metricSourceFor: VM yapılandırılmışsa VM, değilse CH
// metric_points, ?metricsrc= deneme modu geçerli). Sorular sabit
// (vmetrics.Kafka*Questions, set'e göre seçilir), her soru bağımsız blok:
// biri hata verse diğerleri gelir. Kapsam topic ucunda SPAN tarafından gelir
// (messaging_caller_summary_5m → üretici/tüketici servisleri): üretici soruları
// üretici servislerle, tüketici soruları tüketicilerle daraltılır; rolü
// bilinmeyen servis iki kapsama da girer (üst küme; sessiz daraltma yasak).
//
// Graceful degrade (audit §3.4): hiç seri yoksa available=false + not; FE bölümü
// gizler, sayfa span türevli görünümde kalır. Env VM'de ifade edilemezse
// envAmbiguous (metricsource.go:617). Rol kapısı YOK — salt-okunur, viewer görür;
// serveCached 30 s, anahtar tüm girdileri taşır (messagingClientsKey, test pinli).

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func init() { registerRoutesExtra("messaging-metric", (*Server).registerMessagingMetricRoutes) }

func (s *Server) registerMessagingMetricRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/messaging/clients", s.getMessagingClients)
	mux.HandleFunc("GET /api/services/{name}/kafka-clients", s.getServiceKafkaClients)
}

const (
	kafkaClientsTTL         = 30 * time.Second
	kafkaClientsParallelism = 4
	kafkaClientsMdpMin      = 10
	kafkaClientsMdpMax      = 300
)

type messagingClientsPlan struct {
	System, Cluster, Destination, Env string
	Set                               string // topic (varsayılan) | chart | clients — v0.10.575
	From, To                          time.Time
	Mdp                               int
	// v0.10.1097 — yalnız set=clients (sekme): istenen topic/client_id
	// süzgeci ve görünüm ("" toplam | pod). Etiket yoksa uygulanmaz
	// (resolveKafkaTab); diğer setlerde ayrıştırıcı boşaltır.
	TopicFilter, ClientFilter, View string
}

type serviceKafkaClientsPlan struct {
	Service, Env string
	From, To     time.Time
	Mdp          int
}

// Soru setleri — v0.10.575. Değerler URL sözleşmesidir, FE bunları yazar.
const (
	msgSetTopic   = "topic"
	msgSetChart   = "chart"
	msgSetClients = "clients"
	// v0.10.589 — partition lag/lead; pencere son 10 dk, seri tavanı 50.
	msgSetPartitions = "partitions"
)

// parseMessagingSet — ?set= ayrıştırıcı. Boş = topic (geriye dönük davranış).
// Bilinmeyen değer sessizce varsayılana DÜŞMEZ: yanlış paneli doğru sanmaktansa
// 400 dönmek dürüst.
func parseMessagingSet(raw string) (string, bool) {
	switch strings.TrimSpace(raw) {
	case "", msgSetTopic:
		return msgSetTopic, true
	case msgSetChart:
		return msgSetChart, true
	case msgSetClients:
		return msgSetClients, true
	case msgSetPartitions:
		return msgSetPartitions, true
	}
	return "", false
}

// messagingSetQuestions — set → soru listesi. TEK yer; build ve test aynı gövde.
func messagingSetQuestions(set string) []vmetrics.KafkaQuestion {
	switch set {
	case msgSetChart:
		return vmetrics.KafkaTopicChartQuestions()
	case msgSetClients:
		return vmetrics.KafkaClientHealthQuestions()
	case msgSetPartitions:
		return vmetrics.KafkaPartitionQuestions()
	default:
		return vmetrics.KafkaTopicQuestions()
	}
}

// messagingSetScope — yanıttaki scope alanı. "services" = bloklar topic'e göre
// SÜZÜLMEDİ (metriklerde topic label'ı yok); "topic" = topic süzgeci uygulandı.
func messagingSetScope(set string) string {
	if set == msgSetClients {
		return "services"
	}
	return "topic"
}

// msgClientsScopeCaveat — scope="services" bloklarının okuma uyarısı. Not
// alanında da yazar: sayı bu topic'e dokunan servislerin İSTEMCİ metriğidir,
// aynı servisin diğer topic'leri de içindedir.
const msgClientsScopeCaveat = " Bu bloklar topic'e göre SÜZÜLEMEZ (bağlantı/gecikme/rebalance metrikleri `topic` label'ı taşımaz): kapsam bu topic'e dokunan servislerin istemcileridir, aynı istemcinin diğer topic trafiği de sayıya girer."

func messagingClientsKey(p messagingClientsPlan, srcName, mx string) string {
	// v0.10.1097 — v2: süzgeç + görünüm anahtarda (girmezse iki süzgeç aynı
	// gövdeyi alır, v0.5.187); değerler %q — iki nokta içeren değer alan
	// sınırını kaydıramaz.
	return fmt.Sprintf("msg-clients:v2:src=%s:sys=%s:clu=%s:dest=%s:set=%s:%s:mdp%d:env=%s:mx=%s:ft=%q:fc=%q:view=%s",
		srcName, p.System, p.Cluster, p.Destination, p.Set, cacheBucket(p.From, p.To), p.Mdp, p.Env, mx,
		p.TopicFilter, p.ClientFilter, p.View)
}

func serviceKafkaClientsKey(p serviceKafkaClientsPlan, srcName, mx string) string {
	return fmt.Sprintf("svc-kafka-clients:v1:src=%s:svc=%s:%s:mdp%d:env=%s:mx=%s",
		srcName, p.Service, cacheBucket(p.From, p.To), p.Mdp, p.Env, mx)
}

// kafkaMetricBlock — bir sorunun cevabı. Error dolu = o soru gelmedi, diğerleri
// geçerli (kısmi cevap ilan edilir, düşürülmez).
type kafkaMetricBlock struct {
	Metric  string                     `json:"metric"`
	Label   string                     `json:"label"`
	Unit    string                     `json:"unit"`
	Kind    string                     `json:"kind"`
	Agg     string                     `json:"agg"`
	GroupBy []string                   `json:"groupBy"`
	Series  []chstore.SpanMetricSeries `json:"series"`
	Error   string                     `json:"error,omitempty"`
	// Folded — v0.10.1097: pod görünümünde son "diğer N" serisine katlanan
	// seri sayısı (0 = katlama yok).
	Folded int `json:"folded,omitempty"`
}

type messagingClientsResponse struct {
	System       string          `json:"system"`
	Cluster      string          `json:"cluster"`
	Destination  string          `json:"destination"`
	Scope        string          `json:"scope"` // topic | services — v0.10.575
	Source       string          `json:"source"`
	Available    bool            `json:"available"`
	EnvAmbiguous bool            `json:"envAmbiguous,omitempty"`
	Note         string          `json:"note"`
	NoteMsg      *chstore.StdMsg `json:"noteMsg,omitempty"` // server_text.go
	Producers    []string        `json:"producers"`
	Consumers    []string        `json:"consumers"`
	// v0.10.609 — span'de görünmeyip topic etiketli metrikten keşfedilen
	// servisler (Producers/Consumers bunları da içerir). ScopeTruncated:
	// birleşim msgScopeServiceCap'e kırpıldı (sorgu uzunluğu).
	DiscoveredProducers []string `json:"discoveredProducers,omitempty"`
	DiscoveredConsumers []string `json:"discoveredConsumers,omitempty"`
	ScopeTruncated      bool     `json:"scopeTruncated,omitempty"`
	// ScopeFailed — metrikten servis keşfi okunamayan taraf: producers |
	// consumers (kafkaServiceScope.Failed). Kapsam eksik olabilir.
	ScopeFailed []string                    `json:"scopeFailed,omitempty"`
	Blocks      map[string]kafkaMetricBlock `json:"blocks"`
	// v0.10.1097 — yalnız set=clients (messaging_kafka_tab.go): etiket keşfi,
	// UYGULANAN süzgeç, görünüm, sorgu adımı, bağlantı paneli.
	Labels      *kafkaTabLabels   `json:"labels,omitempty"`
	Filter      *kafkaTabFilter   `json:"filter,omitempty"`
	View        string            `json:"view,omitempty"`
	StepSeconds int               `json:"stepSeconds,omitempty"`
	Connections *kafkaConnections `json:"connections,omitempty"`
}

// msgScopeServiceCap — v0.10.609: kapsam servis tavanı. Kapsam VM'e
// `service_name=~"^(a|b|…)$"` olarak gider; caller SQL'i zaten 200'de
// kesiyor, keşif eklenince 400'e çıkabilirdi (VM -search.maxQueryLen 16 KB
// sınıfı, 607). Span servisleri ÖNCE (sayfanın konusu), keşfedilenler kalan yere.
const msgScopeServiceCap = 200

// mergeKafkaScope — SAF: span kümesi + keşfedilenler, sıralı, tavanlı.
// added = span'de OLMAYIP kapsama giren keşfedilenler.
func mergeKafkaScope(span, discovered []string, cap int) (all, added []string, truncated bool) {
	seen := map[string]bool{}
	all = []string{}
	added = []string{}
	for _, s := range span {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		all = append(all, s)
	}
	for _, s := range discovered {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		if len(all) >= cap {
			truncated = true
			continue
		}
		all = append(all, s)
		added = append(added, s)
	}
	if len(all) > cap {
		all = all[:cap]
		truncated = true
	}
	sort.Strings(all)
	sort.Strings(added)
	return all, added, truncated
}

// discoverKafkaServices — v0.10.609: topic etiketli metrikten servis keşfi
// (vmetrics.KafkaDiscoverFilter). Hata çağırana döner: okunamayan keşif
// "servisi yok" sayılmaz; GroupKey[0] = service.name (GroupBy ile hizalı).
func discoverKafkaServices(ctx context.Context, src metricSource, side, topic string, from, to time.Time, env string) ([]string, error) {
	m, ok := vmetrics.KafkaDiscoveryMetric(side)
	if !ok {
		return nil, nil
	}
	f, err := vmetrics.KafkaDiscoverFilter(m, topic, from, to)
	if err != nil {
		return nil, err
	}
	if env != "" {
		f = withEnvFilter(f, env, src)
	}
	series, err := src.QueryMetric(ctx, f)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []string{}
	for _, s := range series {
		if len(s.GroupKey) == 0 {
			continue
		}
		name := strings.TrimSpace(s.GroupKey[0])
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

type serviceKafkaClientsResponse struct {
	Service      string                      `json:"service"`
	Source       string                      `json:"source"`
	Available    bool                        `json:"available"`
	EnvAmbiguous bool                        `json:"envAmbiguous,omitempty"`
	Note         string                      `json:"note"`
	NoteMsg      *chstore.StdMsg             `json:"noteMsg,omitempty"` // server_text.go
	Blocks       map[string]kafkaMetricBlock `json:"blocks"`
}

// splitCallerRoles — üretici / tüketici kümeleri; rolü bilinmeyen ikisine de.
func splitCallerRoles(callers []chstore.MsgCallerService) (producers, consumers []string) {
	p, c := map[string]bool{}, map[string]bool{}
	for _, r := range callers {
		svc := strings.TrimSpace(r.Service)
		if svc == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(r.Role)) {
		case "producer":
			p[svc] = true
		case "consumer":
			c[svc] = true
		default:
			p[svc] = true
			c[svc] = true
		}
	}
	return kafkaSortedSet(p), kafkaSortedSet(c)
}

func kafkaSortedSet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func kafkaEmptyScope(side string) string {
	return "kapsam boş: span tarafında da topic etiketli metrikte de " + side + " servisi yok"
}

// markUnreadKafkaScope — SAF: keşfi okunamayan tarafta "servisi yok" denmez.
func markUnreadKafkaScope(blocks map[string]kafkaMetricBlock, sc kafkaServiceScope) {
	for k, b := range blocks {
		for _, side := range []string{"producer", "consumer"} {
			if b.Error == kafkaEmptyScope(side) && sc.failed(side) {
				b.Error = side + " servisleri okunamadı"
				blocks[k] = b
			}
		}
	}
}

// runKafkaQuestions — soruları seam'e sınırlı paralellikle sorar. scope nil
// dönerse soru atlanır (kapsam boş), blok bunu Error ile söyler.
func runKafkaQuestions(ctx context.Context, src metricSource, qs []vmetrics.KafkaQuestion, env string,
	scopeFor func(m vmetrics.KafkaMetric) *vmetrics.KafkaScope) (map[string]kafkaMetricBlock, bool, bool) {
	blocks := make([]kafkaMetricBlock, len(qs))
	envAmbiguous := false
	if env != "" {
		_, applied := src.EnvFilterExpr(env)
		envAmbiguous = !applied
	}
	sem := make(chan struct{}, kafkaClientsParallelism)
	var wg sync.WaitGroup
	for i, q := range qs {
		m, ok := vmetrics.KafkaMetricByName(q.Metric)
		b := kafkaMetricBlock{Metric: q.Metric, Label: q.TR, GroupBy: append([]string(nil), q.GroupBy...), Series: []chstore.SpanMetricSeries{}}
		if !ok {
			b.Error = "katalogda yok"
			blocks[i] = b
			continue
		}
		b.Unit, b.Kind, b.Agg = m.Unit, m.Kind, m.Agg
		sc := scopeFor(m)
		if sc == nil {
			b.Error = kafkaEmptyScope(m.Side)
			blocks[i] = b
			continue
		}
		f, err := vmetrics.KafkaQuery(m, *sc, q.GroupBy)
		if err != nil {
			b.Error = err.Error()
			blocks[i] = b
			continue
		}
		if env != "" {
			f = withEnvFilter(f, env, src)
		}
		blocks[i] = b
		wg.Add(1)
		go func(i int, f chstore.MetricQueryFilter) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			series, err := src.QueryMetric(ctx, f)
			if err != nil {
				blocks[i].Error = err.Error()
				return
			}
			if series == nil {
				series = []chstore.SpanMetricSeries{}
			}
			blocks[i].Series = series
		}(i, f)
	}
	wg.Wait()
	out := make(map[string]kafkaMetricBlock, len(qs))
	available := false
	for i, q := range qs {
		out[q.Key] = blocks[i]
		if len(blocks[i].Series) > 0 {
			available = true
		}
	}
	return out, available, envAmbiguous
}

func kafkaClientsNote(source string, available, envAmbiguous bool, reason, scopeCaveat string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Kaynak: METRİK (%s)", source)
	switch {
	case reason != "":
		b.WriteString(" — " + reason)
	case available:
		b.WriteString(" — Kafka client metrikleri (OTel Java agent kafka-clients-metrics). Lag = bu istemcinin gördüğü partition lag'i; consumer group lag'i DEĞİL, broker tarafı ölçülmüyor.")
	default:
		b.WriteString(" — Kafka client metriği bulunamadı: servis OTel Java agent ile enstrümante değil ya da kafka-clients-metrics kapalı; sayfa span türevli görünümde.")
	}
	b.WriteString(scopeCaveat)
	if envAmbiguous {
		b.WriteString(" env filtresi bu depoda ifade edilemiyor, seriler TÜM ortamları kapsıyor.")
	}
	return b.String()
}

// kafkaServiceScope — sayfanın taraf başına servis kapsamı. v0.10.1102:
// /api/messaging/clients ile Kafka seçici araması (kafka-label-values) AYNI
// gövdeden türetir — seçici önerisi panellerin kapsamından sapamaz.
type kafkaServiceScope struct {
	Producers           []string `json:"producers"`
	Consumers           []string `json:"consumers"`
	DiscoveredProducers []string `json:"discoveredProducers"`
	DiscoveredConsumers []string `json:"discoveredConsumers"`
	Truncated           bool     `json:"truncated"`
	// Failed — keşfi okunamayan taraf: producers | consumers. Liste yalnız
	// span'dan gelir, metrikten bulunacak servisler eksik olabilir.
	Failed []string `json:"failed,omitempty"`
}

// failed — bu tarafın keşfi okunamadı mı?
func (sc kafkaServiceScope) failed(side string) bool { return slices.Contains(sc.Failed, side+"s") }

// resolveKafkaServiceScope — SAF (kaynak arayüz + caller listesi).
// v0.10.609 — kapsam = span ∪ topic etiketli metrikten keşif (operatör-
// bildirimi: log topic'inin tüketicisi span üretmiyor ama kafka-clients
// metriği üretiyor; yalnız span'la tüm tüketici panelleri "kapsam boş"
// kalıyordu). Keşif her sette koşar (2 kısa VM sorgusu, cevap cache'li).
func resolveKafkaServiceScope(ctx context.Context, src metricSource, p messagingClientsPlan, callers []chstore.MsgCallerService) kafkaServiceScope {
	spanP, spanC := splitCallerRoles(callers)
	var sc kafkaServiceScope
	var truncP, truncC bool
	fails := newReadFailures("messaging")
	foundP, err := discoverKafkaServices(ctx, src, "producer", p.Destination, p.From, p.To, p.Env)
	fails.note("producers", err)
	foundC, err := discoverKafkaServices(ctx, src, "consumer", p.Destination, p.From, p.To, p.Env)
	fails.note("consumers", err)
	sc.Producers, sc.DiscoveredProducers, truncP = mergeKafkaScope(spanP, foundP, msgScopeServiceCap)
	sc.Consumers, sc.DiscoveredConsumers, truncC = mergeKafkaScope(spanC, foundC, msgScopeServiceCap)
	sc.Failed = fails.list()
	sc.Truncated = truncP || truncC
	return sc
}

// buildMessagingClients — SAF (kaynak arayüz + caller listesi): topic soruları.
func buildMessagingClients(ctx context.Context, src metricSource, p messagingClientsPlan, callers []chstore.MsgCallerService) (messagingClientsResponse, error) {
	set := p.Set
	if set == "" {
		set = msgSetTopic // plan doğrudan kurulursa (test/çağrı) varsayılan
	}
	resp := messagingClientsResponse{
		System: p.System, Cluster: p.Cluster, Destination: p.Destination,
		Scope: messagingSetScope(set), Source: src.Name(),
		Producers: []string{}, Consumers: []string{}, Blocks: map[string]kafkaMetricBlock{},
	}
	// clients setinde topic süzgeci UYGULANMAZ: bu metriklerde `topic` label'ı
	// yok (KafkaQuery da hata verirdi). Kapsam servis kümesidir; caveat bunu
	// hem scope alanında hem notta ilan eder.
	topic := p.Destination
	caveat := ""
	if set == msgSetClients {
		topic, caveat = "", msgClientsScopeCaveat
	}
	// v0.10.589 — partition seti için SON DEĞER yeter: pencere son 10 dk'ya
	// daralır, adım kabalaşır. 200 partition × 5 tüketici = 1000 seri; tam
	// aralığı tele bindirmek hem VM'i hem tarayıcıyı boşuna yorar.
	if set == msgSetPartitions {
		if p.To.Sub(p.From) > msgPartitionWindow {
			p.From = p.To.Add(-msgPartitionWindow)
		}
		p.Mdp = 2
	}
	sc := resolveKafkaServiceScope(ctx, src, p, callers)
	resp.Producers, resp.Consumers = sc.Producers, sc.Consumers
	resp.DiscoveredProducers, resp.DiscoveredConsumers = sc.DiscoveredProducers, sc.DiscoveredConsumers
	resp.ScopeTruncated = sc.Truncated
	resp.ScopeFailed = sc.Failed
	if len(resp.DiscoveredProducers) > 0 || len(resp.DiscoveredConsumers) > 0 {
		caveat += fmt.Sprintf(" Kapsama topic etiketli metrikten keşfedilen %d üretici / %d tüketici eklendi (span'de görünmüyorlar).",
			len(resp.DiscoveredProducers), len(resp.DiscoveredConsumers))
	}
	if resp.ScopeTruncated {
		caveat += fmt.Sprintf(" Kapsam ilk %d servisle sınırlı (sorgu uzunluğu).", msgScopeServiceCap)
	}
	if len(resp.Producers) == 0 && len(resp.Consumers) == 0 {
		if len(sc.Failed) > 0 { // "servis yok" diyemeyiz: keşif okunamadı
			return resp, errors.New("kafka service discovery could not be read")
		}
		resp.Note = kafkaClientsNote(resp.Source, false, false, "span tarafında da topic etiketli metrikte de bu topic için üretici/tüketici görülmedi; metrik sorgusu atılmadı.", caveat)
		resp.NoteMsg = serverTextMsg(resp.Note)
		return resp, nil
	}
	// v0.10.1097 — sekme (set=clients): etiket keşfi + süzgeç/görünüm çözümü
	// (messaging_kafka_tab.go). Etiketi olmayan süzgeç uygulanmaz; topic
	// süzgeci uygulanınca kapsam artık "topic" ve "SÜZÜLEMEZ" uyarısı düşer.
	qs := messagingSetQuestions(set)
	var tab *kafkaTab
	var clientID string
	var extraLabels []string
	if set == msgSetClients {
		t := prepareKafkaTab(ctx, src, p)
		tab = &t
		labels := t.Labels
		resp.Labels = &labels
		resp.Filter = &kafkaTabFilter{Topic: t.Topic, ClientID: t.ClientID}
		resp.View = t.View
		if t.Topic != "" {
			topic, resp.Scope = t.Topic, "topic"
			caveat = strings.Replace(caveat, msgClientsScopeCaveat, "", 1)
		}
		caveat += t.NoteSuffix()
		clientID, extraLabels, qs = t.ClientID, t.ExtraLabels(), t.Questions()
	}
	scopeFor := func(m vmetrics.KafkaMetric) *vmetrics.KafkaScope {
		svcs := resp.Consumers
		if m.Side == "producer" {
			svcs = resp.Producers
		}
		if len(svcs) == 0 {
			return nil
		}
		return &vmetrics.KafkaScope{Services: svcs, Topic: topic, ClientID: clientID, ExtraLabels: extraLabels,
			From: p.From, To: p.To, MaxDataPoints: p.Mdp}
	}
	blocks, available, envAmbiguous := runKafkaQuestions(ctx, src, qs, p.Env, scopeFor)
	markUnreadKafkaScope(blocks, sc)
	if tab != nil {
		// Bağlantı paneli KATLAMADAN önce: pod görünümünde blokların ham pod
		// serilerini okur ("aktif pod" katlanan pod'ları da saymalı).
		resp.Connections = buildKafkaConnections(ctx, src, *tab, blocks, p.Env, scopeFor)
		if tab.View == kafkaViewPod {
			for k, b := range blocks {
				b.Series, b.Folded = foldKafkaSeries(b.Series, kafkaPodSeriesCap, b.Agg)
				blocks[k] = b
			}
		}
		// Adım yalnız VM'de bu formülle; CH kendi dışa-aktarım kelepçesini
		// uygular (metric_export_interval.go) — yanlış sayı yazmaktansa yazma.
		if src.Name() == metricSourceVM {
			resp.StepSeconds = vmetrics.KafkaStepSeconds(p.From, p.To, p.Mdp)
		}
	}
	if set == msgSetPartitions {
		// Sunucu tarafı tavan: en kötü 50 kalır (son değere göre). FE 20
		// gösterir ve kalan sayıyı yazar; tel sınırı burada.
		for k, b := range blocks {
			b.Series = capSeriesByLast(b.Series, msgPartitionSeriesCap)
			blocks[k] = b
		}
	}
	resp.Blocks, resp.Available, resp.EnvAmbiguous = blocks, available, envAmbiguous
	resp.Note = kafkaClientsNote(resp.Source, available, envAmbiguous, "", caveat)
	resp.NoteMsg = serverTextMsg(resp.Note)
	return resp, nil
}

const (
	// msgPartitionWindow — partition setinin pencere tavanı; son değer için yeter.
	msgPartitionWindow = 10 * time.Minute
	// msgPartitionSeriesCap — tel üstüne binen partition serisi tavanı.
	// Üst akış (FE) 20 gösterir; 50 sıralama/eşitlik payı bırakır.
	msgPartitionSeriesCap = 50
)

// capSeriesByLast — SAF: serileri SON noktasının değerine göre azalan sırala
// (noktasız seri en sona), eşitlikte groupKey artan (deterministik), ilk n.
func capSeriesByLast(in []chstore.SpanMetricSeries, n int) []chstore.SpanMetricSeries {
	if len(in) <= n {
		n = len(in)
	}
	out := make([]chstore.SpanMetricSeries, len(in))
	copy(out, in)
	last := func(s chstore.SpanMetricSeries) float64 {
		if len(s.Points) == 0 {
			return math.Inf(-1)
		}
		return s.Points[len(s.Points)-1].Value
	}
	sort.SliceStable(out, func(i, j int) bool {
		li, lj := last(out[i]), last(out[j])
		if li != lj {
			return li > lj
		}
		return strings.Join(out[i].GroupKey, "|") < strings.Join(out[j].GroupKey, "|")
	})
	return out[:n]
}

// buildServiceKafkaClients — SAF: servis paneli soruları, kapsam tek servis.
func buildServiceKafkaClients(ctx context.Context, src metricSource, p serviceKafkaClientsPlan) (serviceKafkaClientsResponse, error) {
	resp := serviceKafkaClientsResponse{Service: p.Service, Source: src.Name(), Blocks: map[string]kafkaMetricBlock{}}
	scopeFor := func(vmetrics.KafkaMetric) *vmetrics.KafkaScope {
		return &vmetrics.KafkaScope{Services: []string{p.Service}, From: p.From, To: p.To, MaxDataPoints: p.Mdp}
	}
	blocks, available, envAmbiguous := runKafkaQuestions(ctx, src, vmetrics.KafkaServiceQuestions(), p.Env, scopeFor)
	resp.Blocks, resp.Available, resp.EnvAmbiguous = blocks, available, envAmbiguous
	resp.Note = kafkaClientsNote(resp.Source, available, envAmbiguous, "", "")
	resp.NoteMsg = serverTextMsg(resp.Note)
	return resp, nil
}

func kafkaClientsMdp(raw string) int {
	mdp := parseInt(raw, vmetrics.KafkaDefaultMaxDataPoints)
	if mdp < kafkaClientsMdpMin || mdp > kafkaClientsMdpMax {
		return vmetrics.KafkaDefaultMaxDataPoints
	}
	return mdp
}

// messagingClientsPlanFrom — sorgu dizesi → plan. SAF (yalnız URL okur), 400
// gerekçesini hata olarak döner: handler tek satırla çağırır, ayrıştırma testi
// gerçek istekle koşar (kablolama parametreye kaçmasın).
func messagingClientsPlanFrom(r *http.Request) (messagingClientsPlan, error) {
	q := r.URL.Query()
	system := strings.TrimSpace(q.Get("system"))
	dest := strings.TrimSpace(q.Get("destination"))
	if system == "" || dest == "" {
		return messagingClientsPlan{}, fmt.Errorf("system ve destination parametreleri zorunlu")
	}
	set, ok := parseMessagingSet(q.Get("set"))
	if !ok {
		return messagingClientsPlan{}, fmt.Errorf("set parametresi geçersiz: %s | %s | %s", msgSetTopic, msgSetChart, msgSetClients)
	}
	cluster := strings.TrimSpace(q.Get("cluster"))
	if cluster == "" {
		cluster = "(default)"
	}
	// v0.10.1097 — sekme süzgeçleri. Yalnız set=clients'ta anlamlı; diğer
	// setlerde BOŞALTILIR ki anahtar parçalanmasın (aynı gövde, tek girdi).
	tf, cf := strings.TrimSpace(q.Get("topicFilter")), strings.TrimSpace(q.Get("clientFilter"))
	if len(tf) > kafkaFilterMaxLen || len(cf) > kafkaFilterMaxLen {
		return messagingClientsPlan{}, fmt.Errorf("topicFilter / clientFilter en çok %d karakter", kafkaFilterMaxLen)
	}
	view := strings.TrimSpace(q.Get("view"))
	switch view {
	case "", "toplam":
		view = ""
	case kafkaViewPod:
	default:
		return messagingClientsPlan{}, fmt.Errorf("view parametresi geçersiz: toplam | pod")
	}
	if set != msgSetClients {
		tf, cf, view = "", "", ""
	}
	from, to := parseFromTo(r, time.Hour)
	return messagingClientsPlan{
		System: system, Cluster: cluster, Destination: dest, Env: strings.TrimSpace(q.Get("env")), Set: set,
		From: from, To: to, Mdp: kafkaClientsMdp(q.Get("maxDataPoints")),
		TopicFilter: tf, ClientFilter: cf, View: view,
	}, nil
}

// getMessagingClients — GET /api/messaging/clients
func (s *Server) getMessagingClients(w http.ResponseWriter, r *http.Request) {
	p, err := messagingClientsPlanFrom(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	src, err := s.metricSourceFor(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	mx := s.store.MetricExclusions().Digest()
	s.serveCached(w, r, messagingClientsKey(p, src.Name(), mx), kafkaClientsTTL, func(ctx context.Context) (any, error) {
		callers, err := s.store.MessagingCallerServices(ctx, p.System, p.Cluster, p.Destination, p.From, p.To)
		if err != nil {
			return nil, err
		}
		resp, err := buildMessagingClients(ctx, src, p, callers)
		if err != nil {
			return nil, err
		}
		return sectionsBody(resp, resp.ScopeFailed), nil
	})
}

// getServiceKafkaClients — GET /api/services/{name}/kafka-clients
func (s *Server) getServiceKafkaClients(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	if name == "" {
		writeJSONError(w, http.StatusBadRequest, "service name required")
		return
	}
	q := r.URL.Query()
	from, to := parseFromTo(r, time.Hour)
	p := serviceKafkaClientsPlan{Service: name, Env: strings.TrimSpace(q.Get("env")), From: from, To: to, Mdp: kafkaClientsMdp(q.Get("maxDataPoints"))}
	src, err := s.metricSourceFor(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	mx := s.store.MetricExclusions().Digest()
	s.serveCached(w, r, serviceKafkaClientsKey(p, src.Name(), mx), kafkaClientsTTL, func(ctx context.Context) (any, error) {
		return buildServiceKafkaClients(ctx, src, p)
	})
}

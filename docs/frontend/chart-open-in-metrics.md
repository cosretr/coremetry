# Grafiğe tık → Metrics'te aç: envanter (v0.10.2490)

Tek desen: `components/chart/useMetricsExpand.ts` → `onExpandClick` (CorePanel / MultiLineChart;
v0.10.2490'dan beri TimeSeriesPanel de). Düz tık 250 ms sonra açar; sürükle-yakınlaştır ve çift tık
açmaz; imleç eşitlemesi dokunulmaz. TimeSeriesPanel'de `onExpandClick` verilince tooltip pin'i
CorePanel'deki gibi Shift/Alt+tık'a geçer (verilmezse eski davranış: düz tık pin'ler).
Kural: eşleme TAM değilse bağlantı yok (yanlış ya da daha geniş sorgu yasak).

## Eşleme: `/api/metrics/query` (seam, VM yolu `internal/vmetrics/promql.go` buildPromQL) → Metrics builder

| Panel girdisi | Metrics modelindeki karşılığı | Not |
|---|---|---|
| `name` (katalog yazımı, VM'de Prom adı) | satır `metric` (birebir) | Noktalı OTel adı (ör. `jvm.memory.used`) VM'de yalnız seam'in aday adları (`names.go`) ile çözülür → builder'da **karşılığı yok** |
| `service` | `service_name="…"` süzgeci (legacy `service`) | podScoped sinyalde servis yok → süzgeç yok |
| `resource.host.name` | `host_name` | iki tarafta aynı kural (`promLabel`: `resource.`/`span.` öneki düşer, `.`→`_`) |
| `filterKey` (ör. `jvm.memory.type`) | `promLabel(filterKey)` | aynı |
| `groupBy` | `by` (`promLabel`) | aynı |
| `agg=avg` (gauge) | fn raw + agg avg | seam'in `or` histogram kolu yalnız taban seri boşken konuşur |
| `agg=rate` | fn rate + agg sum, `[$__rate_interval]` | iki taraf da 300 sn taban (seam `promLookbehindFloorSec`, Metrics `RATE_WINDOW_FLOOR_SEC`) |
| `instance` + `engine` (DB alıcı kapsamı) | **karşılığı yok** | seam CH'de motor başına OR kurar; VM yolu `ErrUnsupported` |
| seam metrik dışlama kuralı (`http_route!~…healthcheck`) | yok | runtime serilerinde `http_route` etiketi yok → etkisiz; HTTP serilerinde fark olur |
| Panel ölçeği (MB, %, ms) | yok | yalnız gösterim; Metrics ham değeri çizer |
| Thanos cluster uçları (`/api/clusters/*`) | **karşılığı yok** | sorgu sunucuda kurulur, yanıtta PromQL yok; Metrics Thanos kod kipi editor+ (viewer çalıştıramaz) |

## Doğrulama (yerel yığın, 1 sa, 2026-11-28)
Panel sorgusu `/api/metrics/query` ile Metrics bağlantısının derlediği sorgu `/api/metrics/promql`:
| Örnek | Panel seri / son değer | Metrics seri / son değer |
|---|---|---|
| gauge avg, servis + host_name (`process_runtime_memory_rss_bytes`) | 1 / 435748587.69 | 1 / 435748587.69 |
| counter rate, servis + host_name (`demo_*_total`) | 1 / 0.0699956 | 1 / 0.0699956 |
| podScoped (servis yok) | 1 / 435748587.69 | 1 / 435748587.69 |
| `by` + ek süzgeç (`deployment.environment.name`) | 1 / 435748587.69 | 1 / 435748587.69 |
Son zaman damgaları da aynı. Derlenen metinler `PodRuntimeSection.render.test.tsx`'te çivili.

## Envanter
| Bileşen | Kullanan sayfa | Metrics'te açılır mı | Neden (açılmıyorsa) |
|---|---|---|---|
| CorePanel / MultiLineChart (`HttpChartPanel`) | Endpoint, Servis HTTP/GRPC, Messaging, Kafka topic, ML kaynak (VM) | Evet (v0.10.2489) | — |
| Overview / Details metrik panelleri | Servis Overview, Details | Evet | — |
| Dashboard panelleri (`PanelRenderer`) | Dashboards | Hayır (incelenmedi) | Kodda `onExpandClick` bağı yok (v0.10.2490 taraması); eşleme bu turun kapsamı dışında, ayrı iş |
| TimeSeriesPanel — `PodRuntimeSection` | Pod › Runtime | **Evet (v0.10.2490)** | — |
| MultiLineChart — `TraceJvmPanel` | Trace › Metrics (pod satırı) | Hayır | Noktalı OTel adı (VM'de aday ad çözümü seam'de); çizilen tek pod, sorgu servisin tüm trace pod'ları (istemci süzgeci) → daha geniş |
| RuntimePodChart — `RuntimeCharts`, `DotnetRuntimePanel`, `RuntimePoolCards` | Servis › Runtime | Hayır | Bileşik kart: birden çok sorgu + istemcide hesap (heap % = used/limit, acquire = sum/count, anonim seri pod sayısına bölme, span p99 sağ ekseni, pod seçimi/yumuşatma); JVM kartlarında noktalı adlar |
| MultiLineChart — `OracleMetricDrillModal` (`panels/shared`) | Bağımlılık › DB drill | Hayır | `instance`/`engine` kapsamının Metrics karşılığı yok |
| MultiLineChart — `PodJmxInline`, `PodInlineResourceCharts`, `PodResourceCharts` | Servis › Infra / Pods, Pod | Hayır | Thanos cluster ucu; PromQL yanıtta yok |
| TimeSeriesPanel — `MetricArea`; `TrendPanel` | Clusters, NamespaceDetail, EntityDetail, Pod | Hayır | Thanos cluster ucu; PromQL yanıtta yok |
| CorePanel — ML Thanos kaynak grafiği (`MLSourceChart`) | Anomaliler | Hayır | PromQL bilinir ama Metrics Thanos kod kipi editor+; viewer boş sayfaya düşer |
| Span / CH kaynaklı grafikler (endpoint span karoları, OperationsTable trend, Traces hacim, Logs histogramı) | çeşitli | Hayır | Metrics'te karşılığı yok (span verisi) |

## Ayrı iş (Metrics sayfasına kaynak desteği gerekir)
1. Thanos cluster serileri: `/api/clusters/*` yanıtına derlenen PromQL'i (`query`) ekle **ve** Metrics'te
   viewer'ın Thanos okuyabileceği salt-okunur bir yol (bugün `/api/promql/query_range` editor+, audit'li).
   İkisi olmadan cluster grafikleri bağlanamaz.
2. Noktalı OTel adları (Trace JVM, Servis Runtime JVM kartları): Metrics builder'a seam'in aday ad
   çözümü (`internal/vmetrics/names.go`) ya da panelin `meta.executed` metnini kod kipinde taşıma.
   Trace JVM için ek olarak sorgu çizilen pod'a daraltılmalı.
3. Servis Runtime bileşik kartları: kart başına çok satır + formül (`B / C * 100`) eşlemesi tasarımı.

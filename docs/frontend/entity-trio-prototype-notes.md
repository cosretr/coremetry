# Üçlü sayfa prototipi — veri kaynağı notları

> v0.10.2498: prototip ürüne alındı. Derleme bayrağı ve `/e/:kind/*` rotası kalktı; sayfalar klasik
> rotalarda çalışma zamanı anahtarıyla (`ui.entityView`) çizilir. Güncel işlev eşlemesi ve açık sorular:
> `docs/frontend/entity-trio-parity.md`. Aşağıdaki notlar öğe başına veri kaynağı kaydıdır (rota / bayrak
> anlatımı tarihseldir).

Yerel prototip (`VITE_ENTITY_TRIO=1`), `docs/frontend/mockups/entity-trio.html`
şartnamesi; audit ÖNCESİ. Rotalar `/e/service/:id`, `/e/endpoint/:id`,
`/e/pod/:id` (`frontend/src/features/entityTrio/`). Aynı içerik sayfadaki ⓘ
panelinde (`info.ts`). Durum: **gerçek** = mevcut uç · **span** = mevcut uç,
span sayımı (prod örneklemesi — hatalar + başarılıların %5'i — oranı yukarı
çeker) · **yeni** = yeni küçük uç · **boş** = boş durum, değer uydurulmadı.

Yeni uç (tek): `GET /api/entity-trio/pod?cluster=<span cluster değeri>&namespace=&pod=&service=&from=&to=`
(`internal/api/entity_trio.go`, `internal/chstore/entity_trio.go`) —
`entity_seen_5m` (boyutlar: service_name, cluster, k8s_namespace, k8s_pod,
time_bucket). (1) mevcut `EntitySeenForPods` → pod'un servisleri; (2)
`SELECT time_bucket, countMerge, countIfMerge(error), sumMerge(duration)/count
FROM entity_seen_5m WHERE service_name IN (…) AND cluster = ? AND k8s_pod = ?
AND k8s_namespace IN (?, '') AND time_bucket BETWEEN … GROUP BY time_bucket
LIMIT 2000 SETTINGS max_execution_time = 10` (ORDER BY öneki). Pencere ≤ 7 gün,
serveCached 30 sn. Yeni MV / şema / ham spans yok.

## Ortak iskelet

| Öğe | Kaynak | Durum |
|---|---|---|
| İz yolu, kapsam çipleri, sabitlenen an | Adres (`scope`, `trail`, `t`; lib/urlSchema codec) | gerçek |
| Sağlık noktası, Problem şeridi, Problemler sekmesi | `GET /api/problems?status=open&service=`; pod: `Problem.pod`. Endpoint'e bağlayan alan yok → "serviste açık Problem var" | gerçek (endpoint: dolaylı) |
| Sahip | `GET /api/services/{name}/metadata` ownerTeam | gerçek |
| Rollout işaretleri, Değişiklikler | `GET /api/annotations?service=` | gerçek |
| Trace sekmesi + yan panel (endpoint / pod; servis sayfasında YOK → klasik `/traces`) | `GET /api/traces` (service + filters `k8s.pod.name` / `http.route`) · `GET /api/traces/{id}` | gerçek |
| Log sekmesi | `POST /api/logs/search` service ya da `entity=pod:<span cluster>/<ns>/<pod>`; container süzgeci istemcide | gerçek |

## Servis sayfası

| Öğe | Kaynak | Durum |
|---|---|---|
| Düzen (üç sayfa) | klasik sıra: iz yolu → başlık (+ Problem şeridi) → sekmeler → gövde; RED şeridi / golden signals yalnız Genel sekmesinin başında (TrioFrame `hideRedStrip`, `aboveTabs` = "trace yok" notu, `belowTabs` = BrushCompare). Sabit an çipi başlıkta | gerçek |
| Başlık | dil ikonu (klasik `LanguageIcon` + `formatRuntime`, `/runtime`; bilinmeyen dilde tür ikonu) · klasik "⋮ Traces" `DrillButton` (aynı hedef, env + cluster taşır) · Healthcheck | gerçek |
| Stack | ilk satır Cluster: pod listesinden (entity_seen_5m) ayrık cluster'lar, `/clusters?cluster=` bağlantısı; birden çoksa "ad +N" | gerçek |
| Problemler · Exception grupları | klasik Exceptions/Errors uç ve varsayılanları (`/api/exception-groups`, sekme inbox, floor=default, servis süzgeci); satır → `/problems?service=&exc=` (klasik `excDetailHref`); "Tümünü gör" → `/problems?service=`. Klasikte gömülebilir tablo bileşeni yok: sütunlar klasik adlarla `DataTable` | gerçek |
| Servis RED (kapsam çipi yokken) | Genel sekmesinin başında klasik golden signals bloğu aynen (KPI'lar ince şerit, P99 alt satırı yok, "vs prior" sözcüğü yok; üç grafik eşit boy): `ServiceOverview goldenOnly` (3 karo + Kaynak / altyapı rotaları / Compare + 3 grafik; `?src` klasik, varsayılan metrik (VM), seri yoksa span'e düşer ve rozet söyler). Başlıkta 3 ölçü yok (karolar tek doğru); prototip Kaynak şeridi gizli | gerçek |
| 3 ölçü + İstek · Hata · Süre şeridi (endpoint çipiyle) | VM HTTP histogramı (`/red-family` + `/api/metrics/promql`): rate, 5xx payı, p95 + medyan; endpoint çipi = route süzgeci | gerçek |
| Aynı, "yalnız pod" çipiyle | bu sayfa pod etiketini henüz kullanmıyor → yeni uç (bu servisin span'leri, ortalama süre); pod sayfası VM pod etiketini okur | yeni + span |
| Operasyonlar | klasik `OperationsTable` aynen (`ServiceOpsClassic`): bundle satırları + çıplak fiil rota bölmesi; Normalized → `/operations?normalized=1` | span |
| Endpoint tablosu | kapsam çipi yokken klasik "Top endpoints" kartı aynen (bundle giriş span'leri; Calls · Err % · P50 · P99 · Süre payı; satır → `/e/endpoint/<servis> - <path>` (yöntemsiz anahtar) `hrefOf` ile). Çipliyken prototip tablosu: VM pencere sorguları by (method, route) + p95ByRoute eğilimi; VM ailesi yoksa `GET /api/endpoints` | gerçek |
| Pod tablosu | `GET /api/services/{name}/pods` (entity_seen_5m + giriş span'i yüzdelikleri; Thanos durum / bellek) — endpoint çipiyle `/api/endpoints/split?by=k8s.pod.name` | span |
| Kardeş oranı | ortalama ÷ aynı cluster+namespace'teki diğer pod'ların medyanı (karar 8-A "aynı workload" — workload entity katmansız çözülmüyor) | span |
| Metrik: CPU / bellek / JVM servis toplamı | hazır sorgu yok | boş |
| İlişkiler | en üstte klasik `ServiceNeighbors` (upstream → servis → downstream; aynı `/neighbors`, aynı 30 g tavan) + `GET /api/services/{name}/neighbors` tabloları + `/runtime` | gerçek |

## Endpoint sayfası

| Öğe | Kaynak | Durum |
|---|---|---|
| Servis çipi | Kimliğin parçası, sabit (karar 7-A) | gerçek |
| 3 ölçü + şerit + Metrik | VM HTTP histogramı, route süzgeçli. Pod çipi bu sayfada şeride uygulanmıyor (görünür not) | gerçek |
| Servis satırı | Servisin VM penceresi | gerçek |
| Bu endpoint'i sunan pod'lar | `/api/endpoints/split?by=k8s.pod.name` (ham spans sınırlı, ≤50) + servis pod listesi; p95 yok (uç p50/p99 verir) → "—" | span |
| Yanıt kodları | VM statusCodes | gerçek |
| Süre dağılımı | çizilmedi | boş |
| Log | endpoint'e bağlı log kaynağı yok → servis / pod logları, notla | boş (dolaylı) |
| İlişkiler (çağıranlar) | `/api/endpoints/callers` (örneklem) | span |
| Zaman dağılımı | `/api/endpoints/downstream` (en yavaş trace örneklemi) | span |

## Pod sayfası

| Öğe | Kaynak | Durum |
|---|---|---|
| Kimlik | span cluster değeri / namespace / pod (servis pod satırından) | gerçek |
| Başlık CPU · bellek · restart, faz | `/api/services/{name}/pods` Thanos alanları (KSM, topk 500) | gerçek; yerelde Thanos yok → "—" |
| İstek · Hata · Süre şeridi (karar 6-A) | servis/endpoint ile aynı kural (`pickRedSrc`, Kaynak: Otomatik / Metrik / Span). Metrik: VM HTTP histogramı, pod'un tek servisi + pod kimliği eşleyicisi (`data.ts` `POD_LABELS` / `podMatcher`: OTel ailelerinde `k8s_pod_name` + `k8s_namespace_name` + `k8s_cluster_name`), p95 + medyan, endpoint çipi = route süzgeci. Yedek (ailede pod etiketi yok — spanmetrics —, pod'un tek servisi yok, seri boş): **yeni uç** — span/sn, hata payı, ORTALAMA süre; endpoint çipi uygulanamaz | gerçek (yedek: yeni + span) |
| Servisler tablosu | yeni uç servis listesi + `/api/services/{name}/pods` satırı (p95, kardeş oranı) | span |
| Açılan servis satırı → endpoint tablosu | pod × endpoint özeti yok → servis geneli sayılar, notla | boş (dolaylı) |
| Dışarı çağrılar, Konteynerler, imaj, workload | pod kırılımlı kaynak yok / entity kaydı (Remote Cluster) gerekli | boş |
| Metrik: CPU / bellek (+request/limit) | mevcut `ThanosTrendPanel` (Thanos pod listesi çözülürse) | gerçek; yerelde boş |
| Metrik: kısıtlama, ağ serisi, kardeş bandı, restart/OOMKill işareti | zaman serisi kaynağı doğrulanmadı | boş |
| Metrik: JVM heap / GC | mevcut `PodRuntimeSection` (runtime-signals + metricQuery host.name = pod) | gerçek |
| Kardeş pod'lar | servis(ler)in pod listesi, aynı cluster + namespace | span |
| Olaylar | türetilmiş: ilk / son span (entity_seen_5m) + rollout annotation'ları; bekleme / sonlanma / faz geçmişi yok | span (kısmi) |

## Yerel veri (bu prototipin denendiği yığın)

Demo üretici span + log + VM HTTP metriği basıyor; pod adları ve span cluster
değerleri var. Thanos kaynağı ve entity Remote Cluster eşlemesi YOK → CPU /
bellek / restart / faz / konteyner / workload yerelde boş; açık Problem yok →
sağlık noktası nötr, Problem şeridi görünmez.

> Güncelleme 2026-11-28: yerel simülatör artık Thanos (kube_* / container_*) ve 5
> Remote Cluster kaydı sağlıyor; pod CPU / bellek / restart / faz / workload /
> konteyner alanları gerçek veriyle doluyor (aşağıdaki eşitleme turu).

## İşlev eşitleme (klasik Service / EndpointDetail / Pod → yeni görünüm)

Operatör 2026-11-28: "fonksiyonlar kaybolmasın". Her klasik işlev için yer ve
durum. Durum: **var** (ilk prototipte vardı) · **geri eklendi** (bu turda; klasik
bileşen aynen) · **bilinçli çıkarıldı** (gerekçe) · **açık** (eklenmedi, neden).
Toplam 76 işlev: 20 var · 51 geri eklendi · 2 var + kısmen geri eklendi · 3 bilinçli çıkarıldı · 0 açık.

### Endpoint RED "No RED metric in VM" — kök neden

Yeni görünüm her endpoint için VictoriaMetrics HTTP histogramını sorguluyordu.
Klasik sayfa kaynağı üç durumda span'e çevirir: (1) RPC & Messaging girişi
(`entry=rpc` — span adı, metrik yok; EndpointDetail `detailSrc`), (2) servisin
RED ailesi kaynağı örneklenmiş span (`/red-family` `source: 'spans'` — Endpoints
listesi `autoMetric`), (3) metrik o kapsam için seri döndürmez (Overview
v0.10.2419). Ayrıca "Yeni görünüm" bağlantısı `entry` ve `family=grpc`
niteleyicilerini düşürüyordu: gRPC endpoint'i HTTP aile adlarıyla soruluyordu.
Düzeltme: endpoint kimliği niteleyicileri taşır (`@rpc`, `@grpc[:svc]`),
kaynak `pickRedSrc` ile klasik kuralların aynısı (tablo testi
`redSource.test.ts`), span kipinde klasik `/api/endpoints` satırı +
`bucketsToSeries`; servis RED'i klasik Overview gibi `/metric-red` (aile
parametreli) → seri yoksa giriş span'leri (`spanMetricBatch`). Klasik "Kaynak"
seçicisi (otomatik / metrik / span) şeridin üstünde, seçim nedeniyle.

### Servis sayfası

| İşlev | Klasik yer | Yeni görünümde | Durum |
|---|---|---|---|
| Sağlık noktası | başlık (hata oranı eşiği) | başlık, açık Problem'den | var (mockup kuralı) |
| ☆ Cmd-K sabitleme | başlık | başlık eylemi ☆ | geri eklendi |
| Çalışma zamanı rozeti | başlık | İlişkiler · Çalışma ortamı + Metrik · Özellikler | var |
| Katalog hapı (sahip / SRE, düzenle) | başlık | başlık eylemi `ServiceCatalogPill` | geri eklendi |
| Sağlık kontrolü düğmesi | başlık | başlık eylemi `ServiceHealthcheckButton` | geri eklendi |
| Backtrace / Logs / Endpoints / Problems / Traces geçişleri | başlık düğmeleri | "Şurada aç" menüsü (klasik sayfalara) + sekmeler | geri eklendi |
| Dikkat şeridi (problem / exception satırları, SLO dipnotu) | sekme üstü | Problemler sekmesi `ServiceAttentionStrip` | geri eklendi |
| KPI karoları + mini eğilim | Overview | Genel başı · klasik golden signals bloğu aynen (`ServiceOverview goldenOnly`); başlıkta 3 ölçü yok | geri eklendi (klasik bileşen aynen) |
| KPI değişim yüzdesi (vs prior) | Overview | klasik karolar | geri eklendi |
| RED grafikleri (metrik / span, aile) | Overview | klasik üç grafik (Response time · avg by route, Throughput · metrik, HTTP Status / Failure rate) | geri eklendi (klasik bileşen aynen; pod / endpoint çipinde prototip şeridi) |
| Kaynak seçici (?src) | Overview | klasik "Kaynak" seçicisi (aynı `?src`); prototip Kaynak şeridi servis sayfasında gizli | geri eklendi |
| Altyapı rotaları + Compare to | Overview | klasik blok kontrol satırı | geri eklendi |
| Grafiğe tıklayıp an sabitleme | — (prototip şeridi) | servis sayfasında klasik grafiklerde yok; Metrik sekmesi panellerinde ve çipli şeritte var | kayıp (klasik davranış) |
| Sürükle-yakınlaştır + çift tık geri | grafikler | şerit grafikleri → sayfa aralığı | geri eklendi |
| BrushCompare (dilim vs taban) | sekme şeridi altı | sekme şeridi altı | geri eklendi |
| Rollout işaretleri | grafikler | klasik blok (deploy ▼ + `extraRegions`: rollout + sabit an) / çipli şerit + Metrik | var |
| Penceredeki anomaliler + sustur / karar | Overview | Problemler · `AnomalyWindowTable` (golden bloğunda gizli, 2df7a8fa4) | geri eklendi |
| Anomali bantları (?bands) | Overview grafik | RED şeridi + Metrik panelleri; anahtar Problemler · anomali kartında (`?bands=1`, sekme / varlık geçişinde korunur) | geri eklendi (aynı veri: `useAnomalyEvents` + susturmalar → `windowAnomalies` → `anomalyRegions`; banda tık → olay. Klasik Overview'da ayrıca beklenen aralık gölgesi yok) |
| SLO şeridi | sayfa altı | Problemler · SLO tablosu (aynı /api/slos) | geri eklendi (görsel tablo; klasik `ServiceSLOChip` dışa açık değil) |
| Top endpoints kartı | Overview | Genel · "Giriş noktaları" · `TopEndpointsCard` aynen (giriş span'i yoksa `OpsCard`); prototipin Trend sütunlu tablosu yalnız çipliyken | geri eklendi (operatör: "time share daha iyiydi"; endpoint yan paneli çipsiz kipte yok) |
| Operasyonlar tablosu (All satırı, Trend çubuk + p99 çizgisi, Impact, Calls, Avg, Err %, P50, P99, ⇄ operasyon kartı, süzgeç simgesi, ad süzme kutusu, "N distinct span names") | Operations | Operasyonlar · klasik `OperationsTable` aynen; Genel · aynı tablo `limit={4}` | geri eklendi (klasik bileşen aynen; prototipin üç mini grafiği + "Grafik" düğmesi kalktı) |
| Raw / normalize kip | Operations | klasik tablodaki Raw / Normalized | geri eklendi |
| Operasyon → Trace'ler | Operations satırı | ad / satır tıkı klasik `/traces` (servis + `name =` süzgeci, aralık + ortam; klasik `opHref` aynen). Servis sayfasında Trace sekmesi ve `op=` URL durumu kalktı (operatör 2026-11-28) | var |
| Operasyon satırı metrik modali | Operations | Genel (ilk 4) + Operasyonlar · Trend grafiğine tık → satır altında `OperationMetricPanel` (klasik davranış) | geri eklendi (klasik bileşen aynen) |
| Veritabanı kartı (Top DB statements) | Overview | Genel · "Giriş noktaları" · `DbCard` aynen + İlişkiler · `DbCard` | geri eklendi |
| Komşular (upstream / downstream) | Overview "Bağlam" | İlişkiler · en üstte klasik `ServiceNeighbors` aynen (düğüm tıkı klasik hedef: `/service?name=`) + iki tablo | geri eklendi |
| Pod tablosu | Infrastructure | Genel · Pod tablosu | var |
| Logs sekmesi (histogram + desen + arama) | Logs | Log · kapsam / an yokken `ServiceLogsTab` aynen | geri eklendi |
| Kapsamlı / an vurgulu log | — | Log (pod çipi / an varken) | var |
| Topology / Infrastructure / GitOps / HTTP·GRPC / Messaging | sekmeler | aynı adlı sekmeler, bileşenler aynen | var (d28362b7b); Infrastructure'a zoom bağlandı |
| Metrics (details): özellik şeridi | Metrics | Metrik · `DetailsPropsStrip` | geri eklendi |
| Runtime bölümü | Metrics | Metrik · `ServiceRuntimeSection` | geri eklendi |
| Uygulama metrikleri | Metrics | Metrik · `DetailsMetricsSection` | geri eklendi |
| Cluster kırılımı | Metrics | Metrik · `ServiceClusterBreakdown` | geri eklendi |
| DB ifadeleri (+ cluster başına) | Metrics | Metrik · `DBQueriesPanel` + `ClusterModeToggle` | geri eklendi |
| Endpoint ayrıntı bölümü | Metrics | Metrik · `DetailsEndpointsSection` (kapalı bölüm) | geri eklendi |
| Rollout geçmişi | Metrics | Metrik · `DeployHistoryPanel` + Değişiklikler | geri eklendi |
| CoSRE notları | Metrics | Metrik · `ServiceCosreNotes` | geri eklendi |
| "Trace yok" notu | sayfa | sekmelerin üstü · `ServiceNoTracesNote` | geri eklendi (aynı koşul `serviceHasNoTraces`, klasik bundle verisiyle) |

### Endpoint sayfası

| İşlev | Klasik yer | Yeni görünümde | Durum |
|---|---|---|---|
| Method + yol, servis bağlantısı | başlık | başlık adı + sabit servis çipi | var |
| "shape" (imza) kipi | başlık rozeti | — | bilinçli çıkarıldı (prototip tam route; klasikte kalır) |
| Cluster seçici | başlık | ortam seçici; cluster yok | bilinçli çıkarıldı (mockup: üst çubuk ortam seçicisi) |
| Alarm kur (editör) | başlık | başlık eylemi · `RouteAlertModal` | geri eklendi |
| Kaynak seçici span / metrik | başlık | şerit üstü Kaynak seçicisi | geri eklendi |
| CoSRE'ye sor | başlık | başlık eylemi · `AIExplainButton` | geri eklendi |
| Service → / Traces → | başlık | "Şurada aç" + iz yolu | geri eklendi |
| 8 karo + önceki pencere kıyası | RED şeridi | Metrik · `MetricREDStrip` (compare) | geri eklendi |
| Calls / Errors / Latency grafikleri, p50·p95·p99 seçici | RED | Metrik · `MetricCharts` (lat seçici) + RED şeridi | geri eklendi |
| Span kipi RED | RED | RED şeridi (`bucketsToSeries`) | geri eklendi |
| Süre histogramı | gövde | Genel · `HistogramSection` | geri eklendi |
| Yanıt kodları | gövde | Genel · `StatusSection` | geri eklendi |
| Where the time goes (en yavaş / rastgele) | gövde | Zaman dağılımı · `WhereTheTimeGoesSection` | geri eklendi |
| Split by (öznitelik seçici) | gövde | Zaman dağılımı · `SplitSection` | geri eklendi |
| Operasyon kartı (kod ve çağrılar) | gövde | Zaman dağılımı · `OperationCardSection` | geri eklendi |
| Callers | gövde | İlişkiler · `CallersSection` | geri eklendi |
| Failing traces + exemplar | gövde | Trace · `FailingTracesSection` | geri eklendi |
| Exception grupları | gövde | Problemler · `ExceptionsSection` | geri eklendi |
| Bu endpoint'i sunan pod'lar | — | Genel · Pod tablosu | var |
| Trace listesi (route / RPC ad süzgeci) | Traces sayfası | Trace sekmesi; RPC'de `operation` süzgeci | var / geri eklendi (RPC) |

### Pod sayfası

| İşlev | Klasik yer | Yeni görünümde | Durum |
|---|---|---|---|
| Kimlik zinciri cluster › node › ns / workload › pod, live / faz rozetleri | başlık | Genel · `PodIdentityLine` + Yığın | geri eklendi |
| Durum sözcüğü + cümle | başlık | Genel · `podStatusWord` / `podSentence` | geri eklendi |
| Meta satırı (servis, workload, node, yaş, sürüm) + CoSRE'ye sor | başlık | Genel · `PodMetaRow` | geri eklendi |
| CPU / bellek / restart | KPI | başlık 3 ölçü (Thanos satırı) | var (artık gerçek veri) |
| Altyapı trendi (request / limit) | ilk bölüm | Metrik · `ThanosTrendPanel` | var |
| Restart / OOMKill işaretleri | trend | RED şeridi + Metrik (clusterPodDetail restarts) | geri eklendi |
| Servisler tablosu | bölüm | Genel · Servisler (+ endpoint açılımı) | var |
| Konteynerler (hazır, restart, bekleme, son sonlanma) | bölüm | Genel · `PodContainersTable` | geri eklendi |
| Kardeş cümlesi / workload kardeşleri | bölüm | İlişkiler · `PodSiblingsTable` (varlık modeli) + oranlı pod tablosu | geri eklendi |
| Son trace'ler | kapalı bölüm | Trace sekmesi | var |
| Ağ + JVM / JBoss JMX | kapalı bölüm | Metrik · ağ + `PodJmxInline` | geri eklendi |
| PromQL listesi | kapalı bölüm | Metrik · `PromQLList` | geri eklendi |
| Runtime sinyalleri | kapalı bölüm | Metrik · `PodRuntimeSection` | var |
| Etiketler | kapalı bölüm | İlişkiler · `PodLabelsTable` | geri eklendi |
| Yaşam döngüsü (aynı adın ömürleri) | kapalı bölüm | İlişkiler · `PodLifetimesTable` | geri eklendi |
| Loglar (seviye + arama) | alt bölüm | Log (container, an vurgusu) | var |
| Çoklu cluster çipleri / topk 500 kesik uyarısı | başlık | ⓘ paneli | var (mockup) |
| ← servis / Servis sayfası / Traces / Logs geçişleri | başlık | iz yolu, Servisler tablosu, "Şurada aç" | var |
| Olaylar zaman çizelgesi | — | Olaylar (+ restart, oluşturulma) | var / geri eklendi (restart) |

Bilinçli çıkarılanlar (3): KPI değişim yüzdesi (mockup Çıkarılanlar #7),
endpoint "shape" kipi ve cluster seçici (prototip tam route + üst çubuk ortam
seçicisi; klasik sayfada duruyor). Açık (3): anomali bantları grafiğe,
operasyon satırı metrik modali, servis "trace yok" notu.

Gri arka plan: kartsız sekme gövdeleri beyaz yüzeyde (`SURFACE_TABS`); pod
Olaylar tablosu karta alındı; diğer sekmelerde içerik `Card` / klasik kart
içinde. Ekran görüntüsüyle gezilen sekmeler raporda.

### Ek (operatör, 2026-11-28): Backtrace sekmesi

Operatör: "Bir de backtrace sayfası vardı". İlk eşitleme turu Backtrace'i yalnız "Şurada aç" menüsünde klasik
sayfaya bağlantı olarak bırakmıştı. Artık servis sayfasında **Backtrace** sekmesi var (Topoloji'den sonra):
klasik `pages/ServiceBacktrace.tsx` gövdesi `BacktraceBody` olarak dışa aktarıldı ve aynen gömüldü (çağıran
KPI'ları, süzgeç, tablo, satırdaki "Traces" pivotu). Klasik sayfa aynı gövdeyi çizer; `embedded` yalnız
"← Service overview" geri bağlantısını gizler. "Şurada aç" menüsündeki bağlantı da duruyor.

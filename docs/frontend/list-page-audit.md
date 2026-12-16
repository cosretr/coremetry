# Liste sayfası denetimi — FAZ 1 (ölçüm, kod değişmez)

Tarih 2026-12-16 · taban v0.10.2639 · dal `list-template` · dilim 7'nin (`entity-coherence-audit.md` §6) girdisi. Kararlar §5.3'te.

## 1. Kapsam ve yöntem

- **Sayfalar (6):** `/services`, `/traces` (liste görünümü), `/logs`, `/endpoints`, `/inbox` (Problemler sekmesi), `/databases`. Ortam: yerel prod derlemesi (http://localhost:8088), yerel demo verisi, redhat ve koyu tema.
- **Genişlikler:** 6 sayfa 1440'ta iki tema. Services ve Traces ayrıca 1280/1920/2560 (redhat), Inbox 1024/1280/1920 ve Databases 1024/1280 yalnız görüntüden. Koyu tema 1440 dışında incelenmedi (Services/Traces'in 1280/1920/2560 koyu görüntüleri var); ≤640 ve yapışkan bar davranışı ölçülmedi.
- **Kolon ölçümü:** 12 koşu, headless Chromium, oturum içi geçici betik (commit dışı; FAZ 3'teki dört genişlikli önce/sonra ölçümü için repoya alınacak). Veri canlı, koşular arasında değerler biraz kayıyor; VirtualTable'da yalnız çizilen 50 satır sayıldı. Görüntüler `scripts/dev-shot.sh … --width` ile yeniden üretilir (`e2e/shots/` git dışı).
- **Ad uzunlukları:** yerel ClickHouse, yalnız SELECT (§4).
- **Neden 7, 5 ve 6'dan önce:** 5 (EntityHeader) ve 6 (`/e/:kind`) yapılmadı; repoda EntityHeader, `/e/` rotası, detailHeader/legacyRoute ratchet'i yok. 7'nin "giriş ölçütü 6" yazısı bir sıra kuralı (§6 başlığı "sıra zorunlu"; 2026-11-27 kararı dilimleri bu sırayla başlattı), içerik bağı değil; operatör 2026-12-16'da 7'yi öne aldı. 7 yalnız liste sayfalarının filtre satırını, kayıtlı görünümün yerini (`bar` → `compact`, page anahtarları aynı), özet satırını ve T8 satır eylemlerini değiştirir. EntityHeader'a ve detay adreslerine dokunmaz. 6'nın `saved_views` uyumu detay rotaları içindir. Satır bağlantıları `serviceHref` gibi merkezî yardımcılardan geçer; 6 gelince eski rotalar yönlendirmeyle çalışır.

## 2. Yerleşim (1440)

s1/s2 = filtre satırı 1/2 (sarılan 2. satır dahil). Şablon (yerleşim bu çalışmanın brifinden; §4.1–4.3 yalnız kontrol setini, `compact` kayıtlı görünümü ve T8'i bağlar): solda arama + filtreler + Diğer filtreler; sağda kayıtlı görünüm, ikinciller, en sağda tek ana düğme; tablo üstü solda sonuç sayısı, sağda görünüm + kolonlar; satırda T8 ⋯.

| Sayfa | Arama | Filtreler | Diğer filtreler | Kayıtlı görünüm | Ana düğme | İkincil | Görünüm | Kolon seçimi | Sonuç sayısı | Satır eylemleri |
|---|---|---|---|---|---|---|---|---|---|---|
| Services | s1 en sol, ServicePicker | s1, 9 kontrol (2 number, 4 select, DropdownMenu, 2 checkbox); 2 satıra kırılır | yok | yok | "Search", son filtrenin sağı (sol küme) | "Reset" en sağ (1440'ta s2 sonu) | yok; "Δ prior" checkbox filtrede | başlık ⋯ HeadMenu (hover) | gövde toplam satırı + Pager şeridi | ⋯ yok; pin yıldızı, satır tıkı |
| Traces | s1 2., OperationPicker (serbest metin) | s1 5 kontrol (ServicePicker, Min/Max ms, Errors, Root) + s2 FilterQueryBox + s3 Quick çipleri + başlık hunisi | yok | compact, grafik kartı başlığı | "Search", Root'un sağı (ortada) | Reset, CSV grafik kartında | segmented, s1 en sağ | Columns ▾ + Add column, tablo üstü sol | Pager şeridi | ⋯ yok; satır gerçek bağlantı |
| Logs | s1 KQL (esner) + tablo üstünde 2. kutu | s1 Service, Cluster; seviye çipleri histogramda; çip satırı; alan paneli | "+ Filter ▾" popover, s2 sağ | compact, s2 sağ | "↻ saat / Search", s1 en sağ | s2: Live tail, Doğal dille, Share, ⋯; tablo ⋯ Export | Logs/Desenler/Şablonlar kendi satırında | Columns ▾ tablo üstü sağ (+3 yol) | "N hits" histogram başlığı | ⋯ yok; hover ⊕/⊖, TraceChip, genişleme |
| Endpoints | s1 2., SearchField (path) | s1 ServicePicker, 3 select (cluster, Source, limit), Compare checkbox; Method/Status yalnız huni | yok | bar, sayfa tepesinde kendi satırı | yok | "Worst by impact" s2 | "Group by shape" s2; HTTP/RPC sekmesi | "Columns (7 hidden)" s2 | s1 sağ "Top N" + tablo üstü toplam | ⋯ yok; genişletici, "Traces →" + uyarı düğmesi, onClick |
| Inbox | s1 en sol, SearchField | STATUS çipleri, Team select, PRIORITY/KIND | MoreFilters s2 (kapalı) | bar, MoreFilters içinde (görünmez) | yok (toplu çubukta "Acknowledge N") | tablo altı bağlantı şeridi | yok | başlık HeadMenu "+3 columns" | tablo üstü sol cümle (şablona uygun) | ⋯ yok; onay kutusu, Take it, hover Real/Noise |
| Databases | her tablo şeridinde native input (2 kutu, tek `?q`) | s1 2 select + Compare; şeritte System; başlık hunisi | yok | bar, s2 kendi satırı | yok | "All statements →" s1 sol sonu; Clear | yok | başlık ⋯ HeadMenu (hover) | şerit sağı "21 of 21" | ⋯ yok; "›" kolonu + satır tıkı |

En önemli tutarsızlıklar:
1. **T8 hiçbir sayfada yok (6/6).** Eylemler satır içinde; Logs ⊕/⊖ ve Inbox Real/Noise hover'a gizli. Inbox'ta Assignee kolonu ≤1280'de otomatik gizlenince Take it ve Real/Noise ekrandan kalkıyor. Endpoints satır gezinmesi `<a>` değil (T7).
2. **Ana düğme hiçbir sayfada en sağda değil.** Services ve Traces'te sol kümede, Logs'ta s1 sonunda ama ikinciller zorla s2'de (`globals.css:6111`). 3 sayfada ana düğme yok. Services, Traces ve Logs'ta Pager "Next →" ikinci dolu mavi düğme.
3. **Kayıtlı görünüm altı sayfada beş biçimde:** yok (Services), grafik başlığında compact (Traces), s2'de compact (Logs), kendi tam genişlik satırında bar (Endpoints tepede, Databases s1 altında), MoreFilters içinde bar (Inbox).
4. **Sonuç sayısı tablo üstü solda yalnız Inbox ve Endpoints'te** (Endpoints'te aynı bilgi s1 sağında "Top N" olarak da var). Diğerlerinde Pager şeridi, histogram başlığı ya da şerit sağı; Logs Pager'ındaki "/ 5" 1,133 isabetin değil yüklü 500 satırın sayfası.
5. **Kolon seçimi iki dünya:** sayfanın kendi düğmesi (Traces sol, Logs sağ, Endpoints s2) ya da başlık HeadMenu'sü (Services, Inbox, Databases; gizli kolon yokken ⋯ yalnız hover'da, Inbox 1440'ta "+3 columns" görünür). Elle gizleme yok: `columnModel` Services ve Inbox'ta verilmiyor, Databases'te `hidden: []` sabit.

Tema: yerleşim 6/6 sayfada iki temada aynı; farklar renkte. Koyu temada "All environments" ve yer tutucular soluk, Logs'ta iki ayrı ikincil düğme dili (Button secondary + Toggle outline) belirgin, Services "Technology: All ▾" iki temada çerçevesiz. Kontrast oranı ölçülmedi. Genişlik: Topbar `<h1>` Services'te 1280'de, Traces'te 1280/1440'ta, Inbox ve Databases'te 1024'te görünmüyor; 1440'ta Services "Servi…", Endpoints "Endp…"; zaman seçici 1280'de 2–3 satıra kırılıyor.

## 3. Kolonlar

Hücre: kırpılan = `cellsTruncated/cellsTotal`; görünen = kapasite karakteri / görünen metin P95. `*` = taşan sparkline SVG'si, hover düğmesi ya da glif. Geometrik metin kırpması (`cellsTextClipped`) farklı olanlar: Services Service 3/50, Spans/Error rate/Avg/P99 0; Logs Cluster 0, Service 18/100, Pod 31/100; Endpoints Calls 20/26, Status 0, Traces 0; Inbox seçim ve Confidence 0; Databases System 1/21, Trend 0.

| **Services** kap 1178, gizli 0 | Service | Spans | Error rate | Avg | P99 | P99 Δ | Apdex | Last seen |
|---|---|---|---|---|---|---|---|---|
| genişlik px | 294.5 | 136.7 | 136.7 | 126.2 | 126.2 | 115.7 | 105.2 | 136.8 |
| kırpılan | 7/50 | 7/50* | 50/50* | 50/50* | 50/50* | 0 | 0 | 0 |
| görünen / P95 | 44/34 | 16/4 | 16/5 | 15/7 | 15/9 | 7/1 | 13/4 | 15/9 |

| **Traces** kap 1178, gizli 0 | Start time | Service | Name | http.method | http.route | deployment.environment | Duration | Status | Spans |
|---|---|---|---|---|---|---|---|---|---|
| genişlik px | 150 | 190 | 212 | 130 | 130 | 130 | 104 | 74 | 58 |
| kırpılan | 50/50 | 0 | 4/50 | 0 | 23/50 | 0 | 0 | 1/50 | 0 |
| görünen / P95 | 17/23 | 25/18 | 26/31 | 14/4 | 14/30 | 14/4 | 11/8 | 7/0 | 5/2 |

| **Logs** kap 904, gizli 0 | Time | Cluster | Message | Service | Pod | Trace |
|---|---|---|---|---|---|---|
| genişlik px | 150 | 120 | 234 | 140 | 140 | 120 |
| kırpılan | 100/100 | 100/100* | 96/100 | 98/100* | 100/100* | 0 |
| görünen / P95 | 18/19 | 13/15 | 30/109 | 17/21 | 16/20 | 13/9 |

| **Endpoints** kap 1178, sayfa seçicisi 7 gizli | ▶ | Service | Path | Method | Calls | Error rate | Status | P50 | P95 | Traces |
|---|---|---|---|---|---|---|---|---|---|---|
| genişlik px | 22 | 150 | 344 | 84 | 84 | 92 | 140 | 72 | 72 | 118 |
| kırpılan | 26/26* | 2/26 | 0 | 0 | 18/26 | 13/26 | 3/26 | 6/26 | 15/26 | 26/26* |
| görünen / P95 | 0 | 17/18 | 44/31 | 9/4 | 10/11 | 10/10 | 19/13 | 7/7 | 7/7 | 13/9 |

| **Inbox** kap 1178, fit 3 gizledi (Evidence, Service, Kind) | seçim | Priority | What is broken | Impact | Confidence | Team | Since | Assignee |
|---|---|---|---|---|---|---|---|---|
| genişlik px | 34 | 80 | 262 | 204 | 80 | 117 | 140 | 261 |
| kırpılan | 6/6 | 0 | 6/6 | 0 | 6/6 | 0 | 0 | 0 |
| görünen / P95 | 0 | 7/2 | 34/300 (çok satır) | 29/38 | 7/6 | 17/16 | 18/38 (2 satır) | 28/8 |

| **Databases** kap 1178, gizli 0 | › | System | Database | Instance | Calls | Err % | Avg | P50 | P95 | P99 | Trend | Top callers |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| genişlik px | 24 | 120 | 100 | 182 | 76 | 76 | 72 | 72 | 72 | 72 | 120 | 192 |
| kırpılan | 21/21* | 11/21 | 14/21 | 0 | 0 | 0 | 1/21 | 0 | 3/21 | 5/21 | 21/21* | 8/21 |
| görünen / P95 | 0 | 12/11 | 9/14 | 21/8 | 7/4 | 7/5 | 7/6 | 7/6 | 7/7 | 7/8 | 16/5 | 23/51 |

| Genişlik farkı | kap | Değişen kolonlar (genişlik · kırpılan · görünen/P95) |
|---|---|---|
| Services 1280 | 1018 | Service 178 · 50/50 · 25/34; sayısallar 100–130 px |
| Services 1920 / 2560 | 1658 / 2298 | hepsi oransal ×1.41 / ×1.95; Service 414.5 / 574.5 · 0 · 64 / 90 kar.; 2560'ta Apdex 205.2 px'de 4 kar. |
| Traces 1280 | 1018 | Start time 133 · 50/50 · 15/23; Name 164 · 10/50 · 19/32; http.route 115 · 17/50 |
| Traces 1920 / 2560 | 1658 / 2298 | yalnız Name büyür: 692 / 1332 px · 0 · 92 / 181 kar. (P95 32); Start time 50/50 ve http.route 12/50 kırpık kalır |

Bulgular: yatay kaydırma 12/12 koşuda yok; fit gizlemesi yalnız Inbox'ta. İki dağıtım modeli var: Services (DataTable) artanı oransal dağıtıyor, Traces (VirtualTable) hepsini Name'e veriyor. Tarih ve saat ölçülen her genişlikte kırpık (saniye kayboluyor): Traces Start time 23 kar. 126 px içeriğe (1280'de 109), 4 genişlikte de 50/50; Logs Time 19 kar. 126 px içeriğe sığmıyor (Logs yalnız 1440'ta ölçüldü). 72 px sayısal kolon (48 px içerik) 7 kar. alıyor, ölçülen değer 8 kar.'e çıkıyor (Databases P99). Başlık kırpması: Traces deployment.environment/Duration/Status/Spans, Endpoints Method, Inbox Confidence, Databases Database.

## 4. Ad uzunlukları (yerel, 7 gün, karakter)

| Tür | Kaynak | Farklı | p50 | p95 | max |
|---|---|---|---|---|---|
| servis | `service_summary_5m` | 107 | 15 | 22 | 25 |
| pod | `entity_seen_5m.k8s_pod` | 228 | 18 | 20 | 29 |
| endpoint HTTP, yalnız demo | `spanmetrics_1m.http_route` | 32 | 18 | 31 | 39 |
| endpoint HTTP, kendi telemetrisi dahil | aynı | 367 | 29 | 41 | 55 |
| endpoint RPC/consumer | `spanmetrics_1m.name` | 127 | 25 | 34 | 39 |
| operasyon, yalnız demo | `operation_summary_5m.name` | 401 | 23 | 33 | 44 |
| operasyon, tümü | aynı | 694 | 26 | 39 | 59 |

**Temsilî değil.** Yerelde 107 servis, 228 pod var; ölçüm notuna göre prod'da 1000'den fazla servis, 20k'dan fazla pod var. Yerel pod adları elle verilmiş kısa adlar; Deployment pod adının hash ekleri yerelde yok, prod etkisi ölçülmedi. HTTP rotalarının 335/367'si Coremetry'nin kendi rotaları. Yerel değerler yalnız alt sınır. Sütun sınırı prod ölçümü gelmeden sabitlenmemeli. Prod salt-okunur sorgu kalıbı:

```sql
-- T/C/W: servis service_summary_5m/service_name · pod entity_seen_5m/k8s_pod
-- HTTP spanmetrics_1m/http_route, W: AND kind NOT IN ('client','producer')
-- RPC spanmetrics_1m/name, W: AND kind IN ('server','consumer') AND http_route = '' · operasyon operation_summary_5m/name; 30 sn'de bitmezse INTERVAL 6 HOUR
SELECT count() AS distinct_n, quantiles(0.5, 0.95, 0.99)(lengthUTF8(x)) AS p50_p95_p99,
       max(lengthUTF8(x)) AS max_len
FROM (SELECT DISTINCT C AS x FROM T
      WHERE time_bucket >= now() - INTERVAL 1 DAY AND C != '' W)
LIMIT 1 SETTINGS max_execution_time = 30
-- pod yedeği (VM serilerinde pod = host_name): FROM spans, time >= now() - INTERVAL 1 HOUR, iç LIMIT 200000
-- En uzun 5 değer yalnız maskeli biçimle: replaceRegexpAll ile [a-z]→a, [A-Z]→A, [0-9]→9; gerçek ad belgeye yazılmaz
```

## 5. FAZ 2/3 girdileri

### 5.1 ListPage yuva eşlemesi (öneri; `ListPage` repoda yok, FilterBar'da `saved`/`actions` yuvası var: `FilterBar.tsx:27,29`)

| Sayfa | search | filters (+ More) | saved | actions | primaryAction | resultInfo | viewOptions |
|---|---|---|---|---|---|---|---|
| Services | ServicePicker | owner team, Technology, Errors only + More: Min spans, Min P99, SRE team, cluster, namespace | yeni (K9) | Reset | Search (K1) | "This page of N" + sıralama metni (Pager'dan) | Δ prior, kolon menüsü |
| Traces | OperationPicker | Service, Min/Max ms, Errors, Root; FilterQueryBox (K5) | Saved ▾ (grafikten) | Reset, CSV | Search | "N total · sorted by" (Pager'dan) | Traces/Aggregated/Shapes, Columns, Add column |
| Logs | KQL | Service, Cluster, seviye (K5) + More: "+ Filter" içeriği | Saved ▾ | Live tail (K7), Doğal dille, Share, Reset | ↻ / Search | "N hits" | Logs/Desenler/Şablonlar, grupla, Columns, Görünüm ▾ |
| Endpoints | path SearchField | Service, cluster + More: Source | bar → compact | Worst by impact | yok (K2) | "Top N" + toplam satırı tek satır; limit (K8) | Group by shape, Compare, Columns |
| Inbox | SearchField | STATUS, Team, PRIORITY, KIND + More: bugünkü içerik | bar → compact (More dışına) | Manage alert rules, Breakdown | yok (K2) | sayım cümlesi + capped rozetleri | kolon menüsü |
| Databases | tek arama (K6) | dbsys, dbname | bar → compact | All statements, Clear | yok (K2) | "N of M" | Compare, kolon menüsü |

### 5.2 Kolon türü başlangıç sınırları (öneri: servis/pod 24, endpoint/operasyon 32, mesaj 40, trace ID 12 kar.)

- **Servis 24:** p95'te tutuyor (yerel p95 22), max 25'te 1 kar. aşıyor. Bugünkü kolonlar altında kalıyor: Logs 17, Endpoints 17 kar. Services'te ad + teknoloji çipi P95 34, çip ayrı yer istiyor.
- **Pod 24:** yerel p95 20 için tutuyor, max 29 için tutmuyor; prod hash ekleri ölçülmedi. Logs Pod bugün 16 kar., metin 31/100 kırpık.
- **Endpoint 32:** demo HTTP p95 31 tutuyor; RPC p95 34 ve kendi telemetrisi dahil p95 41 tutmuyor. Traces http.route 14 kar. (23/50 kırpık), Endpoints Path 44 kar. (0 kırpık).
- **Operasyon 32:** tutmuyor, sınırda (demo p95 33, tümü 39). Traces Name 1440'ta 26 kar.
- **Mesaj 40:** taban olarak bile yetmiyor: Logs Message P50 41, P95 109, bugün 30 kar. (96/100 kırpık). Esneyen kolon olmalı.
- **Trace ID 12:** tutuyor (Logs metni 9 kar., metinde kısaltılmış; kapasite 13).
- **Öneride olmayan türler:** zaman damgası (Traces 23 kar., ölçülen 4 genişlikte kırpık; Logs 19 kar., 1440'ta kırpık) ve sayısal (72 px kolon 7 kar. alıyor; ölçülen max Databases P99 8, Services P99 10 kar.).
- **px çevrimi için ölçülen:** karakter genişliği mono 12 px 7.2, mono 11.5 px 6.9, Inter 12 px 6.1 (ad) – 7.1 (rakam); hücre dolgusu 24 px. `fitFloor` esneyen tabanı 160 px (`dataTable.ts:416`) mono 12 px'te ≈18 kar.

### 5.3 Açık kararlar (şablona sığmayanlar)

1. **K1** Services "Search" yeri v0.10.1332'de operatörün onayladığı mockup'tan geliyor; `q` 350 ms'de kendiliğinden yazılıyor, diğer filtreler anında uygulanıyor. Düğme en sağa mı taşınsın, kalksın mı?
2. **K2** Ana düğmesi olmayan sayfalarda (Endpoints, Inbox, Databases) sağ uç boş mu kalsın? Pager "Next →" tek ana düğme kuralına dahil mi (Pager.tsx sözleşmesi)?
3. **K3** Kıyas kipleri (Services Δ prior, Endpoints ve Databases Compare vs prior) filtre mi, görünüm mü?
4. **K4** T8 eşlemesi: Traces satırında eylem yok, ⋯ sütunu eklensin mi? Services pin yıldızı "satırda en çok bir ikon" kuralına mı girer? Inbox Take it ve Real/Noise ⋯ menüsüne mi taşınsın?
5. **K5** İkinci filtre girişleri kalsın mı: başlık hunileri (Traces, Endpoints, Databases; Endpoints Method/Status yalnız orada), Traces FilterQueryBox + Quick, Logs alan paneli + histogramdaki seviye çipleri?
6. **K6** Databases'te üç tablo var. Tek ListPage mi olsun? Şeritteki iki arama ve `?msys` ile üstteki `?dbsys` birleşsin mi? Birleşirse URL anahtarı değişir.
7. **K7** Kip ve kapsam sekmelerinin yeri: Logs Live tail; sekmeler Endpoints HTTP/RPC, Inbox Problems/Signals, Logs Desenler. Bunlar ListPage üstünde sekme mi, viewOptions mı?
8. **K8** Sayfalaması olmayan sayfalar: Endpoints limit select (100…10000), Inbox sunucunun 300 satırlık üst dilimi (capped rozeti), Databases tüm satırlar. Limit resultInfo yanında mı, pager bölgesinde mi?
9. **K9** Services'e kayıtlı görünüm eklensin mi? Yeni `page='services'` anahtarı gerekir; şema değişmez.
10. **K10** Reset ve Clear yarım sıfırlıyor: Services cluster/namespace/compare'i, Databases `q`/`msys`'i silmiyor. Bu davranış değişsin mi? (Davranış değişikliği.)
11. **K11** Grafik bantları (Traces hacim/gecikme kartı, Logs histogram) şablonda filtre satırının üstünde ayrı bir yuva mı olsun?
12. **K12** Açıklama paragrafları (Inbox üstü, Databases bölümleri, Endpoints alt notu) HelpTip'e dönüşsün mü? 7'nin kapsamında mı, ayrı mı?
13. **K13** Kolon sınırları prod ad ölçümü (§4 sorgusu) gelmeden sabitlenmesin. Zaman ve sayısal türleri öneriye eklensin mi?
14. **K14** §4.1 "liste sayfasında native `<select>` yok" kuralı 7'de mi uygulansın (`filterControlRatchet`)? 6 sayfada native select/number/checkbox var.

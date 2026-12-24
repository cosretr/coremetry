# Entity deneyimi denetimi: cluster, pod, iş yükü, endpoint, veritabanı (Faz 0, 2026-12-24)

Durum: DENETİM. Kod, test, ayar değişmedi. Taban: `v0.10.2690` (40c8d0c98) + çalışma ağacındaki 2691.
Operatör isteği: "cluster, pod, deployment, endpoint ve veritabanı üzerinde kullanıcı entity modeline göre
entegre bir deneyim yaşasın; pod CPU grafiklerinde OpenShift kadar iyi, diğer konularda Dynatrace gibi olsun."
İşaretler: **[K]** kodda okundu · **[Ö]** sayıldı (tanım §0) · **[V]** varsayım · "doğrulanmadı" = bakılmadı.
Yollar aksi yazmadıkça `frontend/src/` altındadır. Tarayıcıda hiçbir şey denenmedi; prod Thanos'a sorulmadı.

## Özet

Geçiş matrisi, sayfa iskeleti, pod grafikleri ve dört Dynatrace konusu koddan ölçüldü. En önemli bulgu şu:
aynı varlığın birden çok hedefi var ve hangisine düşüldüğü tıklanan yere bağlı. Namespace iki ayrı sayfaya,
iş yükü bir sayfa içi süzgece ya da grafiksiz genel kayıt sayfasına gidiyor, cluster sayfasındaki node satırı
hiçbir yere gitmiyor, veritabanı sayfası çağıran pod'un adını yazıyor ama bağlamıyor. Servis, endpoint ve pod
için ayrıca iki görünüm yaşıyor ve yeni görünüm varsayılan olarak açık; endpoint'ten pod'a geçiş yalnız yeni
görünümde var. Pod grafiklerinde OpenShift'e göre eksik olan container kırılımı, throttling, RSS, ağ serisi,
dosya sistemi ve yığılmış görünüm; bunların çoğu tek pod seçicili birkaç ek Thanos sorgusuyla kapanır.
Önerilen karar: yeni sayfa ailesi kurmadan önce bağlantıları tek hedefe indirmek ve pod grafiklerini iki
görünümün ortak bileşeni `ThanosTrendPanel` içinde büyütmek; sekiz dilim, her biri tek sürüm.

## Bugünkü durum

### 0. Sayım tanımları
| Kimlik | Tanım |
|---|---|
| Ö1 | Bağlantı taraması: sayfa dosyasında `EntityLink to=\|podDetailPath\|entityHref\(\|serviceHref\(\|Link to=`; "yok" = 0 eşleşme |
| Ö2 | Thanos metrik taraması: `rg 'container_cpu_cfs\|container_memory_rss\|container_fs_\|container_network_\|kube_resourcequota' internal/thanos -g '!*_test.go'` |
| Ö3 | Elle cluster adresi: ``rg "[`'\"]/clusters\?" frontend/src -g '!*.test.*'`` → 5 (3 yeni görünüm, 2 üretici) |

### 1. İki görünüm (`EntityViewGate`)
- Kapsam üç rota: `/service`, `/endpoint`, `/pod` (`App.tsx:185,197,215`). `/database`, `/entity`, `/clusters`,
  `/messaging/topic`, `/external/host` tek görünümlü (`App.tsx:205-218`). [K]
- Kurulum anahtarı varsayılan AÇIK: `internal/chstore/entity_view_settings.go:60` (`NewView: true`),
  `internal/api/entity_view_settings.go:9-12` ("v0.10.2503, operatör: Aç"). Tarayıcı tercihi varsayılan `new`
  (`lib/entityView.ts:30-33`). Yani bugün varsayılan yeni görünümdür. [K]
- Klasik sayfaya düşen adresler: `?sig=1`, `cluster` ya da `namespace` taşımayan pod bağlantısı, boşluklu
  servis adı (`lib/entityView.ts:58-66`). Kullanıcı "Klasik görünüm"e basarsa o tarayıcı klasikte kalır
  (`features/entityTrio/frame.tsx:191`, `pages/Pod.tsx:294`). [K]
- Yeni görünüm klasik bileşenleri gömer (`features/entityTrio/PodPage.tsx:22,37-45`, `ServicePage.tsx:27,47,254`).
  Ortak bileşende yapılan iş iki görünüme gider; kabukta (`frame.tsx`, `Pod.tsx`) yapılan iş iki kez yapılır.
- İşlev eşlemesindeki beş soru (S1, S2, E1, E2, P1) cevapsız: `docs/frontend/entity-trio-parity.md:91-98`.

### 2. Geçiş matrisi [Ö1]
Hücre: **T** tam sayfaya bağlantı · **G** genel kayıt sayfası (`/entity?id=`) · **S** sayfa içi süzgeç ·
**M** düz metin, bağlantı yok · **B** boş kart · **—** yok. Sütun = hedef.

| Kaynak sayfa | cluster | node | namespace | iş yükü | pod | servis | endpoint | veritabanı |
|---|---|---|---|---|---|---|---|---|
| Cluster `/clusters?cluster=` | . | M (1) | T (2) | G (3) | T (4) | T (5) | — | — |
| Namespace A `/clusters?…&namespace=` | T | M (6) | . | S (7) | T | T (8) | — | — |
| Namespace B, node, iş yükü `/entity?id=` | T | — | G | — | T (9) | T | — | — |
| Pod klasik | T | G | G (10) | G | . | T | — | — |
| Pod yeni | T (11) | G | M/G (12) | G | T | T | T (13) | B (14) |
| Servis klasik | doğrulanmadı | G | — | G (15) | T | . | T | T (16) |
| Servis yeni | T (11) | G | M | G | T | . | T | T |
| Endpoint klasik | — | — | — | — | — (17) | T | . | — (18) |
| Endpoint yeni | T (11) | M (19) | M | M (19) | T (20) | T | . | — |
| Veritabanı `/database` | — | — | — | — | M (21) | T (22) | — | . |
| Kuyruk, dış host | — | — | — | — | — | T (23) | — | — |

1. Nodes tablosunda satır adresi yok, hücre düz `span` (`pages/Clusters.tsx:924-928,1212`); `NodeHeatmap` tıklanmaz.
2. Satır aynı sayfada namespace detayını açar (`Clusters.tsx:969`); aralık korunur.
3. Yalnız Kapsama sekmesinden, aralık taşınmaz (`pages/clusters/CoveragePanel.tsx:185,193`).
4. `podDetailPath`: cluster, namespace, servis, aralık taşır; ortam taşımaz (`Clusters.tsx:217-221,1010`).
5. Servis hücresi, aralık var, ortam yok (`Clusters.tsx:1262`).
6. Pod tablosunun Node sütunu düz metin (`pages/clusters/NamespaceDetail.tsx:223`).
7. İş yükü satırı `?deployment=` yazar, pod tablosunu süzer; sayfa açmaz (`NamespaceDetail.tsx:182`, `Clusters.tsx:945-949`).
8. İş yükü satırında servis bağlantısı, sunucunun entity cevabından (`NamespaceDetail.tsx:100-101,190`).
9. Yalnız span gönderen pod'lar, ilk 200 (`pages/EntityDetail.tsx:254-259`).
10. Kimlik zinciri namespace'i B sayfasına götürür, A'ya değil (`pages/pod/PodIdentityLine.tsx:60`).
11. Elle yazılmış `/clusters?cluster=<span cluster değeri>`; aralık yok (`features/entityTrio/frame.tsx:219`,
    `tables.tsx:57`, `ServicePage.tsx:126`). `/clusters` Remote Cluster adı ya da kimliği bekler
    (`internal/thanos/cluster_identity.go:179-184`); iki değerin ayrıştığı kurulumda sonuç doğrulanmadı.
12. Başlıkta namespace düz metin (`frame.tsx:220`); Genel kartındaki zincirde B sayfası.
13. Dolaylı: servis satırı açılınca servisin endpoint'leri, "pod kırılımı yok" notuyla (`PodPage.tsx:374-390`).
14. "Dışarı çağrılar" kartı boş durum (`PodPage.tsx:270`; `features/entityTrio/info.ts:84`).
15. `pages/service/ServiceInfraTab.tsx:443`, `ServicePodsTable.tsx:171,178`.
16. `components/ServiceNeighbors.tsx:216`; aralık var, ortam yok.
17. `pages/EndpointDetail.tsx` ve `pages/endpoints/` içinde pod hedefi 0 eşleşme.
18. Zaman dağılımı satırlarında veritabanı hedefi 0 eşleşme; yalnız servis (`pages/endpoints/OperationCardSection.tsx:126`).
19. Yığın listesinde node ve iş yükü sabit "bilinmiyor" (`features/entityTrio/EndpointPage.tsx:137-138`).
20. `/api/endpoints/split?by=k8s.pod.name` + servis pod satırları (`EndpointPage.tsx:122,158-165`; `data.ts:387-393`).
21. Çağıranlar tablosunda Pod sütunu var, değer düz metin (`pages/databases/detailSections.tsx:529,763`). Satır
    yalnız servis + pod adı taşır, cluster ve namespace yok (`internal/chstore/dependencies.go:181-188`).
22. Aralık var, ortam yok; aynı satırdaki log bağlantısı ortamı taşıyor (`detailSections.tsx:501,509`).
23. `pages/ExternalHostDetail.tsx:282` (aralık + ortam), `pages/messaging/KafkaConsumersTable.tsx`.

**Aynı varlık, farklı hedef** [K]:
| Varlık | Cluster sayfasından | Entity bağlantısından |
|---|---|---|
| Namespace | A: iş yükleri, pod'lar, kutular, grafik, alarmlar (`NamespaceDetail.tsx`) | B: etki şeridi, servis tablosu, pod × servis, ömürler (`EntityDetail.tsx:395-424`) |
| İş yükü | sayfa içi süzgeç | `/entity?id=wl:` genel gövde; grafik, replika, rollout, problem yok (`EntityDetail.tsx:197-198` yalnız node ve namespace paneli) |
| Node | bağlantı yok | `/entity?id=node:` CPU, bellek trendi (`EntityDetail.tsx:328-393`) |
| Cluster | `?cluster=<ad>` (`lib/entityHref.ts:41-44`) | yeni görünümde span cluster değeri (not 11) |

İş yükünün tam sayfası yok. Verisi dağınık duruyor: replika, durum, CPU, bellek satırı (`NamespaceDetail.tsx:122-129`),
pod başına trend `/api/clusters/deploy-trend` (`internal/api/api.go:621`), servisleri ve pod'ları
`/api/entity/neighbours` (`internal/api/entity_neighbours.go:92-109`). Rollout bağlantısı yalnız kayıt
bulunamayınca çıkıyor (`EntityDetail.tsx:92-106`).

### 3. Bağlam taşıma [K]
| Üretici | aralık | ortam | cluster | an (`at`) | Kanıt |
|---|---|---|---|---|---|
| `serviceHref` | var | çağıran verirse | yok | yok | `lib/serviceHref.ts:38-76` |
| `endpointDetailHref` | var | var | var | yok | `pages/endpoints/endpointParam.ts:45-49` |
| `databaseDetailHref` | var | var | yok | yok | `pages/databases/databaseParam.ts:28-30` |
| `podDetailPath` | var | yok | kimlikte | var | `pages/service/podDetailPath.ts:13-23` |
| `entityHref` (node, ns, iş yükü) | var | yok | kimlikte | var | `lib/entityHref.ts:14-22,46-49` |
| yeni görünüm `hopHref` | var | var | çip | var (`t`) | `features/entityTrio/model.ts:170-179,265-282` |
| yeni görünüm cluster bağlantısı | yok | yok | span değeri | yok | not 11 |

Yeni görünümün geçişi ayrıca kapsam çipini ve iz yolunu taşır; klasik üreticilerde karşılığı yok.

### 4. Sayfa iskeleti [K]
| Sayfa | Başlık | Sağlık (Problem) | Problemler | Olay / deploy | İlişkiler | Log | Trace | Grafik |
|---|---|---|---|---|---|---|---|---|
| Servis, endpoint, pod yeni (`entityTrio/frame.tsx:166-209`) | ortak | var (a) | sekme | sekme | yığın + sekme | sekme | sekme | var |
| Servis klasik | kendi | var | şerit | var | var | var | düğme | var |
| Endpoint klasik | kendi | yok | exception'lar | grafik bölgesi | çağıranlar | yok | var | var |
| Pod klasik (`pages/Pod.tsx`) | kendi | yok (K8s durum sözcüğü) | yok | grafik işareti | zincir + kardeş cümlesi | var | var | var |
| Veritabanı (`pages/DatabaseDetail.tsx:199-264`) | kendi | yok | sayfa sonunda | yok | çağıran servisler | satır bağlantısı | bağlantı | var |
| Namespace A | `h2` + cümle | yok | Prometheus alarmı (b) | yok | iş yükü + pod | yok | yok | kapalı bölüm |
| Namespace B, node | yalnız Topbar | yok | yok | yok | zincir + servisler | rozet (c) | yok | var |
| İş yükü | yalnız Topbar | yok | yok | yok | zincir + servisler | rozet (c) | yok | yok |
| Cluster | cümle | durum sözcüğü | Prometheus alarmı (b) | yok | sekmeler | yok | yok | var |

(a) Pod'da Problem pod ADIYLA eşleşir, cluster ve namespace'e bakılmaz (`features/entityTrio/health.ts:27-28`);
endpoint'te Problem alanı olmadığı için servisten devralınır (`health.ts:33-35`). (b) `AlertsPanel` Prometheus
`ALERTS` serisidir, Coremetry Problem'i değildir (`NamespaceDetail.tsx:91-96,239-244`). (c) Yalnız "log var / yok"
rozeti, bağlantı değil (`EntityDetail.tsx:177-178`).

### 5. Pod CPU, bellek, ağ: OpenShift ile karşılaştırma
Bugünkü yük: pod sayfası `/api/clusters/pods/detail` ile 2 range sorgu atar, restart varsa 3
(`internal/api/thanos_handlers.go:208,218`; `internal/thanos/client.go:2355-2368`); 60 sn önbellek. İstek ve limit
çizgileri ayrı uçtan, pod satırından gelir.

| OpenShift'te | Bizde | Kanıt | Kapatmak için: veri, sorgu, Thanos sınıfı |
|---|---|---|---|
| CPU kullanım + istek + limit çizgisi | VAR; tek seri (container toplamı). Pod satırı yoksa çizgi yok | `pages/clusters/TrendPanel.tsx:49-51,148-150`; `internal/thanos/promql.go:117-121` | çizgiyi satırdan bağımsız kılmak: +1 anlık, tek pod; düşük |
| Container kırılımı | YOK | `promql.go:119,125` (`sum(...)`) | veri aynı metrikte; `sum by (container)`; +0 sorgu, seri = container sayısı; düşük |
| CPU throttling | YOK; yeni görünümde boş kart | `PodPage.tsx:456`; metrik adları `internal/thanos/pod_family.go:49-52`, dedektör `internal/ml/pod_cpu_throttle.go:85` | grafik sorgusu yeni; +1 range, tek pod; düşük |
| Bellek working set + istek + limit | VAR | `TrendPanel.tsx:154-156`; `promql.go:123-127` | yok |
| Bellek RSS, cache | YOK | Ö2: `container_memory_rss` 0 eşleşme | sorgu yeni; +2 range, tek pod; düşük; prod'da seri doğrulanmadı |
| Ağ rx/tx serisi | YOK; iki anlık sayı | `PodPage.tsx:457-459`; `pages/Pod.tsx:399-401` | metrik ailesi kullanılıyor (`promql.go:488-492,584-591`); tek pod range sorgusu yeni; +2; düşük |
| Dosya sistemi | YOK | Ö2: `container_fs_` 0 eşleşme | sorgu yeni, önce yoklama; seri kurulumda olmayabilir; doğrulanmadı |
| Yığılmış görünüm | YOK (çizgi) | `TrendPanel.tsx:148`; `components/chart/CorePanel.tsx:358` `viz: 'stacked'` var, `MultiLineChart` geçirmiyor | +0 sorgu; grafik seçeneği |
| Namespace'te pod başına seri | VAR; ortalama CPU'ya göre ilk N, notla | `promql.go:466-476`; `TrendPanel.tsx:134-138` | istek / limit toplam çizgisi yok (`TrendPanel.tsx:150`); +0 sorgu, özet zaten taşıyor (`pages/clusters/nsDetailModel.ts:137-149`) |
| İş yükünde pod başına seri | KISMEN; yalnız Servis › Infrastructure | `internal/api/api.go:621`; `promql.go:569-599` | iş yükü sayfasında yok; pod seçimi ad önekiyle (`pod=~"<ad>-.*"`), entity kuralına aykırı; +2..4 range, seri = replika; orta |
| CPU ve bellek quota tablosu | KISMEN; namespace ve iş yükü satırlarında kullanım / istek / limit % | `NamespaceDetail.tsx:127-129,138-139,224-225` | pod'da container başına yok; +2 anlık; düşük |
| Restart ve deploy işaretleri | VAR (OpenShift'te yok) | `TrendPanel.tsx:84-102` | yok |

### 6. Dynatrace ile dört konu [K]
| Konu | Bizde var | Eksik |
|---|---|---|
| İlişki görünümü ("runs on / calls") | Yeni görünümde yığın listesi node › iş yükü › pod › servis › endpoint (`PodPage.tsx:196-202`); servis komşuları; her tür için `GET /api/entity/neighbours` (`entity_neighbours.go:54-120`) | Uç önyüzde yalnız host bağı için kullanılıyor (`pages/service/ServiceHostInfra.tsx:35`). Node, namespace, iş yükü, veritabanı sayfasında ilişki kartı yok; endpoint yığınında node ve iş yükü boş |
| Sayfa başında problem bağı | Servis (iki görünüm), yeni endpoint ve pod | §4: klasik pod, veritabanı (sayfa sonunda), node, namespace, iş yükü, cluster'da yok |
| Bağlam taşıma | §3 | ortam çoğu üreticide düşüyor; cluster bağlantısı hiçbir şey taşımıyor |
| Arama (⌘K) | Sayfa, servis, endpoint, operasyon, dış host, pod (`lib/palette/groups.ts:9-15`) | Pod araması en çok 3 cluster'a bakar (`lib/palette/usePaletteNav.ts:14,47`). Namespace, iş yükü, node, veritabanı, cluster aranmıyor; `/api/search` türleri de bunları içermiyor (`internal/api/search_query.go:47`). Namespace araması yalnız `/clusters` içinde (`pages/clusters/NamespaceSearch.tsx`) |

### 7. En önemli boşluklar (önem sırasıyla)
1. Namespace'in iki sayfası var; pod ve trace bağlantıları zayıf olana (B) gider.
2. İş yükünün tam sayfası yok; cluster sayfasında satır bir süzgeç, entity bağlantısında grafiksiz kayıt.
3. Pod CPU grafiğinde container kırılımı ve throttling yok; yeni görünümde throttling kartı boş duruyor.
4. Veritabanı → çağıran pod: ad yazılı, bağlantı yok; satırda cluster ve namespace taşınmıyor.
5. Endpoint → pod yalnız yeni görünümde; klasik endpoint sayfasında pod'a hiç geçiş yok.
6. Cluster sayfasında node satırı ve namespace detayındaki Node hücresi bağlantı değil.
7. Yeni görünümün cluster bağlantısı elle yazılmış, aralığı düşürüyor, kimliği span değerinden kuruyor.
8. Pod → veritabanı ve pod × endpoint kırılımı için hazır kaynak yok (boş kart).
9. Sayfa başı Problem bağı altı sayfa türünde yok; pod'da Problem ad eşleşmesiyle bağlanıyor.
10. ⌘K namespace, iş yükü, veritabanı bulmuyor; pod araması ilk 3 cluster'la sınırlı.

## Seçenekler ve önerilen karar

**A (önerilen): önce bağ, sonra sayfa.** Yeni sayfa ailesi kurulmaz. Bağlantılar `entityTargetHref`
(`lib/entityKinds.ts:122-133`) arkasında tek hedefe iner; pod grafikleri iki görünümün ortak bileşeni
`ThanosTrendPanel` içinde büyür; iş yükü mevcut `/entity` sayfasına bir panel olarak eklenir. Maliyet sekiz
küçük dilim. Risk düşük: klasik işlev düşmez, Servis Overview'a dokunulmaz, değişiklikler tembel sayfa
parçalarında kalır. Gerekçe: en kötü on boşluğun yedisi sayfa değil bağlantı ya da tek bileşen eksiği.

**B: yeni görünümü öteki türlere genişletmek** (iş yükü, namespace, node, veritabanı için `TrioFrame`).
Tutarlılık en yüksek olur; ama her tür için işlev eşleme tablosu ve mockup gerekir, iki görünümlü sayfa sayısı
üçten yediye çıkar, cevapsız beş eşleme sorusu büyür. Operatör iki görünüm kararını vermeden başlanmamalı.

**C: yalnız bağlantı ve arama.** En ucuzu; pod grafiği isteğini karşılamaz.

Bütçe kısıtı her seçenekte aynı: giriş paketi 167,3 / 170 KB, CSS 51,7 / 52 KB (operatör bilgisi; sınırlar
`frontend/scripts/bundle-budget.mjs:28,47`). Yeni CSS `globals.css`'e değil, tembel parçanın kendi dosyasına
yazılır (emsal `features/entityTrio/index.tsx:6`). `.cl-*` sınıfları `globals.css`'te yaşadığı için cluster
ve pod grafiği dilimlerinde bu ayrım zorunludur.

## Kapsam dışı
- Servis Overview düzeni (operatör kararı: klasik kalır) ve yeni görünümün sekme sırası.
- Kuyruk ve dış host sayfalarının iç yapısı; matriste yalnız birer satır.
- `/e/<tür>/<kimlik>` adres şeması; v0.10.2498 ile kaldırıldı (`docs/DECISIONS.md:16313`).
- ClickHouse'ta yeni rollup: pod × veritabanı ve pod × endpoint kırılımı ayrı `/spec` ister (boşluk 8).
- CoSRE araçları, alarm ve dedektör davranışı; node dosya sistemi ve taint kolonları (`clusters-shadcn-plan.md` §3).

## Dilim planı
Her dilim tek sürüm. D1–D5 birbirinden bağımsız; D6 → D5'e, D7 → D1'e bağlı. "Thanos" sütunu ek sorgu sayısıdır.

| # | Kapsam ve dosyalar | Giriş ölçütü | Çıkış ölçütü | Thanos / veri | Koruma | Risk |
|---|---|---|---|---|---|---|
| D1 | Tek hedef: node satırı ve Node hücresi bağlantı olur; yeni görünümün üç cluster literali üreticiye geçer, aralık taşınır; başlıktaki namespace bağlantı olur; veritabanı çağıran servis bağlantısı ortamı taşır. `Clusters.tsx`, `NamespaceDetail.tsx`, `entityTrio/{frame,tables,ServicePage}.tsx`, `databases/detailSections.tsx`, `lib/entityHref.ts` | soru 2 | Ö3 sayımı 5 → 2; matris notları 1, 6, 11, 12, 22 kapanır | 0 | Ö3 için pin testi; `a11y.rowSites`; `entityHref.test` | Düşük. Node kimliği cluster kimliği ister; cluster sayfası adı biliyor, çözüm yolu doğrulanmadı |
| D2 | Çağıran pod bağlantıları: `DBCallerBreakdown`'a cluster + namespace; `/database` Pod hücresi bağlantı; klasik endpoint kırılımında pod değerleri bağlantı. `internal/chstore/dependencies.go`, `databases/detailSections.tsx`, `endpoints/detailSections.tsx` | soru 1 (klasik endpoint) | boşluk 4 ve 5 kapanır; host yedeğinden gelen ad bağlanmaz | 0; CH'de aynı sorguya 2 gruplama alanı (sorgunun kaynağı bu denetimde okunmadı) | Go tablo testi; satır bağlantı testi | Orta: gruplama satır sayısını artırır, ölçülmedi |
| D3 (v0.10.2696 GEMİDE) | Pod grafikleri 1: container kırılımı, throttling grafiği, satırdan bağımsız istek / limit çizgisi. `internal/thanos/{promql,client}.go`, `thanos_handlers.go:180-224`, `clusters/TrendPanel.tsx`, `trendSeries.ts`, `PodPage.tsx:456` | soru 4 | iki görünümde aynı grafik; boş throttling kartı kalkar | sayfa açılışı 2 → 4 (tek pod, 60 sn önbellek) | promql altın testi; `TrendPanel.zeroBase`; eski `trend` alanı korunur | Düşük. CFS serisinin prod'da varlığı [V] |
| D4 | Pod grafikleri 2: RSS / cache, ağ rx/tx serisi, yoklamalı dosya sistemi; kapalı bölümde, açılınca çekilir. Aynı dosyalar + `pages/Pod.tsx:397-401` | D3 | veri yoksa kart çizilmez; anlık ağ satırı seriye döner | bölüm açıkken +4, dosya sistemi +1 | "kapalıyken istek yok" testi (`Pod.sections` emsali) | Düşük |
| D5 | Çok-pod grafiği: yığılmış görünüm seçeneği + namespace istek / limit toplam çizgisi. `TrendPanel.tsx`, `components/MultiLineChart.tsx`, `NamespaceDetail.tsx` | yok | seçim adreste; varsayılan bugünkü çizgi | 0 | render testi | Düşük |
| D6 | İş yükü paneli: `/entity?id=wl:` içinde replika / durum, pod başına CPU ve bellek, tam pod listesi, rollout bağlantısı; namespace detayındaki satıra "sayfayı aç" (süzgeç kalır). Pod kümesi entity üyeliğinden. `pages/EntityDetail.tsx`, `NamespaceDetail.tsx`, `internal/thanos/promql.go:569-599`, `thanos_handlers.go` | soru 3, D5 | boşluk 2 kapanır; ad öneki seçicisi bu yolda kullanılmaz | +2 range (pod başına, en çok 8 seri) + mevcut `/deployments` | Go testi; EntityDetail render testi | Orta: sayfa `EntityDetail.tsx` içinde büyür |
| D7 | Sayfa başı Problem satırı + ilişki kartı: node, namespace, iş yükü, veritabanı, klasik pod. Kaynak mevcut uçlar (`/api/entity/neighbours`, açık Problem listesi). `pages/EntityDetail.tsx`, `DatabaseDetail.tsx`, `Pod.tsx`, yeni `components/coremetry/entity/` parçası | D1 | §4'te "Sağlık" ve "İlişkiler" sütunları dolar | 0 | `HealthDot` tek tanım testi; kart boşken çizilmez | Orta: pod'da ad eşleşmesi (not a) düzeltilmeden çoğaltılmamalı |
| D8 | ⌘K: namespace, iş yükü, veritabanı grupları; pod araması bütün cluster'ların canlı dizininden (emsal `internal/api/cluster_namespace_search.go`). `lib/palette/*`, yeni arama ucu | yok | 3 cluster sınırı kalkar | 0 (Redis canlı dizin) | palet sözleşme testi; `bundle:check` | Orta: palet kabukta; gövdenin giriş paketinde olup olmadığı doğrulanmadı |

## Operatör kararları
1. **İki görünüm.** Yeni görünüm varsayılan açık, klasik sayfalar da yaşıyor. Seçenekler: (a) ikisi de yaşar,
   iş ortak bileşenlerde yapılır; (b) klasik pod ve endpoint dondurulur, yalnız yeni görünüm gelişir;
   (c) klasik pod ve endpoint için kaldırma takvimi. Öneri: (a) şimdi, (c) için ayrı karar. Cevapsız kalırsa
   D2'nin klasik endpoint yarısı ve D7'nin klasik pod yarısı bekler.
2. **Namespace'in tek sayfası.** (a) `/clusters?cluster=&namespace=` (A) tek hedef olur, B'nin etki şeridi,
   servis tablosu ve ömürleri A'ya taşınır; (b) B kalır, A'dan B'ye bağlantı eklenir; (c) ikisi de kalır.
   Öneri: (a), taşıma tamamlanmadan bağlantı çevrilmez. Cevapsız kalırsa D1'in namespace kısmı bekler.
3. **İş yükü sayfası.** (a) mevcut `/entity` sayfasına panel; (b) namespace detayının içinde açılan görünüm;
   (c) önce mockup. Öneri: (c) sonra (a). Cevapsız kalırsa D6 bekler.
4. **Pod grafiklerinde varsayılan açık set.** (a) CPU (container kırılımlı), bellek, throttling açık; RSS, ağ,
   dosya sistemi kapalı bölümde: açılışta 4 Thanos sorgusu; (b) OpenShift gibi hepsi açık: açılışta 9 sorgu.
   Öneri: (a). Cevapsız kalırsa D3 (a) ile başlar, D4 bekler.

## Bayat satırlar
| Belge / yer | Diyor | Bugünkü kod |
|---|---|---|
| `features/entityTrio/index.tsx:3` | kurulum anahtarı "varsayılan kapalı" | varsayılan açık: `internal/chstore/entity_view_settings.go:60` |
| `docs/DECISIONS.md:16311` | "varsayılan KAPALI" | aynı kanıt; v0.10.2503 ile değişti |
| `features/entityTrio/info.ts:93` | istek / limit çizgileri "kaynak doğrulanmadı, boş durum" | çizgiler çiziliyor: `pages/clusters/TrendPanel.tsx:150,156`; boş olan yalnız throttling |
| `docs/frontend/entity-coherence-audit.md:616` | `BUDGET_KB = 164` | 170: `frontend/scripts/bundle-budget.mjs:28` |
| `docs/frontend/entity-coherence-audit.md` Kararlar, "Soru 3" | `/e/<tür>/<kimlik>` kabul | rota yok; `docs/DECISIONS.md:16313` "ayrı `/e/:kind/*` rotası kalktı" |
| `docs/frontend/entity-coherence-audit.md` §3.4, §3.6 | `EntityHeader`, `RelationsPanel` bileşenleri | ikisi de yok (yalnız `lib/entityKinds.ts:6` yorumu); üç türde karşılığı `features/entityTrio/frame.tsx` |
| `docs/frontend/clusters-shadcn-plan.md:3` | "Kod yok" | namespace detayı ve restart işaretleri gemide: `pages/clusters/NamespaceDetail.tsx`, `TrendPanel.tsx:61-63` |

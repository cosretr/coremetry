# Servis sayfası, Genel sekmesi: düzeltme ve iyileştirme planı (2026-12-25)

İstek (operatör, 2026-12-25): "Service overview sayfasındaki iyileştirmeleri de bak."
Mockup: `docs/frontend/mockups/servis-ozet.html` (1 problemi olan servis, 2 sağlıklı servis, 3 az verili servis, 4 okunamayan bölümler).
Bulgular v0.10.2714 kodundan okundu; 1. bölüm o günkü hâli anlatır.

## Durum (2026-12-26, v0.10.2721 dalı `servis-ozet`; yayınlanmadı)

Yedi karar da "evet" onaylandı. Kanıt testlerdir: tarayıcı, prod verisi, gerçek VictoriaMetrics etiketleri (H7) ve açılış süresi **doğrulanmadı**.

| Dilim | Durum | Plandan ayrılan |
|---|---|---|
| D1 "Sunucu" sekmesi | Bitti | |
| D2 Karolar | Bitti | Aralık değişince yeni cevap gelene dek "…": eski toplam yeni süreye bölünmez |
| D3 Okunamayan bölümler | Bitti | Satır üç karoyu da yazar (yanıt süresi, istek hızı, hata oranı) |
| D4 Ortam ve cluster | Bitti | Operasyon tablosu cluster'a daralmaz, "tüm cluster'lar" yazar |
| D5 Yük | Bitti | |
| D6 Üst şerit | Bitti | |
| D7 Pod sayıları, "Host'lar" | Bitti | |
| D8 Sorgu kartı, kronik hata | Bitti | Kronik oran, açık Problem yokken +1 `/services-red-metric` isteği (4. bölümde yoktu). Sorgular toplam süreye göre ilk 50'dir; ortalamaya göre sıralama yalnız onları dizer. Klasik sayfada ikinci operasyon kartı durur. Hata metriği yoksa başlık "(span)" yazar, metrik okunamadıysa oran yazmaz |
| D9 Yüzdeler | Bitti | |
| D10 Grafikler | Bitti | H16 v0.10.2717'de kapanmıştı |
| D11 Son sürüm cümlesi | Bitti | Yalnız kaynak metrikken; hata sayısı metrikten okunamıyorsa yalnız süre. Ortam ya da cluster seçiliyken cümle yok: sürüm listesi kapsam bilmez. Metin "Bu aralıktaki son sürüm" |
| D12 En çok artan operasyon, çağıran satırı | Bitti | Metin "en çok çağıran X (çağrı payı %62)": ek sayıya göre değiştiği için. Geçmiş aralıkta çağıran satırı yok (okuma hep şu anda biter). 10 dakikadan kısa aralıkta ve %5'in altındaki artışta operasyon cümlesi yok |


**Korunan kararlar:** yoğunluk azalmaz ("Tek-Bakış" reddi, DECISIONS.md:471). SLO satır değil, yalnız sayı. Çözülme süresi şeridi yok.
Metrikler VictoriaMetrics'ten, cluster metrikleri Thanos'tan. Operasyon tablosuna kıyas sütunu eklenmez (v0.9.67 reddi).
Details ve Infrastructure sekmeleri bu planın dışında: `service-tabs-plan.md` S0-S11'in hepsi GEMİDE, açık dilim yok.

Canlı sayfa `frontend/src/features/entityTrio/ServicePage.tsx` ("genel" sekmesi). `pages/Service.tsx` yalnız yeni görünüm kapalıysa ya da
adres yeni görünümde çizilemiyorsa görünür (`EntityViewGate.tsx`; varsayılan açık: `entity_view_settings.go`, `DefaultEntityView`).
Kısaltmalar: ET = `frontend/src/features/entityTrio`, PS = `frontend/src/pages/service`.

## 1. Bugün yanlış olanlar

| # | Ne oluyor | Kanıt |
|---|---|---|
| H1 | 25 Aralık'ta istenen "Sunucu" sekmesi yalnız klasik sayfada. Yeni görünümde sekme yok, `?tab=server` sessizce Genel'i açar. | ET/model.ts:21, 226-229; pages/Service.tsx:688; ET altında `ServiceServerTab` geçmiyor |
| H2 | Yan yana üç karo farklı süreyi ölçer: Response time bütün aralık, Throughput ve hata oranı yalnız son adım. 24 saatlik görünümde öğlenki hata akşam "0.00%" olur. İpucu ise "karolar pencere değeri" der. Kaynak span iken üçü de son adımdır. | PS/Overview.tsx:829, 775-777, 791, 837; i18n.tr.ts:5640. Karar değil: DECISIONS.md:7039 yalnız süre karosunu taşıdı |
| H3 | Değer yokken "0" yazar: yüklenirken, okuma hatasında ve istek yokken hata karosu "0.00%". Metrik değeri yoksa bütün span'lerin hatasına düşer ama adı "5xx, metrik" kalır. | PS/overviewKpi.ts:14-19; PS/Overview.tsx:791-793 |
| H4 | Problem listesi okunamazsa başlık "Açık Problem yok" der. | ET/ServicePage.tsx:90; ET/data.ts:75 (`error` dönüyor, okunmuyor) |
| H5 | Operasyon ya da pod listesi okunamazsa "trafik yok" / "operasyon görülmedi" / "veri yok" yazar. Sunucu da tek bölüm düştüğünde 200 ve boş liste döner; bu eksik yanıt 60 sn önbellekte kalır. | ET/ServiceClassic.tsx:230, 244-246; ET/ServicePage.tsx:207; internal/api/api.go:2256-2262, 2291-2293 |
| H6 | Ortam seçiliyken Throughput karosu ve grafiği bütün ortamların toplamıdır; sunucu bunu yanıtta söyler, ekran okumaz. | metricsource.go:638-640; service_metric_throughput.go:615; PS/Overview.tsx:1029 yalnız `/metric-red`'e bakar |
| H7 | Aynı durumda "Response time by route" ortamı `deployment_environment` etiketinde arar; karar kaydına göre etiket `deployment_environment_name`, değer önekli. Grafik boş kalabilir; aynı süzgeci kullanan süre karosunun mini eğrisi ve yedek değeri de (prod'da doğrulanmadı). | PS/RouteMetricCards.tsx:74-79; PS/Overview.tsx `rtTotalQ` (`filters: rtFilters`); vmetrics/promql.go:341; DECISIONS.md:7371 |
| H8 | Top endpoints, Top DB statements ve Pod'lar ortamı uygulamaz ve bunu söylemez. DB kartı seçili cluster'ı da almaz. | api.go:2167-2172, 2284; PS/OverviewTables.tsx:129-131; chstore/entity_queries.go:349 |
| H9 | Pod tablosunda "İstek", "Hata %" ve "Diğer pod'ların medyanına göre" bütün span'lerdir (DB çağrıları dahil); aynı satırdaki 95. yüzdelik yalnız gelen isteklerden. ⓘ paneli bunu yazar (ET/info.ts:36), tablo yazmaz. | ET/rows.tsx:25-29; chstore/entity_queries.go:324-327; api/entities.go:553. Gelen istek sayısı ve hatası okunuyor (entity_pod_latency.go:50-51) ama hata yanıta konmuyor, ortalama hiç okunmuyor |
| H10 | Sorgu kartı ortalama süreye göre dizer: iki kez koşan 3 sn'lik sorgu, sürenin çoğunu yiyen sorguyu 8 satırın dışına itebilir. "Time/req" istek başına değil, çağrı başına. Tek hata çubuğu sarartır. | PS/OverviewTables.tsx:119-124, 155, 189, 216; chstore/dbqueries.go:656 |
| H11 | Karodaki yüzde aralığın sonunu başıyla kıyaslar ama önceki dönemle kıyas gibi okunur ve renklenir. Compare açılınca yalnız Response time gerçek kıyasa döner. | PS/Overview.tsx:135-145, 205, 859-861, 972, 991 |
| H12 | Üst şerit en yeni Problem'i gösterir: 1 dk'lık P3, eski P1'i gizler; SLO alarmı başlık olabilir; üç günlük kayıt tarihsiz "14:05:10" yazar. | ET/frame.tsx:261-273; lib/inboxHref.ts:213-229 kuralı burada yok |
| H13 | Problemler sekmesindeki "SLO ↓" bağlantısının hedefi yeni görünümde yok; şerit her sekmeye çıkınca hedef başka sekmede kalır. | components/ServiceAttentionStrip.tsx (`#svc-slos`); hedef yalnız pages/Service.tsx:809 |
| H14 | Aynı sürüm iki kez işaretlenebilir; ikincisi yalnız "Rollout" der, sürüm adı düşer. | ET/tabs.tsx:244-247; ET/ServicePage.tsx:103; api/annotation_routes.go (başlıkta sürüm var) |
| H15 | Anomaliler bütün servislerin son 24 saatteki ilk 200 olayından süzülür: 7 günlük aralıkta "anomali yok" yanlış olabilir. | lib/queries/anomalies.ts:45-52; api.go:8682-8691 |
| H16 | Operasyon eğiliminin son çubuğu dolmamış dilimdir, düşüş gibi görünür. Aynı kusur Endpoint'te v0.10.2706 ile kapandı. | chstore/repo.go:1258-1320; chart_settled.go |
| H17 | "Son 1 saat" gibi göreli aralıkta servis paketinin önbelleği tutmaz: anahtarda yuvarlanmamış başlangıç ve bitiş var (sabit aralıkta tutar). Listede üzerine gelince yapılan ön yükleme boşa yük olur. | api.go:2175-2176; pages/services/useServicesPage.ts:314; aynı desen 6436-6438 |
| H18 | "katalog" yanında daha yoğun "katalog-worker" varsa paket servisin kendi satırını bulamaz (alt dize araması, 1 satır). | api.go:2226-2237; service_name_match.go:61-66 |
| H19 | Adreste `?cluster=` varken başlık yalnız o cluster'ı yazar, Genel'deki karolar, grafikler ve bütün tablolar ise her cluster'ı sayar. Aynı adres HTTP/GRPC sekmesinde süzülür. | ET/ServicePage.tsx:303 (`headClusters`), 261 (HTTP sekmesi); PS/Overview.tsx `sectionEnvScope(…, '')` |

## 2. Yapılacaklar, değer sırasıyla

1. **Sayılar doğru olsun** (H2, H3, H11): üç karo da seçili aralığın tamamını gösterir. İstek yoksa "—" ve "istek yok"; gerçek sıfır "0". Son adım değeri
   ipucunda durur. Kaynak span iken istek ve hata adımlardan toplanır (`useEntrySpanRed` gibi); P99 toplanamaz, karo "son adım" yazar. Yüzde Compare kapalıyken renksiz eğilimdir, açıkken üç karoda da önceki pencereye göredir; hata oranında fark yüzde değil puan yazılır.
2. **Okunamayan bölüm "yok" demesin** (H4, H5): sekmelerin üstünde tek satır, hangi bölümlerin okunamadığı ve "Yeniden dene".
3. **"Sunucu" sekmesi yeni görünümde** (H1): aynı gövde, aynı `?tab=server`, aynı açılış kuralı (`serviceLanding.ts`).
4. **Ortam ve cluster her yerde aynı** (H6-H8, H19): Throughput ve rota grafiği karolarla aynı eşleyiciyi kullanır, eşleyici cluster'ı da alır (HTTP sekmesi gibi);
   sorgu kartı ikisine daralır, pod kartı satırdaki cluster'a süzülür. Daralmayan kart başlığında "tüm ortamlar" / "tüm cluster'lar" yazar.
5. **Bozuk olan ilk satırda** (H12, H13): Inbox sıralı çok satırlı şerit geri gelir; satır doğrudan Problem'e ya da exception'a gider, SLO yalnız sayı;
   bağlantısı `?tab=problems#svc-slos` olur, çünkü SLO tablosu Problemler sekmesinde.
6. **Son sürüm bozdu mu:** aralıkta sürüm varsa tek cümle, önceki ve sonraki 10 dakika. Renk yalnız kötüleşen değerde.
7. **Ne yavaşladı:** Compare "prev window" iken tek cümle, toplam süresi en çok artan operasyon. Tabloya sütun eklenmez.
8. **Pod ve sorgu kartı doğru sıralansın, doğru saysın** (H9, H10).
9. **Gereksiz okuma kalksın** (bölüm 4).
10. **Küçük netlikler:** çağıran servis satırı (okuma ortam almaz: ortam seçiliyken "tüm ortamlar" yazar); hata oranı %5 ve üstüyken "Kronik hata %12, açık Problem yok" (onaylı S8, DECISIONS.md:18305, yeni
    başlığa hiç gelmemiş; oran Services listesindeki gibi önce metrikten); K8s dışı serviste "Host'lar"; endpoint'i olmayan serviste aynı operasyonlar iki kez çizilmez; boş durum cümleleri seçili dilde.

## 3. Bugün → yeni yer (işlev kaybı yok)

| Bugün | Yeni yer |
|---|---|
| İz yolu, başlık, sabitleme, ekip, sağlık kontrolü, ⓘ, Yığın, Loglar, Trace'ler, Şurada aç | Aynı |
| Ortam / cluster / namespace satırı, kapsam çipleri | Aynı |
| Tek satırlık Problem şeridi | Çok satırlı şerit (en çok 5 satır, sonra "+N daha"). Problemler sekmesindeki aynı şerit üsttekiyle birleşir, orada ikinci kez çizilmez |
| "No traces" notu | Aynı yer, seçili dilde |
| Karo ve grafiklerin ⋮ menüsü, süre karosundan Explore'a ve grafikten Metrikler'e geçiş, sürükleyip yakınlaştırma, banda tıklayınca olay ayrıntısı | Aynı |
| "View all" bağlantıları; endpoint, sorgu ve pod satırlarının hedefleri; sorgudaki veritabanı adından kataloğa geçiş | Aynı |
| 12 sekme ve sayıları | Aynı; ajanlı sunucu servisinde sonda "Sunucu" |
| Yakınlaştırma kıyas şeridi | Aynı |
| Üç karo ve mini eğrileri | Aynı yer ve boy; değer aralığın tamamı, son adım ipucunda |
| "Toplam istek" karosu (durum etiketi yoksa) | Aynı |
| Kaynak seçici, tesisat rotaları, Compare, kaynak / eksik / gRPC / ortam rozetleri | Aynı |
| Üç grafik, sürüm işareti, rollout, anomali bandı, sabit an | Aynı; bir sürüm bir işaret, sürüm adıyla |
| Operasyonlar: Tümü + ilk 4, Raw / Normalized, süzgeç, "Tüm operasyonlar" | Aynı |
| Top endpoints, altı sütun | Aynı |
| Endpoint yokken ikinci Operasyonlar kartı | Tek cümle; operasyonlar hemen üstteki tabloda (karar 6) |
| Top DB statements: çağrı, P99, ortalama, çubuk | Hepsi durur; "Toplam süre" eklenir, varsayılan sıra ve çubuk ona göre. Ortalamaya göre sıralama başlıktan |
| Pod tablosu, sekiz sütun, yan panel | Aynı sütunlar; istek, hata ve pod kıyası yalnız gelen istek, başlık "İstek (trace)". Bütün span'lerin sayısı yan panele iner |
| K8s dışı serviste "Pod'lar" | Aynı tablo ve sütunlar, başlık "Host'lar", ad host sayfasını açar; karışık serviste ikisi de. Trace yoksa bugün boş olan yere varlık modelindeki host adları |
| Çip seçiliyken kapsamlı şerit ve endpoint tablosu | Aynı |

## 4. Okuma maliyeti

| Okuma | Değişim |
|---|---|
| Hata karosu aralık değeri | +1 anlık VM sorgusu (`windowQueries.err5Count`); toplam istek zaten okunuyor. Compare açıkken +2 |
| Throughput / rota grafiği ortamı | Yeni istek yok; sayfanın çözdüğü ortam kullanılır. Önbellek anahtarına çözülen değer girer |
| Sorgu kartı ortam + cluster | Yeni istek yok; aynı ham okumaya koşul eklenir (daha az satır), anahtara iki alan girer |
| Pod tablosu gelen istek | Yeni istek yok; aynı ham okumaya ortalama sütunu, yanıta gelen istek hatası ve ortalaması eklenir |
| Servise süzülü anomaliler | İstek sayısı aynı; servis başına ayrı önbellek kaydı. Süzgeç hazır (`ListAnomalyEventsFilter.Services`); `FromNs` / `ToNs` **kullanılmaz**: yalnız aralıkta başlayanları verir, süren anomali düşer (anomaly_event.go:874-878) |
| Üst şerit | `/api/inbox` 1 istek, bugünkü bileşenin 30 sn yenilemesiyle; bugün Problemler sekmesinde koşan okuma her sekmeye çıkar |
| Son sürüm cümlesi | Aralıkta sürüm varsa 6 anlık VM sorgusu (toplam, 5xx, ortalama × önce / sonra). `/rollouts` **kullanılmaz**: son 8 sürüm için ham span tarar ve bütün span'leri sayar (api.go:2755-2768, deploys.go:267-277), karolarla tutmazdı |
| En çok artan operasyon | Yalnız Compare "prev window" iken `/operations?compare=prior` 1 istek (özet tablodan; ortam seçiliyse ham span) |
| Çağıran satırı | `/neighbors` 1 istek (`topology_edges_5m`), İlişkiler sekmesiyle ortak |
| "Sunucu" sekmesi | `/services/{ad}/servers` 1 küçük istek, sunucuda 60 sn önbellek (klasikteki gibi) |

**Kalkan okumalar:** ekranda kullanılmayan servis RED seti, `/metric-red` + 8 VM sorgusu (ET/ServicePage.tsx:80; yalnız Metrik sekmesi ya da çip varken gerekir).
Kapalı Yığın menüsündeki tek sayı için 5 rota sorgusu (ET/ServicePage.tsx:86; menü, İlişkiler sekmesi ya da çip açılınca okunur). Kaynak metrikken çizilmeyen iki span okuması
(PS/Overview.tsx:365, 430; bedeli: metriği olmayan serviste span'e dönüş bu okumayı bekler). Sorgu kartı ekrana gelince okunur. Yani her açılışta eklenenden çok okuma kalkar; süre kazancı doğrulanmadı.

## 5. Dilimler (her biri ayrı sürüm, tek commit ile geri alınır)

| Dilim | İçerik | Boy | Kanıt |
|---|---|---|---|
| D1 | "Sunucu" sekmesi + açılış kuralı (H1) | orta | Anahtar açıkken `EntityViewGate` üzerinden çizim testi: sekme tek görünüme eklenirse düşer |
| D2 | Karolar: aralık değeri, "—", doğru ad (H2, H3) | orta | Öğlen hatalı seri; istek yok; hepsi okunamadı; yükleniyor |
| D3 | Okunamayan bölümler, eksik yanıt önbelleğe girmez (H4, H5) | orta | Her bölüm için hata testi; Go: bir bölüm düşünce adı yanıtta |
| D4 | Ortam ve cluster: karolar, Throughput + rota grafiği, sorgu kartı, "tüm ortamlar" notu (H6-H8, H19) | orta | Üretilen sorgu pini; iki ortam ayrı önbellek anahtarı |
| D5 | Yük: üç gereksiz okuma, sorgu kartı ekrana gelince, paket anahtarı, tam ad (H17, H18) | küçük | Atılan istek sayısı testi; aynı dakika = aynı anahtar |
| D6 | Üst şerit + SLO hedefi (H12, H13) | küçük | P1 eski / P3 yeni sırası; SLO satır olmaz; Genel'den SLO bağlantısı tabloya iner. `problemsTabOrder.pin.test.ts` güncellenir: şerit çıkınca ilk bölüm exception'lar |
| D7 | Pod sayıları + "Host'lar" (H9) | orta | 1 istek + 20 DB çağrısı olan pod "1 istek" yazar; okuma düşerse ya da pod ilk 200'ün dışındaysa "—", 0 değil |
| D8 | Sorgu kartı sırası, ikinci operasyon kartı, cümleler, kronik hata (H10) | küçük | Sık-hızlı sorgu, seyrek-yavaş sorgunun üstünde |
| D9 | Yüzdelerin anlamı ve rengi (H11) | küçük | Compare kapalı = renksiz; açık = üç karo aynı tanım |
| D10 | Grafikler: tek sürüm işareti, son dilim, servise süzülü anomali (H14-H16) | orta | Aynı sürüm tek bant; 7 günlük aralık |
| D11 | Son sürüm cümlesi | orta | 10 dk dolmadıysa ya da bir tarafta istek yoksa cümle yok |
| D12 | En çok artan operasyon + çağıran satırı | orta | Artış yoksa cümle yok |

Sıra: D1-D5 yanlış bilgi ve yük, karar yalnız D2 ve D3'te. D6-D8 karar sonrası. D9-D12 en son. D9, D2'ye; D11, D2 ve D4'e dayanır. Pod sütun başlığı D7'de, sayıyla birlikte değişir.

## 6. Operatör kararı

1. **Üst şerit:** tek satır yerine Inbox sıralı, en çok 5 satır? Öneri: evet (`entity-trio-parity.md:96`'da sorulmuş, yanıtlanmamış).
2. **Throughput ve hata karosu** son adım yerine aralığın tamamını göstersin mi? Öneri: evet; son değer ipucunda kalır.
3. **Pod tablosunda istek ve hata** yalnız gelen istekleri saysın mı? İstek sayısı düşer, hata yüzdesi genelde yükselir, pod kıyası da gelen isteğe döner. Öneri: evet.
4. **Sorgu kartı** toplam süreye göre mi sıralansın? Öneri: evet.
5. **Son sürüm cümlesi** Genel'e eklensin mi? Öneri: evet, yalnız aralıkta sürüm varken.
6. **İkinci operasyon kartı** (endpoint'i olmayan serviste) tek cümleye dönsün mü? Öneri: evet.
7. **Tek hata satırı + "Yeniden dene"** gelsin mi? Öneri: evet (parity S1 sorusunun yanıtı olur).

## 7. Bilerek alınmayanlar

- **"Sürenin %X'i veritabanı" satırı:** eldeki okuma iç içe span sürelerini toplar, paralel çağrıda %100'ü geçer (chstore/breakdown.go). Yanıltır.
- **En çok yavaşlayan bağımlılık:** önceki dönem için ikinci okuma gerekir; D12 tutarsa ayrı konuşulur.
- **Endpoint kartını ortama daraltmak:** HTTP satırları ham span okur, gRPC ve mesaj girişleri için sunucu bu birleşimi reddeder (chstore/endpoints.go:449). Kart yarım kalırdı.
  Ortama göre rota satırı metrikten zaten okunabiliyor (ET/data.ts:423-441) ama P50 / P99 yerine 95. yüzdelik verir: sütun değişir, ayrı karar ister.
- **Pod kartını ortama daraltmak:** `entity_seen_5m` ortam taşımaz; şema değişikliği gerekir.
- **Sorgu kartını özet tablodan okumak** (`db_statement_summary_5m`): iki sonucun aynı aralıkta tuttuğu ölçülmeden geçilmez.

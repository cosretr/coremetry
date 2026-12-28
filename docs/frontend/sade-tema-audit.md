# Sade tema geçişi: Faz 0 denetimi

Tarih 2026-12-28 · kod tabanı `c1fabecf1` (v0.10.2736) · istek: `coremetry-tasarim-gecisi-prompt.md` · mockup: `docs/frontend/mockups/sade/` (50 dosya). Yalnız belge; kod değişmedi.

## Özet

Yeni görünüm mevcut altyapıyla kurulabilir: tema sistemi token tabanlı, liste şablonu dokuz sayfada zaten kullanılıyor ve mockup'taki yerleşimlerin çoğunun kodda karşılığı var. Yalnız renk değiştirmek yetmez; üst çubuk, sayfa başı, buton ve tablo üstü bileşen işi ister. En önemli üç bulgu şunlar. Birincisi, servis, endpoint ve pod sayfaları bugün varsayılan olarak `entityTrio` görünümüyle açılıyor, mockup ise klasik servis sayfasına göre çizilmiş; eşleme yeni görünüm üzerinden yapılmalı. İkincisi, ilk yük bütçesi dolu (CSS 51,9/52 KB, JS 169,3/170 KB), yani yeni temalar yer açılmadan eklenemez. Üçüncüsü, trace süre dağılımı ve "Band and outliers" önyüz işi değildir, sunucuda karşılıkları yok. Önerim: yeni temayı kurulum bayrağı arkasında ekleyip yalnız Services sayfasında pilot yapmak, mockup'ta görünmeyen her işlevi varsayılan olarak yerinde tutmak ve sunucu isteyen parçaları ayrı onaya bırakmak.

## Yöntem ve sınırlar

- Yol kısaltması: aksi yazılmadıkça yollar `frontend/src/` altındadır.
- **Kullanım sayısı** = test dışı `.ts/.tsx` dosyalarında ilgili modülden (barrel dahil) import eden dosya; "JSX" = `<Ad` etiketi sayısı.
- **Tarayıcıda görülen** ile **koddan okunan** ayrı yazılır. Tarayıcı ölçümü: yerel yığın v0.10.2736, `redhat` teması, İngilizce, 1440×900 (ayrıca 1024 ve 390), örnek veri. Yerel örnek veri 82 servis; binlerce servis ölçeği ölçülmedi.
- **[V]** = varsayım, kodda tek tek doğrulanmadı.
- Envanter etiketleri: **Y** yerinde kalır · **T** taşınır · **B** birleşir. Mockup'ta görünmeyen işlevin varsayılanı **Y**'dir.
- Mockup menülerinin (`⋯`, "Open in") içi her dosyada dolu değil; oraya taşıma önerileri mockup'la doğrulanmadı.

## Bugünkü durum

### 1. "Bilinen kaynaklar" ve karşılaştırma maddeleri

| Madde | Sonuç | Kanıt |
|---|---|---|
| Varsayılan tema `redhat`, koyu menü | Doğru | `lib/themeDefault.ts`; `styles/globals.css:364`, `:441` |
| `outline`/`secondary` mavi tonlu | Doğru | `components/shadcn/button.tsx`; DECISIONS v0.10.1888 |
| KPI'da mini grafik yazının üstünde | **Kısmen.** Bugün açılan yeni görünümde dikey aralıklar kesişiyor (değişim yazısı y 363–380, grafik y 355–373) ama 1440'ta yan yana durdukları için üst üste binme görülmedi. Klasik kartta grafik yazının altına konumlanıyor (koddan okundu, tarayıcıda doğrulanmadı) | `styles/globals.css:3951-3963`; `pages/service/Overview.tsx:159,196` |
| İki rota aynı renk | **Koddan doğrulandı.** `POST /payments` ve `POST /refunds` aynı yuvaya düşüyor (8 yuva, ayrı FNV-1a hesabı). Çakışmasız `seriesColorsFor` var, her grafikte kullanılmıyor | `lib/chartFmt.ts:202`, `:263` |
| Kaynak birkaç yerde yazıyor | **Tarayıcıda görüldü:** kapsam rozeti, "Source" seçici ve grafik adındaki "· metric" / "· trace" | `lib/i18n.en.ts:6548` |
| Üst çubuk başlığı kesiliyor | **Tarayıcıda görüldü:** 1440'ta 120/158 px; **1024'te başlık 0 px**, yani hiç görünmüyor | `styles/globals.css:774-782` |
| Problems başlığı kesik, boş kolonlar | Kısmen: "Confidence" başlığı kesik (80/96 px). Yerelde açık problem yok; başlık kesilmesi doğrulanmadı | `pages/inbox/inboxColumns.ts:55-69` |
| Traces başlıkları kesik | **Tarayıcıda görüldü:** Status 20/34, `deployment.environment` 70/134, Spans 58/67 px; attribute kolonları çoğunlukla boş | `/traces?range=1h` |
| İngilizce arayüzde Türkçe | **Sürüyor.** Tarayıcıda: "Bu aralıkta çizilecek nokta yok", Logs'ta "Seçili alanlar", "Şablonlar", servis Metrics'te "Çağrı", "Toplam süre". Kodda: "Henüz servis yok", "Grafik yüklenemedi", "×N grupla" | `components/chart/CorePanel.tsx:1492,1504`; `pages/Services.tsx:59-66`; `components/TraceWaterfall.tsx:743` |
| "Yan bağlantılar", "çağrı/döngü/yeni" | **Düzelmiş:** "Side links", "call / cycle / new" görünüyor | `lib/i18n.en.ts:8679` |
| Bir satırda çok buton biçimi | **Tarayıcıda ölçüldü:** farklı zemin + yazı + kenar + köşe birleşimi Services 16, Traces 17, Service 19, Logs 22 | ölçüm betiği |

İlk ekranda tam görünen satır (1440×900): Services 16, Endpoints 14, Traces 11, Logs 10, Hosts 16. Mockup'ta Servisler 12, İzler 11. Hedef rahat yoğunlukta en az 12, sıkta 16. Yani yeni dil Services'te bugünden dört satır az gösterir ve Traces rahat yoğunlukta hedefin altındadır (soru 6).

### 2. Servis, endpoint, pod: hangi sayfa esas?

`ui.entityView` ayarının varsayılanı yeni görünümdür (`internal/chstore/entity_view_settings.go:60`). Klasik sayfa yalnız anahtar kapalıyken ya da adres yeni görünümde çizilemiyorsa açılır (`lib/entityView.ts`, `components/coremetry/EntityViewGate.tsx:26`). Yeni görünümün servis sekmeleri: Overview, Operations, Metrics, Logs, Relations, Topology, Backtrace, Infrastructure, GitOps, HTTP/GRPC, Messaging, Problems, koşullu Server (`features/entityTrio/model.ts:21`). Mockup'ta dokuz sekme var; **Relations, Backtrace, Problems ve Server çizilmemiş**. Backtrace mockup'ta başlık düğmesi, Problems "Open in" içinde. Öneri: sekmelerin hepsi Y, düğmeler sekmeye kısayol olur; klasik dosyalara yalnız token'lar uygulanır. Klasik ↔ yeni işlev eşlemesi `docs/frontend/entity-trio-parity.md`'dedir, burada tekrarlanmaz.

### 3. İşlev envanteri: mockup'ı olan sayfalar

| Rota | Mockup'ta olmayan mevcut işlev → öneri | Mockup'ta olup kodda olmayan |
|---|---|---|
| `/services` | P99Δ kolonu → B (Previous period açıkken) · mini grafikten Explore'a geçiş, sağlık noktası, namespace, `j/k` `/`, cluster / namespace / SRE / min span / min P99 süzgeçleri → Y (Diğer filtreler) · gizli takım ve son görülme kolonları → Y (Kolonlar) (`pages/services/servicesTable.ts:40-85`) | Satır `⋯` menüsü; "Requests/s" (bugün toplam span) |
| `/service` | Dikkat şeridi → B (problem cümlesi) · SLO, sahip / SRE düzenleme (viewer değiştiremez), yıldız, Stack menüsü, sağlık bilgisi, CoSRE notları → Y · operasyon Raw/Normalized, Trend, `?op` → Y · HTTP downstream/gRPC, Kafka alarmı ve konu seçici, HAProxy/JMX/OOM, runtime, DB, rollout → Y | Apdex karosu, hazır pod sayısı, "After vX" cümlesi, sorguların "share of time"ı, grafik kartında üç sekme |
| `/endpoints` | HTTP/RPC sekmesi, etki, şekil kipi, kaynak, satır açma, limit (100–10000), alarm kuralı (admin/editor, `pages/Endpoints.tsx:1242`) → Y | Sunucu sayfalaması + toplam sayı, "Min requests" |
| `/traces` | Traces/Aggregated/Shapes, Group by, HAVING, drill, trace-id atlama, K8s kolonları, ters sayfalama, EXPLAIN (admin) → Y · CSV → T (Export) · gecikme saçılımı → B önerisi (soru 9) · avg/p50/p95/p99 → T ("Line") · hızlı süzgeçler → Y | Süre dağılımı, bu sayfada ısı haritası, JSON dökümü |
| `/trace` | Trace/Logs/Metrics ve koşullu Steps sekmeleri, şelale süzgeci, kritik yol, tekrar çipleri, `×N`, zoom, bağlı trace'ler, eksik veri uyarıları, `j k gg G Esc`, URL (`id span tab xn sf sfk svc wz tp kiosk`) → Y · Oracle çipi, iş kodları → Y (başlık) · JSON ve Kiosk → T (Share) · genel bağlantı süre / iptal (admin/editor, `pages/Trace.tsx:1265`) → Y | Attribute `=` / `≠` düğmeleri [V] |
| `/logs` | Kalıplar / Şablonlar, KQL/Lucene, doğal dil, geçmiş, canlı kuyruk, CSV/NDJSON, gruplama, bağlam, `f/e/t` → Y · Şablonlar → B (Patterns içinde) · Kibana → T (`⋯`) | JSON dökümü; "dikkat çeken kalıplar" şeridi (**eklenmemeli**: ölçülmemiş ES yükü) |
| `/metrics`, `/explore` | Builder/MetricsQL, discover, geçmiş, yıldız, panoya ekle (editor+), formül, A/B, tekrarlar, DSL, NL → Y | "Band and outliers", "Copy query" |
| `/service-map` | Odak seçici, 1/2 hop, Errors only, yan bağlantı, etiket, odaksız kip (fark, örnek, Top N, cluster), düğüm çekmecesi `?node`, lejant ve kapsam notu → Y | Gruplu liste, İstek/Hata/Gecikme seçimi, takım süzgeci |
| `/inbox` | Sinyaller sekmesinin içeriği (bağsız, load, held, platform, etiket kuyruğu, dedektör durumu) → Y · kanıt kolonu → T (Kolonlar) · oluşum tabanı, bayat/tavan rozetleri, gürültü görünümü çubuğu → Y · toplu onay ve kalıcı silme (admin) → Y · "Alarm kuralları" bağlantısı → Y | Toplu Assign / Mute / Open runbook, Cluster kolonu, JSON dökümü |
| `/problems` (Hatalar) | Altı durum sekmesi, öncelik, atanan, satır açma, Oracle süzgeci, CSV, kolon sürükleme → **hepsi olduğu gibi** (operatör 2026-12-25: düzen, sütun, sıra değişmez; soru 11) | "Healthy/Attention/Failed" değerleri (yer tutucu) |
| Problem detayı | Şiddet, kimlik, paylaş, ölçüm grafikleri, "Hata nerede", kök neden etiketi, bildirim geçmişi, etkilenenler → Y · Teknik kanıt → Y (kapalı bölüm, `features/anomalies/ProblemDetail.tsx:1350`) · pivotlar → B (bağlantı satırı + menü) | Mute 1s/8s, tekil Close, bütçe etkisi, üçlü geri bildirim [V] |
| `/databases`, `/database` | Receiver tablosu, P95, trend, instance ve caller hunileri, fiziksel adres, statement merceği, motor panelleri → Y | Share of time, Queries/s, detayda sekmeler |
| `/messaging`, `/external` | Kafka şeridi, çekmece, kıyas, kategori, gruplu satır, "ortak yollar" → Y | "Late only", caller süzgeci |
| `/hosts`, `/clusters`, `/pod` | Host özet cümlesi, sessiz süzgeci, gizli kolonlar → Y · cluster Coverage sekmesi, namespace detayı, ısı haritası → Y · pod throttle, konteyner, kardeşler, etiketler, JMX → Y (Hosts tasarımı onaylı, 2026-12-25) | Node altında pod paneli |
| `/rollouts` | Tür, revizyon, imaj, generation, not → T (Kolonlar) · çekmece, platform namespace çubuğu (admin), istatistik sekmesi → Y | Arama, "problem açtı" süzgeci |
| `/events` | **Bildirimler sekmesi mockup'ta hiç yok** (`pages/Events.tsx:92,148-153`) → Y; en büyük sessiz kayıp riski | Sayfada "Add marker" (kodda yalnız ⌘K) |
| `/alerts` `/watchers` `/slos` `/runbooks` | Metric/Watcher ayrımı, gürültülü kurallar paneli, şablon / içe aktar, watcher çekmecesi, SLO otomatik oluşturma, trend → Y · satır eylemleri → T (`⋯`) | Arama ve durum süzgeçleri, "New watcher" |
| `/dashboards`, `/profiling`, `/ai` | Yıldız, Grafana içe aktarma, şablonlar, Hotspots, CSV, roller → Y | Pod seçici ve Compare (profil) |
| `/now`, `/shift` | Pencere, şerit, kronik, düzelen, trafik artışı, CoSRE özeti → Y (`/shift` admin menüsünde) | Atanan, devir notu, filo grafiği |
| `/settings` | Mockup 7 bölüm çiziyor; **33 bölümün hepsi** → Y, gruplu alt menü. Admin olmayana kapalı, iş kodları ve ajanlar salt okunur (`pages/Settings.tsx:118`) | "Overview" bölümü |
| `/system/:tab` | 11 sekme → Y (`pages/System.tsx:45`); yalnız `stats` herkese açık | Bileşen CPU/bellek tablosu |
| `/login` | `login-redesign.md` envanteri geçerli → Y | "deploys tracked" / "traces reviewed" (v0.10.1915'te kaldırıldı, geri gelmesin) |
| `/cosre` ve yan panel | Aa, Code, `@`, `/`, kurallar, sohbet arama / silme, kaynaklar, sürümler, durdur, düzenle → Y. Sayfa ve panel aynı gövdeyi kullanıyor (`CosreChatV2.tsx:530-577`), tek yerden değişir | — |

### 4. Mockup'ı olmayan sayfalar

Hepsi **Y**: işlev aynı kalır, sayfa yalnız yeni kabuk, buton ve tabloyu alır.

| Rota | Korunacak içerik |
|---|---|
| `/incident`, `/incidents` | Sayfa yok; `/inbox?tab=signals`'a yönlendirme (`lib/incidentsRetired.ts:12`) |
| `/anomalies/:id`, `/anomalies/ml/:id` | Trend / log / RED grafikleri, kanıt, pivotlar; susturma **yalnız admin** (`features/anomalies/AnomalyEventPage.tsx:14`); ML tekrar oynatma |
| `/entity` | Node / namespace / workload detayı, `?id ?at`; cluster satırlarının hedefi |
| `/endpoint` | Yeni görünüm 8 sekme; `?sig=1` klasik kalır; rota alarmı |
| `/external/group`, `/external/host` | Yol ve çağıran tabloları, odak, örnek / hatalı trace |
| `/messaging/topic` | overview / consumers / producers / traces, uçtan uca gecikme |
| `/databases/slow-queries`, `/databases/statement` | Satır açma, sayfalama, kıyas, alarm kur (editor/admin) |
| `/trace/compare` | Split / Aligned; `?a ?b` |
| Kiosk | `/trace?id=…&kiosk=1`; menü `data-kiosk` ile gizli, yeni üst çubuk da gizlenmeli |
| `/service/backtrace` | Kolonlar, süzgeç, `?name` (`pages/ServiceBacktrace.tsx:35-46`) |
| Servis "Sunucu" sekmesi | Koşullu; trace'i olmayan sunucuda açılış sekmesi |
| `/runbook`, `/runbook-exec` | Adım sürükleme, çalıştırma, Done/Skip/Fail + not (editor/admin); denetim sekmesi admin |
| `/monitors` | Kart listesi, ekle / düzenle / sil; menüde de yok, rota korunur |
| `/search`, `/dashboard` | Genel arama sonuçları; pano değişkenleri ve düzenleyici |
| `/users`, `/users/:id`, `/admin/*` | Yalnız admin; mevcut koşullar aynen |
| `/profile` | Profil (flamegraph) detayı; kullanıcı profili **değil** |
| `/status` | `/system/stats`'a yönlendirme |
| `/public-status`, `/public/trace` | Girişsiz, menüsüz; tema varsayılanından etkilenir |
| `/cosre/shared/:id`, `/sre/report/:id` | Menüsüz paylaşılan sohbet ve rapor |

### 5. Birleştirme adayları

| Çift | Kesin sayı (istekte yazan) | Yetenek farkı | Öneri |
|---|---|---|---|
| Buton | `ui/Button` 155 dosya / 503 JSX (~80), `shadcn/button` 221 | `ui` `variant` zorunlu | shadcn; en büyük mekanik iş, sayfa sayfa |
| Tablo | `ui/DataTable` 112, `coremetry/DataTable` 81, `shadcn/table` 19 | `coremetry` sürümü `ui`'yi **sarıyor**; satır menüsü, alt satır, sabit satır ekliyor | Çağıranlar taşınır, 1302 satırlık motor kalır |
| Alan | `ui/Field` 13, `SelectField` 12, `TextareaField` 4; `coremetry/Field` 102 | `coremetry` hepsini kapsıyor | Kolay |
| Onay | `ui` 19 (~11), `coremetry/Confirm` 30 | Seçenekler aynı, iki ayrı sağlayıcı | Kolay; sağlayıcı en son kalkar |
| Yan panel | `ui/Drawer` 6 (~19), `DetailSheet` 15, `shadcn/sheet` 1 | `DrawerSection` ve `DrawerTrendRow` karşılığı eksik | Önce eksik parçalar |
| Kolon seçici | `ColumnsPicker` 2, `ColumnManager` 2, `ColumnsMenu` 3, `TracesColumnPicker` 1 | Göster/gizle + sığmayan · sıralama + sabit · sunucuda anahtar arama + özel kolon · URL/tercih + K8s | Tek bileşen; arama ve sıralama yüzünden menü değil Popover |
| Zaman seçici | `components/` 3, `coremetry/` 1 | `coremetry` zaten iki kipli sarmalayıcı; "aralığı genişlet" `components` içinde | Tek dosyaya indir |
| Paylaşım | `TopbarShare` 1, `ShareButton` 4 | İkisi de aynı adresi kopyalıyor | Ortak; trace'in genel bağlantısı ayrı kalır |
| Rozet | `ui/Badge` 43 / 117 JSX, `shadcn/badge` 39 | Ton adları farklı | Ton eşlemesiyle shadcn |
| Grafik (JSX, dosya) | `CorePanelMulti` 7, `MultiLineChart` 16, `TimeChart` 9, `TimeSeriesPanel` 1, `LatencyHeatmap` 4 | `TimeSeriesPanel` ML grafiği için gerekli | Yalnız ortak stil |

Birleştirme ayrı commit'tir. `uiImportRatchet` tavanları yalnız iner (bugün Button 151, DataTable 104, Badge 49, Field 19, Drawer 9).

### 6. Token ile çözülen, bileşen isteyen

**Yalnız token:** zemin, yüzey, kenar, yazı, bağlantı, gölge ve seri renkleri; menünün açık renge dönmesi (koyu ray yalnız `redhat`'ta).

**Yeni rol gerekir:** `--pri` (ana düğme), `--tab` (aktif sekme). Bugün `--accent` hem dolgu hem seçim (81 kullanım / 53 dosya), `--accent2` bağlantı (144 / 86), `--accent-bg` hem ikincil düğme hem seçili satır. Yeni roller eski temalarda `var(--accent)`'e eşlenirse eski görünüm değişmez. Tema kapısı her yeni token'ı bütün temalarda ister (bugün 48).

**Bileşen işi:** tam yuvarlak ve nötr buton, segment, sayfa başı, üst çubuk, tablo üstü satırı, grafik kartı sekmeleri, tek renk teknoloji ikonları, 24/20 px yüzey köşeleri (bugün `redhat` 3–8 px; `rounded-md` 115 kullanım / 79 dosya).

**Yazı:** 12 px altı satır içi yazı 758 yerde / 171 dosyada; `--fs-xs` = 11 px. Gövdeyi 12'den 14'e çıkarmak **bütün** temaları etkiler. Öneri: ölçek yalnız yeni temalarda `[data-theme]` altında değişsin; satır içi değerler sayfa dilimlerinde token'a dönsün.

**Kontrast** (kendi hesabım, `contrastTokens` eşikleriyle): metin rolleri yedi mockup temasında da geçiyor. Düzeltilecek **renkler** (eşik değil):

| Rol (eşik) | Açık | Orman | Kağıt | Mavi |
|---|---|---|---|---|
| `--ok` metin (4,5) | 3,76 | 3,62 | 4,04 | 3,58 |
| `--ctl` alan kenarı (2,0) | 1,65 | 1,70 | 1,73 | 1,65 |
| `--s1` seri (3,0) | 2,27 | 1,97 | 2,06 | 1,96 |

Ayrıca ayraç çizgisi koyu 1,34, arduvaz 1,44, kontrast 3,94 (bant 1,15–1,30) ve kontrast temasında hata zemini 5,0 (gereken 7). Mockup'ta 4 seri rengi var, kod 8 istiyor; hover, uyarı dolgusu ve ısı rampası gibi roller mockup'ta tanımsız.

**Marka rengi:** kurulumda `primaryColor` girilmişse `--accent` her temada satır içi ezilir (`lib/branding.ts:190`). `--pri` ondan türerse siyah düğme o kurulumda marka rengine döner (soru 4).

**Bütçe:** CSS 51,9/52 KB, JS 169,3/170 KB, font 184,7/190 KB (`npm run bundle:check`, bugün). Yedi tema bloğu bu paya sığmaz. Öneri: yeni temalar ayrı, seçilince inen CSS dosyası olsun; yalnız yeni varsayılan girişte kalsın.

### 7. Üst çubuk, menü, mobil

- **Sıra:** bugün başlık · örnekleme rozeti · arama · ortam/zaman · yenileme · bağlantı · dil · yoğunluk · tema (`components/Topbar.tsx:49-84`). Yeni düzende menü düğmesi ve logo kenar çubuğundan üst çubuğa, başlık sayfa başına geçer.
- **Başlık:** 1024'teki 0 px sorunu böylece kökten çözülür. Belge başlığını yazan etki `Topbar`'da kalmalı. 97 test dosyası Topbar/Sidebar'a değiniyor.
- **Ortam ve zaman:** bugün yalnız `range`/`showEnv` veren sayfalarda çizilir. Mockup her sayfada gösteriyor; etkisiz kontrol yanıltır. Öneri: bugünkü koşul kalsın.
- **Örnekleme rozeti:** mockup'ta yok; sayfa başındaki durum satırına taşınır, kaldırılmaz.
- **Daraltılmış menü:** 640 altı çekmece, 640–1023 ikon, 1024 üstü kullanıcı tercihi ve genişlik sürükleme; hepsi korunur. "New" rozetleri de.
- **Mobil:** mockup'ın 900 px kırılımı izinli kümede (640/1024/1280) yok; 1024'e eşlenir. Mockup 390 px'te üst çubuğa dört satır, ilk ekranda 4 tablo satırı veriyor; bugün 10 satır. Öneri: mobilde yalnız menü, logo, arama ikonu ve zaman; kalanı tek "⋯" menüsünde (soru 7).
- **Menüsüz sayfalar:** giriş, genel sayfalar, kiosk, `/cosre`, SRE raporu. Duyuru bandı, içeriğe atla, tur çapaları ve bildirimler yeni kabukta yerini bulmalı.
- Kabuk dosyaları Radix/shadcn katmanı import edemez (`bundleBudget.pin`); üst çubuk menüleri tembel yüklenir.

### 8. Sunucuda karşılığı olmayanlar

- **Topoloji çizgisi:** çağrı, hata, oran, ortalama ve p99 **var** (`internal/chstore/topology.go:88-99`; `topology_edges_5m`), İstek/Hata/Gecikme seçimi yeni sorgu istemez. p99 kovaların en büyüğüdür, ipucunda "yaklaşık" yazmalı. Çizgi başına p50/p95 ve **rota kırılımı yok**; "yalnız POST /payments yolu" çizimi bugün yapılamaz.
- **Süre dağılımı:** `/api/traces/histogram` zaman serisidir. En yakın uç span ısı haritası; ham `spans` tarar, 1 saatten uzun aralıkta 1/10–1/100 örnekler (`internal/chstore/heatmap.go:99-111`) ve hatalı payı ayırmaz. İstenen "rollup'tan oku" kuralı için süre kovalı yeni bir özet tablo gerekir.
- **Servis Operations'ta ısı haritası** v0.10.2436'da kaldırıldı; mockup geri getiriyor.
- **Band and outliers:** `outliersk`, `median`, `quantiles` izin listesinde (`internal/api/metric_chart_validate.go:112-116`); bandı ve nedeni birlikte dönen uç yok.

**Pod ayrışma ölçütü önerisi** (yalnız görünüm; Problem açmaz, veritabanına yazmaz). Grubun her andaki ortancası `m`, sapma birimi `s = 1,4826 × MAD`. En az 8 pod ve pencerenin %50'sinde veri şart.

| Neden | Ölçüt |
|---|---|
| Hep yüksek | Noktaların en az %80'inde değer > `m + 3s` **ve** > `1,25 × m` |
| Sürekli artıyor | Pencere dörde bölünür; pod/grup oranının ortancası her çeyrekte artar ve son çeyrek ilkinin en az 1,3 katıdır |
| Sıçradı | Ardışık iki çeyrek arasında oran en az 1,5 kat değişir ve sonra `m + 3s` üstünde kalır |

En çok 5 pod çizilir, fazlası sayıyla yazılır. `s = 0` ise yalnız oran koşulu işler. Eşikler gerçek veride ölçülmedi.

### 9. Değişecek pin testleri

Hiçbiri silinmez; eski temalar için eski iddia kalır, yenisi için ek iddia yazılır.

| Test | Eski karar | Yeni karar |
|---|---|---|
| `paletteStep2.pin`, `Button.contract` | İkincil mavi tonlu, seçim dolu birincil (v0.10.1888/1950) | Yeni temalarda ikincil beyaz + gri kenar, ana düğme `--pri`; `redhat` ve diğerleri aynı |
| `k5HealthNeutral.pin`, `tableStandard.pin` | Seçili satır/öğe `--accent-bg` | Nötr seçim rolü |
| `themeRegistry.pin`, `contrastTokens` | 6 tema, 48 token | Yeni temalar + `--pri`/`--tab`; eşikler aynı |
| `theme.singleSource.pin`, `theme`, `themeColor`, `ThemeToggle` | Varsayılan `redhat` | Bayrak açıkken `coremetry`; kayıtlı seçim değişmez (dilim 10) |
| `redhatPalette.pin` | `redhat` renkleri + meta renk | Renkler aynen; yalnız meta satırı (dilim 10) |
| `radiusTokens`, `surfaceTokens` | 4 basamak, `redhat` köşeli | Yeni temada yüzey ve yuvarlak basamakları |
| `tableFontFloor.pin` | Taban 11 px | Yeni temada 12 px |
| `hitArea`, `touchTargets` | 24/20 px taban | Aynı |
| `TopbarShare.pin`, `RefreshPicker.pin`, `Topbar.documentTitle`, `systemShell`, `shellLandmarks`, `appShellKiosk` | Başlık üst çubukta, bugünkü sıra | Başlık sayfa başında; yer işaretleri ve belge başlığı korunur |
| `mobileBreakpoints` | 640/1024/1280 | Aynı |
| `cosreLoading`, `traceKiosk`, `Login` | OpenTelemetry işareti marka | Coremetry simgesi (soru 5) |
| `filtersLeft.pin`, `serviceHeaderNav`, `trendSparkColors.pin`, `corePanelContracts` | Bugünkü yerleşim | Yalnız dokunan dilimde, yan yana iddia |
| `buttonUnityRatchet`, `uiImportRatchet`, `inlineStyleRatchet` (3383), `i18nLeakRatchet`, `bundleBudget.pin` | Tavanlar | Yalnız iner; bütçe artışı ayrı onay |

DECISIONS'a yazılacaklar: Öneri B'nin yeni temada yerini nötr düğmeye bırakması; ikonların tek renk olması (v0.10.2496'nın yerine, 2026-12-28).

## Seçenekler ve önerilen karar

| | Ne | Maliyet | Risk |
|---|---|---|---|
| **A (öneri)** | Kurulum bayrağı arkasında yeni tema + yeni kabuk; pilot yalnız Services | İki kabuk geçici olarak birlikte yaşar | Düşük: bayrak kapalıyken fark yok, geri dönüş tek ayar |
| B | Yalnız token: renk, köşe, yazı | En az | Üst çubuk, sayfa başı ve buton dili eksik kalır; hedefe ulaşmaz |
| C | Bayraksız, bütün sayfalar birden | Tek geçiş | Yüksek: 97+ test, 50+ rota; sorun çıkınca geri dönüş zor |

Bayrak için emsal `ui.entityView`: `system_settings` kaydı, oturum gövdesinden okunur, açılışta ek istek yok. Öneri: `ui.sadeShell`, varsayılan kapalı, yönetici değiştirir ve değişiklik denetim kaydına düşer.

## Kapsam dışı

- Grafik motorunu değiştirmek, yeni dedektör, yeni ClickHouse tablosu (ayrı onay).
- `docs/frontend/mockups/liste-sablonu.html` K1–K31 kararlarını yeniden tartışmak.
- Binlerce servis ve 10 bin span'lik iz ölçümü: yapılmadı, dilim 2 ve 6'nın giriş ölçütü.
- Koyu temalar, erişilebilirlik (axe) ve gerçek kurulum: tarayıcıda bakılmadı.

## Dilim planı

Her dilim ayrı sürüm. Geri dönüş aksi yazılmadıkça bayrağı kapatmaktır.

| # | Kapsam ve başlıca dosyalar | Giriş ölçütü | Çıkış ölçütü | Koruma | Risk / geri dönüş |
|---|---|---|---|---|---|
| 0 | `radix-ui` 1.8.1 → 1.10.1: `package.json`, kilit dosyası | Onay | Görünüm aynı, klavye davranışı aynı | vitest, axe, bundle | Orta: JS payı 0,7 KB; dönüş = commit geri alma |
| 1 | Token ve bayrak: `styles/globals.css`, `styles/tokens.css`, `lib/themeRegistry.ts`, `lib/theme*.ts`, `lib/branding.ts`, ayar ucu | Soru 1–6 | Bayrak kapalıyken ekran görüntüsü farkı yok; kontrast geçer | `themeRegistry.pin`, `contrastTokens`, bundle | Orta: CSS bütçesi dolu |
| 2 | **Pilot Services:** `Topbar`, `Sidebar`, `AppShell`, `pages/Services.tsx`, `pages/services/*`, `shadcn/button`, segment, alan, menü, `ListPage`, `FilterBar` | Dilim 1 | 1440/1024/390 mockup yan yana; ≥12 satır; işlev listesi §3 tam | Kabuk pinleri, §3 testi | Yüksek (kabuk her sayfada); **sonra DUR, onay** |
| 3 | Buton, segment, sekme, alan, menünün kalanı; birleştirmeler ayrı commit | Pilot onayı | `ui/Button` tavanı iner | `uiImportRatchet`, `buttonUnityRatchet` | Orta: çok dosya; dönüş = commit |
| 4 | Diğer listeler: Traces, Logs, Endpoints, Inbox, Databases, Messaging, External, Hosts; kolon seçici birleşmesi; Türkçe kalıntılar | Dilim 3 | Kesik başlık yok; her sayfada §3 | `tableUnityRatchet`, `i18nLeakRatchet` | Orta; sayfa başına commit |
| 5 | Grafik stili, eş imleç, rota rengi (`seriesColorsFor`), ısı haritası sekmesi: `components/chart/*`, `lib/chartFmt.ts` | Soru 8–9 | İki rota aynı renk almaz; ağır sorgu yalnız sekmede | `corePanelContracts` | Orta; süre dağılımı onaya bağlı |
| 6 | İz: `pages/Trace.tsx`, `TraceWaterfall.tsx`, `SpanDetail.tsx`, `TraceGroupedWaterfall.tsx` | 10 bin span ilk ölçümü | Çizim ve kaydırma yavaşlamaz | `traceKiosk`, klavye testleri | Yüksek |
| 7 | `features/entityTrio/*`, `pages/service/*`, problem ve pod detayı, `TopologyFlowGraph.tsx` | Soru 8, 10 | `entity-trio-parity.md` satırları tam | Parite testleri | Yüksek; gerekirse 7a servis / 7b problem-pod / 7c topoloji |
| 8 | `pages/Login.tsx`, `CosreChatV2`, `ChatComposer`, `CosreSheet`, simge ve favicon | Soru 5 | 10 maddelik giriş envanteri; akış protokolü aynı | `Login.test`, `cosreLoading` | Orta |
| 9 | §4'teki sayfalar, Settings, System, Users, Events | Dilim 4 | §4 satırları tek tek işaretli | Rota testleri | Düşük; sayfa başına commit |
| 10 | Varsayılan tema değişir, kullanılmayan CSS silinir | Bütün dilimler + onay | Seçim yapmış kullanıcı aynı temada kalır | `theme*.test`, `redhatPalette.pin` | Yüksek görünürlük; dönüş = varsayılan tek satır |

Sıra bağımlılığı: 1 → 2 → 3 → 4; 5, 6, 7 ve 8 dilim 3'ten sonra bağımsızdır; 10 en sondadır.

## Operatör kararları

1. **Tema adları.** Arduvaz, Kağıt ve Yüksek Kontrast zaten var; mockup aynı adla yenilerini getiriyor. (a) Eskiler "Klasik" grubunda kalır, yeniler ayrı grupta · (b) yalnız yeni olanlar (Coremetry, Mavi, Orman) ve Gece eklenir. Öneri **b**: daha az CSS, karışıklık yok. Bekleyen: 1.
2. **"Sistemle aynı".** Önceki tema önerisinde eklenmemesine karar verilmişti. (a) Eklensin: açıkta Coremetry, koyuda Gece · (b) eklenmesin. Öneri **a**. Bekleyen: 1.
3. **Bütçe.** (a) Ek temalar seçilince iner, bütçe artmaz · (b) CSS bütçesi artar. Öneri **a**. Bekleyen: 1.
4. **Marka rengi.** Marka rengi girilmişse ana düğme (a) yeni temada yine siyah, marka rengi yalnız bağlantı ve logoda · (b) marka renginde. Öneri **a**. Bekleyen: 1.
5. **OpenTelemetry işareti.** İstek "yalnız girişteki yazıda" diyor, ama CoSRE düğmesinde de siyah OpenTelemetry işareti istiyor. (a) CoSRE düğmesi istisna · (b) orada da Coremetry simgesi. Öneri **a**; favicon ile düğmenin dosyası ayrılır. Bekleyen: 2 ve 8.
6. **Yoğunluk.** Services'te rahat görünüm 16'dan 12 satıra iner. (a) Rahat = mockup, mevcut sık yoğunluk seçeneği 16+ satır · (b) satır yüksekliği 36 px kalır, yalnız yazı büyür. Öneri **b**. Bekleyen: 1.
7. **Mobil üst çubuk.** (a) Tek satır + "⋯" menüsü · (b) mockup'taki dört satır. Öneri **a**. Bekleyen: 2.
8. **Sunucu işleri.** Süre dağılımı için yeni özet tablo ve "Band and outliers" ucu (§8'deki ölçütle) yapılsın mı? (a) Ayrı tasarım ve onayla, görünüm onları beklemez · (b) şimdi kapsama girer. Öneri **a**. Bekleyen: 5'in dağılım sekmesi, 7'nin çok serili grafikleri.
9. **Traces gecikme saçılımı.** Mockup onun yerine ısı haritası koyuyor. (a) Saçılım kalır, ısı haritası ek sekme olur · (b) saçılım kalkar. Öneri **a**: noktadan tek trace açma işlevi kaybolmaz. Bekleyen: 5.
10. **Topolojide tıklama.** Bugün düğüm çekmecesi açılıyor; istek yolun yalıtılmasını söylüyor. (a) Tık yalıtır, çekmece düğümdeki "Detay" ile açılır · (b) ikisi birlikte. Öneri **b**: tek seçim durumu, işlev kaybı yok. Bekleyen: 7.
11. **Hatalar sayfası.** 2026-12-25 kararın "olduğu gibi kalsın". (a) Yalnız renk, buton ve kabuk değişir · (b) mockup düzenine geçer. Öneri **a**. Bekleyen: 4.
12. **Apdex karosu.** Servis özetinden senin isteğinle kaldırılmıştı (`pages/service/Overview.tsx:1046`), mockup geri getiriyor. (a) Kapalı kalsın · (b) dönsün. Öneri **a**. Bekleyen: 7.
13. **Mockup'taki yeni işlevler** (toplu Assign/Mute, vardiya devir notu, Endpoints sayfalama, Ayarlar "Overview", sayfada "Add marker"). (a) Bu geçişin dışında, ayrı istek · (b) dahil. Öneri **a**. Bekleyen: yok.
14. **Bayrak kapsamı.** (a) Kurulum geneli, yönetici açar · (b) ayrıca kullanıcı kendi tarayıcısında deneyebilir. Öneri **b**: pilotu herkesi etkilemeden görebilirsin. Bekleyen: 1.

## Kararlar (operatör, 2026-12-28)

1–7 ve 14 için öneriler kabul edildi: 1b, 2a, 3a, 4a, 5a, 6b, 7a, 14b. Dilim 0 ve 1'e başlama onayı verildi. 8–13 açık; ilgili dilimden önce sorulur.

Sonradan eklenenler (aynı gün): "Legacy" teması (siyah kenar menüsü) dilim 1'e girdi. Bütçe büyüyebilir; bu yüzden 3a yerine temalar ana CSS'te.

**2026-12-29 (operatör, "Ol"):** 8a (özet tablolar ayrı onayda, sürüm'i bekletmez) · 9a (saçılım kalır, ısı haritası ek sekme) ·
10b (tık yolu ayırır ve çekmeceyi açar) · 11a (Hatalar: yalnız renk ve düğme) · 12a (Apdex karosu kapalı).
Kalan dilimler ara onaysız sürer; varsayılan tema değişmeden ve sürüm yayınlanmadan önce son gösterim. Sürüm hedefi aynı gün 0.11 → 1.0.0 oldu (kesim: `docs/RELEASE-1.0.md`).

## Bayat satırlar

- `docs/frontend/login-redesign.md:47` "dil seçici Login'de yok" → bugün var (`LoginTopBar.tsx:38`).
- İstek metnindeki kullanım tahminleri: §5'teki sayılar geçerlidir (`ui/Button` ~80 değil 155 dosya).
- İstek metni "Yan bağlantılar" ve "çağrı / döngü / yeni" kalıntıları: §1, düzelmiş.
- `/frontend-design-system` skill'i §8 "dark varsayılan" → varsayılan `redhat` (`lib/themeDefault.ts`).

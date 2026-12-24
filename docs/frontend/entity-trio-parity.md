# Servis · Endpoint · Pod — klasik sayfa ↔ yeni görünüm işlev eşlemesi (v0.10.2498)

Durum: ✅ aynı bileşen / aynı davranış · ↔ var ama yeri ya da biçimi değişti · ⛔ yeni görünümde yok (gerekçe + soru aşağıda).
v0.10.2694: "Klasik görünüm" düğmesi kalktı. Klasik sayfa yalnız kurulum anahtarı kapalıyken ya da adres yeni görünümde çizilemiyorken çizilir; ⛔ satırlarına artık tıklayarak ulaşılamaz.

## Servis (`/service?name=`)

| Klasik işlev | Yeni görünümde | Durum |
|---|---|---|
| `?name=` / `?service=` kimliği, `?range` `?env` | aynı parametreler | ✅ |
| `?tab=operations\|details\|metrics\|logs\|topology\|infra\|pods\|gitops\|http\|messaging` | aynı anahtarlar aynı sekmeyi açar | ✅ |
| `?tab=traces` → `/traces` yönlendirmesi | aynı yönlendirme | ✅ |
| `?tab=details&op=X` → Operations | aynı yönlendirme | ✅ |
| `?op=` operasyon süzgeci, Raw ⇄ Normalized, rota bölmesi, sparkline'lar, satır altı metrik paneli, operasyon → Traces | klasik `OperationsTable` (Operasyonlar sekmesi + Genel'de ilk 4) | ✅ |
| `?cluster=` kapsamı (BrushCompare, DB, rollout, HTTP) | aynı | ✅ |
| `?dbmode=cluster` | aynı | ✅ |
| `?src=`, `?bands=1`, `?anomaly=` (golden signals) | klasik `ServiceOverview` bloğu | ✅ |
| `?hc=1` Healthcheck çekmecesi | aynı düğme | ✅ |
| `#deploys`, `#dtl-*` çapaları (kapalı bölümü açar) | aynı kimlikler + aynı açma / kaydırma | ✅ |
| Kapanır bölümlerin kalıcı açık hâli | aynı depo anahtarı | ✅ |
| Kırıntı "Services" (aralık + ortam taşır) | iz yolu (gelinen varlıklar; yoksa Servisler) | ↔ |
| Sağlık noktası (açık Problem) | aynı `HealthDot` + durum metni | ✅ |
| Cmd-K sabitleme yıldızı, ziyaret kaydı | aynı | ✅ |
| Dil / runtime rozeti (metinli) | dil logosu (22 px, ipucunda runtime metni) | ↔ |
| Katalog hapı | aynı | ✅ |
| Drill: Backtrace | Backtrace sekmesi (aynı gövde) + "Şurada aç" | ↔ |
| Drill: Logs, Endpoints, Problems (`/inbox`, sayaçlı), Signals | "Şurada aç" menüsü; Problem sayacı Problemler sekmesinde | ↔ |
| Drill: Traces | aynı `DrillButton` | ✅ |
| Dikkat şeridi (her sekmenin üstünde) | tek satır Problem şeridi üstte; tam şerit Problemler sekmesinde | ↔ |
| "Trace yok" notu | aynı bileşen | ✅ |
| Bundle hata kutusu + yeniden dene | bölüm başına hata durumu; tek "yeniden dene" yok | ⛔ S1 |
| Sekme şeridinde Operations sayacı | aynı | ✅ |
| BrushCompare | aynı | ✅ |
| Overview: KPI karoları, kaynak / karşılaştırma, üç grafik, deploy ▼, anomali bantları, grafiğe tık → Metrics | klasik blok (yalnız P99 alt satırı yok) | ↔ |
| Overview: penceredeki anomaliler tablosu (sustur / karar) | Problemler sekmesi | ↔ |
| Overview: Top endpoints / Operations kartı, Top DB statements | Genel | ✅ |
| Overview: Upstream / Downstream (`ServiceNeighbors`) | İlişkiler sekmesi | ↔ |
| Metrics: özellik şeridi, Runtime, uygulama metrikleri, Clusters, Database, Endpoints, Rollouts, CoSRE notları | Metrik sekmesi (aynı bileşenler) | ✅ |
| Logs sekmesi | aynı bileşen (kapsam çipi / sabit an varken kapsamlı liste) | ✅ |
| Topology sekmesi (Topology v2) | aynı bileşen | ✅ |
| Infrastructure sekmesi (`?jpod`) | aynı bileşen + Değişiklikler kartı | ✅ |
| GitOps, HTTP/GRPC, Messaging sekmeleri | aynı bileşenler | ✅ |
| SLO şeridi (her sekmenin altında, kart) | Problemler sekmesinde tablo | ↔ |
| Topbar örnekleme rozeti | aynı | ✅ |
| Rehberli tur çapaları (`data-tour="svc-*"`) | yok | ⛔ S2 |

## Endpoint (`/endpoint?service=&path=`)

| Klasik işlev | Yeni görünümde | Durum |
|---|---|---|
| `?service` `?path` `?method` `?family=grpc` `?entry=rpc` `?range` `?env` | aynı parametreler | ✅ |
| `?sig=1` şekil kipi | klasik sayfa çizilir (yeni görünüm yalnız tam rota) | ↔ |
| `?cluster=` + cluster seçici | aynı parametre; seçici başlıkta | ✅ |
| `?src=span` kaynak seçici | Otomatik / Metrik / Span | ✅ |
| `?compare=1`, `?lat=` | aynı parametreler (metrik kipi) | ✅ |
| Kırıntı Endpoints | iz yolu | ↔ |
| Method rozeti + rota + servis bağlantısı | ad "METHOD rota", sabit servis çipi | ↔ |
| Kapsam rozeti (`env=` `cluster=`) | başlık satırı (ortam) + cluster seçici | ↔ |
| Route alarmı (editör / admin), Ask CoSRE | aynı | ✅ |
| Service →, Traces → | "Şurada aç" + Trace sekmesi | ↔ |
| Metrik kipi: RED şeridi, ortam bandı, grafikler, operatör olayları, grafiğe tık → Metrics | Metrik sekmesi (aynı bileşenler) | ✅ |
| Span kipi: 8 karo + önceki pencere farkı, p50 / p95 / p99 seçicili üç grafik | İstek · Hata · Süre şeridi (p95 + medyan) | ⛔ E1 |
| Histogram, Durum kodları | Genel | ✅ |
| Zaman nereye gidiyor, Split, Operasyon kartı (rung'lu pencere) | Zaman dağılımı sekmesi | ✅ |
| Çağıranlar | İlişkiler | ✅ |
| Hatalı trace'ler | Trace sekmesi | ✅ |
| Exception'lar | Problemler sekmesi | ✅ |
| Alt açıklama paragrafı (kimlik = `http.route`) | yok (açıklama paragrafı kuralı) | ⛔ E2 |

## Pod (`/pod?cluster=&namespace=&pod=`)

| Klasik işlev | Yeni görünümde | Durum |
|---|---|---|
| `?cluster` `?namespace` `?pod` `?range` | aynı parametreler | ✅ |
| `cluster` / `namespace` taşımayan bağlantı (tüm kaynaklarda arama, çok-cluster uyarısı) | klasik sayfa çizilir | ↔ |
| `?at=` tarihsel varlık kaydı | aynı | ✅ |
| `?service=`, `?from=` geri bağlantısı, `?deploy=` | "Şurada aç" (geri), runtime / JMX ipucu | ↔ |
| Kimlik zinciri, durum cümlesi, meta satırı + CoSRE'ye sor | Genel › Pod bilgileri (aynı bileşenler) | ✅ |
| Pivotlar: servis, Traces, Logs | "Şurada aç" + Trace / Log sekmeleri | ↔ |
| Altyapı trendi (Thanos, yakınlaştırma) | Metrik sekmesi (aynı bileşen) | ✅ |
| Servisler tablosu (`PodServicesTable`) | Servisler tablosu (istek, hata, süre, kardeş oranı; satırda endpoint'ler) | ↔ |
| Konteynerler (silinmiş pod notu) | aynı tablo | ✅ |
| Kardeş kıyası cümlesi | kardeş tablosu + bellek oranı | ↔ |
| Son trace'ler (hatalar önce) | Trace sekmesi (Hatalı / Tümü) | ↔ |
| Ağ, PromQL listesi, Runtime | Metrik sekmesi | ✅ |
| JMX: tüm metrik panelleri | `PodJmxInline` (satır içi alt küme) | ⛔ P1 |
| Etiketler, yaşam döngüsü, workload kardeşleri | İlişkiler | ✅ |
| Loglar | Log sekmesi (container / seviye süzgeci) | ✅ |
| Bölümlerin kalıcı açık hâli | sekmeler (adreste) | ↔ |

## Açık sorular (operatör kararı)

- **S1** Servis: bundle okuması düşünce tek hata kutusu + "yeniden dene" yeni görünümde yok (her bölüm kendi hatasını gösterir). Eklensin mi, böyle kalsın mı?
- **S2** Rehberli tur adım 3 servis başlığındaki çapaları arar; yeni görünümde çapalar yok. Tur yeni düzene uyarlansın mı, yoksa yeni görünümde bu adım atlansın mı?
- **E1** Endpoint span kipinde klasik 8 karo, önceki pencere farkı ve p50 / p95 / p99 seçicisi yok (klasik sayfanın yerel bileşenleri; dışa aktarmak klasik dosyayı böler). Sonraki dilimde taşınsın mı?
- **E2** Endpoint altındaki açıklama paragrafı taşınmadı. Yardım balonu olarak eklensin mi?
- **P1** Pod JMX panellerinin tamamı klasik sayfanın gövdesinde; yeni görünüm satır içi alt kümeyi gösterir. Tam ızgara taşınsın mı?
- **↔ satırları** yer / biçim değişiklikleridir (dikkat şeridi, SLO kartları, anomali tablosu, drill çipleri menüde). Bunlardan klasik yerinde kalması istenen var mı?

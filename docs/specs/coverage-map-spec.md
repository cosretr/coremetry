# Spec — Enstrümantasyon kapsama haritası

Durum: ONAYLI (2026-12-16); dilim 1 uygulandı (branch coverage-s1). Kaynak: `~/research_notes/coremetry-tech-scan-2026-12/brainstorm.md` §3 P1 (sıra #3). Taban: origin/main `76793d510`.

## What
KSM'nin gördüğü her iş yükünü (Deployment / StatefulSet / DaemonSet / …) entity modelindeki sinyal kenarlarıyla karşılaştır ve
üç duruma koy: **Yok** (hiç telemetri yok), **Kısmi** (ör. metrik var, iz yok), **Tam**. Cluster / namespace / takım kırılımında
sayılar + iş yükü listesi. Bugün span ya da metrik basmayan iş yükü ürünün hiçbir yerinde görünmez.
Kullanan: platform / SRE ekip lideri ("hangi uygulamalar kör?"), uygulama ekibi ("benim namespace'imde eksik ne?"),
CoSRE ("veri yok, çünkü enstrümante değil" — takip işi, bu spec'te değil).

## Veri kaynakları ve birleşim anahtarı (yeni eşleme YOK, entity modeli yeniden kullanılır)
Payda ve sinyaller zaten lider syncer'ın **canlı dizininde** (Redis blob, cluster başına, her tick = 60 sn) birlikte duruyor:

| Parça | Nerede | Not |
|---|---|---|
| Payda: KSM pod + sahip zinciri | `internal/entity/samples.go:23` `SnapshotQueries` (pod_info, pod_owner, rs_owner, job_owner, node_info) → `normalize.go:98` `ResolveWorkload` | Remote Cluster kaynağı (`thanos_source.go:35`) |
| Pod → iş yükü kimliği | `LivePod.Workload` (`live.go:54`, `wl:` id) | wlkind tek kanonikleştirme (`wlkind/wlkind.go:61,83`) |
| İz sinyali (pod → servis, span) | `LivePod.Services` span payı > 0 (`live.go:105-120`, `entity_seen_5m`, pencere `SeenWindow`=1 sa `resolver.go:33`) | |
| Metrik sinyali (pod → servis, VM) | `MetricPodRuns` (`metrics.go:123`, `syncer.go:560`) → aynı listeye 0 span'le girer (`live.go:139-146`) | yalnız `target_info` (`vmetrics/entity_pairs.go`) |
| Kalıcı iz kanıtı (düşük trafik) | açık `serves` wl→svc kenarı (`bridges.go:27`, `entity_relations`, `chstore/entity_relations.go:38`) | kanıtsız tick'te kapanmaz |
| Takım | servis → `service_metadata.OwnerTeam` / `vmetrics/team_labels.go` | yalnız servisi olan iş yükünde |
| Okuma | `LiveIndex.View` (`live.go:312`), `Resolver.view` (`resolver.go:89`) | API zaten kullanıyor |

**Birleşim anahtarı:** `wl:<cid>/<ns>/<kind>/<ad>` entity id'si. İş yükünün sinyalleri = pod'larının (`LivePod.Workload` eşit)
servis kenarlarının birleşimi + açık `serves` kenarları. Ad eşleştirmesi yok; `ResolveWorkloadService` adım 3 (ad eşitliği,
`workload_service.go:126`) bu özellikte **kullanılmaz**.

Tek küçük değişiklik: `LiveService`'e kaynak biti (`"g"`: 1=span, 2=metrik) eklenir; bugün metrik kenarı yalnız "0 span"
olmasından anlaşılıyor, kırılgan. Blob biçimi geriye uyumlu (alan yoksa eski kural).

## "Enstrümante" tanımı (iş yükü başına, pencere içinde en az bir pod'da)
- **İz:** span kenarı son 1 sa'te VEYA açık `serves` kenarı (son görülme ≤ 24 sa; daha eskiyse "iz: bayat").
- **Metrik:** metrik kenarı (`target_info`, 15 dk). Dilim 2: prod'da `target_info` yoksa `host_name` yedeği (aşağıda).
- **Log:** dilim 3; servis düzeyi (iş yükünün servisinin son 1 sa'te logu var mı).
- Durum: **Yok** = hiçbiri; **Kısmi** = en az biri eksik; **Tam** = iz + metrik (log ölçülüyorsa o da);
  **Bilinmiyor** = cluster blob'u yok / KSM gelmiyor / span-only cluster (`syncer.go:43`, payda yok). Bilinmiyor asla Yok sayılmaz.
- Varsayılan hariç: Job/CronJob, static pod (iş yüksüz), sistem namespace'leri (soru 3).

## Minimum KSM serileri ve düşüş
- **Zorunlu:** `kube_pod_info` (payda). Yoksa cluster "Bilinmiyor — KSM yok" satırı, sayılmaz.
- **Gerekli:** `kube_pod_owner`. Yoksa iş yükü pod adından türetilir (`wlkind.FromPod`, tür "Derived"); sayı doğru, tür kaba.
- **İsteğe bağlı:** `kube_replicaset_owner` (yoksa `wlkind.Canonical` hash'i soyar), `kube_job_owner`, `kube_node_info`.
- **OpenShift açığı:** DeploymentConfig pod'unun sahibi ReplicationController; `normalize.go:123` onu olduğu gibi taşır →
  iş yükü `<dc>-<N>` adıyla görünür, her rollout yeni kimlik. Soru 2.
- Sayfa başında cluster başına kaynak satırı: hangi seri geldi, son tick, "türetilmiş iş yükü oranı".

## API (yeni dosya `internal/api/coverage.go`, `init()` → `registerRoutesExtra("coverage", …)`)
- `GET /api/coverage/summary?cluster=&namespace=&groupBy=cluster|namespace|team&includeSystem=0|1` →
  `{groups:[{key, total, none, partial, full, unknown}], totals, sources:[{cluster, ksm:{podInfo,podOwner,rsOwner}, gen, derivedRatio}], window}`
- `GET /api/coverage/workloads?cluster=&namespace=&team=&status=none|partial|full|unknown&q=&sort=&offset=&limit≤200` →
  sunucu sayfalı satırlar `{id, cluster, namespace, kind, name, pods, signals:{trace, metric, log}, services[], team, lastTraceAt}`.
- Yetki: viewer (salt okur, tümü görür). Mutasyon yok → audit yok. Ayar yok (hariç listesi dilim 1'de sabit).
- Önbellek: `s.serveCached`, TTL 5 dk; anahtar tüm girdiler (`cluster`, `namespace`, `team`, `status`, `q`, `sort`, sayfa)
  + cluster kümesinin fnv özeti. Hesap iki ucun ortak çekirdeği: `internal/entity/coverage.go` (yeni, SAF)
  `Classify(snaps []LiveSnapshot, serves []Relation, now) []WorkloadCoverage` — blob'lar + tek CH okuması
  (`EntityOpenServes(ctx, cids, limit=50_000)`, `entity_relations FINAL`, `rel_type='serves'`, açık ömür, `max_execution_time 5`).
  Ara sonuç singleflight'lı tek `coverage:base:<cids digest>` anahtarında 5 dk; özet/sayfa ondan dilimlenir.
- Yeni worker yok, yeni VM/Thanos sorgusu yok (dilim 1).

## UX
**Öneri: `Clusters` sayfasına yeni sekme `?section=coverage` "Kapsama"** (`pages/Clusters.tsx:839-845` Tabs). Gerekçe: KSM
verisinin evi; cluster seçici ve namespace süzgeci orada. Alternatif: ayrı `/coverage` sayfası (soru 1).
Mockup:
- Üst şerit (beyaz yüzey): 4 sayı kutusu — Toplam iş yükü · Yok (kırmızı yalnız sayı) · Kısmi · Tam — ve "%kapsanan".
- Sol: kırılım tablosu (DataTable, `useDataTable`, `storageKey='coverage.groups'`, sıralanır): Grup · Toplam · Yok · Kısmi ·
  Tam · % ; satıra tık → sağ listeyi süzer (URL `?cvGroup=`). groupBy seçici: Cluster / Namespace / Takım.
- Sağ / alt: iş yükü listesi (DataTable sunucu sayfalı → yalnız resize; `SlowQueries.tsx` kalıbı): Durum çipi · Namespace ·
  Tür · Ad · Pod · İz / Metrik / Log (✓ / — / ?) · Servis · Takım · Son iz. Satır → `/entity?id=wl:…` (ayrı sayfa, çekmece yok).
  Durum süzgeci çipleri; arama sunucu tarafı.
- Durumlar: yükleniyor `<Spinner/>`, veri yok `<Empty/>` ("Remote Cluster tanımlı değil" + ayar bağlantısı admin'e), kaynak
  hatası satırı. Sayfa tek GET; görünürken 60 sn yoklama yok — global refresh saatine bağlı, `document.hidden`'da durur.
- EntityDetail iş yükü sayfasına küçük rozet ("telemetri yok" / "yalnız metrik") — aynı çekirdekten, dilim 2.

## Prod ölçeği maliyeti (>20k pod, >1k servis)
- Redis: cluster başına mevcut blob okuması (`LiveLocalTTL` 30 sn yerel kopya) — ek yazma yok. 20k pod × ~120 B ≈ 2.4 MB
  açık JSON; Go'da sınıflama O(pod) < 50 ms.
- CH: 5 dk'da bir `entity_relations` okuması; açık `serves` satırı ≈ iş yükü sayısı (birkaç bin), LIMIT 50k. Fleet başına
  saatte ≤ 12 sorgu (L2 Redis paylaşımlı).
- VM: dilim 1 sıfır. Dilim 2 yedeği: 15 dk'da ≤ 2 anlık sorgu, `topk(40000, count by (host_name)(last_over_time(<aile>{host_name!=""}[15m])))`,
  aile metricsrc çözümünden (HTTP sunucu + JVM), entity metrik geçişine eklenir (`metrics.go` kadansı).
- ES (dilim 3): 15 dk'da 1 terms aggregation (servis alanı, size 5 000, son 1 sa), lider tick'inde; sayfa açılışı ES'e gitmez.
- Kardinalite: yeni CH tablo/kolon yok; önbellek anahtar sayısı süzgeç kombinasyonuyla sınırlı.

## Testler
- SAF: `entity/coverage_test.go` tablo testleri — span-only / metrik-only / ikisi / hiçbiri / açık `serves` ama 1 sa sessiz /
  bayat `serves` / türetilmiş iş yükü / Job hariç / sistem ns hariç / blob yok → Bilinmiyor / span-only cluster.
- `live_test.go`: kaynak biti yuvarlak yolculuğu + biti olmayan eski blob.
- API: `coverage_test.go` — önbellek anahtarı her girdiyle değişir, sayfa sınırı 200, viewer 200 döner.
- chstore: `EntityOpenServes` SQL pin (FINAL, LIMIT, SETTINGS).
- FE: sekme URL durumu, iki tablo `tableUnityRatchet`, boş/hata durumu render; dilim sonunda iki tema ekran görüntüsü.

## Risk
Düşük-orta: salt okur, şema yok. Baskın risk yanlış "Yok" — prod'da metrik kolu (`target_info` + pod etiketi eşlemesi)
boşsa her şey "Kısmi" görünür; bu yüzden kaynak satırı ve Bilinmiyor durumu zorunlu.

## Tahmin
Dilim 1 ~yarım gün; dilim 2 ~2 saat; dilim 3 ~2 saat.

## Açık sorular (her birinde öneri)
1. **Yer:** Clusters sekmesi mi, ayrı `/coverage` sayfası mı? — Öneri: Clusters sekmesi (KSM'nin evi, cluster/ns süzgeci hazır).
2. **OpenShift DeploymentConfig:** `kube_replicationcontroller_owner` sorgusu eklensin mi (6. seçici, isteğe bağlı)? Eski
   "DeploymentConfig yok" kısıtını (`normalize.go:18`) bu özellik için kaldırır. — Öneri: evet; yoksa DC iş yükleri her
   rollout'ta yeni kimlik alır ve sayılar şişer. Alternatif: RC adındaki `-<N>` sonekini soymak (ad türetmesi, daha zayıf).
3. **Sistem namespace'leri:** varsayılan gizlensin mi (`kube-*`, `openshift-*`, operator ns)? — Öneri: evet, "sistem
   ns'lerini göster" anahtarıyla; liste dilim 1'de sabit, ayar sonra.
4. **Takım kırılımı:** servisi olmayan (Yok) iş yükünün takımı nereden? — Öneri: dilim 1'de "Takım" kırılımı yalnız servisi
   olanlar için, Yok'lar "(takımsız)"; namespace etiketi (`kube_namespace_labels`, yeni seri) ayrı karar.
5. **"Tam" tanımı log içersin mi?** — Öneri: dilim 3'e kadar Tam = iz + metrik; log sütunu "?" gösterir.
6. **Prod metrik kolu:** prod VM'de `target_info` ve pod etiketi eşlemesi (Settings → LabelMap) var mı? Yoksa dilim 2'deki
   `host_name` yedeği onaylanır mı? — Öneri: önce prod'da `count(target_info)` ve `kube_pod_info` / `kube_pod_owner` /
   `kube_replicaset_owner` varlığını PromQL konsolundan ölç (5 dk), sonra dilim 2'yi buna göre kes.
7. **Prod KSM kaynağı:** entity syncer prod'da hangi Remote Cluster(lar)la koşuyor — Thanos mu, VM mi? Remote Cluster
   kaydı VM URL'sine işaret edebilir (Prom uyumlu). — Öneri: mevcut Remote Cluster'larla başla; KSM'nin VM'de olduğu
   cluster için Remote Cluster kaydı VM'i göstersin (kod değişmez).
8. **Windows host'lar:** payda yok (host bugün yalnız span/metrikten biliniyor, `hosts.go`). — Öneri: çekirdeğe
   `InventorySource` arayüzü (Kind, ID, Scope, Team) dilim 1'de konur; hostagent keşfi (Faz 3) ikinci kaynak olur,
   sinyal tarafı `LiveHost.Services` ile aynı. Şimdi UI'da host sekmesi yok.
9. **MCP / CoSRE:** "bu iş yükü enstrümante değil" cevabı — Öneri: ayrı takip işi (tek MCP aracı, aynı çekirdek), bu spec dışı.

## Dilim planı
1. **Çekirdek + API + sekme (iz + metrik, mevcut veri):** `LiveService` kaynak biti; `entity/coverage.go` SAF sınıflama +
   `InventorySource`; `chstore` `EntityOpenServes`; `internal/api/coverage.go` iki uç + serveCached; FE tipler/api +
   Clusters "Kapsama" sekmesi (özet kutuları, kırılım tablosu, sunucu sayfalı liste, kaynak satırı). Yeni VM/ES sorgusu yok.
2. **Metrik yedeği + OpenShift + rozet:** soru 6/2 kararına göre `host_name` yedeği (entity metrik geçişine ≤ 2 sorgu) ve
   `kube_replicationcontroller_owner`; EntityDetail iş yükü rozeti.
3. **Log sinyali:** lider tick'inde 15 dk'da bir servis düzeyi log varlığı (ES terms / CH logs MV), "Tam" tanımına katılım
   soru 5'e göre.

Spec'i onaylıyor musun? Açık soru varsa o ilkönce.

## Onay (2026-12-16)
Operatör spec'i ve açık sorulardaki ÖNERİLERİN hepsini onayladı; dilim 1 başlıyor.

## Dilim 1 uygulama notları (2026-12-16)
- `LiveService.Src` (`"g"`: 1=span, 2=metrik); `BuildLiveSnapshot` metrik runs kenarlarını ayrıca alır (rels
  tekilleştirmesinde span kazandığı için bit oradan okunamıyordu). Blob'a `ksm` (seri sayıları) ve `so` (span-only) eklendi.
- Sapma: `bridges.go` — pod'un baskın servisi yalnız metrikle biliniyorsa `serves` kenarı `source=metric` yazılır;
  kapsama yalnız `source≠metric` kenarı iz kanıtı sayar (yoksa metrik-only iş yükü "iz var" görünürdü). Eski satırlar
  günlük tazelemede düzelir.
- Sapma: "iz: bayat" eşiği 24 sa değil `RefreshEvery + 2 sa` (26 sa) — kalıcı satırın `last_seen`'i günde bir tazelenir.
- Bilinmiyor cluster'ın paydası açık `serves` kenarlarındaki `wl:` id'leri (blob yokken bilinen iş yükleri).
- Sekmeler yalnız cluster detayında olduğu için filo görünümü de var: `/clusters?section=coverage` (filo cümlesinin
  altındaki bağlantı). Liste sunucuda durum sırasıyla (Yok → Kısmi → Bilinmiyor → Tam) gelir; tablo resize-only.
- Takım yalnız `service_metadata.OwnerTeam`'den (vmetrics takım etiketi dilim 1'de okunmadı).

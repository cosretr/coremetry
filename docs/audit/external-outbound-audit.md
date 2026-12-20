# Audit — External (giden çağrılar / outbound) sayfası revizyonu

2026-12-20 · taban `v0.10.2665` + çalışma ağacı · salt-okunur kod incelemesi. Canlı CH yok
(`localhost:8123` cevapsız): hiçbir sayı, süre, kardinalite ÖLÇÜLMEDİ (sorgular Dilim 0'da).
Alt ajan açılmadı (brif); keşif doğrudan Grep/Read.

## Özet

External sayfası, rotası ve iki API ucu yerinde duruyor. Sayfa dış hostları ve onları
çağıran servisleri `topology_edges_5m` tablosundan okuyor. Bu tablo bir MV değil; arka
plandaki topoloji işçisinin 5 dakikada bir yazdığı düz tablo. Satırlarında yalnız çağrı
sayısı, hata sayısı, süre toplamı ve kova başına bir p99 değeri var. Bu yüzden host düzeyinde
p50/p95, gerçek pencere p99'u, 1 dakikalık seri ve ortam süzgeci bugün bu kaynaktan
verilemiyor. Yol kırılımı çekmece açılınca ham `spans` üzerinden okunuyor, en çok 6 saat ve
10 satırla sınırlı. CoSRE `outbound_call` aracı host listesi ve trend için aynı SQL'i
kullanıyor, ham okumalarında ise iki farkla ayrışıyor (çıkış geçidi dönüşümü ve "cevapsız"
kapısı yok).

Önerim seçenek A. İlk adım, giden HTTP/RPC client span'lerinden beslenen iki yeni MV:
`outbound_summary_1m` ve `outbound_summary_5m`. Boyutlar servis, ortam, hedef host, metot,
normalize yol ve durum sınıfı; her satırda TDigest durumu tutulur. TTL `retention.spans`'i
izler. İkinci adım, External'ı Endpoints gibi iki seviyeli bir sayfaya çevirmek: host listesi
→ host detay sayfası. Detay sayfasında yol tablosu, 1 dk RED grafikleri, çağıranlar ve örnek
trace'ler olur. MV'nin şekli ve 1 dk eşiği prod kardinalite ölçümüne ve operatör kararına
bağlı.

## Bugünkü durum

### 1. Sayfa işlev dökümü ("işlev kaybı yok" listesi)

Rota `App.tsx:47` (lazy) + `App.tsx:208` `/external`. Sidebar girişi v0.8.490'da gizlendi
(`Sidebar.tsx:124` yorumu); çalışma ağacında `Sidebar.tsx:119-122` `/external` girişini
`Globe` ikonuyla geri ekliyor. Bu değişiklik commit'lenmedi, Hosts gizli kalıyor.

| # | İşlev | Kanıt |
|---|---|---|
| F1 | Zaman aralığı URL'de (`useUrlRange`), `timeRangeToNs` `useMemo` içinde | `External.tsx:69-71` |
| F2 | Liste sorgusu `['external',from,to]`, staleTime 30 sn, keepPreviousData; **polling yok** | `:73-78` |
| F3 | Tablo türü: kayıt listesi `useDataTable` (storageKey `external`, sıralanabilir + genişlik ayarlı), varsayılan sıralama `calls desc` | `:104-112` |
| F4 | Sütunlar: Host (vendor katalog adı + ham host), Category rozeti (renksiz), Calls, Req/min (calls/pencere dk), Error % (ton >1 warn, >5 err), Avg ms, P99 ms (ton >200 / >1000), Callers | `:42-53`, `:150-179` |
| F5 | Host hücresi gerçek `<Link replace>` → `?host=` çekmecesi; title'da top operasyonlar | `:145-156`, DECISIONS v0.10.1414 (`docs/DECISIONS.md:8538`) |
| F6 | Callers hücresi: sayı + ilk 3 servis `EntityLink` (servis sayfası, aynı aralık) + "+N"; title'da tüm adlar | `:166-178` |
| F7 | Klavye j/k/Enter satır açma (`onOpen`) | `:109-111` |
| F8 | Yükleniyor / hata / boş durumu tablonun içinde; boş metin hangi özniteliklerin okunduğunu söyler | `:117-125` |
| F9 | 500 satıra kadar `cv-row` (content-visibility) — ">100 satır" kuralı karşılanıyor | `:149`, `globals.css:1919`, `external.go(chstore):448` |
| F10 | Çekmece `DetailSheet` (genişlik ayarlı, Esc/✕), URL-first `?host=` | `:187-189`, `:225-227` |
| F11 | Çekmecede "Explore'da aç" linki: `peer.service = "<host>"` DSL | `:217`, `:233-237` |
| F12 | Trafik: Calls / Errors / P99 için 5 dk `SheetTrendRow` sparkline (uPlot yok) | `:243-252` |
| F13 | Çağıran servisler tablosu (`useDataTable` `external-host-callers`, ≤100): Service (EntityLink, title top etiketler), Calls, Err %, Avg, P99 | `:58-65`, `:255-279` |
| F14 | "En çok çağrılan yollar": ≤10 normalize yol, statik tablo (Yol, Çağrı, Hata %, P99), kırpılan pencere ve okuma hatası ayrı gösterilir | `:287-293`, `ExternalPaths.tsx:71` |
| F15 | Vendor sınıflandırma (Display/Category), `classifyExternal` | chstore `external.go:120-122` |

Yok: ortam/servis süzgeci (`useUrlEnv` yok), arama, p50/p95, 1 dk, yol serisi, metot/durum
kırılımı, örnek trace; yol satırı tıklanmaz. F11 yalnız `peer.service` süzer, `server.address`
ile adlanan hostta boş döner [V].

### 2. Veri yolu

- API: `internal/api/external.go:15-18` iki uç, ikisi de `serveCached` 30 sn. Anahtar
  `external:<bucket>` ve `external-host:<host>:<bucket>` (`:24`, `:39`); bütün girdileri
  içeriyor, çünkü ortam parametresi yok.
- Liste SQL'i `externalHostsSQL` (chstore `external.go:422-450`): `topology_edges_5m FINAL`,
  `node_kind='external'`, `GROUP BY child_node`. Enstrümante servis dışlaması LIMIT'ten önce,
  HAVING'de yapılıyor (`:446`, v0.10.1266/1344 açıklaması `:228-260`). Sonuçta LIMIT 500 ve
  `max_execution_time=10` var. p99 değeri `max(p99_ms)` (`:440`).
- Çekmece: `externalCallersSQL` (`:454-481`, LIMIT 100) + `externalTrendSQL` (`:484-510`, 5 dk
  kova, LIMIT 5000) + `GetExternalHostPaths` (`:212-224`). Yol okuması hata verirse çağıranlar
  ve trend yine gelir; hata ayrı bir alanla bildirilir (`:208-211`).
- Sayımlar ağırlıksız `sum(calls)` (`:437`); `w_calls` var (`store.go:4874-4875`), CoSRE
  okumaları kullanıyor (`sampling_weighted_cosre.go:17-18`).

### 3. `topology_edges_5m` external kenarları (soru 2)

DDL `store.go:4013-4067`: `ReplacingMergeTree(version)`, ORDER BY `(time_bucket,
parent_service, child_node, node_kind, protocol)`, TTL 14 gün. Sayaç kolonları `calls`,
`errors`, `sum_duration_ns` ve `p99_ms`. `p99_ms` bir Float64 nokta tahmini; TDigest durumu
DEĞİL (`:4021-4028`). Kolon yorumu bunu "max across buckets — conservative" diye kabul
ediyor. `parent_env` ORDER BY dışında ve yalnız görüntüleme amaçlı; v0.10.1455 da bu yüzden
MV'de ortam süzgeci kullanmıyor (`docs/DECISIONS.md:9765`). Tablo bir MV değil: işçi
`WriteTopologyBucket` (`topology.go:517`) her 5 dakikalık kova için INSERT…SELECT koşuyor
(`:728-748`). Agregat kuralı (`clickhouse-schema` §2) bu tabloyu "Go işçisi + düz tablo"
diye sınıflıyor.

**Sonuç:** host düzeyinde avg, hata oranı ve 5 dk seri MV'den verilebiliyor (bugün de öyle).
p50/p95 ve gerçek pencere p99'u verilemiyor; bunun için birleştirilebilir bir durum gerekir.
1 dk seri de verilemiyor, çünkü kova 5 dk. Ortam süzgeci bu kaynakla güvenilir değil.

### 4. "External" tanımı (soru 4)

Düğüm adı işçinin `multiIf` dalında üretiliyor (`topology.go:840-858`):
1. `peer_service != '' AND kind='client'` → `ext:<peer_service>`. Cevaplı ya da cevapsız
   olması fark etmiyor.
2. Yedek: `kind='client'`, host zinciri dolu, `http_method` ya da `rpc_system` dolu ve
   **cevapsız** (span_id, pencere boyunca hiçbir server span'in parent_id'si değil,
   `:784-795`). Ayrıca host bilinen bir servis adı olmamalı → `ext:<server.address|net.peer.name>`.
3. Host zinciri `peer_service → server.address → net.peer.name` (`:731-736`). Çıkış geçidi
   deseni (`/<host>_<port>/<Svc>/…`) düğüm adını `<Svc>@<host>:<port>`'a çeviriyor
   (`:1582-1596`). **`url.full`'ın host kısmı kimliğe girmiyor**; url.full yalnız yol
   kırılımında ve geçit deseninde okunuyor.

Okuma tarafı dışlama yapıyor: aday ad (ham host, port'suz host, k8s `*.svc.cluster.local`
ilk etiketi, etiket önekleri) bilinen bir `service.name`'e çözülüyorsa satır listeye
girmiyor (chstore `external.go:94-100`, `:228-260`).

**Başka kümedeki enstrümante servis:** o kümenin server span'leri aynı Coremetry'ye
geliyorsa çağrı cevaplıdır. Bu durumda yalnız `peer.service` set edilmişse ext kenarı
yazılır ve okuma dışlaması adı servise çözerek onu eler. Sonuç olarak böyle çağrılar
External'da görünmez, topolojide servis kenarı olarak görünür. Karşı küme bu Coremetry'ye
yazmıyorsa çağrı cevapsızdır ve External'da görünür. Karşı tarafın server span'i
örneklemeyle düşmüşse çağrı yine External'a girer [V]. Ingress hostu üzerinden giden ve
`peer.service` taşımayan küme içi çağrı, karşı tarafta server span'i varsa External'da
görünmez. Operatörün istediği "küme içi servis adresleri" görünümü bu yüzden bugünkü
tanımla kısmen çelişiyor (Soru 3).

### 5. Yol kırılımı (soru 3 zemini)

MV yok, çünkü url boyutu kenar tablosunu url kardinalitesiyle çarpardı (`external_paths.go:20-42`,
`docs/DECISIONS.md:9714`). Sınırlar: `service_name IN` çağıranlar, ≤6 sa (`:65`), PREWHERE
client/db/msg, LIMIT 10, `max_execution_time=8`, p99 `quantileTDigest` (`:238-261`); URL
zinciri `url.full → http.url → url.path → http.target → http_route` (`:213-218`).

**Query string normalizasyonda düşüyor:** `path(u)` / `cutQueryStringAndFragment(u)`
(`:247`). Gerekçe yalnız kardinalite. Kimlik çökertme kuralları UUID, tamamı rakam ve
≥8 karakterlik hex segmentleri `{id}` yapıyor, iki geçişte (`:100-116`, `:77`). Uzun base64
segment bilerek çökertilmiyor (`:95-99`), bu yüzden kural setinin kendisi kardinaliteyi
sınırlamıyor; sınırı LIMIT 10 koyuyor. Metot ve durum sınıfı gruplamaya girmiyor.

**Kod okumasından tutarsızlık (ölçülmedi):** yol okuması host'u `externalPeerHostSQL = ?`
ile eşliyor (`:254`). Geçit düğümünün adı ise `<Svc>@<host>:<port>` (`topology.go:1596`),
yani geçit düğümlerinin yol tablosu hep boş kalır. Ayrıca yol okumasında "cevapsız" kapısı
yok; aynı host cevaplı çağrılar da alıyorsa yol sayıları host sayısından büyük çıkabilir.

### 6. Endpoints yalnız gelen istekleri sayıyor

`endpoints.go:587-592` `kind NOT IN ('client','producer')`; EndpointDetail dipnotu
"outbound client spans count under the callee" (`EndpointDetail.tsx:463-465`).
`/api/endpoints/downstream` (`api.go:729`, `endpoints_detail.go:316-327`) yolun en yavaş
trace'lerinden alınan bir örneklemle zamanı bölüştürüyor; bu bir pencere ölçümü değil.
Ayrıca servis sayfasında VM HTTP client histogramından gelen "Giden çağrılar · hedefe göre"
tablosu var (`DownstreamTargetsTable.tsx:1-7`, `downstream_red.go:14-23`): örnekleme
öncesi tam sayım, yalnız VM kipinde, `server_address` başına. Bu tablo yol bilmiyor.

### 7. Performans (soru 6)

Ölçülmedi. Liste/çağıran MV'de, 30 sn önbellekli; HAVING regex'i GROUP BY sonrası host
başına bir kez. Yol okuması ham spans, 24 sa seçimde de ≤6 sa (beyanlı) — invariant 3'e
belgeli istisna (v0.9.1255). Bütçe uyumu Dilim 0'da ölçülür.

### 8. CoSRE `outbound_call` ile tanım paylaşımı (soru 7)

- **Ortak:** `OutboundHostCallers` = `externalCallersSQL` (`outbound_calls.go:426-452`),
  trend `externalTrendSQL`'den (`:458-466`), yol/host/normalize aynı sabitler (`:203-209`).
- **Ayrışan:** ham okuma (`:176-216`) ve sonda (`chat_loopfirst_tools.go:859`) geçit dönüşümü
  ve cevapsız kapısı olmadan; `outboundProbeMVSQL` (`:509-522`) ve
  `outboundExternalCallersSQL` (`:538-547`) servis dışlaması yapmıyor. Birleşme Dilim 5.

## Seçenekler ve önerilen karar

**Verilmiş girdi (operatör, 2026-12-20):** outbound 1m ve 5m tablolarının satır TTL'i
`retention.spans`'i izler (Coremetry varsayılan retention, varsayılan 30 gün,
`retention_trace_mv.go:6`). Sabit bir TTL olmaz. Emsal `applyTraceMVTTL`
(`retention.go:193-201`, `retention_trace_mv.go:3-22`): inner tabloya
`MODIFY TTL … materialize_ttl_after_modify=0` + `ttl_only_drop_parts=1`. Admin Settings ›
Retention'dan yapılan değişiklik aynı ALTER yoluyla canlı uygulanır.

### A (önerilen) — yeni MV çifti + iki seviyeli External

**Veri.** `outbound_summary_1m` ve `outbound_summary_5m`, combined MV olarak `canonicalMVs()`
içinde. db_summary_1m ve messaging_summary_1m emsali (`store.go:2171-2198`, `:2304-2340`):
iki MV de spans'ten bağımsız beslenir, aralarında kaskad yoktur.
- **Kaynak:** `kind='client' AND db_system='' AND msg_system=''`, host zinciri dolu
  (`externalPeerHostSQL` + `gatewayExtExpr` → geçit adı düğüm adıyla aynı).
- **Boyutlar:** `service_name`, `deploy_env`, `host`, `method` (http_method | rpc_system),
  `path` (`externalPathNormalizeSQL` + tavan), `status_class` (2xx…5xx/err/'').
- **Durumlar:** count, countIf(error), sum(duration), `quantilesTDigestState(0.5,0.95,0.99)`.
  ORDER BY `(host, service_name, path, …, time_bucket)` (filtre öznesi önce;
  db_statement_summary_1m emsali).

**Kardinalite sınırı.** MV INSERT anında top-N yapamaz; sınır ifadede olmalı: (i) mevcut
`{id}` kuralları, (ii) ilk N segment (öneri 4), (iii) segment ≤64 karakter yoksa `{long}`,
(iv) `substring(path,1,200)`. Go ve SQL tek listeden (`externalPathRules` deseni); okuma host
başına top-N + "diğer". **LowCardinality yalnız ölçülen kolonlara**
(`clickhouse-schema` C3): `host` ve `path` düz String; `method` ve `status_class` LC.

**1m + 5m kademesi.** Seçici `outboundGrainFor(from,to,fineCovers)`; desen
`dbTrendGrainFor` (`db_detail_trend.go:31-60`) ve `sourceCovers` (`prior_coverage.go:114`,
ilk kova kapsamıyorsa sessizce 5m'e düşer). Pencere eşiği bir operatör kararı (Soru 1).
Emsaller: DB ve messaging ≤3 sa, statement ≤6 sa. Satır maliyeti: sürekli trafikte 1m tablo
5m'in en çok ~5 katı satır taşır, seyrek trafikte daha az. TTL = retention.spans olduğu
için 1m tablo 7 gün yerine spans saklama süresi boyunca durur; varsayılan 30 günde bu,
7 günlük emsallere göre ~4,3 kat saklama demek. Gerçek satır ve disk ölçülmedi. Tahmin
formülü: `satır/gün(1m) ≈ Σ_dakika uniq(service,env,host,method,path,status_class)`.
Ölçüm sorgusu Dilim 0'da. Geriye dolmaz; tarihçe kurulumla başlar.

**"Dış" tanımı.** MV INSERT anında "cevapsız" hesaplayamaz (başka span gerekir); MV
popülasyonu topolojiden geniştir (küme içi `server.address` çağrıları dahil). Öneri: kapsam
düğmesi — **Dış** (varsayılan: host `topology_edges_5m` dış kümesinde VE servis dışlamasını
geçiyor) / **Tümü** (MV'deki her giden host). Dış kapsamda aynı hosta giden cevaplı çağrılar
sayıya girebilir; sapma Dilim 0'da ölçülür.

**UI (soru 5, seçenek a).**
- `/external` listesi `DataTable` olarak kalır (F1–F9 aynen). Sütunlara p50/p95/p99 ve
  satır sparkline'ı eklenir; ortam süzgeci (`useUrlEnv`) ve sunucu tarafı host araması gelir.
- Satır tıklanınca `/external/host?host=` tam sayfası açılır (EndpointDetail v0.9.839
  emsali). Sayfada RED karoları (`MetricTile`, `StatTile`), 1m/5m uPlot grafikler
  (çağrı/sn · hata % · p50/p95/p99), yol tablosu (`DataTable` + `useDataTable`, sunucu
  sayfalı, yol → `?path=` ile yol odaklı görünüm), çağıranlar (F13), örnek ve hatalı
  trace'ler (`tracesLink` deseni) ve Explore linki (F11, `server.address` dahil düzeltilmiş)
  yer alır.
- Çekmece işlevleri (F10–F14) sayfaya taşınır; çekmecenin kaldırılması Soru 4.

**Maliyet:** şema + API + FE dilimleri (Dilim 2–4). **Risk:** yol kardinalitesi ölçülmedi;
bozuk MV ifadesi ingest'te `write_failed` üretir (`clickhouse-schema` §8); yeni 1m tablo
boşken `sourceCovers` 5m'e düşer.

### B — Endpoints'e "Giden" sekmesi

Aynı MV'ler gerekir; Endpoints'in `(service, route)` kimliği ve inbound sözleşmesi
(`endpoints.go:587-592`, dipnot `:463`) bulanıklaşır — `endpoints-url-path-fallback-audit.md`
§5 "Aleyhte" aynı riski not etmişti; host bakışı ("bu API'yi kim çağırıyor") kaybolur. Önerilmez.

### C — servis detayında "Giden çağrılar" sekmesi

Aynı MV'ler, `service_name = ?` okuması. VM kaynaklı `DownstreamTargetsTable` ile başlık
paylaşır (tam sayım vs örneklenmiş — açıklama şart). A'nın ardılı olabilir (Dilim 6).

### D — MV'siz: yalnız UI revizyonu

Ortam, p50/p95, 1 dk yok; yol ≤10 ve ≤6 sa — "Endpoints gibi" isteğini karşılamaz. Reddedilir.

## Kapsam dışı

- PII redaksiyonu / url maskeleme (operatör: tam doğruluk); query string yalnız kardinalite için düşer.
- `topology_edges_5m` ORDER BY'ına ortam (yeni tablo + geri doldurma; `store.go:4059-4061`).
- External'a örnekleme ağırlığı (`w_calls`) — ayrı küçük dilim, `kuyruk`'a.
- Hosts sayfası; messaging/DB giden çağrıları (kendi sayfaları); "dış host p95 > X" alarmı (ayrı spec).
- CoSRE yönlendirme ve router metinleri; yalnız veri kaynağının birleşmesi Dilim 5'te.

## Dilim planı

| # | Kapsam | Giriş ölçütü | Çıkış ölçütü | Koruma | Risk |
|---|---|---|---|---|---|
| 0 | Prod ölçümü (kod yok): host×yol ham/normalize kardinalite, dakika başına uniq grup, cevaplı/cevapsız oranı, yol okuması süresi 1/6 sa (`system.query_log`) | operatör prod erişimi (Soru 5) | sayılar bu belgeye ek | sorgular aşağıda | prod yükü: `max_execution_time=60`, ≤1 sa pencere |
| 1 | Sidebar girişi commit + gönderim (çalışma ağacındaki değişiklik) | — | `/external` menüde | mevcut sidebar testleri | yok |
| 2 | Şema: `outbound_summary_1m` + `_5m` MV, normalize/tavan ifadesi tek listeden, retention.spans TTL bağlama, gün-bir üç kayıt (highVolumeTables + defaultShardPolicy + tablesWithoutTraceID) | Dilim 0 + Soru 1/2 | MV'ler doluyor; `EXPLAIN` primary key kullanıyor | 1m metni 5m'den türeten test (messaging_summary_1m_test emsali), Go↔SQL normalize eşlik testi, TTL testi | ingest `write_failed`; kardinalite |
| 3 | API: `/api/external` MV'den p50/p95/p99 + env; `/api/external/host` yeni detay + `/api/external/host/paths` (sayfalı) + `outboundGrainFor`; önbellek anahtarı tüm girdiler | Dilim 2 | yanıtlar 1m/5m doğru; `TestApiGoDoesNotGrow` | saf seçici tablo testi, SQL sınır testi (CHECK 6) | 5m/1m toplam farkı |
| 4 | FE: liste sütunları + env + arama; `/external/host` detay sayfası; çekmece işlevleri taşınır (F10–F14 eşlemesi) | Dilim 3 + Soru 4 | işlev eşleme testi; iki tema ekran görüntüsü | `tableUnityRatchet`, satır link testi (v0.10.1414 deseni) | işlev kaybı |
| 5 | CoSRE `outbound_call` ham ve sonda okumalarını MV'ye bağla, geçit ve dışlama eşliği | Dilim 3 | cevaplar MV kaynaklı; kaynak metni güncel | mevcut `TestOutbound*` + yeni eşlik testi | yönlendirme regresyonu |
| 6 | (isteğe bağlı) Servis detayında "Giden çağrılar" span sekmesi | Dilim 3 + Soru 6 | sekme; VM kaynağıyla yan yana açıklama | render testi | iki kaynak karışıklığı |

Sıra: 0 → 2 → 3 → 4 → 5/6. Dilim 1 bağımsız. Dilim 0 sorgusu (dakika başına grup, kardinalite
tahmini, prod'da koşulur):

```sql
SELECT toStartOfMinute(time) m,
  uniq(service_name, deploy_env,
       coalesce(nullIf(peer_service,''), nullIf(attr_values[indexOf(attr_keys,'server.address')],''),
                nullIf(attr_values[indexOf(attr_keys,'net.peer.name')],''),''),
       http_method,
       path(coalesce(nullIf(attr_values[indexOf(attr_keys,'url.full')],''),
                     nullIf(attr_values[indexOf(attr_keys,'http.url')],''),'')),
       intDiv(http_status,100)) AS grup
FROM spans PREWHERE kind='client' AND db_system='' AND msg_system=''
WHERE time >= now() - INTERVAL 1 HOUR
GROUP BY m ORDER BY m LIMIT 100 SETTINGS max_execution_time = 60
```

Ham yolla ölçer (üst sınır); ikinci koşu `externalPathNormalizeSQL` ile.

## Operatör kararları

1. **1 dk pencere eşiği.** Pencere ≤ kaç saatse 1m tablo okunsun? Seçenekler: ≤3 sa
   (DB/messaging emsali), ≤6 sa (statement emsali), ≤24 sa. Öneri: **≤6 sa**. Giden çağrı
   olayları çoğu zaman saatlik incelenir; 360 nokta uPlot'ta okunur kalır. Cevapsız kalırsa
   Dilim 3 bekler (Dilim 2 eşikten bağımsız gönderilebilir).
2. **MV boyutları ve yol tavanı.** (a) önerilen set: servis, ortam, host, metot, yol, durum
   sınıfı; (b) durum sınıfı olmadan (satır daha az); (c) yolsuz, yalnız host (yol yine ham
   okumayla). Öneri: **(a)**, ilk 4 segment ve segment ≤64 karakter tavanıyla, Dilim 0
   ölçümü bu tavanı doğrularsa. Cevapsız kalırsa Dilim 2 bekler.
3. **"Dış" kapsamı.** Liste (a) bugünkü topoloji tanımıyla mı (cevapsız + servis dışlaması),
   (b) "Dış / Tümü" düğmesiyle mi (küme içi adresler Tümü'de), (c) yalnız Tümü mü? Öneri:
   **(b)**, varsayılan Dış. Cevapsız kalırsa Dilim 3–4 bekler.
4. **Çekmecenin kaldırılması.** Satır tıklanınca yalnız detay sayfası mı açılsın (çekmece
   kalkar, işlevleri sayfaya taşınır), yoksa çekmece hızlı bakış olarak kalsın mı? Öneri:
   kaldırılsın (EndpointDetail emsali), F10–F14 eksiksiz taşınsın. Cevapsız kalırsa Dilim 4
   bekler.
5. **Prod ölçümü.** Dilim 0 sorgularını kim koşacak: operatör mü koşacak, erişim mi
   verilecek? Cevapsız kalırsa Dilim 2 bekler.
6. **Servis detayı sekmesi (C).** Dilim 6 açılsın mı, yoksa VM kaynaklı mevcut tablo yeterli
   mi? Öneri: Dilim 4'ten sonra karar verilsin. Cevapsız kalırsa yalnız Dilim 6 bekler.

## Kararlar (operatör, 2026-12-20)

- **Saklama süresi:** outbound 1m ve 5m tabloların TTL'i Coremetry varsayılan saklama
  süresini izler (`retention.spans`; `applyTraceMVTTL` emsali). Ayrı sabit TTL yok.
- **Soru 3 — "Dış" kapsamı:** (b) kabul. Listede "Dış / Tümü" düğmesi, varsayılan **Dış**;
  küme içi adresler (`*.svc.cluster.local`, ingress host'ları) yalnız **Tümü**'de görünür.
- **Soru 4 — Çekmece:** kaldırılır. Satır tıklanınca yalnız host detay sayfası açılır;
  çekmecenin işlevleri (F10–F14) detay sayfasına eksiksiz taşınır (EndpointDetail emsali).
- **Soru 1 — 1 dk eşiği:** pencere ≤ 6 sa ise `outbound_summary_1m`, üstü `_5m`.
- **Soru 2 — MV boyutları:** (a) servis, ortam, host, metot, normalize yol, durum sınıfı;
  yol tavanı ilk 4 segment, segment ≤ 64, toplam ≤ 200 karakter (Dilim 0 doğrularsa).
- **Soru 5 — Prod ölçümü:** Dilim 0 sorgularını operatör koşar (oturumun prod erişimi yok);
  sonuçlar bu belgeye eklenir.
- **Soru 6 — Servis detayı sekmesi:** Dilim 4'ten sonra karar verilir.
- Açık soru kalmadı; Dilim 2 Dilim 0 sonuçlarını bekler.
- **Dilim 2 uygulandı (v0.10.2668, ölçümden önce — operatör: "Sen yaz, ölçüm sonra"):** MV'ler ve TTL bağı;
  ayrıntı `docs/DECISIONS.md` 2026-12-20. Tavan sabitleri Dilim 0 sonucuyla gözden geçirilir.
- **Dilim 3 uygulandı (v0.10.2669):** `/api/external`, `/api/external/host` MV'den;
  `/api/external/host/paths` yeni (sunucu sayfalı). Ayrıntı `docs/DECISIONS.md` 2026-12-20 v0.10.2669.
- **Dilim 2b — MV yolu (operatör, 2026-12-20; v0.10.2670):**
  1. Çıkış geçidi öneki `/<ip>_<port>/<Svc>` MV yolundan sökülür. MV'nin host kolonu geçit çağrısında
     `<Svc>@<ip>:<port>` (topoloji ext: adı), yani üç bileşen de hostta; önekin tamamı sökülür.
  2. URL'siz RPC çağrısında yol `/<rpc.service>/<rpc.method>` (HTTP yollarıyla aynı biçim ve tavan).
  3. 4 segmentte kesilen yolun sonuna `/…` eklenir (yalnız gerçekten kesildiyse; 200 bayt tavanının içinde).
  4. Outbound MV'leri saatlik partition enforcer'ına eklenir (spans + 1 gün, trace MV'leri emsali).
  Tavan sabitleri değişmedi (4 segment, 64, 200; Dilim 0 ölçümünü bekler). Ayrıntı `docs/DECISIONS.md` v0.10.2670.
- **Dilim 4 kapsamına (operatör, 2026-12-20):** (i) FE `envelope=1` zarfına geçtiği commit'te
  `/api/external` çıplak dizi yolu kaldırılır (geri uyumluluk şimi yok); (ii) yol tablosu yol
  başına tek satır kalır (Endpoints `endpoints.go:979` emsali), yol detayına metot süzgeci eklenir.
- **Dilim 4 uygulandı (v0.10.2671):** operatörün `/external/host` sayfası (2026-12-20) esas; liste RED sütunları +
  sparkline + ortam + arama + Dış/Tümü, detayda summary karoları, `bucketSec`'e bağlı grafikler, sunucu sayfalı yol
  tablosu + metot süzgeci + `?path=` odağı, trace/Explore pivotları. `/api/external` yalnız zarf. F1–F15 eşlemesi
  `frontend/src/pages/external/functionMap.ts`. Ayrıntı `docs/DECISIONS.md` v0.10.2671.

## Bayat satırlar

- `docs/DECISIONS.md:9722` "(VM'de dış çağrı metriği yok)" (2026-10-23) →
  `internal/api/downstream_red.go:14-21` (2026-11-21): VM HTTP client histogramından hedef
  başına giden çağrı metriği artık okunuyor (servis başına, yolsuz).
- `frontend/src/pages/External.tsx:27-30` yorumu "server.address semconv fallback ships as
  the v2 aggregator slice" → `internal/chstore/topology.go:849-858`: yedek v0.8.448'den beri
  işçide var.

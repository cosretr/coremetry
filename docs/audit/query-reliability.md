# Sorgu güvenilirliği: Faz 0 ölçümü (6 ağır okuma ucu)
Taban v0.10.2639 · 2026-12-16 · yalnız ölçüm: ürün kodu değişmedi, prod'a erişilmedi, yerel CH'de yalnız okuma (istisnalar §5).
## Özet
Altı ucun hiçbiri okunan satır ya da bayt sınırı koymuyor; ortak fren yalnız 15-25 sn'lik `max_execution_time` ile bağlantı düzeyindeki bellek tavanı. Kaynak tükenince yalnız `/api/traces` etiketli kısmi sonuç dönüyor; öteki beş uç 500 dönüyor ve önyüz bunu ya çıplak CH metniyle, ya boş veri gibi, ya da nedensiz bir cümleyle gösteriyor. İki sessiz yanlış sonuç yerelde yeniden üretildi: span-metric uçlarında alfabetik `LIMIT 50000` en büyük seriyi düşürüyor, `/api/traces/aggregate` 7 günde 620.833 trace'in yalnız en yeni 200.000'ini sayıp etiketsiz dönüyor. Prod'da hiçbir şey ölçülmedi; §3'teki sorgular bu boşluk için.
## 1. Uç tablosu

| Uç | Kaynak | Zaman sınırı | Satır sınırı | Sınır aşılınca | Kullanıcı ne görür |
|---|---|---|---|---|---|
| `GET /api/traces` [T] | `trace_summary_5m` (çipsiz, ≥5 dk); yoksa ham `spans`, iki aşama / probe | varsayılan 1 sa; üst kelepçe yok; tükenince ≤2 kez yarılanır (yalnız pencere >30 dk iken) | sayfa 50, tavansız; aday ≤6000; sıralama en yeni 5000 içinde; 25 sn (hafif 1. aşama 25/60/120) | 159/241/202/deadline → kısmi sonuç + `coveredFrom`/`narrowedFrom`; 307 → MV'den ham yola → 500 | "Kısmi sonuç — daha dar aralık seçin" + "Daha uzun bekle"; 307 ve diğerleri: genel başlık + çıplak `HTTP 500: {"error":"…code: NNN…"}` |
| `GET /api/traces/aggregate` [A] | `trace_summary_5m` + süzgeçsiz, LIMIT'siz `in_raw` (`GLOBAL IN (SELECT DISTINCT trace_id FROM spans …)`); yoksa ham | from/to boşsa YOK (tam tarama) | iç `LIMIT 200000` en yeni trace; dış limit tavansız (önyüz 200); MV 15 sn, ham 25 sn | MV'de her hata yutulur, ham yeniden koşar (≤40 sn) → 500; kısmi yok | sınıflı başlık (zaman aşımı / bellek) + çıplak 500 metni; kesmede işaret yok; istek iptal edilemiyor |
| `GET /api/spans/metric` [M] | `service_summary_5m` → `operation_summary_5m` → dar rollup → ham | yalnız istemci; from/to yoksa zaman yüklemi hiç yok | `ORDER BY gk, bucket LIMIT 50000`, sonra top-50 + kuyruk; 25 sn (rollup 15) | MV/rollup hatası yutulur → ham; ham 159/241 → 500; ardışık en kötü 65 sn > önyüz 60 sn | "⚠ Sorgu A hata verdi" + çıplak 500 metni; tavan dolunca "satır tavanı doldu" |
| `POST /api/spans/metric-batch` [B] | `operation_summary_5m` → dar rollup → ham (yerelde 145/145 ham) | `from=0` → `time >= 1970`, fiilen sınırsız | `LIMIT 50000` sabit yazılmış; top-N yok; 25 sn | 500; logda süzgeç (`q=`) yok; MV hatası yutulur | hacim şeridinde "No traces in view to bucket." (hata boş veri gibi); kesme hiç gösterilmez |
| `GET /api/spans/heatmap` [H] | hep ham `spans`; >1/6/24 sa `cityHash64(trace_id) % N` örnekleme (WHERE yüklemi, okunan baytı azaltmıyor) | varsayılan 15 dk; üst kelepçe yok; 25 sn | `LIMIT 100000`, dolmaz (≤13,5k grup) | 159 → 500; kısmi / ucuz plan yok | Explore: "Bu sorgu için veri yok" + "Daha geniş bir zaman aralığı … dene" (ters yön); anomali: "Isı haritası okunamadı." |
| `GET /api/spans/bubbleup` [U] | hep ham `spans`; totals + anahtar keşfi + anahtar başına ayrı tarama (≤30, 6 eşzamanlı) | varsayılan 15 dk; üst kelepçe yok; toplam ≤100 sn > önyüz 60 sn | anahtar 30, değer 6, eşik ≥5 | tek anahtarın hatası tüm raporu düşürür → 500 | "BubbleUp query failed." (neden yok); istek iptal edilemiyor |

Dipnotlar. Go dosyaları `internal/chstore/` (repo, trace_*, spanmetric*, rollup_fastpath, heatmap, bubbleup, mv_fallback, query_memory, store) ya da `internal/api/` (api, cache*, traces_*, span_metric_batch, req_tag, page_warm); önyüz dosyaları `frontend/src/` altında.
- [T] repo.go:2380-2397, 2509-2547, 2899-3112, 3178-3183, 3363-3372, 3808, 3851; trace_raw_light.go:59-70; api.go:3745-3751, 3806; mv_fallback.go:33-76; traces_long_wait.go:75-96; Traces.tsx:1318-1329, 2195-2198; i18n.tr.ts:5015, 5066; api.ts:357
- [A] repo.go:4497-4511, 4604, 4644, 4810-4813, 4819, 4847, 6152-6170; api.go:3990-3991, 4002; aggResult.ts:18-23; Traces.tsx:1346-1352; api.ts:860-861
- [M] spanmetric.go:133-319, 163-168, 280-286, 436-439, 640-642, 1561-1574; spanmetric_tail.go:112-123; rollup_fastpath.go:189, 312-316; api.ts:93, 357; QueryPanel.tsx:95-99, 136-141
- [B] span_metric_batch.go:164-165, 195; spanmetric.go:779-781, 865-874, 1106-1122, 1259-1274; req_tag.go:102-105; Traces.tsx:867; VolumeChart.tsx:91-93; volumeSeries.ts:289
- [H] heatmap.go:80-86, 99-110, 146, 162-173, 208-220; api.go:4376-4379; Explore.tsx:550, 1150-1153; MLTraceHeatmap.tsx:49-51
- [U] bubbleup.go:97, 160-230, 307, 400-415, 495-507; api.go:4422-4425; BubbleUpPanel.tsx:67-69, 86-93; api.ts:3492-3497
- Ortak: `max_rows_to_read`, `max_bytes_to_read`, `read_overflow_mode`, `timeout_overflow_mode` bu uçların ne SQL'inde ne bağlantı ayarında var (store.go:877-924), yani 307 repo ayarından doğamaz. `max_memory_usage` = min(4 GB, 0,6 × sunucu tavanı), dış GROUP BY/sort = min(1 GB, 0,25 ×); sunucu tavanı okunamazsa kelepçe kapalı, 4 GB aynen gider (query_memory.go:41-46, 281-283, 305-327; store.go:877-881). Sürücü ReadTimeout 30 sn (store.go:873); önyüz tavanı 60 sn (api.ts:93).

**Önbellek.**
- Hepsi `serveCached`; TTL traces 20, aggregate 20, metric 30, batch 30, heatmap 30, bubbleup 60 sn; bayat sunum 3 × TTL (cache.go:168, 270; page_warm.go:97-105). Hata yazılmaz (cache.go:183-187).
- Olumsuz önbellek yalnız 159, deadline ve ağ zaman aşımı için 5-10 sn (cache_dsf.go:74-94, 142-153). 241 girmez: her yenileme ağır sorguyu yeniden koşar.
- Kesik ya da kısmi sonuç tam sonuç gibi yazılıyor: traces kısmi (`uncacheable()` kullanılmıyor, traces_list.go:96-98, 191), aggregate 200k, metric `rowsCapped` (api.go:4324-4341), batch kesik. Traces kısmi gövdesi etiketini taşıdığı için not yine görünür.
- SWR arka plan tazelemesi 20 sn bağlamla koşuyor, SQL bütçesi 25 sn (cache.go:405): 20-25 sn süren sorgu arka planda hiç bitmiyor ve DeadlineExceeded olumsuz önbelleğe giriyor.

**Sessiz kesme.**
- aggregate, yerelde kanıtlandı: 7 gün, `groupBy=service` → HTTP 200, 1013 ms, 43 grup, toplam traceCount tam 200.000; aynı pencerede `trace_summary_5m` uniq(trace_id) = 620.833. perMin 19,8 (200k bölü tüm pencere dakikası), gerçek ≈61,6 (~3,1 kat düşük). Hata oranı ve p50/p95/p99 yalnız son ~25 saati temsil ediyor (repo.go:4583, 4604, 4613, 4792, 4819, 4860). Dış 200 grupta "Diğer" ve hasMore yok (yerelde 43 grup, yeniden üretilmedi).
- span-metric ve batch: alfabetik kesme, §2.
- heatmap, yerelde ölçüldü: adım `spanSec/buckets` tamsayı bölmesi, `col ≥ buckets` atlanıyor (heatmap.go:146, 208-211). 1920 px (133 kova), 15 dk'da 30.742 span'in 3.428'i (%11,2), 5 dk / 167 kovada son 133 sn (%44) çizilmiyor. Epoch hizası yüzünden ilk iki kova col 0'da `=` ile eziliyor (heatmap.go:208, 220; 27 span). İkisi de `samplingRate`'e yansımıyor.
- traces liste: sessiz kesme bulunmadı; kesmeler etiketli (`rankedWithinRecent`, `narrowedFromNs`, `partial`, `hasMore`). Yerelde 7 gün + `sort=duration` yanıtında `rankedWithinRecent:5000` görüldü.
- bubbleup: kasıtlı ilk-N'ler panelde yazılı, yanıtta kesilen sayı yok (bubbleup.go:63-74). Panel "Örneklemeli okuma" diyor, bu uçta örnekleme yok (BubbleUpPanel.tsx:124-132).
## 2. Alfabetik kesme: hata ÇIKTI, yerelde yeniden üretildi
- **Yöntem:** ürünün kendi kurucuları çağrıldı. `//go:build qrrepro` etiketli, `package chstore` içinde geçici test: `Store{conn: qrConn}` kurucunun SQL'ini yakalar, `?` yerine literal koyar, `clickhouse-client -d qr_scratch` ile koşar; dönen satırlar ürünün Scan, seri kurma ve top-N/kuyruk kodundan geçer. Veri: geçici `qr_scratch.spans` (`coremetry.spans` şemasıyla); 60.000 tek-span grup `a00001`..`a60000` + alfabede en sondaki `zzz-big` (100.000 span, 116 kova). Sorgu `groupBy=[service.name, tenant.id]`, `count`, 1 sa, adım 30 sn; MV ve dar rollup devre dışı, iki uç da ham yola gitti. Doğru sonuç LIMIT'siz GROUP BY ile ayrıca hesaplandı.
- **Komut** (test dosyası commit edilmedi, koşu için `internal/chstore/` altına kopyalanıp silindi; dizin geçici):
```sh
D=/private/tmp/claude-501/s/004358048360/scratchpad/query-reliability/trunc; T=$(cat $D/T.txt); $D/setup.sh $T; cp $D/zz_qr_trunc_repro_test.go internal/chstore/ && GOTMPDIR=$D/gotmp QR_TO_UNIX=$T go test -tags qrrepro -run TestQRAlphabeticTruncation -count=1 -v ./internal/chstore/ ; rm internal/chstore/zz_qr_trunc_repro_test.go; docker exec coremetry-clickhouse clickhouse-client -q "DROP DATABASE qr_scratch SYNC"
```
- **Gerçek çıktı** (kısaltılmış, run.log):
```text
BAĞIMSIZ DOĞRU (LIMIT'siz) ilk 3 grup [gk, span, kova]: [[[zzz-big t1] 100000 116] [[a00001 t1] 1 1] [[a00002 t1] 1 1]]
KURUCUNUN SQL'İ (spans/metric): … GROUP BY bucket, gk ORDER BY gk, bucket LIMIT 50000 SETTINGS max_execution_time = 25
spans/metric SONUÇ: dönen seri=50 totalSeries(kırpma öncesi)=50000 rowsCapped=true ilk=[a00001 t1] area=1 son=[a00050 t1] tailΣ=49950 zzz-big var mı=false
metric-batch SONUÇ: step=30 seri=50000 toplam nokta=50000 ilk=[a00001 t1] son=[a50000 t1] en büyük alanlı=[a00001 t1] (1) zzz-big var mı=false
--- FAIL: TestQRAlphabeticTruncation (0.58s)
```
- **Beklenen / gerçek:** beklenen ilk seri `zzz-big|t1` (100.000 span), toplam 60.001 seri, kuyruk toplamı ≈ 60.000 − 49. `/api/spans/metric`: `zzz-big` yok, ilk-50 = a00001..a00050, `totalSeries=50000`, kuyruk Σ = 49.950 (doğrusu 59.951); ilk-50 + kuyruk = 50.000 span, gerçek 160.000: zzz-big'in 100.000'i ve a50001..a60000'in 10.000'i yanıtın hiçbir yerinde yok; `rowsCapped=true` dönüyor ama gösterilen ilk-N ve "Diğer" yanlış. `/api/spans/metric-batch`: 50.000 seri, `zzz-big` yok, zarfta işaret yok; kesme tamamen sessiz.
- **Kod yolu:** spanmetric.go:272-282 `GROUP BY bucket, gk ORDER BY gk, bucket LIMIT %d` (SpanMetricRowCap = 50000, :1561) → spanmetric_tail.go:112-122 → trimTopNByArea spanmetric.go:38-49: alana göre ilk-N LIMIT'ten SONRA seçiliyor. Batch: spanmetric.go:1259-1268 sabit `LIMIT 50000`, zarf span_metric_batch.go:195. Kod yorumu durumu biliyor (spanmetric.go:1556-1560); v0.9.458 yalnız işaret ekledi.
- **Eşik** (≈ 50.000 / kova sayısı): metric oto adımda 1 sa ≈416 seri, 24 sa ≈173, 7 g ≈148; açık adımda (2000 nokta) ≈25; batch `mdp=4000` ≈12 grup. Aynı kalıp, bu testte koşmadı: spanmetric.go:430-431, 634-635, 772-773; tracemetric.go:163-164; metricquery.go:144-145.
## 3. Prod salt-okunur sorgular
Sıra: **Q0** önce; `rows_7d` > 0 ise Q1 → Q2 → Q3, tablo yoksa ya da boşsa Q4 + uygulama logu. `<küme>` yer tutucu (`SELECT DISTINCT cluster FROM system.clusters LIMIT 20`). Yalnız SELECT, yalnız system tabloları; Q2 JOIN'li ve en pahalısı, yoğun saat dışında koşulmalı. Beşi yerelde `system.query_log` / `system.errors` üzerinde hatasız koştu (exit 0); prod'da koşmadı.
```sql
-- Q0 · query_log açık mı, ne kadar geriye gidiyor, shard bacağı etiket taşıyor mu, örnekleniyor mu
SELECT hostName() AS node, count() AS rows_7d, min(event_time) AS oldest, countIf(log_comment LIKE 'route:%' AND is_initial_query = 1) AS route_initial,
  countIf(log_comment LIKE 'route:%' AND is_initial_query = 0) AS route_shard, groupUniqArray(5)(Settings['log_queries_probability']) AS log_prob
FROM clusterAllReplicas('<küme>', system.query_log)
WHERE event_date >= today() - 7 AND event_time >= now() - INTERVAL 7 DAY AND type IN ('QueryFinish', 'ExceptionBeforeStart', 'ExceptionWhileProcessing')
GROUP BY node ORDER BY node LIMIT 100 SETTINGS max_execution_time = 60;
-- Q1 · uç başına kullanıcı tarafı (is_initial_query = 1): 159/241/307 kaç kez, süre, okunan bayt, bellek
SELECT replaceOne(log_comment, 'route:', '') AS route, count() AS q, countIf(exception_code = 159) AS e159, countIf(exception_code = 241) AS e241, countIf(exception_code = 307) AS e307,
  countIf(exception_code IN (394, 735, 210)) AS cancel_net, countIf(exception_code NOT IN (0, 159, 241, 307, 394, 735, 210)) AS other,
  round(quantile(0.95)(query_duration_ms)) AS p95_ms, round(quantileIf(0.95)(query_duration_ms, exception_code = 0)) AS p95_ok_ms, max(query_duration_ms) AS max_ms,
  formatReadableSize(sum(read_bytes)) AS read_total, formatReadableSize(quantile(0.95)(read_bytes)) AS read_p95, formatReadableSize(max(memory_usage)) AS mem_max
FROM clusterAllReplicas('<küme>', system.query_log)
WHERE event_date >= today() - 7 AND event_time >= now() - INTERVAL 7 DAY AND type IN ('QueryFinish', 'ExceptionBeforeStart', 'ExceptionWhileProcessing') AND is_initial_query = 1
  AND match(log_comment, '^route:(GET|POST) /api/(traces(/aggregate)?|spans/(metric|metric-batch|heatmap|bubbleup(/compare)?))$')
GROUP BY route ORDER BY sum(read_bytes) DESC LIMIT 20 SETTINGS max_execution_time = 60;
-- Q2 · uç başına shard maliyeti (is_initial_query = 0); bacak uca initial_query_id ile bağlanır, bacak etiketsiz olsa da çalışır
SELECT replaceOne(i.route, 'route:', '') AS route, count() AS q, sum(s.legs) AS legs, sum(s.e159) AS e159, sum(s.e241) AS e241, sum(s.e307) AS e307,
  round(quantile(0.95)(s.slow_ms)) AS p95_slowest_leg_ms, formatReadableSize(sum(s.bytes)) AS shard_read, formatReadableSize(max(s.mem)) AS leg_mem_max
FROM (SELECT initial_query_id, count() AS legs, countIf(exception_code = 159) AS e159, countIf(exception_code = 241) AS e241, countIf(exception_code = 307) AS e307, max(query_duration_ms) AS slow_ms, sum(read_bytes) AS bytes, max(memory_usage) AS mem
      FROM clusterAllReplicas('<küme>', system.query_log) WHERE event_date >= today() - 7 AND event_time >= now() - INTERVAL 7 DAY AND is_initial_query = 0
        AND type IN ('QueryFinish', 'ExceptionBeforeStart', 'ExceptionWhileProcessing') AND match(log_comment, '^(route:(GET|POST) /api/(traces(/aggregate)?|spans/(metric|metric-batch|heatmap|bubbleup(/compare)?)))?$')
      GROUP BY initial_query_id) AS s
INNER JOIN (SELECT query_id, any(log_comment) AS route FROM clusterAllReplicas('<küme>', system.query_log)
      WHERE event_date >= today() - 7 AND event_time >= now() - INTERVAL 7 DAY AND is_initial_query = 1 AND match(log_comment, '^route:(GET|POST) /api/(traces(/aggregate)?|spans/(metric|metric-batch|heatmap|bubbleup(/compare)?))$')
      GROUP BY query_id) AS i ON s.initial_query_id = i.query_id
GROUP BY route ORDER BY sum(s.bytes) DESC LIMIT 20 SETTINGS max_execution_time = 180;
-- Q3 · en pahalı 20 sorgu şekli, kullanıcı tarafı (1) ve shard bacağı (0) ayrı; head filtre değerini düz metin taşır, belgeye anonimleştirmeden girmez
SELECT is_initial_query AS initial, normalized_query_hash AS shape, groupUniqArray(3)(replaceOne(log_comment, 'route:', '')) AS routes, count() AS runs, countIf(exception_code = 159) AS e159,
  countIf(exception_code = 241) AS e241, countIf(exception_code = 307) AS e307, round(quantile(0.95)(query_duration_ms)) AS p95_ms, sum(read_bytes) AS rb, formatReadableSize(rb) AS read_total,
  arrayStringConcat(any(tables), ',') AS tbls, substring(replaceRegexpAll(any(query), '\\s+', ' '), 1, 200) AS head
FROM clusterAllReplicas('<küme>', system.query_log)
WHERE event_date >= today() - 7 AND event_time >= now() - INTERVAL 7 DAY AND type IN ('QueryFinish', 'ExceptionBeforeStart', 'ExceptionWhileProcessing')
  AND match(log_comment, '^route:(GET|POST) /api/(traces(/aggregate)?|spans/(metric|metric-batch|heatmap|bubbleup(/compare)?))$')
GROUP BY initial, shape ORDER BY initial DESC, rb DESC LIMIT 20 BY initial SETTINGS max_execution_time = 120;
-- Q4 · YEDEK (Q0 boş ya da tablo yok): node başına hata sayacı; sunucu açılışından beri, uç ayrımı yok
SELECT hostName() AS node, code, name, remote, value, last_error_time, substring(last_error_message, 1, 160) AS msg
FROM clusterAllReplicas('<küme>', system.errors) WHERE code IN (159, 241, 307, 394, 735) ORDER BY node, code, remote LIMIT 100 SETTINGS max_execution_time = 30;
```
- Uygulama logu (Q4 ile, uç ayrımı için): `grep -E '\[api\] error \[(GET|POST) /api/(traces|traces/aggregate|spans/(metric|metric-batch|heatmap|bubbleup))\]: .*code: (159|241|307)'` (api.go:9445; req_tag.go:56, 96). Batch satırında `q=` boş gelir.
- Yorum: sayılar CH sorgusudur, HTTP isteği değil (tek liste isteği birkaç sorgu atar, traces_list.go:91-155; önbellekten dönen hiç gitmez). Olumsuz önbellek yüzünden kullanıcının gördüğü 500 sayısı 159 sayısından büyük olabilir. Q1 ve Q2 baytları toplanmaz, karşılaştırılır. 158 TOO_MANY_ROWS `other` sütununa düşer.
- Yerel deneme (bu belge için Q1, son 7 gün): traces 220 sorgu, p95 403 ms; metric-batch 181, p95 363 ms; aggregate 7 sorgu, p95 9,3 sn, en çok 12,9 sn, en yüksek bellek 681 MiB (ölçüm çağrıları, pencereleri ayrıştırılmadı); 159/241/307 = 0.
## 4. Sonraki faz için ölçümün söyledikleri (ölçülen boşluklar, öneri değil)
**FAZ 1, doğru ilk-N**
- metric ve batch: LIMIT ilk-N seçiminden ÖNCE ve `gk` alfabesine göre kesiyor; batch'te işaret yok (§2). Aynı kalıp MV yollarında, tracemetric ve metricquery'de duruyor, ölçülmedi.
- aggregate: iç `LIMIT 200000` adet, hız, hata oranı ve yüzdelikleri farklı pencerelere bölüyor; dış 200 grupta "Diğer" ve hasMore yok.
- heatmap: tamsayı adım kuyruğu düşürüyor, baş kova eziliyor; Go testiyle kanıt yok, Python kopyasıyla ölçüldü. bubbleup: kesilen anahtar/değer sayısı yanıtta yok.
**FAZ 2, ortak plan**
- Hata sınıflandırıcı (mv_fallback.go:33-76) yalnız trace yollarında. Öteki uçlarda MV/rollup hatası türüne bakılmadan ham yola düşülüyor (spanmetric.go:436-439, 640-642, 779-781; rollup_fastpath.go:312-316; repo.go:4507-4511). 307 listede yok; 202 listede ve pencere yarılanıp yeniden deneniyor (repo.go:3363-3365). `partial.reason` 241 ve 202'de de "timeout" (traces_long_wait.go:85).
- Yanıt zarfında ortak `source` / `partial` / `reason` yok; hangi planın koştuğu dışarıdan görünmüyor, yalnız log_comment etiketi var (cache.go:200-201).
- Hata yüzeyi üç biçimde: çıplak 500 metni (traces, aggregate, metric), boş veri gibi (batch şeridi, heatmap), nedensiz (bubbleup, MLTraceHeatmap). `apiErrorText` (api.ts:430-441) var, bu yollar çağırmıyor.
- Süre zinciri tutarsız: önyüz 60 sn < metric ardışık yolu 65 sn ve bubbleup ≤100 sn; traces hafif 1. aşama 60/120 sn > sürücü ReadTimeout 30 sn; SWR 20 sn < SQL 25 sn.
- Zaman ve satır sınırı: aggregate ve metric'te from/to boşsa zaman koşulu yok, batch'te `from=0` 1970; hiçbir uçta üst pencere kelepçesi yok; traces ve aggregate `limit` tavansız (api.go:3806, 4002).
- İptal: aggregate ve bubbleup AbortSignal taşımıyor (api.ts:860-861, 3492-3497); öteki uçlarda iptalin CH sorgusunu durdurduğu ölçülmedi. Log: batch'te `q=` yok (req_tag.go:102-105), 307 sorgu dizesiyle loglanmıyor (req_tag.go:81-90).
- Süre hedefi bu belgede önerilmiyor; §3'ün prod sonucu gelince önerilecek.
## 5. Doğrulanmadı / varsayımlar
- Prod'da hiçbir şey koşulmadı. Prod tahminleri yerelden ölçekleme: span hızı ~1080× (yerel ~25/sn, prod ~27k/sn), 30 günlük hacim ~7000×. Aggregate'te prod 241'i ve heatmap 24 sa ≈110 GiB okuma bu tahmine dayanıyor [V].
- Prod'da `system.query_log` açık mı bilinmiyor: req_tag.go:24-26 "yok" diyor, perf-triage "muhtemelen kapalı" diyor; Q0 yanıtlar. 307'nin prod kullanıcı profilinden ya da kotadan gelip gelmediği bilinmiyor [V].
- Koddan çıkarıldı, test edilmedi: iptalin CH'yi durdurması; ortak hesapta ilk istemcinin iptalinin bekleyenleri 499'a düşürmesi (cache.go:476-492); heatmap/bubbleup anahtar paylaşımı (cache_live_key.go:49-51); bubbleup'ta bayat yanıtın yenisini ezmesi; ReadTimeout yüzünden 3 yarılama denemesinin 60 sn'yi aşması.
- Kod kanıtı, canlı doğrulanmadı: MV extras 2. aşaması 159/241 verince liste satırlarının atılması (repo.go:2520-2522); süzgeç grubu varken DSL yükleminin düşmesi (spanmetric.go:174-178).
- `RowsCappedNote` tarayıcıda görülmedi. Service Overview spans kipi ve öteki batch çağıranlarının hata davranışı incelenmedi.
- Yerel yığının sürümü doğrulanmadı (ana repo v0.10.2621, worktree tabanı v0.10.2639). Yerelde dar rollup tabloları yok: MV dışı her yol yerelde ham.
- Okunmayan: attr_index.go ve trace_attr_slice.go (bu uçların yolunda görülmedi); rollupselect.go ve rollup_read.go'dan yalnız tablo listesi ve varlık sondası kullanılıyor.
- Yerelde yazılan tek şeyler: iki kez `SYSTEM FLUSH LOGS` (system tablolarına) ve geçici `qr_scratch` veritabanı (açıldı, `DROP … SYNC` ile silindi; karşı-doğrulamada §2 komutu için bir kez daha açılıp silindi). `coremetry` veritabanına yazılmadı.

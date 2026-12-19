# Servis sağlığı, log ve CoSRE yüzeyleri — Faz 0 audit (2026-12-19)

Amaç: aynı servis ve aynı pencere için sağlık, hata oranı, log ve CoSRE cevaplarının yüzeyler arasında tutarlı olup
olmadığını ölçmek; düzeltme dilimlerini ve operatör kararlarını çıkarmak. Kod değişmedi.
Kapsam genişlemesi (operatör, aynı gün): ürün içindeki tüm "Ask CoSRE" / "✨ Explain" / "AI analiz" girişleri (§7).

Yöntem notu: skill `architect` + `repo-explorer` ister; çağıran alt ajan yasakladığı için tek genel ajan çalıştı.
Ölçüm yerel demo yığınında (localhost:8088), 2026-12-19 ~15:10 (Europe/Istanbul), pencere son 1 saat. Sayılar demo
verisidir; prod davranışı "[V]" ile ayrılır. CoSRE'ye yeni soru sorulmadı; kanıt bugünkü üç turun kayıtlı cevapları
(`qa/r1..r3/<id>.json`, soru listesi `qa/questions.txt`).

## Özet

Ölçülen en büyük sorun, "hata oranı" sözcüğünün üç farklı ölçüyü taşıması ve bunların aynı ekranda yan yana
durması. api-gateway servis sayfasında üst karo "Failure rate 0.00%" (VictoriaMetrics, yalnız 5xx), iki karış
aşağıdaki Operations tablosu "%5.22" (span, 4xx dahil), açık P1 Problem ise "%1.33 / eşik %0.5" (1 dakikalık VM
oranı). Problem başlığı da "normalde neredeyse hiç yok, şimdi %0" yazıyor. CoSRE aynı cevapta iki oranı birden
veriyor (%0.38 ve %4.94). Aynı soru iki turda iki ayrı sonuç verdi: önce "%0.18, bozulma yok", sonra "%4.96, arttı".
İkinci sorun, beş ayrı sağlık hüküm tanımının olması: nokta, sağlık kontrolü, CoSRE HÜKÜM, arama ✨ servis
sağlığı ve SLO çipi. Bunların eşikleri, sözcükleri ve dilleri farklı. Bugünkü CoSRE düzeltmeleri yalnız serbest
sohbet yoluna değdi. 20'den fazla AI girişinden log ✨, Problem ✨, arama ✨ ve doğrudan LLM rotaları (log açıklama,
desen, servis log özeti) bu düzeltmelerin dışında kaldı. Dört özne türünün de üreticisi yok.
Önerilen karar: önce sayıları düzelt (D1 etiketleri, Problem değeri, CoSRE birim hatası). Sonra sağlık hükmünü tek
yardımcıya bağla (D2). Ölü girişleri kaldırma ve log AI girişlerini birleştirme kararlarını ayrı sor.

## 1. Bugünkü durum — yüzeyler arası tutarlılık tablosu (aynı servis, son 1 saat)

Kaynaklar: Services `GET /api/services?since=1h&name=<svc>` (span, varsayılan kaynak `lib/servicesSource.ts:1-3`);
sağlık kontrolü `GET /api/services/<svc>/healthcheck?window=1h`; servis karosu `GET /api/services/<svc>/metric-red`
(301 nokta ortalaması); Problem `GET /api/problems?status=open`; CoSRE r3 turları.

| Servis | Services (span hata %, nokta) | Servis karosu (VM 5xx) | Sağlık kontrolü | CoSRE (r3) | Açık Problem |
|---|---|---|---|---|---|
| api-gateway | %5.10 · kırmızı (P1) | ekranda %0.00, seri ort. %0.30 | Sorun: %5.1 + P1 + OOM | h1: Sorunlu; aynı cevapta %0.38 (VM) ve %4.94 (span) | P1 error_rate, değer %1.33 / eşik %0.5 |
| mobile-bff | %8.14 · nötr | ölçülmedi | Sorun: %8.2 | f1_1: Sorunlu %7.88 | yok |
| card-service | %5.39 · nötr | ölçülmedi | Sorun: %5.4 | x1: "exception 0"; r1'de "Sağlıklı" | yok |
| archive-service | %0.90, p99 11.3 sn · nötr | ölçülmedi | **İyi** (p95 6.3 sn) | e4: Sorunlu (r1/r2), Dikkat (r3), "normal değil" | yok |
| sms-service | %10.57 · nötr | hata **bilinmiyor** (durum etiketi yok) | Sorun: %10.6 | h5: "yüksek, kronik" | yok; 1 saatte ERROR log 0 |

Okuma: nokta yalnız açık Problem'den kurulur, bu kabul edilmiş bir karar (DECISIONS "2026-11-28 — v0.10.2488 …
tek sağlık noktası", A2; `internal/api/health_dot.go:22`). Yani 4/5 serviste "nötr nokta + Sorun" ayrışması
tasarım gereği. Sorun şu: kullanıcı bunun nedenini hiçbir yüzeyde göremiyor.

## 2. Bulgular (kullanıcı etkisine göre)

| # | Bulgu | Kanıt |
|---|---|---|
| B1 | **"Hata oranı" üç ölçü, tek etiket.** Servis karosu VM 5xx (4xx sayılmaz). Services, Operations, sağlık kontrolü ve HÜKÜM span hatasını kullanır (4xx dahil). Problem 1 dk VM oranını kullanır. api-gateway hatalarının %46'sı 422, %21'i 402 (r3/h1). Bu yüzden 5xx %0.3 iken span %5 görünür. | `metric-red` note: "Failure rate = … 5xx (4xx hata sayılmaz)"; Overview varsayılanı metrik `pages/service/Overview.tsx:264-272`; ekran `e2e/shots/svc-gw-redhat.png` (karo 0.00%, tablo 5.22%) |
| B2 | **Aynı soruya iki tur, iki zıt sonuç.** c1 "son saati önceki saatle karşılaştır": r2 "%0.18, bozulma yok" (VM başta). r3 "%4,51 → %4,96, arttı" (span, `service_summary_5m`). Bugünkü tur-3 kararı yolu değiştirdi ama ölçüyü adlandırmadı. | r2/c1, r3/c1; DECISIONS "2026-12-19 — CoSRE canlı soru turu 3" |
| B3 | **Açık P1 Problem "şimdi %0" diyor.** description: "hata oranı normalde neredeyse hiç yok, şimdi %0. Dakikada 0 başarısız". Kayıtlı değer 0.0133, eşik 0.005. Grafik lejantı "eşik (%1)" diyor; kayıtlı eşik %0.5. Başlık, servis sayfası bandı ve Problem ✨ (`explain_problem.go:53-54`) aynı metni taşır. | `GET /api/problems/anomaly-auto%3Asvc%3Aapi-gateway`; `e2e/shots/problem-gw-redhat.png`; cümle kalıbı `internal/chstore/problem_standard_ml.go:78` |
| B4 | **Problem AI özeti başka metriği anlatıyor ve istem sözcüğü sızdırıyor.** Problem metriği error_rate, ama aiSummary "p50 latency 242.6 ms (threshold 135 ms)" diyor. Ayrıca "Girdide KÖK-NEDEN HİPOTEZİ bloğu bulunmuyor" cümlesi kullanıcıya görünüyor. | aynı API, `aiSummary` alanı |
| B5 | **CoSRE problem satırında birim hatası.** Kesir değere "%" ekleniyor: "değer 0.01% / eşik 0.01%" (gerçek %1.33 / %0.5). Aynı satırda İngilizce "warning / info", "critical + 2.7x threshold" geçiyor. | `internal/api/copilot_guided.go:4575`, `:4595`; r3/p2 adım önizlemesi ve cevap |
| B6 | **Beş sağlık hükmü tanımı.** (1) Nokta: yalnız Problem (`health_dot.go:22`). (2) Sağlık kontrolü: hata %2/%5 mutlak, p95 önceki pencerenin 1.5×/2× katı (`mcptools/service_healthcheck.go:93-98`). (3) CoSRE HÜKÜM: +1/+5 puan ya da ≥%5, p99 kapıları, bugünden beri "düşüyor" kuralı (`healthverdict/verdict.go:21-58`). (4) Arama ✨ servis sağlığı: kendi istemi (`explain_service_health.go:30-48`). (5) SLO çipi: sabit "Healthy/Breached" (`pages/Service.tsx:822`). Sözcükler İyi/Dikkat/Sorun/Ölçülemedi, Sağlıklı/Dikkat/Sorunlu ve Healthy/Breached. | kod satırları |
| B7 | **Sağlık kontrolü her serviste "2 kontrol ölçülemedi" diyor (5/5).** Datasource satırı yalnız JBoss/WildFly ailesini arıyor, Go, Node ve .NET serviste de sayılıyor (`service_healthcheck_ds.go:175`). Replika satırı pod adından iş yükü adı türetemiyor (`service_healthcheck_cluster.go:35`; demo pod adı biçimi kaynaklı olabilir [V]). | 5 servisin `healthcheck` yanıtı, `rows[].state=unknown` |
| B8 | **Gecikmenin mutlak kolu yok.** archive-service p95 6.3 sn, p99 11.3 sn: sağlık kontrolü "İyi" (yalnız önceki pencereye oran), CoSRE "normal değil". | healthcheck + r1..r3/e4 |
| B9 | **CoSRE hüküm sözcüğü ile kanıt çelişiyor.** h6 r2/r3: "Dikkat", ama kanıtta "Kritik: 1" P1 var. h1 r3: P1'i "pod crash loop" diye anlatıyor; Problem metriği error_rate. r1'de x1 ve l1 "Sağlıklı" dedi: x1 yalnız exception sayısına, l1 tek bir ERROR'a dayanıyordu. Tur-1 kararı bu ikisini düzeltti, r2/r3'te tekrarlamadı. | r1..r3/h6, h1, x1, l1 |
| B10 | **Trace hatası ile log ayrışması gösterilmiyor.** sms-service: 56 hatalı span, ama 1 saatte ERROR log 0 (`/api/logs?severity=17` → total 0). Logs sayfası ve servis Logs sekmesi bunu söylemiyor. CoSRE h5 hatayı trace'ten anlatıyor. | `/api/logs/timeseries` (ERROR serisi yok); `e2e/shots/logs-sms-dark.png` |
| B11 | **TR/EN karışımı.** Servis başlığı EN arayüzde "Open Problem", hemen yanındaki bant ise Türkçe (sunucu cümlesi yalnız TR). SLO çipi her dilde "Healthy/Breached". Logs araç çubuğu karışık: "Saved / Live tail / Doğal dille / Share / Filter the 17 loaded rows… / Trace'e göre grupla / Columns / Görünüm / newest first". Problem sayfası EN, Repeat satırı "notification priority P3", üstte P1. | ekranlar; `Service.tsx:822`; `i18n.en.ts:6183` |
| B12 | **Hız.** r1'de h6 42.5 sn, c1 23.4 sn. r3'te en uzun 11.9 sn (h1). Sağlık kontrolü 23–51 ms (60 sn önbellek), Logs uçları < 0.1 sn. Bugün yavaşlık bulgusu yok; r1 değerleri sağlayıcı sırası düzeltmesinden önceydi. | `meta.elapsed_s`; healthcheck `durationMs` |
| B13 | **Services listesinde renk.** Hata sütununda %0.33 gibi sapmayan değerler de kırmızı yazılıyor, sparkline'lar hep kırmızı. Kural: renk yalnız sapan değere. | `e2e/shots/services-redhat.png` |

Sayım tanımları: "ölçülemedi" = `rows[].state=="unknown"` sayısı, servis başına; ERROR log = `/api/logs?severity=17`
`total`; VM 5xx = `metric-red` `series.error_rate[0].points` ortalaması. Ekranlar `e2e/shots/` altında (gitignore'lu):
svc-gw, services, logs-sms, problem-gw; her biri redhat + dark. Playwright 1.65 ile kendi oturumunda alındı;
`dev-shot.sh` bu ağaçta 1.66 tarayıcısını bulamadı, hiçbir şey yeniden başlatılmadı.

## 3. Seçenekler ve önerilen karar

**K1 — "Hata oranı" adlandırması (B1, B2).**
a) *Öneri:* iki ad. "5xx oranı (metrik)" ve "Hata oranı (span, 4xx dahil)". Her karo, sütun ve CoSRE satırı kaynağını
yazar. HÜKÜM hangisine dayandığını söyler. Maliyet: etiket + istem metni, sayı değişmez. Risk düşük.
b) Her yerde VM 5xx, span yalnız yedek. Services listesinin 2026-12-18 "span varsayılan" kararını ters çevirir.
c) Her yerde span. Örneklemeli prod'da hacim yanlış (DECISIONS "2026-10-19 — v0.10.1391").

**K2 — Sağlık hükmü tek yardımcıda (B6, B7, B8).**
a) *Öneri:* sağlık kontrolünün "Hata oranı ve gecikme" satırı `healthverdict` kollarını kullanır (errorArm + gecikme
kapıları). Nokta değişmez (A2). SLO çipi i18n'e geçer. JBoss olmayan serviste datasource satırı "uygulanmaz" olur ve
"ölçülemedi" sayısına girmez. Risk: sağlık kontrolü bazı servislerde "Sorun"dan "Dikkat"e iner. Bugünkü "düşen hata
oranı" kararıyla aynı sonuç.
b) İki tanım kalır, yalnız sözcükler birleşir. Ucuz, ama çelişki sürer.

**K3 — Mutlak gecikme (B8).** a) *Öneri:* yalnız SLO tanımlıysa mutlak kol; SLO yoksa satır "SLO yok, yalnız
önceki pencereye göre" der. b) Sabit taban (ör. p95 ≥ 3 sn → Dikkat). Gürültü riski var.
c) Değişiklik yok.

**K4 — Problem'i olmayan kronik yüksek hata (§1, 4/5 servis).** a) *Öneri:* A2 kalır (nokta = Problem). Sağlık
kontrolü ve CoSRE "kronik: N saattir ≥%5, Problem açılmadı (taban bu)" der. Nokta ipucu "Açık Problem yok · hata
%8.1" olur. b) Kronik oran için ayrı Problem. Bildirim davranışı değişir; operatörün kararı.

**K5 — Açık Problem'de gösterilen değer (B3).** a) *Öneri:* başlıkta açılış/tepe değeri ("%1.33'e çıktı"), "şimdi"
ayrı satırda. Lejanttaki eşik kayıtlı eşikten okunur. b) Bugünkü gibi son dakika. Başlık ve bildirim metni
etkilenir, bu yüzden soru olarak soruluyor (D5).

**K6 — AI girişleri (§7).** a) *Öneri:* önce düzeltmeler (birim, Problem metni, bağlam eksikleri), sonra log AI
girişlerinin birleşmesi için mockup. Ölü özne türleri ve uçlar ayrı bir "kaldır?" sorusuyla sorulur.
b) Hepsini tek "Ask CoSRE" sohbet turuna taşımak. Büyük iş, işlev kaybı riski var.

## 4. Kapsam dışı

- Prod verisiyle ölçüm (yalnız demo), ES log arka ucu (`/api/logs/scope` yerelde `available:false`).
- Kayıtlı turların dışında model kalitesi: saatlik sınır deneyde, yeni soru sorulmadı.
- Problem motorunun neden kronik %10 hatayı Problem yapmadığı (etki kuralı tabanı; DECISIONS "2026-11-19 — v0.10.2373").
- Deploy raporu `scoreHealth` (A2 kararında ayrı bırakılmış).
- Admin ekranları dil karışımı (memory: çeviri kuyruğu dışında).

## 5. Dilim planı

| # | Kapsam | Giriş | Çıkış ölçütü | Koruma | Risk |
|---|---|---|---|---|---|
| S1 | CoSRE problem satırı: oran metriğinde ×100 ve `%`, "uyarı/bilgi", öncelik nedeni Türkçe (`copilot_guided.go:4575,4595`; `explain_problem.go:53`) | — | r3/p2 girdisinde "%1.33 / %0.50" | tablo testi: error_rate 0.0133 → "%1,33" | düşük |
| S2 | Problem başlığı/açıklaması + lejant eşiği (B3) | D5 | açık P1'de "şimdi %0" yok; lejant = kayıtlı eşik | ML kart cümlesi testi (açık + son dakika 0) | orta (bildirim metni) |
| S3 | Problem aiSummary: metrik değişince yeniden üret, istem blok adlarını süz (B4) | — | aiSummary metriği = Problem metriği; "KÖK-NEDEN HİPOTEZİ bloğu" kullanıcıya gitmez | sızıntı regex testi | düşük |
| S4 | "Hata oranı" etiketleri: karo, Services sütunu, Operations, sağlık kontrolü satırı, CoSRE metrik satırı (B1, B2) | D1 | her yüzey kaynağı yazar; c1 kalıbı hangi oranı kıyasladığını söyler | i18n anahtar testi + guided golden | düşük |
| S5 | Sağlık kontrolü: datasource "uygulanmaz", replika yedek eşleme (B7) | — | Go servisinde "ölçülemedi" 0 | `hcDatasources` tablo testi | düşük |
| S6 | Sağlık kontrolü RED satırı `healthverdict`'e bağlanır (B6) | D2, S5 | 5 serviste sağlık kontrolü = CoSRE HÜKÜM seviyesi | iki yüzey için aynı girdiyle eşlik testi | orta |
| S7 | Mutlak gecikme / SLO notu (B8) | D3, S6 | archive-service satırı SLO durumunu söyler | tablo testi | düşük |
| S8 | Kronik hata ifadesi + nokta ipucu (K4 a) | D4 | sms-service: "kronik, Problem yok" görünür | HealthDot ipucu testi | düşük |
| S9 | TR/EN: SLO çipi, servis başlığı, Logs araç çubuğu, Problem Repeat satırı (B11) | D6 | i18nLeak tavanı düşer | i18nLeak ratchet | düşük |
| S10 | Logs: "trace'te N hata, logda 0 ERROR" notu (B10) | D7 | sms-service Logs'ta not görünür | bileşen testi | düşük |
| S11 | Services hata sütunu rengi yalnız sapmada (B13) | — | %0.33 nötr | errorTone testi | düşük |
| S12–S16 | AI girişleri (§7.3) | — | §7.3'e bakın | — | — |

Sıra: S1, S3, S5, S11 bağımsız, hemen gönderilebilir. S4 → S6 → S7. S2, S8, S9, S10 kendi kararlarını bekler.

## 6. Operatör kararları

1. **D1 Hata oranı adı:** a) iki ad, kaynak yazılır (öneri) · b) her yerde VM 5xx · c) her yerde span.
   Cevapsızsa S4 ve S6 bekler.
2. **D2 Sağlık kontrolü CoSRE HÜKÜM eşiklerine bağlansın mı?** a) evet (öneri; bazı "Sorun"lar "Dikkat"e iner)
   · b) hayır, yalnız sözcükler. Cevapsızsa S6 bekler.
3. **D3 Mutlak gecikme:** a) yalnız SLO varsa (öneri) · b) sabit taban · c) yok. Cevapsızsa S7 bekler.
4. **D4 Problem'siz kronik hata:** a) nokta A2'de kalır, metinde "kronik" denir (öneri) · b) ayrı Problem/bildirim.
   Cevapsızsa S8 bekler.
5. **D5 Açık Problem başlığındaki değer (bildirim metnine de gider):** a) açılış/tepe + ayrı "şimdi" (öneri)
   · b) bugünkü son dakika. Cevapsızsa S2 bekler.
6. **D6 Sunucu cümlelerinin EN karşılığı:** a) yalnız arayüz kabuğu çevrilir, sunucu cümlesi TR kalır (öneri,
   ucuz) · b) sunucu cümleleri iki dilde. Cevapsızsa S9 yalnız FE kısmıyla gider.
7. **D7 Logs'ta trace/log ayrışma notu:** a) evet (öneri) · b) hayır. Cevapsızsa S10 bekler.
8. **D8 Ölü AI girişleri (§7.2 Ö1–Ö3) kaldırılsın mı?** a) evet, tek commit (öneri) · b) kalsın.
   Mevcut işlev kaldırma kararı. Cevapsızsa S15 bekler.
9. **D9 Log AI girişleri birleşsin mi (4 düğme, 4 motor)?** a) mockup ile tek "Logları açıkla" + kapsam seçimi
   (öneri) · b) ayrı kalsın, yalnız etiketler netleşsin. Cevapsızsa S16 bekler.

## 7. AI girişleri envanteri ("Ask CoSRE" / "✨ Explain" / AI analiz)

Sayım: `grep -rn "AIExplainButton\|RowExplainCell\|emitAiPrefill\|coremetry:ai-ask" frontend/src`
(test dışı) ve `lib/api.ts` içindeki `/api/copilot/*` ile `/api/insight/*` çağıranları. Sohbet girişleri adrese
`?ai=<tür>:<kimlik>` yazar; `CopilotChat` bunu sohbet turuna çevirir (`components/ai/explainTurn.ts:68-82`;
sunucu `internal/api/ai_subject.go`, `chat_explain_*.go`, `explain_*.go`). Global yan panel her turda sayfa
bağlamını gönderir (`lib/pageContext.ts:83`: env, cluster, namespace, service, workload, pod, operation, traceId,
spanId, problemId, exceptionId, search, range).

### 7.1 Envanter

| # | Sayfa / yer | Etiket | Giden bağlam | Sunucu yolu | Bugünkü turlar kapsadı mı | Değerlendirme |
|---|---|---|---|---|---|---|
| A1 | Trace sayfası, kiosk, Trace-logs görünümü, sohbetteki trace satırı, ilk açılış baloncuğu (`Trace.tsx:724`, `TraceKiosk.tsx:155`, `TraceLogsView.tsx:96`, `ChatTraceList.tsx:48`, `TraceExplainNudge.tsx:36`) | Ask CoSRE / ✨ | trace id (pencereye gerek yok) | `trace_explain_*` | yalnız t1 (serbest soru) | 5 yer, tek tür, tutarlı |
| A2 | Problem sayfası "Ask CoSRE" (`ProblemDetail.tsx:1122`) | Ask CoSRE | problem id | `explain_problem.go` (description + değer/birim) | hayır | **B3 ve B5'i miras alır:** "şimdi %0" metni ve kesir birimi modele gider |
| A3 | Problem runbook ✨ (`ProblemDetail.tsx:1414`) | runbook çıkar | problem id | `explain_runbook.go` | hayır | A2 ile aynı girdi |
| A4 | Exception grubu (`ProblemDetail.tsx:734`) | Explain (strong) | fingerprint | exception explain | x1 serbest soru, bu düğme değil | bağımsız |
| A5 | Anomali: sinyal akışı, olay ayrıntısı, çekmece (`streams.tsx:427`, `AnomalyEventDetail.tsx:230`, `AnomalyDetailDrawer.tsx:154`) | ✨ | anomaly id | `explain_anomaly.go` | hayır | 3 yer, tek tür, tutarlı |
| A6 | Endpoint sayfası: iki ayrı sayfa (`features/entityTrio/EndpointPage.tsx:254`, `pages/EndpointDetail.tsx:353`) | Ask CoSRE | servis + route + fiil + pencere | `chat_endpoint_prefetch.go` | e1/e2 serbest soru | iki sayfa aynı özneyi üretiyor; tutarlı |
| A7 | Log satırı ✨: Logs tablosu, detay sayfası, sohbet kanıt satırı (`LogTable.tsx:479`, `Logs.tsx:1918`, `EvidenceChips.tsx:211`) | Ask CoSRE · log | ts, servis, pod, trace, gövde hash | `copilot_explain_log.go` / `copilot_drawer.go:444` | hayır | pencere ve süzgeç gitmez; satır için yeterli [V] |
| A8 | Birleşik arama sonucu ✨ (`SearchDetailDrawer.tsx:81`, `resultSubject.ts:35-44`) | ✨ | servis + pencere (servis sağlığı) ya da endpoint | servis: `explain_service_health.go` (kendi istemi, span metrik RED + problemler) | **hayır** | **5. sağlık hükmü:** HÜKÜM'ü, sağlık kontrolünü ve bugünkü "düşen oran" kuralını kullanmaz |
| A9 | Metrik paneli "Bu grafiği açıkla" (Metrics, Explore, dashboard; `metricPanelAsk.ts:38`) | ✨ | panel konumu, fırça aralığı, ≤3 seri | `explain_metric_panel.go` | hayır | iyi bağlam |
| A10 | Logs "Bu logları açıkla" (`pages/logs/LogsExplain.tsx`) | Bu logları açıkla | sorgu + süzgeç + pencere | `POST /api/copilot/explain-logs` (ayrı istem) | **hayır** | sohbet değil; bugünkü düzeltmelerin dışında |
| A11 | Logs Desenler anlatımı (`Logs.tsx:745-755`) | desenleri açıkla | servis, cluster, env, arama, seviye, pencere | `POST /api/copilot/explain-log-patterns` | **hayır** | ayrı istem |
| A12 | Servis → Logs sekmesi "Log özeti" (`ServiceLogSummary.tsx`, `CompactLogSearch.tsx:248-264`) | Log özeti | servis + env + pencere; **arama/seviye bilerek gitmez** | `POST /api/copilot/explain-service-logs` | **hayır** | ekranda süzgeç varken özet tüm logları anlatır; kullanıcıya söylenmiyor [V] |
| A13 | Sinyaller log-desen içgörü kartı (`streams.tsx:460`, `InsightCard.tsx:150-159`) | içgörü + Sohbette sor | desen id | `GET /api/insight/log-pattern/<id>` | hayır | A10–A12 ile 4. log anlatım motoru |
| A14 | Soruşturma sonucu "Sohbette sor" (`InvestigationResult.tsx:41`) | Sohbette sor | `@problem:` soru metni | sohbet (serbest) | kısmen (h4) | tutarlı |
| A15 | Pod sayfası "Ask CoSRE" (`PodMetaRow.tsx:60`), komut paleti (`CommandPaletteBody.tsx:55,208`), tur (`TourProvider.tsx:145`) | Ask CoSRE | hazır soru (doldurur, göndermez) | sohbet | n2 dolaylı | tutarlı |
| A16 | Global yan panel, Databases / DB ayrıntısı / Messaging / topic sayfaları | (panel) | sayfa bağlamı; **DB adı, ifade hash'i ve topic anahtarı yok** (`lib/pageContext.ts:83`) | sohbet | d2/m1 serbest soru | **az bağlam:** "bunu açıkla" hangi DB/topic olduğunu bilmez; bu sayfalar için hazır soru da yok (`lib/cosre/pageStarters.ts:25-52`) |
| A17 | Servis sayfası "Healthcheck" (`Service.tsx:592`) ve sohbet niyeti "sağlık kontrolü" (`copilot_service_healthcheck.go`) | Healthcheck | servis + env + pencere | `mcptools.ReadServiceHealthcheck` (LLM yok) | hayır | "X nasıl" sorusu farklı motora gider (`copilot_service_healthcheck.go:14-18`); B6 |
| A18 | Diğer LLM düğmeleri: Shift (`Shift.tsx`), gürültülü alarm kuralları (`NoisyRulesPanel.tsx`), SLO (`Slos.tsx`), deploy etkisi (`DeployHistoryPanel.tsx`), runbook güncelleme (`Runbook.tsx`), katalog etiket önerisi (`AdminCatalog.tsx`), Logs ve Explore doğal dil sorgusu | çeşitli | kendi parametreleri | `/api/copilot/explain-shift`, `explain-alert-noise`, `explain-slo/<id>`, `deploy-impact`, `runbook-update/<id>`, `suggest-service-tags`, `logs-nl-query`, `nl-to-query` | hayır | ölçülmedi (kayıtlı tur yok) |

### 7.2 Ölü ya da yetim girişler (grep ile, üretici/çağıran yok)

| # | Ne | Kanıt |
|---|---|---|
| Ö1 | `?ai=` türleri `charts`, `log-spike`, `span`, `incident`: FE'de üreticisi yok; sunucu hâlâ ayrıştırıyor | `lib/aiSubject.ts:69-76`; `grep -rnE "kind: '(charts\|log-spike\|span\|incident)'"` → yalnız kodek/test; `ai_subject.go:108-131` |
| Ö2 | `POST /api/copilot/explain-service` HTTP ucu: `api.ts`'te çağıran yok (yalnız A8 sohbet turu aynı builder'ı kullanıyor) | `ai_routes.go:128` |
| Ö3 | `POST /api/copilot/explain-slow-query`: "frontend tüketicisi YOK" | `lib/api.ts:1318-1324` |
| Ö4 | `InsightKind` exception / problem / slow-query: kart destekliyor, ama `useInsightRow` yalnız `'log-pattern'` ile çağrılıyor. Yavaş sorgu ve DB ayrıntısında AI girişi bulunamadı [V] | `lib/types.ts:10718`; `streams.tsx:460` |

### 7.3 AI dilimleri

| # | Kapsam | Giriş | Çıkış ölçütü | Koruma | Risk |
|---|---|---|---|---|---|
| S12 | A2/A3 girdisi S1 + S2 sonrası doğru değer ve metinle gider | S1, S2 | explain_problem girdisinde "%1.33" ve "şimdi %0" yok | girdi golden testi | düşük |
| S13 | A8 servis sağlığı ✨, guided HÜKÜM demetine bağlanır (kendi istemi yerine) | D2 | arama ✨ ile "X nasıl" aynı seviye ve aynı oranı verir | iki yolun eşlik testi | orta |
| S14 | A16: sayfa bağlamına `database`, `statement`, `topic` anahtarları + bu sayfalara hazır sorular | — | DB/topic sayfasında "bunu açıkla" doğru hedefe gider | `pageContext.test.ts` + Go aynası | düşük |
| S15 | Ö1–Ö3 kaldırma (kodek kolları, iki uç) | D8 | grep 0; API yüzeyi küçülür | route listesi testi | düşük (işlev kaldırma, onaylı) |
| S16 | Log AI girişleri (A10–A13): önce mockup, sonra tek kanıt katmanı; A12 süzgeç bilgisini görünür yazar | D9 | tek "Logları açıkla" ya da net ayrılmış etiketler | `/mockup` onayı | orta |
| S17 | Kayıtlı tur seti genişler: A2, A7, A8, A10, A12 için birer açıklama turu, sonraki canlı turda | saatlik sınır boşalınca | her türün en az 1 kayıtlı cevabı | eval seti | düşük |

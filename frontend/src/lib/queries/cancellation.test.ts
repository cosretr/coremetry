// v0.9.617 — pahalı okumalar GERÇEKTEN iptal edilebilir olmalı.
//
// v0.9.603 ham fetch yolunu (Traces) düzeltti ama kapsamını olduğundan
// geniş sandım: sayfaların çoğu React Query kullanıyor ve orada
// queryFn'in aldığı AbortSignal HİÇBİR YERE iletilmiyordu. FAZ 1
// denetimi ölçtü: 174 queryFn, sıfırı signal iletiyor.
//
// REACT QUERY SEMANTİĞİ (query-core kaynağından doğrulandı, v5):
// signal YALNIZ son observer kalktığında abort edilir
// (Query.removeObserver → retryer.cancel({revert:true})) — yani kimse
// o sonuca bakmıyorken. Ayrıca signal'e DOKUNMAK #abortSignalConsumed
// bayrağını açar ve davranışı cancelRetry()'den GERÇEK iptale
// yükseltir. Bu yüzden signal'i tüketmek ekrana hata DÜŞÜRMEZ:
// rejection'ı RQ kendi CancelledError'ı ile zaten karşılamıştır.
//
// Kapsam BİLİNÇLİ olarak dar: pahalı okumalar. Ucuz sorguların
// (isim listeleri, config, sayaçlar) iptali ölçülebilir bir kazanç
// değil ve 174 çağrı noktasını dolaşmanın regresyon riski kazancından
// büyük.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';

const HEAVY: { file: string; hooks: string[] }[] = [
  // v0.10.1023 — serviceOperationRoutes: spanmetrics_1m okuması; sekme / pencere değişince kesilmeli.
  { file: 'services.ts', hooks: ['api.services(', 'api.serviceMap(', 'api.serviceOperationRoutes(', 'api.serviceServers('] },
  { file: 'logs.ts', hooks: ['api.logs(', 'api.logsPatterns(', 'api.logsPatternsCompare(', 'api.logsMyTeam(', 'api.logsScope(', 'api.logsTracePreview(', 'api.getLogsSearchSettings(', 'api.logsDoc(', 'api.logsContext(', 'api.logsFields(', 'api.logsFieldSearch('] }, // 2026-11-21 bağlam penceresi + alan rail'i (effect-fetch'ten taşındı) // v0.10.1831 — ayar + tam doküman // v0.10.297 — desen örneklemesi ≤2000 satır; v0.10.1477 my-team
  // v0.10.131 — entity pivotları: entity_seen_5m taramaları + Thanos delegasyonu.
  { file: 'entities.ts', hooks: ['api.entityServices(', 'api.servicePods(', 'api.entityMetrics(', 'api.entityContainers(', 'api.entityLatency('] },
  { file: 'rollouts.ts', hooks: ['api.rollouts(', 'api.rolloutStats(', 'api.rolloutRuns(', 'api.rolloutDetail(', 'api.serviceGitOps('] }, // v0.10.201, v0.10.981
  { file: 'prefs.ts', hooks: ['api.getPreference(', 'api.getDisplayPref('] }, // v0.10.248 — kişisel tercih okuma; sekme kapanınca iptal
  { file: 'problems.ts', hooks: ['api.problemInsight(', 'api.problemStandard(', 'api.problemAffected(', 'api.problemEvents(', 'api.problemSourceEvent(', 'api.problemLogTemplates(', 'api.problemInvestigation(', 'api.sreStatus(', 'api.problemBreakdown(', 'api.problemSourceBreakdown('] }, // v0.10.2388 kırılımlar (VM + ham span okuması; sayfa kapanınca iptal); v0.10.260 — inbox toplu blast-radius (MV, ≤200 servis); v0.10.562 insight; v0.10.1106 kaynak olay; v0.10.1113 doğan log şablonları; v0.10.1282 AI SRE kaydı + durum
  // v0.10.581 — stack-frame künyesi. Pahalılığı ClickHouse değil DIŞ
  // sistem: uç, DevOps sunucusuna repo/branş/ağaç çözümü için gidiyor.
  // Operatör çekmeceyi kapattığında ya da başka bir span'e geçtiğinde
  // o istek kesilmezse, kimsenin bakmayacağı bir cevap için dış
  // sisteme yük binmeye devam eder.
  { file: 'devops.ts', hooks: ['api.stackFrameLinks(', 'api.stackOrigin(', 'api.codeLinkStatus('] },
  { file: 'exceptionSamplePage.ts', hooks: ['api.exceptionGroupSamplePage('] }, // v0.10.2529 — tam oluşum listesi (ham span sayfası); çekmece kapanınca iptal
  { file: 'clusterNamespaceSearch.ts', hooks: ['api.clusterNamespaceSearch('] }, // v0.10.2691 — yazdıkça değişen arama
  { file: 'coverage.ts', hooks: ['api.coverageSummary(', 'api.coverageWorkloads('] }, // kapsama dilim 1 — fleet sınıflaması (Redis blob + CH serves); sekme kapanınca iptal
  { file: 'opamp.ts', hooks: ['api.opampAgents(', 'api.opampAgent(', 'api.opampConfigs(', 'api.opampConfig('] }, // opamp dilim 1d — ajan listesi ≤20k satır süzgeci; sekme / çekmece kapanınca iptal
  { file: 'opampInstall.ts', hooks: ['api.opampInstall(', 'api.opampAgents('] }, // Sunucu ekle — kurulum ayarı + bekleme yoklaması; pencere kapanınca iptal
  { file: 'cases.ts', hooks: ['api.pendingCases('] }, // v0.10.1475 — onay bekleyen vakalar (sayfa ≤100 satır) panel kapanınca iptal
  { file: 'sreEval.ts', hooks: ['api.sreEvalRuns(', 'api.sreEvalRun(', 'api.sreEvalReview(', 'api.sreEvalCompare('] }, // v0.10.1301 — değerlendirme koşuları (≤50 satır + uzlaştırma) panel kapanınca iptal
  { file: 'sreReplay.ts', hooks: ['api.sreReplayReports(', 'api.sreReplayReport(', 'api.sreReplayCompare('] }, // CoSRE replay notlama raporları panel kapanınca iptal
  { file: 'copilot.ts', hooks: ['api.copilotStarters('] }, // v0.10.702 — çekmece kapanınca iptal
  { file: 'exceptionP1Preview.ts', hooks: ['api.exceptionP1Preview('] },
  { file: 'healthcheck.ts', hooks: ['api.serviceHealthcheck('] }, // v0.10.2039 — ≤15 s Thanos/CH turu; panel kapanınca iptal
  { file: 'endpoints.ts', hooks: ['api.endpoints(', 'api.endpointDetail(', 'api.endpointSplit(', 'api.endpointDownstream(', 'api.operationCard('] },
  // v0.10.576 — /databases + /messaging'in paylaştığı iki okuma. Trend
  // sütunu db_summary_5m/msg tarafını tarar, çekmece yükü tek istekte
  // callers+operations+topOps+e2e getirir: ikisi de operatör aralığı
  // değiştirdiğinde ya da çekmeceyi kapattığında kesilebilmeli.
  { file: 'dependencies.ts', hooks: ['api.dbTrends(', 'api.msgTrends(', 'api.databaseDetail(', 'api.messagingDetail('] },
  // v0.10.551 / 552; v0.10.575 — messagingDetail: /messaging/topic sayfasının
  // açılış okuması (callers + operations + topOps + e2e, tek yükte).
  // v0.10.1097 — useKafkaClientsTab ikinci messagingClients çağrısı (sekme). callSpan
  // ilk eşleşmeyi tarar; sekme kancasının signal'i kafkaTab.test.ts'te ayrı pinli.
  { file: 'messaging.ts', hooks: ['api.messagingClients(', 'api.serviceKafkaClients(', 'api.messagingDetail('] },
  // v0.9.810 — Explore'un fan-out'u. Bu dosya lib/queries'te DEĞİL
  // (pages/explore altında) ama kusur sınıfı birebir aynı ve ölçeği daha
  // büyük: operatör her aralık/filtre/viz dokunuşunda DÖRT sorguyu birden
  // yeniliyor, üçü de ham spans / metric_points taramasına düşebiliyor ve
  // eskiler ClickHouse'ta sonuna kadar koşuyordu.
  {
    file: '../../pages/explore/useExploreQueries.ts',
    hooks: ['api.resolveMetric(', 'api.spanMetricTopN(', 'api.metricQueryFull('],
  },
  // v0.10.672 — kiosk bundle: span taraması (≤20 s) + ES pivot + Oracle tek
  // istekte; kiosk penceresi kapanınca ya da limit değişince eski istek
  // kesilmeli.
  { file: 'trace.ts', hooks: ['api.traceBundle(', 'api.traceColumnValues(', 'api.listTraceShares('] },
  // 2026-11-21 — SpanDetail paneli: profil/hotspot + 24 sa baseline (span değişince kesilir).
  { file: 'spans.ts', hooks: ['api.profilesForSpan(', 'api.spanHotspots(', 'api.serviceOperations('] }, // v0.10.1511 — header column filter popover
  // v0.10.968 — Trace › Metrics toplu uç: dilim başına 2 Thanos range + 6 instant
  // sorgu; sekme/pencere değişince uçuştaki istek kesilmeli.
  { file: 'tracePodMetrics.ts', hooks: ['api.tracePodMetrics('] },
  // v0.10.940 — evalset paneli: koşu listesi / detayı 10 s yoklanır, kıyas
  // iki koşunun vaka kayıtlarını çözer; sekme ya da çekmece kapanınca eski
  // istek kesilmeli. Başlat / durdur mutasyonları kapsam dışı (iptal edilmez).
  // v0.10.1060 — log deseni sayısı: ES'e giden histogram; detay sayfası kapanınca kesilmeli.
  // v0.10.2051 — birleşik liste: sayfa/süzgeç değişince eski istek kesilmeli.
  { file: 'ml.ts', hooks: ['api.mlLabelQueue('] }, // v0.10.2484 — haftalık etiket kuyruğu; çip kapanınca iptal
  { file: 'anomalies.ts', hooks: ['api.anomalyLogPatternSeries(', 'api.anomaliesUnified(', 'api.anomalyUnifiedRow('] },
  // v0.10.1064 — alarm metriği dizisi: MV ya da ham spans (≤6 sa) okuması; detay kapanınca kesilmeli.
  { file: 'alerts.ts', hooks: ['api.alertRuleSeries('] },
  { file: 'aiEval.ts', hooks: ['api.aiEvalsetCatalog(', 'api.aiEvalsetRuns(', 'api.aiEvalsetRun(', 'api.aiEvalsetCompare(', 'api.aiLoopHealth(', 'api.aiToolExamples('] },
];

// stripComments — kaynağı YORUMSUZ okur.
//
// Bu oturumda ÜÇÜNCÜ kez: kaynak taraması, düzeltmeyi anlatan bir
// yorumun içindeki eski çağrı metnine takıldı ("api.logs()" bir
// açıklama cümlesinde geçiyordu) ve yanlış kırmızı verdi. Yorumları
// atmak sınıfı kapatıyor.
function stripComments(src: string): string {
  return src.replace(/\/\*[\s\S]*?\*\//g, '').replace(/^\s*\/\/.*$/gm, '');
}

// callSpan — çağrının AÇILIŞ parantezinden EŞLEŞEN kapanışına kadar olan
// metin.
//
// v0.9.810'a dek tarama "çağrının kendi SATIRI"na bakıyordu. O kestirme,
// argümanları tek satıra sığan çağrılar için yeterliydi; Explore'un
// fan-out'unda ise `api.spanMetricTopN({ … }, signal)` on satıra yayılıyor
// ve signal KAPANIŞ satırında duruyor — kestirme onu göremez ve düzeltme
// yerindeyken kırmızı verirdi. Dengeli parantez, çağrının gerçek sınırı.
function callSpan(src: string, hook: string): string | null {
  const start = src.indexOf(hook);
  if (start < 0) return null;
  let depth = 0;
  for (let i = start + hook.length - 1; i < src.length; i++) {
    const c = src[i];
    if (c === '(') depth++;
    else if (c === ')') {
      depth--;
      if (depth === 0) return src.slice(start, i + 1);
    }
  }
  return src.slice(start);
}

describe('pahalı okumalar iptal edilebilir', () => {
  for (const { file, hooks } of HEAVY) {
    const src = stripComments(readFileSync(new URL(`./${file}`, import.meta.url), 'utf8'));
    for (const hook of hooks) {
      it(`${file}: ${hook}…) signal alıyor`, () => {
        const span = callSpan(src, hook);
        expect(span, `${hook} bulunamadı — test bayatladı`).not.toBeNull();
        expect(span!, `${hook} signal iletmiyor — operatör aralığı değiştirince ` +
          `bu sorgu ClickHouse'ta sonuna kadar koşmaya devam eder`).toContain('signal');
      });
    }
    it(`${file}: queryFn signal'i DESTRUCTURE ediyor`, () => {
      // React Query signal'i queryFn'in context'inde verir; almadan
      // iletmek mümkün değil.
      // v0.10.2529 — sonsuz sorgu (useInfiniteQuery) imleci de destructure
      // eder: `({ pageParam, signal })` aynı sözleşme.
      expect(src).toMatch(/\(\{ (pageParam, )?signal \}\)/);
    });
  }
});

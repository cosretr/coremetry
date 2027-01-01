import { Fragment, useMemo, useState, type ReactNode } from 'react';
import { thanosMaxDataPoints } from '@/lib/chartStep';
import { clampSuffix } from '@/lib/thanosWindow';
import { Link, useSearchParams } from 'react-router';
import { useQueries } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { IconButton } from '@/components/ui';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { PodRing } from '@/pages/clusters/PodRing';
import { Spinner, Empty } from '@/components/Spinner';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableState, type ColumnDef, type DataTableStateProps } from '@/components/ui/DataTable';
import { AllColumnsToggle } from '@/components/coremetry/TableViewBar';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { t, tf, useLang, type Lang, uiT } from '@/lib/i18n';
import { getRaw, setRaw, STORAGE_KEYS } from '@/lib/storage';
import type { ColumnModel } from '@/lib/columnModel';
import { MetricArea } from '@/pages/clusters/MetricArea';
import { servicePodRegex } from '@/pages/clusters/podWorkload';
import { fmtNum, fmtAgoNs } from '@/lib/utils';
import { bytes, bytesShort } from '@/lib/format/bytes';
import { upTo } from '@/lib/format/number';
import { rowActivation } from '@/lib/a11y';
import { tracesPivotHref } from '@/lib/pivotHref';
import { useServicePods } from '@/pages/service/useServicePods';
import { useEntityEnabled, useClusters, useEntityServicePods } from '@/lib/queries';
import { isPodRef, knownPods, mergePods, traceOnlyCounts } from './podsMerge';
import { coresText, infraAttention, infraSentence, limitLineNeeded, podWord, type AttentionItem } from './infraSummary';
import { ChartSlot, InfraAttentionBox, InfraUsageBox } from './InfraTopBoxes';
import { timeRangeToNs } from '@/lib/utils';
import { summarizeInfraClusters, podTotals, mergeClusterSeries, limitThreshold, whereRows, whereNote, whereStatus, infraMode, dropHostInstances, type WhereRow, type ThanosState } from './infraClusters';
import { ServiceHostInfra, useServiceHosts } from './ServiceHostInfra';
import type { TimeRange } from '@/lib/types';
import { ServiceKafkaClientsPanel } from './ServiceKafkaClientsPanel'; // v0.10.552
import { ServicePodInventory } from './ServicePodInventory';
import { PodAllColumnsContext } from './podAllColumns';
import { InfraSourceNote } from './InfraSourceNote';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { serverTexts } from '@/lib/serverText';

// ServiceInfraTab — servis detayının Infrastructure sekmesi. CLUSTER-SEVİYESİ
// altyapı: Clusters tablosu (seçili satır = kapsam, ?icluster), KPI şeridi
// (StatTile), CPU/Mem Total/By-pod grafikleri (MetricArea), Router/HAProxy,
// Kafka client.
//
// v0.9.158 (operatör "Metrics→Pods, infra pod'ları oraya, JVM panellerde"):
// pod listesi (açılır grup) + JVM/JBoss JMX panelleri Pods sekmesine TAŞINDI
// (ServicePodsTab). Pod-envanteri paylaşılan useServicePods hook'undan (Pods
// ile aynı veri). KPI "Pods"/"Restarts" kartları artık Pods sekmesine götürür.
//
// v0.10.718 (servis sekmeleri etüdü, mockup 3b03fe22 Infra şerh 1-4; operatör
// onayı 2026-09-13; multi-cluster + entity ilkeleri):
// - Cluster ÇİPLERİ → TABLO (tablolar > kartlar): Cluster · Namespace · Pods ·
//   CPU · Memory · Restarts · Durum · eylemler (Pods →, Traces →). Satır
//   tıkı kapsamı seçer (?icluster aynen), cluster hücresi cluster
//   entity'sine gider. Topbar ?cluster= bir Thanos cluster adıyla birebir
//   eşleşiyorsa o da kapsam sayılır (rozet kaynağını söyler).
// - Eşleşme cümlesi + tazelik + ↻ bölüm başlığında (SectionHead atomu).
// - KPI'lar Kafka şeridiyle AYNI StatTile atomu; CPU/Mem tile'ında limit
//   oranı (bilinmiyorsa "limit bilinmiyor", %0 uydurulmaz); Restarts
//   toplam + en çok restart eden pod; restart bilinmiyorsa "—".
// - Grafik hatası YERİNDE ("okunamadı · yeniden dene"); bölüm sessizce
//   kaybolmaz. Metrik ailesi yoksa (boş seri) görünmez-düşme korunur.
// - HAProxy üçlüsü 3 sütun (2 sütunlu ızgarada yarım satır boş kalıyordu).
// v0.10.719 (dilim 2): grafikler yalnız TOPLAM (pod başına Pods'ta); kapsam
// "tümü" iken CPU/Mem/HAProxy cluster başına seri; tek cluster'da pod limit
// toplamı çizgisi (envanterden, sunucu değişikliği yok).

// v0.10.2145 (servis sekmeleri S6, docs/frontend/service-tabs-plan.md; mockup
// operatör onayı 2026-11-13) — "Nerede çalışıyor": TEK düz tablo. Satır =
// cluster; Thanos'un gördüğü cluster'lar sayılarıyla, yalnız span'lerin
// gördüğü ve yanıt vermeyen cluster'lar aynı tabloda YAZIYLA (boş hücre yok).
// Eski alttaki ikinci pod listesi ("Diğer cluster'larda…"), kip düğmeleri,
// `runs in:` şeridi ve başlık rozetleri kalktı; rozetlerin söylediği sayfa
// altındaki kapalı "Kaynak" satırında (InfraSourceNote). Varsayılan 5 kolon;
// Namespace / Restart / Kaynak / Eylemler "Tüm kolonlar" ile (restart sayısı
// varsayılanda Durum hücresinde). Trace metrikleri (çağrı / hata / p99) burada
// YOK: trafik Details › Clusters'ta (plan §7 soru 6).
// 2026-12-14 — kolon adları arayüz dilinde (whereCols(lang)); id / genişlik / sıralama aynı.
const whereCols = (lang: Lang): ColumnDef<WhereRow>[] => [
  { id: 'cluster',  label: 'Cluster',     sortValue: r => r.cluster, naturalDir: 'asc', width: 260, minWidth: 170 },
  { id: 'pods',     label: 'Pod',         sortValue: r => r.pods, numeric: true, width: 110 },
  // 2026-12-14 — 104 px'te sıralama okuyla "CPU (cor…" diye kırpılıyordu.
  { id: 'cpu',      label: t('svcinfra.col.cpu', lang), sortValue: r => r.cpuCores, numeric: true, width: 150 },
  { id: 'mem',      label: t('svcinfra.col.mem', lang),    sortValue: r => r.memBytes, numeric: true, width: 100 },
  { id: 'status',   label: t('svcinfra.col.status', lang), sortValue: r => (r.kind !== 'thanos' ? -2 : r.phaseKnown ? r.failing : -1), flex: true, minWidth: 200 },
  { id: 'ns',       label: 'Namespace',   sortValue: r => r.namespace, naturalDir: 'asc', width: 140 },
  { id: 'restarts', label: t('svcinfra.col.restarts', lang), sortValue: r => r.restarts ?? -1, numeric: true, width: 86 },
  { id: 'src',      label: t('svcinfra.col.src', lang),    sortValue: r => r.source, naturalDir: 'asc', width: 96 },
  // v0.10.943 (tablo standardı dilim 3) — satır eylemi `kind: 'actions'` kolonu (T8).
  { id: 'act',      label: t('svcinfra.col.act', lang),    kind: 'actions', width: 110 },
];
const WHERE_IDS = ['cluster', 'pods', 'cpu', 'mem', 'status', 'ns', 'restarts', 'src', 'act'];
const WHERE_DEFAULT_HIDDEN = ['ns', 'restarts', 'src', 'act'];
const WHERE_COMPACT: ColumnModel = { v: 1, order: WHERE_IDS, hidden: WHERE_DEFAULT_HIDDEN, sig: 'svc-infra-where-5' };
const SRC_TEXT: Record<WhereRow['source'], { text: string; key: string }> = {
  both: { text: 'E+T', key: 'svcinfra.src.both' },
  entity: { text: 'E', key: 'svcinfra.src.entity' },
  thanos: { text: 'T', key: 'svcinfra.src.thanos' },
};

type QLike = { isError: boolean; error: unknown; refetch: () => unknown };
const NO_Q: QLike = { isError: false, error: null, refetch: () => undefined };
// aggregate — v0.10.719: cluster başına sorguların ChartSlot görünümü. HEPSİ
// hata → yerinde hata; kısmi hata → gelen seriler çizilir, başlık rozeti
// "N cluster okunamadı" der (sessiz eksik seri yok).
function aggregate(qs: QLike[]): QLike {
  return {
    isError: qs.length > 0 && qs.every(q => q.isError),
    error: qs.find(q => q.isError)?.error,
    refetch: () => { for (const q of qs) void q.refetch(); },
  };
}
function failedOf(targets: string[], qs: { isError: boolean }[]): string[] {
  return targets.filter((_, i) => qs[i]?.isError);
}

export function ServiceInfraTab({ service, range, onZoom, onZoomReset, footNote }: {
  service: string;
  range: TimeRange;
  /** Sekme altı satırına eklenen tek satır not (servis sayfası: "Değişiklikler 0 · …"). */
  footNote?: ReactNode;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  // Grafana-parite M1 — çift-tık: Service.tsx zoom geri-yığınını pop eder.
  onZoomReset?: () => void;
}) {
  const [params, setParams] = useSearchParams();
  const lang = useLang(); // 2026-12-14 — sekme arayüz dilini izler (ServiceRuntimeSection deseni)
  // Metrics sekmesi (URL anahtarı `details`) — yabancı parametreler korunur.
  const runtimeSearch = (() => { const p = new URLSearchParams(params); p.set('tab', 'details'); return `?${p.toString()}`; })();
  const {
    metaPending, ns, deploy, matched, rows, clustersWithPods, workloads = [],
    effNs, effDeploy, from, to, cFrom, cTo, clamped,
    sourcesPending, noClusters, podsPending, podsBlocking, sourcesError,
    podsSettled, podsTotal, podErrors, truncatedClusters,
    podsUpdatedAt, podsFetching, refetchPods,
  } = useServicePods(service, range);

  // ?icluster= — satır seçimi (URL kaynak-of-truth, replace:true). v0.10.718:
  // Topbar ?cluster= Thanos cluster adıyla birebir eşleşiyorsa kapsam odur
  // (span cluster adı ile Thanos adı her kurulumda aynı olmayabilir; eşleşmeyen
  // ad sessizce yok sayılmaz, rozet "Topbar" der yalnız eşleşince).
  const icluster = params.get('icluster') ?? '';
  const topbarCluster = params.get('cluster') ?? '';
  // v0.10.1206 — ?jpod= (problem / etkilenen varlık bağlantısı) o pod'un cluster'ını açar.
  const jpod = params.get('jpod') ?? '';
  // v0.10.2145 (S6) — tabloda Thanos dışı cluster satırı da seçilebilir (pod'ları
  // açılır; effCluster, aşağıda birleşik kümeden); grafik / kullanım KAPSAMI ise
  // yalnız Thanos'un pod gördüğü cluster olabilir — aksi hâlde Thanos'a var
  // olmayan bir cluster sorulurdu.
  const scopeWant = icluster || (jpod ? rows.find(p => isPodRef(p, jpod))?.cluster ?? '' : '') || topbarCluster;
  const scopeCluster = clustersWithPods.includes(scopeWant) ? scopeWant : '';
  const setICluster = (c: string) => setParams(prev => {
    const next = new URLSearchParams(prev);
    if (c) next.set('icluster', c); else next.delete('icluster');
    return next;
  }, { replace: true });
  const visRows = scopeCluster ? rows.filter(r => r.cluster === scopeCluster) : rows;

  // v0.10.719 (mockup şerh 3; multi-cluster ilkesi) — grafikler kapsamı izler:
  // kapsam varsa TEK cluster (toplam seri + pod limit toplamı çizgisi), yoksa
  // HER cluster ayrı seri ("birleşik | cluster başına" burada kapsamın
  // kendisidir; ikinci kip düğmesi yok). "By pod" kipi Infra'dan KALKTI —
  // pod başına kırılım Pods sekmesinde (PodResourceCharts, aynı endpoint
  // byPod=1); tekrar yok, başlıkta "Pod başına → Pods" linki.
  const targets = scopeCluster ? [scopeCluster] : clustersWithPods;
  const single = targets.length === 1;
  const scopeLabel = single ? targets[0] : t('svcinfra.perCluster', lang);
  const trendOK = effNs !== '' && effDeploy !== '';
  // v0.10.287 — sunucu nokta bütçesi (iki sütunlu grid); anahtara girer.
  const trendMdp = thanosMaxDataPoints(2);
  const xRange = useMemo(() => ({ from: cFrom / 1e9, to: cTo / 1e9 }), [cFrom, cTo]); // beş grafik aynı eksende
  const trendQueries = (metric: 'cpu' | 'mem') => targets.map(c => ({
    queryKey: ['deploy-trend', c, effNs, effDeploy, metric, false, cFrom, cTo, trendMdp],
    queryFn: () => api.clusterDeployTrend(c, effNs, effDeploy, metric, false, cFrom, cTo, trendMdp),
    staleTime: 60_000, retry: 1, enabled: trendOK,
  }));
  const cpuQs = useQueries({ queries: trendQueries('cpu') });
  const memQs = useQueries({ queries: trendQueries('mem') });
  const cpuTrend = mergeClusterSeries(targets, cpuQs.map(q => q.data?.series));
  const memTrend = mergeClusterSeries(targets, memQs.map(q => q.data?.series));
  const aggCpu = aggregate(cpuQs);
  const aggMem = aggregate(memQs);
  const trendFailed = [...new Set([...failedOf(targets, cpuQs), ...failedOf(targets, memQs)])];

  // v0.9.534 — Router / HAProxy (operatör isteği + Grafana probe'u):
  // namespace'in route'larına OpenShift router'ı gözünden bakış. Servisin
  // ROUTE'unu bilmiyoruz, NAMESPACE'ini biliyoruz — bölüm namespace
  // kapsamlı (operatörün kendi panosu da öyle). deployment GEREKMEZ:
  // yalnız cluster + ns ister; üç sorgu da 60s sunucu cache'li, staleTime
  // TTL ile hizalı (ES-maliyet disiplini). Cluster'da haproxy_* ailesi
  // yoksa seriler boş döner ve bölüm görünmez-düşer (CPU/Mem emsali).
  // v0.10.719 — kapsam "tümü" iken cluster başına (seri adı "cluster · route").
  const haproxyOK = effNs !== '';
  const hapQueries = (kind: '2xx' | '5xx' | 'latency') => targets.map(c => ({
    queryKey: ['haproxy-trend', c, effNs, kind, cFrom, cTo],
    queryFn: () => api.clusterHaproxyTrend(c, effNs, kind, cFrom, cTo),
    staleTime: 60_000, retry: 1, enabled: haproxyOK,
  }));
  const hap2xxQs = useQueries({ queries: hapQueries('2xx') });
  const hap5xxQs = useQueries({ queries: hapQueries('5xx') });
  const hapLatQs = useQueries({ queries: hapQueries('latency') });
  const hap2xx = mergeClusterSeries(targets, hap2xxQs.map(q => q.data?.series));
  const hap5xx = mergeClusterSeries(targets, hap5xxQs.map(q => q.data?.series));
  const hapLat = mergeClusterSeries(targets, hapLatQs.map(q => q.data?.series));
  const agg2xx = aggregate(hap2xxQs);
  const agg5xx = aggregate(hap5xxQs);
  const aggLat = aggregate(hapLatQs);
  const haproxyAny = hap2xx.length > 0 || hap5xx.length > 0 || hapLat.length > 0;
  const haproxyErr = agg2xx.isError || agg5xx.isError || aggLat.isError;

  // v0.10.718 — Traces → satır eylemi yalnız Thanos cluster adı span'lerin
  // cluster adıyla da görülüyorsa (aksi hâlde boş /traces'e götürürdü).
  const spanClustersQ = useClusters(from, to);
  const spanClusters = spanClustersQ.data ?? [];

  // v0.10.149 (operator-reported: "pod entity hem Infra hem Pods'ta"):
  // entity tablosu YALNIZ Pods sekmesinde yaşar (v0.10.131 burada, 145
  // her iki sekmede mount etmişti → tekrar). Infra = Thanos metrikleri;
  // ad-regex eşleşmeyince boş durum Pods sekmesine işaret eder (F5).
  const { enabled: entityEnabled, clusters: entityClusters } = useEntityEnabled();
  // v0.10.2144 (S5) — üst cümle + "Dikkat isteyenler" (infraSummary.ts, saf).
  // Entity okuması ServicePodInventory ile AYNI sorgu anahtarı (ek istek yok).
  // v0.10.2145 (S6) — aynı birleşim "Nerede çalışıyor" tablosunun Thanos dışı
  // satırlarını da verir (v0.10.145 kuralı: span'lerin gördüğü pod Thanos
  // eşleşmesinden bağımsız görünür — artık ayrı liste değil, aynı tablo).
  const win = useMemo(() => timeRangeToNs(range), [range]); // v0.5.184: memo içinde
  const entityQ = useEntityServicePods(service, '', win, entityEnabled);
  // K8s dışı servis (Windows IIS / Windows servisi): örnekleri host.name ile
  // anılır, pod'u yok. Host'lar entity modelinden (servis → host). Fikstür
  // bulgusu (3. koşu): entity pod listesi host_name'i "pod" satırı olarak
  // taşıyordu → k8s sayısı 1, mode 'mixed', pod bloğu + Thanos ipucu + Kafka
  // satırı çiziliyordu. Entity host'u olan örnek pod sayılmaz (dropHostInstances,
  // kimlik birebir; hostStack.k8sInstanceCount ile aynı kural).
  const svcHosts = useServiceHosts(service);
  const merged = useMemo(() => {
    const nameOf = (cid: string) => entityClusters.find(c => c.id === cid)?.name ?? cid;
    const entPods = dropHostInstances(entityEnabled ? (entityQ.data?.pods ?? []) : [], svcHosts.names);
    return mergePods(entPods, rows, nameOf);
    // rows kimliği her render değişir (useServicePods memo'suz); uzunluk + tazelik yeter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [entityEnabled, entityQ.data, entityClusters, rows.length, podsUpdatedAt, svcHosts.names]);
  // Üst cümle, kutular, cluster satırı ve pod tablosu AYNI kümeyi sayar (podsMerge.knownPods).
  const known = useMemo(() => knownPods(merged), [merged]);
  const seenOnly = useMemo(() => traceOnlyCounts(merged), [merged]);
  const clusterRows = useMemo(() => summarizeInfraClusters(known, [...new Set(known.map(p => p.cluster))]), [known]);
  const podErrKey = podErrors.join('|');
  const where = useMemo(() => whereRows(clusterRows, merged, podErrors),
    // podErrors kimliği her render yeni dizi; içerik anahtarı yeter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [clusterRows, merged, podErrKey]);
  const [allCols, setAllColsState] = useState(() => getRaw(STORAGE_KEYS.svcInfraAllCols) === '1');
  const setAllCols = (v: boolean) => { setAllColsState(v); setRaw(STORAGE_KEYS.svcInfraAllCols, v ? '1' : '0'); };
  const columnModel = useMemo(() => ({ value: allCols ? null : WHERE_COMPACT }), [allCols]);
  const whereColumns = useMemo(() => whereCols(lang), [lang]);
  const dt = useDataTable<WhereRow>({
    storageKey: 'svc-infra-where', columns: whereColumns, rows: where,
    initialSort: { id: 'cpu', dir: 'desc' },
    columnModel,
  });
  // ?jpod= span'lerin gördüğü (Thanos dışı) pod'un cluster satırını da açar.
  const jpodCluster = jpod ? merged.find(p => isPodRef(p, jpod))?.cluster ?? '' : '';
  // Açılacak tek cluster varsa pod'ları baştan açık (tarama bitince: gelen ikinci
  // cluster açık listeyi geri kapatmasın). Kullanıcının kapattığı kapalı kalır.
  const openable = where.filter(r => r.kind === 'thanos' || r.pods > 0);
  const [closed, setClosed] = useState('');
  // Bir kez açılan açık kalır: açılan liste okunamayan cluster'ı yeniden sorunca tarama
  // yine "bekliyor" olur; kapatıp açmak aynı isteği sonsuz döngüye sokuyordu.
  const [autoOpened, setAutoOpened] = useState('');
  const only = openable.length === 1 ? openable[0].cluster : '';
  if (only && !podsPending && autoOpened !== only) setAutoOpened(only);
  const soleCluster = only && (!podsPending || autoOpened === only) ? only : '';
  const topbarKnown = known.some(p => p.cluster === topbarCluster) ? topbarCluster : '';
  // Sayıların kapsamı: seçili cluster'ın durumu bilinen pod'u varsa o. Grafiğin kapsamı
  // (scopeCluster) daha dar: yalnız pod'u servis adı kalıbıyla bulunan cluster.
  const useWant = icluster || jpodCluster || topbarKnown;
  const useCluster = known.some(p => p.cluster === useWant) ? useWant : '';
  const wantOpen = icluster || jpodCluster || topbarKnown || soleCluster;
  const effCluster = wantOpen === closed ? '' : wantOpen;
  const goToPod = ({ cluster: c, namespace, subject }: AttentionItem) => { setClosed(''); setParams(prev => {
    const next = new URLSearchParams(prev);
    next.set('icluster', c); next.set('jpod', namespace ? `${namespace}/${subject}` : subject); // satırı ServicePodsTable açar ve kaydırır
    return next;
  }, { replace: true }); };
  const thanosState: ThanosState = noClusters ? (sourcesError ? 'error' : 'none') : podsPending ? 'scanning' : 'ok';
  // CPU kutusu çizilince başlığındaki "Pod başına → Metrics" sayfa altındaki
  // "Runtime → Metrics" satırıyla aynı hedefe gider; alt satır o zaman çizilmez.
  const resourcesShown = !metaPending && !sourcesPending && known.length > 0;
  // Yalnız host varsa pod tablosu, Thanos pod adı ipucu ve Kafka "Java agent"
  // satırı yerine Host görünümü; ikisi birden varsa ikisi (infraMode, saf).
  const mode = infraMode({
    k8sPods: Math.max(rows.length, merged.length),
    hosts: svcHosts.names.length,
    podsPending: metaPending || sourcesPending || podsBlocking || podsPending || (entityEnabled && entityQ.isPending),
  });
  const tracesFor = (c: string) => tracesPivotHref({
    window: { fromNs: from, toNs: to }, view: 'list', rootOnly: false, service, cluster: c,
  });

  // ── Kapılar (hook'lardan SONRA) ──
  // v0.10.552 — Thanos gövdesi (erken dönüşler dahil) ayrı bir kapanışta; Kafka
  // client paneli ondan BAĞIMSIZ altta çizilir (Thanos yokken de).
  const thanosBody = (() => {
    // Kapı girdileri (servis metadata'sı + Thanos kaynak listesi) okunmadan
    // "Thanos tanımlı değil" kapısı bilinmez: bu bekleme kapının, tablonun
    // değil — dışarıda kalır (tarif §2).
    if (metaPending || sourcesPending) return <Spinner />;
    // v0.10.967 — Thanos kaynak listesi OKUNAMADIYSA liste boştur ama bu
    // "yapılandırılmamış" değildir: kapı eskiden okuma hatasını "Add a remote
    // cluster" diye gösteriyordu. `noClusters &&` şart: arka plan yenilemesi
    // düşüp önbellekte cluster'lar varken satırlar silinmez (hata başlık
    // rozetinde). Yeniden dene yok (tarif §6: bu dilimde yeni retry eklenmez).
    // v0.10.2145 (S6) — Thanos tanımlı değilken / okunamazken de span'lerin
    // gördüğü cluster'lar tabloda satırdır (eskiden alttaki ayrı listeydi);
    // kapı yalnız gösterecek HİÇBİR satır yokken tabloyu kutuyla değiştirir.
    const showRows = where.length > 0;
    const sole = where.length === 1;
    const hasThanos = known.length > 0;
    // v0.10.967 — Thanos kaynak listesi OKUNAMADIYSA liste boştur ama bu
    // "yapılandırılmamış" değildir. `noClusters &&` şart: arka plan yenilemesi
    // düşüp önbellekte cluster'lar varken satırlar silinmez (hata sayfa altındaki
    // "Kaynak" satırının cümlesinde).
    if (noClusters && !showRows && sourcesError) {
      return <Empty icon="⚠" title={t('svcinfra.sources.err', lang)}>
        {tf('svcinfra.sources.errBody', lang, { err: sourcesError })}
      </Empty>;
    }
    if (noClusters && !showRows) {
      return <Empty icon="▦" title={t('svcinfra.none.title', lang)}>
        {t('svcinfra.none.body', lang)}
      </Empty>;
    }

    // v0.10.967 — tablo standardı T12 (dilim 5, P-1): yükleniyor / boş durumu
    // tablonun İÇİNDE, başlık durur. Tanı + çare cümlesi (v0.9.536 gerçek aday
    // kalıbı) boş durumda `detail`; Thanos eşleşmedi ama tabloda başka satır
    // (yanıt vermeyen ya da yalnız span'lerin gördüğü cluster) varken tablonun
    // ALTINDA — sayı yalnız YANIT VEREN cluster'lar (düşende arama yapılmadı).
    // Yanıt vermeyen cluster artık her zaman kendi satırıdır ("durum alınamıyor"),
    // bu yüzden ayrı bir hata durum satırı yok.
    // 2026-12-14 — tanı tek düz cümle: tablo içi boş durumun gövdesi ve (Thanos
    // eşleşmedi ama başka satır varken) tablo altındaki (?) balonu aynı metni okur.
    // Eskiden tablo altında kalıcı uzun bir paragraftı.
    const diagText = (scopeKey: 'infra.diag.scopeAll' | 'infra.diag.scopeAnswered', n: number) => tf('infra.diag', lang, {
      tried: ns && deploy ? `k8s.namespace=${ns} · ${deploy}` : t('infra.diag.meta', lang),
      pattern: servicePodRegex(service, deploy, workloads.map(w => w.name)),
      scope: tf(scopeKey, lang, { n }),
    });
    const answered = podsSettled - podErrors.length;
    const tableState: Omit<DataTableStateProps<WhereRow>, 'dt'> =
      // v0.9.538 — bekleme YALNIZ hiç satır yokken; gelen cluster'lar hemen
      // çizilir (tek yavaş cluster tüm sayfayı bekletmesin).
      podsBlocking || (entityEnabled && entityQ.isPending) ? { kind: 'loading' }
      : {
        kind: 'empty',
        message: t('svcinfra.empty', lang),
        detail: <>{diagText('infra.diag.scopeAll', matched.length)}{entityEnabled && <> {t('svcinfra.empty.spans', lang)}</>}</>,
      };
    const noMatchNote = showRows && rows.length === 0 && !noClusters && !podsPending && answered > 0;

    const kpi = podTotals(useCluster ? known.filter(p => p.cluster === useCluster) : known);
    const ago = podsUpdatedAt ? fmtAgoNs(podsUpdatedAt * 1e6) : '';
    const sentence = infraSentence({ pods: known, traceOnly: seenOnly.more, unmapped: seenOnly.unmapped, unreachable: podErrors }, lang);
    const attn = infraAttention(known, lang);
    const cores = (v: number) => `${upTo(v, 2, lang)} ${t('clusters.cores', lang)}`;
    const inv = podTotals(visRows); // grafiğin saydığı küme: limit çizgisi yalnız hepsinin limiti biliniyorsa
    const limitLine = (limit: number | null, limited: number, now: number, series: typeof cpuTrend, text: (n: number) => string) =>
      (single && limited === inv.pods && limitLineNeeded(limit, now, series) ? limitThreshold(limit, text) : undefined);
    const chart = { pods: kpi.pods, syncKey: `infra:${service}`, xRange, lang, onZoom, onZoomReset };
    const by = single ? t('svcinfra.limitSum', lang) : uiT('ui.m.byCluster');
    // Grafiğin sorulmadığı kapsam: seçili cluster'da (ya da hiçbirinde) adı kalıba uyan pod yok.
    const undrawn = targets.length === 0 || (useCluster !== '' && useCluster !== scopeCluster);
    const drawPending = undrawn && podsPending;
    const blocked = !undrawn ? (trendOK ? undefined : t('svcinfra.chart.noNs', lang))
      : drawPending ? undefined
      : noClusters ? t(sourcesError ? 'svcinfra.chart.noSources' : 'svcinfra.chart.noThanos', lang)
      : (useCluster ? podErrors.includes(useCluster) : answered === 0) ? t('svcinfra.chart.noAnswer', lang)
      : t('svcinfra.chart.noMatch', lang);
    const drawnTitle = tf('svcinfra.use.drawnTitle', lang, { n: inv.pods, total: kpi.pods });
    const boxLabel = useCluster ? (clusterRows.length > 1 || clamped ? useCluster : '') : clusterRows.length > 1 || clamped ? scopeLabel : '';
    // Kapsam / kırpma / kısmi okuma hatası kutu başlığında; tek cluster'da kapsam adı tekrar yazılmaz.
    const scopeBadge = (failed: string[]) => <>
      {boxLabel && (single || clamped) && !undrawn && inv.pods < kpi.pods
        ? <span className="badge b-gray" title={drawnTitle}>{tf('svcinfra.use.drawnIn', lang, { c: `${boxLabel}${clampSuffix(clamped)}`, n: inv.pods, total: kpi.pods })}</span>
        : <>
          {boxLabel && (undrawn || inv.pods >= kpi.pods) && <span className="badge b-gray mono">{boxLabel}{clampSuffix(clamped)}</span>}
          {!undrawn && inv.pods < kpi.pods && <span className="badge b-gray" title={drawnTitle}>{tf('svcinfra.use.drawn', lang, { n: inv.pods, total: kpi.pods })}</span>}
        </>}
      {!undrawn && failed.length > 0 && failed.length < targets.length && (
        <span className="badge b-warn" title={tf('svcinfra.res.failedTitle', lang, { list: failed.join(', ') })}>
          {tf('svcinfra.res.failed', lang, { n: failed.length })}
        </span>
      )}
    </>;

    return (
      <>
        {/* Üst satır: cümle solda; tarama sayısı, "Tüm kolonlar" ve ↻ sağda; iş yükleri altında. */}
        <div className="infra-where-bar" id="infra-clusters">
          {sentence.head && <h2 className="infra-sum">{sentence.head}</h2>}
          <span className="infra-where-bar__side">
            <span>{tf('svcinfra.scanned', lang, { done: podsSettled, total: podsTotal })}{ago ? ` · ${ago}` : ''}</span>
            <AllColumnsToggle value={allCols} onChange={setAllCols} lang={lang} />
            <IconButton size="sm" icon={<span aria-hidden="true">↻</span>} aria-label={t('svcinfra.refresh', lang)}
              tooltip={t('svcinfra.refreshTip', lang)} disabled={podsFetching} onClick={refetchPods} />
          </span>
          {(sentence.notes.length > 0 || workloads.length > 0) && (
            <span className="infra-where-bar__wl">
              {sentence.notes.map(n => <Fragment key={n}>{n} · </Fragment>)}
              {/* v0.10.2232 (Entity S2) — kalıcı serves kenarı; her ad kendi entity sayfasına gider. */}
              {workloads.length > 0 && <>
                {t('svcinfra.workloads', lang)}{' '}
                {workloads.slice(0, 12).map((w, i) => (
                  <Fragment key={w.id}>
                    {i > 0 ? ' · ' : ''}
                    <EntityLink to={{ kind: 'record', rec: { type: 'workload', id: w.id, name: w.name, clusterId: w.clusterId }, opts: { range } }}
                      title={`${w.kind} · ${w.cluster || w.clusterId} / ${w.namespace}`}>{w.name}</EntityLink>
                  </Fragment>
                ))}
                {workloads.length > 12 ? ` · +${workloads.length - 12}` : ''}
              </>}
            </span>
          )}
        </div>
        {hasThanos && (
          <div className="infra-boxes">
            {attn.length > 0 && <InfraAttentionBox items={attn} showCluster={clusterRows.length > 1} onPod={goToPod} lang={lang} />}
            <InfraUsageBox id="infra-resources" title="CPU" help={`sum(rate(container_cpu_usage_seconds_total)) · ${by}`}
              badges={<>{scopeBadge(failedOf(targets, cpuQs))}
                <Link className="infra-box__l" to={{ search: runtimeSearch, hash: '#runtime-sec' }} title={t('svcinfra.res.podTitle', lang)}>{t('svcinfra.res.podLink', lang)}</Link></>}
              used={kpi.cpuCores} usedText={coresText(kpi.cpuCores, lang)} usedUnit={t('clusters.cores', lang)} limit={kpi.cpuLimitCores}
              limitText={cores(kpi.cpuLimitCores ?? 0)} limited={kpi.cpuLimited}
              q={undrawn ? NO_Q : aggCpu} pending={drawPending || cpuQs.some(q => q.isLoading)} blocked={blocked} series={undrawn ? [] : cpuTrend}
              thresholds={limitLine(inv.cpuLimitCores, inv.cpuLimited.pods, inv.cpuCores, cpuTrend, cores)} {...chart} />
            <InfraUsageBox id="infra-memory" title={t('svcinfra.mem', lang)} help={`sum(container_memory_working_set_bytes) · ${by}`}
              badges={scopeBadge(failedOf(targets, memQs))}
              used={kpi.memBytes} usedText={bytes(kpi.memBytes, lang)} limit={kpi.memLimitBytes}
              limitText={bytesShort(kpi.memLimitBytes, lang)} limited={kpi.memLimited}
              q={undrawn ? NO_Q : aggMem} pending={drawPending || memQs.some(q => q.isLoading)} blocked={blocked} series={undrawn ? [] : memTrend} unit="bytes"
              thresholds={limitLine(inv.memLimitBytes, inv.memLimited.pods, inv.memBytes, memTrend, n => bytes(n, lang))} {...chart} />
          </div>
        )}
        {/* ── Nerede çalışıyor (S6): satır = cluster, altında pod'ları. Tek cluster'da
            satır pod tablosunun grup başlığıdır: sütun başlığı çizilmez, sayılar cümle
            hâlinde. Birden çok cluster'da sütunlar (sıralama, genişlik) durur; satır
            tıkı grafik kapsamını da seçer. ── */}
        <div className="table-wrap infra-where">
          <table {...dt.tableProps} aria-label={t('svcinfra.where', lang)}>
            {!sole && <DataTableColgroup dt={dt} />}
            {!sole && <DataTableHead dt={dt} />}
            <tbody>
              {!showRows ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map((r, i) => {
                const rp = dt.rowProps(i);
                const sel = effCluster === r.cluster;
                // Açılacak pod'u olmayan satır (yanıt vermeyen, span'siz cluster) tıklanmaz.
                const canOpen = r.kind === 'thanos' || r.pods > 0;
                const toggle = () => { setClosed(sel ? r.cluster : ''); setICluster(sel ? '' : r.cluster); };
                // v0.10.2206 (operatör: satıra tıklayınca cluster sayfası açılıyordu) —
                // ↗ `row-link` sınıfıyla display:block'tu: ad hücresinin büyük kısmı
                // bağlantıydı ve tık gezinmeye gidiyordu. Artık satır içi küçük ikon
                // (infra-where-open); satırın kalanı yalnız açar/kapar.
                // v0.10.1224 — operatör: ada basınca pod'lar açılsın. Ad satır tıkının
                // parçası; cluster detayı yanındaki ↗ linkte.
                const nameText = <>
                  {canOpen && <span className="pods-caret" aria-hidden="true">{sel ? '▾' : '▸'}</span>}
                  <span lang="en" className="cluster-name">{r.cluster}</span>
                  <span onClick={e => e.stopPropagation()}>
                    {' '}<EntityLink to={{ kind: 'record', rec: { type: 'cluster', id: r.cluster, name: r.cluster, clusterId: r.cluster }, opts: { range } }}
                      className="infra-where-open" title={t('svcinfra.clusterDetail', lang)} aria-label={tf('svcinfra.clusterDetailAria', lang, { c: r.cluster })}>↗</EntityLink>
                  </span>
                </>;
                const nameTitle = !canOpen ? undefined : t(sel ? 'svcinfra.podsHide' : 'svcinfra.podsShow', lang);
                const nameCell = <td key="cluster" className="mono" title={nameTitle}>{nameText}</td>;
                const podCount = <>
                  {r.phaseKnown && r.running < r.pods && <span className="infra-where-run">{r.running} / {r.pods}</span>}
                  <PodRing total={r.pods} running={r.running} failing={r.failing} phaseKnown={r.phaseKnown} />
                </>;
                const st = whereStatus(r, lang);
                const seenNote = r.traceOnly > 0 && <span className="cell-faint"> · {tf('svcinfra.st.traceOnly', lang, { n: r.traceOnly, podW: podWord(r.traceOnly, lang) })}</span>;
                const tracesLink = spanClusters.includes(r.cluster) && (
                  <Link to={tracesFor(r.cluster)} className="accent" onClick={e => e.stopPropagation()} title={t('svcinfra.spansTitle', lang)}>{uiT('ui.m.traces')}</Link>
                );
                const srcBadge = <span className="badge b-gray" title={t(SRC_TEXT[r.source].key, lang)}>{SRC_TEXT[r.source].text}</span>;
                const cell = (id: string): ReactNode => {
                  switch (id) {
                    case 'cluster': return nameCell;
                    // v0.10.1161 — pod sayısı halka içinde (OpenShift deseni); eksik
                    // varsa "running / toplam" metni halkanın solunda kalır.
                    case 'pods': return (
                      <td key={id} className="num">
                        {podCount}
                      </td>
                    );
                    case 'cpu': return <td key={id} className="num">{coresText(r.cpuCores, lang)}</td>;
                    case 'mem': return <td key={id} className="num">{bytes(r.memBytes, lang)}</td>;
                    case 'status': return <td key={id} className={st.tone === 'gray' ? undefined : `cell-${st.tone}`}>{st.text}{seenNote}</td>;
                    case 'ns': return <td key={id} className="mono">{r.namespace || '—'}</td>;
                    case 'restarts': return (
                      <td key={id} className="num" title={r.restarts == null ? t('svcinfra.noKsm', lang) : undefined}>
                        {r.restarts == null ? '—' : fmtNum(r.restarts)}
                      </td>
                    );
                    case 'src': return <td key={id}>{srcBadge}</td>;
                    case 'act': return (
                      <td key={id} className="pods-act">{tracesLink}</td>
                    );
                    default: return <td key={id} />;
                  }
                };
                const note = whereNote(r, thanosState, lang);
                return (
                  <Fragment key={r.cluster}>
                  <tr {...rp}
                      className={[rp.className, sel && canOpen ? 'row-selected' : ''].filter(Boolean).join(' ') || undefined}
                      aria-expanded={canOpen ? sel : undefined}
                      {...(canOpen ? rowActivation(toggle) : {})}>
                    {sole
                      ? <td colSpan={dt.shownColumns.length} className="infra-grp" title={nameTitle}>{nameText}{' '}
                          {note ? <span className={r.kind === 'unreachable' ? 'cell-err' : 'cell-faint'}>{note}</span> : <>
                            <span className="cell-faint">· {r.phaseKnown ? `${r.running} / ` : ''}{r.pods} {podWord(r.pods, lang)} · {coresText(r.cpuCores, lang)} {t('clusters.cores', lang)} · {bytes(r.memBytes, lang)} · </span>
                            <span className={`cell-${st.tone === 'gray' ? 'faint' : st.tone}`}>{st.text}</span>{seenNote}
                            {allCols && <span className="cell-faint"> · {r.namespace || '—'} · {srcBadge} {tracesLink}</span>}
                          </>}
                        </td>
                    : note
                      // Thanos dışı satır: sayı hücreleri yerine TEK düz cümle (boş hücre yok).
                      ? <>{nameCell}<td colSpan={Math.max(1, dt.shownColumns.length - 1)}
                          className={r.kind === 'unreachable' ? 'infra-where-note cell-err' : 'infra-where-note'}>{note}</td></>
                      : dt.visibleColumns.map(col => cell(col.id))}
                  </tr>
                  {/* 2026-10-15 (operatör) — seçili cluster'ın pod'ları satırın altında. */}
                  {sel && canOpen && (
                    <tr>
                      <td colSpan={dt.shownColumns.length} className="pods-jmx">
                        <ServicePodInventory service={service} range={range} cluster={r.cluster} onZoom={onZoom} onZoomReset={onZoomReset} />
                      </td>
                    </tr>
                  )}
                  </Fragment>
                );
              })}
            </tbody>
          </table>
        </div>
        {noMatchNote && (
          <p className="infra-where-diag">{t(hasThanos ? 'infra.diag.noneByName' : 'infra.diag.none', lang)} <HelpTip text={diagText('infra.diag.scopeAnswered', answered)} /></p>
        )}

        {/* v0.9.534 — Router / HAProxy: namespace'in route'ları, router
            gözünden. Seri adı = route; 2xx trafiğin kendisi, yokluğu da
            sinyal (operatör onaylı üçlü: 2xx + 5xx + gecikme).
            v0.10.718 — üç grafik üç sütun; başlık atomu; hata yerinde.
            v0.10.719 — kapsam tümü → cluster başına ("cluster · route").
            v0.10.2147 (S8) — 3'ten çok route'ta çizgi yığını yerine zarf + ortanca +
            adıyla en yüksek route (MetricArea `envelope`); 3 ve altı eski çizgiler. */}
        {hasThanos && (haproxyAny || haproxyErr) && (
          <>
            <SectionHead id="infra-haproxy" title="Router / HAProxy" source="Thanos · router haproxy_backend_*"
              badges={<span className="badge b-gray mono"
                title={t('svcinfra.hap.badgeTitle', lang)}>
                ns: {effNs} · {scopeLabel}
              </span>} />
            {/* v0.10.2502 (operatör: "kötü duruyor") — zarf kipi (gri alan + aynı renkte iki çizgi, ayrı çizim
                motoru) bu üçlüden kalktı: üstteki CPU / Memory kartlarıyla AYNI grafik — en yüksek route'lar adıyla,
                gerisi "+N seri katlandı", Series tablosu, y tabanı 0. */}
            <div className="grid-3 infra-charts">
              <ChartSlot lang={lang} q={agg2xx}>
                <MetricArea title={uiT('ui.m.http2xxReqS', { a: clampSuffix(clamped) })}
                  subtitle={`haproxy_backend_http_responses_total{code=2xx} · ${uiT('ui.m.byRoute')}`}
                  series={hap2xx} seriesName="2xx" zeroBase
                  onZoom={onZoom} onZoomReset={onZoomReset} syncKey={`infra:${service}`} xRange={xRange} lang={lang} />
              </ChartSlot>
              <ChartSlot lang={lang} q={agg5xx}>
                <MetricArea title={uiT('ui.m.http5xxReqS', { a: clampSuffix(clamped) })}
                  subtitle={`haproxy_backend_http_responses_total{code=5xx} · ${uiT('ui.m.byRoute')}`}
                  series={hap5xx} seriesName="5xx" zeroBase
                  onZoom={onZoom} onZoomReset={onZoomReset} syncKey={`infra:${service}`} xRange={xRange} lang={lang} />
              </ChartSlot>
              <ChartSlot lang={lang} q={aggLat}>
                <MetricArea title={`${t('svcinfra.hap.lat', lang)}${clampSuffix(clamped)}`}
                  subtitle={`haproxy_backend_http_average_response_latency_milliseconds · ${uiT('ui.m.byRoute')}`}
                  series={hapLat} seriesName="latency" unit="ms" zeroBase
                  onZoom={onZoom} onZoomReset={onZoomReset} syncKey={`infra:${service}`} xRange={xRange} lang={lang} />
              </ChartSlot>
            </div>
          </>
        )}

        {/* v0.9.574 — servis-kapsamlı PromQL kartı KALDIRILDI (operatör:
            "services infrada benzerini kaldıralım"). Clusters sayfasındaki
            ikiziyle aynı gerekçe: kopyala-yapıştır sorgu örnekleri bir
            referanstı, bir gözlem değil. */}
      </>
    );
  })();

  const src = { both: 0, entity: 0, thanos: 0 };
  for (const p of merged) src[p.source]++;
  return (
    <PodAllColumnsContext.Provider value={allCols}>
      {/* 2026-12-14 (operatör: "beyaz alanlar çok fazla") — sekmenin dikey ritmi .infra-tab altında. */}
      <div className="infra-tab">
      {mode !== 'host' && thanosBody}
      {mode !== 'k8s' && <ServiceHostInfra service={service} range={range} hosts={svcHosts.names} />}
      {/* 2026-12-14 — alt satırlar (Runtime bağlantısı, Kafka satırı, Kaynak) tek
          aralık ritminde (.infra-foot). */}
      <div className="infra-foot">
      {footNote && <div className="kc-line">{footNote}</div>}
      {/* v0.10.2436 (operatör onayı 2026-11-21) — Runtime bölümü Metrics
          sekmesinin ilk bölümü oldu; burada yalnız tek satır bağlantı. 2026-12-14 —
          "Kaynak kullanımı" başlığında aynı bağlantı varken çizilmez. */}
      {!resourcesShown && (
        <div className="kc-line" data-testid="infra-runtime-link">
          <Link to={{ search: runtimeSearch, hash: '#runtime-sec' }}>{uiT('ui.m.runtimeMetrics')}</Link>
        </div>
      )}
      <ServiceKafkaClientsPanel service={service} range={range} onZoom={onZoom} onZoomReset={onZoomReset} hostOnly={mode === 'host'} />
      {/* v0.10.2145 (S6) — eski başlık rozetleri (eşleşme kuralı, E / T, unmapped,
          topk kısmi, okuma hataları) sayfanın ALTINDA kapalı tek satır. */}
      {!metaPending && !sourcesPending && mode !== 'host' && (
        <InfraSourceNote entityEnabled={entityEnabled}
          match={ns && deploy ? `k8s.namespace=${ns} · ${deploy}` : `${tf('svcinfra.match.pod', lang, { p: servicePodRegex(service, deploy, workloads.map(w => w.name)) })}${effNs ? ` · ns:${effNs}` : ''}`}
          counts={src}
          scanned={noClusters ? t('svcinfra.scanned.none', lang) : tf('svcinfra.scanned.dot', lang, { done: podsSettled, total: podsTotal })}
          unmapped={entityQ.data?.unmappedClusters ?? []}
          ambiguous={entityQ.data?.clusterAmbiguous ?? []}
          statusNotes={serverTexts(entityQ.data?.statusNotes, entityQ.data?.statusNotesMsgs, lang)}
          truncated={truncatedClusters}
          unreachable={podErrors}
          sourcesError={sourcesError ?? ''}
          entityError={entityEnabled && entityQ.isError ? String(entityQ.error) : ''} />
      )}
      </div>
      </div>
    </PodAllColumnsContext.Provider>
  );
}

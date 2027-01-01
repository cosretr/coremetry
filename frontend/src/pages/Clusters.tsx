import { readErrorMessage } from '@/lib/readError';
import { MiddleEllipsis } from '@/components/coremetry/DataTable';
import { HostName } from '@/components/coremetry/HostName';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useQuery, useQueries } from '@tanstack/react-query';
import { ChartSpline } from 'lucide-react';
import type { ReactNode } from 'react';
import { ThanosTrendPanel } from '@/pages/clusters/TrendPanel';
import { netTrendToSeries } from '@/pages/clusters/trendSeries';
import { Gauge } from '@/pages/clusters/Gauge';
import { PhaseDonut } from '@/pages/clusters/PhaseDonut';
import { safePct, fmtCores, fmtBps } from '@/pages/clusters/thresholds';
import { TREND_WINDOWS } from '@/pages/clusters/TrendPanel';
import { podDetailPath } from '@/pages/service/podDetailPath';
import { NodeHeatmap } from '@/pages/clusters/NodeHeatmap';
import { MiniBar } from '@/pages/clusters/MiniBar';
import { NamespaceSearch } from '@/pages/clusters/NamespaceSearch';
import { NamespaceCombobox } from '@/pages/clusters/NamespaceCombobox';
import { isNsPattern, nsMatches, nsPatternOf, podSearchRe } from '@/pages/clusters/nsPattern';
import { MetricArea } from '@/pages/clusters/MetricArea';
import { promQuote } from '@/pages/clusters/promQuote';
import { clusterSearch } from '@/pages/clusters/clusterSearch'; // v0.10.928 (Y1)
import { CoveragePanel } from '@/pages/clusters/CoveragePanel'; // kapsama haritası dilim 1
import { MultiLineChart } from '@/components/MultiLineChart';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { QueryErrorInline, QueryError } from '@/components/QueryError';
import { Button } from '@/components/shadcn/button';
import { Tabs, TabsList, TabsTrigger } from '@/components/shadcn/tabs';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { FilterBar, type FilterChip } from '@/components/coremetry/FilterBar';
import { DetailSheet, SheetSection, useSheetParam } from '@/components/coremetry/DetailSheet';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { AlertsPanel } from '@/pages/clusters/AlertsPanel';
import { NamespaceDetail } from '@/pages/clusters/NamespaceDetail';
import { overviewSentence, overviewBoxes, topSeriesText } from '@/pages/clusters/overviewSummary';
import { parseOpenSectionsOr, serializeOpenSections } from '@/pages/clusters/openSections';
import { getRaw, setRaw, STORAGE_KEYS } from '@/lib/storage';
import { FIELD_SURFACE } from '@/components/coremetry/Field/fieldSurface';
import { ClusterCard } from '@/pages/clusters/ClusterCard';
import { clusterState, fleetSentence, cpuUsageText, memUsageText, usageTone, nodeSchedLine } from '@/pages/clusters/fleetSummary';
import { api } from '@/lib/api';
import { t, tf, fmtPctLang, useLang, type Lang } from '@/lib/i18n';
import { useClusters } from '@/lib/queries';
import { timeRangeToNs, fmtBytes, fmtNum, fmtPct } from '@/lib/utils';
import { LIVE_META } from '@/lib/autoRefresh';
import { clampThanosWindow, THANOS_MAX_WINDOW_LABEL } from '@/lib/thanosWindow';
import { useUrlRange, rememberRange } from '@/lib/useUrlRange';
import { encodeRange } from '@/lib/urlState';
import { pushZoom, popZoom } from '@/lib/chart/zoomHistory';
// Clusters S12 (plan §4, §11 S12) — üç tablo coremetry/DataTable'a geçti
// (ui/DataTable içe aktarımı kalktı); uzun listeler `contentVisibility`
// (v0.10.2181 ADDİTİF seçenek) ile cv-row basar.
import { DataTable as CmDataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { podStatusWord as nsPodStatusWord, podProblemCpuSort, podRestartText } from '@/pages/clusters/nsDetailModel';
import { podCpuText, podMemText, podStatusText, podReadyText, podReadyTone, podReadySortValue, podReadyTimeText, podReadyTimeSortValue } from '@/pages/clusters/podUsage';
import { UsageWithPct } from '@/components/coremetry/UsageCells';
import { AllColumnsBar } from '@/components/coremetry/TableViewBar';
import {
  NODE_COLS, NODE_COMPACT, NODE_SORT_IDS, nodeStatus, nodePodsText, nodeCpuText, nodeMemText, nodeCpuPct,
  nodeMemPct, nodeAllocText, nodeRequestText, nodeLimitsText, nodeVersionText, nodeVersionTitle,
  taintCell, nodeDiskText, nodeAgeText,
} from '@/pages/clusters/nodeColumns';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import type { ClusterPodRow, ClusterNodeRow, ClusterNamespaceRow, ClusterDeploymentRow, ClusterSummary, ClusterFleetSummary, TimeRange } from '@/lib/types';
import { PageShell } from '@/components/coremetry/PageShell';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { FROM_LIST, useBackToList } from '@/lib/backToList';
import { nodeHref } from '@/lib/entityHref';
import { unreadParts } from '@/lib/unreadParts';

// /clusters — uzak OpenShift cluster'larının Thanos metrikleri.
// v0.8.587 redesign (audit: docs/audit/clusters-overview-redesign-
// audit.md): ?cluster YOKSA genel görünüm (cluster kartları, yalnız
// SKALER summary uçları — N×topk pod vektörü çekilmez, sayfanın en
// pahalı yolu kalktı); ?cluster=X VARSA X'in detayı (geri linki →
// Nodes → Pods; namespace rollup S3'te araya girer). Eski linkler
// (Servis→Cluster pivotu ?cluster=&namespace=) kırılmadan detaya
// düşer; v0.8.584'ün geçici tab-strip'i kalktı (?tab yok sayılır).
//
// v0.10.2185: genel görünüm TEK istek (/api/clusters/fleet-summary, sunucu
// anlık görüntüsü; bozuk cluster yine kendi kartında "yanıt vermiyor");
// detayda YALNIZ o cluster'ın nodes+pods sorguları koşar (fetch-on-open).

// v0.10.943 (tablo standardı dilim 3) — hücre görünümü kolon bayraklarında:
// 11px ikincil hücre yerine ton (S3), sayılar arayüz fontunda (S2), % eşik
// rengi `pctTone` (>85 err, >60 warn, altı soluk — eski satır içi üçlü).
const pctTone = (p?: number): 'err' | 'warn' | 'faint' => ((p ?? 0) > 85 ? 'err' : (p ?? 0) > 60 ? 'warn' : 'faint');

const limitPct = (p: number | undefined, lang: Lang): string => (p ? fmtPctLang(Math.round(p), lang) : '');

// v0.10.2185 — anlık görüntü yaşı (dk); yalnız tazeleme aralığının 2 katını
// aştıysa (sunucu boştaydı / tazeleme takıldı) dolu, yoksa null (ipucu yok).
function fleetAgeMin(d: ClusterFleetSummary | undefined, nowMs = Date.now()): number | null {
  if (!d?.generated_at) return null;
  const ageS = (nowMs - Date.parse(d.generated_at)) / 1000;
  if (!(ageS > 2 * (d.refresh_seconds || 60))) return null;
  return Math.max(1, Math.round(ageS / 60));
}

// Clusters S7 (D6) — Overview'un kapalı bölümleri (kalıcılık kimlikleri).
// v0.10.2190 — "Göstergeler" kalktı (halka / donut üst satıra çıktı); eski
// kayıttaki 'gauges' parseOpenSections'ta bilinmeyen diye düşer.
const OVERVIEW_SECTIONS = ['net'] as const;
type OverviewSection = typeof OVERVIEW_SECTIONS[number];

// Nodes tablosu kolonları Clusters S6'da (D3) pages/clusters/nodeColumns.ts'e taşındı.

// v0.8.588 — namespace rollup. Clusters S12 (§4): varsayılan Namespace · Pods
// · CPU · Memory · Health; Restarts "Tüm kolonlar"da. Satır namespace detayını
// açar (D7); Health hücresi pod başına trend çekmecesinin düğmesi (eski
// Actions ikonu, aynı erişilebilir ad).
// `label` katalog anahtarı; colsFor(cols, lang) çevirir (CPU gibi terimler aynen kalır).
const NS_COLS: ColumnDef<ClusterNamespaceRow>[] = [
  { id: 'namespace', label: 'Namespace', sortValue: r => r.namespace, naturalDir: 'asc', flex: true, minWidth: 180, mono: true },
  { id: 'pods',      label: 'clustersP.pods', sortValue: r => r.pods ?? 0, numeric: true, width: 80 },
  { id: 'cpuCores',  label: 'CPU',       sortValue: r => r.cpuCores,  numeric: true, width: 90 },
  { id: 'memBytes',  label: 'clustersP.memory', sortValue: r => r.memBytes,  numeric: true, width: 100 },
  { id: 'health',    label: 'clustersP.health', sortValue: r => r.failing ?? 0, numeric: true, width: 130, ownLink: true },
  { id: 'restarts',  label: 'clustersP.restarts', sortValue: r => r.restarts ?? 0, numeric: true, width: 90,
    tone: r => ((r.restarts ?? 0) > 8 ? 'err' : (r.restarts ?? 0) > 2 ? 'warn' : 'faint') },
];
const NS_COMPACT = { v: 1 as const, order: NS_COLS.map(c => c.id), hidden: ['restarts'], sig: 'clusternamespaces-compact' };

// Clusters S12 (§4): Pods sekmesi varsayılanı Pod · Namespace · Service ·
// Status · CPU · Memory · Restarts; Cluster, limit yüzdeleri, Net ve
// Limit / Request "Tüm kolonlar"da. v0.10.2194 — CPU / Memory OpenShift
// Console gibi mutlak (podUsage.ts); limit yüzdesi yalnız ikincil ipucu.
// v0.10.1068 tabanları (iki esneyen kolon) korunur. Satır = gerçek /pod bağlantısı (getRowHref, K3); servis hücresi
// kendi bağlantısını taşır (ownLink).
const POD_COLS: ColumnDef<ClusterPodRow>[] = [
  { id: 'pod',       label: 'Pod',       sortValue: r => r.pod,       naturalDir: 'asc', flex: true, minWidth: 180, mono: true },
  { id: 'namespace', label: 'Namespace', sortValue: r => r.namespace, naturalDir: 'asc', flex: true, minWidth: 110, tone: () => 'muted' },
  { id: 'service',   label: 'page.service', sortValue: r => r.service ?? '', naturalDir: 'asc', width: 150, minWidth: 110, ownLink: true },
  { id: 'phase',     label: 'clustersP.status', sortValue: podProblemCpuSort, width: 110, minWidth: 90,
    tone: r => nsPodStatusWord(r).tone ?? undefined },
  // v0.10.2245 — OpenShift Console "Ready" (hazır / toplam container); yalnız namespace kapsamında dolu.
  { id: 'ready',     label: 'clusters.wl.ready', sortValue: podReadySortValue, numeric: true, width: 80, minWidth: 64, tone: podReadyTone },
  { id: 'cpuCores',  label: 'CPU',       sortValue: r => r.cpuCores,  numeric: true, width: 170, minWidth: 130 },
  { id: 'memBytes',  label: 'clustersP.memory', sortValue: r => r.memBytes,  numeric: true, width: 160, minWidth: 110 },
  { id: 'restarts',  label: 'clustersP.restarts', sortValue: r => (r.restartsUnknown ? -1 : r.restarts ?? 0), numeric: true, width: 150, minWidth: 96,
    tone: r => (r.restartsUnknown ? 'faint' : (r.restarts ?? 0) > 8 ? 'err' : (r.restarts ?? 0) > 2 ? 'warn' : 'faint') },
  // v0.10.2622 — hazır olma süresi (kube-state-metrics, doğrudan); başlık dilde, tanım ipucunda.
  { id: 'readyTime', label: 'clusters.pod.readyTime', sortValue: podReadyTimeSortValue, numeric: true, width: 110, minWidth: 80 },
  { id: 'cluster',   label: 'Cluster',   sortValue: r => r.cluster,   naturalDir: 'asc', width: 130, tone: () => 'muted' },
  { id: 'cpuPct',    label: 'clustersP.cpuLimit', sortValue: r => r.cpuPct ?? 0, numeric: true, width: 100, minWidth: 72, tone: r => pctTone(r.cpuPct) },
  { id: 'memPct',    label: 'clustersP.memLimit', sortValue: r => r.memPct ?? 0, numeric: true, width: 100, minWidth: 72, tone: r => pctTone(r.memPct) },
  { id: 'netIn',     label: 'clustersP.netIn', sortValue: r => r.netInBps ?? 0, numeric: true, width: 90 },
  { id: 'netOut',    label: 'clustersP.netOut', sortValue: r => r.netOutBps ?? 0, numeric: true, width: 90 },
  { id: 'limits',    label: 'clustersP.limits', sortValue: r => r.memLimitBytes ?? 0, width: 220, keepWidth: true },
];
const POD_COMPACT = { v: 1 as const, order: POD_COLS.map(c => c.id), hidden: ['cluster', 'cpuPct', 'memPct', 'netIn', 'netOut', 'limits'], sig: 'clusterpods-compact' };
// Hazır değeri yalnız tek namespace okunurken gelir: hiçbir satırda yokken sütun
// "hazır değil" gibi okunuyordu. `sig` aynı: sütun gelip gidince kayıtlı genişlikler durur.
const POD_COMPACT_NO_READY = { ...POD_COMPACT, hidden: [...POD_COMPACT.hidden, 'ready'] };

// nodeColumns.ts başlıkları İngilizce sabit; bu sayfada kimlikle eşlenir.
const NODE_LABEL: Record<string, string> = {
  role: 'clustersP.node.role', status: 'clustersP.status', pods: 'clustersP.pods', mem: 'clustersP.memory',
  alloc: 'clustersP.node.alloc', reqPct: 'clustersP.node.reqPct', limits: 'clustersP.node.limits',
  netIn: 'clustersP.netIn', netOut: 'clustersP.netOut', taints: 'clustersP.node.taints', age: 'clustersP.node.age',
};
const colsFor = <T,>(cols: ColumnDef<T>[], lang: Lang, labels?: Record<string, string>): ColumnDef<T>[] =>
  cols.map(c => ({ ...c, label: t(labels?.[c.id] ?? c.label, lang) }));

// Overview kutularının sözcükleri (overviewSummary.ts etiketi → katalog).
const BOX_LABEL: Record<string, string> = { Memory: 'clustersP.memory', Pods: 'clustersP.pods', Alerts: 'clustersP.alerts' };

// fmtCores v0.9.51'de thresholds.ts'e taşındı (PodDrawer + §8 ortak).

// fmtBps — ağ hızı: fmtBytes + '/s' (0 = bilinmiyor → çağıran '—' basar).
// fmtBps v0.9.51'de thresholds.ts'e taşındı.

// pctTitle — % hücresinin iki eksenli tooltip'i (v0.8.580): limit
// ekseni (throttle/OOM) hücrede, request ekseni (provisioning
// isabeti) title'da. Eksik eksen "bilinmiyor" okunur.
function pctTitle(what: string, lang: Lang, ofLimit?: number, ofReq?: number): string {
  const lim = ofLimit ? tf('clustersP.ofLimit', lang, { p: fmtPct(ofLimit, 0) }) : t('clustersP.ofLimitNone', lang);
  const req = ofReq ? tf('clustersP.ofReq', lang, { p: fmtPct(ofReq, 0) }) : t('clustersP.ofReqNone', lang);
  return `${what}: ${lim} · ${req}`;
}

export default function ClustersPage() {
  const [range, setRange] = useUrlRange('15m'); // inline namespace/pod trendi
  const lang = useLang(); // v0.10.2186 — CPU birimi + yüzde biçimi (i18n)
  const nodeCols = useMemo(() => colsFor(NODE_COLS, lang, NODE_LABEL), [lang]);
  const nsCols = useMemo(() => colsFor(NS_COLS, lang), [lang]);
  const podCols = useMemo(() => colsFor(POD_COLS, lang), [lang]);
  const [params, setParams] = useSearchParams();

  const sourcesQ = useQuery({
    queryKey: ['cluster-sources'],
    queryFn: () => api.clusterSources(),
    staleTime: 60_000,
  });
  const sources = sourcesQ.data?.clusters ?? [];
  // v0.10.2693 — node satırı / hücresi node sayfasına bağlanır; kimlik cluster KİMLİĞİNİ ister (satır adı taşır).
  const clusterIds = useMemo(() => new Map((sourcesQ.data?.entries ?? []).map(e => [e.name, e.id])), [sourcesQ.data]);
  const nodeHrefOf = (cluster: string, node: string) => nodeHref(clusterIds.get(cluster), node, params.get('range') ?? range);

  // URL kaynak-of-truth (§4): ?cluster yoksa genel görünüm, varsa
  // o cluster'ın detayı. ?namespace= composable kalır (detayda pod
  // süzgeci). Eski ?tab= parametresi yok sayılır (v0.8.584 geçiciydi).
  const clusterParam = params.get('cluster') ?? '';
  const isDetail = clusterParam !== '';
  // v0.10.928 (Y1) — kartı açmak artık bir link: hedef `clusterSearch`
  // (pages/clusters/clusterSearch.ts; v0.9.17 temizliği orada).
  // v0.9.17 — v0.9.12'nin ?service='i ve ?q/?section/?ns eklendikçe
  // temizlik güncellenmemişti: geri dönüşte sızan filtre bir SONRAKİ
  // cluster'a uygulanıyor, ?ns kalıntısı drawer'ı genel görünümün
  // üstünde bırakıyordu. Detaya ait TÜM paramlar temizlenir (tw
  // bilinçli kalır — drawer pencere tercihi, görünümü değiştirmez).
  // 2026-12-31 — cluster listeden açıldıysa bir adım geri (lib/backToList).
  const backToOverview = useBackToList(clusterParam || null, () => setParams(prev => {
    const next = new URLSearchParams(prev);
    for (const k of ['cluster', 'namespace', 'pod', 'service', 'q', 'section', 'ns', 'deployment', 'cvGroup', 'cvPage']) {
      next.delete(k);
    }
    return next;
  }, { replace: true }));

  // "telemetride görülmüyor" rozeti — Settings sekmesiyle aynı dil,
  // aynı kaynak (son 24h gözlenen cluster adları).
  const [obsFrom, obsTo] = useMemo(() => {
    const now = Date.now() * 1e6;
    return [now - 24 * 3600 * 1e9, now];
  }, []);
  const observedQ = useClusters(obsFrom, obsTo);
  const observed = useMemo(() => new Set(observedQ.data ?? []), [observedQ.data]);

  // ?ns=<cluster>|<namespace> — namespace trend drawer'ı (v0.9.5).
  // ?namespace= FİLTRESİNDEN bağımsız param: filtre ve drawer
  // birbirini engellemez (audit kısıtı).
  // Clusters S5 (v0.10.2170) — çekmece coremetry/DetailSheet, açıklık
  // useSheetParam ile (sayfanın öteki çekmeceleriyle aynı sözleşme): açılış
  // geçmişe girer (Geri çekmeceyi kapatır), kapanış replace; yabancı
  // parametre korunur. Eskiden ikisi de replace idi.
  const [nsDrawerParam, setNsDrawerParam] = useSheetParam('ns');
  const openNsDrawer = (r: ClusterNamespaceRow) => setNsDrawerParam(`${r.cluster}|${r.namespace}`);
  const closeNsDrawer = () => setNsDrawerParam(null);

  // v0.9.151 — pod'a tıklama artık cramped drawer yerine TAM /pod detay
  // sayfasına gider (H.Polat önerisi). r.service (eşleşen Coremetry servisi,
  // boş olabilir) RED'i sürer; JMX iş yükü /pod'da entity modelinden (S2).
  // v0.10.1414 — adres ayrı: pod hücresi bu adrese GERÇEK <Link> (Ctrl/⌘/orta
  // tık yeni sekme, "bağlantıyı kopyala"); satırın boş yeri rowClickHandlers.
  const podHref = (r: ClusterPodRow) => podDetailPath({
    cluster: r.cluster, namespace: r.namespace, pod: r.pod,
    service: r.service ?? '',
    range: params.get('range'), from: 'clusters',
  });

  // Genel görünüm: v0.10.2185 — kart başına fan-out KALKTI (20 cluster'da ilk
  // boyama en yavaş cluster'ı bekliyordu); tüm kartlar tek yanıttan, sunucunun
  // arka planda tazelediği anlık görüntüden (/api/clusters/fleet-summary).
  // Bayat görüntü (sunucu boştaydı) sunucuda tazelenir; global tik yenisini çeker.
  const fleetQ = useQuery({
    queryKey: ['cluster-fleet-summary'],
    queryFn: () => api.clusterFleetSummary(),
    staleTime: 30_000,
    retry: 1,
    enabled: !isDetail && sources.length > 0,
    meta: LIVE_META,
  });
  const fleetStaleMin = fleetAgeMin(fleetQ.data);
  // v0.10.2567 — filo genelinde cordon'lu / taint'li node toplamı.
  const fleetSchedLine = useMemo(() => {
    const sums = (fleetQ.data?.clusters ?? []).map(c => c.summary);
    const add = (k: 'nodesCordoned' | 'nodesTainted') => sums.reduce((a, x) => a + (x?.[k] ?? 0), 0);
    return nodeSchedLine(add('nodesCordoned'), add('nodesTainted'), lang);
  }, [fleetQ.data, lang]);
  const summaryQs = useMemo(() => {
    const byName = new Map((fleetQ.data?.clusters ?? []).map(c => [c.name, c]));
    return sources.map(name => {
      const e = byName.get(name);
      if (fleetQ.isError) return { isError: true, isPending: false, error: fleetQ.error as unknown, data: undefined };
      return {
        isError: !!e?.error,
        isPending: !e,
        error: e?.error ? new Error(e.error) as unknown : undefined,
        data: e?.summary as ClusterSummary | undefined,
      };
    });
  }, [sources, fleetQ.data, fleetQ.isError, fleetQ.error]);

  // v0.9.8 (L1, tabbed-detail audit §2) — sekme yönlendirmesi:
  // ?section=overview|nodes|namespaces|pods (yokluğu = overview).
  // Legacy ?tab=nodes → nodes; ?namespace taşıyan section'sız
  // deep-link (Servis→Cluster pivotu) → pods. v0.9.6'nın katlanabilir
  // panelleri sekmelerle GEÇERSİZ (bilinçli geri alma) — fetch-gating
  // deseni sekme-aktifliğine taşındı.
  const nsFilterEarly = params.get('namespace') ?? '';
  const section = (() => {
    const raw = params.get('section') ?? (params.get('tab') === 'nodes' ? 'nodes' : '');
    if (raw === 'nodes' || raw === 'namespaces' || raw === 'pods' || raw === 'overview' || raw === 'coverage') return raw;
    return (nsFilterEarly || params.get('service') || params.get('deployment')) ? 'pods' : 'overview';
  })();
  // Clusters S9 (plan §0 D7, §9.2) — namespace detayı SAYFA GÖRÜNÜMÜ, yeni
  // route yok: ?namespace= dolu + ?section yok (ya da section=namespaces) →
  // sekme şeridi yerine ekmek kırıntısı + namespace detayı. Açık
  // section=pods&namespace= (servis sayfası pivotu, K13) sekmede KALIR.
  // v0.10.2690 — joker ("*chat*") tek namespace değildir: detay değil, süzülmüş liste.
  const nsView = !!clusterParam && !!nsFilterEarly && !isNsPattern(nsFilterEarly) &&
    (section === 'namespaces' || (section === 'pods' && params.get('section') !== 'pods'));
  // v0.9.17 (self-review fix) — 'overview' PARAM YOKLUĞU olarak
  // kodlanmıştı; ?namespace=/?service= varken türetme 'pods'a
  // düştüğünden Overview düğmesi ölüyordu (majör). Kullanıcı
  // tıklaması artık overview dahil AÇIK yazar; yokluk-türetmesi
  // yalnız deep-link'ler için kalır.
  const setSection = (sec: string, extra?: (p: URLSearchParams) => void, push = false) =>
    setParams(prev => {
      const next = new URLSearchParams(prev);
      next.set('section', sec);
      next.delete('tab');
      extra?.(next);
      return next;
    }, { replace: !push });

  // Çoklu namespace seçimi (ve silinmesi) Pod'lar / Kapsama sekmesinde kalır; tek seçim detayı açar.
  const nsPickSection = (ns: string) =>
    isNsPattern(ns) && (section === 'coverage' || (section === 'pods' && !nsView)) ? section : 'namespaces';

  // v0.9.38'in `?live=1` anahtarı (10 s refetchInterval + 60 s liveTick)
  // v0.10.1430'da EMEKLİ: /clusters global auto-refresh allowlist'inde
  // (lib/autoRefresh.ts, Topbar RefreshPicker, varsayılan 60 s, taban 10 s).
  // Pencere anahtarlı trend sorguları tik'te kayar (range kimliği);
  // anlık-durum sorguları (summary/pods/nodes/ns/alerts/deployments)
  // `meta: LIVE_META` ile tik'te invalidate edilir. Tek saat, tek seçici.
  // v0.9.58 — grafik drag-seçimi global time picker'a yazar (operatör
  // isteği; Service.tsx onZoom emsali). setRange useUrlRange'ten.
  // Madde 4 sweep — Service.tsx v0.9.199 GERİ-YIĞIN deseninin birebiri:
  // zoom öncesi görünüm yığına iter, çift-tık (chartZoomReset) bir adım
  // geri; out-of-band range değişimi (Topbar preset) yığını geçersizleştirir.
  const zoomStackRef = useRef<TimeRange[]>([]);
  const rangeRef = useRef(range); rangeRef.current = range;
  const zoomWroteRef = useRef(false);
  useEffect(() => {
    if (zoomWroteRef.current) { zoomWroteRef.current = false; return; }
    zoomStackRef.current = [];
  }, [range.preset, range.fromMs, range.toMs]);
  // v0.9.206 review-fix — range yazımı TEK URLSearchParams yazımı oldu
  // ki NamespaceDrawer ?tw= silmesini AYNI yazıma katabilsin
  // (opts.clearTw): react-router'da aynı-tick functional updater'lar
  // render-anı snapshot'ından beslenir (yazımlar zincirlenmez), ayrı
  // setTw('') + setRange çağrılarında son yazan kazanıp tw'yi hayatta
  // bırakıyordu — drawer grafiği tw'den pencerelendiğinden zoom ölü
  // görünüyor, sayfa range'i overlay arkasında sessizce değişiyordu.
  // setRange yerine doğrudan setParams güvenli; oturum kaydı v0.9.937'de
  // elden yazılıyor (rememberRange, aşağıda).
  // clearTw opt-in kalır — sayfa grafiği zoom'u operatörün kalıcı tw
  // tercihini silmemeli (v0.9.17 "tw bilinçli kalır").
  const chartZoom = useCallback((fromUnixSec: number, toUnixSec: number, opts?: { clearTw?: boolean }) => {
    zoomStackRef.current = pushZoom(zoomStackRef.current, rangeRef.current);
    zoomWroteRef.current = true;
    setParams(prev => {
      const next = new URLSearchParams(prev);
      if (opts?.clearTw) next.delete('tw');
      const enc = encodeRange({
        preset: 'custom',
        fromMs: Math.round(fromUnixSec * 1000),
        toMs: Math.round(toUnixSec * 1000),
      });
      // v0.9.937 — setRange atlandığı için oturum kaydını ELDEN yaz.
      // Yukarıdaki yorumun "localStorage yazımı zaten no-op'tu"
      // gerekçesi ARTIK GEÇERSİZ: seçilen aralık (mutlak dahil) sekme
      // oturumunda saklanıyor, yani burada yazmazsak Clusters'ta zoom
      // yapan operatör başka sayfaya geçince penceresini kaybeder.
      rememberRange(enc);
      next.set('range', enc);
      return next;
    }, { replace: true });
  }, [setParams]);
  const chartZoomReset = useCallback(() => {
    const { stack, view } = popZoom(zoomStackRef.current);
    zoomStackRef.current = stack;
    if (view) { zoomWroteRef.current = true; setRange(view); return; }
    if (rangeRef.current.preset === 'custom') { zoomWroteRef.current = true; setRange({ preset: '15m' }); }
  }, [setRange]);
  // Detay başlık rozeti + Overview kartları: skaler summary + kapasite tahmini
  // (v0.10.2185'ten beri genel görünüm fleet-summary'den okur; cache ayrı).
  const detailSummaryQ = useQuery({
    queryKey: ['cluster-summary', clusterParam],
    queryFn: () => api.clusterSummary(clusterParam),
    staleTime: 60_000,
    retry: 1,
    enabled: isDetail,
    meta: LIVE_META,
  });

  const detailSchedLine = detailSummaryQ.data
    ? nodeSchedLine(detailSummaryQ.data.nodesCordoned, detailSummaryQ.data.nodesTainted, lang) : '';

  // v0.9.10 — Overview throughput grafiği: sayfa range'i penceresi
  // (audit §4 kararı — ?tw= drawer-yerel kalır), fetch yalnız
  // Overview sekmesi aktifken.
  const { from: rangeFrom, to: rangeTo, netClamped } = useMemo(() => {
    const { from, to } = timeRangeToNs(range);
    // v0.9.21 — sunucu pencereyi SESSİZCE kelepçeliyordu; geniş sayfa
    // range'inde grafik başlıksız yanıltıyordu. İstemci de kelepçeler
    // ve başlığa ek düşer — eksen artık yalan söylemez. Kural tek
    // gövdede (lib/thanosWindow, v0.9.1370).
    const { cFrom, cTo, clamped } = clampThanosWindow(from, to);
    return { from: cFrom, to: cTo, netClamped: clamped };
  }, [range]);
  const clampNote = netClamped ? tf('clustersP.lastWindow', lang, { w: THANOS_MAX_WINDOW_LABEL }) : '';
  // v0.9.1042 (operator-reported: eksen 3h pencerede 00:00–21:00) —
  // Overview grafiklerinin x-ekseni sorgu penceresine mıhlanır
  // (ServiceCharts v0.9.725 paritesi; ns→unix sec).
  const trendXRange = useMemo(
    () => ({ from: rangeFrom / 1e9, to: rangeTo / 1e9 }),
    [rangeFrom, rangeTo]);
  // Clusters S7 (D2, D6) — Overview'un "Ağ trafiği" bölümü. v0.10.2626
  // (operatör: "network sekmesi kapalı gelmesin") — varsayılan AÇIK; kapatılan
  // bölüm sonraki ziyarette kapalı kalır (tarayıcı başına tek anahtar). Ağ
  // grafiği yalnız bölüm açıkken çekilir.
  const [overviewOpen, setOverviewOpen] = useState<Set<OverviewSection>>(
    () => parseOpenSectionsOr(getRaw(STORAGE_KEYS.clustersOverviewOpen), OVERVIEW_SECTIONS, OVERVIEW_SECTIONS));
  const setOverviewSectionOpen = (id: OverviewSection) => (v: boolean) => {
    const next = new Set(overviewOpen);
    if (v) next.add(id); else next.delete(id);
    setOverviewOpen(next);
    setRaw(STORAGE_KEYS.clustersOverviewOpen, serializeOpenSections(next, OVERVIEW_SECTIONS));
  };
  const netTrendQ = useQuery({
    queryKey: ['cluster-net-trend', clusterParam, rangeFrom, rangeTo],
    queryFn: () => api.clusterNetworkTrend(clusterParam, rangeFrom, rangeTo),
    staleTime: 60_000,
    retry: 1,
    enabled: isDetail && section === 'overview' && overviewOpen.has('net'),
    meta: LIVE_META,
  });
  // v0.9.35 (B2/F4) — CPU/Mem area chart'ları, per-kart Total/By-node
  // toggle (local UI state; fetch toggle'a göre). Pencere sayfa
  // range'i (server 6h clamp).
  // Operatör isteği (2026-10-15): varsayılan "By node" — toplam çizgisi hangi
  // node'un dolduğunu söylemiyordu; Total tek tıkla duruyor.
  const [cpuByNode, setCpuByNode] = useState(true);
  const [memByNode, setMemByNode] = useState(true);
  const cpuTrendQ = useQuery({
    queryKey: ['cluster-res-trend', clusterParam, 'cpu', cpuByNode, rangeFrom, rangeTo],
    queryFn: () => api.clusterResourceTrend(clusterParam, 'cpu', cpuByNode, rangeFrom, rangeTo),
    staleTime: 60_000, retry: 1, enabled: isDetail && section === 'overview',
    meta: LIVE_META,
  });
  const memTrendQ = useQuery({
    queryKey: ['cluster-res-trend', clusterParam, 'mem', memByNode, rangeFrom, rangeTo],
    queryFn: () => api.clusterResourceTrend(clusterParam, 'mem', memByNode, rangeFrom, rangeTo),
    staleTime: 60_000, retry: 1, enabled: isDetail && section === 'overview',
    meta: LIVE_META,
  });
  // v0.9.36 (B3) — firing alerts (Overview panel).
  const alertsQ = useQuery({
    queryKey: ['cluster-alerts', clusterParam],
    queryFn: () => api.clusterAlerts(clusterParam),
    staleTime: 60_000, retry: 1, enabled: isDetail && section === 'overview',
    meta: LIVE_META,
  });

  // Kartı sessizce kaybolan okumalar: "alarm yok" sanılmasın.
  const overviewUnread = unreadParts([[t('unread.alerts', lang), alertsQ], [t('unread.cpuTrend', lang), cpuTrendQ], [t('unread.memTrend', lang), memTrendQ]], lang);

  // Detay: yalnız seçili cluster'ın AKTİF sekme sorguları.
  const detailList = isDetail ? [clusterParam] : [];
  const podQs = useQueries({
    queries: detailList.map(name => ({
      // v0.10.2192 — namespace detayı kapsamlı envanter çeker (ayrı cache slotu).
      // v0.10.2245 — Pods sekmesi ?namespace= ile açıldığında da kapsamlı
      // envanter (satırlar zaten o namespace'e süzülüyordu; Ready kolonu
      // yalnız kapsamlı sorguda gelir).
      queryKey: nsFilterEarly ? ['cluster-pods', name, nsFilterEarly] : ['cluster-pods', name],
      queryFn: () => api.clusterPods(name, undefined, nsFilterEarly || undefined),
      staleTime: 60_000,
      retry: 1,
      enabled: section === 'pods' || nsView,
      meta: LIVE_META,
    })),
  });
  const nodeQs = useQueries({
    queries: detailList.map(name => ({
      queryKey: ['cluster-nodes', name],
      queryFn: () => api.clusterNodes(name),
      staleTime: 60_000,
      retry: 1,
      // v0.9.32 — Overview heatmap de node verisini kullanır (aynı
      // cache slotu; sekme geçişinde tekrar fetch yok).
      enabled: section === 'nodes' || section === 'overview',
      meta: LIVE_META,
    })),
  });
  const nsQs = useQueries({
    queries: detailList.map(name => ({
      queryKey: ['cluster-namespaces', name],
      queryFn: () => api.clusterNamespaces(name),
      staleTime: 60_000,
      retry: 1,
      // v0.9.34 — combobox tüm sekmelerde namespace listesine ihtiyaç
      // duyar; Namespaces sekmesiyle aynı cache slotu (tekrar fetch yok).
      enabled: isDetail,
      meta: LIVE_META,
    })),
  });

  // v0.9.7 — ?q= metin süzgeci (operatör isteği): üç detay tablosunu
  // birden süzer (pod/namespace/node adında büyük-küçük duyarsız
  // substring). URL kaynak-of-truth, replace:true.
  // v0.9.12 — ?service= süzgeci: servis sayfası pivotundan gelir,
  // zenginleştirilmiş service etiketi üzerinden süzer (korelasyon
  // audit'i §2.3 — pod listesi yerine kalıcı servis kimliği).
  const svcFilter = params.get('service') ?? '';
  const clearSvc = () => setParams(prev => {
    const next = new URLSearchParams(prev);
    next.delete('service');
    return next;
  }, { replace: true });

  const q = params.get('q') ?? '';
  const setQ = (v: string) => setParams(prev => {
    const next = new URLSearchParams(prev);
    if (v) next.set('q', v); else next.delete('q');
    return next;
  }, { replace: true });
  const qLower = q.trim().toLowerCase();
  // Arama kutusu FilterBar'ın içinde (ref almaz): "eşleşme yok → süzgeci
  // temizle" odağı kutuya döndürebilsin diye kutu sarmalayıcıdan bulunur.
  const filterBarRef = useRef<HTMLDivElement>(null);
  const qRef = useRef<HTMLInputElement | null>(null);
  useEffect(() => { qRef.current = filterBarRef.current?.querySelector('input') ?? null; });

  const nsFilter = params.get('namespace') ?? '';
  const clearNs = () => setParams(prev => {
    const next = new URLSearchParams(prev);
    next.delete('namespace');
    next.delete('deployment'); // kademe: ns gidince deployment da gider
    return next;
  }, { replace: true });

  // v0.9.23 — ?deployment= süzgeci (kademe: Namespace → Deployment →
  // Pod). Pod üyeliği DeploymentRow.podNames'ten (gerçek eşleme).
  const depFilter = params.get('deployment') ?? '';
  const clearDep = () => setParams(prev => {
    const next = new URLSearchParams(prev);
    next.delete('deployment');
    return next;
  }, { replace: true });
  // Clusters S5 — etkin süzgeçler FilterBar çipi olarak (kategori, durum
  // değil: nötr çip). Çip kaldırılınca o süzgecin kendi temizleme kuralı
  // koşar (namespace gidince deployment da gider), tek URL yazımında.
  const filterChips = useMemo<FilterChip[]>(() => [
    ...(nsFilter ? [{ key: 'namespace', op: '=' as const, value: nsFilter }] : []),
    ...(depFilter ? [{ key: 'workload', op: '=' as const, value: depFilter }] : []),
    ...(svcFilter ? [{ key: 'service', op: '=' as const, value: svcFilter }] : []),
  ], [nsFilter, depFilter, svcFilter]);
  const onFilterChips = (next: FilterChip[]) => setParams(prev => {
    const kept = new Set(next.map(c => c.key));
    const p = new URLSearchParams(prev);
    if (!kept.has('namespace')) { p.delete('namespace'); p.delete('deployment'); }
    if (!kept.has('workload')) p.delete('deployment');
    if (!kept.has('service')) p.delete('service');
    return p;
  }, { replace: true });
  const depQ = useQuery({
    queryKey: ['cluster-deployments', clusterParam, nsFilter],
    queryFn: () => api.clusterDeployments(clusterParam, nsFilter),
    staleTime: 60_000,
    retry: 1,
    enabled: isDetail && nsFilter !== '' && !isNsPattern(nsFilter),
    meta: LIVE_META,
  });
  const depRows = useMemo(() => {
    const all = depQ.data?.deployments ?? [];
    return qLower ? all.filter(r => r.deployment.toLowerCase().includes(qLower)) : all;
  }, [depQ.data, qLower]);
  const depPodSet = useMemo(() => {
    if (!depFilter) return null;
    const row = (depQ.data?.deployments ?? []).find(r => r.deployment === depFilter);
    return row ? new Set(row.podNames) : null;
  }, [depQ.data, depFilter]);

  // useQueries dizi kimliği her render değişir — memo'lar sabit-
  // boyutlu içerik anahtarına bağlı (v0.8.578 deseni).
  const podDatas = podQs.map(q => q.data);
  // v0.9.18 (self-review fix) — anahtar yalnız cluster:count idi:
  // aynı satır SAYISIYLA dönen refetch (olağan durum) yeni CPU/mem/
  // net/service değerlerini HİÇ render etmiyordu — tablo mount-anı
  // değerlerinde donuyordu. dataUpdatedAt her başarılı fetch'te
  // değişir → gerçek yenilemede memo koşar, render'lar arası sabit.
  const podDataKey = podQs.map(q =>
    (q.data ? `${q.data.cluster}:${q.data.count}:${q.dataUpdatedAt}` : '-')).join('|');
  // v0.9.959 (UX denetimi G8/Ö22) — sunucu topk(500) tavanına çarpınca
  // `truncated` gelir ve bu sayfa onu HİÇ okumuyordu: liste tam sanılıyor,
  // aranan pod kesilen kuyruktaysa "yok" okunuyordu. "Yok" burada
  // KANITLANAMAZ. Emsal ServicePodsTab şeridi (useServicePods.ts:139).
  const truncatedClusters = useMemo(
    () => podQs.map(q => (q.data?.truncated ? q.data.cluster : null))
      .filter((c): c is string => !!c),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [podDataKey]);
  // v0.10.2690 — ?q= yalnız indirilen pod'larda arıyordu; liste 500'de
  // kesilmişse aranan pod kuyruktadır. O durumda sunucuda aranır: adı eşleşen
  // namespace'lerin ve adı eşleşen pod'ların tamamı. Kesilmemiş listede ek istek yok.
  const [podQ, setPodQ] = useState(qLower);
  useEffect(() => {
    const id = window.setTimeout(() => setPodQ(qLower), 400);
    return () => window.clearTimeout(id);
  }, [qLower]);
  const podSearchOn = section === 'pods' && !nsView && !nsFilter && truncatedClusters.length > 0 && podSearchRe(podQ) !== '';
  const podSearchQ = useQuery({
    queryKey: ['cluster-pods-search', clusterParam, podQ],
    queryFn: async () => {
      const [byNs, byPod] = await Promise.all([
        api.clusterPods(clusterParam, undefined, nsPatternOf(podQ)),
        api.clusterPods(clusterParam, podSearchRe(podQ)),
      ]);
      return { pods: [...(byNs.pods ?? []), ...(byPod.pods ?? [])], truncated: !!(byNs.truncated || byPod.truncated) };
    },
    staleTime: 60_000,
    retry: 1,
    enabled: podSearchOn,
    meta: LIVE_META,
  });
  const podFound = podSearchOn ? podSearchQ.data : undefined;
  const podSearching = podSearchOn && podSearchQ.isPending;
  const podSearchUnread = podSearchOn ? unreadParts([[t('unread.podSearch', lang), podSearchQ]], lang) : null;
  const rows = useMemo(() => {
    const seen = new Set<string>();
    let all = [...podDatas.flatMap(d => d?.pods ?? []), ...(podFound?.pods ?? [])].filter(r => {
      const k = `${r.namespace}|${r.pod}`;
      return !seen.has(k) && !!seen.add(k);
    });
    if (nsFilter) all = all.filter(r => nsMatches(nsFilter, r.namespace));
    if (depFilter && depPodSet) all = all.filter(r => depPodSet.has(r.pod));
    if (svcFilter) all = all.filter(r => r.service === svcFilter);
    if (qLower) all = all.filter(r =>
      r.pod.toLowerCase().includes(qLower) || r.namespace.toLowerCase().includes(qLower));
    return all;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [podDataKey, podFound, nsFilter, svcFilter, qLower, depFilter, depPodSet]);

  const nodeDatas = nodeQs.map(q => q.data);
  const nodeDataKey = nodeQs.map(q =>
    (q.data ? `${q.data.cluster}:${q.data.count}:${q.dataUpdatedAt}` : '-')).join('|');
  const nodeRows = useMemo(() => {
    const all = nodeDatas.flatMap(d => d?.nodes ?? []);
    return qLower ? all.filter(r => r.node.toLowerCase().includes(qLower)) : all;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [nodeDataKey, qLower]);

  const nsDatas = nsQs.map(q => q.data);
  const nsDataKey = nsQs.map(q =>
    (q.data ? `${q.data.cluster}:${q.data.count}:${q.dataUpdatedAt}` : '-')).join('|');
  const nsRows = useMemo(() => {
    const all = nsDatas.flatMap(d => d?.namespaces ?? []).filter(r => !isNsPattern(nsFilter) || nsMatches(nsFilter, r.namespace));
    return qLower ? all.filter(r => r.namespace.toLowerCase().includes(qLower)) : all;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [nsDataKey, nsFilter, qLower]);

  // Clusters S9 — namespace detayının pod'ları (iş yükü süzgeci detayın
  // içinde uygulanır) ve namespace satırının tam CPU / bellek toplamı.
  const nsPods = useMemo(
    () => (nsView ? podDatas.flatMap(d => d?.pods ?? []).filter(r => r.namespace === nsFilter) : []),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [podDataKey, nsView, nsFilter]);
  const nsUsed = nsView ? (nsQs[0]?.data?.namespaces ?? []).find(r => r.namespace === nsFilter) : undefined;

  // Clusters S6 / S12 — "Tüm kolonlar" oturum içi (yeni kalıcı anahtar yok).
  const [nodeAllCols, setNodeAllCols] = useState(false);
  const [nsAllCols, setNsAllCols] = useState(false);
  const [podAllCols, setPodAllCols] = useState(false);
  const nodeColumnModel = useMemo(() => ({ value: nodeAllCols ? null : NODE_COMPACT, onChange: () => {} }), [nodeAllCols]);
  const nsColumnModel = useMemo(() => ({ value: nsAllCols ? null : NS_COMPACT, onChange: () => {} }), [nsAllCols]);
  const podReadyKnown = (!!nsFilter && !isNsPattern(nsFilter)) || rows.some(r => !!r.containers);
  const podColumnModel = useMemo(() => ({ value: podAllCols ? null : podReadyKnown ? POD_COMPACT : POD_COMPACT_NO_READY, onChange: () => {} }), [podAllCols, podReadyKnown]);

  const podErr = podQs[0]?.isError ?? false;
  const nodeErr = nodeQs[0]?.isError ?? false;
  const nsErr = nsQs[0]?.isError ?? false;
  // Erişilemezlik (audit §5): summary VE aktif sekmenin sorgusu
  // birlikte düşerse gövde tek net Empty gösterir; tek taraf düşerse
  // sekme-içi mesajlar korunur.
  const activeErr = section === 'pods' ? podErr
    : section === 'nodes' ? nodeErr
    : section === 'namespaces' ? nsErr
    : false;
  const detailUnreachable = isDetail && detailSummaryQ.isError &&
    (section === 'overview' || activeErr);

  // v0.10.954 — tablo standardı T12: dört detay tablosunun yükleniyor / hata /
  // eşleşme yok / boş durumları tablonun İÇİNDE, başlık durur. Sıra eskisiyle
  // aynı (bekliyor → hata → boş); ?q= metin süzgeci listeyi boşalttıysa
  // "eşleşme yok" + temizle (eski metin bu durumda "seri dönmedi" diyordu).
  // Pod tablosunda çip dalları eski sırayla: iş yükü → servis → namespace.
  // v0.10.954 — "eşleşme yok" yalnız süzülmemiş kaynakta satır varken (?q=
  // gerçekten bir şey eledi); kaynak boşsa ?q= olsa da boş-durum çaresi
  // (runbook / probe / namespace süzgeci) görünür kalır.
  const clearQ = { onClearFilters: () => setQ(''), returnFocusRef: qRef };
  const nodeAny = nodeDatas.some(d => (d?.nodes?.length ?? 0) > 0);
  const nsAny = nsDatas.some(d => (d?.namespaces?.length ?? 0) > 0);
  const depAny = (depQ.data?.deployments?.length ?? 0) > 0;
  const podAny = podDatas.some(d => (d?.pods?.length ?? 0) > 0);
  // v0.10.954 — yenileme hatası: satırlar dururken hata notu da görünür (eski
  // davranış; T12 yalnız BOŞ tablonun durumunu tabloya aldı). Metinler tek
  // kopya: boş tablodaki hata satırı ile dolu tablonun üstündeki not aynı.
  const NODE_ERR = t('clusters.err.node', lang);
  const DEP_ERR = t('clusters.err.dep', lang);
  const POD_ERR = t('clusters.err.pod', lang);
  const staleErrNote = (msg: string) => (
    <div role="status" style={{ fontSize: 12, color: 'var(--text3)', marginBottom: 8 }}>
      {msg} {t('clusters.staleNote', lang)}
    </div>
  );
  const readFailed = (rq: { error: unknown; refetch: () => unknown }) =>
    ({ kind: 'error' as const, error: rq.error, onRetry: () => void rq.refetch() });
  const nodeState: DataTableStateInput<ClusterNodeRow> =
    nodeQs[0]?.isPending ? { kind: 'loading' }
    : nodeErr ? readFailed(nodeQs[0])
    : qLower && nodeAny ? { kind: 'no-match', ...clearQ }
    : { kind: 'empty', message: t('clusters.empty.node', lang) };
  const depState: DataTableStateInput<ClusterDeploymentRow> =
    depQ.isPending ? { kind: 'loading' }
    : depQ.isError ? readFailed(depQ)
    : qLower && depAny ? { kind: 'no-match', ...clearQ }
    : { kind: 'empty', message: t('clusters.empty.dep', lang) };
  const nsState: DataTableStateInput<ClusterNamespaceRow> =
    nsQs[0]?.isPending ? { kind: 'loading' }
    : nsErr ? readFailed(nsQs[0])
    : qLower && nsAny ? { kind: 'no-match', ...clearQ }
    : nsFilter && nsAny ? { kind: 'no-match', onClearFilters: clearNs, returnFocusRef: qRef }
    : { kind: 'empty', message: t('clusters.empty.ns', lang) };
  const nsPodState: DataTableStateInput<ClusterPodRow> =
    podQs[0]?.isPending ? { kind: 'loading' }
    : podErr ? readFailed(podQs[0])
    : depFilter ? { kind: 'no-match', message: tf('clusters.nomatch.depPods', lang, { dep: depFilter }), onClearFilters: clearDep }
    : { kind: 'empty', message: tf('clusters.empty.nsPods', lang, { ns: nsFilter }) };
  const podState: DataTableStateInput<ClusterPodRow> =
    podQs[0]?.isPending || podSearching ? { kind: 'loading' }
    : podErr ? readFailed(podQs[0])
    : depFilter ? { kind: 'no-match', message: tf('clusters.nomatch.depPods', lang, { dep: depFilter }), onClearFilters: clearDep }
    : svcFilter ? {
      kind: 'no-match',
      message: tf('clusters.nomatch.svcPods', lang, { svc: svcFilter }),
      onClearFilters: clearSvc,
    }
    : nsFilter ? { kind: 'no-match', message: tf('clusters.empty.nsPods', lang, { ns: nsFilter }), onClearFilters: clearNs }
    : qLower && podAny ? { kind: 'no-match', ...clearQ }
    : { kind: 'empty', message: t('clusters.empty.pods', lang) };

  return (
    <>
      <Topbar title={t('nav.clusters', lang)} range={range} onRangeChange={setRange} />
      <PageShell>
        {sourcesQ.isPending && <Spinner />}
        {sourcesQ.isError && !sourcesQ.data && <QueryError error={sourcesQ.error} noRange onRetry={() => void sourcesQ.refetch()} />}
        {sourcesQ.data && sources.length === 0 && (
          <Empty icon="◇" title={t('clustersP.none', lang)}>
            {t('clustersP.noneA', lang)}{' '}
            <Link to="/settings/clusters">{t('clustersP.settingsLink', lang)}</Link>
            {t('clustersP.noneB', lang)}
          </Empty>
        )}

        {/* ── Genel görünüm: filo cümlesi + cluster kartları ────
            Clusters S4 (v0.10.2169, plan §0 D1, mockup "Clusters · liste"):
            v0.9.33'ün alarm şeridi KALKTI, yerine kart durumlarından
            kurulan tek düz cümle (fleetSummary.ts). Kart düzeni aynı
            (3 sayı + 2 çubuk + durum sözcüğü); çubuğun yanında yüzde
            yerine "kullanılan / kapasite · %". Durum kuralı eski rozetle
            aynı: yanıt vermiyor > kritik alarm > sağlıklı. v0.10.922 K5
            korunur: sağlıklı nötr metin, renk yalnız sapmada. */}
        {/* Kapsama haritası dilim 1 — filo görünümü (?section=coverage, cluster yok). */}
        {!isDetail && sources.length > 0 && section === 'coverage' && (
          <>
            <div className="cl-detail-head">
              <Button variant="link" size="xs" onClick={backToOverview}>{t('coverage.back', lang)}</Button>
              <span className="cl-detail-name">{t('coverage.title', lang)}</span>
            </div>
            <CoveragePanel ownSearch />
          </>
        )}
        {/* Filo okuması bütünüyle düştüyse kartlar "yanıt vermiyor" demez: okunamayan biziz. */}
        {fleetQ.isError && !fleetQ.data && section !== 'coverage' && (
          <QueryError error={fleetQ.error} noRange onRetry={() => void fleetQ.refetch()} />
        )}
        {!isDetail && sources.length > 0 && section !== 'coverage' && !(fleetQ.isError && !fleetQ.data) && (
          <NamespaceSearch>
            <div className="cl-fleet row row-between gap-3">
              <span role="status">
                {fleetSentence(summaryQs.map(clusterState), lang)}
                {fleetStaleMin != null && <span className="cl-fleet__age"> · {tf('clusters.fleet.ago', lang, { n: fleetStaleMin })}</span>}
                {/* v0.10.2567 — filo toplamı; birden çok cluster'ı
                    kapsadığı için bağlantı değil (kart → detay → başlık satırı). */}
                {fleetSchedLine && <span className="cl-fleet__age"> · {fleetSchedLine}</span>}
              </span>
              <Button variant="outline" size="sm" onClick={() => setSection('coverage')}>{t('coverage.title', lang)}</Button>
            </div>
            <div className="cl-cards">
              {sources.map((name, i) => {
                const q = summaryQs[i];
                const sum: ClusterSummary | undefined = q?.data;
                const state = clusterState(q);
                const inTelemetry = observed.has(name);
                const nameEl = <span lang="en" className="cluster-name">{name}</span>;
                // v0.10.928 (Y1) — kartı açmak gerçek link: Tab+Enter, ⌘/orta tık
                // yeni sekme. Yeni geçmiş adımı (2026-12-31): tarayıcı Geri listeye döner.
                const detail = { search: clusterSearch(params, name) };
                if (state === 'unreachable') {
                  // D1 — yanıt vermeyen cluster: düz cümle + bağlantı ayarı. Kart
                  // tıklanabilir DEĞİL (içinde iki ayrı bağlantı var): ad detaya,
                  // eylem Settings → Remote clusters'a gider. "Span'ler geliyor"
                  // yalnız ad son 24 saatin telemetrisinde görüldüyse söylenir.
                  return (
                    <div key={name} className="card cl-card">
                      <div className="cl-card__head">
                        <Link className="cl-card__name" to={detail} state={FROM_LIST}>{nameEl}</Link>
                        <span className="cl-status cl-status--down">{t('clusters.state.unreachable', lang)}</span>
                      </div>
                      <p className="cl-card__note" title={q?.error ? readErrorMessage(q.error, lang, true, true) : undefined}>
                        {t('clusters.card.unreachableNote', lang)}
                        {inTelemetry && <span title={t('clusters.card.seenTitle', lang)}> {t('clusters.card.spansFlowing', lang)}</span>}
                      </p>
                      <Link className="cl-card__action" to="/settings/clusters">{t('clusters.card.openSettings', lang)}</Link>
                    </div>
                  );
                }
                const alerts = sum ? (sum.alertsCritical ?? 0) + (sum.alertsWarning ?? 0) : 0;
                // v0.10.2567 — kartın kendisi detay bağlantısı; iç
                // içe bağlantı olamayacağından satır düz metin.
                const schedLine = sum ? nodeSchedLine(sum.nodesCordoned, sum.nodesTainted, lang) : '';
                const cpuP = sum ? safePct(sum.cpuUsedCores, sum.cpuCapacityCores) : null;
                const memP = sum ? safePct(sum.memUsedBytes, sum.memCapacityBytes) : null;
                const usage = sum ? ([
                  ['CPU', cpuUsageText(sum.cpuUsedCores, sum.cpuCapacityCores, lang), cpuP],
                  [t('clustersP.memory', lang), memUsageText(sum.memUsedBytes, sum.memCapacityBytes, lang), memP],
                ] as const).filter(([, text]) => text != null) : [];
                return (
                  <Link key={name} to={detail} state={FROM_LIST}
                    className={state === 'critical' ? 'card card-link cl-card cl-card--crit' : 'card card-link cl-card'}>
                    <div className="cl-card__head">
                      <span className="cl-card__name">{nameEl}</span>
                      <span className="cl-card__tags">
                        {observed.size > 0 && !inTelemetry && (
                          <span className="badge b-gray" title={t('clustersP.notSeenTip', lang)}>{t('clustersP.notSeen', lang)}</span>
                        )}
                        {state === 'critical' && (
                          <span className="cl-status cl-status--crit">{tf('clusters.card.critical', lang, { n: fmtNum(sum?.alertsCritical ?? 0) })}</span>
                        )}
                        {state === 'healthy' && <span className="cl-status">{t('clusters.state.healthy', lang)}</span>}
                      </span>
                    </div>
                    {state === 'pending' && <Spinner />}
                    {sum && (
                      <div className="cl-card__body">
                        <div className="grid-3 cl-kpis">
                          {([['nodes', sum.nodes], ['pods', sum.pods], ['alerts', alerts]] as const).map(([kpi, v]) => (
                            <div key={kpi}>
                              <div className="cl-kpi__label">{t(`clustersP.kpi.${kpi}`, lang)}</div>
                              <div className={kpi === 'alerts' && (v ?? 0) > 0 ? 'mono cl-kpi__val cl-kpi__val--alert' : 'mono cl-kpi__val'}>
                                {v != null ? fmtNum(v) : '—'}
                              </div>
                            </div>
                          ))}
                        </div>
                        {usage.length > 0 && (
                          <div className="cl-usage">
                            {usage.map(([label, text, pct]) => {
                              const tone = usageTone(pct);
                              return (
                                <div key={label} className="cl-usage__row">
                                  <div className="cl-usage__text">
                                    <span>{label}</span>
                                    <span className={tone === 'err' ? 'cl-usage__val cl-usage__val--err' : tone === 'warn' ? 'cl-usage__val cl-usage__val--warn' : 'cl-usage__val'}>{text}</span>
                                  </div>
                                  <MiniBar pct={pct} />
                                </div>
                              );
                            })}
                          </div>
                        )}
                        {schedLine && <div className="cl-card__note">{schedLine}</div>}
                      </div>
                    )}
                  </Link>
                );
              })}
            </div>
          </NamespaceSearch>
        )}

        {/* ── Detay: geri → Nodes → Pods ───────────────────────── */}
        {isDetail && (
          <>
            {!nsView && <>
            <div className="cl-detail-head">
              <Button variant="link" size="xs" onClick={backToOverview}>
                {t('coverage.back', lang)}
              </Button>
              <span className="cl-detail-name"><span lang="en" className="cluster-name">{clusterParam}</span></span>
              {/* v0.10.922 (sade palet adım 1) — K5: erişilebilir = normal
                  durum, NÖTR metin (yeşil rozet yok). */}
              {detailSummaryQ.isError
                ? <span className="badge b-err">{t('clustersP.down', lang)}</span>
                : (observed.size > 0 && !observed.has(clusterParam))
                  ? <span className="badge b-warn" title={t('clustersP.notSeenTip', lang)}>{t('clustersP.notSeen', lang)}</span>
                  : <span className="cl-status">{t('clustersP.up', lang)}</span>}
              {/* Clusters S7 (D2) — Overview'un düz cümlesi (bellek % + ETA + açık kritik). */}
              {section === 'overview' && !detailSummaryQ.isError && detailSummaryQ.data && (
                <span className="cl-detail-sentence">{overviewSentence(detailSummaryQ.data, lang)}</span>
              )}
              {/* v0.10.2567 — cordon / taint satırı → Nodes bölümü.
                  Tablonun bu kümeyi süzecek bir süzgeci yok (?q= yalnız ad);
                  Status sıralaması cordon'luları zaten öne alır. */}
              {!detailSummaryQ.isError && detailSchedLine && (
                <Button variant="link" size="xs" title={t('clusters.sched.open', lang)}
                  onClick={() => setSection('nodes')}>{detailSchedLine}</Button>
              )}
            </div>

            {/* Clusters S5 (v0.10.2170) — süzgeç satırı coremetry/FilterBar:
                ad araması (?q=) + etkin süzgeç çipleri (namespace / workload /
                service; çipteki ✕ o süzgeci kaldırır). Eskiden başlık
                satırındaki ham <input> ve tıklanınca silinen rozetlerdi;
                davranış ve URL sözleşmesi aynı. */}
            <div ref={filterBarRef} className="cl-filter-row">
              <FilterBar chips={filterChips} onChange={onFilterChips}
                query={{ value: q, onChange: setQ, placeholder: t('clustersP.filterPh', lang) }}>
                {/* v0.9.34 (F3) — namespace typeahead; 2026-12-27: sekme satırının
                    sağından süzgeç satırına (sol) alındı. Seçim
                    ?namespace= yazıp Namespaces (deployments) görünümüne
                    geçer; native select DEĞİL. */}
                <NamespaceCombobox
                  namespaces={(nsQs[0]?.data?.namespaces ?? []).map(r => r.namespace)}
                  value={nsFilter}
                  onPick={ns => setSection(nsPickSection(ns), p => { p.set('namespace', ns); p.delete('deployment'); })}
                  onClear={() => setSection(nsPickSection(nsFilter), p => { p.delete('namespace'); p.delete('deployment'); })} />
              </FilterBar>
            </div>

            {/* v0.9.8 — sekme şeridi (OpenShift konsolu tarzı). Sayaçlar
                yalnız veri yüklendiyse — sayaç için önden fetch YOK.
                Clusters S5 — ui/TabStrip → shadcn Tabs (çizgi varyantı);
                içerik sekmeye göre aşağıda koşullu çizilir (TabsContent yok,
                Messaging emsali): sekme başına fetch kapısı aynı kalır. */}
            <div className="cl-tabs-row">
              <Tabs value={section} onValueChange={k => setSection(k)}>
                <TabsList variant="line" aria-label={t('clusters.tabs.aria', lang)}>
                  <TabsTrigger value="overview">{t('tab.overview', lang)}</TabsTrigger>
                  <TabsTrigger value="nodes">{`${t('tab.nodes', lang)}${section === 'nodes' && nodeRows.length > 0 ? ` (${nodeRows.length})` : ''}`}</TabsTrigger>
                  <TabsTrigger value="namespaces">{`${t('tab.namespaces', lang)}${section === 'namespaces' && nsRows.length > 0 ? ` (${nsRows.length})` : ''}`}</TabsTrigger>
                  <TabsTrigger value="pods">{`${t('tab.pods', lang)}${section === 'pods' && rows.length > 0 ? ` (${rows.length})` : ''}`}</TabsTrigger>
                  <TabsTrigger value="coverage">{t('tab.coverage', lang)}</TabsTrigger>
                </TabsList>
              </Tabs>
            </div>
            </>}

            {detailUnreachable ? (
              <Empty icon="✗" title={tf('clustersP.downTitle', lang, { name: clusterParam })}>
                {t('clustersP.downA', lang)}{' '}
                <Link to="/settings/clusters">{t('clustersP.settingsLink', lang)}</Link>{' '}
                {t('clustersP.downB', lang)}
              </Empty>
            ) : (
              <>
                {/* Kapsama haritası dilim 1 — bu cluster'ın iş yükleri; arama FilterBar ?q=, namespace çipi süzer. */}
                {section === 'coverage' && <CoveragePanel cluster={clusterParam} namespace={nsFilter} />}

                {section === 'nodes' && <>
                  {nodeErr && nodeRows.length > 0 && staleErrNote(NODE_ERR)}
                  <AllColumnsBar value={nodeAllCols} onChange={setNodeAllCols} lang={lang} />
                  <div className="table-wrap">
                    <CmDataTable<ClusterNodeRow> storageKey="clusternodes" columns={nodeCols} rows={nodeRows}
                      sort={{ initial: { id: 'status', dir: 'desc' }, ids: NODE_SORT_IDS }}
                      columnModel={nodeColumnModel} state={nodeState} contentVisibility={nodeRows.length > 100}
                      getRowKey={r => `${r.cluster}|${r.node}`} ariaLabel={t('tab.nodes', lang)}
                      getRowHref={r => nodeHrefOf(r.cluster, r.node) ?? undefined}
                      renderCell={(r, c) => nodeCellContent(r, c.id, lang)} />
                  </div>
                </>}

                {/* v0.8.588 — namespace rollup: TAM toplamlar (pod
                    topk kesmesinden bağımsız); satır tıklaması filtre +
                    Pods sekmesine geçiş (v0.9.8, audit §2). */}
                {/* Clusters S9 (D7) — namespace detayı: ekmek kırıntısı, düz cümle,
                    dört kutu, İş yükleri (satır → ?deployment= pod tablosunu süzer,
                    K3) + Pod'lar (sorunlular önce), kapalı grafik / alarm bölümleri. */}
                {nsView && (
                  <NamespaceDetail cluster={clusterParam} namespace={nsFilter} range={range}
                    fromNs={rangeFrom} toNs={rangeTo}
                    pods={nsPods} podsTruncated={truncatedClusters.length > 0}
                    podState={nsPodState} deps={depRows} depState={depState} depFilter={depFilter}
                    onPickWorkload={dep => setParams(prev => {
                      const next = new URLSearchParams(prev);
                      if (next.get('deployment') === dep) next.delete('deployment'); else next.set('deployment', dep);
                      return next;
                    }, { replace: true })}
                    workloadsNote={depQ.isError && depRows.length > 0 ? staleErrNote(DEP_ERR) : undefined}
                    usedCpu={nsUsed?.cpuCores} usedMem={nsUsed?.memBytes}
                    podHref={podHref} nodeHref={nodeHrefOf}
                    onClusters={backToOverview}
                    onCluster={() => setParams(prev => {
                      const next = new URLSearchParams(prev);
                      for (const k of ['namespace', 'deployment', 'service', 'q', 'section']) next.delete(k);
                      return next;
                    }, { replace: true })}
                    onNamespaces={() => setSection('namespaces', p => { p.delete('namespace'); p.delete('deployment'); })}
                    onZoom={chartZoom} onZoomReset={chartZoomReset} />
                )}
                {section === 'namespaces' && !nsView && <>
                  <AllColumnsBar value={nsAllCols} onChange={setNsAllCols} lang={lang} />
                  <div className="table-wrap">
                    <CmDataTable<ClusterNamespaceRow> storageKey="clusternamespaces" columns={nsCols} rows={nsRows}
                      sort={{ initial: { id: 'cpuCores', dir: 'desc' } }}
                      columnModel={nsColumnModel} state={nsState} contentVisibility={nsRows.length > 100}
                      getRowKey={r => `${r.cluster}|${r.namespace}`} ariaLabel={t('tab.namespaces', lang)}
                      // D7 — satır namespace detayını açar (sayfa içi süzgeç; gezinme değil).
                      openRow={{ isOpen: () => false, onActivate: r => setSection('namespaces', p => { p.set('namespace', r.namespace); p.delete('deployment'); }, isNsPattern(nsFilter)) }}
                      renderCell={(r, c) => {
                        switch (c.id) {
                          case 'namespace': return r.namespace;
                          case 'pods': return r.pods ? fmtNum(r.pods) : '—';
                          case 'cpuCores': return fmtCores(r.cpuCores);
                          case 'memBytes': return fmtBytes(r.memBytes);
                          case 'restarts': return r.restarts != null ? fmtNum(r.restarts) : '—';
                          case 'health': return (
                            // v0.9.5 — pod başına trend çekmecesi; satır davranışına karışmaz.
                            <Button variant="ghost" size="xs" className={(r.failing ?? 0) > 0 ? 'cl-health cl-health--bad' : 'cl-health'}
                              onClick={e => { e.stopPropagation(); openNsDrawer(r); }}
                              aria-label={tf('clustersP.nsTrendAria', lang, { ns: r.namespace })}
                              title={t('clusters.ns.trendTitle', lang)}>
                              {(r.failing ?? 0) > 0 ? tf('clustersP.failing', lang, { n: r.failing ?? 0 }) : t('clusters.state.healthy', lang)}
                              <ChartSpline size={13} strokeWidth={1.75} aria-hidden="true" />
                            </Button>
                          );
                          default: return null;
                        }
                      }} />
                  </div>
                </>}

                {section === 'pods' && !nsView && <>
                  {/* v0.9.959 (G8/Ö22) — kesik liste BEYAN edilir. Hem dolu
                      hem boş listede: dolu listede "hepsi bu değil", boş
                      listede "yok, kesin değil". */}
                  {podErr && rows.length > 0 && staleErrNote(POD_ERR)}
                  {podSearchUnread && <QueryErrorInline {...podSearchUnread} />}
                  {!podErr && !podSearchUnread && !podQs[0]?.isPending && (podSearching || (podFound ? podFound.truncated : truncatedClusters.length > 0)) && (
                    <p className="cl-cut-note" role="status"
                      title={tf('clusters.pods.cutTitle', lang, { clusters: truncatedClusters.join(', ') })}>
                      {podSearching ? tf('clusters.pods.searching', lang, { q: podQ }) : t('clusters.pods.cut', lang)}
                    </p>
                  )}
                  <AllColumnsBar value={podAllCols} onChange={setPodAllCols} lang={lang} />
                  <div className="table-wrap">
                    <CmDataTable<ClusterPodRow> storageKey="clusterpods" columns={podCols} rows={rows}
                      sort={{ initial: { id: 'phase', dir: 'desc' }, ids: POD_COLS.map(c => c.id) }}
                      columnModel={podColumnModel} state={podState} contentVisibility={rows.length > 100}
                      getRowKey={r => `${r.cluster}|${r.namespace}|${r.pod}`} getRowHref={podHref} ariaLabel={t('tab.pods', lang)}
                      renderHeader={c => podHeaderLabel(c, lang)}
                      renderCell={(r, c) => podCellContent(r, c.id, range, lang)} />
                  </div>
                </>}

                {/* Clusters S7 (plan §0 D2, onaylı mockup) — sade Overview:
                    dört kutu (CPU / Memory kapasiteyle, Pods, Alerts), iki
                    By node grafiği (en yüksek node altyazıda), node kutucukları
                    + açık alarmlar (kritik önce), sonra KAPALI "Ağ trafiği" (D6:
                    açılan bölüm açık kalır; grafik yalnız açıkken çekilir). Net
                    in / out KPI kartları ağ bölümüne indi. v0.10.2190 (operatör):
                    CPU / Memory kutusu halka (yüzde ortada), Pods faz donut'u;
                    alttaki "Göstergeler" bölümü kalktı (pod sağlığı halkası da). */}
                {section === 'overview' && overviewUnread && <QueryErrorInline {...overviewUnread} />}
                {section === 'overview' && (() => {
                  const boxes = overviewBoxes(detailSummaryQ.data, alertsQ.data != null, lang);
                  if (boxes.length === 0) return null;
                  return (
                    <div className="cl-ov-boxes">
                      {boxes.map(b => (
                        <ClusterCard key={b.label} title={b.title}>
                          <div className="cl-ov-box__label">{t(BOX_LABEL[b.label] ?? b.label, lang)}</div>
                          {b.pct != null ? (
                            <div className="cl-ov-box__ring">
                              <Gauge pct={b.pct} label={b.value} sub={b.sub || undefined} size={64} stroke={7} />
                            </div>
                          ) : b.phase ? (
                            <div className="cl-ov-box__ring">
                              <PhaseDonut {...b.phase} size={64} stroke={8} lang={lang} />
                            </div>
                          ) : <>
                            <div className={b.tone ? `cl-ov-box__val cl-ov-box__val--${b.tone}` : 'cl-ov-box__val'}>{b.value}</div>
                            {b.sub && <div className="cl-ov-box__sub">{b.sub}</div>}
                          </>}
                        </ClusterCard>
                      ))}
                    </div>
                  );
                })()}
                {/* v0.9.35 (B2/F4) — CPU + Mem area, Total/By-node toggle;
                    seri yoksa kart gizli. v0.10.1641 (operator-reported) —
                    zeroBase. v0.9.58 — drag-seçim global range'e yazar;
                    ortak 'clusters' crosshair grubu + çift-tık zoom geri-yığını. */}
                {section === 'overview' && ((cpuTrendQ.data?.series?.length ?? 0) > 0 || (memTrendQ.data?.series?.length ?? 0) > 0) && (
                  <div className="grid-2 cl-ov-charts">
                    <MetricArea title={t('clustersP.cpuUsage', lang) + clampNote} byLabel={t('clustersP.byNode', lang)}
                      subtitle={cpuByNode ? topSeriesText(cpuTrendQ.data?.series, v => `${fmtCores(v)} ${t('clusters.cores', lang)}`, lang) || undefined : undefined}
                      by={cpuByNode} onToggle={setCpuByNode} onZoom={chartZoom} onZoomReset={chartZoomReset}
                      syncKey="clusters" xRange={trendXRange} zeroBase
                      series={cpuTrendQ.data?.series} seriesName="CPU" lang={lang} />
                    <MetricArea title={t('clustersP.memUsage', lang) + clampNote} byLabel={t('clustersP.byNode', lang)}
                      subtitle={memByNode ? topSeriesText(memTrendQ.data?.series, fmtBytes, lang) || undefined : undefined}
                      by={memByNode} onToggle={setMemByNode} onZoom={chartZoom} onZoomReset={chartZoomReset}
                      syncKey="clusters" xRange={trendXRange} zeroBase
                      series={memTrendQ.data?.series} seriesName={t('clustersP.memory', lang)} unit="bytes" lang={lang} />
                  </div>
                )}
                {/* v0.9.32 (F2) — node kutucukları (aynı clusterNodes verisi) +
                    v0.9.36 (B3) açık alarmlar; ikisi yan yana (mockup). */}
                {section === 'overview' && (nodeRows.length > 0 || (alertsQ.data?.alerts?.length ?? 0) > 0) && (
                  <div className="cl-ov-row">
                    {nodeRows.length > 0 && (
                      <ClusterCard header={tf('clustersP.nodeUtil', lang, { count: nodeRows.length })} className="cl-ov-row__nodes">
                        <NodeHeatmap nodes={nodeRows} hrefOf={nodeHrefOf} />
                      </ClusterCard>
                    )}
                    {(alertsQ.data?.alerts?.length ?? 0) > 0 && (
                      <div className="cl-ov-row__alerts">
                        <AlertsPanel alerts={alertsQ.data!.alerts!} />
                      </div>
                    )}
                  </div>
                )}
                {section === 'overview' && (
                  <div className="cl-ov-closed">
                    <CollapsedSection id="cl-net" title={t('clusters.net.title', lang)} summary={t('clusters.net.summary', lang)}
                      open={overviewOpen.has('net')} onOpenChange={setOverviewSectionOpen('net')}>
                      {/* v0.9.10 — throughput grafiği: yalnız seri geldiyse
                          (node_network erişilemezse düz not). Madde 4 sweep —
                          byte birimi + drag-zoom global range'e. */}
                      {(netTrendQ.data?.trend?.length ?? 0) > 0 ? (
                        <ClusterCard header={t('clustersP.netThroughput', lang) + clampNote}>
                          {detailSummaryQ.data?.netInBps || detailSummaryQ.data?.netOutBps ? (
                            <p className="cl-ov-net">
                              {[detailSummaryQ.data.netInBps ? tf('clusters.net.in', lang, { v: fmtBps(detailSummaryQ.data.netInBps) }) : '',
                                detailSummaryQ.data.netOutBps ? tf('clusters.net.out', lang, { v: fmtBps(detailSummaryQ.data.netOutBps) }) : '']
                                .filter(Boolean).join(' · ')}
                            </p>
                          ) : null}
                          <MultiLineChart
                            series={netTrendToSeries(netTrendQ.data!.trend!)}
                            unit="bytes" onZoom={chartZoom} onZoomReset={chartZoomReset}
                            syncKey="clusters" xRange={trendXRange} zeroBase
                            height={200} />
                        </ClusterCard>
                      ) : netTrendQ.isPending ? <Spinner /> : (
                        netTrendQ.isError
                          ? <QueryErrorInline text={tf('readErr.short', lang, { name: t('clustersP.netThroughput', lang) })} onRetry={() => { void netTrendQ.refetch(); }} />
                          : <p className="cl-ov-note">{t('clusters.net.none', lang)}</p>
                      )}
                    </CollapsedSection>
                  </div>
                )}
              </>
            )}
          </>
        )}

        {nsDrawerParam && (() => {
          const [c, ns] = nsDrawerParam.split('|');
          if (!c || !ns) return null;
          return <NamespaceDrawer cluster={c} namespace={ns} range={range} onClose={closeNsDrawer}
            onZoom={chartZoom} onZoomReset={chartZoomReset} />;
        })()}
      </PageShell>
    </>
  );
}

// NamespaceDrawer — namespace'in pod başına trend grafikleri
// (v0.9.5, trend-upgrade audit T3): PodDrawer'ın aynası, panel
// multi-pod modda (top-10 seri + "Top N of M" etiketi). Yalnız
// açılınca fetch; ?tw= pencere seçicisi pod drawer'ıyla ortak.
function NamespaceDrawer({ cluster, namespace, range, onClose, onZoom, onZoomReset }: {
  cluster: string;
  namespace: string;
  range: TimeRange;
  onClose: () => void;
  // Madde 4 sweep — trend drag-zoom sayfa range'ine, çift-tık geri-yığınına.
  // v0.9.206 review-fix: opts.clearTw → ?tw= silme range ile aynı yazımda.
  onZoom?: (fromUnixSec: number, toUnixSec: number, opts?: { clearTw?: boolean }) => void;
  onZoomReset?: () => void;
}) {
  const [params, setParams] = useSearchParams();
  const lang = useLang(); // v0.10.2189
  const tw = params.get('tw') ?? '';
  const setTw = (v: string) => setParams(prev => {
    const next = new URLSearchParams(prev);
    if (v) next.set('tw', v); else next.delete('tw');
    return next;
  }, { replace: true });
  const { from, to } = useMemo(() => {
    const w = TREND_WINDOWS.find(x => x.key === tw);
    if (w && 'ns' in w && w.ns) {
      const now = Date.now() * 1e6;
      return { from: now - w.ns, to: now };
    }
    return timeRangeToNs(range);
  }, [range, tw]);

  // Clusters S5 (v0.10.2170) — ui/Drawer → coremetry/DetailSheet (Radix odak
  // yönetimi + ortak Esc yığını); ham <select> → shadcn NativeSelect. İçerik,
  // ?ns / ?tw sözleşmesi ve "yalnız açılınca fetch" aynı.
  return (
    <DetailSheet open onOpenChange={o => { if (!o) onClose(); }}
      title={<span className="mono">{namespace}</span>}
      badges={<span className="badge b-gray" title="cluster">{cluster}</span>}>
      <SheetSection title={t('clustersP.perPod', lang)}>
        <div className="cl-sheet-tools">
          <NativeSelect size="sm" className={FIELD_SURFACE} value={tw} onChange={e => setTw(e.target.value)}
            aria-label={t('clusters.trend.window', lang)}
            title={t('clusters.trend.windowTitle', lang)}>
            {TREND_WINDOWS.map(w => (
              <NativeSelectOption key={w.key} value={w.key}>{w.key ? w.label : t('clustersP.pageRange', lang)}</NativeSelectOption>
            ))}
          </NativeSelect>
        </div>
        {/* Madde 4 sweep — drawer'da zoom sayfa range'ine yazar; ?tw= yerel
            penceresi zoom'un görünmesini engellemesin diye '' (Page range)'e
            döndürülür. v0.9.206 review-fix: silme ayrı setTw('') çağrısı
            DEĞİL, range ile aynı yazım (opts.clearTw) — aynı-tick iki
            setParams'ta son yazan kazanıp tw'yi bırakıyor, drawer grafiği
            yeniden pencerelenmiyordu. Çift-tık da simetrik: tw aktifken
            sayfa yığınını görünmez poplamak yerine yerel pencereyi Page
            range'e döndürür; yığın ancak tw=''ken yürür. */}
        <ThanosTrendPanel cluster={cluster} namespace={namespace}
          fromNs={from} toNs={to}
          onZoom={onZoom ? (f, t) => onZoom(f, t, { clearTw: true }) : undefined}
          onZoomReset={onZoomReset ? () => { if (tw) { setTw(''); return; } onZoomReset(); } : undefined} />
      </SheetSection>
    </DetailSheet>
  );
}

// PodDrawer + TREND_WINDOWS v0.9.51'de pages/clusters/PodDrawer.tsx'e
// taşındı (§8 Service→Infrastructure sekmesiyle ortak).


// ResToggleHeader v0.9.49'da MetricArea'ya taşındı
// (pages/clusters/MetricArea.tsx) — §8 Service sekmesiyle ortak.

// LiveToggle (v0.9.38) v0.10.1430'da SİLİNDİ — auto-refresh global Topbar
// RefreshPicker'ında (şim yok); ?live=1 artık okunmuyor.

// PromQLList v0.9.51'de pages/clusters/PromQLList.tsx'e taşındı.

// nodeCellContent — Nodes tablosunun hücre içeriği (Clusters S6, D3; S12'de
// coremetry/DataTable renderCell'ine geçti). Kapasite yoksa CPU / Memory
// yalnız kullanılanı yazar; boş değer "—".
function nodeCellContent(r: ClusterNodeRow, col: string, lang: Lang): ReactNode {
  const dash = (v: string, title?: string) => (v ? <span title={title}>{v}</span> : <span className="cell-empty">—</span>);
  switch (col) {
    case 'node': return <HostName name={r.node} />;
    case 'role': return dash(r.role ?? ''); // rol bir kategori: nötr düz metin
    case 'status': { const st = nodeStatus(r, lang); return dash(st.word, st.title); }
    case 'pods': return dash(nodePodsText(r));
    case 'cpu':
    case 'mem': {
      const text = col === 'cpu' ? nodeCpuText(r, lang) : nodeMemText(r, lang);
      if (!text) return dash('');
      return <div className="cl-node-usage"><span>{text}</span><MiniBar pct={col === 'cpu' ? nodeCpuPct(r) : nodeMemPct(r)} /></div>;
    }
    case 'cluster': return r.cluster;
    case 'alloc': return dash(nodeAllocText(r, lang));
    case 'reqPct': return dash(nodeRequestText(r, lang));
    case 'limits': return dash(nodeLimitsText(r, lang));
    case 'netIn': return dash(r.netInBps ? fmtBps(r.netInBps) : '');
    case 'netOut': return dash(r.netOutBps ? fmtBps(r.netOutBps) : '');
    case 'versions': return dash(nodeVersionText(r), nodeVersionTitle(r));
    case 'taints': {
      // v0.10.2567 — etkiye göre renkli rozet (anahtarın kısa adı),
      // en çok iki + "+N"; rutin control-plane rol taint'i yalnız ipucunda.
      const cell = taintCell(r.taints);
      if (cell.badges.length === 0) return <span className="cell-empty" title={cell.title || undefined}>—</span>;
      return (
        <span className="cl-card__tags" title={cell.title}>
          {cell.badges.map(b => <StatusBadge key={b.raw} status={b.status} size="sm">{b.short}</StatusBadge>)}
          {cell.more > 0 && <span className="cl-status">+{cell.more}</span>}
        </span>
      );
    }
    case 'disk': return dash(nodeDiskText(r, lang), t('clusters.node.diskTitle', lang));
    case 'age': return dash(nodeAgeText(r, Date.now(), lang));
    default: return null;
  }
}

// podHeaderLabel — v0.10.2622: "Hazır olma süresi" başlığı arayüz dilinde,
// tanım + restart sınırı başlığın ipucunda (açıklama cümlesi yok).
function podHeaderLabel(c: ColumnDef<ClusterPodRow>, lang: Lang): ReactNode {
  if (c.id === 'cpuCores' || c.id === 'memBytes') return <span title={t('clusters.pod.limitTip', lang)}>{c.label}</span>;
  if (c.id !== 'readyTime') return c.label;
  return <span title={t('clusters.pod.readyTimeTip', lang)}>{t('clusters.pod.readyTime', lang)}</span>;
}

// podCellContent — Pods sekmesinin hücre içeriği (Clusters S12, §4). Durum düz
// sözcük (namespace detayıyla aynı sözlük), restart nedeniyle ("7 · bellek
// bitti"); % hücresinin istek ekseni ipucunda (v0.8.580).
function podCellContent(r: ClusterPodRow, col: string, range: TimeRange, lang: Lang): ReactNode {
  switch (col) {
    case 'pod': return <MiddleEllipsis text={r.pod} />;
    case 'namespace': return r.namespace;
    case 'service': return r.service
      ? <EntityLink to={{ kind: 'service', name: r.service, opts: { range } }}>{r.service}</EntityLink>
      : <span className="cell-empty" title={t('clusters.pod.noSvc', lang)}>—</span>;
    case 'phase': return podStatusText(r, lang) || <span className="cell-empty">—</span>;
    case 'ready': return podReadyText(r) || <span className="cell-empty" title={t('clusters.pod.readyNsOnly', lang)}>—</span>;
    case 'readyTime': return podReadyTimeText(r.readySeconds, lang) || <span className="cell-empty" title={t('clusters.pod.readyTimeUnknown', lang)}>—</span>;
    case 'cpuCores': return <UsageWithPct value={podCpuText(r.cpuCores, lang)} pct={limitPct(r.cpuPct, lang)} tone={pctTone(r.cpuPct)} title={pctTitle('CPU', lang, r.cpuPct, r.cpuPctOfReq)} />;
    case 'memBytes': return <UsageWithPct value={podMemText(r.memBytes)} pct={limitPct(r.memPct, lang)} tone={pctTone(r.memPct)} title={pctTitle(t('clustersP.memory', lang), lang, r.memPct, r.memPctOfReq)} />;
    case 'cpuPct': return <span title={pctTitle('CPU', lang, r.cpuPct, r.cpuPctOfReq)}>{r.cpuPct ? fmtPctLang(Math.round(r.cpuPct), lang) : '—'}</span>;
    case 'memPct': return <span title={pctTitle(t('clustersP.memory', lang), lang, r.memPct, r.memPctOfReq)}>{r.memPct ? fmtPctLang(Math.round(r.memPct), lang) : '—'}</span>;
    case 'restarts': return r.restartsUnknown
      ? <span title={t('clusters.pod.restartUnknown', lang)}>—</span>
      : <span title={r.lastTermReason ? tf('clusters.pod.lastTerm', lang, { reason: r.lastTermReason }) : undefined}>{podRestartText(r, lang)}</span>;
    case 'cluster': return r.cluster;
    case 'netIn': return r.netInBps ? fmtBps(r.netInBps) : '—';
    case 'netOut': return r.netOutBps ? fmtBps(r.netOutBps) : '—';
    case 'limits': {
      const cpu = r.cpuLimitCores || r.cpuRequestCores ? `CPU ${r.cpuLimitCores ? fmtCores(r.cpuLimitCores) : '—'} / ${r.cpuRequestCores ? fmtCores(r.cpuRequestCores) : '—'}` : '';
      const mem = r.memLimitBytes || r.memRequestBytes ? `${t('clustersP.mem', lang)} ${r.memLimitBytes ? fmtBytes(r.memLimitBytes) : '—'} / ${r.memRequestBytes ? fmtBytes(r.memRequestBytes) : '—'}` : '';
      return [cpu, mem].filter(Boolean).join(' · ') || <span className="cell-empty">—</span>;
    }
    default: return null;
  }
}

// podPhaseBadge v0.9.51'de thresholds.ts'e taşındı.

// ServiceRuntimeSection — v0.10.1206: eski Pods sekmesinin runtime bölümü
// (OTel dil-runtime heap/GC/threads + JVM heap bandı; aile yoksa pod başına
// Thanos kaynak grafikleri). v0.10.2436 (operatör onayı 2026-11-21): Infra
// sekmesinden Service › Metrics sekmesinin İLK bölümüne taşındı; Infra'da
// yalnız "Runtime → Metrics" bağlantısı kaldı. Thanos pod envanteri
// (useServicePods) yalnız genel kaynak grafikleri gerektiğinde okunur.
//
// 2026-11-21 (operatör: ".NET servis JVM metrikleri göstermemeli") — aile TEK
// tespitten (runtimeFamily.useRuntimeFamily: dil → runtime adı → sunucu metrik
// kataloğu). JVM yüzeyleri (heap kartları, heap bandı) yalnız JVM'de; .NET'te
// DotnetRuntimePanel (lazy); Node / Python / bilinmeyen → genel pod kaynak
// grafikleri.
import { lazy, Suspense, useMemo } from 'react';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { Spinner } from '@/components/Spinner';
import { useT, useLang, tf, t } from '@/lib/i18n';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { Button } from '@/components/shadcn/button';
import { RuntimeCharts } from './RuntimeCharts';
import { RuntimeFocusProvider, useFocusTick, useRuntimeFocus } from './runtimePodFocus';
import { podName, shortPod } from './podLines';
import { HeapBaselineCard } from './HeapBaselineCard'; // v0.10.887 — paritesi #4 dilim 1
import { PodResourceCharts } from './PodResourceCharts';
import { useRuntimeFamily, useRuntimeProfile, useRuntimeScope, type RuntimeFamily } from './runtimeFamily';
import { useServicePods } from './useServicePods';
import { timeRangeToNs } from '@/lib/utils';
import type { TimeRange } from '@/lib/types';
import { QueryErrorInline } from '@/components/QueryError';
import { unreadParts } from '@/lib/unreadParts';

const DotnetRuntimePanel = lazy(() => import('./DotnetRuntimePanel'));
// Ortak süreç sinyalleri (dosya tanıtıcısı / HttpClient / Kafka) JVM / Go /
// Node / bilinmeyen serviste de — aynı lazy chunk'tan yalnız liste.
const RuntimeSignalList = lazy(() => import('./DotnetRuntimePanel').then(m => ({ default: m.RuntimeSignalList })));

// Follow-up 2026-11-21 — giden çağrılar · hedefe göre (VM client histogramı; lazy).
const DownstreamTargetsTable = lazy(() => import('./DownstreamTargetsTable'));
// Follow-up 2026-11-21 — HikariCP havuz kartları (varlık pod'larıyla; lazy).
const RuntimePoolCards = lazy(() => import('./RuntimePoolCards'));

const FAMILY_LABEL: Record<RuntimeFamily, string> = { jvm: 'JVM', dotnet: '.NET', go: 'Go', nodejs: 'Node.js', python: 'Python' };

/** Go runtimesig/common.go ortak sinyalleri — "runtime'ın KENDİ ailesi var mı" sayımına girmez. */
const COMMON_SIGNALS = new Set(['fd_open', 'fd_max', 'http_pending', 'http_leased', 'http_pool_max',
  'kafka_waiting_threads', 'kafka_requests_in_flight', 'kafka_buffer_exhausted', 'kafka_records_lag_max',
  // Follow-up 2026-11-21 — HikariCP (pod kapsamlı, runtimesig/hikari.go).
  'db_pool_active', 'db_pool_max', 'db_pool_pending', 'db_acquire_sum', 'db_acquire_count']);

/** SAF — profilde HikariCP havuz sinyali var mı (kartlar yalnız o zaman yüklenir). */
export function hasDBPool(signals: { signal: string; podScoped?: boolean }[] | undefined): boolean {
  return (signals ?? []).some(s => s.podScoped && s.signal.startsWith('db_pool'));
}

/** SAF — profil runtime'ın kendi metrik ailesini taşıyor mu (ortak süreç sinyalleri hariç). */
export function hasOwnRuntimeMetrics(signals: { signal: string }[] | undefined): boolean {
  return (signals ?? []).some(s => !COMMON_SIGNALS.has(s.signal));
}

/** v0.10.2490 (operatör: "metrikler vardı, yok olmuş") — ailenin beklenen
 *  metrik adları; boş durum yardım balonu söyler. .NET kendi panelinde
 *  (rt.dotnet.none), Node.js'in aileye özgü yüzeyi yok. */
export const EXPECTED_RUNTIME_METRICS: Partial<Record<RuntimeFamily, string>> = {
  jvm: 'jvm.memory.used · jvm.memory.limit · jvm.gc.duration · jvm.thread.count (OTel Java agent 2.x)',
  go: 'process.runtime.go.mem.heap_inuse · process.runtime.go.gc.pause_ns · process.runtime.go.goroutines | go.memory.used · go.goroutine.count',
  python: 'process.runtime.cpython.* | cpython.gc.collections (opentelemetry-instrumentation-system-metrics)',
};

/** SAF — aile biliniyor ama kendi runtime metriği gelmiyor mu (boş durum satırı). */
export function runtimeMetricsMissing(family: RuntimeFamily | null, profileLoaded: boolean, signals: { signal: string }[] | undefined): boolean {
  return !!family && !!EXPECTED_RUNTIME_METRICS[family] && profileLoaded && !hasOwnRuntimeMetrics(signals);
}

/** SAF — ailenin runtime yüzeyleri (test pini: .NET'te JVM yok, tersi de). ownMetrics: Go / Python'un kendi ailesi. */
export function runtimeSurfaces(family: RuntimeFamily | null, ownMetrics = true): { jvmCharts: boolean; heapBand: boolean; dotnet: boolean; goCharts: boolean; python: boolean; podResources: boolean } {
  return {
    jvmCharts: family === 'jvm',
    heapBand: family === 'jvm',
    dotnet: family === 'dotnet',
    goCharts: family === 'go' && ownMetrics,
    python: family === 'python' && ownMetrics,
    podResources: family === null || family === 'nodejs' || ((family === 'go' || family === 'python') && !ownMetrics),
  };
}

// Genel kaynak grafikleri (Thanos pod başına) — Thanos cluster taraması
// yalnız bu yedek yol çizilirken (runtime ailesi yokken) yapılır.
function PodResourcesFallback({ service, range, onZoom, onZoomReset }: {
  service: string;
  range: TimeRange;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}) {
  const th = useServicePods(service, range);
  return (
    <PodResourceCharts service={service} cluster={th.clustersWithPods[0] ?? ''}
      ns={th.effNs} deploy={th.effDeploy} cFrom={th.cFrom} cTo={th.cTo} clamped={th.clamped}
      onZoom={onZoom} onZoomReset={onZoomReset} />
  );
}

interface SectionProps {
  /** Kart başlığı; verilmezse bölüm başlığı ("Runtime"). */
  title?: string;
  service: string;
  range: TimeRange;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}

export function ServiceRuntimeSection(props: SectionProps) {
  return <RuntimeFocusProvider><RuntimeSectionBody {...props} /></RuntimeFocusProvider>;
}

/** Sabitlenen pod: bölüm başlığının sağında adı ve "Bırak". */
function PinnedPod() {
  const lang = useLang();
  const { focus, pinned, unpin } = useRuntimeFocus();
  useFocusTick(focus);
  if (!pinned) return null;
  const pod = podName(pinned);
  return (
    <span className="rtp-pinned" data-testid="rt-pinned" title={pinned.replace('@', ' · ')}>
      {tf(focus.pinnedMissing() ? 'rt.pl.pinnedGone' : 'rt.pl.pinned', lang, { p: shortPod(pod) })}
      <Button variant="outline" size="xs" onClick={unpin}>{t('rt.pl.unpin', lang)}</Button>
    </span>
  );
}

function RuntimeSectionBody({ title, service, range, onZoom, onZoomReset }: SectionProps) {
  const tr = useT();
  const lang = useLang();
  // Sayfanın çözülmüş penceresi (unix ns) — RQ anahtarları hizalı; bare JSX'te değil.
  const th = useMemo(() => timeRangeToNs(range), [range]);
  const { family, pending: famPending, language, unread: famUnread } = useRuntimeFamily(service);
  // Profil (sunucu 60 s önbellekli, panel aynı RQ anahtarını okur): .NET kuşağı
  // rozeti, Go / Python'un kendi ailesi var mı, ortak süreç sinyalleri.
  const profQ = useRuntimeProfile(service, !famPending);
  const needOwn = family === 'go' || family === 'python';
  const ownMetrics = !needOwn || hasOwnRuntimeMetrics(profQ.data?.profile?.signals);
  const surf = runtimeSurfaces(family, ownMetrics);
  const pending = famPending || (needOwn && profQ.isPending);
  const gen = profQ.data?.profile?.dotnetGen;
  const genName = gen === 'semconv' ? 'dotnet.*' : gen === 'instrumentation' ? 'process.runtime.dotnet.*' : tr('rt.gen.mixed');
  const sigs = profQ.data?.signals ?? [];
  const panelRuntime = surf.dotnet ? 'dotnet' : surf.python ? 'python' : null;
  // Follow-up 2026-11-21 — Topbar ortam / küme kapsamı: sunucu profil metriğiyle
  // çözer (cluster → ortam varlık haritası dahil); grafikler kapsam gelene
  // kadar beklemez yalnız kapsam istenmişse (kapsamsız → kapsamlı titreme yok).
  const scope = useRuntimeScope();
  const scopeReady = !(scope.env || scope.cluster) || !profQ.isPending;
  const scopeNote = profQ.data?.scopeNote;
  const missing = !famPending && runtimeMetricsMissing(family, !!profQ.data, profQ.data?.profile?.signals);
  const runtimeGrid = (surf.jvmCharts || surf.goCharts) && scopeReady;
  const heapBand = <HeapBaselineCard service={service} from={th.from} to={th.to} onZoom={onZoom} onZoomReset={onZoomReset} />;
  const poolCards = hasDBPool(profQ.data?.profile?.signals) ? (
    <Suspense fallback={null}>
      <RuntimePoolCards service={service} from={th.from} to={th.to} onZoom={onZoom} onZoomReset={onZoomReset} />
    </Suspense>
  ) : undefined;
  const unread = unreadParts([[t('svc.unread.runtime', lang), famUnread ?? profQ]], lang);
  const source = (
    <>
      {family && <span className="cell-muted">{FAMILY_LABEL[family]}</span>}
      <HelpTip testId="rt-source" text={[
        panelRuntime ? 'OTel runtime · VM / metric_points' : 'OTel · metric_points',
        language, surf.dotnet && gen ? `${genName} (${tr('rt.gen.hint')})` : '',
        t('ui.t.sourceSectionOtelRuntime', lang),
      ].filter(Boolean).join(' · ')} />
    </>
  );
  return (
    <>
      {title
        ? <h2 id="runtime-sec" className="trio-card__h">{title}<span style={{ display: 'inline-flex', alignItems: 'center', gap: 'var(--sp-2)', fontWeight: 400, fontSize: 'var(--fs-sm)' }}>{source}</span><span className="trio-card__r"><PinnedPod /></span></h2>
        : <SectionHead id="runtime-sec" title="Runtime" badges={source} actions={<PinnedPod />} />}
      {unread && <QueryErrorInline {...unread} />}
      {scopeNote && <div className="kc-line" data-testid="rt-scope-note">◌ {scopeNote}</div>}
      {missing && family && (
        <div className="kc-line" data-testid="rt-missing">
          ◌ {tf('rt.missing', lang, { family: FAMILY_LABEL[family] })}
          <HelpTip text={tf('rt.missing.tip', lang, { names: EXPECTED_RUNTIME_METRICS[family] ?? '' })} />
        </div>
      )}
      {!panelRuntime && sigs.length > 0 && profQ.data && (
        <Suspense fallback={null}>
          <RuntimeSignalList signals={sigs} mode={profQ.data.mode} />
        </Suspense>
      )}
      {/* Heap bandı heap kartının yanında, havuz kartları düz metriklerden önce: tek ızgara. */}
      {runtimeGrid && (
        <RuntimeCharts service={service} family={family} from={th.from} to={th.to} onZoom={onZoom} onZoomReset={onZoomReset} hideHeader
          scopeFilters={profQ.data?.scopeFilters} alerts={profQ.data?.runtimeAlerts}
          afterHeap={surf.heapBand ? heapBand : undefined} beforeFlat={poolCards} />
      )}
      {/* v0.10.887 (paritesi #4 dilim 1, Onay 2026-09-23) — yalnız JVM: heap-after-GC pod
          başına adaptif bant; problem açmaz; JVM pod / metrik yoksa kart yok. */}
      {surf.heapBand && !runtimeGrid && <div className="rt-grid">{heapBand}</div>}
      {panelRuntime && (
        <Suspense fallback={<Spinner />}>
          <DotnetRuntimePanel service={service} runtime={panelRuntime} from={th.from} to={th.to} onZoom={onZoom} onZoomReset={onZoomReset} />
        </Suspense>
      )}
      {poolCards && !runtimeGrid && <div className="rt-grid">{poolCards}</div>}
      <Suspense fallback={null}>
        <DownstreamTargetsTable service={service} from={th.from} to={th.to} env={scope.env} cluster={scope.cluster} />
      </Suspense>
      {!pending && surf.podResources && !missing && !unread && (
        <div className="kc-line" title={t('ui.t.languageRuntimeHasNo', lang)}>
          ◌ {tr('rt.generic')}{family ? ` (${FAMILY_LABEL[family]})` : language ? ` (${language})` : ''}
        </div>
      )}

      {/* v0.9.546 — dil-runtime ailesi grafik taşımıyorsa pod başına CPU/bellek/ağ
          (Thanos deploy-trend byPod). Aile VARSA çizilmez — iki kaynak yan
          yana aynı şeyi göstermesin. */}
      {!pending && surf.podResources && (
        <PodResourcesFallback service={service} range={range} onZoom={onZoom} onZoomReset={onZoomReset} />
      )}
    </>
  );
}

// Service.tsx Metrics sekmesi lazy yükler (uPlot / CorePanel zinciri ilk JS'e girmez).
export default ServiceRuntimeSection;

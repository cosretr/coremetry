// PodRuntimeSection — 2026-11-21 (operatör: "pod OOM / restart heap büyümesine
// karşı okunabilsin"). Pod sayfasında, pod'un CPU / bellek / restart
// metriklerinin yanında runtime sinyalleri: servisin runtime profili
// (/runtime-signals, sunucu 60 s önbellek) — sinyal satırları YALNIZ varlık
// katmanının bu pod'a çözdüğü sinyaller (podEntity; ad eşlemesi yok) +
// profilden çözülen metriklerin bu pod'a süzülmüş grafikleri (GC payı, heap,
// thread-pool kuyruğu, HTTP havuzu bekleyen, working set / RSS).
// LAZY: Pod.tsx kapalı bölüm açılınca yükler.
//
// v0.10.2529 (operatör: "service overview'daki VictoriaMetrics grafikleri
// gibi … tek sırada iki grafik") — grafikler Service › Overview metrik
// panelleriyle AYNI primitif: CorePanelMulti (lazy; birim farkında eksen ve
// ipucu, Series listesi Last / Min / Max / Avg, ⋯ menüsü, sürükle-yakınlaş).
// Kart başlığı kısa ad + son değer (lib/format) + kaynak rozeti; bayt IEC
// (MiB / GiB), yüzde CorePanel'in tick hassasiyetiyle. Kartlar iki kolonlu
// ızgarada (.ov-grid.dtl-cols; dar ekranda tek kolon).
import { lazy, Suspense, useMemo } from 'react';
import { useQueries } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { t, useLang, useT } from '@/lib/i18n';
import { panelMaxDataPoints } from '@/lib/chartStep';
import { msSyncKey } from '@/lib/chart/syncNamespace';
import { Spinner } from '@/components/Spinner';
import type { SpanMetricSeries, TimeRange } from '@/lib/types';
import { useMetricsExpand } from '@/components/chart/useMetricsExpand'; // v0.10.2490 — grafiğe tık → Metrics
import { useRuntimeProfile } from '@/pages/service/runtimeFamily';
import { RuntimeSignalList } from '@/pages/service/DotnetRuntimePanel';
import { runtimeSourceBadge, runtimeSourceTip } from '@/pages/service/runtimeSource';
// v0.10.2516 — kart listesi, sorgu ve Metrics bağlantısı SAF ortak modülde
// (Trace › Metrics seçili pod paneli de podRuntimeQuery'yi kullanır).
import { podRuntimeCards, podRuntimeHead, podRuntimeItems, podRuntimeLink, podRuntimeQuery } from './podRuntimeCards';
import { QueryErrorInline } from '@/components/QueryError';
import { unreadParts } from '@/lib/unreadParts';

const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

export default function PodRuntimeSection({ service, pod, from, to, range, rangeParam, onZoom, onZoomReset }: {
  service: string; pod: string; from: number; to: number;
  /** v0.10.2490 — Metrics bağlantısı için sayfa aralığı. */
  range: TimeRange; rangeParam?: string | null;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}) {
  const tr = useT();
  const lang = useLang();
  const expand = useMetricsExpand({ service, range, rangeParam });
  const expandPodScoped = useMetricsExpand({ service: '', range, rangeParam }); // seri service_name taşımaz
  const profQ = useRuntimeProfile(service, !!service && !!pod);
  const cards = useMemo(() => podRuntimeCards(profQ.data?.profile?.signals ?? []), [profQ.data]);
  const xRange = useMemo(() => ({ from: from / 1e9, to: to / 1e9 }), [from, to]);
  // Pod kimliği metrikte host.name (prod VM: host_name = pod adı) — UI POD_GROUP'un
  // ikinci anahtarı; k8s.pod.name yalnız collector k8sattributes ile gelir.
  const queries = useQueries({
    queries: cards.map(c => ({
      queryKey: ['pod-runtime-metric', service, pod, c.res.metric, from, to],
      queryFn: () => api.metricQuery(podRuntimeQuery(c.res, { service, pods: [pod], from, to, maxDataPoints: panelMaxDataPoints(2) }))
        .then(r => r ?? []),
      staleTime: 60_000,
    })),
  });
  if (!service) return <div className="pod-cap">{tr('rt.pod.noService')}</div>;
  if (profQ.isPending) return <Spinner />;
  const unread = unreadParts([[t('svc.unread.runtime', lang), profQ]], lang);
  if (unread && !profQ.data) return <QueryErrorInline {...unread} />;
  const sigs = (profQ.data?.signals ?? []).filter(s => s.podEntity?.pod === pod);
  return (
    <div className="rt-cards" data-testid="pod-runtime">
      {profQ.data && <RuntimeSignalList signals={sigs} mode={profQ.data.mode} />}
      {cards.length === 0 && <div className="pod-cap">{tr('rt.pod.none')}</div>}
      {cards.length > 0 && (
        <div className="ov-grid dtl-cols" data-testid="pod-rt-grid">
          {cards.map((c, i) => {
            const q = queries[i];
            const data = (q?.data ?? []) as SpanMetricSeries[];
            const title = tr(c.titleKey);
            const items = podRuntimeItems(data, c, title);
            const head = podRuntimeHead(items, c.unit, lang);
            const srcTip = runtimeSourceTip([c.res.metric], tr('rt.src.tip'));
            return (
              <div key={c.signal} className="card" data-testid={`pod-rt-${c.signal}`}>
                <div className="ov-card-h">
                  <h3 title={`${srcTip} · host.name = ${pod}`}>
                    {title}{head && <> <span className="cell-strong" data-testid="pod-rt-value">{head}</span></>}
                  </h3>
                  <span className="badge b-gray" title={srcTip}>{runtimeSourceBadge([c.res.metric], '').label}</span>
                </div>
                <div className="ov-card-b rt-card-b">
                  <Suspense fallback={<div className="rt-slot"><Spinner /></div>}>
                    <CorePanelMultiLazy title="" ariaLabel={title} storageKey={`pod-rt-${c.signal}`} height={200}
                      unit={c.unit} items={items} xRange={xRange} syncKey={msSyncKey(`podrt:${pod}`)} onZoom={onZoom} onZoomReset={onZoomReset}
                      loading={!!q?.isPending}
                      error={q?.isError ? tr('rt.err') : undefined}
                      emptyReason={!q?.isPending && !q?.isError && items.length === 0 ? tr('rt.noData') : undefined}
                      queryText={`${c.res.metric} · host.name = ${pod}`}
                      onExpandClick={(c.res.podScoped ? expandPodScoped : expand)(podRuntimeLink(c.res, pod))} />
                  </Suspense>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

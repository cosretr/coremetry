// PodRuntimeSection — 2026-11-21 (operatör: "pod OOM / restart heap büyümesine
// karşı okunabilsin"). Pod sayfasında, pod'un CPU / bellek / restart
// metriklerinin yanında runtime sinyalleri: servisin runtime profili
// (/runtime-signals, sunucu 60 s önbellek) — sinyal satırları YALNIZ varlık
// katmanının bu pod'a çözdüğü sinyaller (podEntity; ad eşlemesi yok) +
// profilden çözülen metriklerin bu pod'a süzülmüş grafikleri (GC payı, heap,
// thread-pool kuyruğu, HTTP havuzu bekleyen, working set / RSS).
// LAZY: Pod.tsx kapalı bölüm açılınca yükler.
import { useMemo } from 'react';
import { useQueries } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { useT } from '@/lib/i18n';
import { panelMaxDataPoints } from '@/lib/chartStep';
import { Spinner } from '@/components/Spinner';
import { TimeSeriesPanel } from '@/components/viz/TimeSeriesPanel';
import type { SpanMetricSeries, TimeRange } from '@/lib/types';
import { useMetricsExpand } from '@/components/chart/useMetricsExpand'; // v0.10.2490 — grafiğe tık → Metrics
import { useRuntimeProfile } from '@/pages/service/runtimeFamily';
import { RuntimeSignalList } from '@/pages/service/DotnetRuntimePanel';
import { runtimeSourceBadge, runtimeSourceTip } from '@/pages/service/runtimeSource';
// v0.10.2516 — kart listesi, sorgu ve Metrics bağlantısı SAF ortak modülde
// (Trace › Metrics seçili pod paneli de aynısını kullanır).
import { podRuntimeCards, podRuntimeLink, podRuntimeQuery, podRuntimeSeries } from './podRuntimeCards';

export default function PodRuntimeSection({ service, pod, from, to, range, rangeParam }: {
  service: string; pod: string; from: number; to: number;
  /** v0.10.2490 — Metrics bağlantısı için sayfa aralığı. */
  range: TimeRange; rangeParam?: string | null;
}) {
  const tr = useT();
  const expand = useMetricsExpand({ service, range, rangeParam });
  const expandPodScoped = useMetricsExpand({ service: '', range, rangeParam }); // seri service_name taşımaz
  const profQ = useRuntimeProfile(service, !!service && !!pod);
  const cards = useMemo(() => podRuntimeCards(profQ.data?.profile?.signals ?? []), [profQ.data]);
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
  const sigs = (profQ.data?.signals ?? []).filter(s => s.podEntity?.pod === pod);
  return (
    <div className="rt-cards" data-testid="pod-runtime">
      {profQ.data && <RuntimeSignalList signals={sigs} mode={profQ.data.mode} />}
      {cards.length === 0 && <div className="pod-cap">{tr('rt.pod.none')}</div>}
      {cards.map((c, i) => {
        const data = (queries[i]?.data ?? []) as SpanMetricSeries[];
        const series = podRuntimeSeries(data, c, tr(c.titleKey));
        return (
          <div key={c.signal} className="card" data-testid={`pod-rt-${c.signal}`}>
            <div className="ov-card-h"><h3 title={`${runtimeSourceTip([c.res.metric], tr('rt.src.tip'))} · host.name = ${pod}`}>{tr(c.titleKey)}</h3>
              <span className="badge b-gray" title={runtimeSourceTip([c.res.metric], tr('rt.src.tip'))}>{runtimeSourceBadge([c.res.metric], '').label}</span></div>
            <div className="ov-card-b rt-card-b">
              {queries[i]?.isPending ? <div className="rt-slot"><Spinner /></div>
                : series.length === 0 ? <div className="rt-slot rt-slot--empty">{tr('rt.noData')}</div>
                : <TimeSeriesPanel series={series} height={180} mode="line" syncKey={`podrt:${pod}`} smooth
                    onExpandClick={(c.res.podScoped ? expandPodScoped : expand)(podRuntimeLink(c.res, pod))} />}
            </div>
          </div>
        );
      })}
    </div>
  );
}

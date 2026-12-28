// TracesHeatmap — /traces üst kartının üçüncü görünümü (sade tema dilim 5, karar 9a): giriş
// span'lerinin süre dağılımı. Ham span okuyan PAHALI uç: yalnız sekme seçiliyken bağlanır, yoklama
// yok, sunucu önbelleği 30 sn. 1 saatten uzun aralıkta sunucu örnekler (heatmapSampleN).
import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { LatencyHeatmap } from '@/components/LatencyHeatmap';
import { Empty, Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { clusterRuleParam } from '@/lib/clusterRule';
import { t, tf, useLang } from '@/lib/i18n';
import type { FilterExpr } from '@/lib/types';
import type { TracesBasic } from './filterDraft';
import { heatmapColumns, tracesHeatmapQuery } from './heatmapQuery';

export default function TracesHeatmapTab({ basic, chips, env, cluster, grouped, range, onOpenTrace, onBrush }: {
  basic: TracesBasic; chips: readonly FilterExpr[]; env?: string; cluster?: string; grouped: boolean;
  range: { from: number; to: number };
  onOpenTrace: (traceId: string) => void;
  /** Kutu seçimi zamanı daraltır (ms), Volume ve Latency ile aynı el hareketi. */
  onBrush: (fromMs: number, toMs: number) => void;
}) {
  const lang = useLang();
  const { filters, unapplied } = useMemo(() => tracesHeatmapQuery({ basic, chips, env, cluster, grouped }), [basic, chips, env, cluster, grouped]);
  const sig = JSON.stringify(filters);
  const buckets = heatmapColumns(range.from, range.to);
  const q = useQuery({
    queryKey: ['traces', 'heatmap', range.from, range.to, buckets, sig],
    queryFn: ({ signal }) => api.spanHeatmap({ from: range.from, to: range.to, buckets, filters: sig, clusterRule: clusterRuleParam(sig) }, signal),
    staleTime: 30_000,
    retry: false,
  });
  const empty = !q.data || q.data.times.length === 0 || q.data.maxCount === 0;
  return (
    <div data-testid="traces-heatmap">
      {q.isPending ? <Spinner /> : q.isError || empty
        ? <Empty compact icon={null} title={t(q.isError ? 'tracesP.heat.err' : 'tracesP.heat.empty', lang)} />
        : (
          <LatencyHeatmap data={q.data} height={168}
            onCellClick={c => { if (c.exemplarTraceId) onOpenTrace(c.exemplarTraceId); }}
            onBoxSelect={b => onBrush(b.timeFromNs / 1e6, b.timeToNs / 1e6)} />
        )}
      {unapplied.length > 0 && <div className="trl-heat-note cell-warn">{tf('tracesP.heat.unapplied', lang, { list: unapplied.map(u => t(`tracesP.heat.un.${u}`, lang)).join(', ') })}</div>}
    </div>
  );
}

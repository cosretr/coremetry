// TraceRuntimeCharts — v0.10.2516 — seçili pod panelinin ilk bloğu: pod'un
// runtime grafikleri, sekmenin penceresinde (operatör 2026-11-30: "birkaç
// tane yeter: heap, JVM, datasource"). EN ÇOK ÜÇ grafik, tek satırda, bu
// sırayla: Heap · GC · DB havuzu; sinyali çözülmeyen grafik hiç çizilmez
// (boş yuva yok). Sade: kısa başlık + trace anındaki değer, çizgi, trace
// bandı, limit / max tek sessiz referans çizgisi; lejant yok; kaynak (ev
// etiketi) ve metrik adı yalnız başlık ipucunda.
// Çizim altındaki Bellek / CPU grafikleriyle AYNI motor ve iskelet
// (CorePanelMulti, lazy; TracePodCharts emsali) — panelde iki görünüm olmasın.
// Satır sonunda tek sessiz bağlantı: pod sayfası (geri kalan runtime
// grafikleri orada, aynı pencere).
import { lazy, Suspense } from 'react';
import { Link } from 'react-router';
import { Skeleton } from '@/components/Skeleton';
import { msSyncKey } from '@/lib/chart/syncNamespace';
import { useThemeTick } from '@/lib/useThemeTick';
import { t as tl, useLang } from '@/lib/i18n';
import { RUNTIME_SOURCE_LABEL } from '@/pages/service/runtimeSource';
import { rtCellText, rtStateTip, type RtCell } from './traceRuntime';
import type { RtChart } from './useTraceRuntime';
import type { ChartItem } from './tracePodPanelModel';

const CoreMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

const TITLE: Record<RtCell, string> = { heap: 'trm.col.heap', gc: 'trm.col.gc', db: 'trm.col.db' };
// GC payı oran (0..1) → 'percent' 0..100; heap bayt; havuz adet.
const UNIT: Record<RtCell, { k: number; unit: string }> = {
  heap: { k: 1, unit: 'bytes' }, gc: { k: 100, unit: 'percent' }, db: { k: 1, unit: 'short' },
};

export function TraceRuntimeCharts({ charts, pending, height, xRange, traceStartNs, traceEndNs, syncKey, podHref }: {
  charts: RtChart[];
  pending: boolean;
  height: number;
  xRange: { from: number; to: number };
  traceStartNs: number;
  traceEndNs: number;
  syncKey: string;
  podHref: string | null;
}) {
  useThemeTick();
  const lang = useLang();
  if (pending) return <div className="tpp-chart-row" data-rt="pending"><div className="tpp-chart"><Skeleton height={height} /></div></div>;
  if (charts.length === 0) return null;
  const fromSec = traceStartNs / 1e9;
  const regions = [{ fromSec, toSec: Math.max(traceEndNs / 1e9, fromSec + 1), endSec: traceEndNs / 1e9, color: 'var(--accent2)', label: 'trace' }];
  return (
    <div data-rt="charts">
      <div className="tpp-chart-row">
        {charts.map(c => {
          const u = UNIT[c.id];
          const title = tl(TITLE[c.id], lang);
          const jmx = c.cell.kind === 'ok' && c.cell.source === 'jmx';
          const items: ChartItem[] = c.lines.map(l => {
            const name = jmx ? l.label : l.label === 'pending' ? tl('trm.line.pending', lang) : title;
            return {
              name, role: 'data',
              series: [{ groupKey: [name], points: l.series.times.map((tm, i) => ({ time: tm, value: l.series.values[i] == null ? NaN : (l.series.values[i] as number) * u.k })) }],
            };
          });
          const thresholds = c.ref != null && c.ref > 0
            ? [{ value: c.ref * u.k, label: tl(c.id === 'heap' ? 'trm.ref.limit' : 'trm.ref.max', lang), color: 'var(--text3)' }]
            : [];
          const head = c.cell.kind === 'ok' ? rtCellText(c.id, c.cell, lang) : { text: '—', tip: rtStateTip(c.cell, lang) };
          const src = c.cell.kind === 'ok' ? RUNTIME_SOURCE_LABEL[c.cell.source] : '';
          const tip = [head.tip, src && !head.tip.includes(src) ? src : '', c.metrics.join(', ')].filter(Boolean).join(' · ');
          const lvl = c.cell.kind === 'ok' ? c.cell.level : 'none';
          return (
            <div key={c.id} className="tpp-chart" data-chart={`rt-${c.id}`} role="group" aria-label={title}>
              <div className="tpp-sec-title">
                <span className="tpp-chart-head" title={tip}>
                  <span>{title}</span>{' '}
                  <span className={lvl === 'err' ? 'cell-err cell-strong' : lvl === 'warn' ? 'cell-warn cell-strong' : 'cell-strong'}>{head.text}</span>
                </span>
              </div>
              <Suspense fallback={<Skeleton height={height} />}>
                <CoreMultiLazy title="" storageKey={`trace-pod-rt-${c.id}`} height={height} unit={u.unit} viz="line" plain
                  items={items} regions={regions} thresholds={thresholds} xRange={xRange} syncKey={msSyncKey(syncKey)}
                  hideLegend zeroBase emptyReason={items.length === 0 ? tl('rt.noData', lang) : undefined} />
              </Suspense>
            </div>
          );
        })}
      </div>
      {podHref && <div className="tpp-rt-more"><Link to={podHref}>{tl('trm.more', lang)}</Link></div>}
    </div>
  );
}

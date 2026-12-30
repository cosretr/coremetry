// PodLinesCard — Service › Metrics pod kartı (2026-12-30, onaylı mockup legacy-grafik-trace
// "Öneri"). Bütün pod'lar soluk, en yüksek üçü renkli, ortanca kalın. İmlecin bulduğu pod'un
// adı, cluster'ı, saati ve değeri kart başlığında okunur; aynı pod öteki kartlarda da öne
// çıkar, tık sabitler. Motor CorePanelMulti: sürükle-yakınlaş, çift-tık geri, tam ekran, CSV,
// sorgu, Shift+tık kutu sabitleme aynen onda.
import './podLines.css';
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Button } from '@/components/shadcn/button';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { Spinner } from '@/components/Spinner';
import { resolveVar } from '@/lib/chart/resolveVar';
import { seriesPalette } from '@/lib/chartFmt';
import { clock } from '@/lib/format/time';
import { tf, useLang, useT } from '@/lib/i18n';
import { useThemeTick } from '@/lib/useThemeTick';
import { msSyncKey } from '@/lib/chart/syncNamespace';
import type { ChartThreshold, ChartTimeRegion } from '@/lib/chart/overlays';
import type { PanelMenuAction } from '@/lib/chart/panelMenu';
import type { CorePanelMultiItem } from '@/components/chart/corePanelEntry';
import type { SpanMetricSeries } from '@/lib/types';
import { attachPodPlot, type PodPlot, type PodPlotView } from './podPlotLayer';
import { MEDIAN_COLOR, REST_COLOR, TOP_PODS, runtimeValue, keyOfSeries, lastPoint, resolvePod, shortPod } from './podLines';
import { PodListDialog, type PodListRow } from './PodListDialog';
import { POD_REDUCE_MIN, medianLine, podPeak, reducePods, type PodPoint, type PodSeries } from './runtimePodReduce';
import { HIGHLIGHT_SLOT, useFocusTick, useRuntimeFocus, type PodFocus } from './runtimePodFocus';
import { runtimeUnitId, type RuntimeExtraLine, type RuntimeRightLine } from './runtimeChartUnits';
import { smoothPoints } from './runtimeSmooth';

const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

const CEILING_NEAR = 0.98;

interface Line { key: string; name: string; pod: string; cluster: string; points: PodPoint[]; peak: number; last: { time: number; value: number } | null }
interface CardModel {
  lines: Line[];
  /** Yuva numarası; renk temaya bağlı olduğundan çizimde çözülür. */
  top: { line: Line; slot: number }[];
  rest: Line[];
  median: PodPoint[];
  medianLast: number | null;
  /** Hepsinin son değeri en yüksek pod'u. */
  highest: Line | null;
  lastTime: number;
  extras: RuntimeExtraLine[];
}

const toSeries = (points: PodPoint[]): SpanMetricSeries => ({ groupKey: [], points: points as SpanMetricSeries['points'] });

export function PodLinesCard({
  title, info, storageKey, unit, service, from, to, pods, extra, right, threshold, status, errorText, deploys, note,
  source, testId, onZoom, onZoomReset, smooth, summary, menu, badges, renderList,
}: {
  title: string;
  /** Bilgi simgesindeki açıklama (kaynak + kart notu). */
  info?: string;
  storageKey: string;
  unit?: string;
  service: string;
  from: number;
  to: number;
  pods: PodSeries[];
  extra?: RuntimeExtraLine[];
  right?: RuntimeRightLine | null;
  threshold?: number | null;
  status: 'loading' | 'error' | 'ready';
  errorText?: string;
  deploys?: number[];
  note?: string | null;
  source?: { label: string; tip: string };
  testId?: string;
  onZoom?: (fromSec: number, toSec: number) => void;
  onZoomReset?: () => void;
  smooth: boolean;
  /** Özet: yalnız ortanca, en kötü pod ve eşiği aşanlar (soluk pod'lar çizilmez). */
  summary: boolean;
  menu: PanelMenuAction[];
  badges?: ReactNode;
  /** Kendi pod listesi olan kart (heap bandı) pencereyi kendisi çizer. */
  renderList?: (o: { open: boolean; onOpenChange: (v: boolean) => void; onPick: (pod: string) => void; pinned: string | null }) => ReactNode;
}) {
  const tr = useT();
  const lang = useLang();
  const { focus, pinned, togglePin } = useRuntimeFocus();
  const [listOpen, setListOpen] = useState(false);

  const model = useMemo<CardModel>(() => {
    const lines: Line[] = [];
    for (const s of pods) {
      const points = smooth ? smoothPoints(s.points) : s.points;
      const peak = podPeak(points);
      if (peak == null) continue;
      lines.push({ key: keyOfSeries(s), name: s.label, pod: s.pod ?? s.label, cluster: s.cluster ?? '', points, peak, last: lastPoint(points) });
    }
    lines.sort((a, b) => b.peak - a.peak || a.name.localeCompare(b.name));
    let topLines = lines.slice(0, TOP_PODS);
    if (summary) {
      const keep = new Set(reducePods(pods, { threshold }).lines.filter(l => l.role !== 'median').map(keyOfSeries));
      topLines = lines.filter(l => keep.has(l.key));
    }
    const slots = focus.slotsFor(topLines.map(l => l.key));
    const shown = new Set(topLines.map(l => l.key));
    // 1–2 pod'da ortanca ayrı bir bilgi değildir; çizilmez.
    const median = lines.length >= POD_REDUCE_MIN ? medianLine(lines.map(l => ({ label: l.name, points: l.points }))) : [];
    const lastTime = lines.reduce((m, l) => Math.max(m, l.last?.time ?? 0), 0);
    return {
      lines,
      top: topLines.map((line, i) => ({ line, slot: slots[i] })),
      rest: summary ? [] : lines.filter(l => !shown.has(l.key)),
      median,
      medianLast: lastPoint(median)?.value ?? null,
      highest: lines.reduce<Line | null>((m, l) => (l.last && (!m?.last || l.last.value > m.last.value) ? l : m), null),
      lastTime,
      extras: (extra ?? [])
        .map(x => ({ ...x, points: smooth ? smoothPoints(x.points) : x.points }))
        .filter(x => x.points.some(p => p.value != null)),
    };
  }, [pods, extra, smooth, summary, threshold, focus]);

  // Palet tema başına sabit dizi: tema değişince yalnız renkler yeniden çözülür.
  useThemeTick();
  const pal = seriesPalette();
  // Sıra önem sırası: CorePanel `frontFirst` ile ilk öğe en üste boyanır.
  const items = useMemo<CorePanelMultiItem[]>(() => [
    ...(model.median.length ? [{ name: tr('rt.pl.median'), series: [toSeries(model.median)], color: MEDIAN_COLOR, width: 2.75 }] : []),
    ...model.top.map(t => ({ name: t.line.name, series: [toSeries(t.line.points)], color: pal[t.slot], width: 1.75 })),
    ...model.extras.map(x => ({ name: x.label, series: [toSeries(x.points)], color: x.color, dashed: x.dashed, band: x.band })),
    ...(right && right.points.length ? [{
      name: right.label, series: [toSeries(smooth ? smoothPoints(right.points) : right.points)], color: 'var(--text3)', dashed: true,
      axis: 'right' as const, unit: runtimeUnitId(right.unit),
    }] : []),
    ...model.rest.map(l => ({ name: l.name, series: [toSeries(l.points)], color: REST_COLOR, width: 1 })),
  ], [model, right, smooth, tr, pal]);
  // Mantıksal öğe → u.data sütunu (ters çizim sırası, 0. sütun zaman).
  const cols = useMemo(() => {
    const n = items.length;
    const topAt = model.median.length ? 1 : 0;
    const extraAt = topAt + model.top.length;
    const restAt = n - model.rest.length;
    const pod = new Map<string, number>();
    model.top.forEach((t, i) => pod.set(t.line.key, n - (topAt + i)));
    model.rest.forEach((l, i) => pod.set(l.key, n - (restAt + i)));
    return { median: n, pod, extra: model.extras.map((_, i) => n - (extraAt + i)) };
  }, [items.length, model]);

  const keys = useMemo(() => model.lines.filter(l => cols.pod.has(l.key)).map(l => l.key), [model, cols]);
  const plotRef = useRef<PodPlot | null>(null);
  // Sabitlenen pod bu kartta yoksa (yeniden başlamış pod, eski bağlantı) imleç yine çalışır.
  const pinnedKey = () => resolvePod(keys, focus.pinned);
  const activeKey = () => pinnedKey() ?? (focus.active ? resolvePod(keys, focus.hover) : null);
  // Sabit cluster'sız, kartın anahtarı cluster'lı olabilir: aynı pod'a tık yine bırakır.
  const pin = (key: string) => togglePin(focus.pinned && pinnedKey() === key ? focus.pinned : key);
  const card = useRef({});
  useEffect(() => {
    const id = card.current;
    focus.report(id, status === 'ready' ? model.lines.map(l => l.key) : null);
    return () => focus.report(id);
  }, [focus, model, status]);
  const viewRef = useRef<PodPlotView>(null!);
  viewRef.current = {
    pods: keys.map(key => ({ key, col: cols.pod.get(key)! })),
    active: activeKey,
    pinned: () => (pinnedKey() ? focus.pinned : null),
    colorOf: key => pal[model.top.find(t => t.line.key === key)?.slot ?? HIGHLIGHT_SLOT],
    dotFill: () => resolveVar('var(--bg1)'),
    ariaLabel: tf('rt.pl.plotAria', lang, { t: title }),
    onPin: pin,
  };
  const onPlot = useCallback((u: Parameters<typeof attachPodPlot>[0]) => {
    plotRef.current?.detach();
    plotRef.current = attachPodPlot(u, focus, () => viewRef.current);
  }, [focus]);
  useEffect(() => () => { plotRef.current?.detach(); plotRef.current = null; }, []);

  const xRange = useMemo(() => ({ from: from / 1e9, to: to / 1e9 }), [from, to]);
  const regions = useMemo<ChartTimeRegion[] | undefined>(() => {
    if (!deploys?.length) return undefined;
    const spanSec = Math.max(1, (to - from) / 1e9);
    return deploys.map(ns => ({ fromSec: ns / 1e9, toSec: ns / 1e9 + spanSec * 0.004, color: 'var(--purple)', label: '▼ deploy' }));
  }, [deploys, from, to]);
  const thresholds = useMemo<ChartThreshold[] | undefined>(
    () => (threshold != null ? [{ value: threshold, label: `${tr('rt.pv.threshold')} ${runtimeValue(threshold, unit, lang)}` }] : undefined),
    [threshold, unit, lang, tr]);

  const ceiling = model.extras.find(x => x.ceiling);
  const read: CardRead = { model, cols, plot: plotRef, focus, activeKey, unit, threshold, ceiling, live: Date.now() * 1e6 - to < 120e9 };
  const empty = status === 'ready' && model.lines.length === 0;
  const listRows = (): PodListRow[] => model.lines.map(l => ({ key: l.key, pod: l.pod, cluster: l.cluster, last: l.last?.value ?? null, peak: l.peak }));
  const onPick = (pod: string) => { if (focus.pinned !== pod) togglePin(pod); setListOpen(false); };

  return (
    <div data-testid={testId} className="rtp-card">
      <Suspense fallback={<div className="rt-slot"><Spinner /></div>}>
        <CorePanelMultiLazy
          title={title}
          storageKey={storageKey}
          height={190}
          unit={runtimeUnitId(unit)}
          viz="line"
          plain
          frontFirst
          quietTip
          xRange={xRange}
          items={items}
          loading={status === 'loading' && model.lines.length === 0}
          error={status === 'error' && model.lines.length === 0 ? (errorText ?? tr('rt.err')) : undefined}
          emptyReason={empty ? tr('rt.noData') : undefined}
          thresholds={thresholds}
          regions={regions}
          queryText={source ? `${source.label} · ${source.tip}` : undefined}
          onZoom={onZoom}
          onZoomReset={onZoomReset}
          syncKey={msSyncKey(`runtime:${service}`)}
          rightAxisLabel={right && right.points.length ? `${right.label}${right.unit ? ` (${right.unit.trim()})` : ''}` : undefined}
          menuExtra={menu}
          onPlot={onPlot}
          onExpandClick={() => { const p = plotRef.current?.pressed(); if (p) pin(p); }}
          titleExtra={<><HelpTip text={[info, note, source?.tip, tr('rt.pl.tipHint')].filter(Boolean).join(' · ')} />{badges}</>}
          headValue={model.lines.length > 0 ? <HeadValue read={read} /> : undefined}
          subline={model.lines.length > 0 ? <HeadPod read={read} /> : undefined}
          footer={model.lines.length > 0 ? (
            <Legend read={read} pal={pal} pinned={resolvePod(keys, pinned)} onPin={pin} onList={() => setListOpen(true)} />
          ) : undefined}
        />
      </Suspense>
      {listOpen && (renderList
        ? renderList({ open: listOpen, onOpenChange: setListOpen, onPick, pinned })
        : <PodListDialog open={listOpen} onOpenChange={setListOpen} title={title} unit={unit} rows={listRows()} pinned={pinned} onPick={onPick} />)}
    </div>
  );
}

interface CardRead {
  model: CardModel;
  cols: { median: number; pod: Map<string, number>; extra: number[] };
  plot: { current: PodPlot | null };
  focus: PodFocus;
  activeKey: () => string | null;
  unit?: string;
  threshold?: number | null;
  ceiling?: RuntimeExtraLine;
  /** Pencere şu ana kadar mı ("şimdi" yalnız o zaman yazılır). */
  live: boolean;
}

/** Kartın o anki okuması: öne çıkan pod (yoksa en yüksek), an ve değer. */
function reading(r: CardRead) {
  const key = r.activeKey();
  const line = (key && r.model.lines.find(l => l.key === key)) || r.model.highest;
  const idx = r.focus.active ? r.plot.current?.index() ?? null : null;
  const value = line == null ? null
    : idx == null ? line.last?.value ?? null
      : r.plot.current!.value(r.cols.pod.get(line.key) ?? -1, idx);
  const timeMs = idx == null ? null : r.plot.current!.timeMs(idx);
  return { line, chosen: key != null, idx, value, timeMs };
}

function HeadValue({ read }: { read: CardRead }) {
  useFocusTick(read.focus);
  const lang = useLang();
  const { value } = reading(read);
  const ceil = read.ceiling ? lastPoint(read.ceiling.points)?.value : null;
  const hot = value != null && ((read.threshold != null && value >= read.threshold) || (ceil != null && ceil > 0 && value >= ceil * CEILING_NEAR));
  return <output className={hot ? 'rtp-value cell-err' : 'rtp-value'} data-testid="rtp-value">{runtimeValue(value, read.unit, lang)}</output>;
}

function HeadPod({ read }: { read: CardRead }) {
  useFocusTick(read.focus);
  const tr = useT();
  const lang = useLang();
  const { line, chosen, timeMs } = reading(read);
  if (!line) return null;
  const when = timeMs != null ? clock(timeMs) : read.live ? tr('rt.pl.now') : clock(read.model.lastTime / 1e6);
  const pod = shortPod(line.pod);
  return (
    <div className="rtp-sub" title={[line.pod, line.cluster].filter(Boolean).join(' · ')} data-testid="rtp-sub">
      {chosen ? [pod, line.cluster, when].filter(Boolean).join(' · ') : `${tf('rt.pl.highest', lang, { p: pod })} · ${when}`}
    </div>
  );
}

function Legend({ read, pal, pinned, onPin, onList }: { read: CardRead; pal: readonly string[]; pinned: string | null; onPin: (pod: string) => void; onList: () => void }) {
  useFocusTick(read.focus);
  const tr = useT();
  const lang = useLang();
  const { model, cols, plot, unit } = read;
  const { line, idx } = reading(read);
  const at = (col: number, last: number | null) => runtimeValue(idx == null ? last : plot.current!.value(col, idx), unit, lang);
  return (
    <>
      <div className="rtp-legend">
        {model.top.map(t => (
          <Button key={t.line.key} variant="ghost" size="xs" className="rtp-key" aria-pressed={pinned === t.line.key}
            data-active={line?.key === t.line.key || undefined}
            title={[t.line.pod, t.line.cluster].filter(Boolean).join(' · ')} onClick={() => onPin(t.line.key)}>
            <i className="rtp-swatch" style={{ background: pal[t.slot] }} aria-hidden="true" />
            <span className="rtp-name">{shortPod(t.line.pod)}</span>
            <b>{at(cols.pod.get(t.line.key)!, t.line.last?.value ?? null)}</b>
          </Button>
        ))}
        {model.median.length > 0 && (
          <span className="rtp-key">
            <i className="rtp-swatch rtp-swatch--median" aria-hidden="true" />
            <span className="rtp-name">{tr('rt.pl.median')}</span>
            <b>{at(cols.median, model.medianLast)}</b>
          </span>
        )}
      </div>
      <div className="rtp-foot">
        {model.rest.length > 0 && (
          <Button variant="link" size="xs" className="rtp-rest" data-testid="rtp-rest" aria-haspopup="dialog"
            aria-label={tf('rt.pl.restOpen', lang, { n: model.rest.length })} onClick={onList}>
            <i className="rtp-swatch" style={{ background: REST_COLOR }} aria-hidden="true" />{tf('rt.pl.rest', lang, { n: model.rest.length })}
          </Button>
        )}
        {model.extras.map((x, i) => (
          <span key={x.label}><i className={x.dashed ? 'rtp-swatch rtp-swatch--dash' : 'rtp-swatch'} style={{ color: x.color, background: x.dashed ? undefined : x.color }} aria-hidden="true" />
            {x.label} {at(cols.extra[i], lastPoint(x.points)?.value ?? null)}</span>
        ))}
        <Button variant="link" size="xs" className="rtp-list" data-testid="rtp-list" onClick={onList}>{tf('rt.pl.list', lang, { n: model.lines.length })}</Button>
      </div>
    </>
  );
}

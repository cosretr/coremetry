// PodLinesCard — Service › Metrics pod kartı. Varsayılan `band` (2026-12-31, onaylı mockup
// runtime-pod-grafikleri): en yüksek pod, ortanca ve pod'ların çoğu tek bant; sabitlenen ve
// pencerede eşiği aşan pod ayrı çizgi. `lines` bütün pod'ları soluk, en yüksek üçünü renkli
// çizer. Uzaktaki eşik / sınır çizilmez, yazılır. İmlecin bulduğu pod'un adı, cluster'ı, saati ve değeri kart başlığında okunur; aynı pod öteki kartlarda da öne
// çıkar, tık sabitler. Motor CorePanelMulti: sürükle-yakınlaş, çift-tık geri, tam ekran, CSV,
// sorgu, Shift+tık kutu sabitleme aynen onda.
import { useSyncBase } from '@/lib/chart/syncGroup';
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
import { decimal } from '@/lib/format/number';
import { msSyncKey } from '@/lib/chart/syncNamespace';
import { RED_CHART_HEIGHT } from '@/lib/chart/redChart';
import type { ChartThreshold, ChartTimeRegion } from '@/lib/chart/overlays';
import type { PanelMenuAction } from '@/lib/chart/panelMenu';
import type { CorePanelMultiItem } from '@/components/chart/corePanelEntry';
import type { SpanMetricSeries } from '@/lib/types';
import { attachPodPlot, type PodPlot, type PodPlotView } from './podPlotLayer';
import { MEDIAN_COLOR, REST_COLOR, TOP_PODS, runtimeValue, keyOfSeries, lastPoint, lineFar, resolvePod, shortPod } from './podLines';
import { PodListDialog, type PodListRow } from './PodListDialog';
import { POD_REDUCE_MIN, medianLine, podPeak, quantileBand, reducePods, type PodPoint, type PodSeries } from './runtimePodReduce';
import { HIGHLIGHT_SLOT, useFocusTick, useRuntimeFocus, type PodFocus } from './runtimePodFocus';
import { runtimeUnitId, type RuntimeExtraLine, type RuntimeRightLine } from './runtimeChartUnits';
import type { RtMode } from './runtimeHeapView';
import { smoothPoints } from './runtimeSmooth';

const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

/** Bant görünümünde ortanca Overview'un ikinci çizgisi gibi nötr. */
const BAND_MEDIAN_COLOR = 'var(--text2)';
/** Pod'ların çoğu: kenarı çizilmez, yalnız dolgu (saydamlığı motor verir). */
const BAND_FILL_VAR = 'var(--text3)';
/** Kenar çizgisi görünmez, dolgu görünür: motor dolgu için saydamlığı kendisi koyar (bandFillColor). */
const clearEdge = (c: string) => (/^#[0-9a-f]{6}$/i.test(c) ? `${c}00` : c);
const CEILING_NEAR = 0.98;
/** Ortancaya oran bu sayının altındaysa yazılmaz ("1 katı" bilgi değildir). */
const RATIO_MIN = 1.1;

interface Line { key: string; name: string; pod: string; cluster: string; points: PodPoint[]; peak: number; last: { time: number; value: number } | null }
interface TopLine { line: Line; slot: number; color?: string }
const topColor = (t: TopLine | undefined, pal: readonly string[]) => t?.color ?? pal[t?.slot ?? HIGHLIGHT_SLOT];
interface CardModel {
  lines: Line[];
  /** Yuva numarası; renk temaya bağlı olduğundan çizimde çözülür. `color` verilirse o geçerli. */
  top: TopLine[];
  rest: Line[];
  /** Pod'ların çoğu (%10–%90); yalnız bant görünümünde. */
  most: { lo: PodPoint[]; hi: PodPoint[] } | null;
  median: PodPoint[];
  medianLast: number | null;
  /** Hepsinin son değeri en yüksek pod'u. */
  highest: Line | null;
  lastTime: number;
  /** Çizilen çizgiler; uzaktaki sınır burada yoktur. */
  extras: RuntimeExtraLine[];
  ceiling: number | null;
  ceilingFar: boolean;
  thresholdFar: boolean;
}

const toSeries = (points: PodPoint[]): SpanMetricSeries => ({ groupKey: [], points: points as SpanMetricSeries['points'] });

export function PodLinesCard({
  title, info, storageKey, unit, service, from, to, pods, extra, right, threshold, status, errorText, deploys, note,
  source, testId, onZoom, onZoomReset, smooth, mode, menu, badges, renderList,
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
  /** `band` varsayılan; `lines` bütün pod'lar; `summary` ortanca, en kötü ve eşiği aşanlar. */
  mode: RtMode;
  menu: PanelMenuAction[];
  badges?: ReactNode;
  /** Kendi pod listesi olan kart (heap bandı) pencereyi kendisi çizer. */
  renderList?: (o: { open: boolean; onOpenChange: (v: boolean) => void; onPick: (pod: string) => void; pinned: string | null }) => ReactNode;
}) {
  const tr = useT();
  const lang = useLang();
  const syncBase = useSyncBase(`runtime:${service}`);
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
    const highest = lines.reduce<Line | null>((m, l) => (l.last && (!m?.last || l.last.value > m.last.value) ? l : m), null);
    const band = mode === 'band';
    let topLines = lines.slice(0, TOP_PODS);
    // Pencerede eşiği aşan pod sonradan düşse de görünür kalır (en yüksek tepeli olan).
    const over = band && threshold != null && lines[0]?.peak >= threshold && lines[0] !== highest ? lines[0] : null;
    if (band) {
      const pin = lines.find(l => l.key === resolvePod(lines.map(x => x.key), pinned)) ?? null;
      topLines = [highest, over, pin].filter((l, i, a): l is Line => l != null && a.indexOf(l) === i);
    } else if (mode === 'summary') {
      const keep = new Set(reducePods(pods, { threshold }).lines.filter(l => l.role !== 'median').map(keyOfSeries));
      topLines = lines.filter(l => keep.has(l.key));
    }
    const slots = band ? topLines.map(() => HIGHLIGHT_SLOT) : focus.slotsFor(topLines.map(l => l.key));
    const colorIn = (l: Line) => (!band ? undefined : l === highest ? 'var(--accent)' : l === over ? 'var(--err)' : undefined);
    const shown = new Set(topLines.map(l => l.key));
    // 1–2 pod'da ortanca ayrı bir bilgi değildir; çizilmez.
    const median = lines.length >= POD_REDUCE_MIN ? medianLine(lines.map(l => ({ label: l.name, points: l.points }))) : [];
    const lastTime = lines.reduce((m, l) => Math.max(m, l.last?.time ?? 0), 0);
    const all = (extra ?? [])
      .map(x => ({ ...x, points: smooth ? smoothPoints(x.points) : x.points }))
      .filter(x => x.points.some(p => p.value != null));
    const peak = lines[0]?.peak ?? null;
    const top = all.find(x => x.ceiling);
    const ceiling = top ? lastPoint(top.points)?.value ?? null : null;
    const ceilingFar = lineFar(peak, ceiling);
    return {
      lines,
      top: topLines.map((line, i) => ({ line, slot: slots[i], color: colorIn(line) })),
      rest: mode === 'lines' ? lines.filter(l => !shown.has(l.key)) : [],
      most: band && lines.length >= POD_REDUCE_MIN ? quantileBand(lines.map(l => ({ label: l.name, points: l.points }))) : null,
      median,
      medianLast: lastPoint(median)?.value ?? null,
      highest,
      lastTime,
      // Tek dolgu pod'ların çoğudur: bant görünümünde kartın kendi bandı yalnız kesikli kenar.
      extras: all.filter(x => !(x.ceiling && ceilingFar)).map(x => (band ? { ...x, band: undefined } : x)),
      ceiling, ceilingFar, thresholdFar: lineFar(peak, threshold),
    };
  }, [pods, extra, smooth, mode, threshold, focus, pinned]);

  // Palet tema başına sabit dizi: tema değişince yalnız renkler yeniden çözülür.
  useThemeTick();
  const pal = seriesPalette();
  const bandColor = clearEdge(resolveVar(BAND_FILL_VAR));
  const medianPaint = useMemo(() => (mode === 'band' ? { color: BAND_MEDIAN_COLOR } : { color: MEDIAN_COLOR, width: 2.75 }), [mode]);
  // Sıra önem sırası: CorePanel `frontFirst` ile ilk öğe en üste boyanır.
  const items = useMemo<CorePanelMultiItem[]>(() => [
    ...(model.median.length ? [{ name: tr('rt.pl.median'), series: [toSeries(model.median)], ...medianPaint }] : []),
    ...model.top.map(t => ({ name: t.line.name, series: [toSeries(t.line.points)], color: topColor(t, pal), width: model.most ? undefined : 1.75 })),
    ...model.extras.map(x => ({ name: x.label, series: [toSeries(x.points)], color: x.color, dashed: x.dashed, band: x.band })),
    ...(right && right.points.length ? [{
      name: right.label, series: [toSeries(smooth ? smoothPoints(right.points) : right.points)], color: 'var(--text3)', dashed: true,
      axis: 'right' as const, unit: runtimeUnitId(right.unit),
    }] : []),
    ...model.rest.map(l => ({ name: l.name, series: [toSeries(l.points)], color: REST_COLOR, width: 1 })),
    ...(model.most ? [
      { name: tr('rt.pl.mostHi'), series: [toSeries(model.most.hi)], color: bandColor, width: 0.5, band: 'hi' as const },
      { name: tr('rt.pl.mostLo'), series: [toSeries(model.most.lo)], color: bandColor, width: 0.5, band: 'lo' as const },
    ] : []),
  ], [model, right, smooth, tr, pal, medianPaint, bandColor]);
  // Mantıksal öğe → u.data sütunu (ters çizim sırası, 0. sütun zaman).
  const cols = useMemo(() => {
    const n = items.length;
    const topAt = model.median.length ? 1 : 0;
    const extraAt = topAt + model.top.length;
    const restAt = n - model.rest.length - (model.most ? 2 : 0);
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
    colorOf: key => resolveVar(topColor(model.top.find(t => t.line.key === key), pal)),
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
    () => (threshold != null && !model.thresholdFar ? [{ value: threshold, label: `${tr('rt.pv.threshold')} ${runtimeValue(threshold, unit, lang)}` }] : undefined),
    [threshold, model.thresholdFar, unit, lang, tr]);

  const read: CardRead = { model, cols, plot: plotRef, focus, activeKey, unit, threshold, live: Date.now() * 1e6 - to < 120e9 };
  const empty = status === 'ready' && model.lines.length === 0;
  const listRows = (): PodListRow[] => model.lines.map(l => ({ key: l.key, pod: l.pod, cluster: l.cluster, last: l.last?.value ?? null, peak: l.peak }));
  const onPick = (pod: string) => { if (focus.pinned !== pod) togglePin(pod); setListOpen(false); };

  return (
    <div data-testid={testId} className="rtp-card">
      <Suspense fallback={<div className="rt-slot"><Spinner /></div>}>
        <CorePanelMultiLazy
          title={title}
          storageKey={storageKey}
          height={RED_CHART_HEIGHT}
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
          syncKey={msSyncKey(syncBase)}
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
  const ceil = read.model.ceiling;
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
  const { model, unit, threshold } = read;
  const ratio = line.last && model.medianLast != null && model.medianLast > 0 ? line.last.value / model.medianLast : 0;
  const what = chosen ? [pod, line.cluster, when]
    : timeMs == null && ratio >= RATIO_MIN
      ? [tf('rt.pl.highestRatio', lang, { p: pod, x: decimal(Math.round(ratio * 10) / 10, lang) }), read.live ? '' : when]
      : [tf('rt.pl.highest', lang, { p: pod }), when];
  const refs = [
    threshold != null ? tf(model.thresholdFar ? 'rt.pl.thrFar' : 'rt.pl.thr', lang, { v: runtimeValue(threshold, unit, lang) }) : '',
    model.ceilingFar ? tf('rt.pl.limFar', lang, { v: runtimeValue(model.ceiling, unit, lang) }) : '',
  ];
  const text = [...what, ...refs].filter(Boolean).join(' · ');
  return (
    <div className="rtp-sub" title={[line.pod, line.cluster, text].filter(Boolean).join(' · ')} data-testid="rtp-sub">{text}</div>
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
            <i className="rtp-swatch" style={{ background: topColor(t, pal) }} aria-hidden="true" />
            <span className="rtp-name">{shortPod(t.line.pod)}</span>
            <b>{at(cols.pod.get(t.line.key)!, t.line.last?.value ?? null)}</b>
          </Button>
        ))}
        {model.median.length > 0 && (
          <span className="rtp-key">
            <i className="rtp-swatch rtp-swatch--median" style={model.most ? { background: BAND_MEDIAN_COLOR, height: 3 } : undefined} aria-hidden="true" />
            <span className="rtp-name">{tr('rt.pl.median')}</span>
            <b>{at(cols.median, model.medianLast)}</b>
          </span>
        )}
      </div>
      <div className="rtp-foot">
        {model.most && (
          <span title={tr('rt.pl.mostTip')} data-testid="rtp-most"><i className="rtp-swatch rtp-swatch--band" aria-hidden="true" />{tr('rt.pl.most')}</span>
        )}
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

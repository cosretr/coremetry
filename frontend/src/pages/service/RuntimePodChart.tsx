// RuntimePodChart — v0.10.2436 (operatör onayı 2026-11-21, Service › Metrics
// sekmesi madde 4–5). Runtime grafiklerinin TEK çizim kabuğu: Metrics
// sekmesinin uygulama metrik panelleriyle (DetailsMetricsSection) AYNI motor
// — CorePanelMulti (ipucu, Series listesi, Shift+tık sabitleme, sürükle-yakınlaş,
// çift-tık geri). Eski TimeSeriesPanel kartları burada bitti.
//
// Pod görünümü (runtimePodReduce): varsayılan medyan + en kötü pod + eşik üstü
// en çok 5 pod; "Tüm pod'lar" (?rtview=lines, URL kaynak, replace) her pod'u
// çizer. Seri pod etiketi taşımıyorsa tek çizgi + "pod etiketi yok" notu.
//
// v0.10.2443 — sağ eksen bindirmesi (`right`: servis p99'u, kesikli, sağ
// eksen, etiketli) ve nesil kartlarının pod kırılımı (`gens`,
// runtimeGenReduce): varsayılan nesil başına pod medyanı; seçici
// (`?rtgen=<pod>`, en kötüden ≤10 pod) o pod'un nesil çizgilerine geçer;
// "Tüm pod'lar" (?rtview=lines) her pod × nesil.
//
// v0.10.2464 (operatör-raporlu, 53 pod'lu prod servis) — (1) DÜZ ÇİZGİ:
// CorePanelMulti'ye `plain` (viz='line' tek başına dolgusuz değildi; her seri
// %12 degrade alan dolgusu basıyordu → "altı taralı"). (2) Nesil kartları
// v0.10.2446'nın "parametresiz = Tüm pod'lar" varsayılanını ALMAZ: kendi
// parametreleri var — varsayılan nesil başına pod medyanı (nesil sayısı kadar
// çizgi), `?rtgen=<pod>` o pod'un nesilleri, `?rtgenview=all` pod × nesil.
// `?rtview` nesil kartlarını etkilemez.
//
// 2026-12-31 — varsayılan bant görünümü (PodLinesCard); `?rtview=lines` bütün pod'lar,
// `summary` özet. Uzaktaki eşik / sınır 1–2 pod'lu kartta da çizilmez, yazılır (lineFar).
//
// CorePanel LAZY (DetailsMetricsSection emsali): @grafana/* statik bağlansa
// Service sayfasının vendor chunk'ı ~1 MB olurdu.
import { useSyncBase } from '@/lib/chart/syncGroup';
import { FIELD_SURFACE } from '@/components/coremetry/Field/fieldSurface';
import { lazy, Suspense, useMemo } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { Spinner } from '@/components/Spinner';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { urlSpec, zParam, z, useUrlParams } from '@/lib/urlSchema';
import { tf, useLang, useT } from '@/lib/i18n';
import { RED_CHART_HEIGHT } from '@/lib/chart/redChart';
import { msSyncKey } from '@/lib/chart/syncNamespace';
import type { ChartThreshold, ChartTimeRegion } from '@/lib/chart/overlays';
import type { CorePanelMultiItem } from '@/components/chart/corePanelEntry';
import type { PanelMenuAction } from '@/lib/chart/panelMenu';
import type { SpanMetricSeries } from '@/lib/types';
import { parseRtView, rtViewParam, type RtMode } from './runtimeHeapView';
import { podPeak, reducePods, POD_REDUCE_MIN, type PodPoint, type PodSeries } from './runtimePodReduce';
import { smoothPoints } from './runtimeSmooth';
import { lastPoint, lineFar, runtimeValue } from './podLines';
import { PodLinesCard } from './PodLinesCard';
import { runtimeUnitId, type RuntimeExtraLine, type RuntimeRightLine } from './runtimeChartUnits';
import { reduceGenerations, genPodChoices, type GenPodSeries } from './runtimeGenReduce';

const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

export type { RuntimeExtraLine, RuntimeRightLine } from './runtimeChartUnits';

// `?rtgen=<pod>` — nesil kartlarının seçili pod'u (boş = medyan). Uzunluk
// tavanlı: sunucuya gitmez ama URL'e sınırsız metin yazılmaz.
// `?rtgenview=all` — v0.10.2464: nesil kartlarında pod × nesil (açık seçim);
// yok = medyan. Global `?rtview` varsayılanından bağımsız.
const GEN_SPEC = urlSpec({
  rtgen: zParam(z.string().check(z.maxLength(256)), ''),
  rtgenview: zParam(z.string().check(z.maxLength(16)), ''),
});

/** Nesil kartı geçişinin araması: `?rtgenview=all` ↔ yok (pod seçimi düşer). SAF. */
export function genViewSearch(search: string, all: boolean): string {
  const p = new URLSearchParams(search);
  p.delete('rtgen');
  if (all) p.set('rtgenview', 'all'); else p.delete('rtgenview');
  const q = p.toString();
  return q ? `?${q}` : '';
}

/** `?rtview` görünümü + geçiş bağlantısının araması. */
export function useRuntimePodView() {
  const [params] = useSearchParams();
  const view = parseRtView(params.get('rtview'));
  const searchFor = (mode: RtMode) => {
    const p = new URLSearchParams(params);
    const v = rtViewParam({ ...view, mode });
    if (v) p.set('rtview', v); else p.delete('rtview');
    const q = p.toString();
    return q ? `?${q}` : '';
  };
  return { mode: view.mode, view, searchFor };
}

const MODE_LABEL = { band: 'rt.pl.bandView', lines: 'rt.pl.allPods', summary: 'rt.pl.summaryOnly' } as const;
/** Kartın ⋯ menüsü: açık olan dışındaki görünümler. */
export function podModeMenu(mode: RtMode, tr: ReturnType<typeof useT>, go: (next: RtMode) => void): PanelMenuAction[] {
  return (['band', 'lines', 'summary'] as const).filter(k => k !== mode)
    .map(k => ({ key: `pods-${k}`, label: tr(MODE_LABEL[k]), onClick: () => go(k) }));
}

// null nokta = boşluk (spanSeriesToFrames null'ı taşır; sıfır uydurulmaz).
const toSeries = (points: PodPoint[]): SpanMetricSeries => ({ groupKey: [], points: points as SpanMetricSeries['points'] });

export function RuntimePodChart({
  title, storageKey, unit, service, from, to, pods, podless, extra, threshold, status, errorText,
  deploys, note, source, testId, onZoom, onZoomReset, smooth = true, right, gens, info, menu,
}: {
  title: string;
  storageKey: string;
  /** Başlık birimi (' MB', '%', '/s' …). */
  unit?: string;
  service: string;
  from: number; // unix ns
  to: number;
  /** Pod başına seriler; pod boyutu olmayan kartta verilmez. */
  pods?: PodSeries[];
  /** Pod kırılımı istendi ama seriler pod etiketi taşımadı → tek çizgi + not. */
  podless?: boolean;
  extra?: RuntimeExtraLine[];
  /** Sinyalin mutlak eşiği (kartın biriminde); yoksa göreli eşik. */
  threshold?: number | null;
  status: 'loading' | 'error' | 'ready';
  errorText?: string;
  /** Deploy anları (unix ns). */
  deploys?: number[];
  /** v0.10.2446: yok sayılır — tüm runtime pod grafikleri düz çizgi (alan dolgusu yok). */
  mode?: 'line' | 'area';
  note?: string | null;
  source?: { label: string; tip: string };
  testId?: string;
  onZoom?: (fromSec: number, toSec: number) => void;
  onZoomReset?: () => void;
  smooth?: boolean;
  /** v0.10.2443 — sağ eksen bindirmesi (kesikli, kendi birimi, etiketli eksen). */
  right?: RuntimeRightLine | null;
  /** v0.10.2443 — nesil kırılımlı kart: pod × nesil serileri (verilirse `pods` yok sayılır). */
  gens?: GenPodSeries[];
  /** Bilgi simgesindeki açıklama (pod kartında). */
  info?: string;
  /** Kartın ⋯ menüsüne eklenen eylemler. */
  menu?: PanelMenuAction[];
}) {
  const syncBase = useSyncBase(`runtime:${service}`);
  const tr = useT();
  const lang = useLang();
  const navigate = useNavigate();
  const { mode: podMode, searchFor } = useRuntimePodView();
  const all = podMode !== 'summary';
  const [params] = useSearchParams();
  const [{ rtgen, rtgenview }, setGen] = useUrlParams(GEN_SPEC);
  const genAll = rtgenview === 'all';
  const red = useMemo(
    () => reducePods(gens ? [] : (pods ?? []), { threshold, all, medianLabel: tr('rt.pv.median') }),
    [pods, gens, threshold, all, tr],
  );
  const gred = useMemo(
    () => (gens ? reduceGenerations(gens, { pod: rtgen || null, all: genAll, medianSuffix: tr('rt.pv.median') }) : null),
    [gens, rtgen, genAll, tr],
  );
  // Uzaktaki eşik / sınır ekseni kendine çeker: çizilmez, kartın notunda yazılır.
  const far = useMemo(() => {
    const peak = red.lines.reduce<number | null>((m, l) => { const p = podPeak(l.points); return p != null && (m == null || p > m) ? p : m; }, null);
    const top = (extra ?? []).find(x => x.ceiling);
    const ceiling = top ? lastPoint(top.points)?.value ?? null : null;
    return { threshold: red.thresholdKind === 'signal' && lineFar(peak, red.threshold), ceiling: lineFar(peak, ceiling) ? ceiling : null };
  }, [red, extra]);
  const farText = [
    far.threshold ? tf('rt.pl.thrFar', lang, { v: runtimeValue(red.threshold, unit, lang) }) : '',
    far.ceiling != null ? tf('rt.pl.limFar', lang, { v: runtimeValue(far.ceiling, unit, lang) }) : '',
  ].filter(Boolean).join(' · ');
  const items = useMemo<CorePanelMultiItem[]>(() => {
    const sm = smooth ? smoothPoints : (p: PodPoint[]) => p;
    const main: CorePanelMultiItem[] = gred
      ? gred.lines.map(l => ({ name: l.label, series: [toSeries(sm(l.points))] }))
      : red.lines.map(l => ({
        name: l.role === 'worst' ? `${l.label} · ${tr('rt.pv.worst')}` : l.label,
        series: [toSeries(sm(l.points))],
        // Medyan nötr; pod çizgileri ad-hash paleti (renk = kimlik, sapma değil).
        color: l.role === 'median' ? 'var(--text2)' : undefined,
      }));
    return [
      ...main,
      ...(extra ?? []).filter(x => !(x.ceiling && far.ceiling != null)).map(x => ({
        name: x.label, series: [toSeries(sm(x.points))], color: x.color, dashed: x.dashed,
      })),
      // Sağ eksen: kesikli + nötr; boş seri item üretmez (tek eksenli kart bayt-aynı).
      ...(right && right.points.length ? [{
        name: right.label, series: [toSeries(sm(right.points))], color: 'var(--text3)', dashed: true,
        axis: 'right' as const, unit: runtimeUnitId(right.unit),
      }] : []),
    ];
  }, [red, gred, extra, right, smooth, tr, far]);
  const empty = status === 'ready' && items.every(it => it.series[0].points.length === 0);
  const xRange = useMemo(() => ({ from: from / 1e9, to: to / 1e9 }), [from, to]);
  const regions = useMemo<ChartTimeRegion[] | undefined>(() => {
    if (!deploys?.length) return undefined;
    const spanSec = Math.max(1, (to - from) / 1e9);
    return deploys.map(ns => ({ fromSec: ns / 1e9, toSec: ns / 1e9 + spanSec * 0.004, color: 'var(--purple)', label: '▼ deploy' }));
  }, [deploys, from, to]);
  const thresholds = useMemo<ChartThreshold[] | undefined>(
    () => (red.thresholdKind === 'signal' && red.threshold != null && !far.threshold
      ? [{ value: red.threshold, label: `${tr('rt.pv.threshold')} ${runtimeValue(red.threshold, unit, lang)}` }]
      : undefined),
    [red.thresholdKind, red.threshold, far, unit, lang, tr]);

  const podTotal = gred ? gred.total : red.total;
  const canToggle = !podless && podTotal >= POD_REDUCE_MIN;
  // Nesil kartında geçiş kendi parametresini yazar (?rtgenview), ?rtview'e dokunmaz.
  const shownAll = gred ? genAll : all;
  const toggleSearch = gred ? genViewSearch(params.toString(), !genAll) : searchFor(all ? 'summary' : 'band');
  const genChoices = gred && !genAll && !podless && gred.total >= POD_REDUCE_MIN ? genPodChoices(gred.pods, gred.selected) : null;
  const summary = podless ? null
    : gred
      ? (gred.reduced ? tr('rt.gv.median').replace('{n}', String(gred.total))
        : gred.total > 0 ? `${gred.total} pod` : null)
    : red.reduced
      ? `${tr('rt.pv.reduced').replace('{n}', String(red.total))}${red.overCount > 0
        ? ` · ${tr('rt.pv.over').replace('{n}', String(red.overCount))}${red.threshold != null ? ` (> ${runtimeValue(red.threshold, unit, lang)}${red.thresholdKind === 'relative' ? ` · ${tr('rt.pv.relative')}` : ''})` : ''}`
        : ''}`
      : red.total > 0 ? `${red.total} pod` : null;

  // Pod kırılımlı kart (2026-12-30): bütün pod'lar soluk, en yüksek üçü renkli. Pod etiketi
  // taşımayan, nesil kırılımlı ve 1–2 pod'lu kart aşağıdaki düz görünümde kalır.
  if (!gens && !podless && red.total >= POD_REDUCE_MIN) {
    return (
      <PodLinesCard title={title} info={info} storageKey={storageKey} unit={unit} service={service} from={from} to={to}
        pods={pods ?? []} extra={extra} right={right} threshold={threshold} status={status} errorText={errorText}
        deploys={deploys} note={[note, all ? null : summary].filter(Boolean).join(' · ')} source={source} testId={testId} onZoom={onZoom} onZoomReset={onZoomReset}
        smooth={smooth} mode={podMode}
        menu={[
          ...podModeMenu(podMode, tr, next => navigate({ search: searchFor(next) }, { replace: true })),
          ...(menu ?? []),
        ]} />
    );
  }

  return (
    <div data-testid={testId}>
      {(summary || podless || canToggle || note || farText || genChoices) && (
        <div className="rt-pod-bar">
          {summary && <span data-testid="rt-pod-summary">{summary}</span>}
          {podless && <span data-testid="rt-no-pod-label" title={tr('rt.pv.noPodLabelTip')}>{tr('rt.pv.noPodLabel')}</span>}
          {note && <span>{note}</span>}
          {farText && <span data-testid="rt-far">{farText}</span>}
          {genChoices && (
            <NativeSelect size="sm" value={gred?.selected ?? ''} data-testid="rt-gen-pod" className={FIELD_SURFACE}
              aria-label={tr('rt.gv.pick')} title={tr('rt.gv.pick')}
              onChange={e => setGen({ rtgen: e.target.value })}>
              <NativeSelectOption value="">{tr('rt.gv.medianOpt')}</NativeSelectOption>
              {genChoices.map((p, i) => (
                <NativeSelectOption key={p} value={p}>{i === 0 ? `${p} · ${tr('rt.pv.worst')}` : p}</NativeSelectOption>
              ))}
            </NativeSelect>
          )}
          {canToggle && (
            <Link replace to={{ search: toggleSearch }} data-testid="rt-pod-toggle">
              {shownAll ? tr('rt.pv.summary') : tr('rt.pv.all')}
            </Link>
          )}
        </div>
      )}
      <Suspense fallback={<div className="rt-slot"><Spinner /></div>}>
        <CorePanelMultiLazy
          title={title}
          storageKey={storageKey}
          height={RED_CHART_HEIGHT}
          unit={runtimeUnitId(unit)}
          viz={'line'}
          plain /* v0.10.2464 (operatör): düz çizgi — seri dolgusu yok, pod serisine kesikli desen yok */
          xRange={xRange}
          items={items}
          loading={status === 'loading' && items.length === 0}
          error={status === 'error' && items.length === 0 ? (errorText ?? tr('rt.err')) : undefined}
          emptyReason={empty || (status !== 'loading' && status !== 'error' && items.length === 0) ? tr('rt.noData') : undefined}
          thresholds={thresholds}
          regions={regions}
          queryText={source ? `${source.label} · ${source.tip}` : undefined}
          onZoom={onZoom}
          onZoomReset={onZoomReset}
          menuExtra={menu}
          syncKey={msSyncKey(syncBase)}
          rightAxisLabel={right && right.points.length ? `${right.label}${right.unit ? ` (${right.unit.trim()})` : ''}` : undefined}
        />
      </Suspense>
    </div>
  );
}

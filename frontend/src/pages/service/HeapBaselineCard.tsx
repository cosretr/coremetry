import { useMemo, type ReactNode } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { fmtClock, fmtPct, fmtFixed } from '@/lib/utils'; // v0.10.891 — tek saat biçimleyici (24 sa kilidi)
import { useServiceDeploys } from '@/lib/queries';
import { Empty } from '@/components/Spinner';
import { decimal } from '@/lib/format/number';
import { rowActivation } from '@/lib/a11y';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableState, MiddleEllipsis, type ColumnDef } from '@/components/ui/DataTable';
import { parseRtView, rtViewParam } from './runtimeHeapView';
import { PodLinesCard } from './PodLinesCard';
import { PodListShell } from './PodListDialog';
import { resolvePod, shortPod } from './podLines';
import type { RuntimeExtraLine } from './runtimeChartUnits';
import type { PodSeries } from './runtimePodReduce';
import { useRuntimeFocus } from './runtimePodFocus';
import type { HeapBaselinePod, HeapBaselineResponse } from '@/lib/types';
import { currentLang, t, tf, useLang, type Lang } from '@/lib/i18n';

// HeapBaselineCard — v0.10.887 (Dynatrace paritesi #4, dilim 1; spec Onay
// 2026-09-23). Pods sekmesi › Runtime, RuntimeCharts altı, yalnız JVM ailesi.
// Pod başına heap-after-GC (% limit) 5-dk kova serisi + 24 s ardışık
// pencereden bant (medyan ± 3.5·MAD/0.6745, anomaly.ComputeHeapBand).
// YALNIZ GÖRÜNÜRLÜK: problem açmaz, bildirim yok (dilim 2 ayrı Onay).
//
// Dürüstlük: pods boşsa kart HİÇ çizilmez (metrik akmıyor / JVM pod yok —
// boş küme kaybolur, sıfır göstermez); n < needBuckets → "baseline yok",
// bant çizilmez; başlık bandın kaynağını (24 s, n) ve deponun adını söyler.
// 2026-12-30 — grafik öteki runtime kartlarıyla aynı (PodLinesCard): bütün pod'lar,
// sabitlenen (yoksa en kötü) pod'un bandı alt–üst kenar arası DOLGU; bant / z / durum
// tablosu "pod'ları listele" penceresinde. Hata durumu tek satır (kart
// yok ≠ hata); ölmüş pod "sessiz · N dk önce" der.

/** `label` katalog anahtarı; metin StatusCell'de çözülür. */
export const HEAP_STATUS: Record<string, { icon: string; label: string; tone: string }> = {
  critical:    { icon: '●', label: 'ui.g.criticalDeviation', tone: 'b-err' },
  deviating:   { icon: '▲', label: 'ui.g.deviating', tone: 'b-warn' },
  ok:          { icon: '○', label: 'ui.g.withinBand', tone: 'b-gray' }, // v0.10.929 (K5) — sağlıklı = nötr
  no_baseline: { icon: '◌', label: 'ui.g.noBaseline', tone: 'b-gray' },
};

/** Odaklı pod'un bant kenarları (alt / üst, kesikli, arası dolu); bandı yoksa boş. SAF. */
export function heapBandEdges(focused: HeapBaselinePod | undefined, lang: Lang = currentLang()): RuntimeExtraLine[] {
  if (!focused || focused.band.status === 'no_baseline' || focused.series.length === 0) return [];
  const edge = (value: number) => focused.series.map(pt => ({ time: pt.t, value }));
  return [
    { label: t('ui.g.bandLow', lang), points: edge(focused.band.lower), color: 'var(--text3)', dashed: true, band: 'lo' },
    { label: tf('ui.g.bandHigh', lang, { a: shortPod(focused.pod) }), points: edge(focused.band.upper), color: 'var(--text3)', dashed: true, band: 'hi' },
  ];
}

/** Bant cümlesi — SAF (pin testli): kaynağı ve örnek sayısını söyler, yoksa neden yok. */
export function heapBandSentence(p: HeapBaselinePod | undefined, d: Pick<HeapBaselineResponse, 'needBuckets' | 'bucketSec' | 'historyHours'>, lang: Lang = currentLang()): string {
  if (!p) return '';
  if (p.band.status === 'no_baseline') {
    return tf('ui.g.noBaselineMinOfData', lang, { a: Math.round(d.needBuckets * d.bucketSec / 60) });
  }
  return tf('ui.g.bandConsecutiveHN', lang, { a: d.historyHours, b: p.band.n });
}

const heapPct = (v: number) => fmtPct(v, 0);

// ── v0.10.2148 (servis sekmeleri S9; plan K12 — operatör kararı 2026-11-14) ──
// ÖZET görünüm (`?rtview=summary`) "sınıra en yakın 5 pod": grafik yok, yalnız GC sonrası
// heap doluluğu en yüksek beş pod (heap-baseline yanıtının kendi % sınır
// değeri; yeni sorgu yok). "Hangi pod" sorusunun cevabı burada; pod başına
// çizgi + bant grafiği ve TÜM pod'ların tablosu varsayılan görünümdür
// (v0.10.2446; `?rtview=summary` bu özeti açar, eski kart aşağıda aynen).
export const NEAR_LIMIT_MAX = 5;

/** Sınıra en yakın pod'lar: son GC-sonrası doluluğa göre azalan; eşitlikte ada göre (kararlı). SAF. */
export function nearestToLimit(pods: readonly HeapBaselinePod[], max: number = NEAR_LIMIT_MAX): HeapBaselinePod[] {
  return [...pods].sort((a, b) => b.band.current - a.band.current || a.pod.localeCompare(b.pod)).slice(0, max);
}

const nearCols = (lang: Lang): ColumnDef<HeapBaselinePod>[] => [
  { id: 'pod',    label: 'Pod',        sortValue: r => r.pod,          naturalDir: 'asc', flex: true, minWidth: 200 },
  { id: 'last',   label: t('ui.g.lastOfLimit', lang), sortValue: r => r.band.current, numeric: true,  width: 120 },
  { id: 'band',   label: t('ui.g.band24h', lang), width: 120, keepWidth: true },
  { id: 'status', label: t('ui.f.hcState', lang),      sortValue: r => ({ critical: 3, deviating: 2, ok: 1, no_baseline: 0 }[r.band.status] ?? 0), numeric: true, width: 220 },
];

type HeapCardProps = {
  service: string;
  from: number; // unix ns — parent'ın çözülmüş penceresi (RQ anahtarı hizalı)
  to: number;
  onZoom?: (fromSec: number, toSec: number) => void;
  onZoomReset?: () => void;
};

function useHeapBaseline(service: string, from: number, to: number) {
  return useQuery({
    queryKey: ['svc-heap-baseline', service, from, to],
    queryFn: () => api.serviceHeapBaseline(service, from, to),
    enabled: !!service,
    staleTime: 60_000,
  });
}

/** Dedektörün gölge hükmü: "açılırdı" (Problem yazılmadı). İki görünümde de görünür. */
function VerdictBadge({ data }: { data: HeapBaselineResponse }) {
  const lang = useLang();
  if (!(data.mode !== 'off' && data.verdict?.wouldOpen)) return null;
  return (
    <span className="badge b-warn" title={tf('ui.g.detectorModePodZVs', lang, {
      s: data.verdict.source, m: data.verdict.mode, pod: data.verdict.pod ?? '', z: fmtFixed(data.verdict.z, 1),
      cur: heapPct(data.verdict.current), med: heapPct(data.verdict.median), at: fmtClock(data.verdict.at * 1000), p: data.verdict.wouldP1 ? 'P1' : 'P2',
    })}>
      ◐ {t('ui.f.shadowWould', lang)} · {data.verdict.pod}{data.verdict.wouldP1 ? ' · P1' : ''}
    </span>
  );
}

/** Durum hücresi: rozet + kaç kova / neden bant yok / ne zamandır sessiz. */
function StatusCell({ p, data }: { p: HeapBaselinePod; data: HeapBaselineResponse }) {
  const lang = useLang();
  const st = HEAP_STATUS[p.band.status] ?? HEAP_STATUS.no_baseline;
  const noBand = p.band.status === 'no_baseline';
  const silentAfter = 3 * data.bucketSec; // son kova bundan eskiyse "sessiz"
  const silentFor = p.lastTs > 0 ? Math.max(0, data.to / 1e9 - p.lastTs - data.bucketSec) : 0;
  return (
    <td>
      <span className={`badge ${st.tone}`}>{st.icon} {t(st.label, lang)}</span>
      {!noBand && p.band.status !== 'ok' && <span className="cell-faint"> · {tf('mlRecord.gate.buckets', lang, { n: p.band.dwell })}</span>}
      {noBand && <span className="cell-faint"> · {heapBandSentence(p, data, lang)}</span>}
      {silentFor > silentAfter && <span className="cell-faint"> · {tf('ui.f.silentAgo', lang, { m: Math.round(silentFor / 60) })}</span>}
    </td>
  );
}

function HeapNearLimit({ service, from, to }: HeapCardProps) {
  const lang = useLang();
  const q = useHeapBaseline(service, from, to);
  const [params] = useSearchParams();
  const data = q.data ?? undefined;
  const pods = useMemo(() => data?.pods ?? [], [data]);
  const rows = useMemo(() => nearestToLimit(pods), [pods]);
  // Hook koşulsuz, erken dönüşlerin ÜSTÜNDE (useDataTable kuralı).
  const cols = useMemo(() => nearCols(lang), [lang]);
  const dt = useDataTable<HeapBaselinePod>({
    storageKey: 'service-heap-near-limit', columns: cols, rows,
    initialSort: { id: 'last', dir: 'desc' },
  });
  const linesSearch = (() => {
    const p = new URLSearchParams(params);
    const v = rtViewParam({ ...parseRtView(params.get('rtview')), lines: true });
    if (v) p.set('rtview', v); else p.delete('rtview');
    const q = p.toString();
    return q ? `?${q}` : '';
  })();
  const table = (body: ReactNode) => (
    <div className="table-wrap">
      <table {...dt.tableProps}>
        <DataTableColgroup dt={dt} />
        <DataTableHead dt={dt} />
        <tbody>{body}</tbody>
      </table>
    </div>
  );
  const title = tf('ui.g.podsClosestToTheLimit', lang, { a: NEAR_LIMIT_MAX });
  if (q.isError) { // hata ≠ boş küme: sessizce kaybolmaz
    return (
      <div className="card" data-testid="heap-baseline-error">
        <div className="ov-card-h"><h3>{title}</h3></div>
        <div className="ov-card-b heap-near-b">
          {table(<DataTableState dt={dt} kind="error"
            message={tf('ui.g.theHeapBandCouldNot', lang, { a: q.error instanceof Error ? q.error.message : String(q.error) })} />)}
        </div>
      </div>
    );
  }
  if (!data || pods.length === 0) return null; // metrik akmıyor / JVM pod yok → kart yok
  const sourceName = data.source === 'vm' ? 'VictoriaMetrics' : 'ClickHouse';
  return (
    <div className="card rt-grid__wide" data-testid="heap-near-limit-card">
      <div className="ov-card-h">
        <h3>{title}</h3>
        <span className="rt-view-note">
          <span>{rows.length} / {pods.length} pod</span>
          {data.truncated > 0 && <span>· {tf('ui.f.podsCut', lang, { c: data.truncated })}</span>}
          {data.capped && <span className="badge b-warn" title={t('ui.t.sourceRowCapWas', lang)}>{t('ui.t.sourceRowCap', lang)}</span>}
          <VerdictBadge data={data} />
          <Link replace to={{ search: linesSearch }}>{t('ui.t.allPodsBandChart', lang)}</Link>
        </span>
      </div>
      <div className="ov-card-b heap-near-b">
        {table(dt.sortedRows.map(p => (
          <tr key={p.pod}>
            <td className="mono">{p.pod}</td>
            <td className={`num ${p.band.current >= 90 ? 'cell-err' : p.band.current >= 75 ? 'cell-warn' : ''}`}>{heapPct(p.band.current)}</td>
            <td className="num">{p.band.status === 'no_baseline' ? '—' : `${heapPct(p.band.lower)}–${heapPct(p.band.upper)}`}</td>
            <StatusCell p={p} data={data} />
          </tr>
        )))}
        <div className="kc-line heap-near-foot">
          {tf('ui.f.heapFoot', lang, { m: Math.round(data.bucketSec / 60), h: data.historyHours, s: sourceName })}
        </div>
      </div>
    </div>
  );
}

/** Görünüm seçimi URL'den (`?rtview`): varsayılan tüm pod'lar (eski kart), `summary` özet. */
export function HeapBaselineCard(props: HeapCardProps) {
  const [params] = useSearchParams();
  return parseRtView(params.get('rtview')).lines ? <HeapBaselineLines {...props} /> : <HeapNearLimit {...props} />;
}

const bandCols = (lang: Lang): ColumnDef<HeapBaselinePod>[] => [
  { id: 'pod',    label: 'Pod',        sortValue: r => r.pod,          naturalDir: 'asc', flex: true, minWidth: 220 },
  { id: 'last',   label: t('panelEd.rank.last', lang),        sortValue: r => r.band.current, numeric: true,     width: 80 },
  { id: 'band',   label: t('ui.g.band24h', lang), width: 120, keepWidth: true },
  { id: 'z',      label: 'z',          sortValue: r => r.band.status === 'no_baseline' ? -99 : r.band.z, numeric: true, width: 70 },
  { id: 'status', label: t('ui.f.hcState', lang),      sortValue: r => ({ critical: 3, deviating: 2, ok: 1, no_baseline: 0 }[r.band.status] ?? 0), numeric: true, width: 220 },
];

/** Kartın pod penceresi: bant, z ve durum bütün pod'larla; satır pod'u sabitler. */
function HeapPodTable({ data, q, focused, onPick }: { data: HeapBaselineResponse; q: string; focused?: HeapBaselinePod; onPick: (pod: string) => void }) {
  const lang = useLang();
  const cols = useMemo(() => bandCols(lang), [lang]);
  const rows = useMemo(() => (q ? data.pods.filter(p => p.pod.toLowerCase().includes(q)) : data.pods), [data, q]);
  const dt = useDataTable<HeapBaselinePod>({
    storageKey: 'service-heap-baseline', columns: cols, rows, initialSort: { id: 'status', dir: 'desc' },
  });
  return (
    <div className="table-wrap">
      <table {...dt.tableProps}>
        <DataTableColgroup dt={dt} />
        <DataTableHead dt={dt} />
        <tbody>
          {rows.length === 0 && <DataTableState dt={dt} kind="empty" message={t('rt.pl.noMatch', lang)} />}
          {dt.sortedRows.map(p => {
            const noBand = p.band.status === 'no_baseline';
            return (
              <tr key={p.pod} {...rowActivation(() => onPick(p.pod))}
                  className={focused?.pod === p.pod ? 'cv-row row-selected' : 'cv-row'}
                  aria-current={focused?.pod === p.pod ? 'true' : undefined}>
                <td className="mono" title={p.pod}><MiddleEllipsis text={p.pod} tail={16} /></td>
                <td className="num">{heapPct(p.band.current)}</td>
                <td className="num">{noBand ? '—' : `${heapPct(p.band.lower)}–${heapPct(p.band.upper)}`}</td>
                <td className="num">{noBand ? '—' : decimal(p.band.z, lang)}</td>
                <StatusCell p={p} data={data} />
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

function HeapBaselineLines({ service, from, to, onZoom, onZoomReset }: HeapCardProps) {
  const lang = useLang();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const q = useHeapBaseline(service, from, to);
  const deploysQ = useServiceDeploys(service, from, to);
  const deployNs = useMemo(() => {
    const d = deploysQ.data;
    return d && d.length ? d.map(x => x.timeUnixNs) : undefined;
  }, [deploysQ.data]);
  const { pinned } = useRuntimeFocus();
  const data = q.data ?? undefined;
  const pods = useMemo(() => data?.pods ?? [], [data]);
  const pinnedPod = resolvePod(pods.map(p => p.pod), pinned);
  const focused = pods.find(p => p.pod === pinnedPod) ?? pods.find(p => p.pod === data?.worst) ?? pods[0];
  const lines = useMemo<PodSeries[]>(
    () => pods.map(p => ({ label: p.pod, pod: p.pod, points: p.series.map(pt => ({ time: pt.t, value: pt.v })) })), [pods]);
  const edges = useMemo(() => heapBandEdges(focused, lang), [focused, lang]);

  const title = t('rt.card.heapAfterGc', lang);
  if (q.isError) { // hata ≠ boş küme: sessizce kaybolmaz (ship checklist #8)
    return (
      <div className="card" data-testid="heap-baseline-error">
        <div className="ov-card-h"><h3>{title}</h3></div>
        <div role="alert"><Empty icon="!" title={tf('ui.g.theHeapBandCouldNot', lang, { a: q.error instanceof Error ? q.error.message : String(q.error) })} /></div>
      </div>
    );
  }
  if (!data || pods.length === 0) return null; // metrik akmıyor / JVM pod yok → kart yok

  const sourceName = data.source === 'vm' ? 'VictoriaMetrics' : 'ClickHouse';
  const summary = () => {
    const p = new URLSearchParams(params);
    p.set('rtview', rtViewParam({ ...parseRtView(params.get('rtview')), lines: false }));
    navigate({ search: `?${p}` }, { replace: true });
  };
  return (
    <PodLinesCard
      testId="heap-baseline-card"
      title={title}
      info={[
        heapBandSentence(focused, data, lang),
        tf('ui.f.bandFoot', lang, { h: data.historyHours, m: Math.round(data.bucketSec / 60), s: sourceName }),
        data.mode === 'shadow' || data.mode === 'on'
          ? t(data.mode === 'on' ? 'ui.f.modeOn' : 'ui.f.modeShadow', lang)
          : t('ui.t.problemModeOffSettings', lang),
      ].filter(Boolean).join(' · ')}
      badges={<>
        {data.truncated > 0 && <span className="badge b-warn">{tf('ui.f.podsCut', lang, { c: data.truncated })}</span>}
        {data.capped && <span className="badge b-warn" title={t('ui.t.sourceRowCapWas', lang)}>{t('ui.t.sourceRowCap', lang)}</span>}
        <VerdictBadge data={data} />
      </>}
      storageKey="service-heap-baseline-chart"
      unit="%"
      service={service} from={from} to={to}
      pods={lines}
      extra={edges}
      status="ready"
      deploys={deployNs}
      smooth={false}
      summary={false}
      menu={[{ key: 'pods', label: t('rt.pl.summaryOnly', lang), onClick: summary }]}
      onZoom={onZoom}
      onZoomReset={onZoomReset}
      renderList={o => (
        <PodListShell open={o.open} onOpenChange={o.onOpenChange} title={title} count={pods.length}>
          {find => <HeapPodTable data={data} q={find} focused={focused} onPick={o.onPick} />}
        </PodListShell>
      )}
    />
  );
}

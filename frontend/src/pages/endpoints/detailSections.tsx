import { useMemo, useState } from 'react';
import { Link, useLocation, useSearchParams } from 'react-router';
import { Card, PanelTitle, SectionUnavailable, SegmentedControl } from '@/components/ui';
import { Spinner, Empty } from '@/components/Spinner';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableState, type DataTableStateProps,
} from '@/components/ui/DataTable';
import { useEndpointSplit, useEndpointDownstream, useEndpointCallers, useOracleFunctionCodes } from '@/lib/queries';
import { fmtNum, tsLong, fmtMs, fmtPct } from '@/lib/utils';
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import type { DataTableColumn } from '@/lib/dataTable';
import type { EndpointDetail, EndpointSplitValue, EndpointCaller, EndpointFailingTrace } from '@/lib/types';
import { functionCodeOpSuffix, functionCodeTitle } from '@/lib/oracleFunctionOps';
import { BusinessCode } from '@/components/coremetry/BusinessCode'; // v0.10.2525 — iş kodları sözlüğü
import { EntityLink } from '@/components/coremetry/entity/EntityLink';

// v0.9.874 (tutarlılık denetimi BT10) — aynı dosyadaki Split ve Callers
// tabloları çoktan primitifteydi, bu kalmıştı. Kolon genişlikleri elle
// yazılmış <th style={{width}}>'lerden AYNEN alındı; Error kolonu esner.
const FAILING_TRACE_COLS: DataTableColumn<EndpointFailingTrace>[] = [
  { id: 'time',     label: 'Time',     sortValue: t => t.timeNs,     width: 150 }, // v0.10.2512 — tam tarih 96 px'e sığmıyordu
  { id: 'trace',    label: 'Trace',    sortValue: t => t.traceId,    naturalDir: 'asc', width: 150 },
  { id: 'error',    label: 'Error',    sortValue: t => t.statusMsg || t.spanName, naturalDir: 'asc', flex: true },
  { id: 'duration', label: 'Duration', sortValue: t => t.durationMs, numeric: true, width: 92 },
];
import { trimHistogram, type EndpointRef } from './endpointParam';
import { traceHref } from '@/lib/traceHref';
import { seriesPalette } from '@/lib/chartFmt';
import { useThemeTick } from '@/lib/useThemeTick';
import { t, tf, useLang, type Lang } from '@/lib/i18n'; // v0.10.2305 — kalan Türkçe metinler arayüz dilinde (TR aynı)

// labelled — kolon başlıkları arayüz dilinde: şema İngilizce etiketi taşır, ekrana giden etiket
// katalogdan. Anahtarı olmayan kolon (P50 / P95 / P99) aynen kalır.
function labelled<T>(cols: DataTableColumn<T>[], keys: Record<string, string>, lang: Lang): DataTableColumn<T>[] {
  return cols.map(c => (keys[c.id] ? { ...c, label: t(keys[c.id], lang) } : c));
}
const FAILING_TRACE_LABELS: Record<string, string> = {
  time: 'excAll.col.time', trace: 'trio.col.trace', error: 'aiObs.drawer.error', duration: 'trio.col.dur',
};

// v0.10.929 (K5) — "Where the time goes" içinde `db` bir KATEGORİ, sapma
// değil: --warn (uyarı) yerine seri paletinden sabit yuva (mor — mavi
// vurgulu service/messaging kardeşlerinden ve durum renklerinden ayrık;
// KindBadge emsali: kategori = sabit seri yuvası). Satır ve "backends"
// listesi aynı rengi taşır.
const DB_SERIES_SLOT = 6;

// detailSections — the /endpoint page's body (v0.9.839).
//
// PROMOTED, not copied: these six sections were the body of
// pages/endpoints/DetailDrawer.tsx (v0.8.360 → v0.9.311). The drawer
// SHELL is gone — a row click now navigates to a full page — and the
// sections moved here whole. Behaviour is unchanged section by section;
// what changed is the room they get.
//
// The seventh, CallersSection, is new (operator ask): the /databases
// caller table, on the endpoint surface.
//
// Every section keeps the drawer's NULL TOLERANCE contract: a failed
// section renders its own fallback line, never blanks its neighbours.

// v0.9.1365 — PanelTitle BURADAN TAŞINDI (`components/ui`). Bu nüsha `right`
// yuvasını taşıyan, GELİŞMİŞ olanıydı; `pages/DatabaseDetail.tsx:452`
// kopyası onu kaybetmişti. Terfi bu sürüme yapıldı.
// v0.9.1364 — SectionUnavailable BURADAN TAŞINDI (`components/ui`). Nüsha
// `slowqueries/StmtDetailDrawer.tsx:161` ile BAYT BAYT aynıydı; iki kopyanın
// tek eve çekilmesi çıktıyı değiştirmiyor.

// fmtMsShort — log-bin axis labels: µs under 1ms, one decimal under
// 10ms, whole ms to 1s, seconds above.
function fmtMsShort(v: number): string {
  return fmtMs(v < 10 ? Number(v.toPrecision(2)) : v);
}

// HistogramSection — 1-D latency distribution as plain div bars
// (LogsHistogram precedent — no chart dep for a ≤28-bar static
// histogram; uPlot buys crosshair/zoom we don't need here and its
// x-scale is time-shaped). Bin i covers (bins[i-1], bins[i]] ms on the
// heatmap's log grid; native title tooltips carry the exact range.
export function HistogramSection({ detail }: { detail: EndpointDetail }) {
  const lang = useLang();
  const h = detail.histogram;
  const hist = useMemo(
    () => (h ? trimHistogram(h.bins, h.counts) : { bins: [], counts: [] }),
    [h],
  );
  const total = useMemo(() => hist.counts.reduce((s, c) => s + c, 0), [hist]);
  const max = useMemo(() => Math.max(...hist.counts, 1), [hist]);
  const sampled = h?.samplingRate !== undefined && h.samplingRate > 0 && h.samplingRate < 1;
  return (
    <Card header={
      <PanelTitle sub={t('ep.hist.sub', lang)}>
        {t('ep.hist.title', lang)}
        {sampled && (
          <span className="badge b-gray" style={{ fontSize: 9, marginLeft: 6 }}
            title={tf('ep.hist.sampledTitle', lang, { v: Math.round(1 / (h!.samplingRate as number)) })}>
            {t('std.sampled', lang)} ×{Math.round(1 / (h!.samplingRate as number))}
          </span>
        )}
      </PanelTitle>
    }>
      {!h && <SectionUnavailable what={t('ep.hist.what', lang)} />}
      {h && hist.counts.length === 0 && (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>{t('ep.hist.empty', lang)}</div>
      )}
      {h && hist.counts.length > 0 && (
        <>
          <div style={{
            display: 'flex', alignItems: 'flex-end', gap: 2,
            height: 130, padding: '0 2px',
            borderBottom: '1px solid var(--border)',
          }}>
            {hist.counts.map((c, i) => {
              const lo = i > 0 ? hist.bins[i - 1] : 0;
              return (
                <div key={i}
                  title={tf('ep.hist.bar', lang, { v: fmtNum(c), a: fmtMsShort(lo), b: fmtMsShort(hist.bins[i]) })}
                  style={{
                    flex: 1, minWidth: 3,
                    height: `${Math.max(c > 0 ? 3 : 0, (c / max) * 100)}%`,
                    background: 'var(--accent)', opacity: 0.85,
                    borderRadius: '2px 2px 0 0',
                  }} />
              );
            })}
          </div>
          <div style={{
            display: 'flex', justifyContent: 'space-between',
            fontSize: 9, color: 'var(--text3)', fontFamily: 'var(--font-mono)',
            marginTop: 2,
          }}>
            <span>{fmtMsShort(hist.bins.length > 1 ? hist.bins[0] : 0)}</span>
            {hist.bins.length > 2 && <span>{fmtMsShort(hist.bins[Math.floor(hist.bins.length / 2)])}</span>}
            <span>{fmtMsShort(hist.bins[hist.bins.length - 1])}</span>
          </div>
          <div style={{ fontSize: 10, color: 'var(--text3)', marginTop: 4 }}>
            {tf('ep.hist.foot', lang, { v: fmtNum(total) })}
          </div>
        </>
      )}
    </Card>
  );
}

// StatusSection — class pills + per-code chips.
export function StatusSection({ detail }: { detail: EndpointDetail }) {
  const lang = useLang();
  const st = detail.statusBreakdown;
  const codes = useMemo(() => {
    if (!st) return [];
    return Object.entries(st.codes)
      .sort((a, b) => b[1] - a[1])
      .slice(0, 8);
  }, [st]);
  const classTotal = st ? st.http2xx + st.http3xx + st.http4xx + st.http5xx : 0;
  // The mockup's proportion bars: a class list without shares reads as
  // "there are some 5xx", which is not the question. Shares are of the
  // CLASSED spans, not of all calls — spans with no http.status_code
  // are outside this section by definition (see the empty state).
  const bars: Array<{ label: string; n: number; cls: string; color: string }> = st ? [
    // v0.10.929 (K5) — 2xx ROZETİ sağlıklı hâl: nötr (b-gray). Çubuk bir
    // VERİ serisi olarak yeşil kalır (var(--ok)).
    { label: '2xx', n: st.http2xx, cls: 'b-gray', color: 'var(--ok)' },
    { label: '3xx', n: st.http3xx, cls: 'b-gray', color: 'var(--text3)' },
    { label: '4xx', n: st.http4xx, cls: 'b-warn', color: 'var(--warn)' },
    { label: '5xx', n: st.http5xx, cls: 'b-err', color: 'var(--err)' },
  ].filter(b => b.n > 0) : [];
  return (
    <Card header={<PanelTitle>{t('ep.status.title', lang)}</PanelTitle>}>
      {!st && <SectionUnavailable what={t('ep.status.title', lang)} />}
      {st && classTotal === 0 && (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>
          {t('ep.status.none', lang)}
        </div>
      )}
      {st && classTotal > 0 && (
        <>
          {bars.map(b => (
            <div key={b.label} style={{
              display: 'flex', alignItems: 'center', gap: 8, margin: '3px 0', fontSize: 11.5,
            }}>
              <span className={`badge ${b.cls}`} style={{ fontSize: 9, flex: '0 0 42px' }}>
                {b.label}
              </span>
              <div style={{
                flex: 1, height: 12, borderRadius: 3,
                background: 'color-mix(in srgb, var(--text3) 15%, transparent)',
              }}>
                <div style={{
                  width: `${(b.n / classTotal) * 100}%`, height: '100%',
                  background: b.color, opacity: 0.75, borderRadius: 3,
                }} />
              </div>
              <span className="mono" style={{
                flex: '0 0 96px', textAlign: 'right', color: 'var(--text2)',
              }}>
                {fmtNum(b.n)} · {fmtPct((b.n / classTotal) * 100, 1)}
              </span>
            </div>
          ))}
          <div style={{
            display: 'flex', flexWrap: 'wrap', gap: 8, marginTop: 8,
            fontSize: 10.5, color: 'var(--text2)',
          }}>
            {codes.map(([code, cnt]) => (
              <span key={code} className="mono"
                title={tf('ep.status.code', lang, { v: fmtNum(cnt), c: code })}>
                {code}×{fmtNum(cnt)}
              </span>
            ))}
          </div>
        </>
      )}
    </Card>
  );
}

// ExceptionsSection — top exception types ON this route's spans.
export function ExceptionsSection({ detail }: { detail: EndpointDetail }) {
  const lang = useLang();
  const exs = detail.topExceptions;
  return (
    <Card header={<PanelTitle sub={t('ep.exc.sub', lang)}>{t('ep.exc.title', lang)}</PanelTitle>}>
      {!exs && <SectionUnavailable what={t('ep.exc.what', lang)} />}
      {exs && exs.length === 0 && (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>
          {t('ep.exc.none', lang)}
        </div>
      )}
      {exs && exs.length > 0 && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
          {exs.map(ex => (
            <div key={ex.fingerprint + ex.type} style={{
              display: 'flex', alignItems: 'baseline', gap: 8, fontSize: 11.5,
            }}>
              <span className="badge b-err" style={{ fontSize: 9, flexShrink: 0 }}>
                ×{fmtNum(ex.count)}
              </span>
              <Link to={`/problems?tab=open&exception=${encodeURIComponent(ex.fingerprint)}`}
                className="mono" style={{ color: 'var(--accent2)', flexShrink: 0 }}
                title={tf('ep.exc.open', lang, { v: tsLong(ex.lastSeenNs) })}>
                {ex.type}
              </Link>
              <span style={{
                color: 'var(--text3)', overflow: 'hidden',
                textOverflow: 'ellipsis', whiteSpace: 'nowrap',
              }} title={ex.message}>
                {ex.message || t('ep.exc.noMsg', lang)}
              </span>
            </div>
          ))}
          <div style={{ fontSize: 10, color: 'var(--text3)' }}>
            {t('ep.exc.foot', lang)}
          </div>
        </div>
      )}
    </Card>
  );
}

// AllMethodsBadge — 2026-12-18 (EP-3): sayfa bir method'a daralmışken
// daralamayan bölümün işareti (ör. örnek trace'ler: kaynak MV'de method yok).
export function AllMethodsBadge() {
  const lang = useLang();
  return (
    <span className="badge b-gray" title={t('ep.allMethodsTitle', lang)}>
      {t('ep.allMethods', lang)}
    </span>
  );
}

// FailingTracesSection — direct /trace pivots, worst first, plus the
// slow/error exemplars off the metrics rollup.
export function FailingTracesSection({ detail }: { detail: EndpointDetail }) {
  const lang = useLang();
  const traces = detail.failingTraces;
  const ex = detail.exemplars;
  const columns = useMemo(() => labelled(FAILING_TRACE_COLS, FAILING_TRACE_LABELS, lang), [lang]);
  const dt = useDataTable<EndpointFailingTrace>({
    storageKey: 'endpoint-failing-traces', columns,
    rows: traces ?? [], initialSort: { id: 'time', dir: 'desc' },
  });
  // v0.10.954 — tablo standardı T12: bölüm yükü gelmediyse (NULL TOLERANCE:
  // bölüm düştü) hata, boşsa boş — ikisi de tablonun İÇİNDE, başlık durur.
  // Eski "unavailable for this window" genel bir hata cümlesiydi.
  const tableState: Omit<DataTableStateProps<EndpointFailingTrace>, 'dt'> = !traces
    ? { kind: 'error' }
    : { kind: 'empty', message: t('ep.noErrSpans', lang) };
  return (
    <Card header={
      <PanelTitle sub={t('ep.fail.sub', lang)} right={
        (ex?.slowTraceId || ex?.errorTraceId) ? (
          <span style={{ fontSize: 11 }}>
            {/* 2026-12-18 (EP-3) — örnek trace'ler spanmetrics_1m'den: method boyutu yok. */}
            {detail.exemplarsAllMethods && <><AllMethodsBadge />{' '}</>}
            {ex?.slowTraceId && (
              <Link to={traceHref(ex.slowTraceId)}
                style={{ color: 'var(--warn)', marginRight: 10 }}
                title={t('ep.fail.slowTitle', lang)}>
                {t('ep.fail.slow', lang)}
              </Link>
            )}
            {ex?.errorTraceId && (
              <Link to={traceHref(ex.errorTraceId)}
                style={{ color: 'var(--err)' }}
                title={t('ep.fail.errTitle', lang)}>
                {t('ep.fail.err', lang)}
              </Link>
            )}
          </span>
        ) : undefined
      }>{t('ep.fail.title', lang)}</PanelTitle>
    }>
      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map(ft => (
              <tr key={ft.traceId}>
                <td className="mono cell-faint">
                  {tsLong(ft.timeNs)}
                </td>
                <td>
                  <Link to={traceHref(ft.traceId)}
                    className="mono" style={{ fontSize: 11, color: 'var(--accent2)' }}
                    title={tf('ep.fail.openTrace', lang, { v: ft.traceId })}>
                    {ft.traceId.slice(0, 16)}… →
                  </Link>
                </td>
                {/* v0.10.943 — hata metni satırın asıl içeriği: 11.5px düştü, ikincil ton almadı. */}
                <td style={{ maxWidth: 0 }} title={ft.statusMsg || ft.spanName}>
                  {ft.httpStatus ? (
                    <span className={`badge ${ft.httpStatus >= 500 ? 'b-err' : 'b-warn'}`}
                      style={{ fontSize: 9, marginRight: 6 }}>
                      {ft.httpStatus}
                    </span>
                  ) : null}
                  {ft.statusMsg || ft.spanName}
                  {ft.errorSpans > 1 ? ` · ${tf('ep.fail.errSpans', lang, { v: ft.errorSpans })}` : ''}
                </td>
                <td className="num">{fmtMs(ft.durationMs)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  );
}

// withEnvParam — SAF: mevcut sorguya ?env= yazar (diğer parametreler korunur).
export function withEnvParam(search: string, env: string): string {
  const n = new URLSearchParams(search);
  n.set('env', env);
  return `?${n.toString()}`;
}

// ENDPOINT_SPLIT_DIMS mirrors the backend whitelist
// (chstore.EndpointSplitDims — endpoints_detail.go). Keep in lockstep:
// an id missing there 400s loudly with the allowed list.
const ENDPOINT_SPLIT_DIMS = [
  'deployment.environment',
  'function_code',
  'host.name',
  'http.method',
  'http.status_code',
  'k8s.pod.name',
  'peer.service',
  'service.version',
  'span.kind',
  'status_code',
] as const;

// 2026-12-19 (1440 px'te "Err…" / "Err …" kırpık başlıklar) — kart yarım genişlik (~554 px
// tablo); Value esneyen kolon (taban 160), altı sayı kolonu 394 px'i paylaşıyor. Eskiden
// genişlikler tabansızdı ve sığdırma hepsini orantılı daraltıp Errors'ı 63 px'e indiriyordu
// (başlık 66 px ister). minWidth = başlığın ÖLÇÜLEN ihtiyacı, SIRALI hâlde (▼ ok ↕'dan geniş):
// 12+12 dolgu + ok 15 + metin (600 11px: Calls 26 · Errors 32 · Err % 29 · Avg 20 · P50/P99 21).
// Gövde de sığmalı (tarayıcıda ölçüldü): süre hücreleri ev biçimiyle ("313 ms", "1.23 min") 76 px,
// yüzde rozeti ("2.22%") 72 px ister; Value tabanı 100 (ortam / kod değerleri kısa, uzunu kısalır):
// 100 + 66 + 72 + 72 + 76×3 = 538 px; kenar çubuğu açık 1440 px'te tablo 542-554 px, kolon gizlenmez.
const SPLIT_COLS: DataTableColumn<EndpointSplitValue>[] = [
  { id: 'value',     label: 'Value',  sortValue: r => r.value,     naturalDir: 'asc', width: 160, minWidth: 100 },
  { id: 'calls',     label: 'Calls',  sortValue: r => r.calls,     numeric: true, width: 70, minWidth: 66 },
  { id: 'errors',    label: 'Errors', sortValue: r => r.errors,    numeric: true, width: 72, minWidth: 72 },
  { id: 'errorRate', label: 'Err %',  sortValue: r => r.errorRate, numeric: true, width: 74, minWidth: 72 },
  { id: 'avgMs',     label: 'Avg',    sortValue: r => r.avgMs,     numeric: true, width: 78, minWidth: 76 },
  { id: 'p50Ms',     label: 'P50',    sortValue: r => r.p50Ms ?? 0, numeric: true, width: 78, minWidth: 76 },
  { id: 'p99Ms',     label: 'P99',    sortValue: r => r.p99Ms,     numeric: true, width: 78, minWidth: 76 },
];

// Başlıklar 72 px'lik sayı kolonlarına sığmalı: "Hata %" (39 px metin) ve "Çağrı" (29 px) sıralı
// hâlde taşıyor, o yüzden burada "Oran" ve "Adet".
const SPLIT_LABELS: Record<string, string> = {
  value: 'ep.col.value', calls: 'ep.col.splitCalls', errors: 'ep.tile.errors', errorRate: 'ep.col.splitErr', avgMs: 'dbDetail.tile.avg',
};

// SplitSection — pick a whitelisted attribute, get its top-10 values
// with RED each. Fetches ONLY once a dimension is picked (enabled gate
// in useEndpointSplit) so loading the page costs nothing here.
export function SplitSection({ refObj, from, to, env, cluster, method }: {
  refObj: EndpointRef; from: number; to: number; env?: string; cluster?: string;
  /** 2026-12-18 (EP-3) — sayfanın method kapsamı (endpointScopeMethod); yoksa tüm methodlar. */
  method?: string;
}) {
  const lang = useLang();
  const loc = useLocation();
  // v0.9.1085 (operatör isteği): "break down by kısmında
  // deployment.environment varsa default o kalsın" — boyut listede
  // olduğu sürece sayfa onunla açılır (tek sınırlı split sorgusu peşin
  // koşar; tembel-fetch diğer seçimler için aynen durur). Liste değişir
  // de boyut düşerse varsayılan sessizce eski "seçilmedi"ye döner.
  const [by, setBy] = useState<string>(
    (ENDPOINT_SPLIT_DIMS as readonly string[]).includes('deployment.environment')
      ? 'deployment.environment' : '');
  const splitQ = useEndpointSplit(by ? {
    service: refObj.service, path: refObj.path, by, from, to,
    ...(refObj.sig ? { sig: '1' as const } : {}),
    ...(env ? { env } : {}),
    ...(cluster ? { cluster } : {}),
    ...(method ? { method } : {}),
  } : null);
  const rows = splitQ.data?.values ?? [];
  // v0.10.1003 — function_code kırılımında değer, Oracle operasyon adıyla
  // etiketlenir (sözlük yalnız bu boyut seçiliyken çekilir; 5 dk taze).
  const fnDictQ = useOracleFunctionCodes(by === 'function_code');
  const fnDict = by === 'function_code' ? fnDictQ.data : undefined;
  const columns = useMemo(() => labelled(SPLIT_COLS, SPLIT_LABELS, lang), [lang]);
  const dt = useDataTable<EndpointSplitValue>({
    storageKey: 'endpoint-split',
    columns,
    rows,
    initialSort: { id: 'calls', dir: 'desc' },
  });
  // v0.10.954 — tablo standardı T12: boyut seçilince tablo hep çizilir;
  // yükleniyor / hata / boş tablonun İÇİNDE, başlık durur. "Pick a
  // dimension" kapısı dışarıda kalır (sorgu yok). Hata metni geneldi.
  // Hata, önbellekteki bayat satırları da gizler (showRows): odak/yeniden-
  // bağlanma refetch'i düşerse eski değerler hata işaretsiz kalmasın.
  const showRows = !splitQ.isError && rows.length > 0;
  const tableState: Omit<DataTableStateProps<EndpointSplitValue>, 'dt'> =
    splitQ.isPending ? { kind: 'loading' }
    : splitQ.isError ? { kind: 'error' }
    : { kind: 'empty', message: tf('ep.splitEmpty', lang, { by }) };
  return (
    <Card header={
      <PanelTitle sub={t('ep.split.sub', lang)}>{t('ep.split.title', lang)}</PanelTitle>
    }>
      {/* Small fixed whitelist → plain <select> per the picker rule. */}
      <select value={by} onChange={e => setBy(e.target.value)}
        style={{ fontSize: 12, marginBottom: 8 }}
        title={t('ep.split.selTitle', lang)}>
        <option value="">{t('ep.split.pick', lang)}</option>
        {ENDPOINT_SPLIT_DIMS.map(d => (
          <option key={d} value={d}>{d}</option>
        ))}
      </select>
      {!by && (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>
          {t('ep.split.hint', lang)}
        </div>
      )}
      {by && (
        <div className="table-wrap">
          <table {...dt.tableProps}>
            <DataTableColgroup dt={dt} />
            <DataTableHead dt={dt} />
            <tbody>
              {!showRows ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map((r, i) => {
                // v0.10.929 (K5) — eşikler aynı; yalnız sağlıklı dal nötr (b-gray).
                const errCls = r.errorRate >= 5 ? 'b-err' : r.errorRate >= 1 ? 'b-warn' : 'b-gray';
                return (
                  <tr key={`${r.value}|${i}`}>
                    <td className="mono" title={functionCodeTitle(r.value, fnDict)}>
                      {/* v0.10.1201 (operatör: deployment ile süz) — env değeri sayfayı
                          o ortama daraltır (?env=, Topbar ortam seçicisiyle aynı süzgeç). */}
                      {by === 'deployment.environment' && r.value
                        ? <Link to={withEnvParam(loc.search, r.value)} title={tf('ep.narrowEnv', lang, { v: r.value })}>{r.value}</Link>
                        : by === 'function_code' && r.value
                          // v0.10.2525 — "FN1 · Sözlük adı" + Oracle operasyon adı (varsa)
                          ? <><BusinessCode kind="function" code={r.value} />{functionCodeOpSuffix(r.value, fnDict)}</>
                          : r.value}
                    </td>
                    <td className="num">{fmtNum(r.calls)}</td>
                    <td className="num">{fmtNum(r.errors)}</td>
                    <td className="num">
                      <span className={`badge ${errCls}`} style={{ fontSize: 9 }}>
                        {percent(r.errorRate, lang, { from: 'pct' })}
                      </span>
                    </td>
                    {/* 2026-12-19 — ham "312.6ms" dar kolonda "312.…" diye kırpılıyordu; süreler
                        ev biçimiyle (lib/format/duration: "313 ms", "48.2 s"), liste sayfasıyla aynı. */}
                    <td className="num">{duration(r.avgMs, lang)}</td>
                    <td className="num">{r.p50Ms != null ? duration(r.p50Ms, lang) : '—'}</td>
                    <td className="num">{duration(r.p99Ms, lang)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  );
}

// WhereTheTimeGoesSection — v0.9.311 (brief N4).
//
// The drill-down could say a route's p99 was 900ms and not where those
// 900ms went. This splits the route's time across what it calls, and —
// separately — how much of it is spent in a database at ANY depth.
//
// The two lists are NEVER summed. `downstream` holds direct children,
// which sum to the sampled entry duration; `backends` holds DB time
// found anywhere below, which is already INSIDE those children. Live
// data made that split necessary: a gateway route's 659ms had one
// direct child (account-service, 645ms) whose own child was a 623ms
// Oracle query. "645ms in account-service" is true and nearly useless.
//
// v0.9.839 — the Callers TAB is gone. This payload's caller list is
// sampled from the route's SLOWEST traces, which is the right lean for
// a latency question and the wrong one for "who calls me": it ranks the
// caller with the worst traces as if it had the most traffic.
// CallersSection below answers that question from an unbiased sample.
// Two caller lists on one page that disagree would be exactly the class
// of on-screen contradiction v0.9.306 was cut to remove.
export function WhereTheTimeGoesSection({ refObj, from, to, env, cluster, method }: {
  refObj: EndpointRef; from: number; to: number; env?: string; cluster?: string;
  /** 2026-12-18 (EP-3) — sayfanın method kapsamı (endpointScopeMethod); yoksa tüm methodlar. */
  method?: string;
}) {
  // v0.10.1228 — örneklem: en yavaş (kuyruk, varsayılan) | rastgele (tipik).
  // URL'de (?wtg=random), paylaşılan link aynı örneği açar.
  const lang = useLang();
  const [sp, setSp] = useSearchParams();
  const random = sp.get('wtg') === 'random';
  const setRandom = (v: boolean) => setSp(prev => {
    const n = new URLSearchParams(prev);
    if (v) n.set('wtg', 'random'); else n.delete('wtg');
    return n;
  }, { replace: true });
  const q = useEndpointDownstream({
    service: refObj.service, path: refObj.path, from, to,
    ...(refObj.sig ? { sig: '1' as const } : {}),
    ...(env ? { env } : {}),
    ...(cluster ? { cluster } : {}),
    ...(random ? { sample: 'random' as const } : {}),
    ...(method ? { method } : {}),
  });
  const p99Label = random ? 'p99' : t('ep.wtg.tailP99', lang);
  const d = q.data;
  const rows = d?.downstream ?? [];
  const total = d?.totalMs ?? 0;
  // v0.10.929 (K5) — seri rengi hex olarak çözülür; tema değişince yeniden
  // çizilsin diye tik'e abone (DOM özniteliği, React store değil).
  useThemeTick();
  const dbTone = seriesPalette()[DB_SERIES_SLOT];

  return (
    <Card header={
      <PanelTitle
        sub={d && d.sampledFrom > 0 ? (random
          ? tf('ep.wtg.subRandom', lang, { v: d.sampledFrom })
          : tf('ep.wtg.subSlow', lang, { v: d.sampledFrom })) : undefined}
        right={
          <SegmentedControl size="sm" value={random ? 'random' : 'slow'} onChange={v => setRandom(v === 'random')}
            options={[{ value: 'slow', label: t('ep.wtg.slow', lang) }, { value: 'random', label: t('ep.wtg.random', lang) }]}
            aria-label={t('ep.wtg.aria', lang)} />
        }>
        {t('ep.wtg.title', lang)}
      </PanelTitle>
    }>
      {q.isPending && <Spinner />}
      {q.isError && (
        <div style={{ fontSize: 11, color: 'var(--err)' }}>
          {t('ep.wtg.err', lang)}
        </div>
      )}
      {d && d.sampledFrom === 0 && (
        <Empty icon="◷" title={t('ep.wtg.empty', lang)}>
          {t('ep.wtg.emptyBody', lang)}
        </Empty>
      )}
      {d && d.sampledFrom > 0 && rows.length === 0 && (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>
          {t('ep.wtg.self', lang)}
        </div>
      )}

      {rows.map(e => {
        const pct = total > 0 ? (e.shareMs / total) * 100 : 0;
        const tone = e.kind === 'self' ? 'var(--text3)'
          : e.kind === 'db' ? dbTone : 'var(--accent2)';
        // v0.10.1196 — paralel çağrılar toplamı route süresini aşabilir;
        // yüzde 100'de kesilir, ipucu nedenini söyler (eski "106%").
        const overlap = pct > 100;
        return (
          <div key={`${e.kind}/${e.name}`} style={{ marginBottom: 5 }}>
            <div style={{ display: 'flex', alignItems: 'baseline', gap: 6, fontSize: 11.5 }}>
              <span className="mono" style={{
                color: tone, fontWeight: 600,
                overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
              }} title={e.name}>{e.name}</span>
              <span style={{ color: 'var(--text3)', fontSize: 10 }}>{e.kind}</span>
              <span style={{ flex: 1 }} />
              {e.errors > 0 && (
                <span style={{ color: 'var(--err)' }}>{tf('ep.wtg.errs', lang, { v: e.errors })}</span>
              )}
              <span style={{ color: 'var(--text2)', fontVariantNumeric: 'tabular-nums' }}
                title={t('ep.wtg.latTitle', lang)}>
                {tf('ep.wtg.lat', lang, { a: fmtMs(e.avgMs), q: p99Label, b: fmtMs(e.p99Ms) })}
              </span>
              <span style={{ color: 'var(--text)', fontWeight: 600, fontVariantNumeric: 'tabular-nums' }}
                title={overlap ? t('ep.wtg.parallel', lang) : undefined}>
                {overlap ? '100%+' : fmtPct(pct, 0)}
              </span>
            </div>
            <div style={{
              height: 5, borderRadius: 3, overflow: 'hidden',
              background: 'color-mix(in srgb, var(--text3) 20%, transparent)',
            }}>
              <div style={{ width: `${Math.min(100, pct)}%`, height: '100%', background: tone }} />
            </div>
          </div>
        );
      })}

      {/* Backends: DB time at ANY depth. Separate on purpose — see the
          function comment. */}
      {d && d.backends.length > 0 && (
        <div style={{ marginTop: 8, paddingTop: 6, borderTop: '1px dashed var(--divider)' }}>
          <div style={{ fontSize: 10.5, color: 'var(--text3)', marginBottom: 4 }}
            title={t('ep.wtg.backTitle', lang)}>
            {t('ep.wtg.back', lang)}
          </div>
          {d.backends.map(b => (
            <div key={b.name} style={{
              display: 'flex', alignItems: 'baseline', gap: 6,
              fontSize: 11, marginBottom: 2,
            }}>
              <span className="mono" style={{ color: dbTone }}>{b.name}</span>
              <span style={{ flex: 1 }} />
              <span style={{ color: 'var(--text2)', fontVariantNumeric: 'tabular-nums' }}>
                {tf('ep.wtg.backLat', lang, { v: b.calls, a: fmtMs(b.avgMs), q: p99Label, b: fmtMs(b.p99Ms) })}
              </span>
              <span style={{ color: 'var(--text)', fontWeight: 600, fontVariantNumeric: 'tabular-nums' }}>
                {total > 0 ? ((b.shareMs / total) * 100).toFixed(0) : 0}%
              </span>
            </div>
          ))}
        </div>
      )}
    </Card>
  );
}

const CALLER_COLS: DataTableColumn<EndpointCaller>[] = [
  { id: 'service',   label: 'Service', sortValue: r => r.service,   naturalDir: 'asc', width: 260 },
  { id: 'calls',     label: 'Calls',   sortValue: r => r.calls,     numeric: true, width: 80 },
  { id: 'errorRate', label: 'Err %',   sortValue: r => r.errorRate, numeric: true, width: 72 },
  { id: 'p95Ms',     label: 'P95',     sortValue: r => r.p95Ms,     numeric: true, width: 80 },
  // v0.9.1376 — 'Impact' → 'Time %'. Kardeş tabloyla (databases) aynı
  // başlık, çünkü ikisi de aynı TÜRDEN büyüklük: zamandan alınan pay.
  // Paydaları farklı ve bu hücre başlıklarında yazılı.
  { id: 'sharePct',  label: 'Time %',  sortValue: r => r.sharePct,  numeric: true, width: 80 },
];

const CALLER_LABELS: Record<string, string> = {
  service: 'search.facet.service', calls: 'ep.tile.calls', errorRate: 'extd.col.errRate', sharePct: 'dbDetail.callers.col.share',
};

// CallersSection — "Who calls this" (v0.9.839, operator ask).
//
// Same columns as the /databases caller table so the operator reads one
// shape on both surfaces. Ranked by IMPACT (share of this route's time),
// not by call count: a caller with a tenth of the traffic and ten times
// the latency is the one worth seeing first.
//
// Honesty is structural here. Three different "no caller" answers exist
// and the panel keeps them apart, because folding them would turn "we
// could not see the caller" into "this route has no caller":
//   • directEntries — no parent span at all: an entry point.
//   • unresolved    — a parent id that resolved to nothing.
//   • sampled       — the window held more spans than were read.
export function CallersSection({ refObj, from, to, env, cluster, method }: {
  refObj: EndpointRef; from: number; to: number; env?: string; cluster?: string;
  /** 2026-12-18 (EP-3) — sayfanın method kapsamı (endpointScopeMethod); yoksa tüm methodlar. */
  method?: string;
}) {
  const lang = useLang();
  const q = useEndpointCallers({
    service: refObj.service, path: refObj.path, from, to,
    ...(refObj.sig ? { sig: '1' as const } : {}),
    ...(env ? { env } : {}),
    ...(cluster ? { cluster } : {}),
    ...(method ? { method } : {}),
  });
  const rows = q.data?.callers ?? [];
  const columns = useMemo(() => labelled(CALLER_COLS, CALLER_LABELS, lang), [lang]);
  const dt = useDataTable<EndpointCaller>({
    storageKey: 'endpoint-callers',
    columns,
    rows,
    initialSort: { id: 'sharePct', dir: 'desc' },
  });
  const d = q.data;
  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş tablonun
  // İÇİNDE, başlık durur. Boş dalı iki ayrı teşhisi korur (giriş noktası ≠
  // çözülemeyen çağıran); hata cümlesi komşu bölümlerin canlı olduğunu söyler.
  // Hata, önbellekteki eski satırlar olsa da onları gizler (showRows); arka
  // plan yenilemesi düşerse sessiz kalmasın. Dipnot da aynı kapıya bağlı.
  const showRows = !q.isError && rows.length > 0;
  const tableState: Omit<DataTableStateProps<EndpointCaller>, 'dt'> =
    q.isPending ? { kind: 'loading' }
    : q.isError ? { kind: 'error', message: t('ep.callers.err', lang) }
    : {
      kind: 'empty',
      message: (d?.directEntries ?? 0) > 0
        ? t('ep.callers.entry', lang)
        : t('ep.callers.unresolved', lang),
    };
  return (
    <Card header={
      <PanelTitle sub={d
        ? (d.sampled
          ? tf('ep.callers.subSample', lang, { v: fmtNum(d.sampledSpans) })
          : tf('ep.callers.subAll', lang, { v: fmtNum(d.sampledSpans) }))
        : undefined}>
        {t('dbDetail.callers.title', lang)}
      </PanelTitle>
    }>
      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {!showRows ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map(r => {
              // v0.10.929 (K5) — eşikler aynı; yalnız sağlıklı dal nötr (b-gray).
              const errCls = r.errorRate >= 5 ? 'b-err' : r.errorRate >= 1 ? 'b-warn' : 'b-gray';
              return (
                <tr key={r.service}>
                  <td title={r.service}>
                    <EntityLink to={{ kind: 'service', name: r.service, opts: { range: { fromNs: from, toNs: to } } }}
                      className="mono" style={{ fontSize: 11.5 }}>
                      {r.service}
                    </EntityLink>
                  </td>
                  <td className="num">{fmtNum(r.calls)}</td>
                  <td className="num">
                    <span className={`badge ${errCls}`} style={{ fontSize: 9 }}>
                      {fmtPct(r.errorRate, 2)}
                    </span>
                  </td>
                  <td className="num">{fmtMs(r.p95Ms)}</td>
                  <td className="num"
                    title={t('ep.callers.shareTitle', lang)}>
                    {fmtPct(r.sharePct, 1)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {d && showRows && (d.directEntries > 0 || d.unresolved > 0) && (
        <div style={{ fontSize: 10.5, color: 'var(--text3)', marginTop: 8, lineHeight: 1.5 }}>
          {d.directEntries > 0 && (
            <div title={t('ep.callers.directTitle', lang)}>
              {tf('ep.callers.direct', lang, { v: fmtNum(d.directEntries), t: fmtNum(d.sampledSpans) })}
            </div>
          )}
          {d.unresolved > 0 && (
            <div title={t('ep.callers.unresTitle', lang)}>
              {tf('ep.callers.unres', lang, { v: fmtNum(d.unresolved) })}
            </div>
          )}
        </div>
      )}
    </Card>
  );
}

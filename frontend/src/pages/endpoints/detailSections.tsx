import { useMemo, useState } from 'react';
import { Link, useLocation, useSearchParams } from 'react-router';
import { Card, PanelTitle, SectionUnavailable, SegmentedControl } from '@/components/ui';
import { Spinner, Empty } from '@/components/Spinner';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableState, type DataTableStateProps,
} from '@/components/ui/DataTable';
import { useEndpointSplit, useEndpointDownstream, useEndpointCallers, useOracleFunctionCodes } from '@/lib/queries';
import { fmtNum, tsLong } from '@/lib/utils';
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
import { t, tf, useLang } from '@/lib/i18n'; // v0.10.2305 — kalan Türkçe metinler arayüz dilinde (TR aynı)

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
  if (v < 1) return `${(v * 1000).toFixed(0)}µs`;
  if (v < 10) return `${v.toFixed(1)}ms`;
  if (v < 1000) return `${v.toFixed(0)}ms`;
  return `${(v / 1000).toFixed(1)}s`;
}

// HistogramSection — 1-D latency distribution as plain div bars
// (LogsHistogram precedent — no chart dep for a ≤28-bar static
// histogram; uPlot buys crosshair/zoom we don't need here and its
// x-scale is time-shaped). Bin i covers (bins[i-1], bins[i]] ms on the
// heatmap's log grid; native title tooltips carry the exact range.
export function HistogramSection({ detail }: { detail: EndpointDetail }) {
  const h = detail.histogram;
  const t = useMemo(
    () => (h ? trimHistogram(h.bins, h.counts) : { bins: [], counts: [] }),
    [h],
  );
  const total = useMemo(() => t.counts.reduce((s, c) => s + c, 0), [t]);
  const max = useMemo(() => Math.max(...t.counts, 1), [t]);
  const sampled = h?.samplingRate !== undefined && h.samplingRate > 0 && h.samplingRate < 1;
  return (
    <Card header={
      <PanelTitle sub="log-bin histogram">
        Latency distribution
        {sampled && (
          <span className="badge b-gray" style={{ fontSize: 9, marginLeft: 6 }}
            title={`Counts extrapolated from a deterministic 1-in-${Math.round(1 / (h!.samplingRate as number))} trace sample (wide window). Shape is exact.`}>
            sampled ×{Math.round(1 / (h!.samplingRate as number))}
          </span>
        )}
      </PanelTitle>
    }>
      {!h && <SectionUnavailable what="Distribution" />}
      {h && t.counts.length === 0 && (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>No spans in window.</div>
      )}
      {h && t.counts.length > 0 && (
        <>
          <div style={{
            display: 'flex', alignItems: 'flex-end', gap: 2,
            height: 130, padding: '0 2px',
            borderBottom: '1px solid var(--border)',
          }}>
            {t.counts.map((c, i) => {
              const lo = i > 0 ? t.bins[i - 1] : 0;
              return (
                <div key={i}
                  title={`${fmtNum(c)} spans in ${fmtMsShort(lo)} – ${fmtMsShort(t.bins[i])}`}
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
            <span>{fmtMsShort(t.bins.length > 1 ? t.bins[0] : 0)}</span>
            {t.bins.length > 2 && <span>{fmtMsShort(t.bins[Math.floor(t.bins.length / 2)])}</span>}
            <span>{fmtMsShort(t.bins[t.bins.length - 1])}</span>
          </div>
          <div style={{ fontSize: 10, color: 'var(--text3)', marginTop: 4 }}>
            {fmtNum(total)} spans · log-scale duration bins
          </div>
        </>
      )}
    </Card>
  );
}

// StatusSection — class pills + per-code chips.
export function StatusSection({ detail }: { detail: EndpointDetail }) {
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
    <Card header={<PanelTitle>Status breakdown</PanelTitle>}>
      {!st && <SectionUnavailable what="Status breakdown" />}
      {st && classTotal === 0 && (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>
          No http.status_code on this endpoint's spans (non-HTTP / gRPC-only).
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
                {fmtNum(b.n)} · {((b.n / classTotal) * 100).toFixed(1)}%
              </span>
            </div>
          ))}
          <div style={{
            display: 'flex', flexWrap: 'wrap', gap: 8, marginTop: 8,
            fontSize: 10.5, color: 'var(--text2)',
          }}>
            {codes.map(([code, cnt]) => (
              <span key={code} className="mono"
                title={`${fmtNum(cnt)} responses with status ${code}`}>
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
  const exs = detail.topExceptions;
  return (
    <Card header={<PanelTitle sub="on this route's spans">Related exception groups</PanelTitle>}>
      {!exs && <SectionUnavailable what="Exceptions" />}
      {exs && exs.length === 0 && (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>
          No exceptions recorded on this endpoint's spans in the window.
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
                title={`Open in the Problems inbox (last seen ${tsLong(ex.lastSeenNs)})`}>
                {ex.type}
              </Link>
              <span style={{
                color: 'var(--text3)', overflow: 'hidden',
                textOverflow: 'ellipsis', whiteSpace: 'nowrap',
              }} title={ex.message}>
                {ex.message || '(no message)'}
              </span>
            </div>
          ))}
          <div style={{ fontSize: 10, color: 'var(--text3)' }}>
            Scoped to spans carrying this route (or named exactly like it) —
            exceptions thrown on unrelated child spans stay under the
            service's inbox.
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
  const dt = useDataTable<EndpointFailingTrace>({
    storageKey: 'endpoint-failing-traces', columns: FAILING_TRACE_COLS,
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
      <PanelTitle sub="worst first" right={
        (ex?.slowTraceId || ex?.errorTraceId) ? (
          <span style={{ fontSize: 11 }}>
            {/* 2026-12-18 (EP-3) — örnek trace'ler spanmetrics_1m'den: method boyutu yok. */}
            {detail.exemplarsAllMethods && <><AllMethodsBadge />{' '}</>}
            {ex?.slowTraceId && (
              <Link to={traceHref(ex.slowTraceId)}
                style={{ color: 'var(--warn)', marginRight: 10 }}
                title="Slowest trace in the window (metrics-rollup exemplar)">
                ⚡ slowest trace →
              </Link>
            )}
            {ex?.errorTraceId && (
              <Link to={traceHref(ex.errorTraceId)}
                style={{ color: 'var(--err)' }}
                title="Slowest ERRORED trace in the window (metrics-rollup exemplar)">
                ✖ worst error →
              </Link>
            )}
          </span>
        ) : undefined
      }>Failing traces</PanelTitle>
    }>
      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map(t => (
              <tr key={t.traceId}>
                <td className="mono cell-faint">
                  {tsLong(t.timeNs)}
                </td>
                <td>
                  <Link to={traceHref(t.traceId)}
                    className="mono" style={{ fontSize: 11, color: 'var(--accent2)' }}
                    title={`Open trace ${t.traceId}`}>
                    {t.traceId.slice(0, 16)}… →
                  </Link>
                </td>
                {/* v0.10.943 — hata metni satırın asıl içeriği: 11.5px düştü, ikincil ton almadı. */}
                <td style={{ maxWidth: 0 }} title={t.statusMsg || t.spanName}>
                  {t.httpStatus ? (
                    <span className={`badge ${t.httpStatus >= 500 ? 'b-err' : 'b-warn'}`}
                      style={{ fontSize: 9, marginRight: 6 }}>
                      {t.httpStatus}
                    </span>
                  ) : null}
                  {t.statusMsg || t.spanName}
                  {t.errorSpans > 1 ? ` · ${t.errorSpans} error spans` : ''}
                </td>
                <td className="num">{t.durationMs.toFixed(1)} ms</td>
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
  const dt = useDataTable<EndpointSplitValue>({
    storageKey: 'endpoint-split',
    columns: SPLIT_COLS,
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
      <PanelTitle sub="top 10 values, whitelisted dimensions">Break down by</PanelTitle>
    }>
      {/* Small fixed whitelist → plain <select> per the picker rule. */}
      <select value={by} onChange={e => setBy(e.target.value)}
        style={{ fontSize: 12, marginBottom: 8 }}
        title="Break this endpoint's RED metrics down by one attribute (top 10 values by calls)">
        <option value="">Pick an attribute…</option>
        {ENDPOINT_SPLIT_DIMS.map(d => (
          <option key={d} value={d}>{d}</option>
        ))}
      </select>
      {!by && (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>
          Pick a dimension to split this route's RED metrics — nothing is
          queried until you do.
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
  const p99Label = random ? 'p99' : 'tail p99';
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
          ? `random sample of ${d.sampledFrom} traces — typical split, comparable to the route's window p99`
          : `sample of the ${d.sampledFrom} slowest traces — tail p99s, not the route's window p99`) : undefined}
        right={
          <SegmentedControl size="sm" value={random ? 'random' : 'slow'} onChange={v => setRandom(v === 'random')}
            options={[{ value: 'slow', label: t('ep.wtg.slow', lang) }, { value: 'random', label: t('ep.wtg.random', lang) }]}
            aria-label={t('ep.wtg.aria', lang)} />
        }>
        Where the time goes
      </PanelTitle>
    }>
      {q.isPending && <Spinner />}
      {q.isError && (
        <div style={{ fontSize: 11, color: 'var(--err)' }}>
          Could not sample this route's traces.
        </div>
      )}
      {d && d.sampledFrom === 0 && (
        <Empty icon="◷" title="No traces for this route in the window">
          Widen the time range — the split is derived from real traces, so
          there is nothing to divide yet.
        </Empty>
      )}
      {d && d.sampledFrom > 0 && rows.length === 0 && (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>
          This route calls nothing else — all of its time is its own.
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
                <span style={{ color: 'var(--err)' }}>{e.errors} err</span>
              )}
              <span style={{ color: 'var(--text2)', fontVariantNumeric: 'tabular-nums' }}
                title="avg / p99 over the sampled slowest traces (the tail), so they are higher than the route's window values above">
                avg {e.avgMs.toFixed(0)}ms · {p99Label} {e.p99Ms.toFixed(0)}ms
              </span>
              <span style={{ color: 'var(--text)', fontWeight: 600, fontVariantNumeric: 'tabular-nums' }}
                title={overlap ? 'Parallel calls: their summed time exceeds the route span' : undefined}>
                {overlap ? '100%+' : `${pct.toFixed(0)}%`}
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
            title="Database and broker time found INSIDE the downstream services above (beneath this route only). Direct database calls of this route are already listed above. Already counted in the parent's share — the two lists are never summed.">
            of which, inside downstream services
          </div>
          {d.backends.map(b => (
            <div key={b.name} style={{
              display: 'flex', alignItems: 'baseline', gap: 6,
              fontSize: 11, marginBottom: 2,
            }}>
              <span className="mono" style={{ color: dbTone }}>{b.name}</span>
              <span style={{ flex: 1 }} />
              <span style={{ color: 'var(--text2)', fontVariantNumeric: 'tabular-nums' }}>
                {b.calls} calls · avg {b.avgMs.toFixed(0)}ms · {p99Label} {b.p99Ms.toFixed(0)}ms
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
  const dt = useDataTable<EndpointCaller>({
    storageKey: 'endpoint-callers',
    columns: CALLER_COLS,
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
          ? `sample · ${fmtNum(d.sampledSpans)} entry spans`
          : `all ${fmtNum(d.sampledSpans)} entry spans in window`)
        : undefined}>
        Who calls this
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
                      {r.errorRate.toFixed(2)}%
                    </span>
                  </td>
                  <td className="num">{r.p95Ms.toFixed(1)} ms</td>
                  <td className="num"
                    title={t('ep.callers.shareTitle', lang)}>
                    {r.sharePct.toFixed(1)}%</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {d && showRows && (d.directEntries > 0 || d.unresolved > 0) && (
        <div style={{ fontSize: 10.5, color: 'var(--text3)', marginTop: 8, lineHeight: 1.5 }}>
          {d.directEntries > 0 && (
            <div title="These calls carried no parent span id at all — the route was entered from outside the traced system (a browser, an external client, a scheduler).">
              {fmtNum(d.directEntries)} of {fmtNum(d.sampledSpans)} sampled calls arrived
              with no caller — direct entry.
            </div>
          )}
          {d.unresolved > 0 && (
            <div title="These calls DO name a parent span, but no such span is in the store for this window: the caller is uninstrumented, its trace was sampled away, or it aged past span retention. Not the same as having no caller.">
              {fmtNum(d.unresolved)} caller span(s) could not be resolved — counted
              in the totals, excluded from the rows above.
            </div>
          )}
        </div>
      )}
    </Card>
  );
}

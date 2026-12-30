import { Fragment, useRef, useState } from 'react';
import { rowActivation } from '@/lib/a11y'; // v0.10.451 (dış denetim D3 kalan)
import { Empty } from '@/components/Spinner';
import { Button } from '@/components/ui';
import { api } from '@/lib/api';
import { toast } from '@/lib/toast';
import { fmtNum, fmtBytes, fmtClock, fmtPct } from '@/lib/utils';
import { useElasticIndices, useElasticErrors, useTraceContext } from '@/lib/queries';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState,
  type ColumnDef, type DataTableStateProps,
} from '@/components/ui/DataTable';
import type { TraceContextServiceCoverage, ESQueryError } from '@/lib/types';
import { esErrorKey } from './admin/esErrorKey';
import { EsRequestsPanel } from '@/components/coremetry/admin/EsRequestsPanel';
import { uiT } from '@/lib/i18n';

// v0.9.876 (tutarlılık denetimi BT14) — genişlikler eski <colgroup>'tan
// AYNEN alındı; Error kolonu esner (eski `<col />` genişliksizdi).
// v0.10.942 (tablo standardı dilim 3) — hücre görünümü kolon bayraklarında;
// 11px ikincil hücreler tablo boyunda, hiyerarşi renkle (S3).
const ES_ERR_COLS: ColumnDef<ESQueryError>[] = [
  { id: 'time',   label: 'Time',   sortValue: e => e.at,     width: 150, keepWidth: true, tone: () => 'muted' },
  { id: 'op',     label: 'Op',     sortValue: e => e.op,     naturalDir: 'asc', width: 170 },
  { id: 'status', label: 'Status', sortValue: e => e.status, numeric: true, width: 90 },
  { id: 'index',  label: 'Index',  sortValue: e => e.index,  naturalDir: 'asc', width: 260, mono: true, tone: () => 'muted' },
  { id: 'error',  label: 'Error',  sortValue: e => e.error,  naturalDir: 'asc', flex: true, tone: () => 'err' },
];

// AdminElastic (v0.5.466) — operator-facing inventory of the
// logs backend's indices: name, doc count, size, health, ILM
// lifecycle phase + policy. One screen, one table.
//
// Renders the "not Elasticsearch" empty state when backend
// reports CH or another non-ES log store — instead of pretending
// there's nothing to show. The state confirms what's actually
// wired so the operator doesn't think the page is broken.

interface Row {
  name: string;
  docCount: number;
  sizeBytes: number;
  health: string;
  ilmPolicy: string;
  ilmPhase: string;
}

interface Payload {
  backend: string;
  indices: Row[];
}

const PHASE_COLOUR: Record<string, string> = {
  hot:    'color-mix(in srgb, var(--err) 18%, transparent)',
  warm:   'color-mix(in srgb, var(--warn) 18%, transparent)',
  cold:   'color-mix(in srgb, var(--info) 18%, transparent)',
  frozen: 'color-mix(in srgb, var(--indigo) 22%, transparent)',
  delete: 'color-mix(in srgb, var(--text3) 22%, transparent)',
};

const HEALTH_COLOUR: Record<string, string> = {
  green:  'var(--bg3)', // v0.10.929 (K5) — sağlıklı indeks nötr; yalnız yellow/red renkli
  yellow: 'color-mix(in srgb, var(--warn) 18%, transparent)',
  red:    'color-mix(in srgb, var(--err) 22%, transparent)',
};

// Columns for the shared sortable + resizable DataTable (v0.7.54
// adoption). Preserves the prior default sort (Size desc) and the
// prior natural directions: text cols asc, numeric cols desc.
// Body-cell order below MUST match this order.
const ELASTIC_COLS: ColumnDef<Row>[] = [
  { id: 'name',      label: 'Index',     sortValue: r => r.name,      naturalDir: 'asc',  width: 320, mono: true },
  { id: 'health',    label: 'Health',    sortValue: r => r.health,    naturalDir: 'asc',  width: 100, keepWidth: true },
  { id: 'docCount',  label: 'Docs',      sortValue: r => r.docCount,  naturalDir: 'desc', numeric: true, width: 120 },
  { id: 'sizeBytes', label: 'Size',      sortValue: r => r.sizeBytes, naturalDir: 'desc', numeric: true, width: 120 },
  { id: 'ilmPhase',  label: 'ILM phase', sortValue: r => r.ilmPhase,  naturalDir: 'asc',  width: 120, keepWidth: true },
  { id: 'ilmPolicy', label: 'Policy',    sortValue: r => r.ilmPolicy, naturalDir: 'asc',  width: 200, tone: () => 'muted' },
];

// Recent failed ES queries (v0.8.230, operator-requested). Polls every
// 30s (pauses on document.hidden — React Query's default of not
// refetching in background tabs) so an error the operator just
// triggered on /logs shows up here without a manual refresh.
// Expandable rows reveal the exact query body for curl replay.
// Fetch errors are swallowed: the panel is best-effort; the indices
// error banner covers hard failures.
function QueryErrorsPanel() {
  const diag = useElasticErrors().data;
  // v0.9.876 (tutarlılık denetimi BT14, risk R4) — açık satır artık DİZİ
  // İNDEKSİ değil, satırdan türetilen KARARLI ANAHTAR. Sıralama geldiği an
  // indeks ile satır arasındaki birebirlik bitiyor ve `open === i` YANLIŞ
  // SORGUNUN gövdesini açıyordu (sessiz: ekranda bir şey bozulmuyor, sadece
  // yanlış JSON gösteriliyor — üstelik bu tablo "hangi sorgu patladı"
  // sorusunu cevaplamak için var).
  const [open, setOpen] = useState<string | null>(null);
  // `errs` erken dönüşün ÜSTÜNDE hesaplanıyor: useDataTable bir hook ve
  // `if (!diag) return null`'ın altında kalamaz (rules-of-hooks).
  const errs = diag?.recentErrors ?? [];
  const errDt = useDataTable<ESQueryError>({
    storageKey: 'admin-es-query-errors', columns: ES_ERR_COLS, rows: errs,
    initialSort: { id: 'time', dir: 'desc' },
  });

  if (!diag) return null;
  return (
    <div style={{ marginTop: 24 }}>
      <div style={{ display: 'flex', alignItems: 'baseline', gap: 8, marginBottom: 8 }}>
        <h3 style={{ margin: 0, fontSize: 14 }}>Recent query errors</h3>
        <span style={{ fontSize: 11, color: 'var(--text3)' }}>
          {fmtNum(diag.queryErrors)} since boot · last {errs.length} shown · also in pod log as “[logstore-es] query FAILED”
        </span>
      </div>
      {/* v0.10.954 — tablo standardı T12: boş durum tablonun İÇİNDE, başlık durur. */}
      <div className="dt-box">
      <table {...errDt.tableProps}>
        <DataTableColgroup dt={errDt} />
        <DataTableHead dt={errDt} />
        <tbody>
          {errDt.sortedRows.length === 0 ? (
            <DataTableState dt={errDt} kind="empty" message={uiT('ui.m.noFailedQueriesSinceBoot')} />
          ) : errDt.sortedRows.map(e => {
            const k = esErrorKey(e);
            return (
            <Fragment key={k}>
              <tr {...rowActivation(() => setOpen(open === k ? null : k))} className="cv-row">
                {/* v0.10.942 — zaman damgası mono kalır: S2 yalnız sayı hücresini kapsar. */}
                <DataTableCell dt={errDt} col="time" row={e} value={fmtClock(e.at)} className="mono" />
                <DataTableCell dt={errDt} col="op" row={e} value={e.op} />
                <DataTableCell dt={errDt} col="status" row={e}>
                  <span className="badge" style={{ background: 'color-mix(in srgb, var(--err) 22%, transparent)' }}>
                    {e.status || 'net'}
                  </span>
                </DataTableCell>
                <DataTableCell dt={errDt} col="index" row={e} value={e.index} />
                <DataTableCell dt={errDt} col="error" row={e} value={e.error} />
              </tr>
              {open === k && (
                <tr>
                  <td colSpan={errDt.columns.length}>
                    <pre style={{
                      margin: '4px 0 8px', padding: 8, fontSize: 11, maxHeight: 240,
                      overflow: 'auto', background: 'var(--bg2)',
                      border: '1px solid var(--border)', borderRadius: 4,
                      whiteSpace: 'pre-wrap', wordBreak: 'break-all',
                    }}>{e.query}</pre>
                  </td>
                </tr>
              )}
            </Fragment>
            );
          })}
        </tbody>
      </table>
      </div>
    </div>
  );
}

// Trace-context self-discovery card (v0.8.348, pivot Phase 1c). The
// backend inspects its OWN configured logstore — field_caps over the
// trace-id candidate shapes + a 24h coverage aggregation — so the moment
// prod ES credentials land in Settings → Elasticsearch, the "is the
// trace→log pivot going to work?" answer appears here without anyone
// hand-querying the cluster. Works on both backends (CH reports its fixed
// trace_id column + the same coverage numbers).
const COVERAGE_COLS: ColumnDef<TraceContextServiceCoverage>[] = [
  { id: 'service',   label: 'Service',    sortValue: r => r.service,   naturalDir: 'asc',  width: 280, mono: true },
  { id: 'total',     label: 'Logs · 24h', sortValue: r => r.total,     naturalDir: 'desc', numeric: true, width: 130 },
  { id: 'withTrace', label: 'With trace', sortValue: r => r.withTrace, naturalDir: 'desc', numeric: true, width: 130 },
  { id: 'pct',       label: 'Coverage',   sortValue: r => (r.total > 0 ? r.withTrace / r.total : 0),
                                                                       naturalDir: 'desc', numeric: true, width: 140 },
];

function covPct(withTrace: number, total: number): string {
  return total > 0 ? fmtPct((withTrace / total) * 100, 1) : '—';
}

function TraceContextCard() {
  const tcQ = useTraceContext();
  const report = tcQ.data?.report;
  const rows = report?.services ?? [];
  // Hook above the conditional return (rules-of-hooks).
  const dt = useDataTable<TraceContextServiceCoverage>({
    storageKey: 'es-trace-coverage',
    columns: COVERAGE_COLS,
    rows,
    initialSort: { id: 'total', dir: 'desc' },
  });
  if (!tcQ.data || !report) return null; // loading / fetch error — card is best-effort
  const noLogs = report.total === 0 && !report.reason;

  const verdict = report.pivotReady
    ? { cls: 'b-gray', text: `${report.effectiveType} ✓` } // v0.10.929 (K5) — pivot hazır = sağlıklı, nötr
    : report.effectiveType === 'absent'
      ? { cls: 'b-warn', text: 'absent ⚠' }
      : { cls: 'b-err',  text: `${report.effectiveType} ⚠` };

  return (
    <div style={{ marginTop: 24 }}>
      <div style={{ display: 'flex', alignItems: 'baseline', gap: 8, marginBottom: 8 }}>
        <h3 style={{ margin: 0, fontSize: 14 }}>Trace context</h3>
        <span style={{ fontSize: 11, color: 'var(--text3)' }}>
          self-discovered from the configured {tcQ.data.backend} backend · last {report.windowHours || 24}h · cached 5m
        </span>
      </div>

      {!report.available ? (
        <div className="empty" style={{ padding: 16, color: 'var(--err)', fontSize: 12 }}>
          <div style={{ fontWeight: 600, marginBottom: 4 }}>Trace-context discovery failed</div>
          <div>{report.reason || 'unknown error'}</div>
        </div>
      ) : (
        <div style={{
          background: 'var(--bg1)', border: '1px solid var(--border)',
          borderRadius: 8, padding: 14,
        }}>
          {/* Field verdict */}
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <span style={{ fontSize: 12, color: 'var(--text2)' }}>Trace-id field</span>
            <code style={{ fontSize: 12 }}>{report.effectiveField || '(none)'}</code>
            <span className={`badge ${verdict.cls}`}>{verdict.text}</span>
          </div>
          <div style={{ fontSize: 12, color: 'var(--text2)', marginTop: 6 }}>
            {report.pivotReady && (
              <>Trace→log pivot operable — exact-match lookups on{' '}
                <code>{report.effectiveField}</code> work.</>
            )}
            {!report.pivotReady && report.effectiveType === 'text' && (
              <span style={{ color: 'var(--err)' }}>
                Trace→log pivot inoperable: <code>{report.effectiveField}</code> is an analyzed{' '}
                <code>text</code> field, so the pivot&apos;s exact term lookups match nothing.
                Fix the ES index template to map it as <code>keyword</code>.
              </span>
            )}
            {!report.pivotReady && report.effectiveType === 'absent' && (
              <span style={{ color: 'var(--warn)' }}>
                No trace-id field found in the last-24h mapping
                (checked {report.fields.map(f => f.name).join(', ') || '—'}).
                Point Settings → Elasticsearch → Trace ID field at the right field,
                or fix the shipping pipeline to extract the id.
              </span>
            )}
            {!report.pivotReady && report.effectiveType !== 'text' && report.effectiveType !== 'absent' && (
              <span style={{ color: 'var(--err)' }}>
                <code>{report.effectiveField}</code> is mapped <code>{report.effectiveType}</code>{' '}
                — exact term lookups need a <code>keyword</code> mapping; fix the ES index template.
              </span>
            )}
          </div>
          {/* Candidate shapes the probe checked (the traceTermsAny fan-out) */}
          {report.fields.length > 0 && (
            <div style={{ fontSize: 11, color: 'var(--text3)', marginTop: 6, fontFamily: 'var(--font-mono)' }}>
              {report.fields.map(f =>
                `${f.name}: ${f.types.length > 0 ? f.types.join('/') : 'absent'}${f.configured ? ' (configured)' : ''}`,
              ).join(' · ')}
            </div>
          )}
          {report.reason && (
            <div style={{ fontSize: 12, color: 'var(--err)', marginTop: 8 }}>{report.reason}</div>
          )}

          {/* Coverage */}
          {report.total > 0 && (
            <div style={{ fontSize: 12, marginTop: 12 }}>
              <strong>{covPct(report.withTrace, report.total)}</strong> of logs carry trace context ·{' '}
              {fmtNum(report.withTrace)} of {fmtNum(report.total)} in the last {report.windowHours || 24}h
            </div>
          )}
          {/* v0.10.954 — tablo standardı T12: "log bulunamadı" notu kapsama
              tablosunun İÇİNDE, başlık durur. Tablo eskisi gibi yalnız satır
              varken ya da o not basılırken çizilir (reason'lı boş rapor
              sessiz kalır — kırmızı gerekçe zaten üstte). */}
          {(rows.length > 0 || noLogs) && (
            <div className="table-wrap is-scroll" style={{ marginTop: 10, maxHeight: 320 }}>
              <table {...dt.tableProps}>
                <DataTableColgroup dt={dt} />
                <DataTableHead dt={dt} />
                <tbody>
                  {dt.sortedRows.length === 0 ? (
                    <DataTableState dt={dt} kind="empty"
                      message={uiT('ui.m.noLogsFoundInTheLast', { a: report.windowHours || 24 })} />
                  ) : dt.sortedRows.map(r => (
                    <tr key={r.service} className={dt.sortedRows.length > 100 ? 'cv-row' : undefined}>
                      <DataTableCell dt={dt} col="service" row={r} value={r.service} />
                      <DataTableCell dt={dt} col="total" row={r} value={fmtNum(r.total)} />
                      <DataTableCell dt={dt} col="withTrace" row={r} value={fmtNum(r.withTrace)} />
                      <DataTableCell dt={dt} col="pct" row={r} value={covPct(r.withTrace, r.total)} />
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

export default function AdminElasticPage() {
  const indicesQ = useElasticIndices();
  const err = indicesQ.error
    ? (indicesQ.error instanceof Error ? indicesQ.error.message : String(indicesQ.error))
    : null;
  const data: Payload | undefined =
    indicesQ.data === undefined ? undefined : indicesQ.data ?? { backend: '', indices: [] };

  const rows = data?.indices ?? [];
  const dt = useDataTable<Row>({
    storageKey: 'admin-elastic',
    columns: ELASTIC_COLS,
    rows,
    initialSort: { id: 'sizeBytes', dir: 'desc' },
  });

  // v0.10.954 — tablo standardı T12: envanter tablosunun yükleniyor / hata /
  // boş durumları tablonun İÇİNDE, başlık durur. Koşullar eskisiyle aynı:
  // hata her şeyden önce gelir (bayat satır hatayı gizlemez), backend ES
  // değilse tablo hiç yok (kapı). Sayım satırı yalnız satır varken.
  const gated = !err && !!data && data.backend !== 'elasticsearch';
  const showRows = !err && !!data && data.backend === 'elasticsearch' && rows.length > 0;
  const indexState: Omit<DataTableStateProps<Row>, 'dt'> =
    err ? { kind: 'error', message: uiT('ui.m.couldNotReadTheIndexInventory', { a: err }) }
    : data === undefined ? { kind: 'loading', message: uiT('ui.m.readingTheIndexInventoryIlmLifecycle') }
    : { kind: 'empty', message: uiT('ui.m.noIndexMatchesTheConfiguredPattern') };

  const fileRef = useRef<HTMLInputElement>(null);
  const onImport = async (file: File) => {
    try {
      const text = await file.text();
      const res = await api.kibanaImportPost(text);
      const summary = `imported ${res.imported}, skipped ${res.skipped}`;
      if (res.errors && res.errors.length > 0) {
        toast.info(`Kibana sync: ${summary} (${res.errors.length} warning${res.errors.length === 1 ? '' : 's'})`);
      } else {
        toast.success(`Kibana sync: ${summary}`);
      }
    } catch (e) {
      const m = e instanceof Error ? e.message : String(e);
      toast.error('Kibana import failed: ' + m);
    }
  };

  return (
    <>
      <div>
        {/* Kibana saved-search interop (v0.5.467) — operator can
            push Coremetry /logs saved_views into Kibana Discover
            as native saved searches, or pull Kibana saved
            searches back as Coremetry views. Mapping is
            faithful but lossy (columns / sort drop; title +
            KQL query round-trip). */}
        <div style={{
          display: 'flex', gap: 10, alignItems: 'center',
          marginBottom: 16, padding: '8px 12px',
          background: 'var(--bg2)', border: '1px solid var(--border)',
          borderRadius: 4, fontSize: 12,
        }}>
          <span style={{ color: 'var(--text2)', marginRight: 4 }}>Kibana saved-search sync:</span>
          <a className="sec"
            href={api.kibanaExportURL()}
            download
            style={{ padding: '4px 12px', textDecoration: 'none', fontSize: 12 }}
            title="Download your /logs saved views as Kibana .ndjson — import in Kibana → Saved Objects.">
            ↓ Export to .ndjson
          </a>
          <Button variant="secondary"
            onClick={() => fileRef.current?.click()}
            title="Upload a Kibana saved-search .ndjson — each `type:search` doc becomes a Coremetry /logs saved view.">
            ↑ Import from .ndjson
          </Button>
          <input ref={fileRef} type="file" accept=".ndjson,application/x-ndjson,.json,application/json"
            style={{ display: 'none' }}
            onChange={e => {
              const f = e.target.files?.[0];
              if (f) void onImport(f);
              e.target.value = '';
            }} />
          <span style={{ marginLeft: 'auto', fontSize: 10, color: 'var(--text3)' }}>
            Lossy round-trip: title + KQL query only.
          </span>
        </div>

        {/* v0.10.1878 — Coremetry'nin ES'e gönderdiği istekler (tüm pod'lar;
            ClickHouse'taki sayaç serisinden). İndeks dökümü hata verse de
            çizilir: yük artışını aramanın yeri burası. */}
        {(err || (data && data.backend === 'elasticsearch')) && <EsRequestsPanel />}

        {gated && data && (
          <Empty icon="≡" title={`Logs backend is "${data.backend || 'unknown'}", not Elasticsearch`}>
            <div style={{ marginTop: 8, color: 'var(--text2)' }}>
              This page shows ES index inventory + ILM lifecycle.
              Switch the logs backend to Elasticsearch
              (<code>COREMETRY_LOGS_BACKEND=elasticsearch</code>) to populate.
            </div>
          </Empty>
        )}

        {!gated && (
          <>
            {showRows && (
              <div style={{ marginBottom: 8, fontSize: 12, color: 'var(--text2)' }}>
                {rows.length} {rows.length === 1 ? 'index' : 'indices'} ·{' '}
                {fmtNum(rows.reduce((s, r) => s + r.docCount, 0))} docs ·{' '}
                {fmtBytes(rows.reduce((s, r) => s + r.sizeBytes, 0))}
              </div>
            )}
            <div className="dt-box">
            <table {...dt.tableProps}>
              <DataTableColgroup dt={dt} />
              <DataTableHead dt={dt} />
              <tbody>
                {!showRows ? <DataTableState dt={dt} {...indexState} /> : dt.sortedRows.map(r => (
                  <tr key={r.name} className="cv-row">
                    <DataTableCell dt={dt} col="name" row={r} value={r.name} />
                    <DataTableCell dt={dt} col="health" row={r}>
                      <span className="badge" style={{
                        background: HEALTH_COLOUR[r.health] ?? 'var(--bg3)',
                        textTransform: 'lowercase',
                      }}>{r.health || '—'}</span>
                    </DataTableCell>
                    <DataTableCell dt={dt} col="docCount" row={r} value={fmtNum(r.docCount)} />
                    <DataTableCell dt={dt} col="sizeBytes" row={r} value={fmtBytes(r.sizeBytes)} />
                    <DataTableCell dt={dt} col="ilmPhase" row={r}>
                      {r.ilmPhase ? (
                        <span className="badge" style={{
                          background: PHASE_COLOUR[r.ilmPhase] ?? 'var(--bg3)',
                          textTransform: 'lowercase',
                        }}>{r.ilmPhase}</span>
                      ) : (
                        <span style={{ color: 'var(--text3)' }}>—</span>
                      )}
                    </DataTableCell>
                    <DataTableCell dt={dt} col="ilmPolicy" row={r} value={r.ilmPolicy} />
                  </tr>
                ))}
              </tbody>
            </table>
            </div>
          </>
        )}

        {/* v0.8.348 — trace-context self-discovery. Rendered for BOTH
            backends (CH reports its fixed trace_id column) and even when
            the index inventory errored — the field verdict is exactly
            what you want while debugging a broken ES setup. */}
        <TraceContextCard />

        {/* v0.8.230 — failed-query diagnostics. Rendered whenever the
            backend is ES OR the inventory itself errored (the exact
            situation the panel exists for). */}
        {(err || (data && data.backend === 'elasticsearch')) && <QueryErrorsPanel />}
      </div>
    </>
  );
}

// ExternalEvidencePanel — v0.10.230 (Influx D5, audit §4 UI).
//
// kind=external problemde RootCausePanel'in yerine geçer: topoloji/servis
// tabanlı analiz yok, D4'ün root_cause_hypotheses(anchor=problem)'e
// yazdığı kanıt zinciri çizilir — metrik şeridi (metric_points `ext:*`
// serisi, TimeChart/uPlot), trace tablosu, pod tablosu, log imzaları.
// Hepsi mevcut atomlarla (useDataTable, badge, Spinner/Empty); yeni
// primitive yok. Hipotez /rootcause zarfından okunur (aynı FINAL satır).
// Fetch yalnız bu sayfa açıkken; polling yok (kanıt 5 dk'da bir güncellenir).
// v0.10.967 — tablo standardı T12 (dilim 5): üç kanıt tablosunun "yok"
// paragrafları tablonun İÇİNDE boş satır (başlık kalır). Yükleniyor / hata /
// "henüz toplanmadı" panel düzeyinde kalır: hipotez zarfı panelin tamamını
// (metrik kararı, sayım şeridi, üç tablo) tanımlıyor.

import { useMemo } from 'react';
import { Link } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { Spinner, Empty } from '@/components/Spinner';
import { externalSummaryKind, externalSummaryNote } from '@/lib/problemSubject'; // v0.10.598
import { useDataTable, DataTableHead, DataTableColgroup, DataTableState, type ColumnDef } from '@/components/ui/DataTable';
import { TimeChart } from '@/components/charts/TimeChart';
import { fmtDateTime, fmtFixed } from '@/lib/utils';
import { fmtDur } from '@/components/traces/shared';
import { traceHref } from '@/lib/traceHref';
import type { Problem, PodHit, LogSignature } from '@/lib/types';
import { t, tf, useLang, type Lang, uiT } from '@/lib/i18n'; // v0.10.2285 — metinler arayüz dilinde (TR aynı)
import { traceRows, endpointRows, evidenceCounts, pickSeries, labelKeys, labelValues, toChart, sevTone, type ExternalTraceRow, type ExternalEndpointRow } from './externalEvidence';
import { QueryErrorInline } from '@/components/QueryError';
import { unreadParts } from '@/lib/unreadParts';

const BASELINE_LOOKBACK_NS = 3 * 3600e9;

// v0.10.2285 — kolon etiketleri arayüz dilinde (ext.col.*); id / genişlik / sıralama aynı.
const traceCols = (lang: Lang): ColumnDef<ExternalTraceRow>[] => [
  { id: 'time', label: t('ext.col.time', lang), width: 176, sortValue: r => r.startNs, numeric: true },
  { id: 'trace', label: 'Trace', width: 150, keepWidth: true },
  { id: 'root', label: t('ext.col.root', lang), width: 260, sortValue: r => `${r.rootService ?? ''} ${r.rootOp ?? ''}` },
  { id: 'err', label: t('ext.col.err', lang), width: 260, sortValue: r => `${r.errorService ?? ''} ${r.errorOp ?? ''}` },
  { id: 'dur', label: t('ext.col.dur', lang), width: 90, numeric: true, sortValue: r => r.durationNs },
  { id: 'spans', label: 'Span', width: 70, numeric: true, sortValue: r => r.spans },
  { id: 'status', label: t('ext.col.status', lang), width: 100, sortValue: r => (r.missing ? 2 : r.errorSpans > 0 ? 0 : 1), numeric: true },
];

// v0.10.1004 — ilgili endpoint'ler (kanıt trace'lerinin geçtiği endpoint).
const endpointCols = (lang: Lang): ColumnDef<ExternalEndpointRow>[] => [
  { id: 'service', label: t('ext.col.service', lang), width: 260, sortValue: r => r.service },
  { id: 'path', label: 'Endpoint', width: 420, sortValue: r => r.path },
  { id: 'traces', label: 'Trace', width: 80, numeric: true, sortValue: r => r.traces },
  { id: 'errors', label: t('ext.col.errors', lang), width: 80, numeric: true, sortValue: r => r.errorTraces },
];

const podCols = (lang: Lang): ColumnDef<PodHit>[] => [
  { id: 'pod', label: 'Pod', width: 320, sortValue: r => r.pod },
  { id: 'count', label: t('ext.col.lines', lang), width: 90, numeric: true, sortValue: r => r.count },
  { id: 'last', label: t('ext.col.lastSeen', lang), width: 176, numeric: true, sortValue: r => r.lastSeenNs },
];

const sigCols = (lang: Lang): ColumnDef<LogSignature>[] => [
  { id: 'sev', label: t('ext.col.sev', lang), width: 90, keepWidth: true, sortValue: r => r.severity },
  { id: 'tpl', label: t('ext.col.tpl', lang), width: 520, sortValue: r => r.template },
  { id: 'count', label: t('ext.col.records', lang), width: 80, numeric: true, sortValue: r => r.count },
  { id: 'traces', label: 'Trace', width: 80, numeric: true, sortValue: r => r.traceCount },
];

export function ExternalEvidencePanel({ problem, window: win }: {
  problem: Problem;
  window?: { fromNs: number; toNs: number };
}) {
  // v0.10.598 — ÖZET Problem'ler (tavan/düştü/küme) hipotez satırı HİÇ
  // almaz; onlar için "kanıt henüz toplanmadı" bir vaat, /rootcause isteği
  // boşa. Türü kural önekinden tanı, isteği hiç atma, dürüst açıklama çiz.
  const lang = useLang();
  const cols = useMemo(() => ({ t: traceCols(lang), e: endpointCols(lang), p: podCols(lang), s: sigCols(lang) }), [lang]);
  const summary = externalSummaryKind(problem.ruleId);
  const rc = useQuery({
    // v0.10.1119 — yalnız hypothesis okunur: çekirdek uç (bubbleUp taraması yok).
    queryKey: ['problem-rootcause-core', problem.id],
    queryFn: () => api.problemRootCauseCore(problem.id),
    staleTime: 30_000,
    enabled: !summary,
  });
  const deep = rc.data?.hypothesis?.deep;
  const ext = deep?.external;
  const keys = useMemo(() => labelKeys(ext?.labels), [ext?.labels]);
  const values = useMemo(() => labelValues(ext?.labels), [ext?.labels]);

  // Şerit penceresi: problem penceresi + 3 saat baseline geriye. probWindow
  // basamaklı (problemWindowNs) — anahtar her render değişmez.
  const range = useMemo(() => {
    const to = win?.toNs ?? ext?.windowToNs ?? problem.startedAt;
    const anchor = Math.min(win?.fromNs ?? to, ext?.windowFromNs ?? to, problem.startedAt);
    return { from: anchor - BASELINE_LOOKBACK_NS, to };
  }, [win?.fromNs, win?.toNs, ext?.windowFromNs, ext?.windowToNs, problem.startedAt]);

  const mq = useQuery({
    queryKey: ['ext-evidence-series', ext?.source, ext?.query, values, range.from, range.to],
    enabled: !!ext,
    staleTime: 30_000,
    queryFn: ({ signal }) => api.metricQueryFull({
      name: `ext:${ext!.query}`,
      service: ext!.source,
      filters: JSON.stringify(keys.map((k, i) => ({ k, op: '=', v: [values[i]] }))),
      agg: 'max',
      step: 60,
      from: range.from,
      to: range.to,
    }, signal),
  });
  const unread = unreadParts([[t('unread.series', lang), mq]], lang);
  const chart = useMemo(() => toChart(pickSeries(mq.data?.series ?? null, [])), [mq.data]);

  const tRows = useMemo(() => traceRows(deep), [deep]);
  const epRows = useMemo(() => endpointRows(deep), [deep]); // v0.10.1004
  const pods = deep?.affectedPods ?? [];
  const sigs = deep?.logSignatures ?? [];
  const dtT = useDataTable<ExternalTraceRow>({ storageKey: 'ext-evidence-traces', columns: cols.t, rows: tRows });
  const dtE = useDataTable<ExternalEndpointRow>({ storageKey: 'ext-evidence-endpoints', columns: cols.e, rows: epRows });
  const dtP = useDataTable<PodHit>({ storageKey: 'ext-evidence-pods', columns: cols.p, rows: pods });
  const dtS = useDataTable<LogSignature>({ storageKey: 'ext-evidence-sigs', columns: cols.s, rows: sigs });

  if (summary) {
    const n = externalSummaryNote(summary, lang);
    return <Empty icon="ℹ" title={n.title}>{n.body}</Empty>;
  }
  if (rc.isPending) return <Spinner />;
  if (rc.error) {
    return <div style={{ fontSize: 12, color: 'var(--err)' }}>{tf('ext.loadErr', lang, { e: String(rc.error) })}</div>;
  }
  if (!ext) {
    return (
      <Empty icon="⏳" title={t('ext.pending', lang)}>
        {t('ext.pending.body', lang)}
      </Empty>
    );
  }
  const c = evidenceCounts(deep);
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      {/* 1. Metrik kararı */}
      <div>
        <div style={{ display: 'flex', alignItems: 'baseline', gap: 10, flexWrap: 'wrap' }}>
          <span className="pb-headline" style={{ fontSize: 24 }}>{Math.round(ext.current)}</span>
          <span className="mono" style={{ color: 'var(--text3)', fontSize: 13 }}>
            {uiT('ui.m.baseline4')} {fmtFixed(ext.median, 1)} · MAD {fmtFixed(ext.mad, 2)} · {fmtFixed(ext.z, 1)}σ
          </span>
          <span className="mono" style={{ color: 'var(--text3)', fontSize: 11, marginLeft: 'auto' }}>
            {ext.source} · {ext.query} · {tf('ext.updated', lang, { ts: fmtDateTime(new Date(ext.updatedNs / 1e6)) })}
          </span>
        </div>
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginTop: 6 }}>
          {keys.map((k, i) => (
            <span key={k} className="pb-pill"><span className="mono">{k}={values[i]}</span></span>
          ))}
        </div>
        {/* v0.10.898 (Oracle Aşama 3 dilim E) — özne kaynağı dürüstçe: trace'ten / ≈ öğrenilmiş / bilinmiyor. */}
        {ext.subjectNote && (
          <div style={{ fontSize: 12, color: 'var(--text3)', marginTop: 6 }}>
            {t('ext.subject', lang)}{ext.subjectSource === 'learned' || ext.subjectSource === 'function_code' ? '≈ ' : ''}{ext.subjectNote}
          </div>
        )}
        {ext.distributions && Object.keys(ext.distributions).length > 0 && (
          <div style={{ marginTop: 8, display: 'flex', flexDirection: 'column', gap: 4 }}>
            {Object.entries(ext.distributions).map(([field, list]) => (
              <div key={field} style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'baseline', fontSize: 12 }}>
                <span style={{ color: 'var(--text3)', minWidth: 96 }}>{field}</span>
                {list.map(vc => <span key={vc.value} className="pb-pill"><span className="mono">{vc.value}</span> · {vc.count}</span>)}
              </div>
            ))}
          </div>
        )}
        <div style={{ marginTop: 8 }}>
          {mq.isPending ? <Spinner /> : chart ? (
            <TimeChart
              times={chart.times}
              series={[{ key: 'ext', label: ext.query, data: chart.data, color: 'var(--err)', type: 'line' }]}
              height={140}
              leftUnit=""
              hideLegend
            />
          // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
          ) : unread ? <QueryErrorInline {...unread} /> : (
            <div style={{ fontSize: 12, color: 'var(--text3)' }}>{t('ext.noSeries', lang)}</div>
          )}
        </div>
      </div>

      {/* 2. Dürüstlük şeridi */}
      <div style={{ fontSize: 12, color: 'var(--text2)' }}>
        {t('ext.q2', lang)} {c.errors > c.rows ? tf('ext.q2.errRows', lang, { e: c.errors, r: c.rows }) : tf('ext.q2.rows', lang, { r: c.rows })} · {c.traces} {uiT('ui.m.traceId')}{c.invalid > 0 ? tf('ext.q2.invalid', lang, { n: c.invalid }) : ''} · {tf('ext.q2.found', lang, { n: c.withSpans })} · {c.pods} pod · {tf('ext.q2.sigs', lang, { n: c.signatures })}
        {(ext.notes ?? []).length > 0 && (
          <ul style={{ margin: '4px 0 0 16px', padding: 0, color: 'var(--text3)' }}>
            {ext.notes!.map((n, i) => <li key={i}>{n}</li>)}
          </ul>
        )}
      </div>

      {/* 3. Trace'ler */}
      <EvidenceBlock title={t('ext.traces', lang)} count={tRows.length}>
        <div className="table-wrap">
          <table {...dtT.tableProps}>
            <DataTableColgroup dt={dtT} />
            <DataTableHead dt={dtT} />
            <tbody>
              {dtT.sortedRows.length === 0 ? <DataTableState dt={dtT} kind="empty" message={t('ext.traces.empty', lang)} /> : dtT.sortedRows.map(r => (
                <tr key={r.traceId}>
                  <td className="mono">{r.startNs > 0 ? fmtDateTime(new Date(r.startNs / 1e6)) : '—'}</td>
                  <td className="mono"><Link to={traceHref(r.traceId, { tab: 'logs' })} className="sec" title={tf('ext.traces.link', lang, { id: r.traceId })}>{r.traceId.slice(0, 12)}…</Link></td>
                  <td title={`${r.rootService ?? ''} ${r.rootOp ?? ''}`}>{r.rootService ? <>{r.rootService} <span style={{ color: 'var(--text3)' }}>· {r.rootOp}</span></> : '—'}</td>
                  <td title={`${r.errorService ?? ''} ${r.errorOp ?? ''}`}>{r.errorService ? <>{r.errorService} <span style={{ color: 'var(--text3)' }}>· {r.errorOp}</span></> : '—'}</td>
                  <td className="num">{r.durationNs > 0 ? fmtDur(r.durationNs / 1e6) : '—'}</td>
                  <td className="num">{r.spans || '—'}</td>
                  <td>{r.missing
                    ? <span className="badge b-gray" title={t('ext.traces.missing.title', lang)}>{t('ext.traces.missing', lang)}</span>
                    : r.errorSpans > 0
                      ? <span className="badge b-err">{tf('ext.traces.errs', lang, { n: r.errorSpans })}</span>
                      : <span style={{ color: 'var(--text3)' }}>ok</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </EvidenceBlock>

      {/* v0.10.1004 — ilgili endpoint'ler: kanıt trace'lerinin geçtiği endpoint
          (özne servis aynı kalır). Kardeş bloklar gibi hep çizilir; kanıt yoksa
          boş durumu tablonun içinde. */}
      <EvidenceBlock title={t('ext.endpoints', lang)} count={epRows.length}>
        <div className="table-wrap">
          <table {...dtE.tableProps}>
            <DataTableColgroup dt={dtE} />
            <DataTableHead dt={dtE} />
            <tbody>
              {dtE.sortedRows.length === 0 ? <DataTableState dt={dtE} kind="empty" message={t('ext.endpoints.empty', lang)} /> : dtE.sortedRows.map(r => (
                <tr key={`${r.service}|${r.path}|${r.rpc ? 'rpc' : 'http'}`}>
                  <td title={r.service}>{r.service}</td>
                  <td className="mono" title={r.path}>
                    <Link to={r.href} className="sec" title={tf('ext.endpoints.link', lang, { path: r.path })}>{r.path}</Link>
                    {r.rpc ? <span style={{ color: 'var(--text3)' }}> · rpc</span> : null}
                  </td>
                  <td className="num">{r.traces}</td>
                  <td className="num">{r.errorTraces > 0 ? <span className="badge b-err">{r.errorTraces}</span> : <span style={{ color: 'var(--text3)' }}>0</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </EvidenceBlock>

      {/* 4. Pod'lar */}
      <EvidenceBlock title={t('ext.pods', lang)} count={pods.length}>
        <div className="table-wrap">
          <table {...dtP.tableProps}>
            <DataTableColgroup dt={dtP} />
            <DataTableHead dt={dtP} />
            <tbody>
              {dtP.sortedRows.length === 0 ? <DataTableState dt={dtP} kind="empty" message={t('ext.pods.empty', lang)} /> : dtP.sortedRows.map(r => (
                <tr key={r.pod}>
                  <td className="mono" title={r.pod}>{r.pod}</td>
                  <td className="num">{r.count}</td>
                  <td className="mono">{r.lastSeenNs > 0 ? fmtDateTime(new Date(r.lastSeenNs / 1e6)) : '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </EvidenceBlock>

      {/* 5. Log imzaları */}
      <EvidenceBlock title={t('ext.sigs', lang)} count={sigs.length}>
        <div className="table-wrap">
          <table {...dtS.tableProps}>
            <DataTableColgroup dt={dtS} />
            <DataTableHead dt={dtS} />
            <tbody>
              {dtS.sortedRows.length === 0 ? <DataTableState dt={dtS} kind="empty" message={t('ext.sigs.empty', lang)} /> : dtS.sortedRows.map(r => (
                <tr key={r.hash}>
                  <td><span className={`badge ${sevTone(r.severity)}`}>{r.severity || '—'}</span></td>
                  <td className="mono" title={r.sample}>{r.template}</td>
                  <td className="num">{r.count}</td>
                  <td className="num">{r.traceCount}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </EvidenceBlock>
    </div>
  );
}

function EvidenceBlock({ title, count, children }: { title: string; count: number; children: React.ReactNode }) {
  return (
    <div>
      <div style={{ fontSize: 10.5, fontWeight: 700, letterSpacing: 0.4, textTransform: 'uppercase', color: 'var(--text3)', marginBottom: 6 }}>
        {title} <span className="mono" style={{ fontWeight: 400 }}>· {count}</span>
      </div>
      {children}
    </div>
  );
}

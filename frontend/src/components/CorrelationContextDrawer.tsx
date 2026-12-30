import { useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router';
import { Modal, Button } from '@/components/ui';
import { Spinner, Empty } from '@/components/Spinner';
import { IconLink } from '@/components/icons';
import { MultiLineChart } from '@/components/MultiLineChart';
import { ServiceTimeline } from '@/components/traces/ServiceTimeline';
import { TraceLogList, severityBuckets } from '@/components/traces/TraceLogList';
import { api } from '@/lib/api';
import { fmtNum, fmtMs } from '@/lib/utils';
import { logsHref } from '@/lib/logsUrl';
import { traceHref } from '@/lib/traceHref';
import { servicePivotHref } from '@/pages/explore/urlCodec';
import type {
  PivotAnchor,
  CorrelationContext,
  SpanMetricSeries,
} from '@/lib/types';
import { uiT, useLang } from '@/lib/i18n';

// CorrelationContextDrawer (task #6) — ONE pivot surface. Opened from any single
// signal (trace ◆ on Explore, log 👁 on Logs, "Correlate" on Trace), it shows
// the correlated OTHER two lenses — trace ↔ logs ↔ metrics — joined on
// trace_id → service.name → time-window, WITHOUT a page change. This is the
// synthesis move RootCausePanel can't do (that panel is Problem-bound + one-shot):
// the drawer lets the operator RE-ANCHOR (click an exemplar / a trace_id) and
// pivot again, never leaving the drawer.
//
// Built shareable-URL-first conceptually (the anchor is fully serialisable) so a
// future standalone /correlate route is a thin wrapper. v1 is drawer-only.
//
// HONESTY: the join-key CHIP in the anchor header always tells the operator
// which join the bundle used: exact (`trace_id`), a real representative
// `exemplar` (a metric→trace pivot for latency/error — the actual slow/error
// trace from the spanmetrics rollup), or the genuinely-fuzzy `service+window`
// (throughput/count metric, no representative span). The metric anchor is no
// longer deferred: latency + error pivot into a real exemplar trace; only
// throughput keeps the amber fuzzy warning.
export function CorrelationContextDrawer({
  anchor,
  onClose,
}: {
  anchor: PivotAnchor | null;
  onClose: () => void;
}) {
  useLang(); // uiT kanca değil: dil değişince yeniden çiz
  // Internal anchor state so re-anchor (click an exemplar / trace_id) swaps the
  // bundle without unmounting the drawer. `prev` holds the single previous
  // anchor for the 1-level "← back" affordance (spec open-question #4: cap depth
  // at 1 rather than a full breadcrumb stack).
  const [active, setActive] = useState<PivotAnchor | null>(anchor);
  const [prev, setPrev] = useState<PivotAnchor | null>(null);

  // Sync when the parent opens the drawer with a new anchor (or closes it).
  useEffect(() => {
    setActive(anchor);
    setPrev(null);
  }, [anchor]);

  const [ctx, setCtx] = useState<CorrelationContext | null | undefined>(undefined);

  useEffect(() => {
    if (!active) {
      setCtx(undefined);
      return;
    }
    let cancelled = false;
    setCtx(undefined);
    api
      .correlateContext(active)
      .then((r) => {
        if (!cancelled) setCtx(r ?? null);
      })
      .catch(() => {
        if (!cancelled) setCtx(null);
      });
    return () => {
      cancelled = true;
    };
  }, [active]);

  // Re-anchor onto a new signal, remembering the current one for "← back".
  const reAnchor = (next: PivotAnchor) => {
    setPrev(active);
    setActive(next);
  };
  const goBack = () => {
    if (prev) {
      setActive(prev);
      setPrev(null);
    }
  };

  if (!active) return <Modal open={false} onClose={onClose} />;

  const a = ctx?.anchor;
  const allEmpty =
    ctx != null &&
    !ctx.trace &&
    (ctx.logs?.length ?? 0) === 0 &&
    (ctx.metrics?.length ?? 0) === 0 &&
    !ctx.exemplar;

  return (
    <Modal
      open
      onClose={onClose}
      size="lg"
      title={
        <span style={{ fontSize: 13, display: 'inline-flex', alignItems: 'center', gap: 8 }}>
          <IconLink size={14} />
          {uiT('ui.m.correlatedSignals')}
          {/* v0.10.924 — buton bütünlüğü Faz 2: elle çerçeveli küçük düğme → Button secondary xs. */}
          {prev && (
            <Button variant="secondary" size="xs" onClick={goBack}
              title={uiT('ui.m.backToThePreviousAnchor')}>
              {uiT('ui.m.back')}
            </Button>
          )}
        </span>
      }>
      {ctx === undefined && <Spinner />}
      {ctx === null && (
        <div style={{ fontSize: 12, color: 'var(--err)' }}>{uiT('ui.m.failedToLoadCorrelatedSignals')}</div>
      )}
      {ctx && a && (
        <>
          <AnchorHeader ctx={ctx} />
          {allEmpty ? (
            <Empty icon={<IconLink size={28} />} title={uiT('ui.m.noCorrelatedSignals')}>
              {uiT('ui.m.nothingElseLandedInThisWindow')} {a.joinKey === 'trace_id' ? 'trace_id' : uiT('ui.m.service2')}.
            </Empty>
          ) : (
            <>
              <TraceLens ctx={ctx} onReAnchor={reAnchor} />
              <LogsLens ctx={ctx} onReAnchor={reAnchor} />
              <MetricsLens ctx={ctx} onReAnchor={reAnchor} />
            </>
          )}
        </>
      )}
    </Modal>
  );
}

// ── Anchor header ───────────────────────────────────────────────────────────
// What the operator pivoted FROM + the resolved join-key chip. The chip is the
// honesty surface, three states:
//   trace_id       — exact cross-signal join (green)
//   exemplar       — a real representative trace (metric→trace pivot, accent)
//   service+window — genuinely fuzzy, no representative span (amber)
function AnchorHeader({ ctx }: { ctx: CorrelationContext }) {
  const a = ctx.anchor;
  const kindLabel =
    a.kind === 'trace' ? 'Trace' : a.kind === 'log' ? 'Log line' : 'Metric';
  const join = joinKeyStyle(a.joinKey);
  return (
    <div
      style={{
        display: 'flex',
        alignItems: 'center',
        gap: 10,
        flexWrap: 'wrap',
        padding: '8px 10px',
        marginBottom: 12,
        border: '1px solid var(--border)',
        borderRadius: 6,
        background: 'var(--bg1)',
        fontSize: 12,
      }}>
      <span style={{ fontWeight: 600, color: 'var(--text)' }}>{kindLabel}</span>
      {a.traceId && (
        <span className="mono" style={{ color: 'var(--text3)' }} title={a.traceId}>
          {a.traceId.slice(0, 12)}…
        </span>
      )}
      {a.service && (
        <span className="mono" style={{ color: 'var(--text2)' }} title={a.service}>
          {a.service}
        </span>
      )}
      <span
        className="badge"
        title={join.title}
        style={{
          marginLeft: 'auto',
          fontSize: 10.5,
          padding: '2px 8px',
          borderRadius: 4,
          fontWeight: 600,
          background: `color-mix(in srgb, ${join.color} 16%, transparent)`,
          color: join.color,
        }}>
        {uiT('ui.m.join')} {a.joinKey}
      </span>
    </div>
  );
}

// joinKeyStyle resolves the colour + tooltip for the anchor join-key chip. The
// three values mirror correlate.go's join* consts: trace_id (exact, neutral),
// exemplar (a real representative trace, accent), service+window (fuzzy, amber).
// v0.10.929 (K5) — kesin eşleşme normal/sağlıklı durum: yeşil değil, nötr --text2;
// renk yalnız sapmada (bulanık eşleşme amber).
function joinKeyStyle(joinKey: string): { color: string; title: string } {
  switch (joinKey) {
    case 'trace_id':
      return {
        color: 'var(--text2)',
        title: uiT('ui.m.exactCrossSignalJoinOnTrace'),
      };
    case 'exemplar':
      return {
        color: 'var(--accent2)',
        title:
          uiT('ui.m.pivotIntoARealRepresentativeTrace'),
      };
    default:
      return {
        color: 'var(--warn)',
        title:
          uiT('ui.m.fuzzyJoinNoTraceIdAnd'),
      };
  }
}

// ── Lens section shell ──────────────────────────────────────────────────────
function Lens({
  title,
  right,
  children,
}: {
  title: string;
  right?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <div style={{ border: '1px solid var(--border)', borderRadius: 6, marginBottom: 12, background: 'var(--bg1)' }}>
      <div
        style={{
          padding: '6px 10px',
          borderBottom: '1px solid var(--divider)',
          fontSize: 10,
          color: 'var(--text3)',
          textTransform: 'uppercase',
          letterSpacing: 0.4,
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'center',
        }}>
        <span>{title}</span>
        <span style={{ textTransform: 'none', letterSpacing: 0 }}>{right}</span>
      </div>
      <div style={{ padding: 8 }}>{children}</div>
    </div>
  );
}

// ── Trace lens ──────────────────────────────────────────────────────────────
function TraceLens({ ctx }: { ctx: CorrelationContext; onReAnchor: (a: PivotAnchor) => void }) {
  const t = ctx.trace;
  return (
    <Lens
      title="Trace"
      right={
        t ? (
          <Link to={traceHref(t.traceId)} style={{ fontSize: 11, color: 'var(--accent2)' }}>
            {uiT('ui.m.openFullTrace')}
          </Link>
        ) : undefined
      }>
      {!t ? (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>
          {ctx.anchor.joinKey === 'trace_id'
            ? uiT('ui.m.traceNotResidentMayHaveBeen')
            : uiT('ui.m.noTraceIdOnThisAnchor')}
        </div>
      ) : (
        <>
          <div className="grid-4" style={{ display: 'grid', gap: 10, marginBottom: 10 }}>
            <KPI label={uiT('ui.m.rootOp')} value={t.rootName} sub={t.service} small />
            <KPI label={uiT('ui.m.duration')} value={fmtMs(t.durationMs)} />
            <KPI label={uiT('ui.m.spans')} value={fmtNum(t.spanCount)} sub={uiT('ui.m.services', { a: t.services.length })} />
            <KPI label={uiT('ui.m.errors')} value={fmtNum(t.errSpans)} cls={t.errSpans > 0 ? 'err' : ''} />
          </div>
          {t.spans && t.spans.length > 0 && (
            <div style={{ border: '1px solid var(--border)', borderRadius: 6, padding: 8, background: 'var(--bg2)' }}>
              <div
                style={{
                  fontSize: 10,
                  color: 'var(--text3)',
                  textTransform: 'uppercase',
                  letterSpacing: 0.4,
                  marginBottom: 6,
                }}>
                {uiT('ui.m.serviceTimeline')}
              </div>
              <ServiceTimeline spans={t.spans} />
            </div>
          )}
        </>
      )}
    </Lens>
  );
}

// ── Logs lens ───────────────────────────────────────────────────────────────
function LogsLens({ ctx, onReAnchor }: { ctx: CorrelationContext; onReAnchor: (a: PivotAnchor) => void }) {
  const logs = ctx.logs ?? [];
  const buckets = useMemo(() => severityBuckets(logs), [logs]);
  const traceId = ctx.anchor.traceId;
  const offsetFromNs = ctx.trace?.startTimeNs;
  // Distinct trace_ids in the logs the operator can RE-ANCHOR onto (the pivot
  // mesh). Only surfaced when the current anchor is NOT already that trace.
  const pivotTraceIds = useMemo(() => {
    const set = new Set<string>();
    for (const l of logs) {
      if (l.traceId && l.traceId !== traceId) set.add(l.traceId);
    }
    return Array.from(set).slice(0, 4);
  }, [logs, traceId]);

  return (
    <Lens
      title={uiT('ui.m.logs')}
      right={
        <span style={{ display: 'inline-flex', gap: 8, alignItems: 'center' }}>
          {buckets.err > 0 && <span style={{ color: 'var(--err)' }}>{buckets.err} {uiT('ui.m.err')}</span>}
          {buckets.warn > 0 && <span style={{ color: 'var(--warn)' }}>{buckets.warn} {uiT('ui.m.warn')}</span>}
          <span style={{ color: 'var(--text3)' }}>
            {fmtNum(logs.length)}
            {logs.length >= 500 ? '+' : ''}
          </span>
          {traceId ? (
            <Link to={logsHref({ window: { fromNs: ctx.anchor.fromNs, toNs: ctx.anchor.toNs }, traceId })}
              style={{ color: 'var(--accent2)' }}>
              {uiT('ui.m.widenToLogs')}
            </Link>
          ) : ctx.anchor.service ? (
            <Link to={logsHref({ window: { fromNs: ctx.anchor.fromNs, toNs: ctx.anchor.toNs }, service: ctx.anchor.service })}
              style={{ color: 'var(--accent2)' }}>
              {uiT('ui.m.widenToLogs')}
            </Link>
          ) : null}
        </span>
      }>
      {logs.length === 0 ? (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>{uiT('ui.m.noCorrelatedLogsInWindow')}</div>
      ) : (
        <TraceLogList logs={logs} offsetFromNs={offsetFromNs} maxHeight={260} />
      )}
      {pivotTraceIds.length > 0 && (
        <div style={{ marginTop: 8, display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
          <span style={{ fontSize: 10, color: 'var(--text3)' }}>{uiT('ui.m.pivotToTrace')}</span>
          {/* v0.10.924 — buton bütünlüğü Faz 2: accent metinli elle çip → Button accent xs. */}
          {pivotTraceIds.map((tid) => (
            <Button
              key={tid}
              variant="accent"
              size="xs"
              onClick={() => onReAnchor({ kind: 'trace', traceId: tid })}
              className="mono"
              title={uiT('ui.m.reAnchorTheDrawerOnTrace', { a: tid })}>
              {tid.slice(0, 10)}…
            </Button>
          ))}
        </div>
      )}
    </Lens>
  );
}

// ── Metrics lens ────────────────────────────────────────────────────────────
// The anchor service's RED series (rate / error_rate / p99) over [from,to]. One
// small uPlot per metric (they carry different units, so a shared axis would
// mislead). A click on any chart resolves the bucket window and re-anchors on a
// representative trace for it (the metric→trace pivot — a real exemplar for
// latency/error, service+window only for throughput).
function MetricsLens({ ctx, onReAnchor }: { ctx: CorrelationContext; onReAnchor: (a: PivotAnchor) => void }) {
  const series = ctx.metrics ?? [];
  const service = ctx.anchor.service;
  // The exemplar is real (a representative trace) unless the anchor resolved to
  // the genuinely-fuzzy service+window join (throughput/count metric).
  const exemplarReal = ctx.anchor.joinKey === 'exemplar';
  const byLabel = useMemo(() => {
    const m = new Map<string, SpanMetricSeries>();
    for (const s of series) m.set(s.groupKey[0] ?? '', s);
    return m;
  }, [series]);

  const exploreHref =
    service != null
      ? servicePivotHref(service, ctx.anchor.fromNs, ctx.anchor.toNs)
      : undefined;

  const charts: { label: string; unit: string }[] = [
    { label: uiT('ui.m.rate'), unit: 'rps' },
    { label: 'error_rate', unit: '%' },
    { label: 'p99', unit: 'ms' },
  ];

  return (
    <Lens
      title={uiT('ui.m.metrics', { a: service ? ` · ${service}` : '' })}
      right={
        exploreHref ? (
          <Link to={exploreHref} style={{ fontSize: 11, color: 'var(--accent2)' }}>
            {uiT('ui.m.openInExplore')}
          </Link>
        ) : undefined
      }>
      {series.length === 0 ? (
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>
          {service ? uiT('ui.m.noRedSeriesInWindow') : uiT('ui.m.noServiceResolvedForTheMetrics')}
        </div>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {charts.map(({ label, unit }) => {
            const s = byLabel.get(label);
            if (!s) return null;
            return (
              <div key={label}>
                <div style={{ fontSize: 10, color: 'var(--text3)', marginBottom: 2 }}>{label}</div>
                <MultiLineChart
                  series={[s]}
                  unit={unit}
                  height={90}
                  onBucketClick={
                    service
                      ? (fromNs, toNs) =>
                          onReAnchor({
                            kind: 'metric',
                            service,
                            tsNs: Math.round((fromNs + toNs) / 2),
                            metricKind: label === 'error_rate' ? 'error' : label === 'p99' ? 'latency' : 'throughput',
                            fromNs,
                            toNs,
                          })
                      : undefined
                  }
                />
              </div>
            );
          })}
        </div>
      )}
      {ctx.exemplar && (
        <div
          style={{
            marginTop: 10,
            padding: '6px 10px',
            border: '1px solid var(--border)',
            borderRadius: 6,
            background: 'var(--bg2)',
            display: 'flex',
            gap: 10,
            alignItems: 'center',
            flexWrap: 'wrap',
            fontSize: 11,
          }}>
          <span
            className="badge"
            title={
              exemplarReal
                ? uiT('ui.m.representativeTraceTheActualSlowError')
                : uiT('ui.m.noRepresentativeSpanForACount')
            }
            style={{
              fontSize: 10,
              fontWeight: 600,
              padding: '1px 6px',
              borderRadius: 4,
              background: exemplarReal
                ? 'color-mix(in srgb, var(--accent2) 16%, transparent)'
                : 'color-mix(in srgb, var(--warn) 16%, transparent)',
              color: exemplarReal ? 'var(--accent2)' : 'var(--warn)',
            }}>
            {exemplarReal ? uiT('ui.m.exemplarRepresentativeTrace') : uiT('ui.m.fuzzyExemplar')}
          </span>
          {ctx.exemplar.name ? (
            <span className="mono" style={{ color: 'var(--text2)' }} title={ctx.exemplar.name}>
              {ctx.exemplar.name}
            </span>
          ) : (
            <span className="mono" style={{ color: 'var(--text3)' }} title={ctx.exemplar.traceId}>
              {ctx.exemplar.traceId.slice(0, 12)}…
            </span>
          )}
          {ctx.exemplar.durationNs > 0 && (
            <span style={{ color: 'var(--text3)' }}>{fmtMs(ctx.exemplar.durationNs / 1e6)}</span>
          )}
          {/* v0.10.924 — buton bütünlüğü Faz 2: → Button accent sm (vurgulu ama
              birincil değil); satır-içi stil yalnız yerleşim (sağa it). */}
          <Button
            variant="accent"
            size="sm"
            onClick={() => onReAnchor({ kind: 'trace', traceId: ctx.exemplar!.traceId })}
            style={{ marginLeft: 'auto' }}>
            {uiT('ui.m.pivotIntoThisTrace')}
          </Button>
        </div>
      )}
    </Lens>
  );
}

// ── KPI tile (same shape as TracePeekDrawer's PeekKPI) ──────────────────────
function KPI({
  label,
  value,
  sub,
  cls,
  small,
}: {
  label: string;
  value: string;
  sub?: string;
  cls?: string;
  small?: boolean;
}) {
  return (
    <div style={{ padding: '6px 10px', border: '1px solid var(--border)', borderRadius: 4, background: 'var(--bg2)' }}>
      <div style={{ fontSize: 10, color: 'var(--text3)', textTransform: 'uppercase', letterSpacing: 0.4 }}>{label}</div>
      <div
        style={{
          fontSize: small ? 12 : 16,
          fontWeight: 600,
          marginTop: 2,
          color: cls === 'err' ? 'var(--err)' : 'var(--text)',
          overflow: 'hidden',
          textOverflow: 'ellipsis',
          whiteSpace: 'nowrap',
        }}
        title={value}>
        {value}
      </div>
      {sub && (
        <div
          style={{ fontSize: 10, color: 'var(--text3)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}
          title={sub}>
          {sub}
        </div>
      )}
    </div>
  );
}

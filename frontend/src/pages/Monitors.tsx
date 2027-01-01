import { apiErrorText } from '@/lib/apiErrorText';
import { useEffect, useRef, useState, FormEvent } from 'react';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { useAuth } from '@/components/AuthProvider';
import { CopyButton } from '@/components/CopyButton';
import { Button, Field, Modal, Row as UiRow, SelectField, Stack, useConfirm } from '@/components/ui';
import {
  useMonitors, useMonitorTimeline,
  useCreateMonitor, useUpdateMonitor, useDeleteMonitor,
} from '@/lib/queries';
import { tsLong, fmtMs, fmtPct } from '@/lib/utils';
import type { Monitor, MonitorRow, MonitorStats, MonitorType } from '@/lib/types';
import { QueryErrorInline, QueryError } from '@/components/QueryError';
import { readState } from '@/lib/readState';
import { PageControls } from '@/components/coremetry/PageControls';
import { PageShell } from '@/components/coremetry/PageShell';
import { tf, useT, t, useLang, uiT, stateText } from '@/lib/i18n';
import { uiRich } from '@/lib/i18nRich';
import { failedParts, isUnread } from '@/lib/unreadParts';
import { urlSpec, useUrlParams, z, zParam } from '@/lib/urlSchema';

// Geçmişi açık monitör adreste: Problem detayındaki "Monitörü aç" doğrudan buraya iner.
const URL_SPEC = urlSpec<{ monitor: string }>({ monitor: zParam(z.string().check(z.maxLength(128)), '') });

// /monitors — synthetic uptime + heartbeat dashboard.
//
// Two monitor types share this page:
//   - http      → server polls a URL on a schedule; row shows HTTP code,
//                 latency, last-checked time + 200-result status timeline.
//   - heartbeat → row shows a CURL command the operator can paste into
//                 the cron job. State flips down when the gap exceeds
//                 the monitor's `intervalSec` (treated as grace window).
export default function MonitorsPage() {
  const lang = useLang();
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const confirm = useConfirm();
  const { user } = useAuth();
  const isAdmin = user?.role === 'admin' || user?.role === 'editor';
  const [showNew, setShowNew] = useState(false);
  const [editing, setEditing] = useState<MonitorRow | null>(null);
  const [{ monitor: openTimeline }, setUrl] = useUrlParams(URL_SPEC);
  const landed = useRef(openTimeline); // yalnız bağlantıyla gelinen monitöre kaydırılır

  // useMonitors polls every 30s (changed from the previous
  // 10s — the probe runner ticks on the order of minutes,
  // so 10s was over-polling). Mutations auto-invalidate.
  const monitorsQ = useMonitors();
  const items = monitorsQ.isLoading ? undefined : monitorsQ.isError ? null : monitorsQ.data ?? [];
  const deleteMonitor = useDeleteMonitor();
  const unread = failedParts(items?.some(m => m.statsFailed) ? ['stats'] : undefined, { stats: t('unread.monitors', lang) }, monitorsQ.refetch, lang);

  return (
    <>
      <Topbar title={tn('nav.monitors')} />
      <PageShell>
        {/* v0.10.1319 K1 — bar artık herkese basılıyor (sayaç salt-okur
            bilgi, invariant #7); yalnız eylem yuvası rol kapılı. */}
        <PageControls style={{ marginBottom: 12 }}
          actions={isAdmin && <Button variant="primary" onClick={() => setShowNew(true)}>{uiT('ui.m.newMonitor')}</Button>}>
          <span style={{ color: 'var(--text3)', fontSize: 12 }}>
            {items?.length ?? '—'} {uiT('ui.m.monitors')}
          </span>
        </PageControls>
        {readState(items) === 'loading' && <Spinner />}
        {/* v0.9.858 (UX denetimi K6) — hata "No monitors yet" olarak
            sunuluyordu; operatör monitörlerinin gittiğini sanabilir. */}
        {readState(items) === 'error' && (
          <QueryError onRetry={() => monitorsQ.refetch()}>
            {uiT('ui.m.monitorsCouldNotBeLoadedThis')}
          </QueryError>
        )}
        {readState(items) === 'empty' && (
          <Empty icon="◉" title={uiT('ui.m.noMonitorsYet')}>
            {isAdmin ? (
              <>{uiT('ui.m.createAnHttpTcpPortSsl')}</>
            ) : uiT('ui.m.askAnAdminToCreateMonitors')}
          </Empty>
        )}
        {items && items.length > 0 && (
          <div className="status-grid">
            {unread && <QueryErrorInline {...unread} />}
            {items.map(m => (
              <MonitorCard key={m.id} m={m} isAdmin={isAdmin} deleting={deleteMonitor.isPending}
                onEdit={() => setEditing(m)}
                onDelete={async () => {
                  if (!await confirm({
                    title: t('ui.g.deleteThisMonitor', lang),
                    body: <><b>{m.name}</b>: {t('ui.f.monDelete', lang)}</>,
                    confirmLabel: t('ui.g.deleteMonitor', lang),
                    danger: true,
                  })) return;
                  await deleteMonitor.mutateAsync(m.id);
                }}
                onTimeline={() => setUrl({ monitor: openTimeline === m.id ? '' : m.id })}
                scrollTo={landed.current === m.id}
                showTimeline={openTimeline === m.id} />
            ))}
          </div>
        )}
        {(showNew || editing) && (
          <MonitorModal
            initial={editing}
            onClose={() => { setShowNew(false); setEditing(null); }}
            onSaved={() => { setShowNew(false); setEditing(null); }} />
        )}
      </PageShell>
    </>
  );
}

function MonitorCard({ m, isAdmin, deleting, onEdit, onDelete, onTimeline, showTimeline, scrollTo }: {
  m: MonitorRow;
  scrollTo: boolean;
  isAdmin: boolean;
  onEdit: () => void;
  onDelete: () => void;
  // v0.9.1010 (O11) — çift-tık koruması. Mutasyon uçuştayken buton
  // kilitli: v0.9.882 sekiz yazmayı bu gerekçeyle korumuştu ama kapsamı
  // ProblemDetail + Incident + AdminQuery idi, yani YIKICI tarafa hiç
  // değmemişti. İkinci tık ya 404 gösteriyor ya İKİNCİ AUDIT SATIRI
  // bırakıyordu ("Admin write = audit entry").
  deleting?: boolean;
  onTimeline: () => void;
  showTimeline: boolean;
}) {
  const status = m.lastResult?.status ?? 'unknown';
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => { if (scrollTo) ref.current?.scrollIntoView?.({ block: 'center' }); }, [scrollTo]);
  // v0.10.929 (K5) — henüz sonuç yok (PENDING) sapma değil: 'up' ile aynı nötr
  // sınıf (.status-*-operational artık nötr). Gerçek 'degraded' amber kalır.
  const cls = status === 'down' ? 'outage' : status === 'degraded' ? 'degraded' : 'operational';
  const lastChecked = m.lastResult?.time ? tsLong(m.lastResult.time) : '—';
  return (
    <div ref={ref} className={`status-row status-row-${cls}`}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0, flexWrap: 'wrap' }}>
        <span className={`status-dot status-dot-${cls}`} />
        <span style={{ fontWeight: 600 }}>{m.name}</span>
        <span className="badge b-gray" style={{ textTransform: 'uppercase', letterSpacing: '.4px' }}>{m.type}</span>
        {!m.enabled && <span style={{ fontSize: 11, color: 'var(--text3)' }}>{uiT('ui.m.disabled')}</span>}
        {(m.type === 'http' || m.type === 'keyword') && m.url && (
          <span style={{
            fontSize: 11, fontFamily: 'var(--font-mono)', color: 'var(--text3)',
            maxWidth: 320, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
          }} title={m.url}>{m.url}</span>
        )}
        {(m.type === 'tcp' || m.type === 'ssl-cert') && m.target && (
          <span style={{
            fontSize: 11, fontFamily: 'var(--font-mono)', color: 'var(--text3)',
            maxWidth: 320, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
          }} title={m.target}>{m.target}</span>
        )}
        {m.type === 'keyword' && m.keyword && (
          <span className="badge b-gray" style={{ fontSize: 10 }}
            title={m.keywordInvert ? uiT('ui.m.downWhenThisStringIsPresent') : uiT('ui.m.downWhenThisStringIsMissing')}>
            {m.keywordInvert ? '≠' : '∋'} "{m.keyword}"
          </span>
        )}
        {m.type === 'heartbeat' && m.heartbeatToken && (
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
            <code style={{
              fontSize: 11, padding: '2px 6px', borderRadius: 3,
              background: 'var(--bg0)', color: 'var(--text2)',
            }}>
              /api/heartbeats/{m.heartbeatToken.slice(0, 8)}…
            </code>
            <CopyButton
              value={`${window.location.origin}/api/heartbeats/${m.heartbeatToken}`}
              title={uiT('ui.m.copyCronFriendlyHeartbeatUrl')} />
          </span>
        )}
        {m.lastResult?.message && (
          <span style={{ color: 'var(--text3)', fontSize: 12, maxWidth: 320, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={m.lastResult.message}>
            · {m.lastResult.message}
          </span>
        )}
        {showTimeline && <Timeline monitorId={m.id} />}
      </div>
      <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexShrink: 0 }}>
        {/* Uptime % rollup — 1h / 24h side-by-side. Coloured by
            health: ≥99.9% neutral (K5), ≥99% amber, below = red. Standard
            SLO three-band visual signal. Hidden when no probe data
            yet (fresh monitor). */}
        {m.stats && m.stats.probes24h > 0 && (
          <UptimeChip stats={m.stats} />
        )}
        {m.type === 'ssl-cert' && m.lastResult?.detail !== undefined && (
          <CertDaysChip days={m.lastResult.detail} warnDays={m.certWarnDays ?? 14} />
        )}
        {m.lastResult?.latencyMs !== undefined && m.lastResult.latencyMs > 0 && (
          <span style={{ color: 'var(--text3)', fontSize: 11, fontFamily: 'var(--font-mono)' }} title={uiT('ui.m.lastProbeLatency')}>
            {fmtMs(m.lastResult.latencyMs)}
          </span>
        )}
        <span style={{ color: 'var(--text3)', fontSize: 11 }} title={uiT('ui.m.lastChecked', { a: lastChecked })}>
          {uiT('ui.m.everyT', { a: fmtMs(m.intervalSec * 1000) })}
        </span>
        <span className={`status-pill status-pill-${cls}`}>{status === 'unknown' && m.statsFailed ? uiT('unread.value')
          : <>{status === 'unknown' ? uiT('ui.m.pending') : stateText(status, true)}</>}</span>
        <Button variant="secondary" size="sm" onClick={onTimeline}>
          {showTimeline ? '▲' : uiT('ui.m.history')}
        </Button>
        {isAdmin && (
          <>
            <Button variant="secondary" size="sm" onClick={onEdit}>{uiT('ui.m.edit2')}</Button>
            <Button variant="ghost-danger" size="sm" loading={deleting} onClick={onDelete}>{uiT('ui.m.delete')}</Button>
          </>
        )}
      </div>
    </div>
  );
}

// UptimeChip — 1h / 24h uptime percentages displayed side-by-side
// next to the status pill. Uses a three-band SLO visual: ≥99.9%
// neutral (v0.10.929 K5 — sağlıklı bant renk almaz), ≥99% amber, below = red. The
// breakpoints match the de-facto industry convention (Pingdom /
// BetterStack / UptimeRobot all use the same 99 / 99.9 split).
function UptimeChip({ stats }: { stats: MonitorStats }) {
  const fmt = (v: number) => {
    if (v >= 99.99) return fmtPct(100);
    if (v >= 99)    return fmtPct(v, 2);
    return fmtPct(v, 1);
  };
  const tone = (v: number) =>
    v >= 99.9 ? 'var(--text2)' :
    v >= 99   ? 'var(--warn)' :
                'var(--err)';
  return (
    <span title={uiT('ui.m.uptime1h24h', { a: fmt(stats.uptime1h), b: fmt(stats.uptime24h) }) + '\n' +
                 uiT('ui.m.avgLatency1hMs24hMs', { a: fmtMs(stats.avgLatencyMs1h), b: fmtMs(stats.avgLatencyMs24h) }) + '\n' +
                 uiT('ui.m.sample24hProbes', { a: stats.probes24h })}
          style={{
            display: 'inline-flex', alignItems: 'baseline', gap: 8,
            padding: '2px 8px', borderRadius: 4,
            background: 'var(--bg3)', border: '1px solid var(--border)',
            fontFamily: 'var(--font-mono)',
            fontVariantNumeric: 'tabular-nums', fontSize: 11,
          }}>
      <span style={{ color: 'var(--text3)', fontSize: 9, fontWeight: 700, letterSpacing: '0.4px', textTransform: 'uppercase' }}>{uiT('ui.m.h1')}</span>
      <span style={{ color: tone(stats.uptime1h), fontWeight: 600 }}>{fmt(stats.uptime1h)}</span>
      <span style={{ color: 'var(--border)' }}>·</span>
      <span style={{ color: 'var(--text3)', fontSize: 9, fontWeight: 700, letterSpacing: '0.4px', textTransform: 'uppercase' }}>{uiT('ui.m.h24')}</span>
      <span style={{ color: tone(stats.uptime24h), fontWeight: 600 }}>{fmt(stats.uptime24h)}</span>
    </span>
  );
}

// CertDaysChip — days remaining until the leaf cert expires, colour-banded
// against the monitor's warn threshold. Negative = already expired.
function CertDaysChip({ days, warnDays }: { days: number; warnDays: number }) {
  const tone = days < 0 ? 'var(--err)' : days < warnDays ? 'var(--warn)' : 'var(--text2)'; // v0.10.929 (K5) — pencere dışı nötr
  const label = uiT(days < 0 ? 'ui.m.certExpiredN' : 'ui.m.certLeftN', { n: Math.abs(days) });
  return (
    <span title={uiT('ui.m.certificateWarnD', { a: uiT(days < 0 ? 'ui.m.certExpiredN' : 'ui.m.certLeftN', { n: Math.abs(days) }), b: warnDays })}
      style={{
        display: 'inline-flex', alignItems: 'center', gap: 4,
        padding: '2px 8px', borderRadius: 4,
        background: 'var(--bg3)', border: '1px solid var(--border)',
        fontFamily: 'var(--font-mono)',
        fontVariantNumeric: 'tabular-nums', fontSize: 11, color: tone, fontWeight: 600,
      }}>
      🔒 {label}
    </span>
  );
}

function Timeline({ monitorId }: { monitorId: string }) {
  const q = useMonitorTimeline(monitorId, 60);
  const lang = useLang();
  const rows = q.data ?? [];
  if (isUnread(q)) return <span className="cell-warn">{tf('readErr.short', lang, { name: t('unread.monitorHistory', lang) })}</span>;
  if (rows.length === 0) return <span style={{ fontSize: 11, color: 'var(--text3)' }}>{uiT('ui.m.noHistoryYet')}</span>;
  // Status-bar style — 60 little blocks, leftmost = oldest, rightmost = newest.
  const ordered = [...rows].reverse();
  return (
    <span style={{ display: 'inline-flex', gap: 1, alignItems: 'center', marginLeft: 8 }}>
      {ordered.map(r => {
        // v0.10.929 (K5) — 'up' tiki nötr; renk yalnız down/degraded sapmasında.
        const c = r.status === 'up' ? 'var(--text3)' : r.status === 'down' ? 'var(--err)' : 'var(--warn)';
        const t = `${stateText(r.status, true)} · ${tsLong(r.time)}${r.latencyMs ? ` · ${fmtMs(r.latencyMs)}` : ''}${r.message ? ` · ${r.message}` : ''}`;
        return (
          <span key={r.time} title={t}
            style={{ width: 4, height: 14, background: c, borderRadius: 1, opacity: .85 }} />
        );
      })}
    </span>
  );
}

function MonitorModal({ initial, onClose, onSaved }: {
  initial: MonitorRow | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [m, setM] = useState<Partial<Monitor>>(initial ?? {
    type: 'http', name: '', url: '', method: 'GET',
    expectedStatus: 200, timeoutSec: 5, intervalSec: 60, enabled: true,
  });
  const [error, setError] = useState<string | null>(null);
  // Mutation hooks: isPending drives the busy spinner;
  // onSuccess invalidates the monitors list automatically.
  const createMonitor = useCreateMonitor();
  const updateMonitor = useUpdateMonitor();
  const busy = createMonitor.isPending || updateMonitor.isPending;
  // Advanced section is collapsed by default for new monitors so the
  // form stays approachable; auto-expand when editing an existing
  // monitor that has non-default advanced values.
  const [showAdvanced, setShowAdvanced] = useState(() => {
    if (!initial) return false;
    return initial.method !== 'GET'
        || initial.expectedStatus !== 200
        || initial.timeoutSec !== 5;
  });

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    try {
      if (initial) await updateMonitor.mutateAsync({ id: initial.id, patch: m });
      else         await createMonitor.mutateAsync(m);
      onSaved();
    } catch (err: unknown) {
      setError(apiErrorText(err, uiT('ui.m.saveFailed')));
    }
  };

  return (
    <Modal
      open={true}
      onClose={onClose}
      title={initial ? uiT('ui.m.editMonitor', { a: initial.name }) : uiT('ui.m.newMonitor2')}
      size="md"
      initialFocus="input[name=name]"
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>{uiT('ui.m.cancel')}</Button>
          <Button variant="primary" type="submit" form="monitor-form" loading={busy}>
            {initial ? uiT('ui.m.save') : uiT('ui.m.create')}
          </Button>
        </>
      }>
      <form id="monitor-form" onSubmit={submit}>
        <Stack gap={3}>
          <Field
            label={uiT('ui.m.name')}
            name="name"
            required
            value={m.name ?? ''}
            onChange={e => setM({ ...m, name: e.target.value })}
            placeholder="api.example.com health" />
          <UiRow gap={3}>
            <div style={{ flex: 1 }}>
              <SelectField
                label={uiT('ui.m.type')}
                value={m.type ?? 'http'}
                onChange={e => {
                  const t = e.target.value as MonitorType;
                  setM({
                    ...m, type: t,
                    // Seed the ssl-cert warn threshold so the field isn't
                    // blank the moment the operator picks the type.
                    ...(t === 'ssl-cert' && !m.certWarnDays ? { certWarnDays: 14 } : {}),
                  });
                }}>
                <option value="http">{uiT('ui.m.httpProbe')}</option>
                <option value="tcp">{uiT('ui.m.tcpPort')}</option>
                <option value="ssl-cert">{uiT('ui.m.sslCertificate')}</option>
                <option value="keyword">{uiT('ui.m.keywordHttpBody')}</option>
                <option value="heartbeat">{uiT('ui.m.heartbeatPassive')}</option>
              </SelectField>
            </div>
            <div style={{ flex: 1 }}>
              <Field
                label={m.type === 'heartbeat' ? uiT('ui.m.graceWindowSec') : uiT('ui.m.probeIntervalSec')}
                required type="number" min={5}
                value={m.intervalSec ?? 60}
                onChange={e => setM({ ...m, intervalSec: Number(e.target.value) })} />
            </div>
          </UiRow>
          {m.type === 'tcp' && (
            <UiRow gap={3}>
              <div style={{ flex: 2 }}>
                <Field
                  label={uiT('ui.m.targetHostPort')}
                  required
                  value={m.target ?? ''}
                  onChange={e => setM({ ...m, target: e.target.value })}
                  placeholder="db.internal:5432" />
              </div>
              <div style={{ flex: 1 }}>
                <Field
                  label={uiT('ui.m.timeoutSec')}
                  type="number" min={1} max={30}
                  value={m.timeoutSec ?? 5}
                  onChange={e => setM({ ...m, timeoutSec: Number(e.target.value) })} />
              </div>
            </UiRow>
          )}
          {m.type === 'ssl-cert' && (
            <>
              <UiRow gap={3}>
                <div style={{ flex: 2 }}>
                  <Field
                    label={uiT('ui.m.targetHost443')}
                    required
                    value={m.target ?? ''}
                    onChange={e => setM({ ...m, target: e.target.value })}
                    placeholder="example.com" />
                </div>
                <div style={{ flex: 1 }}>
                  <Field
                    label={uiT('ui.m.warnDays')}
                    type="number" min={1} max={3650}
                    value={m.certWarnDays ?? 14}
                    onChange={e => setM({ ...m, certWarnDays: Number(e.target.value) })} />
                </div>
                <div style={{ flex: 1 }}>
                  <Field
                    label={uiT('ui.m.timeoutSec')}
                    type="number" min={1} max={30}
                    value={m.timeoutSec ?? 5}
                    onChange={e => setM({ ...m, timeoutSec: Number(e.target.value) })} />
                </div>
              </UiRow>
              <p style={{ fontSize: 11, color: 'var(--text3)' }}>
                {uiRich('ui.m.certHelp', { a: <b style={{ color: 'var(--err)' }}>{uiT('ui.m.down')}</b>, b: <b>{m.certWarnDays ?? 14}</b> })}
              </p>
            </>
          )}
          {m.type === 'keyword' && (
            <>
              <Field
                label="URL"
                required
                value={m.url ?? ''}
                onChange={e => setM({ ...m, url: e.target.value })}
                placeholder="https://api.example.com/status" />
              <UiRow gap={3}>
                <div style={{ flex: 2 }}>
                  <Field
                    label={uiT('ui.m.keyword')}
                    required
                    value={m.keyword ?? ''}
                    onChange={e => setM({ ...m, keyword: e.target.value })}
                    placeholder={uiT('ui.m.eGOperational')} />
                </div>
                <div style={{ flex: 1 }}>
                  <Field
                    label={uiT('ui.m.timeoutSec')}
                    type="number" min={1} max={30}
                    value={m.timeoutSec ?? 5}
                    onChange={e => setM({ ...m, timeoutSec: Number(e.target.value) })} />
                </div>
              </UiRow>
              <label style={{ display: 'flex', gap: 6, alignItems: 'center', color: 'var(--text2)', fontSize: 12 }}>
                <input type="checkbox" checked={m.keywordInvert ?? false}
                  onChange={e => setM({ ...m, keywordInvert: e.target.checked })} />
                {uiT('ui.m.invertAlertWhenTheKeywordIs')}
              </label>
            </>
          )}
          {m.type === 'http' && (
            <>
              <Field
                label="URL"
                required
                value={m.url ?? ''}
                onChange={e => setM({ ...m, url: e.target.value })}
                placeholder="https://api.example.com/health" />

              {/* Advanced section — Method / Expected status / Timeout
                  hidden by default to keep the basic form short. The
                  reveal toggle keeps "the simple case is one URL +
                  one interval" as the default UX. */}
              <Button
                variant="ghost" size="sm"
                onClick={() => setShowAdvanced(s => !s)}
                style={{ alignSelf: 'flex-start', textTransform: 'uppercase', letterSpacing: '0.3px' }}
                aria-expanded={showAdvanced}
                leftIcon={<span style={{ fontSize: 9 }}>{showAdvanced ? '▼' : '▶'}</span>}>
                {uiT('ui.m.advancedSettings')}
              </Button>
              {showAdvanced && (
                <UiRow gap={3}>
                  <div style={{ flex: 1 }}>
                    <SelectField
                      label={uiT('ui.m.method')}
                      value={m.method ?? 'GET'}
                      onChange={e => setM({ ...m, method: e.target.value })}>
                      {['GET', 'HEAD', 'POST'].map(x => <option key={x} value={x}>{x}</option>)}
                    </SelectField>
                  </div>
                  <div style={{ flex: 1 }}>
                    <Field
                      label={uiT('ui.m.expectedStatus')}
                      type="number" min={100} max={599}
                      value={m.expectedStatus ?? 200}
                      onChange={e => setM({ ...m, expectedStatus: Number(e.target.value) })} />
                  </div>
                  <div style={{ flex: 1 }}>
                    <Field
                      label={uiT('ui.m.timeoutSec')}
                      type="number" min={1} max={60}
                      value={m.timeoutSec ?? 5}
                      onChange={e => setM({ ...m, timeoutSec: Number(e.target.value) })} />
                  </div>
                </UiRow>
              )}
            </>
          )}
          {m.type === 'heartbeat' && (
            <p style={{ fontSize: 11, color: 'var(--text3)' }}>
              {uiRich('ui.m.heartbeatHelp', { a: <b>{fmtMs((m.intervalSec ?? 0) * 1000)}</b>, b: <b style={{ color: 'var(--err)' }}>{uiT('ui.m.down')}</b> })}
            </p>
          )}
          <label style={{ display: 'flex', gap: 6, alignItems: 'center', color: 'var(--text2)', fontSize: 12 }}>
            <input type="checkbox" checked={m.enabled ?? true}
              onChange={e => setM({ ...m, enabled: e.target.checked })} />
            {uiT('ui.m.enabled')}
          </label>
          {error && <div className="trp-error">{error}</div>}
        </Stack>
      </form>
    </Modal>
  );
}

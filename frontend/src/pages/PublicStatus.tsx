import { apiErrorText } from '@/lib/apiErrorText';
import { useState, FormEvent } from 'react';
import { useQuery } from '@tanstack/react-query';
import { TelescopeIcon } from '@/components/TelescopeIcon';
import { ThemeToggle } from '@/components/ThemeToggle';
import { Spinner, Empty } from '@/components/Spinner';
import { Button } from '@/components/ui';
import { fmtDateTime, fmtPct, tsLong, fmtFixed } from '@/lib/utils';
import { uiT, stateText, useLang } from '@/lib/i18n';

// /public-status — customer-facing status page. Standalone
// layout (no sidebar, no auth, no Coremetry chrome). Polls
// /api/public-status every 30s. Subscribers post their email
// to get notified when incidents are published.
//
// v0.5.179 — visual overhaul modelled on status.claude.com:
// big hero headline + status pill, narrower content column,
// minimal component rows (no card chrome), incidents grouped
// by recency bucket. Same data contract; only the layout
// changed.

interface ComponentRow {
  id: string;
  name: string;
  description?: string;
  status: 'operational' | 'degraded' | 'outage' | 'unknown';
  /** Açıklama satırının kodu; cümlesi katalogda. */
  reason?: string;
  uptimeDays?: number[];
}

interface IncidentRow {
  id: string;
  title: string;
  body?: string;
  status: string;
  severity: string;
  startedAt: number;
  resolvedAt?: number;
}

// unknown: durum okunamadı; "çalışıyor" denmez.
type OverallStatus = 'operational' | 'degraded' | 'outage' | 'unknown';

interface StatusResp {
  title: string;
  description?: string;
  supportUrl?: string;
  status: OverallStatus;
  checkedAt: string;
  components: ComponentRow[];
  incidents: IncidentRow[];
}

export default function PublicStatusPage() {
  useLang(); // uiT kanca değil: dil değişince yeniden çiz
  // v0.8.275 — React Query replaces the hand-rolled poll. The old
  // 20-line lifecycle (setInterval + document.hidden guard + on-vis
  // refresh) is exactly what RQ gives for free: interval refetches
  // pause on hidden tabs by default, and the app-level
  // refetchOnWindowFocus brings a returning operator current.
  // credentials:'omit' — the page is public by contract; never send
  // a session cookie from a status embed.
  const q = useQuery<StatusResp>({
    queryKey: ['public-status'],
    queryFn: async () => {
      const r = await fetch('/api/public-status', { credentials: 'omit' });
      if (!r.ok) throw new Error(`HTTP ${r.status}`);
      return r.json() as Promise<StatusResp>;
    },
    refetchInterval: 30_000,
    // staleTime trails the interval (scale-audit 2026-07-20) — a
    // re-mount inside the window shouldn't refetch early; the public
    // status page has high fan-out (many concurrent embeds).
    staleTime: 25_000,
  });
  const data: StatusResp | null | undefined =
    q.isPending ? undefined : q.isError ? null : q.data;

  if (data === undefined) {
    return (
      <div style={{ minHeight: '100vh', display: 'grid', placeItems: 'center', background: 'var(--bg0)' }}>
        <Spinner label={uiT('ui.m.loadingStatus')} />
      </div>
    );
  }
  if (data === null) {
    return (
      <div style={{ minHeight: '100vh', display: 'grid', placeItems: 'center', background: 'var(--bg0)' }}>
        <Empty icon="⚠" title={uiT('ui.m.couldNotLoadStatus')}>
          {uiT('ui.m.theStatusFeedDidntRespondIt')}
        </Empty>
      </div>
    );
  }

  return (
    <div style={{
      minHeight: '100vh', background: 'var(--bg0)',
      display: 'flex', flexDirection: 'column',
    }}>
      {/* Slim top bar — wordmark on the left, theme toggle on
          the right. No chrome, no buttons, no navigation. The
          page IS the status. */}
      <div style={{
        display: 'flex', alignItems: 'center', gap: 10,
        padding: '18px 32px',
        borderBottom: '1px solid var(--border)',
      }}>
        <TelescopeIcon size={24} />
        <div style={{ fontSize: 14, fontWeight: 700, color: 'var(--text)' }}>
          {data.title && data.title !== 'Service Status' && data.title !== 'Acme Status'
            ? data.title
            : uiT('ui.m.status3')}
        </div>
        <span style={{ marginLeft: 'auto' }} />
        <ThemeToggle />
      </div>

      <div style={{
        maxWidth: 720, margin: '0 auto',
        padding: '56px 24px 64px',
        width: '100%', flex: 1,
      }}>
        {/* Hero — large headline + small pill underneath.
            status.claude.com style is "answer the question on
            arrival" — the visitor's first read should be the
            three-word verdict. */}
        <Hero status={data.status} description={data.description} checkedAt={data.checkedAt} />

        {/* Components — flat list, no card chrome. Status
            pill on the right, optional 90-day uptime bar
            underneath. */}
        {data.components.length > 0 && (
          <section style={{ marginTop: 56 }}>
            <SectionHeading>{uiT('ui.m.components')}</SectionHeading>
            <div style={{
              border: '1px solid var(--border)', borderRadius: 8,
              overflow: 'hidden',
              background: 'var(--bg1)',
            }}>
              {data.components.map((c, i) => (
                <ComponentLine key={c.id} c={c} first={i === 0} />
              ))}
            </div>
          </section>
        )}

        {/* Past incidents — grouped by recency bucket so the
            "what happened today" question lands first. */}
        {data.incidents.length > 0 ? (
          <section style={{ marginTop: 56 }}>
            <SectionHeading>{uiT('ui.m.pastIncidents')}</SectionHeading>
            <IncidentList incidents={data.incidents} />
          </section>
        ) : (
          <section style={{ marginTop: 56 }}>
            <SectionHeading>{uiT('ui.m.pastIncidents')}</SectionHeading>
            <div style={{
              padding: 24, textAlign: 'center',
              color: 'var(--text3)', fontSize: 13,
              border: '1px solid var(--border)', borderRadius: 8,
              background: 'var(--bg1)',
            }}>
              {uiT('ui.m.noIncidentsReported')}
            </div>
          </section>
        )}

        {/* Subscribe — boxed at the bottom, intentionally
            small so it doesn't dominate above-the-fold. */}
        <section style={{ marginTop: 56 }}>
          <SubscribeForm />
        </section>

        <div style={{
          marginTop: 64,
          paddingTop: 24,
          borderTop: '1px solid var(--border)',
          color: 'var(--text3)', fontSize: 11,
          display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 6,
        }}>
          <TelescopeIcon size={12} /> <span>{uiT('ui.m.poweredByCoremetry')}</span>
        </div>
      </div>
    </div>
  );
}

function SectionHeading({ children }: { children: React.ReactNode }) {
  return (
    <div style={{
      fontSize: 11, fontWeight: 600,
      color: 'var(--text3)',
      letterSpacing: 1.2,
      textTransform: 'uppercase',
      marginBottom: 14,
    }}>
      {children}
    </div>
  );
}

function Hero({ status, description, checkedAt }: {
  status: OverallStatus;
  description?: string;
  checkedAt: string;
}) {
  const headline = status === 'operational' ? uiT('ui.m.pubAllOk')
    : status === 'degraded'    ? uiT('ui.m.pubDegraded')
    : status === 'unknown'     ? uiT('ui.m.pubUnknown')
    :                            uiT('ui.m.pubOutage');
  const accent = status === 'operational' ? 'var(--ok)'
    : status === 'degraded'    ? 'var(--warn)'
    : status === 'unknown'     ? 'var(--text3)'
    :                            'var(--err)';
  return (
    <div style={{
      padding: '32px 24px',
      borderRadius: 12,
      background: status === 'operational'
        ? 'rgba(63,185,80,0.08)'
        : status === 'degraded'
          ? 'rgba(245,159,0,0.08)'
          : status === 'unknown'
            ? 'var(--bg1)'
            : 'rgba(255,82,82,0.08)',
      border: `1px solid ${accent}`,
    }}>
      <div style={{
        display: 'inline-flex', alignItems: 'center', gap: 8,
        marginBottom: 14,
      }}>
        <span style={{
          width: 10, height: 10, borderRadius: '50%',
          background: accent,
          boxShadow: `0 0 8px ${accent}`,
        }} />
        <span style={{
          fontSize: 12, fontWeight: 700,
          color: accent,
        }}>{statusLabel(status)}</span>
      </div>
      <div style={{
        fontSize: 28, fontWeight: 700,
        color: 'var(--text)', lineHeight: 1.25,
        marginBottom: description ? 14 : 10,
      }}>
        {headline}
      </div>
      {description && (
        <div style={{
          fontSize: 14, color: 'var(--text2)', lineHeight: 1.55,
          marginBottom: 10,
        }}>
          {description}
        </div>
      )}
      <div style={{
        fontSize: 11, color: 'var(--text3)',
      }}>
        {uiT('ui.m.lastUpdated')} {fmtDateTime(new Date(checkedAt))} {uiT('ui.m.refreshesEvery30s')}
      </div>
    </div>
  );
}

function statusLabel(s: OverallStatus): string {
  return uiT(s === 'operational' ? 'ui.m.pubStOk' : s === 'degraded' ? 'ui.m.pubStDegraded' : s === 'unknown' ? 'ui.m.pubStNoData' : 'ui.m.pubStOutage');
}

const REASON: Record<string, string> = {
  errors: 'ui.m.pubWhyErrors', slow: 'ui.m.pubWhySlow', down: 'ui.m.pubWhyDown',
  slowResponse: 'ui.m.pubWhySlowResponse', noData: 'ui.m.pubWhyNoData',
};

function ComponentLine({ c, first }: { c: ComponentRow; first: boolean }) {
  const cls = c.status === 'operational' ? 'operational'
    : c.status === 'degraded'    ? 'degraded'
    : c.status === 'outage'      ? 'outage'
    :                              'unknown';
  const color = cls === 'operational' ? 'var(--ok)'
    : cls === 'degraded' ? 'var(--warn)'
    : cls === 'outage'   ? 'var(--err)'
    : 'var(--text3)';
  return (
    <div style={{
      padding: '14px 18px',
      borderTop: first ? 'none' : '1px solid var(--divider)',
    }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
        <span style={{
          width: 8, height: 8, borderRadius: '50%',
          background: color,
          boxShadow: cls !== 'unknown' ? `0 0 4px ${color}` : 'none',
          flexShrink: 0,
        }} />
        <div style={{ flex: 1, minWidth: 0 }}>
          <div style={{ fontSize: 14, fontWeight: 500, color: 'var(--text)' }}>
            {c.name}
          </div>
          {c.description && (
            <div style={{ fontSize: 12, color: 'var(--text3)', marginTop: 2 }}>
              {c.description}
            </div>
          )}
          {c.reason && (
            <div style={{ fontSize: 12, color, marginTop: 2 }}>
              {uiT(REASON[c.reason] ?? 'ui.m.pubWhyIssue')}
            </div>
          )}
        </div>
        <div style={{
          fontSize: 12, color, fontWeight: 600,
          flexShrink: 0,
        }}>
          {statusLabel(c.status)}
        </div>
      </div>
      {c.uptimeDays && c.uptimeDays.length > 0 && (
        <div style={{ marginTop: 14, marginLeft: 20 }}>
          <UptimeBar days={c.uptimeDays} />
          <div style={{
            display: 'flex', justifyContent: 'space-between',
            fontSize: 10, color: 'var(--text3)', marginTop: 6,
          }}>
            <span>{uiT('ui.m.daysAgoN', { n: c.uptimeDays.length })}</span>
            <span>{uiT('ui.m.uptimeP', { a: uptimePct(c.uptimeDays) })}</span>
            <span>{uiT('ui.m.today')}</span>
          </div>
        </div>
      )}
    </div>
  );
}

function UptimeBar({ days }: { days: number[] }) {
  return (
    <div style={{ display: 'flex', gap: 2, alignItems: 'center', maxWidth: '100%' }}>
      {days.map((r, i) => {
        let bg = 'var(--ok)';
        let title: string;
        if (r < 0)         { bg = 'var(--bg3)'; title = uiT('ui.m.pubStNoData'); }
        else if (r < 0.95) { bg = 'var(--err)'; title = uiT('ui.m.barMajor', { a: fmtPct(r * 100, 1) }); }
        else if (r < 0.99) { bg = 'var(--warn)'; title = uiT('ui.m.barMinor', { a: fmtPct(r * 100, 1) }); }
        else               { title = uiT('ui.m.uptimeP', { a: fmtPct(r * 100, 1) }); }
        return <span key={i} title={title} style={{
          flex: 1, height: 28, background: bg,
          borderRadius: 2, opacity: 0.9,
        }} />;
      })}
    </div>
  );
}

function uptimePct(days: number[]): string {
  const valid = days.filter(d => d >= 0);
  if (valid.length === 0) return '—';
  const avg = valid.reduce((a, b) => a + b, 0) / valid.length;
  return fmtPct(avg * 100, 2);
}

// IncidentList — groups by recency bucket so the visitor sees
// "what's happening today" first without scanning the full
// history. Matches status.claude.com's "Today / Yesterday /
// older" layout.
function IncidentList({ incidents }: { incidents: IncidentRow[] }) {
  const now = Date.now();
  const dayMs = 86400_000;
  const startOfDay = (ts: number) => {
    const d = new Date(ts / 1e6);
    d.setHours(0, 0, 0, 0);
    return d.getTime();
  };
  const today = new Date(); today.setHours(0, 0, 0, 0);
  const buckets: Record<string, IncidentRow[]> = {};
  const labelFor = (ts: number): string => {
    const day = startOfDay(ts);
    const today0 = today.getTime();
    if (day === today0) return uiT('ui.m.dayToday');
    if (day === today0 - dayMs) return uiT('ui.m.dayYesterday');
    if (now - day < 7 * dayMs) return uiT('ui.m.dayWeek');
    if (now - day < 30 * dayMs) return uiT('ui.m.dayMonth');
    return uiT('ui.m.dayEarlier');
  };
  for (const i of incidents) {
    const k = labelFor(i.startedAt);
    (buckets[k] ??= []).push(i);
  }
  const order = [uiT('ui.m.dayToday'), uiT('ui.m.dayYesterday'), uiT('ui.m.dayWeek'), uiT('ui.m.dayMonth'), uiT('ui.m.dayEarlier')];
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 28 }}>
      {order.flatMap(k => buckets[k] ? [(
        <div key={k}>
          <div style={{
            fontSize: 12, fontWeight: 600,
            color: 'var(--text2)', marginBottom: 10,
          }}>{k}</div>
          <div style={{
            border: '1px solid var(--border)', borderRadius: 8,
            background: 'var(--bg1)', overflow: 'hidden',
          }}>
            {buckets[k].map((i, idx) => (
              <IncidentItem key={i.id} i={i} first={idx === 0} />
            ))}
          </div>
        </div>
      )] : [])}
    </div>
  );
}

function IncidentItem({ i, first }: { i: IncidentRow; first: boolean }) {
  const sevColor = i.severity === 'critical' ? 'var(--err)'
    : i.severity === 'warning' ? 'var(--warn)' : 'var(--text3)';
  const statusLine = i.status === 'resolved' ? stateText('Resolved')
    : i.status === 'acknowledged' ? uiT('ui.m.pubInvestigating')
    : uiT('ui.m.pubOngoing');
  const started = new Date(i.startedAt / 1e6);
  return (
    <div style={{
      padding: '14px 18px',
      borderTop: first ? 'none' : '1px solid var(--divider)',
    }}>
      <div style={{ display: 'flex', alignItems: 'baseline', gap: 10 }}>
        <span style={{
          fontSize: 10, fontWeight: 600,
          color: sevColor,
          textTransform: 'uppercase', letterSpacing: 0.6,
        }}>
          {stateText(i.severity)}
        </span>
        <span style={{ fontSize: 14, fontWeight: 600, color: 'var(--text)' }}>
          {i.title}
        </span>
        <span style={{ marginLeft: 'auto', fontSize: 11, color: 'var(--text3)' }}>
          {statusLine}
        </span>
      </div>
      {i.body && (
        <div style={{
          color: 'var(--text2)', fontSize: 13, lineHeight: 1.55,
          whiteSpace: 'pre-wrap', marginTop: 8,
        }}>{i.body}</div>
      )}
      <div style={{
        color: 'var(--text3)', fontSize: 11, marginTop: 8,
        fontFamily: 'var(--font-mono)',
      }}>
        {fmtDateTime(started)}
        {i.resolvedAt && ` → ${tsLong(i.resolvedAt)}`}
      </div>
    </div>
  );
}

function SubscribeForm() {
  const [email, setEmail] = useState('');
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setMsg(null);
    try {
      const r = await fetch('/api/public-status/subscribe', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ email }),
      });
      if (!r.ok) throw new Error(await r.text());
      const body = await r.json().catch(() => ({} as { message?: string }));
      setMsg({
        kind: 'ok',
        text: body.message
          || uiT('ui.m.checkYourInboxTheSubscriptionIs'),
      });
      setEmail('');
    } catch (err: unknown) {
      setMsg({ kind: 'err', text: apiErrorText(err, uiT('ui.m.subscribeFailed')) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <div style={{
      padding: 24,
      borderRadius: 8,
      background: 'var(--bg1)',
      border: '1px solid var(--border)',
    }}>
      <div style={{ fontSize: 14, fontWeight: 600, color: 'var(--text)' }}>
        {uiT('ui.m.subscribeToUpdates')}
      </div>
      <p style={{ color: 'var(--text3)', fontSize: 12, margin: '6px 0 14px', lineHeight: 1.55 }}>
        {uiT('ui.m.getAnEmailWheneverAnIncident')}
      </p>
      <form onSubmit={submit} style={{ display: 'flex', gap: 8 }}>
        <input required type="email" value={email}
          onChange={e => setEmail(e.target.value)}
          placeholder={uiT('ui.m.youExampleCom')}
          aria-label={uiT('ui.m.emailAddressToSubscribe')}
          style={{ flex: 1 }} />
        <Button variant="primary" type="submit" loading={busy}>
          {uiT('ui.m.subscribe')}
        </Button>
      </form>
      {msg && (
        <div style={{
          marginTop: 10, fontSize: 12,
          color: msg.kind === 'ok' ? 'var(--ok)' : 'var(--err)',
        }}>{msg.text}</div>
      )}
    </div>
  );
}

import { useEffect, useState, type CSSProperties } from 'react';
import { Button } from '@/components/ui';
import { api } from '@/lib/api';
import { useServiceRollouts7d } from '@/lib/queries/services';
import { fmtNum, fmtAgoNs } from '@/lib/utils';
import type { Rollout, DeployImpact, TimeRange } from '@/lib/types';
import { AiThinking } from '@/components/ai/AiThinking'; // v0.10.1384 — tek tip "düşünüyor"
import { rolloutHeadline, rolloutCounts, rolloutExplainVersion, rolloutRowKey } from '@/lib/serviceRolloutLabel';
import { AiGeneratedMark } from '@/components/ai/AiGeneratedMark'; // wave 3 — AI içeriği etiketi
import { useLang, t } from '@/lib/i18n';
import { count, fixed } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';

// Per-row Copilot explain state (v0.5.192). Keyed by rollout
// timestamp so each row remembers its own answer + loading flag
// without all rows sharing state.
type ExplainState =
  | { kind: 'idle' }
  | { kind: 'busy' }
  | { kind: 'ok'; text: string }
  | { kind: 'err'; msg: string };

// DeployHistoryPanel — "Recent rollouts" panel on the service detail
// page. v0.8.x: a "deploy" is now detected as POD/INSTANCE-SET
// TURNOVER (k8s.pod.name / service.instance.id / host_name churn),
// not a service.version bump — many environments keep service.version
// constant, so the version-based markers were pure noise. For each
// rollout: pods replaced + age + the before/after RED diff so the
// operator reads "the rollout regressed p99 by 12%" at a glance. A
// version is shown ONLY when it actually changed across the rollout.
// v0.10.984 (Rollouts v2 P2.3) — rollouts.source="v2" iken sunucu satırları
// rollout_events'ten (KSM) verir (source "ksm"): başlık / sayaç / boş metin
// serviceRolloutLabel.ts'ten, pod-churn metni KSM satırına basılmaz.
export function DeployHistoryPanel({ service, onZoomWindow, cluster = '', range }: {
  service: string;
  // v0.10.717 (multi-cluster) — Topbar Cluster kapsamı: satırlar süzülür
  // (cluster'ı türetilemeyen satır kalır); range cluster linki için.
  cluster?: string;
  range?: TimeRange;
  // v0.9.380 (redesign D4) — ⏱ pencere kapısı: rollout satırı, anın
  // ±30dk'sını sayfanın zoom yığınına push'lar (Service.tsx handleZoom
  // — grafiklerdeki ↻ marker'la liste iki yönlü bağlanır, çift-tık geri
  // çalışır). Verilmezse buton hiç çizilmez (panel başka yerde de yaşar).
  onZoomWindow?: (timeUnixNs: number) => void;
}) {
  const lang = useLang();
  const [rows, setRows] = useState<Rollout[] | null | undefined>(undefined);
  const [tracked, setTracked] = useState(true);
  const [ksm, setKsm] = useState(false);
  const [expanded, setExpanded] = useState<number | null>(null);
  // Per-rollout explain state, keyed by timestamp so the map stays
  // correct even if the rollout list re-fetches. v0.10.984 — KSM satırında
  // zaman + iş yükü (rolloutRowKey; aynı scrape zamanı paylaşılabilir).
  const [explains, setExplains] = useState<Record<string, ExplainState>>({});
  const [copilotEnabled, setCopilotEnabled] = useState<boolean | null>(null);

  // v0.9.360 — strip'le paylaşılan 7g hook (tek istek). Eski hâli her
  // mount'ta Date.now()'dan taze bir ns penceresi basıyordu, yani sunucu
  // cache anahtarı da hiç tekrarlamıyordu.
  const rolloutsQ = useServiceRollouts7d(service);
  useEffect(() => {
    if (rolloutsQ.isError) { setRows(null); return; }
    if (!rolloutsQ.data) return;
    // v0.9.365 — "Recent rollouts" en-yeni-üstte: API ASC döner (strip'in
    // deploys[len-1] sözleşmesi), panel triage için ters çevirir; fmtAgoNs
    // "2h ago"nun "3d ago"nun ALTINDA durması okuma yönünü bozuyordu.
    // v0.10.717 — kapsam seçiliyse yalnız o cluster'ın rollout'ları.
    setRows((rolloutsQ.data.rollouts ?? []).filter(r => !cluster || !r.cluster || r.cluster === cluster).slice().reverse());
    setTracked(rolloutsQ.data.instancesTracked ?? false);
    setKsm(rolloutsQ.data.source === 'ksm');
  }, [rolloutsQ.data, rolloutsQ.isError, cluster]);
  useEffect(() => {
    // Probe the copilot once — if it's not configured, hide the
    // Explain button rather than show one that always 503's.
    api.copilotConfig().then(c => setCopilotEnabled(c.enabled)).catch(() => setCopilotEnabled(false));
  }, [service]);

  const askCopilot = async (row: Rollout) => {
    const key = rolloutRowKey(row); // v0.10.984 — KSM satırları zaman paylaşabilir
    setExplains(s => ({ ...s, [key]: { kind: 'busy' } }));
    try {
      const r = await api.copilotDeployImpact({
        service,
        version: rolloutExplainVersion(row), // v0.8.405; v0.10.984 KSM satırı
        deployTimeNs: row.timeUnixNs,
        windowSec: 600,
      });
      setExplains(s => ({ ...s, [key]: { kind: 'ok', text: r.explanation } }));
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setExplains(s => ({ ...s, [key]: { kind: 'err', msg } }));
    }
  };

  // Don't render anything while loading — keeps the service page
  // layout stable rather than flashing a spinner.
  if (rows === undefined) return null;
  if (rows === null) return null;
  if (rows.length === 0) {
    // Soft hint rather than silent-hiding, so the operator knows the
    // panel WAS rendered and the data just isn't there. Two honest
    // reasons: stable instances (no churn) vs no pod identity at all.
    return (
      <div style={{
        background: 'var(--bg2)', border: '1px solid var(--border)',
        borderRadius: 6, padding: 12, marginBottom: 16,
        fontSize: 12, color: 'var(--text3)',
      }}>
        <div style={{ fontWeight: 700, color: 'var(--text2)', marginBottom: 4 }}>
          ↻ Recent rollouts
        </div>
        {ksm
          ? 'No rollouts in the last 7 days — KSM saw no generation change on this service’s workloads.'
          : tracked
          ? 'No rollouts (pod-set turnover) in the last 7 days — the service’s instances have been stable.'
          : 'This service emits no pod identity (k8s.pod.name / service.instance.id / host.name), so rollouts can’t be detected.'}
      </div>
    );
  }

  return (
    <div style={{
      background: 'var(--bg2)', border: '1px solid var(--border)',
      borderRadius: 6, padding: 12, marginBottom: 16,
    }}>
      <div style={{
        fontSize: 11, color: 'var(--text2)',
        fontWeight: 600, letterSpacing: '0.5px',
        textTransform: 'uppercase', marginBottom: 8,
        display: 'flex', alignItems: 'baseline', gap: 8,
      }}>
        <span>↻ Recent rollouts</span>
        <span style={{ fontSize: 10, color: 'var(--text3)', fontWeight: 400, textTransform: 'none', letterSpacing: 0 }}>
          {ksm ? 'KSM rollouts' : 'pod-set turnover'} · ±10 min impact
        </span>
      </div>
      <div style={{ display: 'flex', flexDirection: 'column' }}>
        {rows.map((r, i) => {
          const open = expanded === i;
          return (
            <div key={rolloutRowKey(r)}
              style={{
                padding: '8px 0',
                borderTop: i > 0 ? '1px solid var(--divider)' : 'none',
              }}>
              <div onClick={() => setExpanded(open ? null : i)}
                style={{
                  display: 'flex', alignItems: 'center', gap: 10,
                  cursor: r.impact ? 'pointer' : 'default',
                }}>
                <span style={{ fontSize: 10, color: 'var(--text3)', width: 14 }}>
                  {r.impact ? (open ? '▼' : '▶') : ''}
                </span>
                <span style={{ fontSize: 12, fontWeight: 600 }}>
                  {rolloutHeadline(r)}
                </span>
                <span style={{ fontSize: 11, color: 'var(--text3)', fontFamily: 'var(--font-mono)' }}
                  title={rolloutCounts(r).title}>
                  {rolloutCounts(r).text}
                </span>
                {r.versionAfter && (
                  <span style={{ fontSize: 11, color: 'var(--text3)', fontFamily: 'var(--font-mono)' }}
                    title="container image tag changed at this rollout">
                    {(r.versionBefore || '?')}→{r.versionAfter}
                  </span>
                )}
                {/* v0.10.717 — rollout'un cluster'ı, cluster detayına link (entity). */}
                {r.cluster && (
                  <EntityLink to={{ kind: 'record', rec: { type: 'cluster', id: r.cluster, name: r.cluster, clusterId: r.cluster }, opts: { range } }}
                    className="badge b-gray mono" title={t('ui.t.clusterDetails', lang)}
                    onClick={e => e.stopPropagation()}>
                    {r.cluster}
                  </EntityLink>
                )}
                <span style={{ fontSize: 11, color: 'var(--text3)' }}>
                  {fmtAgoNs(r.timeUnixNs)}
                </span>
                <span style={{ flex: 1 }} />
                {onZoomWindow && (
                  <Button variant="secondary" size="xs"
                    onClick={(e) => { e.stopPropagation(); onZoomWindow(r.timeUnixNs); }}
                    title={t('ui.t.narrowCharts30Minutes', lang)}>
                    ⏱ pencereye git
                  </Button>
                )}
                {r.impact ? <DeltaChips imp={r.impact} /> : (
                  <span style={{ fontSize: 11, color: 'var(--text3)' }}>
                    impact pending
                  </span>
                )}
              </div>
              {open && r.impact && (
                <>
                  <ExpandedDiff imp={r.impact} />
                  {/* Inline Copilot explain — opt-in per row. Hidden
                      when the copilot isn't configured so we don't
                      render a button that just 503's. Stop click
                      propagation so the row's expand toggle doesn't
                      also fire. */}
                  {copilotEnabled && (() => {
                    const key = rolloutRowKey(r);
                    const st = explains[key] ?? { kind: 'idle' as const };
                    return (
                      <div style={{ marginTop: 10 }}
                        onClick={e => e.stopPropagation()}>
                        {st.kind === 'busy' && <AiThinking variant="row" label={t('ui.t.cosreThinking', lang)} />}
                        {(st.kind === 'idle' || st.kind === 'err') && (
                          <Button variant="accent" size="sm"
                            onClick={() => askCopilot(r)}
                            title="Ask CoSRE whether this rollout looks clean, regressed, or rollback-worthy">
                            ✨ {st.kind === 'err' ? 'Re-ask' : 'Explain'} rollout
                          </Button>
                        )}
                        {st.kind === 'err' && (
                          <span style={{
                            marginLeft: 8, fontSize: 11, color: 'var(--err)',
                          }}>{st.msg}</span>
                        )}
                        {st.kind === 'ok' && (
                          <div style={{
                            marginTop: 4, padding: 10,
                            background: 'var(--bg)',
                            border: '1px solid var(--border)',
                            borderRadius: 4, fontSize: 12,
                            lineHeight: 1.55,
                            whiteSpace: 'pre-wrap',
                          }}>
                            <AiGeneratedMark style={{ marginBottom: 4 }} />
                            <div style={{
                              fontSize: 10, color: 'var(--accent2)',
                              textTransform: 'uppercase', letterSpacing: 0.4,
                              marginBottom: 6, fontWeight: 600,
                            }}>✨ CoSRE</div>
                            {st.text}
                          </div>
                        )}
                      </div>
                    );
                  })()}
                </>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

function DeltaChips({ imp }: { imp: DeployImpact | null }) {
  if (!imp) return null;
  // Pre-rollout with zero samples isn't a real "regression" — it's
  // just first traffic. Render a neutral chip rather than a
  // misleading 100% red flag.
  const p99Stable = imp.before.p99Ms === 0;
  const errStable = imp.before.errorRate === 0 && imp.after.errorRate === 0;
  return (
    <span style={{ display: 'inline-flex', gap: 6, fontSize: 11,
      fontFamily: 'var(--font-mono)' }}>
      <DeltaChip label="p99" pct={p99Stable ? null : imp.p99DeltaPct} suffix="%" />
      <DeltaChip label="err" pct={errStable ? null : imp.errorRateDeltaPct} suffix="pp" />
      <DeltaChip label="avg" pct={imp.before.avgMs === 0 ? null : imp.avgDeltaPct} suffix="%" />
    </span>
  );
}

function DeltaChip({ label, pct, suffix }: { label: string; pct: number | null; suffix: string }) {
  const lang = useLang();
  if (pct === null) {
    return (
      <span style={{
        padding: '2px 6px', borderRadius: 3,
        background: 'var(--bg3)', color: 'var(--text3)',
      }}>{label} —</span>
    );
  }
  // Colour bands. Latency / avg in percent; error rate in
  // percentage points (already pre-multiplied). > 5% worse =
  // red, > 1% worse = amber, < -5% better = neutral --text2
  // (v0.10.929 K5 — iyileşme renksiz, Sparkline emsali).
  const color = pct > 5 ? 'var(--err)'
    : pct > 1 ? 'var(--warn)'
    : pct < -5 ? 'var(--text2)'
    : 'var(--text3)';
  const sign = pct > 0 ? '+' : '';
  const num = (digits: number) => suffix === '%' ? percent(pct, lang, { from: 'pct', digits }) : fixed(pct, digits, lang) + suffix;
  return (
    <span style={{
      padding: '2px 6px', borderRadius: 3,
      background: 'var(--bg3)', color,
    }}
      title={`${label} delta: ${sign}${num(2)}`}>
      {label} {sign}{num(1)}
    </span>
  );
}

const DIFF_TH: CSSProperties = { color: 'var(--text2)', fontSize: 'var(--fs-xs)', fontWeight: 600 };

function ExpandedDiff({ imp }: { imp: DeployImpact }) {
  const lang = useLang();
  return (
    <div style={{
      marginTop: 8, padding: 10, borderRadius: 4,
      background: 'var(--bg)', border: '1px solid var(--border)',
      fontSize: 11, color: 'var(--text2)',
    }}>
      <div style={{ display: 'grid', gridTemplateColumns: 'auto 1fr 1fr', gap: '4px 14px', alignItems: 'center' }}>
        <span style={{ color: 'var(--text3)' }}></span>
        {/* v0.10.928 (Y3) — kolon başlığı, `thead th` ile aynı düz dil:
            text2 · fs-xs · 600, büyük harf/izleme yok. */}
        <span style={DIFF_TH}>Before</span>
        <span style={DIFF_TH}>After</span>

        <span>Spans</span>
        <span className="mono">{fmtNum(imp.before.count)}</span>
        <span className="mono">{fmtNum(imp.after.count)}</span>

        <span>RPS</span>
        <span className="mono">{fixed(imp.before.rps, 2, lang)}</span>
        <span className="mono">{fixed(imp.after.rps, 2, lang)}</span>

        <span>Error rate</span>
        <span className="mono">{percent(imp.before.errorRate, lang, { from: 'ratio', digits: 2 })}</span>
        <span className="mono">{percent(imp.after.errorRate, lang, { from: 'ratio', digits: 2 })}</span>

        <span>p99 ms</span>
        <span className="mono">{count(imp.before.p99Ms, lang)}</span>
        <span className="mono">{count(imp.after.p99Ms, lang)}</span>

        <span>avg ms</span>
        <span className="mono">{fixed(imp.before.avgMs, 1, lang)}</span>
        <span className="mono">{fixed(imp.after.avgMs, 1, lang)}</span>
      </div>
    </div>
  );
}


import { useEffect, useState } from 'react';
import { activeLang } from '@/lib/format/lang';
import { fmtMs, fmtPct } from '@/lib/utils';
import { api } from '@/lib/api';
import { Button } from '@/components/ui/Button';
import { AlertSourceBadge } from '@/components/AlertSourceBadge';
import { tf, useLang, uiT } from '@/lib/i18n';
import { fmtInt, localize } from '@/lib/format/number';

// ThresholdField — the numeric threshold input plus a ✨
// "suggest" button that reads the metric's last 7d
// percentile distribution from the backend, shows it in a
// compact pill row, and lets the operator one-click apply
// either tier into both the threshold AND severity fields.
//
// Pure stats endpoint (no LLM round-trip) so the round trip
// is sub-50ms even on cold cache. Sample count surfaces when
// the data is thin enough to flag the suggestion as low-
// confidence.
// Split out of the Alerts.tsx monolith (v0.8.252 refactor) verbatim.
export function ThresholdField({ value, service, metric, comparator, windowSec, onChange, onApplySeverity }: {
  value: number;
  service: string;
  metric: string;
  comparator: string;
  /** v0.10.1489 — kuralın penceresi: taban önerisinin kaynak kararı (2 dk altı span). */
  windowSec?: number;
  onChange: (v: number) => void;
  onApplySeverity: (s: string) => void;
}) {
  const lang = useLang();
  const [busy, setBusy] = useState(false);
  const [data, setData] = useState<Awaited<ReturnType<typeof api.alertBaseline>> | null>(null);
  const [error, setError] = useState<string | null>(null);

  const suggest = async () => {
    setBusy(true); setError(null);
    try {
      const r = await api.alertBaseline({ service: service || undefined, metric, comparator, windowSec });
      setData(r);
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : uiT('ui.m.suggestionFailed'));
    } finally {
      setBusy(false);
    }
  };

  // Force a re-suggest cycle when service / metric / comparator
  // change — the cached panel becomes stale relative to the
  // new context. Cheap because the data is just dropped, not
  // re-fetched until the operator clicks again.
  useEffect(() => { setData(null); }, [service, metric, comparator, windowSec]);

  const fmt = (v: number) => {
    if (metric.endsWith('_ms')) return fmtMs(v);
    if (metric === 'error_rate') return fmtPct(v);
    if (metric === 'request_rate') return `${localize(String(v), activeLang())}/s`;
    return String(v);
  };

  const apply = (v: number, severity?: string) => {
    onChange(v);
    if (severity) onApplySeverity(severity);
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
        <input type="number" value={value}
          onChange={e => onChange(Number(e.target.value))}
          style={{ flex: 1, minWidth: 80 }} />
        <Button variant="accent" size="sm" onClick={suggest}
          title={uiT('ui.m.suggestThresholdFromTheLast7')}
          style={{ whiteSpace: 'nowrap' }} loading={busy}>
          {uiT('ui.m.suggest')}
        </Button>
      </div>
      {error && (
        <div style={{ fontSize: 11, color: 'var(--err)' }}>{error}</div>
      )}
      {data && (
        <div style={{
          fontSize: 11, padding: '6px 8px', borderRadius: 6,
          background: 'color-mix(in srgb, var(--accent) 8%, transparent)',
          border: '1px solid color-mix(in srgb, var(--accent) 25%, transparent)',
          color: 'var(--text2)',
          display: 'flex', flexDirection: 'column', gap: 4,
        }}>
          <div style={{ color: 'var(--text3)' }}>
            Last 7d{service ? ` · ${service}` : ' ' + uiT('ui.m.allServices2')}
            {data.sampleCount > 0 && ` · n=${fmtInt(data.sampleCount)}`}
            {/* v0.10.877 — p95/p99 5-dk kova ORTALAMALARI üstünde: dakika tepesi daha yüksek olabilir; operatör bunu görerek uygular. */}
            {(data.bucketSec ?? 0) > 0 && tf('ui.g.onMinBucketAverages', lang, { a: (data.bucketSec ?? 0) / 60 })}
            {data.sampleCount < 100 && data.sampleCount > 0 && (
              <span style={{ marginLeft: 6, color: 'var(--warn)' }}>{uiT('ui.m.thinData')}</span>
            )}
          </div>
          {/* v0.10.1489 — dağılımın kaynağı = değerlendiricinin kaynağı. */}
          {data.source && <AlertSourceBadge source={data.source} />}
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
            <Button variant="secondary" size="sm"
              onClick={() => apply(data.p50)} title={uiT('ui.m.applyP50ToThreshold')}>
              p50: {fmt(data.p50)}
            </Button>
            <Button variant="secondary" size="sm"
              onClick={() => apply(data.p95)} title={uiT('ui.m.applyP95')}>
              p95: {fmt(data.p95)}
            </Button>
            <Button variant="secondary" size="sm"
              onClick={() => apply(data.p99)} title={uiT('ui.m.applyP99')}>
              p99: {fmt(data.p99)}
            </Button>
            <Button variant="secondary" size="sm"
              style={{ color: 'var(--warn)' }}
              onClick={() => apply(data.suggestedWarning, 'warning')}
              title={uiT('ui.m.applySuggestedWarningThresholdSeverity')}>
              {uiT('ui.m.warn3')} {fmt(data.suggestedWarning)}
            </Button>
            <Button variant="secondary" size="sm"
              style={{ color: 'var(--err)' }}
              onClick={() => apply(data.suggestedCritical, 'critical')}
              title={uiT('ui.m.applySuggestedCriticalThresholdSeverity')}>
              {uiT('ui.m.crit')} {fmt(data.suggestedCritical)}
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}

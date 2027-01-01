import { useEffect, useMemo, useRef, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { MultiLineChart } from '@/components/MultiLineChart';
import { api, apiErrorText } from '@/lib/api';
import { comparatorSide } from '@/lib/chart/thresholdLines';
import { durationSec } from '@/lib/format/duration';
import { count } from '@/lib/format/number';
import { t, tf, useLang } from '@/lib/i18n';
import type { AlertRule, TraceRulePreview as Preview } from '@/lib/types';
import { tracePreviewSeries, traceRuleIssues, traceRulePreviewBody } from './traceRule';

const CODES = new Set(['no_match', 'too_many', 'timeout', 'sampling']);

// TraceRulePreview — "bu kural son 1 saatte kaç kez açılırdı". İstek YALNIZ
// düğmeyle; kural değişince sonuç kalkar (MetricRulePreview ile aynı davranış).
export function TraceRulePreview({ draft, weightReady }: { draft: Partial<AlertRule>; weightReady: boolean | undefined }) {
  const lang = useLang();
  const body = traceRulePreviewBody(draft);
  const key = JSON.stringify(body);
  const [res, setRes] = useState<{ key: string; data?: Preview; error?: string } | null>(null);
  const flight = useRef<AbortController | null>(null);
  useEffect(() => () => {
    flight.current?.abort();
    setRes(r => (r && !r.data && !r.error ? null : r)); // iptal edilen istek "hesaplanıyor"da kalmasın
  }, [key]);

  const run = async () => {
    flight.current?.abort();
    const ctl = new AbortController();
    flight.current = ctl;
    setRes({ key });
    try {
      const data = await api.alertTracePreview(body, ctl.signal);
      if (!ctl.signal.aborted) setRes({ key, data });
    } catch (e) {
      if (!ctl.signal.aborted) setRes({ key, error: apiErrorText(e, t('alertsP.m.pv.failed', lang)) });
    }
  };

  const cur = res?.key === key ? res : null;
  const loading = !!cur && !cur.data && !cur.error;
  return (
    <div className="flex flex-col gap-2" data-trace-preview>
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" variant="outline" size="sm" disabled={loading || traceRuleIssues(draft, weightReady).length > 0} onClick={() => void run()}>
          {loading && <Loader2 className="animate-spin" aria-hidden="true" />}
          {t('alertsP.t.pv.run', lang)}
        </Button>
        <span role="status" className="text-xs text-(--text2)">
          {loading ? t('alertsP.m.pv.loading', lang) : !cur ? t(res ? 'alertsP.m.pv.stale' : 'alertsP.m.pv.idle', lang) : ''}
        </span>
      </div>
      {cur?.error && <div role="alert" className="field-error">{cur.error}</div>}
      {cur?.data && <Result p={cur.data} draft={draft} />}
    </div>
  );
}

function Result({ p, draft }: { p: Preview; draft: Partial<AlertRule> }) {
  const lang = useLang();
  const chart = useMemo(() => tracePreviewSeries(p, draft.metric ?? ''), [p, draft.metric]);
  const threshold = draft.threshold ?? 0;
  return (
    <div className="flex flex-col gap-2">
      <div className="text-sm">
        {CODES.has(p.code) ? t(`alertsP.t.pv.${p.code}`, lang) : (
          <>
            <b>{p.opened === 0 ? t('alertsP.t.pv.never', lang) : tf('alertsP.t.pv.times', lang, { n: count(p.opened, lang) })}</b>
            <span className="text-(--text2)">
              {p.openSec > 0 && ` · ${tf('alertsP.t.pv.openFor', lang, { d: durationSec(p.openSec, lang) })}`}
              {p.openNow && ` · ${t('alertsP.t.pv.now', lang)}`}
              {` · ${tf('alertsP.t.pv.matched', lang, { n: count(p.matched, lang) })}`}
            </span>
          </>
        )}
      </div>
      {chart.length > 0 && p.code === 'ok' && (
        <MultiLineChart series={chart} height={150}
          thresholds={[{
            value: threshold, label: `${draft.comparator ?? '>'} ${threshold}`,
            severity: draft.severity === 'critical' ? 'err' : 'warn', side: comparatorSide(draft.comparator),
          }]} />
      )}
    </div>
  );
}

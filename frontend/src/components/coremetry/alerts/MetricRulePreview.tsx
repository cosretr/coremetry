import { useEffect, useRef, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { KeyValue } from '@/components/coremetry/KeyValue';
import { MultiLineChart } from '@/components/MultiLineChart';
import { api, apiErrorText } from '@/lib/api';
import { comparatorSide } from '@/lib/chart/thresholdLines';
import { count, decimal } from '@/lib/format/number';
import { t, tf, useLang } from '@/lib/i18n';
import type { AlertRule, MetricRulePreview as Preview } from '@/lib/types';
import { metricRuleIssues, metricRulePreviewBody, previewChartSeries } from './metricRule';

const TOP_GROUPS = 5;
const CODE_KEY: Record<string, string> = {
  no_data: 'alertsP.m.pv.noData',
  too_many_series: 'alertsP.m.pv.tooMany',
  too_many_series_day: 'alertsP.m.pv.tooManyDay',
  vm_not_configured: 'alertsP.m.pv.noVm',
};

// MetricRulePreview — "bu kural son 24 saatte kaç kez açılırdı". İstek YALNIZ
// düğmeyle; kural değişince sonuç kalkar (eski sayı yeni kuralınmış gibi durmasın).
export function MetricRulePreview({ draft, onUseRate }: { draft: Partial<AlertRule>; onUseRate: () => void }) {
  const lang = useLang();
  const body = metricRulePreviewBody(draft);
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
      const data = await api.alertMetricPreview(body, ctl.signal);
      if (!ctl.signal.aborted) setRes({ key, data });
    } catch (e) {
      if (!ctl.signal.aborted) setRes({ key, error: apiErrorText(e, t('alertsP.m.pv.failed', lang)) });
    }
  };

  const cur = res?.key === key ? res : null;
  const loading = !!cur && !cur.data && !cur.error;
  return (
    <div className="flex flex-col gap-2" data-metric-preview>
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" variant="outline" size="sm" disabled={loading || metricRuleIssues(draft).length > 0} onClick={() => void run()}>
          {loading && <Loader2 className="animate-spin" aria-hidden="true" />}
          {t('alertsP.m.pv.run', lang)}
        </Button>
        <span role="status" className="text-xs text-(--text2)">
          {loading ? t('alertsP.m.pv.loading', lang) : !cur ? t(res ? 'alertsP.m.pv.stale' : 'alertsP.m.pv.idle', lang) : ''}
        </span>
      </div>
      {cur?.error && <div role="alert" className="field-error">{cur.error}</div>}
      {cur?.data && <Result p={cur.data} draft={draft} onUseRate={onUseRate} />}
    </div>
  );
}

function Result({ p, draft, onUseRate }: { p: Preview; draft: Partial<AlertRule>; onUseRate: () => void }) {
  const lang = useLang();
  const codeKey = CODE_KEY[p.code];
  const chart = previewChartSeries(p, draft.target?.metricName ?? '');
  const threshold = draft.threshold ?? 0;
  const opened = p.series.filter(s => s.opened > 0);
  return (
    <div className="flex flex-col gap-2">
      <div className="text-sm">
        {codeKey ? tf(codeKey, lang, { n: p.seriesLimit, day: p.dayLimit }) : (
          <>
            <b>{p.opened === 0 ? t('alertsP.m.pv.never', lang) : tf('alertsP.m.pv.times', lang, { n: count(p.opened, lang) })}</b>
            {p.opened > 0 && <span className="text-(--text2)"> · {tf('alertsP.m.pv.now', lang, { n: count(p.openNow, lang), max: count(p.maxOpen, lang) })}</span>}
          </>
        )}
      </div>
      {p.warnings.includes('counter_needs_rate') && (
        <div className="flex flex-wrap items-center gap-2 text-xs text-status-warn">
          {t('alertsP.m.pv.warnCounter', lang)}
          <Button type="button" variant="outline" size="xs" onClick={onUseRate}>{t('alertsP.m.pv.useRate', lang)}</Button>
        </div>
      )}
      {p.warnings.includes('rate_on_gauge') && <div className="text-xs text-status-warn">{t('alertsP.m.pv.warnGauge', lang)}</div>}
      {chart.length > 0 && (
        <MultiLineChart series={chart} height={150}
          thresholds={[{
            value: threshold, label: `${draft.comparator ?? '>'} ${threshold}`,
            severity: draft.severity === 'critical' ? 'err' : 'warn', side: comparatorSide(draft.comparator),
          }]} />
      )}
      {(draft.target?.groupBy?.length ?? 0) > 0 && opened.length > 0 && (
        <>
          <KeyValue labelWidth="wide" items={opened.slice(0, TOP_GROUPS).map(s => ({
            id: JSON.stringify(s.group),
            k: s.group.map(g => g.value || '—').join(' · '),
            v: tf('alertsP.m.pv.groupRow', lang, { n: count(s.opened, lang), min: decimal(s.min, lang), max: decimal(s.max, lang) }),
          }))} />
          {opened.length > TOP_GROUPS && <div className="text-xs text-(--text3)">{tf('alertsP.m.pv.moreGroups', lang, { n: opened.length - TOP_GROUPS })}</div>}
        </>
      )}
    </div>
  );
}

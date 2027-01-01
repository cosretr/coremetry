import { useMemo, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { Link } from 'react-router';
import { MultiLineChart } from '@/components/MultiLineChart';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { Button } from '@/components/shadcn/button';
import { apiErrorText } from '@/lib/api';
import { comparatorSide } from '@/lib/chart/thresholdLines';
import { durationCoarse } from '@/lib/format/duration';
import { decimal } from '@/lib/format/number';
import { tsCompact } from '@/lib/format/time';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { useDebouncedValue } from '@/lib/perf/useDebouncedValue';
import { useRuleWeekPreview } from '@/lib/queries';
import type { RuleWeekEvent, RuleWeekPreview as Week } from '@/lib/types';
import { CMP_KEY } from './metricRule';
import { limitText, ruleIssues, ruleWeekBody, unitOf, whatOf, whenOf, type Draft } from './ruleForm';
import { limitName, measureName } from './ruleText';
import { weekAskable, weekChart, weekEventHref, weekHeadline, weekNeedsClick, weekNotes, weekRegions } from './ruleWeek';

const WAIT_MS = 700;
type Col = ColumnDef<RuleWeekEvent>;

// RuleWeekPreview — "Bu kural son 7 günde kaç kez çalardı". Yazarken istek gitmez:
// taslak 700 ms durunca sorulur, yeni taslak eskisinin isteğini iptal eder. Log
// sorgusu yalnız düğmeyle sorulur.
export function RuleWeekPreview({ draft, setDraft, weightReady, metricUnit }: {
  draft: Draft;
  setDraft: (fn: (d: Draft) => Draft) => void;
  weightReady: boolean | undefined;
  metricUnit: string;
}) {
  const lang = useLang();
  const body = JSON.stringify(ruleWeekBody(draft));
  const settled = useDebouncedValue(body, WAIT_MS);
  const [clicked, setClicked] = useState('');
  const ready = weekAskable(draft) && ruleIssues(draft, weightReady).length === 0;
  const needsClick = weekNeedsClick(draft);
  const ask = ready && (needsClick ? clicked === body : settled === body);
  const q = useRuleWeekPreview(ask ? body : null);
  const waiting = ready && !needsClick && !ask;

  const show = () => {
    if (!ready) return <Head text={t(whatOf(draft) === 'watcher' ? 'alertsP.w.noWatcher' : weekAskable(draft) ? 'alertsP.w.incomplete' : 'alertsP.w.code.needs_service', lang)} muted />;
    if (needsClick && !ask) {
      return (
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="outline" size="sm" onClick={() => setClicked(body)}>{t('alertsP.w.run', lang)}</Button>
          <span className="text-sm text-(--text3)">{t('alertsP.w.logCost', lang)}</span>
        </div>
      );
    }
    if (waiting || q.isPending) {
      return (
        <div role="status" className="flex items-center gap-2 text-sm text-(--text2)">
          <Loader2 className="size-4 animate-spin" aria-hidden="true" />{t('alertsP.w.loading', lang)}
        </div>
      );
    }
    if (q.isError) {
      return (
        <div className="flex flex-wrap items-center gap-2">
          <Head text={t('alertsP.w.code.unread', lang)} />
          <Button type="button" variant="outline" size="sm" onClick={() => void q.refetch()}>{t('alertsP.w.retry', lang)}</Button>
          <div role="alert" className="field-error basis-full">{apiErrorText(q.error, t('alertsP.w.failed', lang))}</div>
        </div>
      );
    }
    return q.data && <Result p={q.data} draft={draft} setDraft={setDraft} metricUnit={metricUnit} />;
  };
  return (
    <section aria-label={t('alertsP.w.title', lang)} data-rule-week className="flex flex-col gap-2 rounded-lg border bg-card p-4">
      {show()}
    </section>
  );
}

const Head = ({ text, muted }: { text: string; muted?: boolean }) => (
  <div className={muted ? 'text-sm text-(--text3)' : 'text-base font-semibold'}>{text}</div>
);

/** Ölçü değeri birimiyle; VictoriaMetrics metriğinde metriğin kendi birimi. */
function valueText(v: number, d: Draft, metricUnit: string, lang: Lang): string {
  const n = decimal(v, lang);
  return whatOf(d) === 'metric' ? `${n}${metricUnit ? ` ${metricUnit}` : ''}` : limitText(Number(v.toPrecision(3)), unitOf(d.metric), lang);
}

function Result({ p, draft, setDraft, metricUnit }: {
  p: Week; draft: Draft; setDraft: (fn: (d: Draft) => Draft) => void; metricUnit: string;
}) {
  const lang = useLang();
  const when = whenOf(draft);
  const chart = useMemo(() => weekChart(p, measureName(draft, lang), t('alertsP.w.limit', lang)), [p, draft, lang]);
  const notes = weekNotes(p, when, lang);
  const legend = when === 'no_data' ? t('alertsP.w.unreadRule', lang) : tf('alertsP.w.line', lang, { v: limitName(draft, lang) });
  const warn = p.warnings ?? [];
  return (
    <>
      <div role="status"><Head text={weekHeadline(p, when, lang)} /></div>
      {p.code !== 'ok' && p.message && <div className="text-xs text-(--text3)">{p.message}</div>}
      {notes.length > 0 && <div className="text-sm text-(--text2)" data-week-notes>{notes.join(' ')}</div>}
      {chart.series.length > 0 && <div className="text-sm text-(--text2)">{legend}</div>}
      {warn.includes('counter_needs_rate') && (
        <div className="flex flex-wrap items-center gap-2 text-xs text-status-warn">
          {t('alertsP.m.pv.warnCounter', lang)}
          <Button type="button" variant="outline" size="xs" onClick={() => setDraft(d => ({ ...d, target: { ...d.target!, aggregation: 'rate' } }))}>
            {t('alertsP.m.pv.useRate', lang)}
          </Button>
        </div>
      )}
      {warn.includes('rate_on_gauge') && <div className="text-xs text-status-warn">{t('alertsP.m.pv.warnGauge', lang)}</div>}
      {chart.series.length > 0 && (
        <MultiLineChart series={chart.series} unit={whatOf(draft) === 'metric' ? metricUnit : unitOf(draft.metric)} height={190} regions={weekRegions(p)}
          compareSeries={when === 'normal' ? chart.limit : undefined} compareOffsetNs={when === 'normal' ? 1 : undefined}
          thresholds={when === 'fixed' ? [{
            value: draft.threshold ?? 0, label: limitText(draft.threshold, whatOf(draft) === 'metric' ? '' : unitOf(draft.metric), lang),
            severity: draft.severity === 'critical' ? 'err' : 'warn', side: comparatorSide(draft.comparator),
          }] : undefined} />
      )}
      {p.events.length > 0 && <Events p={p} draft={draft} metricUnit={metricUnit} />}
    </>
  );
}

function Events({ p, draft, metricUnit }: { p: Week; draft: Draft; metricUnit: string }) {
  const lang = useLang();
  const when = whenOf(draft);
  const below = (CMP_KEY[draft.comparator ?? '>'] ?? 'gt').startsWith('l');
  const log = whatOf(draft) === 'log';
  const named = p.events.some(e => e.name);
  const cols: Col[] = [
    { id: 'when', label: t('alertsP.w.col.when', lang), sortValue: e => e.from, width: 150, minWidth: 100, priority: 1 },
    { id: 'name', label: t('alertsP.w.col.group', lang), sortValue: e => e.name ?? '', flex: true, width: 220, minWidth: 120, priority: 1 },
    { id: 'for', label: t('alertsP.w.col.for', lang), sortValue: e => e.to - e.from, width: 170, minWidth: 75, priority: 1 },
    { id: 'peak', label: t(below ? 'alertsP.w.col.low' : 'alertsP.w.col.peak', lang), sortValue: e => e.peak, numeric: true, width: 130, minWidth: 90, priority: 2 },
    { id: 'go', label: '', width: 150, minWidth: 112, priority: 1 },
  ];
  return (
    <DataTable storageKey="alert-week-events" columns={cols.filter(c => (c.id !== 'name' || named) && (c.id !== 'peak' || when !== 'no_data'))} rows={p.events} sort={{ initial: { id: 'when', dir: 'desc' } }}
      state={{ kind: 'empty', message: '' }} ariaLabel={t('alertsP.w.events', lang)} contentVisibility={p.events.length > 100}
      getRowKey={e => `${e.from}:${e.name ?? ''}`}
      renderCell={(e, { id }) => {
        const href = id === 'go' ? weekEventHref(draft, e) : '';
        switch (id) {
          case 'when': return tsCompact(e.from);
          case 'name': return e.name || '—';
          case 'for': return e.open ? tf('alertsP.w.still', lang, { d: durationCoarse((e.to - e.from) / 1e9, lang) }) : durationCoarse((e.to - e.from) / 1e9, lang);
          case 'peak': return valueText(e.peak, draft, metricUnit, lang);
          default: return href ? <Link to={href} target="_blank" rel="noreferrer">{t(log ? 'alertsP.w.logs' : 'alertsP.w.traces', lang)}</Link> : null;
        }
      }} />
  );
}

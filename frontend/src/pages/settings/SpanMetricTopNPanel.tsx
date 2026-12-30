// SpanMetricTopNPanel — query reliability phase 1. Admin switch for the
// two-stage span-metric top-N (Explore, dashboard span panels, metric-batch):
// on = top groups picked by the selected metric over the whole window, then
// only their series plus an exact "Other"; off = the old alphabetical row cap.
// The minimum-calls floor keeps one-call groups out of error-rate, average,
// percentile, min and max rankings (chstore rankMinCalls), however many
// groups. Saved to system_settings 'span_metric_topn' (audited PUT). English
// on purpose: admin screens are not translated (DECISIONS 2026-11-17).
import { useEffect, useState } from 'react';
import { uiT } from '@/lib/i18n';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { CheckboxField } from '@/components/coremetry/Field';
import { api } from '@/lib/api';

const KEY = ['span-metric-topn'] as const;

/** Pure: parse + range-check the min-calls input; null = invalid. */
export function parseMinCalls(raw: string, max: number): number | null {
  const n = Number(raw.trim());
  if (raw.trim() === '' || !Number.isInteger(n) || n < 0 || n > max) return null;
  return n;
}

export function SpanMetricTopNPanel() {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: KEY, queryFn: ({ signal }) => api.getSpanMetricTopN(signal), staleTime: 30_000 });
  const save = useMutation({
    mutationFn: (v: { exact: boolean; minCalls: number }) => api.putSpanMetricTopN(v.exact, v.minCalls),
    onSuccess: () => { void qc.invalidateQueries({ queryKey: KEY }); },
  });
  const [exact, setExact] = useState(true);
  const [draft, setDraft] = useState('');
  useEffect(() => {
    if (q.data) { setExact(q.data.exact); setDraft(String(q.data.minCalls)); }
  }, [q.data]);
  const max = q.data?.maxMinCalls ?? 100000;
  const parsed = parseMinCalls(draft, max);
  const dirty = !!q.data && (exact !== q.data.exact || parsed !== q.data.minCalls);
  return (
    <div className="mb-6" data-panel="span-metric-topn">
      <h3 className="mb-2 text-[13px] font-bold">Query limits · Span metric top-N</h3>
      <p className="cell-hint">
        On: grouped span charts pick their top groups by the selected metric over the whole window, then read only
        those series plus an exact &quot;Other&quot;. Off: the old 50,000-row cap, which cuts groups alphabetically.
        Error-rate, average, percentile, min and max rankings skip groups with fewer calls than the minimum, however
        many groups there are; those go to &quot;Other&quot;. Count rankings have no minimum. 0 turns the minimum off.
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <CheckboxField label="Two-stage top-N" checked={exact} onCheckedChange={v => setExact(v === true)} />
        <label className="cell-hint" htmlFor="span-metric-topn-min">Minimum calls</label>
        <Input id="span-metric-topn-min" type="number" min={0} max={max} value={draft}
          onChange={e => setDraft(e.target.value)} className="h-8 w-24 bg-field dark:bg-field" />
        <Button variant="accent" size="sm" disabled={parsed === null || !dirty}
          loading={save.isPending} onClick={() => { if (parsed !== null) save.mutate({ exact, minCalls: parsed }); }}>{uiT('ui.m.save')}</Button>
        {q.data && <span className="badge b-gray">default {q.data.defaultMinCalls}</span>}
        {parsed === null && draft !== '' && <span className="badge b-err">must be 0–{max}</span>}
        {q.isError && <span className="badge b-err" title={String(q.error)}>could not load</span>}
        {save.isError && <span className="badge b-err" title={String(save.error)}>save failed</span>}
      </div>
    </div>
  );
}

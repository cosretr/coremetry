// TraceStepsPanel.tsx — v0.10.2548 (operatör onayı 2026-12-04): kısmi açılan
// dev trace'in BÜTÜNÜ için adım özeti (GET /api/traces/{id}/steps): servis +
// span adına göre çağrı / toplam / ortalama / p95 / en uzun / hata; toplam
// süreye göre ilk 100 grup + "+N grup daha". Satır grubun en yavaş ve hatalı
// örneklerini açar (≤50 + ≤50); örneğe tıklamak o span'in dilimine atlar.
// Tablo standardı: DataTable + useDataTable, sayısal kolonlar `numeric`,
// renk yalnız sapan değerde (hata > 0). Trace.tsx tembel yükler.
import { Fragment, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { Button } from '@/components/ui/Button';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState,
  type ColumnDef, type DataTableStateProps,
} from '@/components/ui/DataTable';
import { rowActivation } from '@/lib/a11y';
import { useT, useLang, t, type Lang } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { durationNs } from '@/lib/format/duration';
import { tsShort } from '@/lib/format/time';
import type { TraceGroupKey, TraceStep, TraceStepSample } from '@/lib/types';
import { sampleCursor } from './tracePartial';

const stepKey = (r: TraceStep) => `${r.service}\u0000${r.name}`;

const COLS = (lang: Lang): ColumnDef<TraceStep>[] => [
  { id: 'service', label: t('traceD.steps.col.service', lang), width: 180, sortValue: r => r.service, naturalDir: 'asc' },
  { id: 'name', label: t('traceD.steps.col.name', lang), width: 320, sortValue: r => r.name, naturalDir: 'asc', mono: true },
  { id: 'calls', label: t('traceD.steps.col.calls', lang), width: 100, sortValue: r => r.calls, numeric: true },
  { id: 'total', label: t('traceD.steps.col.total', lang), width: 120, sortValue: r => r.totalNs, numeric: true },
  { id: 'avg', label: t('traceD.steps.col.avg', lang), width: 110, sortValue: r => r.avgNs, numeric: true },
  { id: 'p95', label: 'p95', width: 110, sortValue: r => r.p95Ns, numeric: true },
  { id: 'max', label: t('traceD.steps.col.max', lang), width: 110, sortValue: r => r.maxNs, numeric: true },
  { id: 'errors', label: t('traceD.steps.col.errors', lang), width: 90, sortValue: r => r.errors, numeric: true,
    tone: r => (r.errors > 0 ? 'err' : undefined) },
];

export default function TraceStepsPanel({ traceId, onJump }: {
  traceId: string;
  onJump: (cursor: string, spanId: string) => void;
}) {
  const tr = useT();
  const lang = useLang();
  const cols = useMemo(() => COLS(lang), [lang]);
  const q = useQuery({
    queryKey: ['trace-steps', traceId],
    queryFn: ({ signal }) => api.traceSteps(traceId, signal),
    staleTime: 60_000,
  });
  const rows = q.data?.steps ?? [];
  const [open, setOpen] = useState<string | null>(null);
  const dt = useDataTable<TraceStep>({ storageKey: 'trace-steps', columns: cols, rows, initialSort: { id: 'total', dir: 'desc' } });
  const state: Omit<DataTableStateProps<TraceStep>, 'dt'> =
    q.isPending ? { kind: 'loading' } : q.isError ? { kind: 'error' } : { kind: 'empty', message: tr('traceD.steps.empty') };
  const groups = q.data?.groups ?? 0;
  const hidden = groups - rows.length;
  return (
    <div className="sec" data-testid="trace-steps">
      {rows.length > 0 && (hidden > 0 || q.data?.groupsCapped) && (
        <div className="trace-steps__more">
          {hidden > 0 && <span>{tr('traceD.steps.more').replace('{n}', count(hidden, lang))}</span>}
          {q.data?.groupsCapped && <span>{tr('traceD.steps.capped').replace('{n}', count(groups, lang))}</span>}
        </div>
      )}
      <div className="table-wrap">
        <table>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {rows.length === 0 ? <DataTableState dt={dt} {...state} /> : dt.sortedRows.map(r => {
              const k = stepKey(r);
              return (
                <Fragment key={k}>
                  <tr className="cv-row" aria-expanded={open === k} {...rowActivation(() => setOpen(cur => (cur === k ? null : k)))}>
                    <DataTableCell dt={dt} col="service" row={r} value={r.service} />
                    <DataTableCell dt={dt} col="name" row={r} value={r.name} />
                    <DataTableCell dt={dt} col="calls" row={r} value={count(r.calls, lang)} />
                    <DataTableCell dt={dt} col="total" row={r} value={durationNs(r.totalNs, lang)} />
                    <DataTableCell dt={dt} col="avg" row={r} value={durationNs(r.avgNs, lang)} />
                    <DataTableCell dt={dt} col="p95" row={r} value={durationNs(r.p95Ns, lang)} />
                    <DataTableCell dt={dt} col="max" row={r} value={durationNs(r.maxNs, lang)} />
                    <DataTableCell dt={dt} col="errors" row={r} value={count(r.errors, lang)} />
                  </tr>
                  {open === k && (
                    <tr>
                      <td colSpan={cols.length}>
                        <StepSamples traceId={traceId} step={r} onJump={onJump} />
                      </td>
                    </tr>
                  )}
                </Fragment>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}

export function StepSamples({ traceId, step, path, onJump }: {
  traceId: string; step: TraceStep;
  /** v0.10.2553 — gruplu şelaleden: grubun YOLU (dala özel örnekler,
   *  /groups/samples). Yoksa adım özetinin yolsuz örnekleri (/steps/samples). */
  path?: TraceGroupKey[];
  onJump: (cursor: string, spanId: string) => void;
}) {
  const tr = useT();
  const lang = useLang();
  const q = useQuery({
    queryKey: path ? ['trace-group-samples', traceId, path] : ['trace-step-samples', traceId, step.service, step.name],
    queryFn: ({ signal }) => (path
      ? api.traceGroupSamples(traceId, path, signal)
      : api.traceStepSamples(traceId, step.service, step.name, signal)),
    staleTime: 60_000,
  });
  if (q.isPending) return <span className="trace-nav__note">…</span>;
  if (q.isError) return <span className="trace-nav__note">{tr('traceD.steps.samplesError')}</span>;
  const list = (title: string, items: TraceStepSample[], testId: string) => (
    <div className="trace-steps__samples" data-testid={testId}>
      <span className="trace-steps__samples-title">{title}</span>
      {items.length === 0
        ? <span className="trace-nav__note">{tr('traceD.steps.noSamples')}</span>
        // Anahtar sıra ile: aynı span iki kez yazılmışsa (yinelenen satır) kimlik tekil değildir.
        : items.map((sm, i) => (
          <Button key={`${sm.spanId}:${i}`} variant="ghost" size="xs" className={sm.error ? 'trace-steps__sample is-err' : 'trace-steps__sample'}
            title={tr('traceD.steps.jump')} onClick={() => onJump(sampleCursor(sm.timeNs), sm.spanId)}>
            {tsShort(sm.timeNs)} · {durationNs(sm.durationNs, lang)}
          </Button>
        ))}
    </div>
  );
  return (
    <div className="trace-steps__drill">
      {list(tr('traceD.steps.slowest'), q.data.slowest, 'trace-step-slowest')}
      {list(tr('traceD.steps.errorsTitle'), q.data.errors, 'trace-step-errors')}
    </div>
  );
}

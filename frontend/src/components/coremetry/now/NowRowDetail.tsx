// NowRowDetail — açılan satır: ne zamandır, öncesinde ne yayınlandı, kimi etkiliyor,
// üç küçük grafik ve gidilecek yerler. Grafikler listenin cevabından çizilir; tek ek
// okuma çağıran servislerdir ve satır açılınca yapılır.
import { Link } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { t, tf, useLang } from '@/lib/i18n';
import { absTime } from '@/lib/format/time';
import { count, decimal } from '@/lib/format/number';
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import { fmtBucketWindow } from '@/lib/sparkline';
import { tracesPivotHref } from '@/lib/pivotHref';
import { logsHref } from '@/lib/logsUrl';
import { Sparkline } from '@/components/Sparkline';
import { Button, buttonVariants } from '@/components/shadcn/button';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { KeyValue, KeyValueRow } from '@/components/coremetry/KeyValue';
import { emitAiPrefill } from '@/components/ai/aiEvents';
import { useCopilotEnabled } from '@/components/ai/useCopilotEnabled';
import type { NowPage, NowPoint, NowRow } from '@/lib/types';
import { nowChangeText, nowRowWindow, nowSince } from './nowModel';

const CALLERS_SHOWN = 5;

export function NowRowDetail({ row, page }: { row: NowRow; page: NowPage }) {
  const lang = useLang();
  const aiOn = useCopilotEnabled() === true;
  const isService = !row.subjectKind;
  const since = nowSince(row, page.toNs, lang);
  const change = nowChangeText(row, page, lang);
  const window = nowRowWindow(row, page);
  const problem = row.problems?.[0];
  const callersQ = useQuery({
    queryKey: ['service-blast-radius', row.service],
    queryFn: ({ signal }) => api.serviceBlastRadius(row.service, signal),
    staleTime: 60_000,
    enabled: isService,
  });
  const callers = callersQ.data?.callers ?? [];
  const more = (callersQ.data?.totalCallers ?? callers.length) - Math.min(callers.length, CALLERS_SHOWN);

  return (
    <div className="flex flex-col gap-3">
      <KeyValue>
        <KeyValueRow k={t('now.d.since', lang)} v={since.title ? `${since.text} · ${since.title}` : null} />
        {change && <KeyValueRow k={t('now.d.change', lang)} v={change} />}
        {isService && (
          <KeyValueRow k={t('now.d.callers', lang)} v={
            callersQ.isPending ? '…'
              : callersQ.isError ? t('now.d.callersFailed', lang)
              : callers.length === 0 ? t('now.d.noCallers', lang)
              : <>
                  {callers.slice(0, CALLERS_SHOWN).map((c, i) => (
                    <span key={c.service}>{i > 0 && ', '}<EntityLink to={{ kind: 'service', name: c.service, opts: { range: window } }}>{c.service}</EntityLink></span>
                  ))}
                  {more > 0 && ` ${tf('now.d.callersMore', lang, { n: count(more, lang) })}`}
                </>
          } />
        )}
        {(row.problems?.length ?? 0) > 0 && (
          <KeyValueRow k={t('now.d.problems', lang)} v={row.problems!.map((p, i) => (
            <span key={p.id}>{i > 0 && ', '}<Link to={`/problems?problem=${encodeURIComponent(p.id)}`}>{p.title}</Link>{` (${absTime(p.startedAt).slice(11, 16)})`}</span>
          ))} />
        )}
      </KeyValue>

      {(row.points?.length ?? 0) > 1 && (
        <div className="flex flex-wrap gap-x-8 gap-y-3">
          <Chart label={t('err.name.span', lang)} page={page} points={row.points!} color="var(--err)"
            value={p => p.err} text={v => percent(v, lang, { from: 'ratio' })} />
          <Chart label={t('now.col.p99', lang)} page={page} points={row.points!} color="var(--accent2)"
            value={p => p.p99} text={v => duration(v, lang)} />
          <Chart label={t('now.col.rate', lang)} page={page} points={row.points!} color="var(--accent2)"
            value={p => p.rate} text={v => decimal(v, lang)} />
        </div>
      )}

      <div className="flex flex-wrap gap-2">
        {isService && (
          <EntityLink to={{ kind: 'service', name: row.service, opts: { range: window } }} card={false}
            className={buttonVariants({ size: 'sm' })}>{t('now.go.service', lang)}</EntityLink>
        )}
        {problem && (
          <Link to={`/problems?problem=${encodeURIComponent(problem.id)}`} className={buttonVariants({ variant: isService ? 'outline' : 'default', size: 'sm' })}>
            {t('now.go.problem', lang)}
          </Link>
        )}
        {isService && (
          <>
            <Link className={buttonVariants({ variant: 'outline', size: 'sm' })}
              to={tracesPivotHref({ service: row.service, window, hasError: row.signal === 'err', sort: row.signal === 'p99' ? 'duration' : undefined })}>
              {t('nav.traces', lang)}
            </Link>
            <Link className={buttonVariants({ variant: 'outline', size: 'sm' })} to={logsHref({ service: row.service, window })}>
              {t('nav.logs', lang)}
            </Link>
          </>
        )}
        {aiOn && (
          <Button variant="outline" size="sm" onClick={() => emitAiPrefill({ question: tf('now.ask', lang, { s: row.service }) })}>
            {t('ai.askCosre', lang)}
          </Button>
        )}
      </div>
    </div>
  );
}

function Chart({ label, page, points, color, value, text }: {
  label: string; page: NowPage; points: NowPoint[]; color: string;
  value: (p: NowPoint) => number | null; text: (v: number | null) => string;
}) {
  const values = points.map(value);
  const stepMs = page.slotSec * 1000;
  return (
    <figure className="m-0">
      <figcaption className="mb-1 text-xs text-(--text2)">{label}</figcaption>
      <Sparkline values={values} width={260} height={48} color={color} title={label}
        readout={i => {
          const start = points[i].t / 1e6;
          return {
            title: fmtBucketWindow(start, Math.min(start + stepMs, page.toNs / 1e6), page.slotSec),
            rows: [{ label, color, value: text(values[i]) }],
          };
        }} />
    </figure>
  );
}

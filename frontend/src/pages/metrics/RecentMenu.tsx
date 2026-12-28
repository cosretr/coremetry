// pages/metrics/RecentMenu — Sorgu › Son sorgular (iki kipte de). Yıldızlılar
// üstte ve silinmez. Liste menü açılınca okunur.
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ChevronDown, Star } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/coremetry/overlay';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { Empty, Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { tsMinute } from '@/lib/format/time';
import { t, tf, useLang } from '@/lib/i18n';
import { toast } from '@/lib/toast';
import type { MetricsHistoryEntry } from '@/lib/types';
import { parseRunError } from '@/lib/metricsExplorer/run';
import { METRICS_HISTORY_KEY } from './useMetricsRun';

export function RecentMenu({ onOpen }: { onOpen(q: string): void }) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button type="button" variant="outline" size="sm">{t('mxRecent.title', lang)}<ChevronDown aria-hidden="true" /></Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="flex w-[34rem] max-w-[calc(100vw-2rem)] flex-col gap-1 p-2" aria-label={t('mxRecent.title', lang)}>
        <RecentList onOpen={q => { setOpen(false); onOpen(q); }} />
      </PopoverContent>
    </Popover>
  );
}

function RecentList({ onOpen }: { onOpen(q: string): void }) {
  const lang = useLang();
  const qc = useQueryClient();
  const list = useQuery({ queryKey: METRICS_HISTORY_KEY, queryFn: ({ signal }) => api.metricsHistory(signal), staleTime: 30_000 });
  const star = useMutation({
    mutationFn: (e: MetricsHistoryEntry) => api.metricsHistoryStar({ q: e.q, cluster: e.cluster, star: !e.star }),
    onSuccess: () => qc.invalidateQueries({ queryKey: METRICS_HISTORY_KEY }),
    onError: err => toast.error(parseRunError(err).message),
  });
  if (list.isLoading) return <Spinner label={t('mxTile.loading', lang)} />;
  if (list.isError) return <Empty compact icon={null} title={t('mxRecent.error', lang)}>{parseRunError(list.error).message}</Empty>;
  if (!list.data?.enabled) return <Empty compact icon={null} title={t('mxRecent.off', lang)} />;
  const rows = list.data.entries.filter(e => e.status === 'ok');
  if (rows.length === 0) return <Empty compact icon={null} title={t('mxRecent.none', lang)}>{t('mxRecent.noneHint', lang)}</Empty>;
  const sorted = [...rows.filter(e => e.star), ...rows.filter(e => !e.star)];
  return (
    <>
      <div className="flex items-center gap-1 px-1 text-sm font-semibold">{t('mxRecent.title', lang)}<HelpTip text={tf('mxRecent.keep', lang, { n: list.data.maxEntries })} /></div>
      <ul className="m-0 flex max-h-80 list-none flex-col overflow-y-auto p-0">
        {sorted.map(e => (
          <li key={`${e.cluster ?? ''}|${e.q}`} className="flex items-center gap-1">
            <Button type="button" variant="ghost" size="icon-xs" aria-pressed={!!e.star} disabled={star.isPending}
              aria-label={tf(e.star ? 'mxRecent.unstar' : 'mxRecent.star', lang, { q: e.q })} onClick={() => star.mutate(e)}>
              <Star aria-hidden="true" className={e.star ? 'fill-current' : 'text-muted-foreground'} />
            </Button>
            <Button type="button" variant="ghost" size="xs" className="min-w-0 flex-1 justify-start font-mono" title={e.q} onClick={() => onOpen(e.q)}>
              <span className="truncate">{e.q}</span>
            </Button>
            <span className="flex-none text-xs text-muted-foreground tabular-nums">{tsMinute(e.at * 1e6)}</span>
          </li>
        ))}
      </ul>
    </>
  );
}

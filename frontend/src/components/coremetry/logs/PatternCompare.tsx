// PatternCompare — v0.10.1897 (Log Search Faz 4 dilim 4.4; audit §6
// "Desenler + karşılaştırma"). İki aralığın desenleri: Yeni / Artan /
// Kaybolan, her biri kendi tablosunda (≤20 satır). "Yeni" ve "kaybolan"
// örneklem adayıdır; sunucu ilk 10'unu öbür aralıkta gerçek sayımla doğrular
// ve satır bunu düz cümleyle söyler. İstek YALNIZ kullanıcı bir karşılaştırma
// aralığı seçince gider (Desenler sekmesinin açılışında değil).
import { useMemo } from 'react';
import { Button } from '@/components/shadcn/button';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { useLogsPatternsCompare } from '@/lib/queries';
import type { LogsParams } from '@/lib/api';
import type { LogPatternsCompareResult, LogPatternsCompareRow } from '@/lib/types';
import { PATTERN_COMPARE_LABEL, compareVerifiedText, patternCompareWindow, type PatternCompareMode } from '@/lib/logsPatternCompare';
import { ratioPhrase } from '@/lib/ratioPhrase';
import { tsDateTime } from '@/lib/utils';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { count } from '@/lib/format/number';

export interface PatternCompareProps {
  params: LogsParams;
  mode: PatternCompareMode;
  onSearch: (query: string, mode?: 'replace' | 'and' | 'not') => void;
}

type Kind = 'new' | 'rising' | 'gone';

const cols = (kind: Kind, lang: Lang): ColumnDef<LogPatternsCompareRow>[] => [
  { id: 'template', label: t('logs.x.colPattern', lang), flex: true, mono: true, sortValue: r => r.template, naturalDir: 'asc' },
  { id: 'a', label: t('logs.x.thisRangeRows', lang), numeric: true, width: 130, sortValue: r => r.countA, priority: 2 },
  { id: 'b', label: t('logs.x.otherRangeRows', lang), numeric: true, width: 150, sortValue: r => r.countB, priority: 2 },
  kind === 'rising'
    ? { id: 'state', label: t('logs.x.change', lang), width: 170, sortValue: r => r.ratio ?? 0, numeric: true }
    : { id: 'state', label: t('logs.x.verification', lang), width: 260, minWidth: 160, sortValue: r => r.verified ?? '' },
  { id: 'act', label: t('logs.x.colActions', lang), kind: 'actions', width: 64, minWidth: 64 },
];

const TONE: Record<'ok' | 'warn' | 'muted', string> = {
  ok: 'text-status-ok',
  warn: 'text-status-warn',
  muted: 'text-muted-foreground',
};

const fmtWin = (fromNs: number, toNs: number) => `${tsDateTime(fromNs).slice(0, 16)} – ${tsDateTime(toNs).slice(0, 16)}`;

// summary — SAF: tek düz cümle. Örneklem boyu ve doğrulama durumu açık.
export function compareSummary(d: LogPatternsCompareResult, lang: Lang = 'tr'): string {
  const base = tf('logs.x.cmpSummary', lang, {
    new: d.new.length, rising: d.rising.length, gone: d.gone.length,
    a: count(d.a.sampled, lang), b: count(d.b.sampled, lang),
  });
  switch (d.verify) {
    case 'unsupported': return `${base} ${t('logs.x.cmpUnsupported', lang)}`;
    case 'error': return `${base} ${t('logs.x.cmpError', lang)}`;
    case 'partial': return `${base} ${t('logs.x.cmpPartial', lang)}`;
    default: return base;
  }
}

function Section({ kind, title, rows, state, onSearch }: {
  kind: Kind; title: string; rows: LogPatternsCompareRow[];
  state: { kind: 'loading' } | { kind: 'error'; message: string; error: unknown; onRetry: () => void } | { kind: 'empty'; message: string };
  onSearch: PatternCompareProps['onSearch'];
}) {
  const lang = useLang();
  return (
    <section className="grid gap-1" aria-label={title} data-testid={`compare-${kind}`}>
      <h4 className="m-0 text-sm font-semibold">{title} <span className="font-normal text-muted-foreground">({rows.length})</span></h4>
      <DataTable<LogPatternsCompareRow> storageKey={`logs-patterns-compare-${kind}`} columns={cols(kind, lang)} rows={rows}
        ariaLabel={title} getRowKey={r => r.hash}
        sort={{ initial: kind === 'rising' ? { id: 'state', dir: 'desc' } : { id: kind === 'gone' ? 'b' : 'a', dir: 'desc' } }}
        state={state}
        renderCell={(r, c) => {
          switch (c.id) {
            case 'template': return <span title={r.sample}>{r.template}</span>;
            case 'a': return r.countA ? count(r.countA, lang) : '—';
            case 'b': return r.countB ? count(r.countB, lang) : '—';
            case 'state': {
              if (kind === 'rising') return <span className="text-status-critical">{ratioPhrase(r.shareA, r.shareB, lang)}</span>;
              const v = compareVerifiedText(kind === 'new' ? 'new' : 'gone', r.verified, lang);
              return <span className={TONE[v.tone]}>{v.text}</span>;
            }
            case 'act': return r.query
              ? <Button variant="outline" size="xs" title={tf('logs.x.searchQ', lang, { q: r.query })} onClick={e => { e.stopPropagation(); onSearch(r.query); }}>{t('logs.x.search', lang)}</Button>
              : null;
          }
          return null;
        }} />
    </section>
  );
}

export function PatternCompare({ params, mode, onSearch }: PatternCompareProps) {
  const lang = useLang();
  const win = useMemo(() => patternCompareWindow(mode, params.from, params.to), [mode, params.from, params.to]);
  const q = useLogsPatternsCompare({ ...params, bfrom: win?.bfrom ?? 0, bto: win?.bto ?? 0 }, !!win);
  if (!win) {
    return <p className="m-0 text-sm text-muted-foreground" data-testid="compare-unavailable">
      {t('logs.x.compareWindow', lang)}
    </p>;
  }
  const d = q.data;
  const state = (empty: string) => q.isPending ? { kind: 'loading' as const }
    : q.isError ? { kind: 'error' as const, message: t('logs.x.compareFailed', lang), error: q.error, onRetry: () => { void q.refetch(); } }
      : { kind: 'empty' as const, message: empty };
  return (
    <div className="grid gap-3" data-testid="pattern-compare">
      <p className="m-0 text-sm">
        {tf('logs.x.comparing', lang, { a: fmtWin(params.from!, params.to!), label: PATTERN_COMPARE_LABEL[mode].toLocaleLowerCase(lang === 'tr' ? 'tr-TR' : 'en-US'), b: fmtWin(win.bfrom, win.bto) })}
        {d && !q.isError && <> {d.degraded ? <span className="text-status-warn">{t('logs.x.cmpNoBackend', lang)}</span> : compareSummary(d, lang)}</>}
      </p>
      <Section kind="new" title={t('logs.x.new', lang)} rows={d?.new ?? []} onSearch={onSearch} state={state(t('logs.x.noNew', lang))} />
      <Section kind="rising" title={t('logs.x.rising', lang)} rows={d?.rising ?? []} onSearch={onSearch} state={state(t('logs.x.noRising', lang))} />
      <Section kind="gone" title={t('logs.x.gone', lang)} rows={d?.gone ?? []} onSearch={onSearch} state={state(t('logs.x.noGone', lang))} />
    </div>
  );
}

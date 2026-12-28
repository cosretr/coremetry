// pages/explore/DimsView.tsx — boyut sütunlu tablo (explore-ab S5). Tembel
// yüklenir. Okuma: /api/spans/compare; satır = boyut birleşimi, "Diğer" toplamdan
// listedekiler çıkarılarak sunucuda bulunur. Kurallar SAF: ./dims.ts.
import './GroupTable.css';
import { lazy, Suspense, useMemo, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button } from '@/components/shadcn/button';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { api } from '@/lib/api';
import { keys } from '@/lib/queries/keys';
import { fmtSmart } from '@/lib/chartFmt';
import { errorTone } from '@/lib/format/tone';
import { percent } from '@/lib/format/percent';
import { fmtNum } from '@/lib/utils';
import { t, tf, useLang } from '@/lib/i18n';
import type { FilterExpr } from '@/lib/types';
import { effectiveFilters, hasGroupedFilter, pinnedService, spanNeedsField, type BuilderQuery } from './model';
import type { SourceTarget } from './sourceHref';
import {
  compareErrorText, compareParams, dimLabels, dimRows, dimValue, dimsCSV, entryOnly, errorRate, headParams,
  isLow, latencyAgg, rowShare, shareOf, sideLatency, valueFilter, type DimRow,
} from './dims';
import { EMPTY_AB, abReady, abRows, abSentence, sideName, trustNote, usesCluster, type Ab } from './ab';
import { AbBar } from './AbBar';
import { AbTable } from './AbTable';
import { DimCell } from './DimCell';
import { saveCSV } from './exploreCsv';

const ContributionPanel = lazy(() => import('./ContributionPanel'));

export interface DimsViewProps {
  /** Sayfa kapsamı (ortam, cluster) eklenmiş sorgu: okuma bununla yapılır. */
  q: BuilderQuery;
  from: number;
  to: number;
  /** Başka üreten sorgu da var: yalnız bu harfin gösterildiği yazılır. */
  onlyLetter: boolean;
  chart: ReactNode;
  onBack?: () => void;
  onDrill: (k: string, v: string) => void;
  onExclude: (k: string, v: string) => void;
  sourceFor: (rowFilters: FilterExpr[]) => SourceTarget;
  /** A / B karşılaştırması; null = tek nüfus, boş taraf = elle seçiliyor. */
  ab: Ab | null;
  onAb: (ab: Ab) => void;
  /** İki satırın değerleri (splitBy sırasıyla): A ve B. */
  onPick: (a: (string | undefined)[], b: (string | undefined)[]) => void;
  onAbClose: () => void;
  onUnknownCluster: () => void;
  /** Tablo yalnız bu boyuta bölünür. */
  onSplit: (k: string) => void;
}

const OTHERS = 'others';

type Pick = { side: 'a' | 'b'; id: string; values: (string | undefined)[]; by: string[] };

export default function DimsView({
  q, from, to, onlyLetter, chart, onBack, onDrill, onExclude, sourceFor, ab, onAb, onPick, onAbClose, onUnknownCluster, onSplit,
}: DimsViewProps) {
  const lang = useLang();
  const sides = abReady(ab) ? ab : null;
  const params = useMemo(() => compareParams(q, from, to, sides), [q, from, to, sides]);
  const first = useMemo(() => headParams(params), [params]);
  const cached = useQueryClient().getQueryData(keys.explore.compare(params)) !== undefined;
  // Sunucu önbelleği 30 sn; eşik ondan büyük (useExploreQueries ile aynı).
  // Bellek / süre sınırı yeniden denemeyle geçmez, yalnız yükü ikiler.
  const opts = { staleTime: 35_000, retry: false } as const;
  const head = useQuery({
    queryKey: keys.explore.compare(first ?? params),
    queryFn: ({ signal }) => api.spansCompare(first ?? params, signal),
    enabled: from > 0 && !!first && !cached,
    ...opts,
  });
  // Sırayla: iki okuma aynı anda koşup yükü ikilemesin. İlk bölüm düşse de tamamı istenir.
  const cmp = useQuery({
    queryKey: keys.explore.compare(params),
    queryFn: ({ signal }) => api.spansCompare(params, signal),
    enabled: from > 0 && (!first || cached || head.isFetched),
    ...opts,
  });
  // Son 1 saatte kaydı olmayan taraf "kayıt yok" demek değildir: o bölüm gösterilmez.
  const headOk = !!first && !!head.data?.total.a.stored && (!sides || !!head.data.total.b?.stored);
  const partial = !cmp.data && headOk;
  const res = cmp.data ?? (partial ? head.data : undefined);
  const { agg, replaced } = latencyAgg(q);
  const splitBy = q.splitBy;
  const labels = useMemo(() => dimLabels(splitBy, lang), [splitBy, lang]);
  const rows = useMemo(() => (res ? dimRows(res, splitBy, agg) : []), [res, splitBy, agg]);
  const cmpRows = useMemo(() => (res && sides ? abRows(res, splitBy, agg) : []), [res, sides, splitBy, agg]);
  const names = useMemo(() => ({ a: sideName(sides?.a ?? [], lang), b: sideName(sides?.b ?? [], lang) }), [sides, lang]);
  // Yarım seçim: bir satırda A ya da B'ye basıldı, öteki bekleniyor. Bölme
  // değişince değerler başka sütunlara ait olurdu: düşer.
  const [picked, setPick] = useState<Pick | null>(null);
  const pick = picked && picked.by === splitBy ? picked : null;
  // Panel adreste durmaz: sayfa açılışı ek bir ham tarama başlatmasın (karar: yalnız düğmeyle).
  const [why, setWhy] = useState(false);
  const requests = entryOnly(effectiveFilters(q));
  const applied = !!res?.weight.applied;
  const by = shareOf(q);
  const total1 = res?.total.a;
  const byShare = latencyAgg(q).replaced || !spanNeedsField(q.agg);
  const grouped = hasGroupedFilter(q);

  const latencyLabel = tf('exploreP.dims.latency', lang, { agg: t(`exploreP.dims.agg.${agg}`, lang) });
  const countLabel = t(`exploreP.dims.count.${requests ? 'req' : 'span'}${applied ? '' : '.stored'}`, lang);

  const columns = useMemo<ColumnDef<DimRow>[]>(() => [
    ...splitBy.map((k, i): ColumnDef<DimRow> => ({
      id: `d${i}`, label: labels[i], sortValue: r => dimValue(k, r.values[i], lang), naturalDir: 'asc',
      width: 220, minWidth: 110, priority: 1, flex: i === splitBy.length - 1,
    })),
    // "istek az" satırının süresi sıralamaya girmez: yön ne olursa olsun sonda.
    { id: 'latency', label: latencyLabel, sortValue: r => (r.low ? null : r.latency), numeric: true, width: 160, minWidth: 110, priority: 1 },
    { id: 'count', label: countLabel, sortValue: r => r.a.count, numeric: true, width: 130, minWidth: 90, priority: 1 },
    {
      id: 'errors', label: t(applied ? 'exploreP.dims.errorRate' : 'exploreP.dims.errors', lang), numeric: true,
      sortValue: r => (applied ? errorRate(r.a) : r.a.errors), width: 110, minWidth: 80, priority: 1,
      tone: r => (applied ? errorTone(errorRate(r.a)) : undefined),
    },
    {
      id: 'share', label: t(`exploreP.dims.share.${by === 'count' && !requests ? 'span' : by}`, lang), numeric: true, width: 150, minWidth: 90, priority: 2,
      sortValue: r => (total1 ? rowShare(r.a, total1, by) : null),
    },
    { id: 'traces', label: t('exploreP.dims.traces', lang), width: 90, minWidth: 70, priority: 2 },
    { id: 'ab', label: t('exploreP.ab.pickCol', lang), kind: 'actions', width: 84, minWidth: 84, priority: 1 },
  ], [splitBy, labels, latencyLabel, countLabel, applied, by, total1, lang]);

  const others = useMemo<DimRow[]>(() => {
    if (!res?.others) return [];
    const latency = sideLatency(res.others.a, agg);
    return [{ id: OTHERS, values: [], latency, low: isLow(res.others.a, agg, res.minSamples), a: res.others.a }];
  }, [res, agg]);

  const state = cmp.isError && !partial
    ? { kind: 'error' as const, message: compareErrorText(cmp.error, lang), onRetry: () => { void cmp.refetch(); } }
    : !res ? { kind: 'loading' as const }
      : { kind: 'empty' as const, message: t(splitBy.length ? 'exploreP.dims.none' : 'exploreP.dims.noSplit', lang) };

  const renderCell = (r: DimRow, col: ColumnDef<DimRow>): ReactNode => {
    if (col.id === 'latency') {
      if (!r.low) return fmtSmart(r.latency, 'ms');
      return (
        <span className="cell-faint" title={t('exploreP.dims.lowTip', lang)}>
          {r.latency == null ? '' : `${fmtSmart(r.latency, 'ms')} · `}{t('exploreP.dims.low', lang)}
        </span>
      );
    }
    if (col.id === 'count') return fmtNum(r.a.count);
    if (col.id === 'errors') return applied ? fmtSmart(errorRate(r.a), '%') : fmtNum(r.a.errors);
    if (col.id === 'share') {
      const s = total1 ? rowShare(r.a, total1, by) : null;
      if (s == null) return null;
      return <><span className="xp-bar" aria-hidden="true"><i style={{ width: `${Math.min(100, s * 100)}%` }} /></span> {percent(s, lang, { from: 'ratio', digits: 0 })}</>;
    }
    if (col.id === 'traces') {
      if (r.id === OTHERS) return null;
      const target = sourceFor(splitBy.flatMap((k, i) => (r.values[i] === undefined ? [] : [valueFilter(k, r.values[i]!)])));
      return target.ok
        ? <Link to={target.href} state={target.state}>{t('exploreP.dims.open', lang)}</Link>
        : <span className="cell-faint" title={target.why}>{t('exploreP.dims.open', lang)}</span>;
    }
    if (col.id === 'ab') {
      if (r.id === OTHERS || splitBy.length === 0) return null;
      const name = splitBy.map((k, i) => dimValue(k, r.values[i], lang)).join(' · ');
      return (['a', 'b'] as const).map(s => {
        const on = pick?.side === s && pick.id === r.id;
        const S = s.toUpperCase();
        return (
          <Button key={s} variant="outline" size="xs" className="explore-ab-pick" aria-pressed={on} disabled={grouped}
            aria-label={tf('exploreP.ab.pick', lang, { name, s: S })}
            title={grouped ? t('exploreP.dims.grouped', lang) : undefined}
            onClick={() => {
              if (on) { setPick(null); return; }
              if (!pick || pick.side === s || pick.id === r.id) { setPick({ side: s, id: r.id, values: r.values, by: splitBy }); return; }
              setPick(null);
              if (s === 'b') onPick(pick.values, r.values); else onPick(r.values, pick.values);
            }}>
            {S}
          </Button>
        );
      });
    }
    const i = Number(col.id.slice(1));
    if (r.id === OTHERS) return i === 0 ? <b>{tf('exploreP.dims.others', lang, { n: res?.others?.groups ?? 0 })}</b> : null;
    return <DimCell dim={splitBy[i]} label={labels[i]} value={r.values[i]} grouped={grouped} onDrill={onDrill} />;
  };

  const slowest = useMemo(() => rows.filter(r => !r.low)
    .reduce<DimRow | null>((m, r) => (m && m.latency! >= r.latency! ? m : r), null), [rows]);
  const totalLatency = res ? sideLatency(res.total.a, agg) : null;

  // İki tarafın da kaydı yoksa ya da biri boşsa fark yoktur: tablo yerine sebep.
  const emptySide = sides && res ? (['a', 'b'] as const).filter(s => !(res.total[s]?.stored)) : [];
  const trust = sides && res ? trustNote(res.weight) : null;
  const sum = sides && res && emptySide.length === 0 ? abSentence(res, cmpRows, splitBy, agg, names, lang) : null;
  const canWhy = !!res && !partial && emptySide.length === 0 && res.total.a.count > 0;
  const whyMode = sides ? 'diff' : 'conc';
  const total = (s: 'a' | 'b') => fmtNum(res?.total[s]?.count ?? 0);

  return (
    <>
      <div className="explore-dims-head">
        {onBack && (
          <Button variant="outline" size="xs" onClick={onBack} title={t('exploreP.dims.backTip', lang)}>
            {t('exploreP.dims.back', lang)}
          </Button>
        )}
        {sum && <span data-testid="ab-summary"><b>{sum.head}</b> {sum.rest}</span>}
        {!sides && res && res.total.a.count > 0 && (
          <span data-testid="dims-summary">
            {tf(`exploreP.dims.total.${requests ? 'req' : 'span'}${applied ? '' : '.stored'}`, lang, { n: fmtNum(res.total.a.count) })}{' '}
            {totalLatency != null && tf('exploreP.dims.totalLatency', lang, { label: latencyLabel, v: fmtSmart(totalLatency, 'ms') })}{' '}
            {slowest && rows.length > 1 && tf('exploreP.dims.slowest', lang, {
              name: splitBy.map((k, i) => dimValue(k, slowest.values[i], lang)).join(' · '), v: fmtSmart(slowest.latency, 'ms'),
            })}
          </span>
        )}
        {onlyLetter && <span>{tf('exploreP.dims.onlyLetter', lang, { letter: q.letter })}</span>}
        {replaced && by !== 'duration' && <span>{t('exploreP.dims.replaced', lang)}</span>}
        {!ab && splitBy.length > 0 && (pick
          ? (
            <>
              <span data-testid="ab-pick">{tf('exploreP.ab.pickOther', lang, {
                s: pick.side.toUpperCase(), o: pick.side === 'a' ? 'B' : 'A',
                name: splitBy.map((k, i) => dimValue(k, pick.values[i], lang)).join(' · '),
              })}</span>
              <Button variant="outline" size="xs" onClick={() => setPick(null)}>{t('exploreP.ab.pickCancel', lang)}</Button>
            </>
          ) : (
            <Button variant="outline" size="xs" onClick={() => onAb(EMPTY_AB)} title={t('exploreP.ab.byHandTip', lang)}>
              {t('exploreP.ab.byHand', lang)}
            </Button>
          ))}
        {canWhy && (
          <Button variant="outline" size="xs" aria-expanded={why} onClick={() => setWhy(v => !v)} title={t(`exploreP.why.openTip.${whyMode}`, lang)}>
            {t(`exploreP.why.title.${whyMode}`, lang)}
          </Button>
        )}
      </div>
      {partial && (
        <div className={`explore-band${cmp.isError ? ' is-warn' : ''}`} role="status" data-testid="dims-partial">
          <span>
            <b>{t(cmp.isError ? 'exploreP.dims.partial.only' : 'exploreP.dims.partial', lang)}</b>{' '}
            {cmp.isError ? compareErrorText(cmp.error, lang) : t('exploreP.dims.partial.rest', lang)}
          </span>
          {cmp.isError && <Button variant="outline" size="xs" onClick={() => { void cmp.refetch(); }}>{t('exploreP.dims.partial.retry', lang)}</Button>}
        </div>
      )}
      {ab && <AbBar ab={ab} service={pinnedService(q)} onChange={onAb} onClose={onAbClose} />}
      {trust && emptySide.length === 0 && (
        <div className="explore-band is-warn" role="note" data-testid="ab-trust">
          <span><b>{t('exploreP.ab.trust', lang)}</b> {t(`exploreP.ab.trust.${trust}`, lang)}</span>
        </div>
      )}
      {why && (canWhy || cmp.isPending) && (
        <Suspense fallback={null}>
          <ContributionPanel ready={canWhy} q={q} from={from} to={to} ab={sides} grouped={grouped} onDrill={onDrill} onSplit={onSplit} onClose={() => setWhy(false)} />
        </Suspense>
      )}
      {chart}
      {sides && emptySide.length > 0 && res && (
        <div className="explore-band" role="status" data-testid="ab-empty">
          <span>
            <b>{emptySide.length === 2 ? t('exploreP.ab.emptyBoth', lang)
              : tf('exploreP.ab.empty', lang, { s: emptySide[0].toUpperCase(), name: names[emptySide[0]] })}</b>{' '}
            {emptySide.length === 1 && tf('exploreP.ab.emptyOther', lang, { n: total(emptySide[0] === 'a' ? 'b' : 'a') })}{' '}
            {usesCluster(sides) && t('exploreP.ab.unknownCluster', lang)}
          </span>
          {usesCluster(sides) && !grouped && (
            <Button variant="outline" size="xs" onClick={onUnknownCluster}>{t('exploreP.ab.showUnknown', lang)}</Button>
          )}
        </div>
      )}
      {sides && emptySide.length === 0 && (
        <AbTable res={res} rows={cmpRows} ab={sides} names={names} splitBy={splitBy} agg={agg} countLabel={countLabel}
          grouped={grouped} state={state} onDrill={onDrill} onExclude={onExclude} sourceFor={sourceFor} />
      )}
      {!sides && <div className="table-wrap explore-dims-table">
        {res && rows.length > 0 && (
          <div className="explore-dims-bar">
            {res.others && (
              <span data-testid="dims-cap">{tf('exploreP.dims.cap', lang, { shown: fmtNum(rows.length), total: fmtNum(res.total.groups) })}</span>
            )}
            <Button variant="outline" size="xs" className="explore-dims-csv" disabled={partial} onClick={() => saveCSV(dimsCSV(res, rows, splitBy, agg, lang))} title={t('exploreP.dims.csvTip', lang)}>
              {t('exploreP.dims.csv', lang)}
            </Button>
          </div>
        )}
        <DataTable<DimRow>
          // Boyut SAYISI değişince sütun kümesi değişir: tablo yeniden kurulur.
          key={`${splitBy.length}${byShare}`}
          storageKey="explore-dim-table"
          ariaLabel={t('exploreP.dims.viz', lang)}
          columns={columns} rows={rows} pinnedRows={others}
          // Sayım sorusunda (en yoğun, en çok hata) liste paya göre açılır, süre sorusunda süreye göre.
          sort={{ initial: { id: byShare ? 'share' : 'latency', dir: 'desc' }, ids: ['d0', 'd1', 'd2', 'latency', 'count', 'errors', 'share'] }}
          state={state}
          getRowKey={r => r.id}
          renderCell={renderCell}
          contentVisibility
          rowActions={{
            label: t('exploreP.dims.actions', lang),
            isDisabled: r => r.id === OTHERS || grouped,
            items: r => splitBy.flatMap((k, i) => (r.values[i] === undefined ? [] : [{
              id: `x${i}`, label: tf('exploreP.dims.exclude', lang, { dim: labels[i], value: dimValue(k, r.values[i], lang) }),
              onSelect: () => onExclude(k, r.values[i]!),
            }])),
          }} />
      </div>}
      {res && (
        <details className="explore-notes">
          <summary>{t('exploreP.dims.how', lang)}</summary>
          <ul>
            <li>{t('exploreP.dims.how.latency', lang)}</li>
            <li>{tf('exploreP.dims.how.low', lang, { p50: fmtNum(res.minSamples.p50), p95: fmtNum(res.minSamples.p95), p99: fmtNum(res.minSamples.p99) })}</li>
            <li>{t(applied ? 'exploreP.dims.how.applied' : 'exploreP.dims.how.stored', lang)}</li>
            {applied && !res.weight.coversRange && <li>{t('exploreP.dims.how.partial', lang)}</li>}
            <li>{t('exploreP.dims.how.others', lang)}</li>
            {sides && <li>{t('exploreP.ab.how.order', lang)}</li>}
            {sides && <li>{t('exploreP.ab.how.color', lang)}</li>}
          </ul>
        </details>
      )}
    </>
  );
}

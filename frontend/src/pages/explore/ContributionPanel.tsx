// pages/explore/ContributionPanel.tsx — "Fark nereden geliyor?" (A/B varken) ve
// "Yavaşlık nerede yoğun?" (yokken), explore-ab S7. Yalnız düğmeyle açılır:
// her okuma ayrı bir ham taramadır. Kurallar SAF: ./contribution.ts.
import { useMemo, useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button } from '@/components/shadcn/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/shadcn/table';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { keys } from '@/lib/queries/keys';
import { fmtSmart } from '@/lib/chartFmt';
import { percent } from '@/lib/format/percent';
import { t, tf, useLang } from '@/lib/i18n';
import { effectiveFilters, type BuilderQuery } from './model';
import type { Ab } from './ab';
import { DimCell } from './DimCell';
import { canonDim, compareErrorText, dimLabels, dimValue, entryOnly } from './dims';
import { contributionParams, signedValue, whyDrillKey, whyRows, whySentence, type WhyMeasure, type WhyRow } from './contribution';

export default function ContributionPanel({ ready, q, from, to, ab, grouped, onDrill, onSplit, onClose }: {
  /** Tablo okuması bitti: iki ham tarama aynı anda başlamaz. */
  ready: boolean;
  q: BuilderQuery;
  from: number;
  to: number;
  ab: Ab | null;
  grouped: boolean;
  onDrill: (k: string, v: string) => void;
  /** Ortak değeri olmayan boyut: tablo yalnız bu boyuta bölünür. */
  onSplit: (k: string) => void;
  onClose: () => void;
}) {
  const lang = useLang();
  const tw = (k: string) => t(`exploreP.why.${k}`, lang);
  const [measure, setMeasure] = useState<WhyMeasure>('duration');
  const params = useMemo(() => contributionParams(q, from, to, ab, measure), [q, from, to, ab, measure]);
  const why = useQuery({
    queryKey: keys.explore.contribution(params),
    queryFn: ({ signal }) => api.spansContribution(params, signal),
    enabled: ready,
    staleTime: 65_000, // sunucu önbelleği 60 sn
    retry: false,      // bellek / süre sınırı yeniden denemeyle geçmez
  });
  const res = why.data;
  const filters = useMemo(() => effectiveFilters(q), [q]);
  const mode = ab ? 'diff' : 'conc';
  const rows = useMemo(() => (res ? whyRows(res, filters, ab, lang) : []), [res, filters, ab, lang]);
  const say = useMemo(() => (res ? whySentence(res, rows, lang) : null), [res, rows, lang]);

  const cell = (r: WhyRow, label: string): ReactNode => {
    if (r.kind === 'values') {
      return (
        <div className="explore-why-vals">
          {r.values.map(v => (
            <span key={v.value} className="explore-why-val">
              <DimCell dim={whyDrillKey(r.key)} label={label} value={v.value} grouped={grouped} onDrill={onDrill} />
              <span className={`explore-delta ${!v.notable ? 'delta-none' : v.contribution > 0 ? 'delta-bad' : 'delta-good'}`}>
                {ab ? signedValue(res!.measure, v.contribution, lang) : percent(v.slowShare, lang, { from: 'ratio' })}
              </span>
              {v.share != null && <span className="cell-faint">{tf('exploreP.why.usual', lang, { p: percent(v.share, lang, { from: 'ratio' }) })}</span>}
              {v.only && <span className="cell-faint">{t(v.only === 'a' ? 'exploreP.ab.onlyA' : 'exploreP.ab.onlyB', lang)}</span>}
            </span>
          ))}
        </div>
      );
    }
    if (r.kind === 'noCommon') {
      return (
        <div className="explore-why-vals">
          <span>{tf('exploreP.why.noCommon', lang, { dim: label.toLocaleLowerCase(lang) })}</span>
          <Button variant="outline" size="xs" onClick={() => onSplit(canonDim(r.key))}>{tw('split')}</Button>
        </div>
      );
    }
    if (r.kind === 'pinned' || r.kind === 'single') {
      return <span className="cell-faint">{tf(`exploreP.why.${r.kind}`, lang, { v: dimValue(r.key, r.value, lang) })}</span>;
    }
    return <span className="cell-faint">{tw(r.kind)}</span>;
  };

  return (
    <section className="explore-why" aria-label={tw(`title.${mode}`)} data-testid="why-panel">
      <div className="explore-why-head">
        <b>{tw(`title.${mode}`)}</b>
        {ab && (
          <SegmentedControl<WhyMeasure> size="sm" aria-label={tw('measure')} value={measure} onChange={setMeasure}
            options={[{ value: 'duration', label: tw('measure.duration') }, { value: 'slow', label: tw('measure.slow') }]} />
        )}
        <Button variant="outline" size="xs" className="explore-dims-csv" onClick={onClose}>{tw('close')}</Button>
      </div>
      {why.isError ? (
        <div className="explore-band is-warn" role="alert">
          <span>{compareErrorText(why.error, lang)}</span>
          <Button variant="outline" size="xs" onClick={() => { void why.refetch(); }}>{tw('retry')}</Button>
        </div>
      ) : !res || !say ? <Spinner label={tw('loading')} /> : (
        <>
          <div data-testid="why-sentence"><b>{say.head}</b> {say.rest}</div>
          {res.population === 'success' && <div className="cell-faint" data-testid="why-success">{tw('success')}</div>}
          {rows.length > 0 && (
            // Gerekçeli statik tablo (T1): beş sabit satır, boyut sırası, sıralanmaz.
            <Table aria-label={tw(`title.${mode}`)}>
              <TableHeader>
                <TableRow>
                  <TableHead>{tw('col.dim')}</TableHead>
                  <TableHead>{tw(`col.${mode}`)}</TableHead>
                  <TableHead className="num">{tw(`col.share.${mode}`)}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map(r => {
                  const label = dimLabels([r.key], lang)[0];
                  return (
                    <TableRow key={r.key}>
                      <TableCell>{label}</TableCell>
                      <TableCell>{cell(r, label)}</TableCell>
                      <TableCell className="num">
                        {r.kind === 'values' && r.share != null && percent(r.share, lang, { from: 'ratio', digits: 0 })}
                        {r.kind === 'values' && r.opposite && <span className="cell-faint"> ({tw('opposite')})</span>}
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          )}
          <details className="explore-notes">
            <summary>{tw('how')}</summary>
            <ul>
              {ab ? (
                <>
                  <li>{tw('how.p95')}</li>
                  {res.thresholdMs != null && <li>{tf('exploreP.why.how.threshold', lang, { t: fmtSmart(res.thresholdMs, 'ms') })}</li>}
                  <li>{tw('how.contribution')}</li>
                  <li>{tw('how.cause')}</li>
                </>
              ) : (
                <>
                  <li>{tw('how.conc')}</li>
                  <li>{tw('how.concCause')}</li>
                </>
              )}
              <li>{tw('how.others')}</li>
              <li>{tw('how.fine')}</li>
              {!entryOnly(filters) && <li>{tw('how.spans')}</li>}
            </ul>
          </details>
        </>
      )}
    </section>
  );
}

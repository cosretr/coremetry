// pages/explore/SpikeBand.tsx — "bu sıçrama nereden geliyor?" (mockup:
// docs/frontend/mockups/explore-trace.html). Grafikte seçilen aralığı hemen
// öncesiyle karşılaştırır, tek cümle yazar; cümledeki değer tek dokunuşla süzgeç
// ya da örnek trace olur. Kurallar SAF: ./spike.ts.
import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button } from '@/components/shadcn/button';
import { Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { keys } from '@/lib/queries/keys';
import { percent } from '@/lib/format/percent';
import { t, tf, useLang } from '@/lib/i18n';
import { effectiveFilters, hasGroupedFilter, type BuilderQuery } from './model';
import { compareErrorText, dimLabels, dimValue, entryOnly } from './dims';
import type { WhyRow } from './contribution';
import { spikeAnswer, spikeParams, type Span, type SpikeLead } from './spike';

export function SpikeBand({ q, at, onOnly, onTraces, onRange, onBack, onClose }: {
  /** Sayfa kapsamı (ortam, cluster) eklenmiş sorgu. */
  q: BuilderQuery;
  at: Span;
  onOnly: (lead: SpikeLead, all: readonly SpikeLead[]) => void;
  /** lead yoksa aralıktaki bütün trace'ler. */
  onTraces: (lead?: SpikeLead) => void;
  onRange: () => void;
  /** Bir adım daraltıldıysa önceki sorguya dönüş. */
  onBack?: () => void;
  onClose: () => void;
}) {
  const lang = useLang();
  const ts = (k: string) => t(`exploreP.spike.${k}`, lang);
  const params = useMemo(() => spikeParams(q, at), [q, at]);
  const why = useQuery({
    queryKey: keys.explore.contribution(params ?? {}),
    queryFn: ({ signal }) => api.spansContribution(params!, signal),
    enabled: !!params,
    staleTime: 65_000, // sunucu önbelleği 60 sn
    retry: false,      // bellek / süre sınırı yeniden denemeyle geçmez
  });
  const filters = useMemo(() => effectiveFilters(q), [q]);
  const say = useMemo(() => (why.data ? spikeAnswer(why.data, filters, at, lang) : null), [why.data, filters, at, lang]);
  const grouped = hasGroupedFilter(q);
  const lead = say?.lead;
  const name = lead ? dimValue(lead.key, lead.value, lang) : '';

  return (
    <section className="xp-spike" aria-label={ts('title')} data-testid="spike-band">
      <div className="xp-spike-head">
        <div className="xp-spike-say" role="status">
          {why.isPending && <Spinner label={ts('loading')} />}
          {why.isError && <span>{compareErrorText(why.error, lang)}</span>}
          {say && <b data-testid="spike-title">{say.title}</b>}
          {say && <span>{say.detail}</span>}
        </div>
        {why.isError && <Button size="sm" variant="outline" onClick={() => { void why.refetch(); }}>{t('exploreP.why.retry', lang)}</Button>}
        {lead && (
          <Button size="sm" disabled={grouped} title={grouped ? t('exploreP.dims.grouped', lang) : undefined}
            onClick={() => onOnly(lead, say!.leads)}>{tf('exploreP.spike.only', lang, { name })}</Button>
        )}
        {!why.isPending && (
          <Button size="sm" variant="outline" onClick={() => onTraces(grouped ? undefined : lead)}>{ts('traces')}</Button>
        )}
        <Button size="sm" variant="outline" onClick={onRange} title={t('exploreP.zoom.fetchTip', lang)}>{t('exploreP.zoom.fetch', lang)}</Button>
        {onBack && <Button size="sm" variant="outline" onClick={onBack}>{t('exploreP.dims.back', lang)}</Button>}
        <Button size="sm" variant="ghost" onClick={onClose} aria-label={t('exploreP.why.close', lang)}>✕</Button>
      </div>
      {say && why.data && (
        <details className="explore-notes">
          <summary>{ts('more')}</summary>
          {say.rows.length > 0 && (
            <dl className="xp-spike-dims">
              {say.rows.map(r => <DimLine key={r.key} row={r} leadOf={why.data!.difference} dims={why.data!.dims} />)}
            </dl>
          )}
          <ul>
            <li>{ts('note.before')}</li>
            {why.data.measure === 'duration' && <li>{ts('note.avg')}</li>}
            {why.data.population === 'success' && <li>{ts('note.success')}</li>}
            {why.data.measure !== 'duration' && !why.data.weight.applied && <li>{ts('note.stored')}</li>}
            <li>{t('exploreP.why.how.others', lang)}</li>
            <li>{t('exploreP.why.how.fine', lang)}</li>
            <li>{ts('note.where')}</li>
            {!entryOnly(filters) && <li>{t('exploreP.why.how.spans', lang)}</li>}
          </ul>
        </details>
      )}
    </section>
  );
}

/** Boyut başına en çok pay alan değer; pay yoksa sebebi. */
function DimLine({ row, dims, leadOf }: { row: WhyRow; leadOf: number | null; dims: { key: string; rows: { value: string; contribution: number }[] }[] }) {
  const lang = useLang();
  const top = row.kind === 'values' ? dims.find(d => d.key === row.key)?.rows[0] : undefined;
  const ratio = top && leadOf ? top.contribution / leadOf : 0;
  const share = Math.max(0, Math.min(1, ratio));
  return (
    <div>
      <dt>{dimLabels([row.key], lang)[0]}</dt>
      {top ? (
        <dd>
          <span className="mono">{dimValue(row.key, top.value, lang)}</span>
          {!!share && <>
            <span className="xp-bar" aria-hidden="true"><i style={{ width: `${share * 100}%` }} /></span>
            <b>{percent(share, lang, { from: 'ratio', digits: 0 })}</b>
          </>}
        </dd>
      ) : (
        <dd className="cell-faint">
          {row.kind === 'pinned' || row.kind === 'single'
            ? tf(`exploreP.why.${row.kind}`, lang, { v: dimValue(row.key, row.value, lang) })
            : row.kind === 'noCommon' ? t('exploreP.spike.noCommon', lang)
              : row.kind === 'low' || row.kind === 'flat' ? t(`exploreP.why.${row.kind}`, lang) : null}
        </dd>
      )}
    </div>
  );
}

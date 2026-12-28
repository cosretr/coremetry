// pages/metrics/NearPanel — grafiğin altındaki bölüm: Kırılım ya da İlişkili
// metrikler. Yalnız seçili olan çizilir ve sorgular.
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { t, useLang } from '@/lib/i18n';
import { boolParam, useUrlParams, type ParamSpec } from '@/lib/urlParams';
import { BreakdownPanel, type BreakdownPanelProps } from './BreakdownPanel';
import { RelatedPanel } from './RelatedPanel';

const NEAR_URL: ParamSpec<{ mrel: boolean }> = { mrel: boolParam(false) };

export function NearPanel(props: Omit<BreakdownPanelProps, 'head'>) {
  const lang = useLang();
  const [{ mrel }, setUrl] = useUrlParams(NEAR_URL);
  const head = (
    <SegmentedControl<'brk' | 'rel'> size="sm" aria-label={t('mxRel.section', lang)} value={mrel ? 'rel' : 'brk'} onChange={v => setUrl({ mrel: v === 'rel' })}
      options={[{ value: 'brk', label: t('mxBrk.title', lang) }, { value: 'rel', label: t('mxRel.title', lang) }]} />
  );
  if (!mrel) return <BreakdownPanel {...props} head={head} />;
  return (
    <section aria-label={t('mxRel.title', lang)} className="flex flex-col gap-3 rounded-lg border bg-card px-3 py-3">
      <div className="flex">{head}</div>
      <RelatedPanel query={props.query} from={props.from} to={props.to} cluster={props.cluster} />
    </section>
  );
}

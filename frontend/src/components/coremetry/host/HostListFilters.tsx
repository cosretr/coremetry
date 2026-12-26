// HostListFilters — /hosts süzgeç satırı: tür, dikkat isteyen, veri göndermeyen,
// cluster (Host'lar planı dilim 4, operatör onayı 2026-12-25). Durum URL'dedir
// (pages/host/hostList.ts HOSTS_URL_SPEC); sayılar o anki öteki süzgeçlerle.
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { FilterToggle } from '@/components/coremetry/FilterBar';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { FIELD_SURFACE } from '@/components/coremetry/Field/fieldSurface';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { Button } from '@/components/shadcn/button';
import { count } from '@/lib/format/number';
import { t, tf, useLang } from '@/lib/i18n';
import { HOST_CLASSES, activeFilters, type HostFacets, type HostFilter, type KindFilter } from '@/pages/host/hostList';

export function HostListFilters({ value, facets, ready, onChange, onClear }: {
  /** false = tür / dikkat okumaları sürüyor: yarım sayı yazılmaz. */
  ready: boolean;
  value: HostFilter; facets: HostFacets; onChange: (patch: Partial<HostFilter>) => void; onClear: () => void;
}) {
  const lang = useLang();
  const num = (n: number) => (ready ? count(n, lang) : '…');
  const opt = (v: KindFilter, n: number) => ({
    value: v,
    label: <>{t(`hosts.f.${v || 'all'}`, lang)} <span className="ml-1 opacity-70 tabular-nums">{num(n)}</span></>,
  });
  return (
    <>
      <SegmentedControl<KindFilter> size="sm" aria-label={t('hoststack.col.kind', lang)} value={value.kind} onChange={kind => onChange({ kind })}
        options={[opt('', facets.all), ...HOST_CLASSES.map(c => opt(c, facets.kind[c]))]} />
      <span className="inline-flex items-center">
        <FilterToggle pressed={value.att} onPressedChange={att => onChange({ att })} label={tf('hosts.f.att', lang, { n: num(facets.att) })} />
        <HelpTip text={t('hosts.f.help', lang)} testId="hosts-checks" />
      </span>
      <FilterToggle pressed={value.silent} onPressedChange={silent => onChange({ silent })} label={tf('hosts.f.silent', lang, { n: num(facets.silent) })} />
      <NativeSelect size="sm" className={FIELD_SURFACE} aria-label={t('hosts.f.cluster', lang)} value={value.cluster} onChange={e => onChange({ cluster: e.target.value })}>
        <NativeSelectOption value="">{t('hosts.f.clusters', lang)}</NativeSelectOption>
        {facets.clusters.map(c => <NativeSelectOption key={c} value={c}>{c}</NativeSelectOption>)}
      </NativeSelect>
      {(activeFilters(value) > 0 || value.q !== '') && <Button variant="link" size="sm" onClick={onClear}>{t('hosts.f.clear', lang)}</Button>}
    </>
  );
}

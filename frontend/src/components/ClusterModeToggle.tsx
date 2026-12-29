import { SegmentedControl } from '@/components/ui';
import { t, useLang } from '@/lib/i18n';

// ClusterModeToggle — v0.10.717 (multi-cluster ilkesi). Bölüm başlığındaki
// "birleşik | cluster başına" parçalı anahtarı; DetailsEndpointsSection'ın
// seg-mini deseni tek bileşene alındı (üç bölüm aynı anatomi). Kapsam tek
// cluster'a daralmışsa çağıran çizmez.
// v0.10.924 — buton bütünlüğü Faz 2: elle `.seg-mini` gövdesi yerine
// SegmentedControl (tek seçim → radiogroup + ←/→); yoğun rung `sm`.
export function ClusterModeToggle({ value, onChange, label }: {
  value: boolean; onChange: (byCluster: boolean) => void; label: string;
}) {
  const lang = useLang();
  return (
    <SegmentedControl size="sm" aria-label={label}
      value={value ? 'cluster' : 'combined'}
      onChange={v => onChange(v === 'cluster')}
      options={[
        { value: 'combined', label: t('ui.g.combined', lang) },
        { value: 'cluster', label: t('svcinfra.perCluster', lang),
          title: t('ui.g.eachClusterIsReadSeparately', lang) },
      ]} />
  );
}

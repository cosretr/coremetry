import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { useT } from '@/lib/i18n';
import type { AlertRule } from '@/lib/types';
import { ALERT_WHATS, toWhat, type AlertWhat } from './alertWhat';

/** Yeni kural formunun ilk satırı: neye alarm kurulsun. */
export function AlertWhatPicker({ value, onChange }: {
  value: AlertWhat;
  onChange: (fn: (d: Partial<AlertRule>) => Partial<AlertRule>) => void; // i18n-exempt: tip imzası
}) {
  const t = useT();
  return (
    <div className="mb-3 flex flex-wrap items-center gap-x-3 gap-y-1">
      <span className="text-[length:var(--fs-sm)] text-(--text2)">{t('alertsP.what')}</span>
      <SegmentedControl aria-label={t('alertsP.what')} value={value} onChange={w => onChange(d => toWhat(d, w))}
        options={ALERT_WHATS.map(w => ({ value: w, label: t(`alertsP.what.${w}`) }))} />
    </div>
  );
}

/** "Alarm kur" ile gelen aramada kurala taşınamayan süzgeçler: sessizce düşmez, yazılır. */
export function SkippedFilters({ items }: { items: string[] }) {
  const t = useT();
  if (items.length === 0) return null;
  return <div role="status" data-seed-skipped className="mb-3 text-sm"><b>{t('alertsP.t.skipped')}</b> {items.join(' · ')}</div>;
}

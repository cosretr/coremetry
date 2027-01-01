// CompareToggle — "Kıyas:" seçimi (servis grafikleri). Dört mod, tek sözlük
// (lib/chart/compareParam.ts); seçim ÇAĞIRANIN (useCompareParam). Tek seçim
// olduğu için diğer seçimlerle aynı parça: SegmentedControl (radiogroup).
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { windowText } from '@/lib/format/duration';
import type { CompareMode } from '@/lib/chart/compareParam';
import { uiT } from '@/lib/i18n';

const MODES: CompareMode[] = ['off', '24h', '7d', 'prev'];

export function CompareToggle({ value, onChange }: { value: CompareMode; onChange: (m: CompareMode) => void }) {
  return (
    <>
      <span>{uiT('ui.m.compareTo')}</span>
      <SegmentedControl size="sm" aria-label={uiT('ui.m.compareTo').replace(/:$/, '')} value={value} onChange={onChange}
        options={MODES.map(m => ({
          value: m,
          label: m === 'off' ? uiT('ui.m.off') : m === 'prev' ? uiT('ui.m.prevWindow') : windowText(m),
          title: m === 'off' ? uiT('ui.m.noComparison')
            : m === 'prev' ? uiT('ui.m.previousWindowOfTheSameLength')
            : uiT('ui.m.agoAtTheSameTime', { a: windowText(m) }),
        }))} />
    </>
  );
}

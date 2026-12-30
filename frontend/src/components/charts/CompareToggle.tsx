// CompareToggle.tsx — v0.10.315 (chart-layer Dilim 2.3b): "Compare to:"
// düğme sırası. v0.8.x'ten beri ServiceCharts içindeydi; Pod da aynı
// seçimi (?compare=) sunduğu için ortak bileşene çıktı. Dört mod, tek
// sözlük (lib/chart/compareParam.ts); seçim ÇAĞIRANIN (useCompareParam).
import { Button } from '@/components/ui/Button';
import { windowText } from '@/lib/format/duration';
import type { CompareMode } from '@/lib/chart/compareParam';
import { uiT } from '@/lib/i18n';

const MODES: CompareMode[] = ['off', '24h', '7d', 'prev'];

export function CompareToggle({ value, onChange }: { value: CompareMode; onChange: (m: CompareMode) => void }) {
  return (
    <>
      <span style={{ textTransform: 'uppercase', letterSpacing: 0.4, fontWeight: 700 }}>{uiT('ui.m.compareTo')}</span>
      {MODES.map(m => (
        <Button key={m} size="xs"
          variant={value === m ? 'accent' : 'secondary'}
          aria-pressed={value === m}
          onClick={() => onChange(m)}
          title={m === 'off' ? uiT('ui.m.noComparison')
            : m === 'prev' ? uiT('ui.m.previousWindowOfTheSameLength')
            : uiT('ui.m.agoAtTheSameTime', { a: windowText(m) })}
          style={{ fontFamily: 'var(--font-mono)' }}>
          {m === 'off' ? uiT('ui.m.off') : m === 'prev' ? uiT('ui.m.prevWindow') : windowText(m)}
        </Button>
      ))}
    </>
  );
}

import { useState } from 'react';
import { FilterRangeForm, PartPopover, type RangeValue } from '@/components/coremetry/FilterBar';
import { Button } from '@/components/ui/Button';
import { useT } from '@/lib/i18n';
import type { DurationRange } from './model';

// DurationField — sorgu satırında Operasyon'un yanındaki Süre alanı: en az /
// en çok ms, /traces'taki aynı form. Sorgu "Tamam", hazır değer ya da dışarı
// tıklamayla değişir; Esc yazılanı atar.
const PRESETS = ['100', '500', '1000', '5000'];
const text = (ms: string) => (Number(ms) >= 1000 ? `${Number(ms) / 1000} s` : `${ms} ms`);

export function durationText({ min, max }: DurationRange): string {
  if (min && max) return `${text(min)} – ${text(max)}`;
  if (min) return `≥ ${text(min)}`;
  return max ? `≤ ${text(max)}` : '';
}

export function DurationField({ value, onCommit }: {
  value: DurationRange;
  onCommit: (v: DurationRange) => void;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState<RangeValue>(value);
  const shown = durationText(value);
  const commit = (v: RangeValue) => {
    setOpen(false);
    if (v.min !== value.min || v.max !== value.max) onCommit(v);
  };
  return (
    <PartPopover open={open} onOpen={() => { setDraft(value); setOpen(true); }}
      onClose={how => (how === 'commit' ? commit(draft) : setOpen(false))}
      ariaLabel={t('exploreP.cfg.duration')} className="xp-pop"
      trigger={
        <Button variant="secondary" aria-label={`${t('exploreP.cfg.duration')}: ${shown || t('exploreP.cfg.durationAll')}`}>
          <span className={shown ? undefined : 'cell-faint'}>{shown || t('exploreP.cfg.durationAll')}</span> ▾
        </Button>
      }>
      <FilterRangeForm value={draft} onChange={setDraft} onDone={commit} presetCommits
        presets={PRESETS.map(min => ({ min, label: `≥ ${text(min)}` }))} />
    </PartPopover>
  );
}

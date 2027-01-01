// pages/explore/DimensionBar.tsx — Boyutlar görünümünde bölme alanı: çip başına
// sola al / kaldır, serbest öncelikli boyutlar tek tık, kalan her öznitelik
// sunucudan önerilen anahtar kutusu (SplitByPicker ile aynı liste).
import { useState } from 'react';
import { ChevronLeft, X } from 'lucide-react';
import { Combobox } from '@/components/Combobox';
import { Button } from '@/components/shadcn/button';
import { MAX_SPLIT_KEYS } from '@/lib/splitKeys';
import { t, tf, useLang } from '@/lib/i18n';
import type { FilterExpr } from '@/lib/types';
import { serviceOfFilters } from './model';
import { dimLabels, freeDims, moveLeft } from './dims';
import { useSplitKeyOptions } from './SplitByPicker';

export function DimensionBar({ value, filters, onChange }: {
  value: string[];
  /** Sorguya uygulanan süzgeçler (kapsam dahil): sabitlenmiş boyut önerilmez. */
  filters: FilterExpr[];
  onChange: (keys: string[]) => void;
}) {
  const lang = useLang();
  const [draft, setDraft] = useState('');
  const { options, failed } = useSplitKeyOptions(value, undefined, serviceOfFilters(filters));
  const labels = dimLabels(value, lang);
  const free = freeDims(value, filters);
  const freeLabels = dimLabels(free, lang);
  const full = value.length >= MAX_SPLIT_KEYS;
  const add = (k: string) => {
    const key = k.trim();
    if (!key || full || value.includes(key)) return;
    onChange([...value, key]);
    setDraft('');
  };
  return (
    <>
      {value.map((k, i) => (
        <span key={k} className="explore-dim-chip" data-dim={k} title={k}>
          {i > 0 && (
            <Button variant="ghost" size="icon-xs" aria-label={tf('exploreP.dims.moveLeft', lang, { dim: labels[i] })}
              onClick={() => onChange(moveLeft(value, i))}><ChevronLeft /></Button>
          )}
          <b>{labels[i]}</b>
          <Button variant="ghost" size="icon-xs" aria-label={tf('exploreP.dims.remove', lang, { dim: labels[i] })}
            onClick={() => onChange(value.filter(x => x !== k))}><X /></Button>
        </span>
      ))}
      {full
        ? <span className="cell-faint">{t('exploreP.cfg.splitMax', lang).replace('{n}', String(MAX_SPLIT_KEYS))}</span>
        : (
          <>
            {free.map((k, i) => (
              <Button key={k} variant="ghost" size="xs" onClick={() => add(k)}>+ {freeLabels[i]}</Button>
            ))}
            <Combobox value={draft} onChange={setDraft} options={options} status={failed ? 'error' : undefined}
              placeholder={t('exploreP.dims.otherAttr', lang)} width={170} onEnter={() => add(draft)} />
            {draft && <Button variant="outline" size="xs" onClick={() => add(draft)}>{t('exploreP.dims.add', lang)}</Button>}
          </>
        )}
    </>
  );
}

import { useEffect, useState } from 'react';
import { uiT, useLang } from '@/lib/i18n';
import { getRaw, setRaw } from '@/lib/storage';
import { IconButton } from '@/components/ui/IconButton';
import { applyDensity, currentDensity, nextDensity, normalizeDensity, DENSITY_EVENT, DENSITY_STORAGE_KEY, type Density } from '@/lib/density';

// Density toggle — global UI density level. Datadog has 2 levels
// (compact/comfortable), Grafana has 3, Salesforce has 4. The
// "barely visible difference" feedback came from a 2-level
// implementation; v0.4.85 went to 4 steps. v0.10.933 (tablo standardı,
// operatör cevabı S7): 3 steps — comfortable · compact · dense. Once
// density reached every table cell (T5) the extra "spacious" rung was
// outside the one `--row-h` ladder; a stored "spacious" migrates to
// comfortable (lib/density.ts, pure + tested).
//
// Mechanism: a `data-density` attribute on <html> drives every
// CSS overlay in globals.css via `[data-density="dense"] .row {
// font-size: 11px }`-style selectors. localStorage persists the
// choice across reloads.

// v0.10.1665 — anahtar + yazıcı lib/density.ts'te (⌘K density-* eylemleriyle ortak).
const STORAGE_KEY = DENSITY_STORAGE_KEY;

// Step order — clicking the toggle cycles through DENSITY_STEPS. We go
// up (denser → smaller) since the typical reason an operator touches
// the toggle is "I want more on screen"; cycles back to comfortable
// after dense.
const LABEL_KEY: Record<Density, string> = {
  comfortable: 'ui.m.density_comfortable', compact: 'ui.m.density_compact', dense: 'ui.m.density_dense',
};
// Each step's glyph approximates the line density — sparser
// bars on the left, packed bars on the right.
const GLYPH: Record<Density, string> = {
  comfortable: '≡',  // 3 lines
  compact:     '☰',  // 3 close lines
  dense:       '▤',  // packed rows
};

export function DensityToggle() {
  useLang(); // uiT kanca değil: dil değişince yeniden çiz
  const [density, setDensity] = useState<Density>('comfortable');

  useEffect(() => {
    const stored = getRaw(STORAGE_KEY);
    // v0.10.933 — a retired step ("spacious") or any unknown value
    // migrates to comfortable, and the migration is written back once.
    const initial = normalizeDensity(stored);
    if (stored !== null && stored !== initial) setRaw(STORAGE_KEY, initial);
    setDensity(initial);
    document.documentElement.setAttribute('data-density', initial);
    // ⌘K density-* seçimi glifi tazeler (v0.10.1665).
    const h = () => setDensity(currentDensity());
    window.addEventListener(DENSITY_EVENT, h);
    return () => window.removeEventListener(DENSITY_EVENT, h);
  }, []);

  const cycle = () => { applyDensity(nextDensity(currentDensity())); };

  const tip = uiT('ui.m.densityTip', { a: uiT(LABEL_KEY[density]) });
  // v0.10.924 — buton bütünlüğü Faz 2: ThemeToggle ile aynı IconButton kalıbı.
  // Satır-içi `fontSize: 14, lineHeight: 1` kalktı: glif boyu artık kardeşleri
  // gibi atomun md rung'undan (üçü aynı boyda).
  return (
    <IconButton variant="ghost" size="md" className="theme-toggle" onClick={cycle}
      aria-label={tip}
      tooltip={tip}
      icon={GLYPH[density]} />
  );
}

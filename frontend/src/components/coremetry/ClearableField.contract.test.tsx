// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { ClearableField } from './ClearableField';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); document.body.innerHTML = ''; });

function Harness({ initial, onClear }: { initial: string; onClear: () => void }) {
  const [v, setV] = useState(initial);
  return (
    <ClearableField label="Ekip" value={v} onClear={() => { onClear(); setV(''); }}>
      <select value={v} onChange={e => setV(e.target.value)}><option value="">Tümü</option><option value="odeme">odeme</option></select>
    </ClearableField>
  );
}
function mount(initial: string, onClear = vi.fn()) {
  const host = document.body.appendChild(document.createElement('div'));
  root = createRoot(host);
  act(() => root!.render(<Harness initial={initial} onClear={onClear} />));
  return { host, onClear };
}

describe('ClearableField', () => {
  it('seçili değil: × yok, ipucu yok', () => {
    const { host } = mount('');
    expect(host.querySelector('button')).toBeNull();
    expect(host.querySelector('[data-filter-set]')).toBeNull();
  });
  it('seçili: değer ipucunda, × yalnız bu süzgeci kaldırır ve odak alana döner', () => {
    const { host, onClear } = mount('odeme');
    expect(host.querySelector('[data-filter-set]')!.getAttribute('title')).toBe('Ekip: odeme');
    const x = host.querySelector('button')!;
    expect(x.getAttribute('aria-label')).toMatch(/Ekip/);
    act(() => x.click());
    expect(onClear).toHaveBeenCalledTimes(1);
    expect(host.querySelector('button')).toBeNull();
    expect(document.activeElement).toBe(host.querySelector('select'));
  });
  // Stil sözleşmesi: sadeControls.css bu iki kancayı okur (sadeShell.pin); vurgu rengi kapta çözülür,
  // ikincil düğmenin saydam --accent-bg'si onu ezmez; telefonda alan satırı doldurur.
  it('stil kancaları: data-clearable, icon-xs ×, kaptaki vurgu rengi, telefonda tam genişlik', () => {
    const { host } = mount('odeme');
    const box = host.querySelector('[data-clearable]')!;
    expect(box.querySelector(':scope > button')!.getAttribute('data-size')).toBe('icon-xs');
    expect(box.className).toContain('[--set-bg:var(--accent-bg)]');
    expect(box.className).toContain('max-sm:[&>:first-child]:w-full');
  });
});

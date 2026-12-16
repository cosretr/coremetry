// @vitest-environment jsdom
//
// ColumnsMenu — "Kolonlar ▾" (liste şablonu FAZ 3, mockup K4): kolon listesi,
// kimlik kilitli, işaret kaldırma/koyma yazımı, "sığmadı → Göster: X", tetikte +N,
// sıfırla; TR / EN metin.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { ColumnsMenu } from './ColumnsMenu';
import { setUserLang } from '@/lib/i18n';
import type { ColumnsMenuSource } from '@/lib/columnsMenu';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const src = (over: Partial<ColumnsMenuSource> = {}): ColumnsMenuSource => ({
  visibleColumns: [{ id: 'name', label: 'Service' }, { id: 'spans', label: 'Spans' }, { id: 'apdex', label: 'Apdex' }],
  userHidden: new Set(['spans']), fitHidden: new Set(['apdex']), forcedShown: new Set(), colWidths: {},
  setColumnHidden: vi.fn(), setColumnShown: vi.fn(), resetLayout: vi.fn(),
  ...over,
});
async function open(s: ColumnsMenuSource) {
  host = document.createElement('div');
  document.body.appendChild(host);
  act(() => {
    root = createRoot(host!);
    // Tetik sayfanındır; burada düz bir düğme (test).
    root.render(<ColumnsMenu source={s}>{n => <button type="button">{`Cols${n ? ` +${n}` : ''}`}</button>}</ColumnsMenu>);
  });
  const trigger = host.querySelector('button')!;
  await act(async () => { trigger.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })); });
  return trigger;
}
const items = (role: string) => [...document.querySelectorAll(`[role="${role}"]`)] as HTMLElement[];

beforeEach(() => { localStorage.clear(); });
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; setUserLang(null); });

describe('ColumnsMenu', () => {
  it('tetikte +N yalnız sığmayan; satırlar, kimlik kilitli, işaret yazımı', async () => {
    const s = src();
    const trigger = await open(s);
    expect(trigger.textContent).toBe('Cols +1');
    const rows = items('menuitemcheckbox');
    expect(rows.map(r => r.textContent)).toEqual(['Serviceidentity · always shown', 'Spans', 'Apdex']);
    expect(rows[0].getAttribute('aria-disabled')).toBe('true');
    expect(rows.map(r => r.getAttribute('aria-checked'))).toEqual(['true', 'false', 'true']);
    await act(async () => { rows[1].click(); });
    expect(s.setColumnHidden).toHaveBeenCalledWith('spans', false);
    await act(async () => { items('menuitemcheckbox')[2].click(); });
    expect(s.setColumnHidden).toHaveBeenCalledWith('apdex', true);
  });

  it('"Didn\'t fit at this width → Show: X" ve sıfırla', async () => {
    const s = src();
    await open(s);
    expect(document.body.textContent).toContain("Didn't fit at this width");
    const show = items('menuitem').find(i => i.textContent === 'Show: Apdex')!;
    await act(async () => { show.click(); });
    expect(s.setColumnShown).toHaveBeenCalledWith('apdex', true);
  });

  it('sıfırla kayıtlı bir şey yokken devre dışı, varken çağırır', async () => {
    const s = src();
    await open(s);
    const reset = items('menuitem').find(i => i.textContent === 'Reset columns')!;
    expect(reset.getAttribute('aria-disabled')).toBeNull();
    await act(async () => { reset.click(); });
    expect(s.resetLayout).toHaveBeenCalled();
  });

  it('TR metinler', async () => {
    setUserLang('tr');
    await act(async () => { await new Promise(r => setTimeout(r, 50)); });
    await open(src({ userHidden: new Set() }));
    expect(document.body.textContent).toContain('kimlik · hep görünür');
    expect(document.body.textContent).toContain('Bu genişlikte sığmadı');
    expect(document.body.textContent).toContain('Göster: Apdex');
    expect(document.body.textContent).toContain('Kolonları sıfırla');
    const reset = items('menuitem').find(i => i.textContent === 'Kolonları sıfırla')!;
    expect(reset.getAttribute('aria-disabled')).toBe('true');
  });
});

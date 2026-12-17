// @vitest-environment jsdom
//
// FilterChipParts — filtre çubuğu FAZ 3. Üç parça gerçek düğme; × onRemove;
// değer parçası: açıkken çip DEĞİŞMEZ (taslak), dışarı tık uygular (FAZ 1),
// Esc atar (karar 9); işleç menüsü alanın türüne göre süzülür (karar 6 / 7);
// ham çipte yalnız Kopyala / Kaldır.
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { useShortcuts } from '@/lib/keyboard';
import { __resetEscLayers } from '@/lib/escLayer';
import { createRoot, type Root } from 'react-dom/client';
import { fieldType, opsForField, type FilterPartChip } from '@/lib/filterChipExpr';
import { FilterChipParts, isChipDeleteKey, type FilterChipPartsProps } from './FilterChipParts';
import type { FilterFieldSource } from './fbParts';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement | null = null; let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); host?.remove(); root = null; host = null; document.body.innerHTML = ''; __resetEscLayers(); });

const SOURCE: FilterFieldSource = {
  fields: [{ key: 'http.method', count: 10 }, { key: 'kind', count: 5 }],
  opsFor: opsForField,
  typeOf: fieldType,
  suggest: () => Promise.resolve([{ value: 'GET', count: 3 }, { value: 'POST', count: 2 }, { value: 'PUT', count: 1 }]),
};

function mount(chip: FilterPartChip, extra: Partial<FilterChipPartsProps> = {}) {
  const onChange = vi.fn(); const onRemove = vi.fn(); const onCopy = vi.fn();
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  const outside = document.createElement('button'); outside.textContent = 'outside'; document.body.appendChild(outside);
  act(() => root!.render(<><KeyboardHost /><FilterChipParts chip={chip} source={SOURCE} onChange={onChange} onRemove={onRemove} onCopy={onCopy} {...extra} /></>));
  return { onChange, onRemove, onCopy, outside };
}
const settle = (ms = 260) => act(async () => { await new Promise(r => setTimeout(r, ms)); });
const part = (p: string) => host!.querySelector(`[data-part="${p}"]`) as HTMLElement;
const keyOn = (el: Element, k: string) => act(() => { el.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true })); });
const items = () => [...document.querySelectorAll('[cmdk-item]')] as HTMLElement[];
// Gerçek tık sırası: Radix sol tuşta kapatmayı pointerdown'dan sonraki click'e erteler.
const pointerOutside = (el: HTMLElement) => {
  act(() => { el.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })); });
  act(() => { el.click(); });
};
function KeyboardHost() { useShortcuts([]); return null; } // keyboard.ts Esc dinleyicisi (uygulamada AppShell kurar)

describe('FilterChipParts', () => {
  it('üç parça gerçek düğme; çipte görünen tek eylem ×', () => {
    const { onRemove } = mount({ key: 'http.method', op: '=', value: 'GET' });
    for (const p of ['key', 'op', 'value', 'x']) expect(part(p).tagName).toBe('BUTTON');
    expect(part('op').textContent).toBe('=');
    expect(part('x').getAttribute('aria-label')).toBe('Remove: http.method equals GET');
    act(() => part('x').click());
    expect(onRemove).toHaveBeenCalledTimes(1);
  });

  it('değer listesi: seçim taslakta (çip değişmez); dışarı tık uygular, ikinci değer → in', async () => {
    const { onChange, outside } = mount({ key: 'http.method', op: '=', value: 'GET' });
    act(() => part('value').click());
    await settle();
    expect(document.querySelector('[role="dialog"]')).not.toBeNull();
    act(() => items().find(i => i.textContent?.includes('POST'))!.click());
    act(() => items().find(i => i.textContent?.includes('PUT'))!.click());
    expect(onChange).not.toHaveBeenCalled();
    pointerOutside(outside);
    await settle(20);
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenLastCalledWith({ key: 'http.method', op: 'in', values: ['GET', 'POST', 'PUT'] });
  });

  it('Esc taslağı atar (karar 9)', async () => {
    const { onChange } = mount({ key: 'http.method', op: '=', value: 'GET' });
    act(() => part('value').click());
    await settle();
    act(() => items().find(i => i.textContent?.includes('POST'))!.click());
    keyOn(document.querySelector('[cmdk-input]')!, 'Escape');
    await settle(20);
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(onChange).not.toHaveBeenCalled();
  });

  it('tek değere inen IN "=" olur (karar 8); boşaltılan liste çipi kaldırır', async () => {
    const { onChange, onRemove, outside } = mount({ key: 'http.method', op: 'in', values: ['GET', 'POST'] });
    act(() => part('value').click());
    await settle();
    act(() => items().find(i => i.textContent?.includes('POST'))!.click());
    pointerOutside(outside);
    await settle(20);
    expect(onChange).toHaveBeenLastCalledWith({ key: 'http.method', op: '=', value: 'GET' });
    act(() => part('value').click());
    await settle();
    const clear = [...document.querySelectorAll('button')].find(b => b.textContent === 'Clear')!;
    act(() => clear.click());
    act(() => ([...document.querySelectorAll('button')].find(b => b.textContent === 'Done')!).click());
    expect(onRemove).toHaveBeenCalledTimes(1);
  });

  it('işleç menüsü alanın türüne göre: küme alanında içerir / en az / var yok', async () => {
    mount({ key: 'kind', op: '=', value: 'server' });
    keyOn(part('op'), 'Enter');
    await settle(20);
    const radios = [...document.querySelectorAll('[role="menuitemradio"]')].map(r => r.textContent);
    expect(radios.map(r => r?.replace(/[=≠]$/, ''))).toEqual(['equals', 'not equal', 'is one of', 'is none of']);
  });

  it('işleç menüsü: tersi seçilince çip yazılır', async () => {
    const { onChange } = mount({ key: 'http.method', op: '=', value: 'GET' });
    keyOn(part('op'), 'Enter');
    await settle(20);
    const ne = [...document.querySelectorAll('[role="menuitemradio"]')].find(r => r.textContent?.startsWith('not equal')) as HTMLElement;
    act(() => ne.click());
    expect(onChange).toHaveBeenLastCalledWith({ key: 'http.method', op: '!=', value: 'GET' });
  });

  it('alan menüsü: Tersine çevir, Devre dışı, Kopyala, Kaldır', async () => {
    const { onChange, onCopy, onRemove } = mount({ key: 'http.method', op: '=', value: 'GET' });
    const menuItem = (t: string) => [...document.querySelectorAll('[role^="menuitem"]')].find(r => r.textContent?.includes(t)) as HTMLElement;
    keyOn(part('key'), 'Enter');
    await settle(20);
    expect([...document.querySelectorAll('[role^="menuitem"]')].map(r => r.textContent?.replace(/[≠=]/g, ''))).toEqual(
      ['Edit values', 'Change field…', 'Negate', 'Copy', 'Disable', 'Remove']);
    act(() => menuItem('Negate').click());
    expect(onChange).toHaveBeenLastCalledWith({ key: 'http.method', op: '!=', value: 'GET' });
    keyOn(part('key'), 'Enter'); await settle(20);
    act(() => menuItem('Disable').click());
    expect(onChange).toHaveBeenLastCalledWith({ key: 'http.method', op: '=', value: 'GET', disabled: true });
    keyOn(part('key'), 'Enter'); await settle(20);
    act(() => menuItem('Copy').click());
    expect(onCopy).toHaveBeenCalledTimes(1);
    keyOn(part('key'), 'Enter'); await settle(20);
    act(() => menuItem('Remove').click());
    expect(onRemove).toHaveBeenCalledTimes(1);
  });

  it('aralık (≥) ters çevrilmez — menü öğesi pasif', async () => {
    mount({ key: 'http.status_code', op: '>=', value: '500' });
    keyOn(part('key'), 'Enter');
    await settle(20);
    const neg = [...document.querySelectorAll('[role="menuitem"]')].find(r => r.textContent?.includes('Negate'))!;
    expect(neg.getAttribute('aria-disabled')).toBe('true');
  });

  it('ham çip: işleç ve değer metin, menüde yalnız Kopyala / Kaldır; görünen ad eşlemesi', async () => {
    mount({ key: 'duration_ms', op: '=' }, { raw: { opText: '>', valueText: '500', reason: 'not in model' } });
    expect(part('op').tagName).toBe('SPAN');
    expect(part('op').textContent).toBe('>');
    expect(part('value').textContent).toBe('500');
    expect(host!.querySelector('[data-raw="true"]')!.getAttribute('title')).toContain('not in model');
    keyOn(part('key'), 'Enter');
    await settle(20);
    expect([...document.querySelectorAll('[role^="menuitem"]')].map(r => r.textContent)).toEqual(['Copy', 'Remove']);
  });

  it('görünen ad: statement #… (title ham değeri taşır)', () => {
    mount({ key: 'db_stmt_hash', op: '=', value: '12345678901234567890' },
      { display: { key: 'statement', value: '#12345678' }, title: 'db_stmt_hash = 12345678901234567890' });
    expect(part('key').textContent).toBe('statement');
    expect(part('value').textContent).toBe('#12345678');
    expect(host!.querySelector('[role="group"]')!.getAttribute('title')).toContain('12345678901234567890');
  });

  it('odaktaki çipte Backspace / Delete kaldırır; çip içindeki girişte ve portal katmanında tetiklenmez', async () => {
    const { onRemove } = mount({ key: 'http.method', op: '=', value: 'GET' });
    keyOn(part('x'), 'Backspace');
    expect(onRemove).toHaveBeenCalledTimes(1);
    keyOn(part('key'), 'Delete');
    expect(onRemove).toHaveBeenCalledTimes(2);
    keyOn(part('key'), 'Backspace');
    expect(onRemove).toHaveBeenCalledTimes(3);
    // değer parçası açılır (portal): içindeki arama kutusunda Backspace yazıdır
    act(() => part('value').click());
    await settle();
    const input = document.querySelector('[cmdk-input]') as HTMLInputElement;
    expect(input).toBeTruthy();
    keyOn(input, 'Backspace');
    expect(onRemove).toHaveBeenCalledTimes(3);
  });
});

describe('isChipDeleteKey', () => {
  const root = document.createElement('span');
  const inp = document.createElement('input');
  const b = document.createElement('button');
  root.append(inp, b);
  const ev = (key: string, target: Element, extra = {}) => ({ key, target, currentTarget: root, ...extra });
  it('yalnız çipin kendi DOM\'unda, yazı alanı dışında, değiştiricisiz', () => {
    expect(isChipDeleteKey(ev('Backspace', b))).toBe(true);
    expect(isChipDeleteKey(ev('Delete', b))).toBe(true);
    expect(isChipDeleteKey(ev('Backspace', inp))).toBe(false);
    expect(isChipDeleteKey(ev('Backspace', document.createElement('button')))).toBe(false);
    expect(isChipDeleteKey(ev('Backspace', b, { metaKey: true }))).toBe(false);
    expect(isChipDeleteKey(ev('x', b))).toBe(false);
  });
});


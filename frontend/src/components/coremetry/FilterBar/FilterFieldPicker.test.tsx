// @vitest-environment jsdom
//
// FilterFieldPicker — filtre çubuğu FAZ 3. Karar 3: alan adımında Enter ve
// Tab İLK eşleşmeye tamamlar (http → http.route); listede olmayan ad için
// "“q” alanıyla devam" son öğe. Satır içi ifade (field=value) ilk öğe; > / <
// kayıpsız çevrilirse "şuna çevrildi", çevrilemezse role=alert ve öğe yok.
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { fieldType, parseExpression } from '@/lib/filterChipExpr';
import { FilterFieldPicker } from './FilterFieldPicker';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement | null = null; let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); host?.remove(); root = null; host = null; document.body.innerHTML = ''; });

const FIELDS = [
  { key: 'http.route', count: 900 }, { key: 'http.method', count: 500 }, { key: 'db.system', count: 20 },
  { key: 'resource.k8s.namespace.name', count: 800 },
];
function mount() {
  const onPick = vi.fn(); const onExpression = vi.fn(); const onActive = vi.fn();
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => root!.render(<FilterFieldPicker fields={FIELDS} commonKeys={['http.method']} typeOf={fieldType}
    parse={parseExpression} onPick={onPick} onExpression={onExpression} onActive={onActive} />));
  return { onPick, onExpression, onActive };
}
const input = () => document.querySelector('[cmdk-input]') as HTMLInputElement;
const key = (k: string) => act(() => { input().dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true })); });
async function type(v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => { set.call(input(), v); input().dispatchEvent(new Event('input', { bubbles: true })); });
  await act(async () => { await new Promise(r => setTimeout(r, 10)); });
}
const headings = () => [...document.querySelectorAll('[cmdk-group-heading]')].map(h => h.textContent);

describe('FilterFieldPicker', () => {
  it('gruplar: Sık kullanılan / Span / Kaynak; sayım ve tür etiketi', () => {
    const { onActive } = mount();
    expect(onActive).toHaveBeenCalledWith(true);
    expect(headings()).toEqual(['Common', 'Span attributes', 'Resource attributes']);
    expect(document.body.textContent).toContain('900 spans');
    expect(document.body.textContent).toContain('text');
  });

  it('karar 3: Enter ilk eşleşmeye tamamlar (http → http.route)', async () => {
    const { onPick } = mount();
    await type('http');
    key('Enter');
    expect(onPick).toHaveBeenLastCalledWith('http.route');
  });

  it('karar 3: Tab de ilk eşleşmeye tamamlar', async () => {
    const { onPick } = mount();
    await type('db');
    key('Tab');
    expect(onPick).toHaveBeenLastCalledWith('db.system');
  });

  it('listede olmayan ad: "“q” alanıyla devam" son öğe ve Enter onu seçer', async () => {
    const { onPick } = mount();
    await type('custom.attr');
    const last = [...document.querySelectorAll('[cmdk-item]')].at(-1)!;
    expect(last.textContent).toContain('Continue with field “custom.attr”');
    key('Enter');
    expect(onPick).toHaveBeenLastCalledWith('custom.attr');
  });

  it('satır içi ifade ilk öğe; Enter çipi kurar', async () => {
    const { onExpression, onPick } = mount();
    await type('http.status_code=500');
    expect(headings()[0]).toBe('Expression');
    key('Enter');
    expect(onExpression).toHaveBeenLastCalledWith({ key: 'http.status_code', op: '=', value: '500' });
    expect(onPick).not.toHaveBeenCalled();
  });

  it('> kayıpsız çevrilirse "şuna çevrildi" satırı', async () => {
    const { onExpression } = mount();
    await type('http.status_code > 499');
    expect(document.body.textContent).toContain('converted to: http.status_code ≥ 500');
    key('Enter');
    expect(onExpression).toHaveBeenLastCalledWith({ key: 'http.status_code', op: '>=', value: '500' });
  });

  it('çevrilemeyen > : role=alert hata, öğe yok, Enter hiçbir şey eklemez (karar 7)', async () => {
    const { onExpression, onPick } = mount();
    await type('duration_ms > 500');
    expect(document.querySelector('[role="alert"]')!.textContent).toContain('cannot be converted losslessly');
    expect(document.querySelectorAll('[cmdk-item]').length).toBe(0);
    key('Enter');
    expect(onExpression).not.toHaveBeenCalled();
    expect(onPick).not.toHaveBeenCalled();
  });
});

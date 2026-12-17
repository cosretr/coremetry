// @vitest-environment jsdom
//
// FilterValuePicker — filtre çubuğu FAZ 3. FAZ 1'in dört hatası (öneriler eski
// değere göre süzülmez; Enter yalnız okla seçileni, ok yoksa yazılanı; IN
// seçimi listeye ekler; dışarı tık uygular → FilterChipParts testinde) ve
// operatör kararları 1 (fare seçim değil), 2 (boş kutuda Enter hiçbir şey),
// 8 (= ↔ şunlardan biri) bu dosyada çivili.
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { opsForField } from '@/lib/filterChipExpr';
import { FilterValuePicker } from './FilterValuePicker';
import type { ValueDraft, ValueOption } from './fbParts';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement | null = null; let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); host?.remove(); root = null; host = null; document.body.innerHTML = ''; });

const ROWS: ValueOption[] = [{ value: 'GET', count: 30 }, { value: 'POST', count: 12 }, { value: 'PUT', count: 3 }];

function mount(initial: ValueDraft, suggest = vi.fn((_q: string) => Promise.resolve(ROWS))) {
  const onChange = vi.fn();
  const onDone = vi.fn();
  function H() {
    const [d, setD] = useState(initial);
    return <FilterValuePicker field="http.method" draft={d} opGroups={opsForField('http.method', d.op)}
      suggest={(q) => suggest(q)} onChange={x => { setD(x); onChange(x); }} onDone={onDone} />;
  }
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => root!.render(<H />));
  return { onChange, onDone, suggest };
}
const settle = (ms = 260) => act(async () => { await new Promise(r => setTimeout(r, ms)); });
const input = () => document.querySelector('[cmdk-input]') as HTMLInputElement;
const items = () => [...document.querySelectorAll('[cmdk-item]')] as HTMLElement[];
const key = (k: string, init: KeyboardEventInit = {}) => act(() => { input().dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true, ...init })); });
async function type(v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => { set.call(input(), v); input().dispatchEvent(new Event('input', { bubbles: true })); });
}
const opButton = () => document.querySelector('button[aria-haspopup="menu"]') as HTMLButtonElement;

describe('FilterValuePicker — FAZ 1 hataları', () => {
  it('açılışta öneriler eski değere göre SÜZÜLMEZ (arama boş)', async () => {
    const { suggest } = mount({ op: '=', values: ['GET'] });
    await settle();
    expect(input().value).toBe('');
    expect(suggest).toHaveBeenCalledWith('');
    expect(suggest).not.toHaveBeenCalledWith('GET');
    expect(items().map(i => i.textContent)).toEqual(expect.arrayContaining([expect.stringContaining('POST')]));
  });

  it('değer seçmek (üst bileşen yeniden çizilir) öneriyi YENİDEN istemez; yazmak ister', async () => {
    const { suggest, onChange } = mount({ op: 'in', values: ['GET'] });
    await settle();
    expect(suggest).toHaveBeenCalledTimes(1);
    act(() => items().find(i => i.textContent?.includes('POST'))!.click());
    expect(onChange).toHaveBeenLastCalledWith({ op: 'in', values: ['GET', 'POST'] });
    await settle();
    expect(suggest).toHaveBeenCalledTimes(1);
    await type('PU');
    await settle();
    expect(suggest).toHaveBeenCalledTimes(2);
    expect(suggest).toHaveBeenLastCalledWith('PU');
  });

  it('Enter: ok kullanılmadıysa YAZILAN eklenir (ilk öneri değil)', async () => {
    const { onChange, onDone } = mount({ op: '=', values: [] });
    await settle();
    await type('PATCH');
    key('Enter');
    expect(onChange).toHaveBeenLastCalledWith({ op: '=', values: ['PATCH'] });
    expect(onDone).not.toHaveBeenCalled();
    expect(input().value).toBe('');
  });

  it('Enter: okla seçilen uygulanır (ilk ok ilk öğeyi gösterir)', async () => {
    const { onChange } = mount({ op: '=', values: [] });
    await settle();
    key('ArrowDown');
    key('Enter');
    expect(onChange).toHaveBeenLastCalledWith({ op: '=', values: ['GET'] });
  });

  it('IN: seçim listeye EKLER; ikinci değerde = → şunlardan biri, tek değere inince geri (karar 8)', async () => {
    const { onChange } = mount({ op: '=', values: ['GET'] });
    await settle();
    act(() => items().find(i => i.textContent?.includes('POST'))!.click());
    expect(onChange).toHaveBeenLastCalledWith({ op: '=', values: ['GET', 'POST'] });
    expect(opButton().getAttribute('aria-label')).toBe('Operator: is one of');
    act(() => items().find(i => i.textContent?.includes('GET'))!.click());
    expect(onChange).toHaveBeenLastCalledWith({ op: '=', values: ['POST'] });
    expect(opButton().getAttribute('aria-label')).toBe('Operator: equals');
  });
});

describe('FilterValuePicker — kararlar', () => {
  it('karar 2: kutu boşken Enter hiçbir şey yapmaz, liste açık kalır', async () => {
    const { onChange, onDone } = mount({ op: '=', values: ['GET'] });
    await settle();
    key('Enter');
    expect(onChange).not.toHaveBeenCalled();
    expect(onDone).not.toHaveBeenCalled();
    expect(items().length).toBeGreaterThan(0);
  });

  it('karar 1: fareyle üzerine gelmek seçim değil; Enter yazılanı uygular', async () => {
    const { onChange } = mount({ op: '=', values: [] });
    await settle();
    const put = items().find(i => i.textContent?.includes('PUT'))!;
    act(() => { put.dispatchEvent(new MouseEvent('pointermove', { bubbles: true })); });
    expect(put.getAttribute('data-selected')).toBe('false');
    await type('X1');
    key('Enter');
    expect(onChange).toHaveBeenLastCalledWith({ op: '=', values: ['X1'] });
  });

  it('virgüllü yazım bugünkü gibi bölünür', async () => {
    const { onChange } = mount({ op: '=', values: [] });
    await settle();
    await type('A, B');
    key('Enter');
    expect(onChange).toHaveBeenLastCalledWith({ op: '=', values: ['A', 'B'] });
  });

  it('⌘Enter / Ctrl+Enter taslağı bitirir (çubuk Ara\'yı çalıştırır)', async () => {
    const { onDone } = mount({ op: '=', values: ['GET', 'POST'] });
    await settle();
    key('Enter', { metaKey: true });
    expect(onDone).toHaveBeenLastCalledWith({ op: '=', values: ['GET', 'POST'] });
    key('Enter', { ctrlKey: true });
    expect(onDone).toHaveBeenCalledTimes(2);
  });

  it('Tamam taslağı bitirir; Temizle boşaltır', async () => {
    const { onDone, onChange } = mount({ op: '!=', values: ['GET'] });
    await settle();
    const btn = (t: string) => [...document.querySelectorAll('button')].find(b => b.textContent === t)!;
    act(() => btn('Clear').click());
    expect(onChange).toHaveBeenLastCalledWith({ op: '!=', values: [] });
    act(() => btn('Done').click());
    expect(onDone).toHaveBeenLastCalledWith({ op: '!=', values: [] });
  });

  it('işleç listesi: var / yok seçimi taslağı hemen bitirir; tek değerli işleçte tek kutu', async () => {
    const { onDone, onChange } = mount({ op: '=', values: ['GET', 'POST'] });
    await settle();
    act(() => opButton().click());
    const radios = [...document.querySelectorAll('[role="menuitemradio"]')] as HTMLElement[];
    expect(radios.map(r => r.textContent?.replace('✓', ''))).toEqual(
      ['equals', 'not equal', 'is one of', 'is none of', 'contains', 'does not contain', 'exists', 'does not exist']);
    act(() => radios.find(r => r.textContent?.includes('contains') && !r.textContent.includes('not'))!.click());
    expect(onChange).toHaveBeenLastCalledWith({ op: '~', values: ['GET'] });
    expect(document.querySelector('[cmdk-input]')).toBeNull();
    const single = document.querySelector('form input') as HTMLInputElement;
    expect(single.value).toBe('GET');
    act(() => opButton().click());
    act(() => ([...document.querySelectorAll('[role="menuitemradio"]')] as HTMLElement[]).find(r => r.textContent?.endsWith('exists') && !r.textContent.includes('not'))!.click());
    expect(onDone).toHaveBeenLastCalledWith({ op: 'exists', values: [] });
  });
});

// @vitest-environment jsdom
//
// FilterQueryBox.edit.test.tsx — Traces filtre çubuğu FAZ 1 (çip düzenleme
// hataları, operatör tarifi). Her `it` bir hatanın kırmızı testi:
//   1 · çip DEĞERİ düzenlenirken öneriler eski değere göre süzülmez;
//   2 · okla vurgulanan öneri Enter ile uygulanır, ok yoksa yazılan metin;
//   3 · IN / NOT IN düzenlerken listeden seçmek önceki değerleri silmez;
//   4 · dışarı tık geçerli değişikliği uygular, yalnız Esc vazgeçer.
// Desen FilterQueryBox.contract.test.tsx ile aynı (react-dom + act, ağ mock).
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router';

const { attributeValues } = vi.hoisted(() => ({ attributeValues: vi.fn() }));
vi.mock('@/lib/api', () => ({
  api: {
    attributeValues: (...a: unknown[]) => attributeValues(...a),
    metricAttrKeys: vi.fn(async () => []),
    metricLabels: vi.fn(async () => []),
  },
}));
vi.mock('@/lib/useAttributeKeys', () => ({
  useAttributeKeys: () => ({ keys: ['http.route', 'http.method', 'channel_code', 'kind'], observed: [] }),
}));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));

import { FilterQueryBox } from './FilterQueryBox';
import { topEscLayer } from '@/lib/escLayer';
import type { FilterExpr } from '@/lib/types';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement | null = null;
let root: Root | null = null;
function render(node: ReactNode): HTMLElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(<MemoryRouter>{node}</MemoryRouter>); });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  attributeValues.mockReset();
});

function setInput(el: HTMLInputElement, text: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  setter.call(el, text);
  el.dispatchEvent(new Event('input', { bubbles: true }));
}
const key = (el: HTMLElement, k: string) => el.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
const mouseDown = (el: Element) => {
  const ev = new MouseEvent('mousedown', { bubbles: true, cancelable: true });
  el.dispatchEvent(ev);
  return ev;
};
/** Değer önerisi 200 ms gecikmeli; sözler çözülsün. */
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 250)); });
const names = (el: HTMLElement) => Array.from(el.querySelectorAll('.fq-opt .name')).map(n => n.textContent);
const editor = (el: HTMLElement) => el.querySelector('input.fq-edit') as HTMLInputElement;
const clickValue = (el: HTMLElement, i: number) => act(() => { (el.querySelectorAll('.fq-chip .fq-v')[i] as HTMLElement).click(); });
const lastQ = () => attributeValues.mock.lastCall?.[3];

const ROWS = [{ value: 'ATM', count: 40 }, { value: 'BRANCH', count: 20 }];

describe('FilterQueryBox — çip düzenleme (FAZ 1)', () => {
  it('1 · değer düzenlenirken öneriler eski değere göre süzülmez; yazınca süzülür', async () => {
    attributeValues.mockImplementation(async () => []);
    const el = render(<FilterQueryBox value={[{ k: 'kind', op: '=', v: ['server'] }]} onChange={vi.fn()}
      suggestedValues={{ kind: ['server', 'client', 'internal'] }} />);
    clickValue(el, 0);
    await settle();
    expect(editor(el).value).toBe('server');
    expect(names(el)).toEqual(['server', 'client', 'internal']);
    expect(lastQ()).toBeUndefined();
    act(() => { setInput(editor(el), 'cl'); });
    await settle();
    expect(names(el)).toEqual(['client']);
    expect(lastQ()).toBe('cl');
  });

  it('2 · okla vurgulanan öneri Enter ile uygulanır; ok yoksa vurgu yok, yazılan metin uygulanır', async () => {
    attributeValues.mockImplementation(async () => ROWS);
    const onChange = vi.fn();
    const el = render(<FilterQueryBox value={[{ k: 'channel_code', op: '=', v: ['WEB'] }]} onChange={onChange} />);
    clickValue(el, 0);
    await settle();
    act(() => { key(editor(el), 'ArrowDown'); });
    const sel = el.querySelector('.fq-opt.sel .name')?.textContent;
    expect(['ATM', 'BRANCH']).toContain(sel);
    act(() => { key(editor(el), 'Enter'); });
    expect(onChange).toHaveBeenLastCalledWith([{ k: 'channel_code', op: '=', v: [sel] }]);

    clickValue(el, 0);
    act(() => { setInput(editor(el), 'MOB'); });
    await settle();
    expect(names(el)).toEqual(['ATM', 'BRANCH']);
    expect(el.querySelector('.fq-opt.sel')).toBeNull();
    expect(editor(el).getAttribute('aria-activedescendant')).toBeNull();
    act(() => { key(editor(el), 'Enter'); });
    expect(onChange).toHaveBeenLastCalledWith([{ k: 'channel_code', op: '=', v: ['MOB'] }]);
  });

  it.each(['IN', 'NOT IN'] as const)('3 · %s düzenlerken listeden fareyle seçmek önceki değerleri korur', async (op) => {
    attributeValues.mockImplementation(async () => ROWS);
    const onChange = vi.fn();
    const el = render(<FilterQueryBox value={[{ k: 'channel_code', op, v: ['MOBILE', 'WEB'] }]} onChange={onChange} />);
    clickValue(el, 0);
    await settle();
    const opt = Array.from(el.querySelectorAll('.fq-opt')).find(o => o.querySelector('.name')?.textContent === 'BRANCH')!;
    act(() => { mouseDown(opt); });
    expect(onChange).toHaveBeenLastCalledWith([{ k: 'channel_code', op, v: ['MOBILE', 'WEB', 'BRANCH'] }]);
  });

  it('3 · IN: ok + Enter ve Tab seçimi listeye ekler; arama yazılan SON parçayla', async () => {
    attributeValues.mockImplementation(async () => ROWS);
    const onChange = vi.fn();
    const el = render(<FilterQueryBox value={[{ k: 'channel_code', op: 'IN', v: ['MOBILE', 'WEB'] }]} onChange={onChange} />);
    clickValue(el, 0);
    await settle();
    act(() => { key(editor(el), 'ArrowDown'); });
    act(() => { key(editor(el), 'Enter'); });
    expect(onChange).toHaveBeenLastCalledWith([{ k: 'channel_code', op: 'IN', v: ['MOBILE', 'WEB', 'ATM'] }]);

    clickValue(el, 0);
    act(() => { setInput(editor(el), 'MOBILE, WEB, BR'); });
    await settle();
    expect(lastQ()).toBe('BR');
    act(() => { key(editor(el), 'Tab'); });
    expect(editor(el).value).toBe('MOBILE, WEB, ATM');
    act(() => { key(editor(el), 'Enter'); });
    expect(onChange).toHaveBeenLastCalledWith([{ k: 'channel_code', op: 'IN', v: ['MOBILE', 'WEB', 'ATM'] }]);
  });

  it('4 · dışarı tık geçerli değişikliği uygular; dokunulmamış düzenleme ve Esc onChange üretmez', () => {
    const two: FilterExpr[] = [
      { k: 'http.route', op: '=', v: ['/a'] },
      { k: 'channel_code', op: 'IN', v: ['MOBILE', 'WEB'] },
    ];
    const onChange = vi.fn();
    const el = render(<FilterQueryBox value={two} onChange={onChange} />);
    const blurEditor = () => act(() => { editor(el).blur(); });

    clickValue(el, 0);
    expect(document.activeElement).toBe(editor(el));
    act(() => { setInput(editor(el), '/b'); });
    blurEditor();
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenLastCalledWith([{ k: 'http.route', op: '=', v: ['/b'] }, two[1]]);
    expect(editor(el)).toBeNull();
    expect(document.activeElement).not.toBe(el.querySelector('input.fq-input'));

    act(() => { (el.querySelectorAll('.fq-chip .fq-k')[1] as HTMLElement).click(); });
    act(() => { setInput(editor(el), 'http.method'); });
    blurEditor();
    expect(onChange).toHaveBeenLastCalledWith([two[0], { k: 'http.method', op: 'IN', v: ['MOBILE', 'WEB'] }]);

    clickValue(el, 1);
    act(() => { setInput(editor(el), 'MOBILE, ATM'); });
    blurEditor();
    expect(onChange).toHaveBeenLastCalledWith([two[0], { k: 'channel_code', op: 'IN', v: ['MOBILE', 'ATM'] }]);

    onChange.mockClear();
    clickValue(el, 0);
    // Öneri kutusunun içine tık odağı çalmaz (dışarı sayılmaz).
    expect(mouseDown(el.querySelector('.fq-pop .fq-steps')!).defaultPrevented).toBe(true);
    blurEditor();
    expect(editor(el)).toBeNull();
    clickValue(el, 0);
    act(() => { setInput(editor(el), ''); });
    blurEditor();
    // IN → "=": değer adımı liste metniyle açılır; dokunulmadan dışarı tık listeyi tek değer yazmaz.
    act(() => { (el.querySelectorAll('.fq-chip .fq-o')[1] as HTMLElement).click(); });
    act(() => { mouseDown(Array.from(el.querySelectorAll('.fq-ops [role="option"]')).find(o => o.getAttribute('title') === '=')!); });
    expect(editor(el).value).toBe('MOBILE, WEB');
    blurEditor();
    expect(editor(el)).toBeNull();
    clickValue(el, 0);
    act(() => { setInput(editor(el), '/x'); });
    act(() => { topEscLayer()?.(); });
    expect(editor(el)).toBeNull();
    expect(onChange).not.toHaveBeenCalled();
  });
});

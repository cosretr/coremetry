// @vitest-environment jsdom
//
// FilterSlot ailesi — filtre çubuğu FAZ 3. Yuva tetiği data-* özniteliklerini
// taşır (tur çapası, `/` hedefi); × yalnız değer varken; tek seçimli liste
// seçimde kapanır, Enter yalnız okla seçileni, ok yoksa yazılanı uygular,
// kutu boşken hiçbir şey (karar 1 / 2); süre formu Enter = Tamam; toggle
// aria-pressed.
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { FilterRangeForm, FilterSlot, FilterSlotPicker, FilterToggle, type RangeValue } from './FilterSlot';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement | null = null; let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); host?.remove(); root = null; host = null; document.body.innerHTML = ''; localStorage.clear(); });
const render = (el: React.ReactElement) => {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => root!.render(el));
};
const settle = (ms = 260) => act(async () => { await new Promise(r => setTimeout(r, ms)); });
const input = () => document.querySelector('[cmdk-input]') as HTMLInputElement;
const key = (k: string) => act(() => { input().dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true })); });
async function type(el: HTMLInputElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => { set.call(el, v); el.dispatchEvent(new Event('input', { bubbles: true })); });
}

describe('FilterSlot', () => {
  it('tetik etiket + değer ya da "tümü"; data-* tetiğe geçer; × yalnız değer varken', () => {
    const onClear = vi.fn();
    render(<FilterSlot data-tour="t-svc" data-shortcut-search label="Service" value="" open={false} onOpen={() => {}} onClose={() => {}}
      onClear={onClear} dialogLabel="Service"><div /></FilterSlot>);
    const trig = host!.querySelector('button')!;
    expect(trig.getAttribute('data-tour')).toBe('t-svc');
    expect(trig.hasAttribute('data-shortcut-search')).toBe(true);
    expect(trig.textContent).toBe('Serviceall▾');
    expect(host!.querySelectorAll('button')).toHaveLength(1);
    act(() => root!.render(<FilterSlot label="Service" value="svc-a" pending open={false} onOpen={() => {}} onClose={() => {}}
      onClear={onClear} dialogLabel="Service"><div /></FilterSlot>));
    const x = host!.querySelector('button[aria-label="Clear: Service"]') as HTMLButtonElement;
    act(() => x.click());
    expect(onClear).toHaveBeenCalledTimes(1);
    expect(host!.querySelector('[data-pending="true"]')).not.toBeNull();
  });
});

describe('FilterSlotPicker', () => {
  function mount() {
    const onPick = vi.fn(); const onTyped = vi.fn();
    const search = vi.fn((q: string) => Promise.resolve({ items: ['svc-a', 'svc-b'].filter(s => s.includes(q)), total: 5 }));
    render(<FilterSlotPicker value="" search={search} placeholder="Search services…" recentKey="test-svc"
      typedLabel={q => `Search with name “${q}”`} onPick={onPick} onTyped={onTyped} />);
    return { onPick, onTyped, search };
  }
  it('sunucu araması (asla katalog); listeden seçim onPick', async () => {
    const { onPick, search } = mount();
    await settle();
    expect(search).toHaveBeenCalledWith('');
    expect(document.body.textContent).toContain('… +3 more — refine the search');
    act(() => ([...document.querySelectorAll('[cmdk-item]')] as HTMLElement[]).find(i => i.textContent === 'svc-b')!.click());
    expect(onPick).toHaveBeenLastCalledWith('svc-b');
  });
  it('Enter: ok yoksa yazılan (joker korunur); boşken hiçbir şey; okla seçilen', async () => {
    const { onPick, onTyped } = mount();
    await settle();
    key('Enter');
    expect(onPick).not.toHaveBeenCalled();
    expect(onTyped).not.toHaveBeenCalled();
    key('ArrowDown');
    key('Enter');
    expect(onPick).toHaveBeenLastCalledWith(''); // ilk öğe "Tümü"
    await type(input(), 'svc*');
    await settle();
    key('Enter');
    expect(onTyped).toHaveBeenLastCalledWith('svc*');
  });
});

describe('FilterRangeForm / FilterToggle', () => {
  it('Enter = Tamam; hazır değer en azı yazar; Temizle ikisini boşaltır', async () => {
    const onDone = vi.fn();
    function H() {
      const [v, setV] = useState<RangeValue>({ min: '', max: '' });
      return <FilterRangeForm value={v} onChange={setV} onDone={onDone} presets={[{ label: '≥ 500 ms', min: '500' }]} />;
    }
    render(<H />);
    const [min, max] = [...host!.querySelectorAll('input')] as HTMLInputElement[];
    await type(max, '2.5s');
    act(() => (host!.querySelector('button[aria-pressed]') as HTMLButtonElement).click());
    expect(min.value).toBe('500');
    expect(max.value).toBe('2.5');
    act(() => { host!.querySelector('form')!.requestSubmit(); });
    expect(onDone).toHaveBeenLastCalledWith({ min: '500', max: '2.5' });
    act(() => ([...host!.querySelectorAll('button')].find(b => b.textContent === 'Clear')!).click());
    expect(onDone).toHaveBeenLastCalledWith({ min: '', max: '' });
  });
  it('presetCommits: hazır değer tıkı formu onaylar (yazılan en çok korunur)', async () => {
    const onDone = vi.fn();
    function H() {
      const [v, setV] = useState<RangeValue>({ min: '', max: '' });
      return <FilterRangeForm value={v} onChange={setV} onDone={onDone} presetCommits presets={[{ label: '≥ 500 ms', min: '500' }]} />;
    }
    render(<H />);
    const [, max] = [...host!.querySelectorAll('input')] as HTMLInputElement[];
    await type(max, '900');
    expect(onDone).not.toHaveBeenCalled();
    act(() => (host!.querySelector('button[aria-pressed]') as HTMLButtonElement).click());
    expect(onDone).toHaveBeenCalledTimes(1);
    expect(onDone).toHaveBeenLastCalledWith({ min: '500', max: '900' });
  });
  it('toggle aria-pressed ve onPressedChange', () => {
    const on = vi.fn();
    render(<FilterToggle label="Errors only" pressed={false} onPressedChange={on} tone="err" />);
    const b = host!.querySelector('button')!;
    expect(b.getAttribute('aria-pressed')).toBe('false');
    act(() => b.click());
    expect(on).toHaveBeenCalledWith(true);
  });
});

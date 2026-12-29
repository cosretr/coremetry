// @vitest-environment jsdom
//
// coremetry/SegmentedControl sözleşmesi — Faz 2 dilim 1 R6 (plan G8, Q-IA10).
// ui/SegmentedControl.contract.test.tsx'in (v0.10.914/924) davranış vakaları
// AYNEN: radyo grubu + aria-checked, tek Tab durağı, ←/→/Home/End seçer ve
// odağı taşır, disabled atlanır, manual kip, devre dışı seçili → ilk etkin.
// Görünüm vakaları shadcn'e çevrildi (.segmented/.active yerine data-state).
import { describe, it, expect, afterEach } from 'vitest';
import { act, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { SegmentedControl } from './SegmentedControl';

let host: HTMLDivElement | null = null;
let root: Root | null = null;
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); root = null; host = null; });

function Harness({ initial = 'b', size, activation }: { initial?: string; size?: 'sm' | 'md'; activation?: 'auto' | 'manual' }) {
  const [v, setV] = useState(initial);
  return (
    <>
      <SegmentedControl aria-label="Görünüm" value={v} onChange={setV} size={size} activation={activation} options={[
        { value: 'a', label: 'A' }, { value: 'b', label: 'B' },
        { value: 'c', label: 'C', disabled: true }, { value: 'd', label: 'D', title: 'dee' },
      ]} />
      <output>{v}</output>
    </>
  );
}
function render(size?: 'sm' | 'md', props: { initial?: string; activation?: 'auto' | 'manual' } = {}) {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(<Harness size={size} {...props} />); });
  return host;
}
const btns = (el: HTMLElement) => [...el.querySelectorAll('button')] as HTMLButtonElement[];
const key = (b: HTMLButtonElement, k: string) => act(() => { b.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true })); });

describe('SegmentedControl', () => {
  it('radyo grubu (shadcn aria-pressed DEĞİL), seçili data-state=on', () => {
    const el = render();
    const g = el.querySelector('[role="radiogroup"]')!;
    expect(g.getAttribute('data-slot')).toBe('toggle-group');
    expect(g.getAttribute('aria-label')).toBe('Görünüm');
    const b = btns(el);
    expect(b.map(x => x.getAttribute('role'))).toEqual(['radio', 'radio', 'radio', 'radio']);
    expect(b.some(x => x.hasAttribute('aria-pressed'))).toBe(false);
    expect(b[1].getAttribute('data-state')).toBe('on');
    expect(b[0].getAttribute('data-state')).toBe('off');
    expect(b[1].getAttribute('aria-checked')).toBe('true');
    expect(b[0].getAttribute('aria-checked')).toBe('false');
    expect(b.map(x => x.tabIndex)).toEqual([-1, 0, -1, -1]); // tek Tab durağı
    expect(b[3].title).toBe('dee');
    expect(b.every(x => x.type === 'button')).toBe(true);
  });
  it('sm → shadcn sm boyutu', () => {
    expect(render('sm').querySelector('[role="radiogroup"]')!.getAttribute('data-size')).toBe('sm');
  });
  it('seçili öğeye tık seçimi kaldırmaz (Radix single boş değeri yutulur)', () => {
    const el = render();
    act(() => { btns(el)[1].click(); });
    expect(el.querySelector('output')!.textContent).toBe('b');
    expect(btns(el)[1].getAttribute('aria-checked')).toBe('true');
  });
  it('tıklama ve klavye: → disabled\'ı atlar, ← sarar, Home/End', () => {
    const el = render();
    const out = () => el.querySelector('output')!.textContent;
    act(() => { btns(el)[0].click(); });
    expect(out()).toBe('a');
    key(btns(el)[0], 'ArrowRight');
    expect(out()).toBe('b');
    key(btns(el)[1], 'ArrowRight');
    expect(out()).toBe('d'); // c disabled atlandı
    expect(document.activeElement).toBe(btns(el)[3]);
    key(btns(el)[3], 'ArrowRight');
    expect(out()).toBe('a'); // sarar
    key(btns(el)[0], 'End');
    expect(out()).toBe('d');
    key(btns(el)[3], 'Home');
    expect(out()).toBe('a');
    key(btns(el)[0], 'ArrowLeft');
    expect(out()).toBe('d');
  });

  // v0.10.924 — inceleme bulguları: kaydeden gruplarda oklar seçim YAPMAZ;
  // seçili seçenek devre dışıysa Tab durağı ilk etkin seçeneğe kayar.
  it("activation='manual': ok odağı taşır, seçimi değiştirmez; Enter/tık seçer", () => {
    const el = render(undefined, { activation: 'manual' });
    const out = () => el.querySelector('output')!.textContent;
    key(btns(el)[1], 'ArrowRight');
    expect(out()).toBe('b');
    expect(document.activeElement).toBe(btns(el)[3]);
    act(() => { btns(el)[3].click(); });
    expect(out()).toBe('d');
  });
  it('seçili seçenek disabled → Tab durağı ilk etkin seçenek', () => {
    const el = render(undefined, { initial: 'c' });
    expect(btns(el).map(x => x.tabIndex)).toEqual([0, -1, -1, -1]);
  });

  // O4 (2026-12-29): "Tümü" ('' değerli seçenek) seçili görünmüyor, geri dönülemiyordu.
  it("'' değerli seçenek seçili görünür ve yeniden seçilebilir", () => {
    const seen: string[] = [];
    function AllHarness() {
      const [v, setV] = useState('');
      return <SegmentedControl<string> aria-label="Cluster" value={v} onChange={x => { seen.push(x); setV(x); }}
        options={[{ value: '', label: 'Tümü' }, { value: 'c1', label: 'c1' }]} />;
    }
    host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
    act(() => { root!.render(<AllHarness />); });
    const checked = () => btns(host!).map(b => b.getAttribute('aria-checked'));
    expect(checked()).toEqual(['true', 'false']);
    act(() => { btns(host!)[1].click(); });
    expect(checked()).toEqual(['false', 'true']);
    act(() => { btns(host!)[0].click(); });
    expect(checked()).toEqual(['true', 'false']);
    act(() => { btns(host!)[0].click(); }); // seçili öğeye tık seçimi kaldırmaz
    expect(seen).toEqual(['c1', '']);
  });
});

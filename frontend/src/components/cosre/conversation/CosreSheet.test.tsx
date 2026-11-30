// @vitest-environment jsdom
//
// CosreSheet.test — v0.10.1714 (operatör: "CoSRE v2 açılınca panel arka planı
// gri, kötü görünüyor"). shadcn SheetContent'in bg-background'u = --bg0 (SAYFA
// zemini) → panel sayfaya karışıyordu. v1 Drawer (var(--bg) = --bg1) paritesi:
// SheetContent bg-card taşır, bg-background taşımaz (twMerge ezer).
import { describe, it, expect, beforeAll, afterEach } from 'vitest';
import { act, useRef, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { CosreSheet } from './CosreSheet';
import { useStickToBottomState } from '@/components/ai/stickToBottom';

let root: Root | null = null;
let host: HTMLDivElement | null = null;

beforeAll(() => {
  (globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
});

afterEach(() => {
  act(() => root?.unmount());
  host?.remove();
  root = null;
  host = null;
});

describe('CosreSheet zemini (v0.10.1714)', () => {
  it('SheetContent bg-card taşır, sayfa zemini bg-background değil', () => {
    host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
    act(() => root!.render(<CosreSheet open onOpenChange={() => {}} width={480} />));
    const panel = document.querySelector<HTMLElement>('[data-cosre-v2]');
    expect(panel).not.toBeNull();
    const cls = panel!.className.split(/\s+/);
    expect(cls).toContain('bg-card');
    expect(cls).not.toContain('bg-background');
  });
});

// v0.10.2507 — operatör: "bir trace açıklatıp sonra başka bir trace açıkladığımda
// CoSRE en altta başlamıyor." Radix Portal içeriği bir commit SONRA kurar; o
// commit sohbet bileşenini yeniden çizmez. Kap callback ref ile (attach)
// bağlanmazsa eski konuşmayla açılan panel ilk cevap parçasına dek en üstte kalır.
describe('CosreSheet + dibe yapışma (gerçek Radix Sheet)', () => {
  function withLayout(run: () => void) {
    const P = HTMLDivElement.prototype;
    const tops = new WeakMap<Element, number>();
    Object.defineProperty(P, 'scrollHeight', { get: () => 1000, configurable: true });
    Object.defineProperty(P, 'clientHeight', { get: () => 100, configurable: true });
    Object.defineProperty(P, 'scrollTop', {
      get(this: Element) { return tops.get(this) ?? 0; },
      set(this: Element, v: number) { tops.set(this, Math.max(0, Math.min(v, 900))); },
      configurable: true,
    });
    try { run(); } finally {
      for (const k of ['scrollHeight', 'clientHeight', 'scrollTop'] as const) delete (P as unknown as Record<string, unknown>)[k];
    }
  }
  let setOpen: (o: boolean) => void = () => {};
  function Chat() {
    const [open, set] = useState(false);
    setOpen = set;
    const scrollRef = useRef<HTMLDivElement>(null);
    const { attach } = useStickToBottomState(scrollRef, [open]); // mesajlar değişmiyor: cevap henüz akmadı
    return (
      <CosreSheet open={open} onOpenChange={() => {}} width={480}>
        <div ref={attach} data-thread="" style={{ overflowY: 'auto' }}><div>eski konuşma</div></div>
      </CosreSheet>
    );
  }
  const thread = () => document.querySelector<HTMLElement>('[data-thread]');

  it('kapalı panel eski konuşmayla açılınca, hiçbir cevap parçası gelmeden dipte başlar', () => withLayout(() => {
    host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
    act(() => root!.render(<Chat />));
    expect(thread()).toBeNull();
    act(() => setOpen(true));
    expect(thread()).not.toBeNull();
    expect(thread()!.scrollTop).toBe(900);
  }));
});

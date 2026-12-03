// @vitest-environment jsdom
//
// v0.10.2529 (operatör: "200 satır daha düğmesi ortada olsun ama kullanıcı zaten
// en aşağıya geldiyse otomatik yüklesin; 1000 satıra kadar, sonra 'daha fazla'
// desin") — imleçli Pager'ın opt-in dip yüklemesi.
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { Pager } from './Pager';
import { shouldAutoLoad, AUTO_LOAD_DEFAULT_CAP } from '@/lib/pagerAutoLoad';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
let observers: { cb: IntersectionObserverCallback; disconnected: boolean }[] = [];

beforeEach(() => {
  observers = [];
  class FakeIO {
    rec: { cb: IntersectionObserverCallback; disconnected: boolean };
    constructor(cb: IntersectionObserverCallback) { this.rec = { cb, disconnected: false }; observers.push(this.rec); }
    observe() {}
    unobserve() {}
    disconnect() { this.rec.disconnected = true; }
    takeRecords() { return []; }
  }
  vi.stubGlobal('IntersectionObserver', FakeIO);
});
afterEach(() => {
  act(() => root?.unmount());
  host?.remove();
  root = null; host = null;
  vi.unstubAllGlobals();
});

function mount(el: React.ReactElement) {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => root!.render(el));
}
// Dibe gelindi: canlı (kopmamış) gözlemcilere "görünür" bildirimi.
function reachBottom() {
  act(() => {
    for (const o of observers) if (!o.disconnected) o.cb([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver);
  });
}

describe('shouldAutoLoad', () => {
  it('yalnız açıkken, sayfa varken, yük sürmezken, sekme görünürken ve tavanın altında', () => {
    const base = { autoLoad: true, hasMore: true, loading: false, loaded: 200 };
    expect(shouldAutoLoad(base)).toBe(true);
    expect(shouldAutoLoad({ ...base, autoLoad: false })).toBe(false);
    expect(shouldAutoLoad({ ...base, hasMore: false })).toBe(false);
    expect(shouldAutoLoad({ ...base, loading: true })).toBe(false);
    expect(shouldAutoLoad({ ...base, hidden: true })).toBe(false);
    expect(shouldAutoLoad({ ...base, loaded: AUTO_LOAD_DEFAULT_CAP - 1 })).toBe(true);
    expect(shouldAutoLoad({ ...base, loaded: AUTO_LOAD_DEFAULT_CAP })).toBe(false);
    expect(shouldAutoLoad({ ...base, loaded: 400, autoLoadUntil: 400 })).toBe(false);
  });
});

describe('Pager cursor — dip yüklemesi', () => {
  it('dibe gelince sıradaki sayfayı ister; düğme de durur', () => {
    const onMore = vi.fn();
    mount(<Pager mode="cursor" count="skip" hasMore onMore={onMore} loaded={200} moreLabel="200 satır daha" autoLoad autoLoadUntil={1000} centered />);
    expect(onMore).not.toHaveBeenCalled();
    reachBottom();
    expect(onMore).toHaveBeenCalledTimes(1);
    const btn = host!.querySelector('button')!;
    expect(btn.textContent).toContain('200 satır daha');
    act(() => btn.click());
    expect(onMore).toHaveBeenCalledTimes(2);
    expect((host!.querySelector('[data-pager-mode="cursor"]') as HTMLElement).style.justifyContent).toBe('center');
  });

  it('tavana varınca kendiliğinden istemez; yalnız düğme kalır', () => {
    const onMore = vi.fn();
    mount(<Pager mode="cursor" count="skip" hasMore onMore={onMore} loaded={1000} autoLoad autoLoadUntil={1000} />);
    reachBottom();
    expect(onMore).not.toHaveBeenCalled();
    expect(observers.filter(o => !o.disconnected)).toHaveLength(0);
    act(() => host!.querySelector('button')!.click());
    expect(onMore).toHaveBeenCalledTimes(1);
  });

  it('yük sürerken ve opt-in yokken gözlemci kurulmaz (varsayılan davranış aynı)', () => {
    const onMore = vi.fn();
    mount(<Pager mode="cursor" count="skip" hasMore onMore={onMore} loaded={200} autoLoad loading />);
    expect(observers).toHaveLength(0);
    act(() => root!.render(<Pager mode="cursor" count="skip" hasMore onMore={onMore} loaded={200} />));
    expect(observers).toHaveLength(0);
    expect((host!.querySelector('[data-pager-mode="cursor"]') as HTMLElement).style.justifyContent).toBe('');
  });

  it('sekme gizliyken istemez', () => {
    const onMore = vi.fn();
    mount(<Pager mode="cursor" count="skip" hasMore onMore={onMore} loaded={200} autoLoad />);
    const spy = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true);
    reachBottom();
    expect(onMore).not.toHaveBeenCalled();
    spy.mockRestore();
  });
});

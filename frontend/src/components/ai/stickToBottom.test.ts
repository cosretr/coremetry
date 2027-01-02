// @vitest-environment jsdom
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { act, createElement, useLayoutEffect, useState, type ReactNode, type RefObject } from 'react';
import { createRoot } from 'react-dom/client';
import { answerStartOf, isNearBottom, findScrollParent, nextStuck, useStickToBottomState, STICK_THRESHOLD_PX } from './stickToBottom';

// v0.10.650 — ai-ui-patterns #4: oto-kaydırma yalnız dipteyken yapışır.
// Saf eşik + kap bulucu + BAĞLANMA pinleri (iki yüzey de hook'u kullanır,
// her-delta'da-dibe-zorla deseni kalktı).

describe('isNearBottom', () => {
  it('tam dipte → true', () => {
    expect(isNearBottom({ scrollTop: 900, scrollHeight: 1000, clientHeight: 100 })).toBe(true);
  });
  it('eşik içinde → true, eşik dışında → false', () => {
    expect(isNearBottom({ scrollTop: 900 - STICK_THRESHOLD_PX, scrollHeight: 1000, clientHeight: 100 })).toBe(true);
    expect(isNearBottom({ scrollTop: 900 - STICK_THRESHOLD_PX - 1, scrollHeight: 1000, clientHeight: 100 })).toBe(false);
  });
  it('yukarıda okuyan kullanıcı → false (yapışma kapanır)', () => {
    expect(isNearBottom({ scrollTop: 0, scrollHeight: 5000, clientHeight: 600 })).toBe(false);
  });
  it('içerik kaptan kısaysa → true', () => {
    expect(isNearBottom({ scrollTop: 0, scrollHeight: 300, clientHeight: 600 })).toBe(true);
  });
});

describe('findScrollParent', () => {
  it('kendisi kaydırılabilirse kendisi; değilse en yakın overflow-y auto/scroll atası; yoksa null', () => {
    const outer = document.createElement('div'); outer.style.overflowY = 'auto';
    const mid = document.createElement('div');
    const inner = document.createElement('div');
    outer.appendChild(mid); mid.appendChild(inner); document.body.appendChild(outer);
    expect(findScrollParent(outer)).toBe(outer);
    expect(findScrollParent(inner)).toBe(outer);
    const lone = document.createElement('div'); document.body.appendChild(lone);
    expect(findScrollParent(lone)).toBeNull();
    expect(findScrollParent(null)).toBeNull();
    outer.remove(); lone.remove();
  });
});

describe('BAĞLANMA (kaynak pinleri)', () => {
  const src = (f: string) => readFileSync(new URL(f, import.meta.url), 'utf8');
  it('iki yüzey de useStickToBottom kullanır ve her turns değişiminde dibe zorlamaz', () => {
    // v0.10.1407 — çekmecenin özne-kipi sohbeti (AIDrawerBody) silindi: tek yüzey.
    const chat = src('../CopilotChat.tsx');
    expect(chat).toMatch(/useStickToBottom(State)?\(/); // v0.10.1137 — atBottom'lı varyant
    // Eski desen: her delta'da koşulsuz dibe.
    expect(chat).not.toContain("scrollRef.current?.scrollTo({ top: scrollRef.current.scrollHeight, behavior: 'smooth' });\n  }, [turns, open]);");
  });
  it('kullanıcı sorusu gönderince pin (koşulsuz dip)', () => {
    for (const f of ['../CopilotChat.tsx']) {
      const s = src(f);
      const submit = s.indexOf('const submit = ');
      expect(submit, f).toBeGreaterThan(-1);
      expect(s.slice(submit, submit + 200), f).toContain('pinBottom()');
    }
  });
});

// v0.10.2319 — operatör bulgusu: çekmece kapatılıp yeniden açılınca (trace
// sorusu) sohbet üstte kalıyor, elle kaydırmak gerekiyordu.
describe('nextStuck (yalnız yukarı hareket yapışmayı kapatır)', () => {
  const el = (scrollTop: number, scrollHeight: number, clientHeight = 100) => ({ scrollTop, scrollHeight, clientHeight });
  it('dibe yakınsa her zaman yapışık', () => {
    expect(nextStuck(false, 0, el(900, 1000))).toBe(true);
  });
  it('içerik büyüdü, scrollTop aynı → önceki durum korunur (eski hata: kapanıyordu)', () => {
    expect(nextStuck(true, 100, el(100, 1000))).toBe(true);
    expect(nextStuck(false, 100, el(100, 1000))).toBe(false);
  });
  it('aşağı doğru iniş sürerken (smooth pin) kapanmaz', () => {
    expect(nextStuck(true, 100, el(400, 1000))).toBe(true);
  });
  it('kullanıcı yukarı kaydırdı → kapanır', () => {
    expect(nextStuck(true, 900, el(300, 1000))).toBe(false);
  });
});

describe('useStickToBottomState (kap yeniden kurulunca ve içerik geç oturunca)', () => {
  function box(scrollHeight: number, clientHeight = 100) {
    const el = document.createElement('div');
    el.style.overflowY = 'auto';
    let h = scrollHeight;
    Object.defineProperty(el, 'scrollHeight', { get: () => h, configurable: true });
    Object.defineProperty(el, 'clientHeight', { get: () => clientHeight, configurable: true });
    let top = 0;
    Object.defineProperty(el, 'scrollTop', { get: () => top, set: (v: number) => { top = Math.max(0, Math.min(v, h - clientHeight)); }, configurable: true });
    document.body.append(el);
    return { el, grow: (n: number) => { h = n; } };
  }
  const scroll = (el: HTMLElement) => act(() => { el.dispatchEvent(new Event('scroll')); });
  // Proje deseni: createRoot + act (testing-library yok). Kanca sonucunu dışarı veren ufak koşum.
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  function renderHook(ref: RefObject<HTMLElement | null>, opts: { initialProps: { d: number } }) {
    const result = { current: { pin: () => {}, atBottom: true } };
    function Probe({ d }: { d: number }) { result.current = useStickToBottomState(ref, [d]); return null; }
    const host = document.createElement('div');
    const root = createRoot(host);
    const rerender = (p: { d: number }) => act(() => { root.render(createElement(Probe, p)); });
    rerender(opts.initialProps);
    return { result, rerender };
  }

  it('programatik inişin geç gelen olayı, içerik büyümüş olsa da yapışmayı kapatmaz', () => {
    const a = box(100);
    const ref = { current: a.el as HTMLElement | null };
    const h = renderHook(ref, { initialProps: { d: 0 } });
    expect(a.el.scrollTop).toBe(0); // içerik kaba sığıyor
    a.grow(1000); // eski mesajların yüksekliği sonradan oturdu
    scroll(a.el); // kendi kaydırmamızın eşzamansız olayı: scrollTop değişmedi
    h.rerender({ d: 1 }); // cevap akıyor
    expect(a.el.scrollTop).toBe(900);
    expect(h.result.current.atBottom).toBe(true);
    a.el.remove();
  });

  it('kullanıcı yukarı kaydırınca yapışma kapanır; yeni delta onu dibe fırlatmaz', () => {
    const a = box(1000);
    const ref = { current: a.el as HTMLElement | null };
    const h = renderHook(ref, { initialProps: { d: 0 } });
    expect(a.el.scrollTop).toBe(900);
    a.el.scrollTop = 300;
    scroll(a.el);
    expect(h.result.current.atBottom).toBe(false);
    a.grow(1200);
    h.rerender({ d: 1 });
    expect(a.el.scrollTop).toBe(300);
    a.el.remove();
  });

  // v0.10.2507 — operatör: ikinci trace açıklamasında sohbet en aşağıda açılmıyor.
  it('pin() sonrası: içerik büyürken gelen "yukarı" ara konum yapışmayı kapatmaz, dibe inilir', () => {
    const a = box(1000);
    const ref = { current: a.el as HTMLElement | null };
    const h = renderHook(ref, { initialProps: { d: 0 } });
    a.el.scrollTop = 0; // kullanıcı uzun cevabı baştan okuyor
    scroll(a.el);
    expect(h.result.current.atBottom).toBe(false);
    act(() => { h.result.current.pin(); }); // yeni soru gönderildi: uzak mesafe → anlık iniş
    expect(a.el.scrollTop).toBe(900);
    a.grow(1600); // yeni tur çizildi
    h.rerender({ d: 1 });
    expect(a.el.scrollTop).toBe(1500);
    a.el.scrollTop = 900; // eski hedefe giden animasyonun ara konumu
    scroll(a.el);
    expect(a.el.scrollTop).toBe(1500);
    expect(h.result.current.atBottom).toBe(true);
    a.el.remove();
  });

  it('pin() koruması kullanıcının kendi girdisiyle biter: tekerlekle yukarı kaydıran yerinde kalır', () => {
    const a = box(1000);
    const ref = { current: a.el as HTMLElement | null };
    const h = renderHook(ref, { initialProps: { d: 0 } });
    act(() => { h.result.current.pin(); });
    act(() => { a.el.dispatchEvent(new Event('wheel')); });
    a.el.scrollTop = 300;
    scroll(a.el);
    expect(h.result.current.atBottom).toBe(false);
    a.grow(1400);
    h.rerender({ d: 1 });
    expect(a.el.scrollTop).toBe(300);
    a.el.remove();
  });

  it('kap yeniden kurulunca (çekmece kapatılıp açıldı) yukarı kaydırılmış eski durum taşınmaz: dipten başlar', () => {
    const a = box(1000);
    const ref = { current: a.el as HTMLElement | null };
    const h = renderHook(ref, { initialProps: { d: 0 } });
    a.el.scrollTop = 200;
    scroll(a.el);
    expect(h.result.current.atBottom).toBe(false);
    const b = box(800); // yeni DOM düğümü, scrollTop 0
    ref.current = b.el;
    h.rerender({ d: 1 });
    expect(b.el.scrollTop).toBe(700);
    expect(h.result.current.atBottom).toBe(true);
    a.el.remove(); b.el.remove();
  });

  it('kap yokken çağrılan pin kaybolmaz: kap bağlanınca dipte', () => {
    const ref = { current: null as HTMLElement | null };
    const h = renderHook(ref, { initialProps: { d: 0 } });
    act(() => { h.result.current.pin(); }); // çekmece henüz kurulmadı
    const b = box(600);
    ref.current = b.el;
    h.rerender({ d: 1 });
    expect(b.el.scrollTop).toBe(500);
    b.el.remove();
  });
});

// v0.10.2507 — operatör: "bir trace açıklatıp sonra başka bir trace açıkladığımda
// CoSRE en altta başlamıyor." v2 paneli Radix portalında bir commit SONRA kurulur
// ve o commit kancayı çağıran bileşeni yeniden çizmez: deps effect'i kabı görmez.
describe('useStickToBottomState.attach (kap geç kurulur, çağıran yeniden çizilmez)', () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  // jsdom yerleşim hesaplamaz: uzun bir konuşma (1000 px içerik, 100 px kap) taklidi.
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
  /** Radix Portal deseni: çocuklar ilk commit'te YOK, layout effect'ten sonraki commit'te kurulur. */
  function Late({ children }: { children: ReactNode }) {
    const [on, setOn] = useState(false);
    useLayoutEffect(() => { setOn(true); }, []);
    return on ? children : null;
  }
  function mount() {
    const ref = { current: null as HTMLElement | null };
    const out = { renders: 0, pin: () => {}, setShown: (_: boolean) => {} };
    function Chat() {
      out.renders++;
      const { pin, attach } = useStickToBottomState(ref, [0]); // deps HİÇ değişmez: cevap parçası gelmedi
      out.pin = pin;
      return createElement(Late, null, createElement('div', { ref: attach, 'data-thread': '', style: { overflowY: 'auto' } }));
    }
    function Host() {
      const [shown, setShown] = useState(true);
      out.setShown = setShown;
      return shown ? createElement(Chat) : null;
    }
    const host = document.createElement('div');
    document.body.append(host);
    const root = createRoot(host);
    act(() => { root.render(createElement(Host)); });
    return { ref, out, host, thread: () => host.querySelector<HTMLElement>('[data-thread]') };
  }

  it('eski konuşmayla açılan panel, hiçbir delta gelmeden dipte başlar', () => withLayout(() => {
    const m = mount();
    const el = m.thread()!;
    expect(el).toBeTruthy();
    expect(m.ref.current).toBe(el); // çağıranın ref'i de dolu (findScrollParent / pin aynı düğümü görür)
    expect(el.scrollTop).toBe(900);
    m.host.remove();
  }));

  it('panel kapanınca bağ çözülür: pin kopmuş düğüme yazmaz, yeniden açılan panel dipte başlar', () => withLayout(() => {
    const m = mount();
    const first = m.thread()!;
    first.scrollTop = 0; // kullanıcı ilk açıklamayı baştan okudu
    act(() => { m.out.setShown(false); });
    expect(m.ref.current).toBeNull();
    act(() => { m.out.pin(); }); // kapalıyken gelen açıklama isteği
    expect(first.scrollTop).toBe(0);
    act(() => { m.out.setShown(true); });
    const second = m.thread()!;
    expect(second).not.toBe(first);
    expect(second.scrollTop).toBe(900);
    m.host.remove();
  }));
});

// v1.0.66 — operatör: "cevap gelince karar yukarıda kalıyor, en aşağıya çekiyor. Karardan başlasın okumaya."
describe('cevap uzunsa Karar\'dan başlanır (answerStart)', () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  /** 100 px kap; düğümlerin konumu içerik koordinatında verilir. */
  function thread() {
    const el = document.createElement('div');
    el.style.overflowY = 'auto';
    let h = 0, top = 0;
    Object.defineProperty(el, 'scrollHeight', { get: () => h });
    Object.defineProperty(el, 'clientHeight', { get: () => 100 });
    Object.defineProperty(el, 'scrollTop', { get: () => top, set: (v: number) => { top = Math.max(0, Math.min(v, h - 100)); } });
    el.getBoundingClientRect = () => ({ top: 0, height: 100 }) as DOMRect;
    document.body.append(el);
    const add = (cls: string, at: number, end: number) => {
      const n = document.createElement('div');
      n.className = cls;
      n.getBoundingClientRect = () => ({ top: at - top, height: 20 }) as DOMRect;
      el.append(n);
      h = end;
      return n;
    };
    const ref = { current: el as HTMLElement | null };
    let api!: ReturnType<typeof useStickToBottomState>;
    function Probe({ d }: { d: number }) { api = useStickToBottomState(ref, [d], answerStartOf); return null; }
    const root = createRoot(document.createElement('div'));
    let d = 0;
    const render = () => act(() => { root.render(createElement(Probe, { d: d++ })); });
    const user = (v: number) => act(() => { el.dispatchEvent(new Event('wheel')); el.scrollTop = v; el.dispatchEvent(new Event('scroll')); });
    return { el, add, grow: (n: number) => { h = n; }, render, user, api: () => api };
  }

  it('cevap akarken Karar üstte kalır, dibe çekilmez; "En alta" düğmesi görünür', () => {
    const t = thread();
    t.add('cm-msg--user', 0, 40);
    t.render();
    t.add('cm-msg-ai', 50, 90);
    t.add('cx-verdict', 200, 260);
    t.render();
    expect(t.el.scrollTop).toBe(160); // henüz sığıyor: dip
    for (const h of [400, 900]) { t.grow(h); t.render(); expect(t.el.scrollTop).toBe(192); }
    expect(t.api().atBottom).toBe(false);
  });

  it('Karar kutusu olmayan cevap kendi başından okunur', () => {
    const t = thread();
    t.add('cm-msg--user', 0, 40);
    t.add('cm-msg-ai', 50, 900);
    t.render();
    expect(t.el.scrollTop).toBe(42);
  });

  it('kullanıcı okurken aşağı inerse yeri değişmez; dibe inerse dipte kalır', () => {
    const t = thread();
    t.add('cm-msg--user', 0, 40);
    t.add('cx-verdict', 50, 900);
    t.render();
    t.user(300);
    t.grow(1200); t.render();
    expect(t.el.scrollTop).toBe(300);
    t.user(1100);
    t.grow(1500); t.render();
    expect(t.el.scrollTop).toBe(1400);
  });

  it('"En alta" düğmesi gerçekten dibe indirir ve cevap aksa da dipte kalır', () => {
    const t = thread();
    t.add('cm-msg--user', 0, 40);
    t.add('cx-verdict', 50, 900);
    t.render();
    act(() => t.api().toBottom());
    t.grow(1200); t.render();
    expect(t.el.scrollTop).toBe(1100);
  });

  it('yeni soru: eski cevaba dönülmez, yeni cevabın Karar\'ından başlanır', () => {
    const t = thread();
    t.add('cm-msg--user', 0, 40);
    t.add('cx-verdict', 50, 900);
    t.render();
    act(() => t.api().pin());
    t.render(); // yeni soru henüz çizilmedi
    expect(t.el.scrollTop).toBe(800);
    t.add('cm-msg--user', 900, 950);
    t.render();
    expect(t.el.scrollTop).toBe(850);
    t.add('cx-verdict', 1000, 2000);
    t.render();
    expect(t.el.scrollTop).toBe(992);
  });
});

// @vitest-environment jsdom
//
// ListPage.layout — liste şablonu FAZ 2. Sıra ve hiza SAYFADA değil şablonda: bu test yuvaların
// DOM sırasını ve hizalama kancalarını çiviler (onaylı mockup docs/frontend/mockups/liste-sablonu.html).
//   · filtre satırı: search → filters → Diğer filtreler tetiği | saved → actions → primaryAction;
//     primaryAction satırın SON elemanı; sağ küme PageControls'ün eylem yuvasında (margin-left:auto)
//   · Diğer filtreler içeriği satırın altında (order-last + basis-full), tetikten sonra
//   · tablo üstü: resultInfo solda, viewOptions sağda (ml-auto), ikisi de tablodan ÖNCE
//   · ≤640px: arama ve sağ küme panelin DIŞINDA (ana düğme görünür), süzgeçler panelde
import { describe, it, expect, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { readLegacyCss } from '@/styles/legacyCss';
import { ListPage, type ListPageProps } from './ListPage';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

function setViewport(narrow: boolean) {
  window.matchMedia = ((q: string) => ({
    matches: narrow, media: q, onchange: null,
    addListener: () => {}, removeListener: () => {},
    addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
}

let host: HTMLDivElement | null = null;
let root: Root | null = null;
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; });

const FULL: Omit<ListPageProps, 'children'> = {
  search: <input data-t="search" placeholder="ara" />,
  filters: <><select data-t="f1" /><select data-t="f2" /></>,
  moreFilters: { activeCount: 1, content: <input data-t="more1" /> },
  saved: <button type="button" data-t="saved">Saved</button>,
  actions: <button type="button" data-t="reset">Reset</button>,
  primaryAction: <button type="button" data-t="primary">Search</button>,
  resultInfo: <span data-t="count">103 services</span>,
  viewOptions: <label data-t="view"><input type="checkbox" /> Δ</label>,
};

function render(props: Partial<ListPageProps> = {}) {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => {
    root!.render(<ListPage {...FULL} {...props}><table data-t="table"><tbody /></table></ListPage>);
  });
  return host;
}

const q = (el: ParentNode, t: string) => el.querySelector(`[data-t="${t}"]`) as HTMLElement;
const before = (a: Element, b: Element) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
const ordered = (els: Element[]) => els.every((e, i) => i === 0 || before(els[i - 1], e));
// Satırdaki son eleman (belge sırasında en sonda gelen torun).
const lastElementIn = (el: Element): Element => {
  let cur: Element = el;
  while (cur.lastElementChild) cur = cur.lastElementChild;
  return cur;
};

describe('ListPage — masaüstü yuva sırası ve hiza', () => {
  it('kabuk tek: #content içinde yapışkan filtre satırı, tablo üstü, gövde', () => {
    setViewport(false);
    const el = render();
    const content = el.querySelector('#content')!;
    expect(content).not.toBeNull();
    const bar = content.querySelector('.controls')!;
    expect(bar.classList.contains('is-sticky')).toBe(true);
    const top = content.querySelector('[data-lp-zone="tableTop"]')!;
    expect(ordered([bar, top, q(el, 'table')])).toBe(true);
  });

  it('filtre satırı: search → filters → Diğer filtreler | saved → actions → primaryAction (son eleman)', () => {
    setViewport(false);
    const el = render();
    const bar = el.querySelector('.controls')!;
    const trigger = bar.querySelector('[data-testid="more-filters"] button')!;
    expect(ordered([q(bar, 'search'), q(bar, 'f1'), q(bar, 'f2'), trigger, q(bar, 'saved'), q(bar, 'reset'), q(bar, 'primary')])).toBe(true);
    expect(lastElementIn(bar)).toBe(q(bar, 'primary'));
    // Sağ küme tek kap: PageControls eylem yuvası, barın son çocuğu.
    const right = bar.lastElementChild!;
    expect(right.classList.contains('pc-actions')).toBe(true);
    expect([...right.querySelectorAll('[data-t]')].map(e => e.getAttribute('data-t'))).toEqual(['saved', 'reset', 'primary']);
    // Sol küme eylem yuvasının DIŞINDA.
    for (const t of ['search', 'f1', 'f2']) expect(right.contains(q(bar, t))).toBe(false);
    expect(right.contains(trigger)).toBe(false);
  });

  it('sağ küme ve Diğer filtreler içeriği CSS ile hizalı (margin-left:auto; order-last + basis-full)', () => {
    setViewport(false);
    const el = render();
    const css = readLegacyCss();
    expect(css).toMatch(/\.controls > \.pc-actions \{[^}]*margin-left: auto/);
    const bar = el.querySelector('.controls')!;
    const content = q(bar, 'more1').closest('[data-lp-slot="moreFilters"]')!.parentElement!;
    expect(content.className).toMatch(/\border-last\b/);
    expect(content.className).toMatch(/\bbasis-full\b/);
    // İçerik tetikten sonra, sağ kümeden önce (DOM; görsel olarak satırın altında).
    const trigger = bar.querySelector('[data-testid="more-filters"] button')!;
    expect(ordered([trigger, q(bar, 'more1'), q(bar, 'saved')])).toBe(true);
    // Yuva sarmalayıcıları satıra kutu eklemez (arama yuvası ek olarak yalnız torun seçici taşır).
    for (const s of ['filters', 'saved', 'actions', 'primaryAction']) {
      expect(bar.querySelector(`[data-lp-slot="${s}"]`)!.className).toBe('contents');
    }
    expect(bar.querySelector('[data-lp-slot="search"]')!.className.split(' ')[0]).toBe('contents');
    expect(bar.querySelector('[data-testid="more-filters"]')!.className).toBe('contents');
  });

  it('tablo üstü: resultInfo solda, viewOptions sağda (ml-auto), tablodan önce', () => {
    setViewport(false);
    const el = render();
    const top = el.querySelector('[data-lp-zone="tableTop"]')!;
    const [left, right] = [...top.children];
    expect(left.getAttribute('data-lp-slot')).toBe('resultInfo');
    expect(left.contains(q(el, 'count'))).toBe(true);
    expect(right.getAttribute('data-lp-slot')).toBe('viewOptions');
    expect(right.contains(q(el, 'view'))).toBe(true);
    expect(right.className).toMatch(/\bml-auto\b/);
    expect(top.className).toMatch(/\bflex\b/);
    expect(before(top, q(el, 'table'))).toBe(true);
  });

  // FAZ 2 ekleri E1 — arama alanı da 32 px. Combobox tabanlı seçicinin (ServicePicker) girdisi
  // data-slot taşımaz; boyunu legacy taban kuralı verir (yükseklik yok, ≈28 px). Şablon yuvası
  // Combobox girdisini (`input[role=combobox]`) h-8'e çeker: atom (Combobox) değişmez, Topbar
  // ortam kutusu ve şablon dışı sayfalar etkilenmez. jsdom Tailwind derlemez; çivi sınıfın
  // yuvada durduğu, piksel tarayıcıda.
  it('arama yuvası Combobox girdisini alan boyuna (h-8 = 32 px) çeker', () => {
    setViewport(false);
    const el = render({ search: <div className="cb-wrap"><input role="combobox" data-t="search" /></div> });
    const slot = el.querySelector('[data-lp-slot="search"]')!;
    expect(slot.className.split(' ')).toContain('[&_input[role=combobox]]:h-8');
    expect(slot.contains(q(el, 'search'))).toBe(true);
    // Keyfi varyantta sınıf adı yok: `.cb-wrap` gibi eski bir ad utilities katmanına girerse
    // bundle:check R5 (yardımcı ↔ eski sınıf adı çakışması) düşer.
    expect(slot.className).not.toMatch(/\[&[^\s]*\.[A-Za-z_]/);
  });

  it('boş yuva iz bırakmaz; controls=false filtre satırını çizmez', () => {
    setViewport(false);
    let el = render({ saved: undefined, actions: false, moreFilters: undefined, resultInfo: false, viewOptions: undefined });
    expect(el.querySelector('[data-lp-slot="saved"], [data-lp-slot="actions"], [data-testid="more-filters"]')).toBeNull();
    expect(el.querySelector('[data-lp-zone="tableTop"]')).toBeNull();
    expect(lastElementIn(el.querySelector('.controls')!)).toBe(q(el, 'primary'));
    act(() => { root?.unmount(); }); host?.remove();
    el = render({ controls: false });
    expect(el.querySelector('.controls')).toBeNull();
    expect(q(el, 'count')).not.toBeNull();
    expect(q(el, 'table')).not.toBeNull();
  });
});

describe('ListPage — ≤640px (PageControls katlaması)', () => {
  it('arama ve sağ küme panel DIŞINDA; süzgeçler ve Diğer filtreler panelde', () => {
    setViewport(true);
    const el = render();
    const bar = el.querySelector('.controls')!;
    expect(bar.classList.contains('is-collapsible')).toBe(true);
    const panel = bar.querySelector('.pc-panel')!;
    expect(panel.contains(q(bar, 'search'))).toBe(false);
    for (const t of ['saved', 'reset', 'primary']) expect(panel.contains(q(bar, t))).toBe(false);
    expect(panel.contains(q(bar, 'f1'))).toBe(true);
    expect(panel.contains(bar.querySelector('[data-testid="more-filters"] button'))).toBe(true);
    // Arama ilk (lead), "Filtreler" düğmesi arkasında; ana düğme sağ kümenin sonunda.
    expect(bar.firstElementChild!.getAttribute('data-lp-slot')).toBe('search');
    expect(bar.querySelector('.pc-actions')!.lastElementChild!.contains(q(bar, 'primary'))).toBe(true);
  });
});

describe('ListPage — header yuvası (FAZ 4, K7)', () => {
  it('verilmezse DOM aynı: yuva yok, kabuğun ilk çocuğu filtre satırı', () => {
    const el = render();
    // useId kimlikleri her bağlamada değişir; karşılaştırmada soyulur.
    const norm = (h: string) => h.replace(/(«r[0-9a-z]+»|_r_[0-9a-z]+_|:r[0-9a-z]+:|radix-[^"]+)/g, 'ID');
    const html = norm(el.innerHTML);
    expect(el.querySelector('[data-lp-slot="header"]')).toBeNull();
    const shell = el.firstElementChild!;
    expect(shell.firstElementChild!.matches('.controls') || shell.firstElementChild!.querySelector('.controls') !== null).toBe(true);
    // Boş değerler de yuva açmaz: DOM birebir aynı.
    for (const header of [null, false, ''] as const) {
      act(() => { root?.unmount(); }); host?.remove();
      expect(norm(render({ header }).innerHTML)).toBe(html);
    }
  });
  it('verilirse kabuğun içinde, filtre satırından ve tablodan önce', () => {
    const el = render({ header: <div role="tablist" data-t="tabs" /> });
    const slot = el.querySelector('[data-lp-slot="header"]')!;
    expect(slot.parentElement).toBe(el.firstElementChild);
    expect(slot.parentElement!.firstElementChild).toBe(slot);
    expect(slot.classList.contains('contents')).toBe(true);
    expect(ordered([q(el, 'tabs'), el.querySelector('.controls')!, q(el, 'search'), q(el, 'count'), q(el, 'table')])).toBe(true);
  });
});

describe('ListPage — shell yuvası (FAZ 4, Inbox)', () => {
  const norm = (h: string) => h.replace(/(«r[0-9a-z]+»|_r_[0-9a-z]+_|:r[0-9a-z]+:|radix-[^"]+)/g, 'ID');
  const full = { header: <div role="tablist" data-t="tabs" /> };
  it('verilmezse ya da true ise DOM aynı: tek #content kabı', () => {
    const html = norm(render(full).innerHTML);
    act(() => { root?.unmount(); }); host?.remove();
    const el = render({ ...full, shell: true });
    expect(norm(el.innerHTML)).toBe(html);
    expect(el.querySelectorAll('#content')).toHaveLength(1);
  });
  it('shell={false}: #content yok, aynı çocuklar aynı sırada (kabın içeriği birebir)', () => {
    const withShell = render(full);
    const inner = norm(withShell.querySelector('#content')!.innerHTML);
    act(() => { root?.unmount(); }); host?.remove();
    const el = render({ ...full, shell: false });
    expect(el.querySelector('#content')).toBeNull();
    expect(norm(el.innerHTML)).toBe(inner);
    expect(ordered([q(el, 'tabs'), el.querySelector('.controls')!, q(el, 'search'), q(el, 'count'), q(el, 'table')])).toBe(true);
  });
});

describe('ListPage — belowControls yuvası (FAZ 4, Traces)', () => {
  const norm = (h: string) => h.replace(/(«r[0-9a-z]+»|_r_[0-9a-z]+_|:r[0-9a-z]+:|radix-[^"]+)/g, 'ID');
  it('verilmezse DOM aynı: yuva yok', () => {
    const html = norm(render().innerHTML);
    for (const belowControls of [null, false, ''] as const) {
      act(() => { root?.unmount(); }); host?.remove();
      const el = render({ belowControls });
      expect(el.querySelector('[data-lp-slot="belowControls"]')).toBeNull();
      expect(norm(el.innerHTML)).toBe(html);
    }
  });
  it('verilirse filtre satırından sonra, tablo üstünden ve tablodan önce; çubuğun dışında', () => {
    const el = render({ belowControls: <div data-t="quick" /> });
    const slot = el.querySelector('[data-lp-slot="belowControls"]')!;
    expect(slot.classList.contains('contents')).toBe(true);
    expect(el.querySelector('.controls')!.contains(slot)).toBe(false);
    expect(ordered([el.querySelector('.controls')!, q(el, 'quick'), q(el, 'count'), q(el, 'table')])).toBe(true);
  });
  it('controls={false} iken çizilmez', () => {
    const el = render({ belowControls: <div data-t="quick" />, controls: false });
    expect(q(el, 'quick')).toBeNull();
  });
});

describe('ListPage — bulkBar yuvası (liste şablonu K24, Problemler)', () => {
  const norm = (h: string) => h.replace(/(«r[0-9a-z]+»|_r_[0-9a-z]+_|:r[0-9a-z]+:|radix-[^"]+)/g, 'ID');
  it('verilmezse ya da boşsa DOM aynı: tablo üstü şeridi resultInfo + viewOptions', () => {
    const html = norm(render().innerHTML);
    for (const bulkBar of [null, false, ''] as const) {
      act(() => { root?.unmount(); }); host?.remove();
      const el = render({ bulkBar });
      expect(el.querySelector('[data-lp-slot="bulkBar"]')).toBeNull();
      expect(norm(el.innerHTML)).toBe(html);
    }
  });
  it('verilirse tablo üstü şeridinin YERİNE: sonuç sayısı ve görünüm seçenekleri çizilmez, tablodan önce', () => {
    const el = render({ bulkBar: <div data-t="bulk">2 seçili</div> });
    const zones = el.querySelectorAll('[data-lp-zone="tableTop"]');
    expect(zones).toHaveLength(1);
    expect(zones[0].contains(q(el, 'bulk'))).toBe(true);
    expect(q(el, 'count')).toBeNull();
    expect(q(el, 'view')).toBeNull();
    expect(ordered([el.querySelector('.controls')!, q(el, 'bulk'), q(el, 'table')])).toBe(true);
  });
});

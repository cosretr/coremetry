// @vitest-environment jsdom
//
// TopologyFlowGraph.gather — odak kipi pin toplanması (operatör 2026-12-18,
// mockup docs/frontend/mockups/topoloji-secim-toplanma.html A). Saf çekirdek
// (lib/topoPinGather) yeşil olsa bile grafiğin onu KULLANDIĞI ve bırakınca
// tabana AYNEN döndüğü burada çivilenir: pin → aydınlık piller sabitlenen
// satıra toplanır + tam ad; hover hiçbir şeyi oynatmaz; odak pin'i, Esc, boşluğa
// tık, kenar pin'i ve yeniden tık taban yerleşimi geri getirir; aynı veriyle
// tazeleme yeniden canlandırmaz; genel haritada (columns yok) pin yalnız yolu ayırır, piller oynamaz.
import { describe, it, expect, afterEach, beforeAll, vi } from 'vitest';
import { act, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { renderToString } from 'react-dom/server';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TopologyFlowGraph } from './TopologyFlowGraph';
import { focusColumnLayout, focusPath, moreNodeId, PILL_W, HALF_PILL } from '../lib/topoFocusLayout';
import { gatherPinned, GATHER_CAP_INNER, PILL_CHROME } from '../lib/topoPinGather';
import { ROW_PITCH, NODE_H_FOCUS } from '../lib/topoLayout';
import type { ServiceMap } from '../lib/types';
import { useKeyChannel } from '../lib/keyboard';
import { pushEscLayer } from '../lib/escLayer';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const VIEW_W = 1700;
const CHAR_W = 8; // sahte tuval ölçümü: harf başına 8 px
beforeAll(() => {
  // tuval 1700 px: beş sütun tam ölçüsünde, grafik 1:1 açılır, bu yerleşimin tamamı o ende görünür
  class RO {
    cb: (e: { contentRect: { width: number } }[]) => void;
    constructor(cb: (e: { contentRect: { width: number } }[]) => void) { this.cb = cb; }
    observe(el: Element) { if (el.classList.contains('topo')) this.cb([{ contentRect: { width: VIEW_W } }]); }
    unobserve() {} disconnect() {}
  }
  (globalThis as { ResizeObserver?: unknown }).ResizeObserver = RO;
  Element.prototype.setPointerCapture = () => {};
  const ctx = { font: '', measureText: (t: string) => ({ width: t.length * CHAR_W }) };
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(ctx as unknown as CanvasRenderingContext2D);
});

// odak content-api; çağıranlar −1, bağımlılıklar +1, 2-hop ±2. sales-bff iki +1
// düğümünü de doğrudan çağırır (skip); en alttaki +1 düğümünün adı uzun.
const F = 'content-api', LONG = 'customer-digital-onboarding-api', MORE = moreNodeId(1);
const COLS: [string, number][] = [
  [F, 0], ['sales-bff', -1], ['card-bff', -1], ['stock-bff', -1], ['atm-core', -2],
  ['offer-api', 1], ['channel-api', 1], ['insight-api', 1], ['campaign-api', 1], [LONG, 1], [MORE, 1],
  ['rules-engine', 2], ['notification-hub', 2], ['document-store-api', 2],
];
const EDGES: [string, string][] = [
  ['sales-bff', F], ['card-bff', F], ['stock-bff', F], ['atm-core', 'stock-bff'],
  [F, 'offer-api'], [F, 'channel-api'], [F, 'insight-api'], [F, 'campaign-api'], [F, LONG], [F, MORE],
  ['offer-api', 'rules-engine'], [LONG, 'notification-hub'], [LONG, 'document-store-api'], ['insight-api', 'notification-hub'],
  ['sales-bff', LONG], ['sales-bff', 'channel-api'],
];
const mkData = (bump = 0): ServiceMap => ({
  sampledFrom: 0, totalSpans: 0,
  nodes: COLS.map(([service], i) => ({
    service, spanCount: 1000 - i * 10 + bump, errorRate: 0, ...(service === MORE ? { subkind: '+4 more' } : {}),
  })),
  edges: EDGES.map(([caller, callee]) => ({ caller, callee, traceCount: 0, spanCount: 10 + bump, errorCount: 0, p99Ms: 5, rate: 1 })),
} as ServiceMap);
const columns = new Map(COLS);
const PIN = 'sales-bff';

// yardımcının aynı girdilerle çıktısı (bileşen bunu çizmeli)
const data0 = mkData();
const base = focusColumnLayout({ nodes: data0.nodes, edges: data0.edges, colOf: columns, focus: F, nsOf: () => undefined, pitch: ROW_PITCH });
const litOf = (pin: string) => {
  const s = new Set<string>([pin]);
  for (const e of data0.edges) { if (e.caller === pin) s.add(e.callee); if (e.callee === pin) s.add(e.caller); }
  for (const n of focusPath(pin, data0.edges, columns).nodes) s.add(n);
  return s;
};
const natural = new Map(COLS.map(([s]) => [s, PILL_CHROME + s.length * CHAR_W] as [string, number]));
const want = gatherPinned({ base, colOf: columns, focus: F, pinned: PIN, lit: litOf(PIN), edges: data0.edges, naturalWidth: natural, showSecondary: true, pitch: ROW_PITCH });

type GraphProps = Partial<React.ComponentProps<typeof TopologyFlowGraph>>;
function Harness({ data, initialPin = null, extra }: { data: ServiceMap; initialPin?: string | null; extra?: GraphProps }) {
  const [pinned, setPinned] = useState<string | null>(initialPin);
  const [hover, setHover] = useState<string | null>(null);
  useKeyChannel(); // uygulamanın tek document Esc dinleyicisi (lib/keyboard → lib/escLayer)
  // FocusedNeighborhood'un pin sözleşmesi: odak sabitlenmez, aynı düğüme tık bırakır
  return (
    <TopologyFlowGraph data={data} focus={F} hoverNode={hover} onHoverNode={setHover}
      onSelectNode={id => { if (id !== F) setPinned(p => (p === id ? null : id)); }}
      pinnedNode={pinned} onClearPin={() => setPinned(null)}
      dropMessaging={false} columns={columns} animate="hover" showSecondary {...extra} />
  );
}

const qc = new QueryClient({ defaultOptions: { queries: { retry: false, enabled: false } } });
const wrap = (el: React.ReactElement) => <MemoryRouter><QueryClientProvider client={qc}>{el}</QueryClientProvider></MemoryRouter>;
let host: HTMLDivElement | null = null;
let root: Root | null = null;
function mount(data = data0, opts: { initialPin?: string | null; extra?: GraphProps } = {}): HTMLDivElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(wrap(<Harness data={data} {...opts} />)); });
  return host;
}
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; });

const pill = (name: string) => host!.querySelector<HTMLElement>(`.topo-node[aria-label="${name}"]`)!;
const topo = () => host!.querySelector<HTMLElement>('.topo')!;
const px = (v: string) => Number.parseFloat(v);
/** her pilin (ve "+N more"un) konum + genişlik izi, kenar yolları ve görünüm dönüşümü */
function snapshot() {
  const pills = [...host!.querySelectorAll<HTMLElement>('.topo-node, .topo-more')]
    .map(el => `${el.getAttribute('aria-label') ?? 'more'}:${el.style.left}/${el.style.top}/${el.style.width}`).sort();
  const paths = [...host!.querySelectorAll('path.topo-edge-flow, path.topo-hit')].map(p => p.getAttribute('d'));
  return { pills, paths };
}
const transform = () => host!.querySelector<HTMLElement>('.topo-viewport')!.style.transform;
const click = (el: Element) => act(() => { el.dispatchEvent(new MouseEvent('click', { bubbles: true })); });
const hover = (el: Element, on = true) => act(() => {
  el.dispatchEvent(new MouseEvent(on ? 'mouseover' : 'mouseout', { bubbles: true }));
});
const dimmed = () => [...host!.querySelectorAll('.topo-node.dim')].map(e => e.getAttribute('aria-label')).sort();

describe('pin → toplanma', () => {
  it('aydınlık piller yardımcının verdiği yerde: sabitlenen satıra bitişik blok; sabitlenen pil kıpırdamaz', () => {
    mount();
    const before = snapshot();
    const pinBefore = { left: pill(PIN).style.left, top: pill(PIN).style.top };
    click(pill(PIN));
    expect(topo().className).toContain('gathered');
    expect(topo().className).toContain('pin-move');
    expect(host!.querySelector('svg.topo-edges')!.getAttribute('class')).toMatch(/^topo-edges settle-[ab]$/);
    expect(pill(PIN).className).toContain('pinned');
    expect(snapshot()).not.toEqual(before);
    for (const [s] of COLS) {
      if (s === MORE) continue;
      expect(px(pill(s).style.top), s).toBeCloseTo(want.pos.get(s)!.y, 4);
      expect(px(pill(s).style.left), s).toBeCloseTo(want.pos.get(s)!.x, 4);
    }
    const more = host!.querySelector<HTMLElement>('.topo-more')!;
    expect(px(more.style.top)).toBeCloseTo(want.pos.get(MORE)!.y, 4);
    // sabitlenen pil: satırı aynı, odağa bakan (sağ) kenarı aynı
    expect(pill(PIN).style.top).toBe(pinBefore.top);
    const w = px(pill(PIN).style.width || `${PILL_W}`);
    expect(px(pill(PIN).style.left) + w / 2).toBeCloseTo(px(pinBefore.left) + HALF_PILL, 4);
    // aydınlık küme = sönük olmayanlar; +1'deki iki aydınlık pil bitişik ve odak sabitlenen satırda
    const lit = litOf(PIN);
    expect(dimmed()).toEqual(COLS.map(c => c[0]).filter(s => s !== MORE && !lit.has(s)).sort());
    expect(Math.abs(px(pill(LONG).style.top) - px(pill('channel-api').style.top))).toBeCloseTo(ROW_PITCH, 4);
    expect(px(pill(F).style.top)).toBeCloseTo(px(pinBefore.top), 4);
    expect(pill(F).style.left).toBe(`${base.pos.get(F)!.x}px`);
  });

  it('aydınlık pil tam adını gösterecek kadar genişler (odaktan uzağa); sönük ve odak 170 kalır', () => {
    mount();
    click(pill(PIN));
    const w = px(pill(LONG).style.width);
    expect(w).toBe(Math.min(GATHER_CAP_INNER, PILL_CHROME + LONG.length * CHAR_W));
    expect(pill(LONG).style.maxWidth).toBe(`${w}px`);
    expect(px(pill(LONG).style.left) - w / 2).toBeCloseTo(base.pos.get(LONG)!.x - HALF_PILL, 4); // odağa bakan kenar yerinde
    expect(pill(LONG).textContent).toContain(LONG);
    expect(pill('channel-api').style.width).toBe(''); // kısa ad: 170 yeter
    expect(pill('offer-api').style.width).toBe('');   // sönük
    expect(pill(F).style.width).toBe('');
  });

  it('aydınlık atlayan kenar yeni yerlere çizilir: kesik sınıfını korur, şeridi sabitlenen satırın yakınında', () => {
    mount();
    click(pill(PIN));
    const g = want.edges.get(`${PIN}|${LONG}`)!;
    expect(g.cls).toBe('skip');
    const path = [...host!.querySelectorAll('path.topo-edge-flow')]
      .find(p => p.querySelector('title')?.textContent?.startsWith(`${PIN} → ${LONG}\n`))!;
    expect(path.getAttribute('d')).toContain(`${Math.round(g.pts[1].x * 100) / 100} ${Math.round(g.pts[1].y * 100) / 100}`);
    expect(path.querySelector('title')!.textContent).toContain('call that skips a column');
    expect(Math.abs(g.pts[1].y - base.pos.get(PIN)!.y)).toBeLessThanOrEqual(ROW_PITCH * 2);
  });
});

describe('hover hiçbir şeyi oynatmaz', () => {
  it('pin yokken: yalnız sönüm', () => {
    mount();
    const before = snapshot();
    hover(pill('offer-api'));
    expect(dimmed().length).toBeGreaterThan(0);
    expect(snapshot().pills).toEqual(before.pills);
    expect(topo().className).not.toContain('gathered');
  });
  it('pin varken: toplanmış yerleşim sabitlenene göre kalır, sönüm hover\'a göre değişir', () => {
    mount();
    click(pill(PIN));
    const gathered = snapshot();
    const dimPinned = dimmed();
    hover(pill('offer-api'));
    expect(dimmed()).not.toEqual(dimPinned);
    expect(snapshot().pills).toEqual(gathered.pills);
    hover(pill('offer-api'), false);
    expect(snapshot()).toEqual(gathered);
  });
});

describe('bırakma: taban yerleşim AYNEN geri gelir', () => {
  const pinThen = (release: () => void) => {
    mount();
    const before = snapshot();
    const vp = transform();
    click(pill(PIN));
    expect(snapshot()).not.toEqual(before);
    release();
    expect(snapshot()).toEqual(before);
    expect(topo().className).not.toContain('gathered');
    expect(host!.querySelector('.topo-node.pinned')).toBeNull();
    expect(transform()).toBe(vp); // bırakınca kaydırma yok
  };
  it('Esc', () => pinThen(() => act(() => {
    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  })));
  it('aynı düğüme yeniden tık', () => pinThen(() => click(pill(PIN))));
  it('boşluğa tık', () => pinThen(() => act(() => {
    topo().dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, clientX: 5, clientY: 5 }));
    topo().dispatchEvent(new MouseEvent('pointerup', { bubbles: true, clientX: 5, clientY: 5 }));
  })));
  it('kenar pin\'i', () => pinThen(() => click(host!.querySelector('path.topo-hit')!)));

  it('pin değişimleri kenar katmanını yeniden kurmaz; beliriş canlandırması her seferinde yeniden başlar', () => {
    mount();
    const svg = host!.querySelector('svg.topo-edges')!;
    click(pill(PIN));
    const first = svg.getAttribute('class');
    click(pill('offer-api')); // başka düğüme geç
    expect(host!.querySelector('svg.topo-edges')).toBe(svg);
    expect(svg.getAttribute('class')).toMatch(/^topo-edges settle-[ab]$/);
    expect(svg.getAttribute('class')).not.toBe(first);
    expect(pill('offer-api').className).toContain('pinned');
    expect(px(pill(F).style.top)).toBeCloseTo(base.pos.get('offer-api')!.y, 4); // odak yeni sabitlenen satıra gelir
  });

  it('Esc kenar pin\'ini de bırakır; üstte açılmış bir katman (diyalog) varsa Esc önce onundur', () => {
    mount();
    click(host!.querySelector('path.topo-hit')!);
    expect(dimmed().length).toBeGreaterThan(0);
    let dialogClosed = 0;
    const pop = pushEscLayer(() => { dialogClosed++; pop(); }); // pin'den SONRA açılan yüzey
    const esc = () => act(() => { document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })); });
    esc();
    expect(dialogClosed).toBe(1);
    expect(dimmed().length).toBeGreaterThan(0);
    esc();
    expect(dimmed()).toEqual([]);
  });

  it('pin A → B: B ekranda yerinde kalır (görünüm farkı karşılar, pillerle aynı eğride kayar); bırakınca da kıpırdamaz', () => {
    mount(data0, { extra: { height: 2000 } });
    const screenY = (name: string) => {
      const m = /translate\(([-\d.]+)px, ([-\d.]+)px\) scale\(([\d.]+)\)/.exec(transform())!;
      return Number(m[2]) + px(pill(name).style.top) * Number(m[3]);
    };
    click(pill(PIN));
    const before = screenY(LONG);
    const layoutBefore = px(pill(LONG).style.top);
    click(pill(LONG));
    expect(Math.abs(px(pill(LONG).style.top) - layoutBefore)).toBeGreaterThan(1); // yerleşimde kayar …
    expect(screenY(LONG)).toBeCloseTo(before, 4); // … ekranda kalır
    expect(topo().className).toContain('vp-glide');
    click(pill(LONG)); // bırak
    expect(screenY(LONG)).toBeCloseTo(before, 4);
    expect(topo().className).not.toContain('gathered');
  });
});

describe('toplanma tetiklenmeyen durumlar', () => {
  it('odağın pin\'i: hiçbir şey değişmez', () => {
    mount();
    const before = snapshot();
    click(pill(F)); // çağıran odağı sabitlemez
    expect(snapshot()).toEqual(before);
    act(() => { root!.unmount(); }); host!.remove();
    mount(data0, { initialPin: F }); // doğrudan pinnedNode = odak
    expect(snapshot()).toEqual(before);
    expect(topo().className).not.toContain('gathered');
  });
  it('ilk çizimde hareket sınıfı yok (pin hazır gelse de)', () => {
    mount(data0, { initialPin: PIN });
    expect(topo().className).toContain('gathered');
    expect(topo().className).not.toContain('pin-move');
    expect(host!.querySelector('svg.topo-edges')!.getAttribute('class')).toBe('topo-edges');
  });
  it('genel harita (columns yok): pinnedNode yolu ayırır (karar 10b), piller yerinde kalır', () => {
    const render = (extra: GraphProps) => renderToString(wrap(
      <TopologyFlowGraph data={data0} focus={null} hoverNode={null} onHoverNode={() => {}} onSelectNode={() => {}} {...extra} />));
    const plain = render({});
    const pinned = render({ pinnedNode: PIN });
    const spots = (h: string) => [...h.matchAll(/<[^>]*class="topo-node[^>]*>/g)].map(m => /left:[^;"]+;top:[^;"]+/.exec(m[0])?.[0]);
    expect(spots(pinned)).toEqual(spots(plain));
    expect(spots(plain).length).toBeGreaterThan(3);
    expect(plain).not.toMatch(/topo-node[^"]* dim/);
    expect(pinned).toMatch(/topo-node[^"]* dim/);
    expect(pinned).not.toContain('gathered');
    expect(plain).not.toContain('gathered');
    expect(plain).not.toContain('pin-move');
  });
});

describe('tazeleme (pin tutulurken)', () => {
  it('aynı düğümlerle yeni veri: konumlar aynı, yeniden canlandırma yok, kenar katmanı yeniden kurulmaz', () => {
    mount();
    click(pill(PIN));
    const gathered = snapshot();
    const vp = transform();
    const svg = host!.querySelector('svg.topo-edges');
    expect(topo().className).toContain('pin-move');
    act(() => { root!.render(wrap(<Harness data={mkData(1)} />)); });
    expect(snapshot()).toEqual(gathered);
    expect(topo().className).toContain('gathered');
    expect(topo().className).not.toContain('pin-move');
    expect(host!.querySelector('svg.topo-edges')).toBe(svg);
    expect(svg!.getAttribute('class')).toBe('topo-edges');
    expect(transform()).toBe(vp);
  });
  it('sabitlenen düğüm graftan çıkarsa pin düşer: toplanma yok', () => {
    mount();
    click(pill(PIN));
    const d = mkData();
    const gone: ServiceMap = { ...d, nodes: d.nodes.filter(n => n.service !== PIN), edges: d.edges.filter(e => e.caller !== PIN && e.callee !== PIN) };
    act(() => { root!.render(wrap(<Harness data={gone} />)); });
    expect(topo().className).not.toContain('gathered');
    expect(host!.querySelector('.topo-node.pinned')).toBeNull();
    expect(dimmed()).toEqual([]);
  });
});

describe('görünüm kuralı', () => {
  it('aydınlık piller zaten görünüyorsa kaydırma yok', () => {
    mount(data0, { extra: { height: 2000 } });
    const vp = transform();
    click(pill(PIN));
    expect(transform()).toBe(vp);
  });
  it('görünmüyorsa en az kaydırma; sabitlenen pil görünümde kalır', () => {
    const H = 150; // tek satırlık görünüm: aydınlık blok sığmaz
    mount(data0, { extra: { height: H } });
    const vp = transform();
    click(pill('rules-engine')); // +2'nin en üstü: odak satırından uzakta
    const m = /translate\(([-\d.]+)px, ([-\d.]+)px\) scale\(([\d.]+)\)/.exec(transform())!;
    expect(transform()).not.toBe(vp);
    const [tx, ty, k] = [Number(m[1]), Number(m[2]), Number(m[3])];
    const p = pill('rules-engine');
    const cy = ty + px(p.style.top) * k, cx = tx + px(p.style.left) * k;
    expect(cy - NODE_H_FOCUS / 2 * k).toBeGreaterThanOrEqual(0);
    expect(cy + NODE_H_FOCUS / 2 * k).toBeLessThanOrEqual(H);
    expect(cx).toBeGreaterThan(0);
    expect(cx).toBeLessThan(VIEW_W);
  });
});

// ── tarayıcı bulguları 2026-12-18 ──────────────────────────────────────────
/** `caller → callee` kenarının görünmez vurgu yolu */
const hitOf = (caller: string, callee: string) => {
  const g = [...host!.querySelectorAll('svg.topo-edges g')]
    .find(el => el.querySelector('path.topo-edge-flow > title')?.textContent?.startsWith(`${caller} → ${callee}\n`));
  return g!.querySelector('path.topo-hit')!;
};
const esc = () => act(() => { document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })); });
/** gerçek imleç: kenar üstünde hareket (hover yalnız mousemove ile) */
const moveOn = (el: Element) => act(() => { el.dispatchEvent(new MouseEvent('mousemove', { bubbles: true })); });
const litSetOf = (pin: string) => COLS.map(c => c[0]).filter(s => s !== MORE && !litOf(pin).has(s)).sort();

describe('bayat kenar hover\'ı düğüm pin\'ini gizlemez (mouseleave gelmeden yerleşim değişir)', () => {
  it('kenar hover → pin (mouseleave yok): sabitlenenin aydınlık kümesi, kenarın iki ucu değil', () => {
    mount();
    const edgeEnds = COLS.map(c => c[0]).filter(s => s !== MORE && s !== 'offer-api' && s !== 'rules-engine').sort();
    moveOn(hitOf('offer-api', 'rules-engine'));
    expect(dimmed()).toEqual(edgeEnds);
    act(() => { pill(PIN).dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })); });
    expect(topo().className).toContain('gathered');
    expect(dimmed()).toEqual(litSetOf(PIN));
    // yerleşim imlecin altında değişince tarayıcının mousemove'suz mouseover'ı hover sayılmaz …
    hover(hitOf('offer-api', 'rules-engine'));
    expect(dimmed()).toEqual(litSetOf(PIN));
    // … imleç kıpırdayınca kenar hover'ı geri gelir
    moveOn(hitOf('offer-api', 'rules-engine'));
    expect(dimmed()).toEqual(edgeEnds);
  });
  it('pin varken kenar hover → Esc → başka düğüme tık (mouseleave yok): yeni pin\'in kümesi', () => {
    mount();
    click(pill(PIN));
    moveOn(hitOf(F, 'offer-api'));
    esc();
    expect(topo().className).not.toContain('gathered');
    expect(dimmed()).toEqual([]); // bayat kenar vurgusu kalmaz
    click(pill('offer-api'));
    expect(pill('offer-api').className).toContain('pinned');
    expect(dimmed()).toEqual(litSetOf('offer-api'));
  });
});

describe('toplanmada kenar chip\'i oluğa sığar', () => {
  it('kısa chip tam etiketi title\'da taşır; tam etiket kenarın vurgu alanında da', () => {
    mount();
    click(pill(PIN));
    // sales-bff → odak: 110 px oluk, tam etiket (~140 px) sığmaz → kısa (yalnız hız)
    const chips = [...host!.querySelectorAll<HTMLElement>('.topo-chip')];
    const short = chips.find(c => c.title.startsWith('1') && !c.textContent!.includes('p99'))!;
    expect(short).toBeTruthy();
    expect(short.title).toMatch(/p99/);
    expect(short.title.startsWith(short.textContent!)).toBe(true);
    expect(hitOf(PIN, F).querySelector('title')!.textContent).toBe(short.title);
  });
  it('taban yerleşimde ("hep" kipi) chip\'ler pin bırakılınca bayt bayt aynı; pin yokken title yok', () => {
    mount(data0, { extra: { edgeLabels: 'always' } });
    const html = () => [...host!.querySelectorAll('.topo-chip')].map(c => c.outerHTML);
    const before = html();
    expect(before.length).toBeGreaterThan(0);
    expect(host!.querySelector('.topo-chip[title]')).toBeNull();
    click(pill(PIN));
    expect(html()).not.toEqual(before);
    esc();
    expect(html()).toEqual(before);
  });
});

// ── detay kartı (FocusedNeighborhood'un yüzen kartı) ────────────────────────
// Kartın dikdörtgeni görünür alan sayılmaz: pin'den sonra sabitlenen ve aydınlık
// piller kartın altında kalmaz. Kart bir şey örtmüyorsa görünüm kıpırdamaz.
describe('detay kartı aydınlık pilleri örtmez', () => {
  type Rect = { x0: number; y0: number; x1: number; y1: number };
  let cardRect: Rect | null = null;
  const roCbs = new Map<Element, () => void>();
  let RealRO: unknown;
  beforeAll(() => {
    RealRO = (globalThis as { ResizeObserver?: unknown }).ResizeObserver;
  });
  afterEach(() => {
    (globalThis as { ResizeObserver?: unknown }).ResizeObserver = RealRO;
    roCbs.clear();
    cardRect = null;
  });
  const recordRO = () => {
    (globalThis as { ResizeObserver?: unknown }).ResizeObserver = class {
      cb: (e?: { contentRect: { width: number } }[]) => void;
      constructor(cb: () => void) { this.cb = cb; }
      observe(el: Element) { roCbs.set(el, this.cb); if (el.classList.contains('topo')) this.cb([{ contentRect: { width: VIEW_W } }]); }
      unobserve() {}
      disconnect() {}
    };
  };
  const domRect = (r: Rect) => ({
    left: r.x0, top: r.y0, right: r.x1, bottom: r.y1, x: r.x0, y: r.y0, width: r.x1 - r.x0, height: r.y1 - r.y0, toJSON() {},
  }) as DOMRect;

  function CardHarness({ cardOpen }: { cardOpen: 'pin' | 'always' | 'never' }) {
    const [pinned, setPinned] = useState<string | null>(null);
    const [hover, setHover] = useState<string | null>(null);
    const [cardEl, setCardEl] = useState<HTMLDivElement | null>(null);
    useKeyChannel();
    const show = cardOpen === 'always' || (cardOpen === 'pin' && !!pinned);
    return (
      <div style={{ position: 'relative' }}>
        <TopologyFlowGraph data={data0} focus={F} hoverNode={hover} onHoverNode={setHover}
          onSelectNode={id => { if (id !== F) setPinned(p => (p === id ? null : id)); }}
          pinnedNode={pinned} onClearPin={() => setPinned(null)} height={600}
          dropMessaging={false} columns={columns} animate="hover" showSecondary occluder={cardEl} />
        {show && (
          <div className="test-card" ref={el => {
            if (el) el.getBoundingClientRect = () => domRect(cardRect ?? { x0: 0, y0: 0, x1: 0, y1: 0 });
            setCardEl(el);
          }} />
        )}
      </div>
    );
  }
  const mountCard = (cardOpen: 'pin' | 'always' | 'never') => {
    host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
    act(() => { root!.render(wrap(<CardHarness cardOpen={cardOpen} />)); });
  };
  const view = () => {
    const m = /translate\(([-\d.]+)px, ([-\d.]+)px\) scale\(([\d.]+)\)/.exec(transform())!;
    return { x: Number(m[1]), y: Number(m[2]), k: Number(m[3]) };
  };
  /** pilin ekran kutusu (tuvale göre) */
  const screenOf = (name: string): Rect => {
    const v = view(), el = pill(name);
    const cx = v.x + px(el.style.left) * v.k, cy = v.y + px(el.style.top) * v.k;
    const hw = px(el.style.width || `${PILL_W}`) / 2 * v.k, hh = NODE_H_FOCUS / 2 * v.k;
    return { x0: cx - hw, y0: cy - hh, x1: cx + hw, y1: cy + hh };
  };
  const overlaps = (a: Rect, b: Rect) => a.x0 < b.x1 && b.x0 < a.x1 && a.y0 < b.y1 && b.y0 < a.y1;
  const litNames = () => [...litOf(PIN)].filter(s => s !== MORE);
  const around = (r: Rect, pad = 4): Rect => ({ x0: r.x0 - pad, y0: r.y0 - pad, x1: r.x1 + pad, y1: r.y1 + pad });

  it('kart hiçbir aydınlık pili örtmüyor: görünüm kıpırdamaz, sabitlenen pil ekranda yerinde', () => {
    mountCard('always');
    cardRect = { x0: 2000, y0: 2000, x1: 2240, y1: 2150 }; // görünüm dışında
    const before = transform();
    click(pill(PIN));
    expect(transform()).toBe(before);
    expect(topo().className).not.toContain('vp-glide');
  });

  it('kart sabitlenen pili örtüyor: görünüm kayar, hiçbir aydınlık pil kartın altında kalmaz; hover oynatmaz, bırakınca görünüm eski yerine döner', () => {
    mountCard('always');
    const pinScreen = screenOf(PIN); // taban yerleşimde; sabitlenen pil toplanmada ekranda kıpırdamaz
    cardRect = around(pinScreen);
    const before = transform();
    click(pill(PIN));
    expect(transform()).not.toBe(before);
    expect(topo().className).toContain('vp-glide');
    for (const s of litNames()) expect(overlaps(screenOf(s), cardRect), s).toBe(false);
    const after = transform();
    hover(pill('offer-api'));
    expect(transform()).toBe(after);
    hover(pill('offer-api'), false);
    esc();
    expect(topo().className).not.toContain('gathered');
    // kartın yol açtığı kayma geri alınır (kart da kapanır): pin öncesi görünüm
    expect(transform()).toBe(before);
    expect(topo().className).toContain('vp-glide');
  });

  it('kart kaynaklı kaymadan sonra kullanıcı görünümü elle oynattıysa bırakma geri almaz', () => {
    mountCard('always');
    cardRect = around(screenOf(PIN));
    click(pill(PIN));
    const svg = topo();
    act(() => { svg.dispatchEvent(new WheelEvent('wheel', { deltaY: -120, bubbles: true, cancelable: true, clientX: 300, clientY: 200 })); });
    const moved = transform();
    esc();
    expect(topo().className).not.toContain('gathered');
    expect(transform()).toBe(moved);
  });

  it('kart pin\'le aynı anda açılıyor (önceden hover kartı yok): tek değerlendirmede yerine oturur', () => {
    mountCard('pin');
    cardRect = around(screenOf(PIN));
    click(pill(PIN));
    expect(host!.querySelector('.test-card')).not.toBeNull();
    for (const s of litNames()) expect(overlaps(screenOf(s), cardRect), s).toBe(false);
  });

  it('kart sonradan büyüyünce yeniden değerlendirilir; örtmüyorsa kıpırdamaz', () => {
    recordRO();
    mountCard('always');
    cardRect = { x0: 2000, y0: 2000, x1: 2240, y1: 2150 };
    click(pill(PIN));
    const stay = transform();
    const card = host!.querySelector('.test-card')!;
    expect(roCbs.has(card)).toBe(true);
    // boyut değişimi örtmüyor: aynı görünüm
    act(() => { roCbs.get(card)!(); });
    expect(transform()).toBe(stay);
    // kart büyüdü ve aydınlık bir pili örttü: kayar
    const target = screenOf('channel-api');
    cardRect = around(target);
    act(() => { roCbs.get(card)!(); });
    expect(transform()).not.toBe(stay);
    for (const s of litNames()) expect(overlaps(screenOf(s), cardRect), s).toBe(false);
  });

  it('kart yokken (occluder verilmez) davranış aynen: görünür pil için kaydırma yok', () => {
    mountCard('never');
    const before = transform();
    click(pill(PIN));
    expect(transform()).toBe(before);
  });
});

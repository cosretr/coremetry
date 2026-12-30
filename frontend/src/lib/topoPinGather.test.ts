// topoPinGather.test.ts — odak kipi "yerinde toplanma" (Öneri A, operatör
// 2026-12-18) saf çekirdeğinin DEĞİŞMEZLERİ. Fikstür mockup'ın gösterim grafı
// (docs/frontend/mockups/topoloji-secim-toplanma.html): odak content-api,
// −2'deki atm-core bir −1 düğümünü, odağı ve dört +1 düğümünü çağırır.
//
//   (1) sütunda hiçbir iki pil üst üste binmez (aydınlık / sönük)
//   (2) aydınlık piller sütun başına bitişik blok, taban sırasında
//   (3) sönük sırası korunur, yalnız yer açacak kadar kayar
//   (4) sabitlenen pil yerinden oynamaz; odak ve her düğüm sütun x'inde kalır
//   (5) aydınlık pil tam ada kadar genişler (dış 260 / iç 240), odağa bakan
//       kenar yerinde; sönük, odak ve "+N more" 170
//   (6) rota uçları pil kenarında; kenar sınıfı tabandaki sınıf
//   (7) karıştırılmış girdi → aynı çıktı; nitelikli pin yoksa taban AYNEN döner
import { describe, it, expect } from 'vitest';
import {
  focusColumnLayout, focusPath, moreNodeId, isMoreNode,
  PILL_W, HALF_PILL, FULL_METRICS, PAD_Y, PORT_SPREAD_MAX, HEADER_H,
  type FocusLayoutEdge, type FocusLayoutNode, type FocusLayoutResult,
} from './topoFocusLayout';
import { ROW_PITCH, NODE_H_FOCUS } from './topoLayout';
import type { TopoPt } from './topoArrow';
import {
  gatherPinned, revealPan, revealPanBeside, clipCard, bandsBeside, pillBounds, pinSwitchShift, fitGatheredChips, chipWidth, chipCompactText,
  GATHER_CAP_INNER, GATHER_CAP_OUTER, GATHER_LANE, CHIP_H, CHIP_MARGIN, type GatheredLayout, type ChipIn,
} from './topoPinGather';
import { pathArrow, cubicArrow } from './topoArrow';

const P = ROW_PITCH;
const EPS = 1e-6;
const FOCUS = 'content-api';
const SHOW = 'atm-core';
const MORE_L = moreNodeId(-1), MORE_R = moreNodeId(1);

// [ad, sütun, tür, ns, trafik]
const RAW: [string, number, string | undefined, string | undefined, number][] = [
  ['web-portal', -2, undefined, 'ch', 3100], ['atm-core', -2, undefined, 'ch', 860], ['mobile-app', -2, undefined, 'ch', 5400],
  ['branch-ui', -2, undefined, 'ch', 410], ['partner-gw', -2, undefined, 'ops', 220], ['batch-runner', -2, undefined, 'ops', 40],
  ['sales-bff', -1, undefined, 'rt', 1100], ['card-bff', -1, undefined, 'rt', 2300], ['stock-bff', -1, undefined, 'rt', 380],
  ['invest-bff', -1, undefined, 'rt', 520], ['dashboard-bff', -1, undefined, 'rt', 1600], ['foryou-bff', -1, undefined, 'rt', 900],
  ['discovery-bff', -1, undefined, 'rt', 640], ['offer-api', -1, undefined, 'core', 1000],
  ['customer-digital-onboarding-api', -1, undefined, 'core', 310], ['campaign-api', -1, undefined, 'core', 270],
  [MORE_L, -1, undefined, undefined, 12],
  [FOCUS, 0, undefined, 'core', 9800],
  ['enterprise-gateway-adapter', 1, undefined, 'core', 2100], ['sales-api', 1, undefined, 'rt', 1400], ['db:ch-0', 1, 'db', undefined, 6200],
  ['channel-api', 1, undefined, 'core', 1900], ['insight-api', 1, undefined, 'core', 700], ['db:ch-1', 1, 'db', undefined, 1100],
  ['channel-integration-service', 1, undefined, 'core', 820], ['cash-management-api', 1, undefined, 'core', 540],
  ['bpm-api', 1, undefined, 'ops', 180], ['config-server', 1, undefined, 'ops', 90], [MORE_R, 1, undefined, undefined, 8],
  ['ext:payments-provider', 2, 'external', undefined, 310], ['identity-token-service', 2, undefined, 'core', 2400],
  ['rules-engine', 2, undefined, 'ops', 260], ['notification-hub', 2, undefined, 'core', 450],
  ['document-store-api', 2, undefined, 'core', 300], ['audit-log-writer', 2, undefined, 'ops', 700],
  ['ledger-posting-service', 2, undefined, 'core', 380], ['db:ch-2', 2, 'db', undefined, 520], ['fx-rate-service', 2, undefined, 'core', 150],
];
const LIT_DEPS = ['enterprise-gateway-adapter', 'channel-api', 'cash-management-api', 'config-server'];
const EDGES: [string, string][] = [
  ['mobile-app', 'sales-bff'], ['mobile-app', 'card-bff'], ['mobile-app', 'stock-bff'], ['mobile-app', 'invest-bff'], ['mobile-app', 'foryou-bff'],
  ['web-portal', 'dashboard-bff'], ['web-portal', 'discovery-bff'], ['web-portal', 'customer-digital-onboarding-api'], ['web-portal', 'card-bff'],
  ['atm-core', 'offer-api'], ['branch-ui', 'campaign-api'], ['branch-ui', 'customer-digital-onboarding-api'],
  ['partner-gw', 'invest-bff'], ['partner-gw', 'offer-api'], ['batch-runner', 'campaign-api'],
  // gösterim: atm-core −1'i atlayıp odağı ve dört +1 düğümünü doğrudan çağırır
  ['atm-core', FOCUS], ...LIT_DEPS.map(d => ['atm-core', d] as [string, string]),
  ...['sales-bff', 'card-bff', 'stock-bff', 'invest-bff', 'dashboard-bff', 'foryou-bff', 'discovery-bff', 'offer-api',
    'customer-digital-onboarding-api', 'campaign-api', MORE_L].map(c => [c, FOCUS] as [string, string]),
  ...['enterprise-gateway-adapter', 'sales-api', 'db:ch-0', 'channel-api', 'insight-api', 'db:ch-1', 'channel-integration-service',
    'cash-management-api', 'bpm-api', 'config-server', MORE_R].map(d => [FOCUS, d] as [string, string]),
  ['enterprise-gateway-adapter', 'ext:payments-provider'], ['enterprise-gateway-adapter', 'identity-token-service'], ['sales-api', 'rules-engine'],
  ['channel-api', 'notification-hub'], ['channel-api', 'document-store-api'], ['insight-api', 'audit-log-writer'],
  ['channel-integration-service', 'notification-hub'], ['cash-management-api', 'ledger-posting-service'], ['cash-management-api', 'db:ch-2'],
  ['cash-management-api', 'fx-rate-service'], ['bpm-api', 'rules-engine'], ['bpm-api', 'document-store-api'],
  // aynı sütun içi (peer) ve döngü (back)
  ['sales-bff', 'card-bff'], ['channel-api', 'insight-api'], ['sales-api', 'offer-api'],
];

interface Fx {
  nodes: FocusLayoutNode[]; edges: FocusLayoutEdge[]; colOf: Map<string, number>;
  ns: Map<string, string>; base: FocusLayoutResult; natural: Map<string, number>;
}
const NAT = (s: string) => 48 + s.length * 7; // deterministik "ölçüm": kenar payı + harf başına 7 px
function fixture(order?: (i: number, n: number) => number): Fx {
  const idx = (n: number) => [...Array(n).keys()].sort((a, b) => (order ? order(a, n) - order(b, n) : a - b));
  const nodes = idx(RAW.length).map(i => RAW[i]).map(([service, , kind, , t]) => ({ service, spanCount: t, ...(kind ? { kind } : {}) }));
  const edges = idx(EDGES.length).map(i => EDGES[i]).map(([caller, callee]) => ({ caller, callee }));
  const colOf = new Map(idx(RAW.length).map(i => [RAW[i][0], RAW[i][1]] as [string, number]));
  const ns = new Map(RAW.filter(r => r[3]).map(r => [r[0], r[3]!] as [string, string]));
  const base = focusColumnLayout({ nodes, edges, colOf, focus: FOCUS, nsOf: s => ns.get(s) });
  const natural = new Map(idx(RAW.length).map(i => [RAW[i][0], NAT(RAW[i][0])] as [string, number]));
  return { nodes, edges, colOf, ns, base, natural };
}

/** bileşenin kuralı: active = oneHop ∪ focusPath (TopologyFlowGraph) */
function litOf(fx: Fx, pin: string): Set<string> {
  const s = new Set<string>([pin]);
  for (const e of fx.edges) { if (e.caller === pin) s.add(e.callee); if (e.callee === pin) s.add(e.caller); }
  for (const n of focusPath(pin, fx.edges, fx.colOf).nodes) s.add(n);
  return s;
}
function gather(fx: Fx, pin: string, lit = litOf(fx, pin), showSecondary = false): GatheredLayout {
  return gatherPinned({ base: fx.base, colOf: fx.colOf, focus: FOCUS, pinned: pin, lit, edges: fx.edges, naturalWidth: fx.natural, showSecondary });
}
const colIds = (fx: Fx, c: number) => [...fx.colOf].filter(([, v]) => v === c).map(([s]) => s);
const byY = (r: FocusLayoutResult, ids: string[]) => ids.slice().sort((a, b) => r.pos.get(a)!.y - r.pos.get(b)!.y || (a < b ? -1 : 1));
const isLit = (lit: Set<string>, s: string) => lit.has(s) && !isMoreNode(s);
const widthOf = (g: GatheredLayout, s: string) => g.widths?.get(s) ?? PILL_W;
const boxOf = (g: GatheredLayout, s: string) => {
  const p = g.pos.get(s)!, w = widthOf(g, s);
  return { l: p.x - w / 2, r: p.x + w / 2, y: p.y };
};
const COLS = [-2, -1, 0, 1, 2];
const fx0 = fixture();
const ALL_PINS = RAW.map(r => r[0]).filter(s => s !== FOCUS && !isMoreNode(s));

describe('gatherPinned — nitelikli pin yoksa taban AYNEN döner', () => {
  const lit = litOf(fx0, SHOW);
  it.each([
    ['pin yok', null, lit],
    ['odak sabit', FOCUS, litOf(fx0, FOCUS)],
    ['grafta olmayan düğüm', 'ghost-api', new Set(['ghost-api'])],
    ['"+N more" pili', MORE_R, new Set([MORE_R, FOCUS])],
    ['aydınlık küme yok', SHOW, null],
  ])('%s', (_l, pinned, l) => {
    const out = gatherPinned({ base: fx0.base, colOf: fx0.colOf, focus: FOCUS, pinned, lit: l, edges: fx0.edges, naturalWidth: fx0.natural });
    expect(out).toBe(fx0.base);
    expect(out).toEqual(focusColumnLayout({ nodes: fx0.nodes, edges: fx0.edges, colOf: fx0.colOf, focus: FOCUS, nsOf: s => fx0.ns.get(s) }));
  });
  it('taban nesnesi toplanmada değişmez (saf)', () => {
    const snap = JSON.stringify([[...fx0.base.pos], [...fx0.base.edges], fx0.base.columns, fx0.base.brackets]);
    gather(fx0, SHOW);
    expect(JSON.stringify([[...fx0.base.pos], [...fx0.base.edges], fx0.base.columns, fx0.base.brackets])).toBe(snap);
  });
});

describe('gatherPinned — sütun değişmezleri (her düğüm sırayla sabitlenir)', () => {
  it.each(ALL_PINS.flatMap(p => [[p, false], [p, true]] as [string, boolean][]))('pin %s (yan bağlantılar: %s)', (pin, side) => {
    const lit = litOf(fx0, pin);
    const g = gather(fx0, pin, lit, side);
    expect(g).not.toBe(fx0.base);
    expect([...g.pos.keys()].sort()).toEqual([...fx0.base.pos.keys()].sort());
    const anchor = fx0.base.pos.get(pin)!.y;
    // (4) sabitlenen pil: y aynı, odağa bakan kenar aynı, kutu tabanı kapsar
    expect(g.pos.get(pin)!.y).toBe(anchor);
    const pb = boxOf(g, pin), bx = fx0.base.pos.get(pin)!.x;
    expect(pb.l).toBeLessThanOrEqual(bx - HALF_PILL + EPS);
    expect(pb.r).toBeGreaterThanOrEqual(bx + HALF_PILL - EPS);
    // odak: x aynı, genişlik 170
    expect(g.pos.get(FOCUS)!.x).toBe(fx0.base.pos.get(FOCUS)!.x);
    expect(widthOf(g, FOCUS)).toBe(PILL_W);
    expect(g.lw).toBe(fx0.base.lw);
    expect(g.lh).toBe(fx0.base.lh);
    expect(g.hops).toEqual(fx0.base.hops);
    for (const c of COLS) {
      const ids = colIds(fx0, c);
      const baseOrder = byY(fx0.base, ids), now = byY(g, ids);
      // (1) çakışma yok
      for (let i = 1; i < now.length; i++) {
        expect(g.pos.get(now[i])!.y - g.pos.get(now[i - 1])!.y, `${c}: ${now[i - 1]} / ${now[i]}`).toBeGreaterThanOrEqual(P - EPS);
      }
      // başlık satırının altında
      for (const s of ids) expect(g.pos.get(s)!.y).toBeGreaterThanOrEqual(PAD_Y - EPS);
      // (2) aydınlık blok: bitişik, taban sırasında
      const litNow = now.filter(s => isLit(lit, s));
      expect(litNow).toEqual(baseOrder.filter(s => isLit(lit, s)));
      for (let i = 1; i < litNow.length; i++) {
        expect(g.pos.get(litNow[i])!.y - g.pos.get(litNow[i - 1])!.y).toBeCloseTo(P, 6);
        expect(now.indexOf(litNow[i]) - now.indexOf(litNow[i - 1])).toBe(1);
      }
      // blok sabitlenen satıra ortalı, taban dikey aralığına kıstırılmış; kendi sütununda pil kıpırdamaz
      if (litNow.length && c !== fx0.colOf.get(pin)) {
        const span = (litNow.length - 1) * P;
        const want = Math.max(PAD_Y, Math.min(anchor - span / 2, fx0.base.lh - PAD_Y - span));
        expect(g.pos.get(litNow[0])!.y).toBeCloseTo(want, 6);
      }
      // (3) sönük sırası korunur
      expect(now.filter(s => !isLit(lit, s))).toEqual(baseOrder.filter(s => !isLit(lit, s)));
      // sütunda aydınlık yoksa ve şerit geçmiyorsa hiçbir şey kıpırdamaz
      for (const s of ids) {
        const w = widthOf(g, s), b = fx0.base.pos.get(s)!, p = g.pos.get(s)!;
        // (4) sütun x: odağa bakan kenar hep taban kenarı; büyümeyen pil tam taban x'inde
        if (w === PILL_W) expect(p.x).toBe(b.x);
        else if (c < 0) expect(p.x + w / 2).toBeCloseTo(b.x + HALF_PILL, 6);
        else expect(p.x - w / 2).toBeCloseTo(b.x - HALF_PILL, 6);
        // (5) genişlik
        if (!isLit(lit, s) || c === 0) expect(w).toBe(PILL_W);
        else expect(w).toBe(Math.min(Math.abs(c) === 2 ? GATHER_CAP_OUTER : GATHER_CAP_INNER, Math.max(PILL_W, NAT(s))));
      }
    }
    // sütun özetleri yeni konumlardan
    for (const col of g.columns) {
      const ys = colIds(fx0, col.col).map(s => g.pos.get(s)!.y);
      expect(col.top).toBe(Math.min(...ys));
      expect(col.bottom).toBe(Math.max(...ys));
      expect(col.x).toBe(fx0.base.columns.find(b => b.col === col.col)!.x);
      expect(col.count).toBe(fx0.base.columns.find(b => b.col === col.col)!.count);
    }
    // (6) rotalar: sınıf tabandaki sınıf, uçlar pil kenarında
    expect([...g.edges.keys()].sort()).toEqual([...fx0.base.edges.keys()].sort());
    for (const e of fx0.edges) {
      const key = `${e.caller}|${e.callee}`;
      const ge = g.edges.get(key)!;
      expect(ge.cls).toBe(fx0.base.edges.get(key)!.cls);
      const ends: [string, { x: number; y: number }][] = [[e.caller, ge.pts[0]], [e.callee, ge.pts[ge.pts.length - 1]]];
      for (const [s, pt] of ends) {
        const b = boxOf(g, s);
        expect(Math.min(Math.abs(pt.x - b.l), Math.abs(pt.x - b.r)), `${key} @ ${s}`).toBeLessThan(EPS);
        expect(Math.abs(pt.y - b.y)).toBeLessThanOrEqual(s === FOCUS ? PORT_SPREAD_MAX + EPS : EPS);
      }
      if (ge.cls === 'flow') {
        // düz ya da uç sütunun en geniş kenarına yatay saplamalı (ara nokta ucun y'sinde)
        expect(ge.pts.length).toBeLessThanOrEqual(4);
        for (const q of ge.pts.slice(1, -1)) expect([ge.pts[0].y, ge.pts[ge.pts.length - 1].y]).toContain(q.y);
      }
      if (ge.cls === 'peer') expect(ge.ctrl).toBeDefined();
    }
    // ns ayraçları: her biri yeni yerleşimde bitişik ≥2 üyeyi sarar
    for (const b of g.brackets) {
      const inside = colIds(fx0, b.col).filter(s => { const y = g.pos.get(s)!.y; return y > b.y0 && y < b.y1; });
      expect(inside.length).toBeGreaterThanOrEqual(2);
      expect(new Set(inside.map(s => fx0.ns.get(s)))).toEqual(new Set([b.ns]));
      expect(b.y1 - b.y0).toBeCloseTo(inside.length * P - 12, 6);
    }
  });
});

describe('gatherPinned — gösterim (mockup): atm-core sabit', () => {
  const lit = litOf(fx0, SHOW);
  const g = gather(fx0, SHOW, lit);
  const anchor = fx0.base.pos.get(SHOW)!.y;
  const span = (r: FocusLayoutResult, ids: string[]) => {
    const ys = ids.map(s => r.pos.get(s)!.y);
    return Math.max(...ys) - Math.min(...ys);
  };

  it('aydınlık küme = bileşenin kuralı (1-hop ∪ odağa yol)', () => {
    expect([...lit].sort()).toEqual([SHOW, FOCUS, 'offer-api', ...LIT_DEPS].sort());
  });
  it('dört aydınlık +1 düğümünün dikey açıklığı (adet−1)·pitch\'e iner', () => {
    expect(span(fx0.base, LIT_DEPS)).toBeGreaterThan(3 * P + EPS);
    expect(span(g, LIT_DEPS)).toBeCloseTo(3 * P, 6);
  });
  it('odak ve −1 komşusu sabitlenen satıra gelir; dörtlü blok o satıra en yakın yere (üstte yer yok → başlığın altına) yerleşir', () => {
    const ys = LIT_DEPS.map(s => g.pos.get(s)!.y);
    expect(Math.min(...ys)).toBeCloseTo(Math.max(PAD_Y, anchor - 1.5 * P), 6);
    expect(g.pos.get(FOCUS)!.y).toBeCloseTo(anchor, 6);
    expect(g.pos.get('offer-api')!.y).toBeCloseTo(anchor, 6);
    expect(g.focusPt).toEqual(g.pos.get(FOCUS));
  });
  it('akış kenarı yataya iner: atm-core → offer-api → odak', () => {
    for (const key of [`${SHOW}|offer-api`, `offer-api|${FOCUS}`]) {
      const pts = g.edges.get(key)!.pts;
      expect(Math.abs(pts[0].y - pts[1].y)).toBeLessThanOrEqual(PORT_SPREAD_MAX + EPS);
    }
  });
  it('aydınlık atlayan kenar: sınıfı skip, düz şerit aydınlık bloğun hemen üstünde / altında', () => {
    for (const d of [FOCUS, ...LIT_DEPS]) {
      const ge = g.edges.get(`${SHOW}|${d}`)!;
      expect(ge.cls).toBe('skip');
      expect(ge.pts).toHaveLength(4);
      const [a, p1, p2, b] = ge.pts;
      expect(p1.y).toBe(p2.y);
      expect(a.x).toBeLessThan(p1.x);
      expect(p1.x).toBeLessThan(p2.x);
      expect(p2.x).toBeLessThan(b.x);
      // şerit geçtiği sütunlarda hiçbir pile değmez, bloğa da bir satırdan yakın
      const crossed = COLS.filter(c => c > -2 && c < fx0.colOf.get(d)!);
      for (const c of crossed) {
        for (const s of colIds(fx0, c)) {
          expect(Math.abs(g.pos.get(s)!.y - p1.y), `${d} şeridi / ${s}`).toBeGreaterThanOrEqual(P / 2 + GATHER_LANE / 2 - EPS);
        }
        const bl = boxOf(g, byY(g, colIds(fx0, c)).find(s => isLit(lit, s))!);
        expect(p1.x).toBeLessThanOrEqual(bl.l);
      }
      expect(Math.abs(p1.y - anchor)).toBeLessThanOrEqual(P + GATHER_LANE);
      expect(p1.y).toBeGreaterThanOrEqual(HEADER_H);
    }
    // üst yarıya gidenler üstten, alt yarıya gidenler alttan
    const lanes = LIT_DEPS.map(d => ({ y: g.pos.get(d)!.y, lane: g.edges.get(`${SHOW}|${d}`)!.pts[1].y }));
    for (const l of lanes) expect(Math.sign(l.lane - anchor)).toBe(l.y <= anchor + EPS ? -1 : 1);
    expect(new Set(lanes.map(l => Math.sign(l.lane - anchor)))).toEqual(new Set([-1, 1]));
  });
  it('aynı şeridi paylaşan atlayan kenarların etiket yeri ayrışır, her biri kendi düz parçasında', () => {
    const labelled = [FOCUS, ...LIT_DEPS].map(d => g.edges.get(`${SHOW}|${d}`)!);
    for (const ge of labelled) {
      expect(ge.label).toBeDefined();
      expect(ge.label!.y).toBe(ge.pts[1].y);
      expect(ge.label!.x).toBeGreaterThanOrEqual(ge.pts[1].x);
      expect(ge.label!.x).toBeLessThanOrEqual(ge.pts[2].x);
    }
    for (const a of labelled) for (const b of labelled) {
      if (a !== b && a.label!.y === b.label!.y) expect(Math.abs(a.label!.x - b.label!.x)).toBeGreaterThan(100);
    }
    expect(g.edges.get(`${SHOW}|offer-api`)!.label).toBeUndefined(); // akış kenarı: varsayılan yer
    // şeridi tek başına kullanan atlayan kenar da varsayılan yerde
    const lone = gather(fx0, 'sales-api');
    expect(lone.edges.get('sales-api|offer-api')!.cls).toBe('back');
    expect(lone.edges.get('sales-api|offer-api')!.pts).toHaveLength(4);
    expect(lone.edges.get('sales-api|offer-api')!.label).toBeUndefined();
  });
  it('düz parçaları sonda örtüşen iki kenar (−2 → +1 ve −1 → +1) etiketleri de ayrışır', () => {
    const fx: Fx = { ...fx0, edges: [...fx0.edges, { caller: 'offer-api', callee: 'cash-management-api' }] };
    fx.base = focusColumnLayout({ nodes: fx.nodes, edges: fx.edges, colOf: fx.colOf, focus: FOCUS, nsOf: s => fx.ns.get(s) });
    const gg = gather(fx, 'cash-management-api');
    const a = gg.edges.get(`${SHOW}|cash-management-api`)!, b = gg.edges.get('offer-api|cash-management-api')!;
    expect(a.pts[1].y).toBe(b.pts[1].y); // aynı şerit
    expect(a.pts[2].x).toBe(b.pts[2].x); // aynı yerde biter
    expect(a.pts[1].x).toBeLessThan(b.pts[1].x);
    expect(Math.abs(a.label!.x - b.label!.x)).toBeGreaterThan(130);
    expect(b.label!.x).toBeGreaterThanOrEqual(b.pts[1].x);
    expect(b.label!.x).toBeLessThanOrEqual(b.pts[2].x);
  });
  it('sönük kenar yer değiştiren uçlarını izler (odak → sönük bağımlılık)', () => {
    const ge = g.edges.get(`${FOCUS}|sales-api`)!;
    expect(ge.pts[0].x).toBe(g.pos.get(FOCUS)!.x + HALF_PILL);
    expect(ge.pts[1]).toEqual({ x: g.pos.get('sales-api')!.x - HALF_PILL, y: g.pos.get('sales-api')!.y });
  });
  it('tam ad: sınırın altındaki ad tam sığar, uzun ad sınırda kalır', () => {
    expect(g.widths!.get('enterprise-gateway-adapter')).toBe(Math.min(GATHER_CAP_INNER, NAT('enterprise-gateway-adapter')));
    expect(g.widths!.get('config-server')).toBe(PILL_W); // kısa ad: 170 yeter
    expect(g.widths!.get('customer-digital-onboarding-api')).toBe(PILL_W); // sönük: bugünkü genişlik
    const long = gather(fx0, 'customer-digital-onboarding-api');
    expect(long.widths!.get('customer-digital-onboarding-api')).toBe(GATHER_CAP_INNER);
  });
  it('doğal genişlik verilmezse hiçbir pil büyümez', () => {
    const plain = gatherPinned({ base: fx0.base, colOf: fx0.colOf, focus: FOCUS, pinned: SHOW, lit, edges: fx0.edges });
    for (const s of plain.pos.keys()) {
      expect(plain.widths!.get(s)).toBe(PILL_W);
      expect(plain.pos.get(s)!.x).toBe(fx0.base.pos.get(s)!.x);
    }
  });
});

describe('gatherPinned — uç durumlar', () => {
  it('"+N more" aydınlık kümede olsa da sönük sayılır: bloğa girmez, 170 kalır, sütunun sonunda', () => {
    const pin = 'offer-api';
    const lit = new Set([...litOf(fx0, pin), MORE_L, MORE_R]);
    const g = gather(fx0, pin, lit);
    for (const [m, c] of [[MORE_L, -1], [MORE_R, 1]] as const) {
      expect(widthOf(g, m)).toBe(PILL_W);
      expect(g.pos.get(m)!.x).toBe(fx0.base.pos.get(m)!.x);
      const now = byY(g, colIds(fx0, c));
      expect(now[now.length - 1]).toBe(m);
    }
  });

  it('"+N more" bloğun altında kalır: blok onun taban yerinin altına inse de sütunun sonu odur', () => {
    // −1 sütunu uzun, +1 kısa; en alttaki çağıran +1'in ilk düğümünü de çağırır
    const callers = [...Array(8).keys()].map(i => `caller-${i}`);
    const more = moreNodeId(1);
    const colOf = new Map<string, number>([['hub-api', 0], ...callers.map(c => [c, -1] as [string, number]), ['dep-a', 1], ['dep-b', 1], [more, 1]]);
    const edges = [
      ...callers.map(c => ({ caller: c, callee: 'hub-api' })),
      ...['dep-a', 'dep-b', more].map(d => ({ caller: 'hub-api', callee: d })),
      { caller: 'caller-7', callee: 'dep-a' },
    ];
    const nodes = [...colOf.keys()].map((service, i) => ({ service, spanCount: 1000 - i }));
    const base = focusColumnLayout({ nodes, edges, colOf, focus: 'hub-api' });
    const pin = 'caller-7';
    expect(base.pos.get(pin)!.y).toBeGreaterThan(base.pos.get(more)!.y); // sabitlenen satır "+N more"un altında
    const lit = new Set([pin, 'hub-api', 'dep-a']);
    const g = gatherPinned({ base, colOf, focus: 'hub-api', pinned: pin, lit, edges });
    expect(g.pos.get('dep-a')!.y).toBeCloseTo(base.pos.get(pin)!.y, 6);
    expect(g.pos.get(more)!.y).toBeGreaterThanOrEqual(g.pos.get('dep-a')!.y + P - EPS);
    expect(g.pos.get('dep-b')!.y).toBe(base.pos.get('dep-b')!.y); // üstte kalan sönük kıpırdamaz
  });

  // sütunun en üstü / en altı: sabit pil kıpırdamaz, blok tuvalin içinde kalır
  it.each([['en üst', 0], ['en alt', -1]] as const)('sabit pil sütununun %s satırında', (_l, at) => {
    for (const c of [-2, -1, 1, 2]) {
      const ids = byY(fx0.base, colIds(fx0, c)).filter(s => !isMoreNode(s));
      const pin = ids.at(at)!;
      const lit = litOf(fx0, pin);
      const g = gather(fx0, pin, lit);
      expect(g.pos.get(pin)!.y).toBe(fx0.base.pos.get(pin)!.y);
      for (const s of g.pos.keys()) {
        const y = g.pos.get(s)!.y;
        expect(y).toBeGreaterThanOrEqual(PAD_Y - EPS);
        if (isLit(lit, s)) expect(y).toBeLessThanOrEqual(fx0.base.lh - PAD_Y + EPS);
      }
    }
  });

  it('aydınlık küme sütunun boş yerinden büyük: blok ortalanamaz, üste yaslanır; sönükler aşağı taşar, çakışma yok', () => {
    // en üst −2 düğümü on +1 düğümünün hepsini çağırır
    const top = byY(fx0.base, colIds(fx0, -2))[0];
    const deps = colIds(fx0, 1).filter(s => !isMoreNode(s));
    const fx: Fx = { ...fx0, edges: [...fx0.edges, ...deps.map(d => ({ caller: top, callee: d }))] };
    fx.base = focusColumnLayout({ nodes: fx.nodes, edges: fx.edges, colOf: fx.colOf, focus: FOCUS, nsOf: s => fx.ns.get(s) });
    const lit = litOf(fx, top);
    const g = gather(fx, top, lit);
    const anchor = fx.base.pos.get(top)!.y;
    const ys = byY(g, deps).map(s => g.pos.get(s)!.y);
    expect(ys[ys.length - 1] - ys[0]).toBeCloseTo((deps.length - 1) * P, 6);
    expect(ys[0]).toBeGreaterThanOrEqual(PAD_Y - EPS);
    expect((ys[0] + ys[ys.length - 1]) / 2).toBeGreaterThan(anchor); // ortalanamadı: blok aşağıya yerleşti
    expect(g.pos.get(top)!.y).toBe(anchor);
    const all = byY(g, colIds(fx, 1));
    for (let i = 1; i < all.length; i++) expect(g.pos.get(all[i])!.y - g.pos.get(all[i - 1])!.y).toBeGreaterThanOrEqual(P - EPS);
    expect(all[all.length - 1]).toBe(MORE_R);
  });

  it('sönükler en az kayar: yer açması gerekmeyen pil kıpırdamaz, kayan pil yalnız bloktan uzağa gider', () => {
    for (const pin of ALL_PINS) {
      const lit = litOf(fx0, pin);
      const g = gather(fx0, pin, lit);
      for (const c of COLS) {
        const ids = colIds(fx0, c);
        const litYs = ids.filter(s => isLit(lit, s)).map(s => g.pos.get(s)!.y);
        if (litYs.length === 0) continue;
        const mid = (Math.min(...litYs) + Math.max(...litYs)) / 2;
        for (const s of ids.filter(x => !isLit(lit, x))) {
          const dy = g.pos.get(s)!.y - fx0.base.pos.get(s)!.y;
          if (dy !== 0) expect(Math.sign(dy), `${pin}: ${s}`).toBe(Math.sign(g.pos.get(s)!.y - mid));
        }
      }
    }
  });

  it('yer varsa blok sabitlenen satıra TAM ortalanır', () => {
    const pin = 'cash-management-api'; // +1; üç +2 çocuğu var
    const kids = ['ledger-posting-service', 'db:ch-2', 'fx-rate-service'];
    const g = gather(fx0, pin);
    const ys = kids.map(s => g.pos.get(s)!.y).sort((a, b) => a - b);
    expect(ys[2] - ys[0]).toBeCloseTo(2 * P, 6);
    expect(ys[1]).toBeCloseTo(fx0.base.pos.get(pin)!.y, 6);
  });

  it('şerit yalnız ÇİZİLEN atlayan kenara ayrılır: sabitlenenin kendi kenarı, ya da "Yan bağlantılar" açıkken hepsi', () => {
    const pin = 'offer-api'; // atm-core → odak: iki ucu aydınlık ama sabitlenene değmiyor
    const key = `${SHOW}|${FOCUS}`;
    const lit = litOf(fx0, pin);
    expect(lit.has(SHOW) && lit.has(FOCUS)).toBe(true);
    const off = gather(fx0, pin, lit);
    expect(off.edges.get(key)!.pts).toHaveLength(3); // taban kuralı: tek şerit noktası
    // kendi sütununda yalnız sabitlenen aydınlık, şerit yok → sütun hiç kıpırdamaz
    for (const s of colIds(fx0, -1)) expect(off.pos.get(s), s).toEqual(fx0.base.pos.get(s));
    const on = gatherPinned({ base: fx0.base, colOf: fx0.colOf, focus: FOCUS, pinned: pin, lit, edges: fx0.edges, naturalWidth: fx0.natural, showSecondary: true });
    expect(on.edges.get(key)!.pts).toHaveLength(4);
    expect(on.edges.get(key)!.cls).toBe('skip');
    // sabitlenenin kendi atlayan (geri) kenarı her iki durumda da şeritte
    for (const g of [off, on]) expect(g.edges.get(`sales-api|${pin}`)!.pts).toHaveLength(4);
  });

  it('aydınlığı ve şeridi olmayan sütun tabandaki yerinde kalır', () => {
    const pin = 'fx-rate-service'; // +2: yalnız cash-management-api (+1) ve odak aydınlanır
    const g = gather(fx0, pin);
    for (const c of [-2, -1]) for (const s of colIds(fx0, c)) expect(g.pos.get(s)).toEqual(fx0.base.pos.get(s));
  });
});

describe('gatherPinned — determinizm', () => {
  it('karıştırılmış düğüm / kenar / küme sırası → aynı çıktı', () => {
    const shuffled = fixture((i, n) => (i * 7919 + 13) % n);
    for (const pin of [SHOW, 'offer-api', 'cash-management-api', 'notification-hub']) {
      const a = gather(fx0, pin);
      const b = gather(shuffled, pin, new Set([...litOf(shuffled, pin)].reverse()));
      const norm = (g: GatheredLayout) => ({
        pos: [...g.pos].sort((p, q) => (p[0] < q[0] ? -1 : 1)),
        widths: [...g.widths!].sort((p, q) => (p[0] < q[0] ? -1 : 1)),
        edges: [...g.edges].sort((p, q) => (p[0] < q[0] ? -1 : 1)),
        columns: g.columns, brackets: g.brackets, focusPt: g.focusPt,
      });
      expect(norm(b)).toEqual(norm(a));
    }
  });
});

describe('revealPan — görünüm kuralı (aydınlık küme görünürse kaydırma yok)', () => {
  const vp = { k: 1, x: 0, y: 0 };
  const must = { x0: 400, y0: 200, x1: 570, y1: 250 };
  it('hepsi görünür: aynı nesne döner (kaydırma yok)', () => {
    expect(revealPan(vp, { x0: 0, y0: 0, x1: 900, y1: 500 }, must, 900, 500)).toBe(vp);
    expect(revealPan(vp, { x0: 100, y0: 100, x1: 700, y1: 400 }, must, 900, 500)).toBe(vp);
  });
  it('taşan kenar kadar, en az kaydırma (yalnız gereken eksen)', () => {
    const out = revealPan(vp, { x0: 300, y0: 100, x1: 960, y1: 400 }, must, 900, 500, 16);
    expect(out).toEqual({ k: 1, x: -(960 - (900 - 16)), y: 0 });
    const up = revealPan(vp, { x0: 300, y0: -40, x1: 700, y1: 400 }, must, 900, 500, 16);
    expect(up).toEqual({ k: 1, x: 0, y: 56 });
  });
  it('ölçek hesaba katılır', () => {
    const out = revealPan({ k: 0.5, x: 10, y: 0 }, { x0: 0, y0: 0, x1: 2000, y1: 400 }, { x0: 1500, y0: 0, x1: 1670, y1: 50 }, 900, 500, 16);
    // ekranda 10..1010: 868 px'lik alana sığmaz; sabit pil (760..845) görünür kalmalı
    expect(out.k).toBe(0.5);
    expect(out.y).toBe(0);
    expect(10 + 1670 * 0.5 + (out.x - 10)).toBeLessThanOrEqual(900 - 16);
    expect(10 + 1500 * 0.5 + (out.x - 10)).toBeGreaterThanOrEqual(16);
  });
  it('küme sığmıyorsa sabitlenen pil tam görünür kalır', () => {
    const all = { x0: 0, y0: -600, x1: 900, y1: 1400 };
    const pinLow = { x0: 400, y0: 1300, x1: 570, y1: 1350 };
    const out = revealPan(vp, all, pinLow, 900, 500, 16);
    expect(out.x).toBe(0);
    expect(pinLow.y0 + out.y).toBeGreaterThanOrEqual(16);
    expect(pinLow.y1 + out.y).toBeLessThanOrEqual(500 - 16);
    // sabit pil zaten görünürken sığmayan küme için kaydırma yok
    expect(revealPan(vp, all, must, 900, 500, 16)).toBe(vp);
  });
});

describe('pillBounds', () => {
  it('aydınlık pillerin kutusu: büyüyen genişlik dahil, yok ise null', () => {
    const lit = litOf(fx0, SHOW);
    const g = gather(fx0, SHOW, lit);
    const b = pillBounds(g, lit)!;
    const boxes = [...lit].map(s => boxOf(g, s));
    expect(b.x0).toBeCloseTo(Math.min(...boxes.map(x => x.l)), 6);
    expect(b.x1).toBeCloseTo(Math.max(...boxes.map(x => x.r)), 6);
    expect(b.y0).toBeLessThan(Math.min(...boxes.map(x => x.y)));
    expect(b.y1).toBeGreaterThan(Math.max(...boxes.map(x => x.y)));
    expect(pillBounds(g, ['ghost-api'])).toBeNull();
  });
});

// ── inceleme bulguları (2026-12-18): üretilmiş graflar + elle kurulmuş taban ──

/** deterministik sözde rastgele (mulberry32) */
function rng(seed: number) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}
interface GenFx { nodes: FocusLayoutNode[]; edges: FocusLayoutEdge[]; colOf: Map<string, number>; base: FocusLayoutResult; natural: Map<string, number> }
/** ±2 sütunlu graf; adların bir kısmı uzun (tavana dayanır), sütun içi (peer), atlayan ve geri kenarlar */
function genGraph(seed: number): GenFx {
  const r = rng(seed);
  const pick = <T,>(a: T[]) => a[Math.floor(r() * a.length)];
  const colOf = new Map<string, number>([[FOCUS, 0]]);
  const byCol = new Map<number, string[]>();
  for (const c of [-2, -1, 1, 2]) {
    const n = 3 + Math.floor(r() * (Math.abs(c) === 1 ? 6 : 4));
    const ids = [...Array(n).keys()].map(i => (r() < 0.35 ? `svc-very-long-service-name-${c < 0 ? 'm' : 'p'}${Math.abs(c)}-${i}` : `sp${c < 0 ? 'm' : 'p'}${Math.abs(c)}-${i}`));
    if (Math.abs(c) === 1 && r() < 0.5) ids.push(moreNodeId(c));
    byCol.set(c, ids);
    for (const s of ids) colOf.set(s, c);
  }
  const ek = new Set<string>();
  const add = (a: string, b: string) => { if (a !== b) ek.add(`${a}|${b}`); };
  for (const s of byCol.get(-1)!) add(s, FOCUS);
  for (const s of byCol.get(1)!) add(FOCUS, s);
  const real = (c: number) => byCol.get(c)!.filter(s => !isMoreNode(s));
  for (const s of real(-2)) add(s, pick(real(-1)));
  for (const s of real(2)) add(pick(real(1)), s);
  for (const c of [-2, -1, 1, 2]) for (let k = 0; k < 3; k++) if (r() < 0.6) add(pick(real(c)), pick(real(c)));
  for (let k = 0; k < 4; k++) if (r() < 0.6) add(pick(real(-2)), pick([...real(1), FOCUS]));
  for (let k = 0; k < 3; k++) if (r() < 0.5) add(pick(real(-1)), pick(real(1)));
  for (let k = 0; k < 2; k++) if (r() < 0.4) add(pick(real(1)), pick(real(-1)));
  const edges = [...ek].map(k => { const [caller, callee] = k.split('|'); return { caller, callee }; });
  const nodes = [...colOf.keys()].map((service, i) => ({ service, spanCount: 1000 - i }));
  const base = focusColumnLayout({ nodes, edges, colOf, focus: FOCUS });
  const natural = new Map([...colOf.keys()].map(s => [s, NAT(s)] as [string, number]));
  return { nodes, edges, colOf, base, natural };
}
const litFor = (edges: readonly FocusLayoutEdge[], colOf: Map<string, number>, pin: string) => {
  const s = new Set<string>([pin]);
  for (const e of edges) { if (e.caller === pin) s.add(e.callee); if (e.callee === pin) s.add(e.caller); }
  for (const n of focusPath(pin, edges, colOf).nodes) s.add(n);
  return s;
};
const cubicAt = (p0: TopoPt, c0: TopoPt, c1: TopoPt, p1: TopoPt, t: number): TopoPt => {
  const u = 1 - t;
  return {
    x: u * u * u * p0.x + 3 * u * u * t * c0.x + 3 * u * t * t * c1.x + t * t * t * p1.x,
    y: u * u * u * p0.y + 3 * u * u * t * c0.y + 3 * u * t * t * c1.y + t * t * t * p1.y,
  };
};
/** kenarın çizilen eğrisinden örnekler (edgePathD / cubicD ile aynı geometri) */
function samples(g: { pts: TopoPt[]; ctrl?: [TopoPt, TopoPt] }): TopoPt[] {
  const out: TopoPt[] = [];
  const segs: [TopoPt, TopoPt, TopoPt, TopoPt][] = g.ctrl
    ? [[g.pts[0], g.ctrl[0], g.ctrl[1], g.pts[1]]]
    : g.pts.slice(1).map((q, i) => {
      const p = g.pts[i], mx = (p.x + q.x) / 2;
      return [p, { x: mx, y: p.y }, { x: mx, y: q.y }, q] as [TopoPt, TopoPt, TopoPt, TopoPt];
    });
  for (const sg of segs) for (let k = 0; k <= 48; k++) out.push(cubicAt(...sg, k / 48));
  return out;
}
const inside = (g: GatheredLayout, s: string, p: TopoPt) => {
  const c = g.pos.get(s)!, hw = widthOf(g, s) / 2, hh = NODE_H_FOCUS / 2;
  return p.x > c.x - hw + 1 && p.x < c.x + hw - 1 && p.y > c.y - hh + 1 && p.y < c.y + hh - 1;
};
const SEEDS = [...Array(60).keys()].map(i => i + 1);

describe('gatherPinned — üretilmiş graflar (inceleme bulguları)', () => {
  it('peer yayı aradaki (daha geniş) pilin içinden geçmez', () => {
    const hits: string[] = [];
    for (const seed of SEEDS) {
      const gf = genGraph(seed);
      for (const pin of gf.base.pos.keys()) {
        if (pin === FOCUS || isMoreNode(pin)) continue;
        const g = gatherPinned({ base: gf.base, colOf: gf.colOf, focus: FOCUS, pinned: pin, lit: litFor(gf.edges, gf.colOf, pin), edges: gf.edges, naturalWidth: gf.natural, showSecondary: true });
        for (const [key, ge] of g.edges) {
          if (ge.cls !== 'peer') continue;
          const [a, b] = key.split('|');
          const c = gf.colOf.get(a);
          for (const s of g.pos.keys()) {
            if (s === a || s === b || gf.colOf.get(s) !== c) continue;
            if (samples(ge).some(p => inside(g, s, p))) hits.push(`${seed}:${pin}:${key}→${s}`);
          }
        }
      }
    }
    expect(hits).toEqual([]);
  });

  it('sabitlenenin kenarları genişleyen komşu pili kesmez (akış / geri / atlayan; uç sütunun en geniş kenarından çıkar)', () => {
    const hits: string[] = [];
    for (const seed of SEEDS) {
      const gf = genGraph(seed);
      for (const pin of gf.base.pos.keys()) {
        if (pin === FOCUS || isMoreNode(pin)) continue;
        const g = gatherPinned({ base: gf.base, colOf: gf.colOf, focus: FOCUS, pinned: pin, lit: litFor(gf.edges, gf.colOf, pin), edges: gf.edges, naturalWidth: gf.natural });
        for (const [key, ge] of g.edges) {
          const [a, b] = key.split('|');
          if (ge.cls === 'peer' || (a !== pin && b !== pin)) continue;
          for (const s of g.pos.keys()) {
            if (s === a || s === b || widthOf(g, s) === PILL_W) continue;
            if (samples(ge).some(p => inside(g, s, p))) hits.push(`${seed}:${pin}:${key}→${s}`);
          }
        }
      }
    }
    expect(hits).toEqual([]);
  });

  it('her pil PAD_Y\'nin altında; "+N more" sütununun sonunda; şerit başlık satırına girmez', () => {
    for (const seed of SEEDS) {
      const gf = genGraph(seed);
      for (const pin of gf.base.pos.keys()) {
        if (pin === FOCUS || isMoreNode(pin)) continue;
        for (const side of [false, true]) {
          const g = gatherPinned({ base: gf.base, colOf: gf.colOf, focus: FOCUS, pinned: pin, lit: litFor(gf.edges, gf.colOf, pin), edges: gf.edges, naturalWidth: gf.natural, showSecondary: side });
          for (const [s, p] of g.pos) expect(p.y, `${seed}:${pin}:${s}`).toBeGreaterThanOrEqual(PAD_Y - EPS);
          for (const c of [-1, 1]) {
            const ids = [...gf.colOf].filter(([, v]) => v === c).map(([s]) => s);
            const m = moreNodeId(c);
            if (!ids.includes(m)) continue;
            expect(byY(g, ids).at(-1), `${seed}:${pin}`).toBe(m);
          }
          for (const ge of g.edges.values()) for (const p of ge.pts) expect(p.y, `${seed}:${pin}`).toBeGreaterThanOrEqual(HEADER_H - EPS);
        }
      }
    }
  });
});

/** elle kurulmuş taban (sütun ±1): yalnız konumlar; kenar geometrisi yok */
function manualBase(rows: [string, number, number][]): { base: FocusLayoutResult; colOf: Map<string, number> } {
  const pos = new Map(rows.map(([s, c, yy]) => [s, { x: 150 + (c + 1) * 280, y: yy }] as [string, { x: number; y: number }]));
  const colOf = new Map(rows.map(([s, c]) => [s, c] as [string, number]));
  const base: FocusLayoutResult = {
    pos, lw: 860, lh: 2000, focusPt: pos.get(FOCUS)!, metrics: FULL_METRICS, hops: { left: 1, right: 1 },
    edges: new Map(), columns: [], brackets: [],
  };
  return { base, colOf };
}

describe('gatherPinned — sönüklerin bölünmesi (elle kurulmuş taban)', () => {
  it('eşit maliyette sönük doğal tarafında (bloğun ortasındaki aşağı) kalır', () => {
    const { base, colOf } = manualBase([[FOCUS, 0, 300], ['lit-a', -1, 100], ['dim-d', -1, 300], ['pin-p', 1, 300]]);
    const g = gatherPinned({ base, colOf, focus: FOCUS, pinned: 'pin-p', lit: new Set(['pin-p', FOCUS, 'lit-a']), edges: [] });
    expect(g.pos.get('lit-a')!.y).toBe(300);
    expect(g.pos.get('dim-d')!.y).toBeCloseTo(300 + P, 6);
  });
  it('üstte yer yoksa sönük yukarı itilmez (PAD_Y altında kalır), daha pahalı olsa da aşağı gider', () => {
    const { base, colOf } = manualBase([
      [FOCUS, 0, PAD_Y], ['dim-1', -1, PAD_Y], ['dim-2', -1, PAD_Y + P], ['lit-a', -1, PAD_Y + 3 * P], ['pin-p', 1, PAD_Y],
    ]);
    const g = gatherPinned({ base, colOf, focus: FOCUS, pinned: 'pin-p', lit: new Set(['pin-p', FOCUS, 'lit-a']), edges: [] });
    expect(g.pos.get('lit-a')!.y).toBe(PAD_Y);
    for (const p of g.pos.values()) expect(p.y).toBeGreaterThanOrEqual(PAD_Y - EPS);
    expect(g.pos.get('dim-1')!.y).toBeCloseTo(PAD_Y + P, 6);
  });
  it('"+N more" yukarı daha ucuz olsa da bloğun altına gider', () => {
    const M = moreNodeId(1), y0 = 100;
    const { base, colOf } = manualBase([
      [FOCUS, 0, y0], ['dim-d', 1, y0], ['lit-1', 1, y0 + P], ['lit-2', 1, y0 + 2 * P], ['lit-3', 1, y0 + 3 * P], [M, 1, y0 + 4 * P],
      ['pin-p', -1, y0 + 4.4 * P],
    ]);
    const g = gatherPinned({ base, colOf, focus: FOCUS, pinned: 'pin-p', lit: new Set(['pin-p', FOCUS, 'lit-1', 'lit-2', 'lit-3']), edges: [] });
    expect(g.pos.get(M)!.y).toBeGreaterThan(g.pos.get('lit-3')!.y);
    expect(g.pos.get('dim-d')!.y).toBe(y0);
  });
});

describe('gatherPinned — tavan, şerit başlığı, ns ayracı', () => {
  it('en dış sütun 260, iç sütun 240 (aynı toplanmada)', () => {
    const wide = new Map([...fx0.natural.keys()].map(s => [s, 400] as [string, number]));
    const g = gatherPinned({ base: fx0.base, colOf: fx0.colOf, focus: FOCUS, pinned: SHOW, lit: litOf(fx0, SHOW), edges: fx0.edges, naturalWidth: wide });
    expect(g.widths!.get(SHOW)).toBe(GATHER_CAP_OUTER); // −2: en dış
    expect(g.widths!.get('channel-api')).toBe(GATHER_CAP_INNER); // +1: iç
  });
  it('en üst satırdaki atlayan kenarın şeridi başlık satırına girmez (alta iner)', () => {
    const nodes = ['up-a', FOCUS, 'down-b'].map(service => ({ service, spanCount: 10 }));
    const edges = [{ caller: 'up-a', callee: FOCUS }, { caller: FOCUS, callee: 'down-b' }, { caller: 'up-a', callee: 'down-b' }];
    const colOf = new Map([['up-a', -1], [FOCUS, 0], ['down-b', 1]]);
    const base = focusColumnLayout({ nodes, edges, colOf, focus: FOCUS });
    const g = gatherPinned({ base, colOf, focus: FOCUS, pinned: 'down-b', lit: new Set(['down-b', FOCUS, 'up-a']), edges });
    const ge = g.edges.get('up-a|down-b')!;
    expect(ge.cls).toBe('skip');
    for (const p of ge.pts) expect(p.y).toBeGreaterThanOrEqual(HEADER_H);
    expect(Math.max(...ge.pts.map(p => p.y))).toBeGreaterThan(g.pos.get(FOCUS)!.y);
  });
  it('ns ayracı genişleyen pille dışa kayar', () => {
    const g = gather(fx0, SHOW);
    let grownRuns = 0;
    for (const b of g.brackets) {
      const bb = fx0.base.brackets.find(x => x.col === b.col && x.ns === b.ns)!;
      const members = colIds(fx0, b.col).filter(s => !isMoreNode(s) && g.pos.get(s)!.y >= b.y0 && g.pos.get(s)!.y <= b.y1);
      const gmax = Math.max(...members.map(s => widthOf(g, s) - PILL_W));
      if (gmax > 0) grownRuns++;
      expect(b.x).toBeCloseTo(bb.x + b.side * gmax, 6);
    }
    expect(grownRuns).toBeGreaterThan(0);
  });
});

describe('revealPan — kenar payı bandı', () => {
  it('küme görünümde ama 16 px payın içinde: yine kaydırma yok', () => {
    const vp = { k: 1, x: 0, y: 0 };
    const must = { x0: 100, y0: 100, x1: 270, y1: 150 };
    expect(revealPan(vp, { x0: 5, y0: 4, x1: 600, y1: 496 }, must, 900, 500, 16)).toBe(vp);
  });
});

describe('pinSwitchShift — pin A → B', () => {
  it('B\'nin A toplanmasındaki yeri ile kendi toplanmasındaki yeri arasındaki fark', () => {
    const a = gather(fx0, 'sales-bff'), b = gather(fx0, 'customer-digital-onboarding-api');
    const d = pinSwitchShift(a, b, 'customer-digital-onboarding-api');
    expect(d).toBeCloseTo(a.pos.get('customer-digital-onboarding-api')!.y - b.pos.get('customer-digital-onboarding-api')!.y, 6);
    expect(pinSwitchShift(fx0.base, gather(fx0, SHOW), SHOW)).toBe(0); // tabandan pin: sabitlenen kıpırdamaz
    expect(pinSwitchShift(a, b, 'ghost-api')).toBe(0);
  });
});

describe('gatherPinned — taşma bilinçli: çerçeve (lw / lh) taban kalır', () => {
  it('genişleyen dış pil ve aşağı itilen sönük çerçeveyi büyütmez (büyüseydi görünüm yeniden sığar, sabit pil kayardı)', () => {
    let over = 0;
    for (const seed of SEEDS.slice(0, 20)) {
      const gf = genGraph(seed);
      for (const pin of gf.base.pos.keys()) {
        if (pin === FOCUS || isMoreNode(pin)) continue;
        const g = gatherPinned({ base: gf.base, colOf: gf.colOf, focus: FOCUS, pinned: pin, lit: litFor(gf.edges, gf.colOf, pin), edges: gf.edges, naturalWidth: gf.natural, showSecondary: true });
        expect([g.lw, g.lh]).toEqual([gf.base.lw, gf.base.lh]);
        for (const s of g.pos.keys()) { const b = boxOf(g, s); if (b.l < 0 || b.r > g.lw || b.y > g.lh) over++; }
      }
    }
    expect(over).toBeGreaterThan(0); // taşma gerçekten oluşuyor; svg .gathered'da kırpmaz
  });
});

// ── kenar chip'leri (tarayıcı bulgusu 2026-12-18: chip olukta pile biniyordu) ──

const FULL = '121/min · 0% · p99 129 ms', SHORT = '121/min', SHORT_ERR = '121/min · 2%';
const M6 = (t: string) => t.length * 6; // deterministik ölçüm: harf başına 6 px
/** iki pil: a (−1) sağ kenarı 0'da, f (odak) sol kenarı `gap`'te; tek akış kenarı */
function twoPills(gap: number, aw = PILL_W): GatheredLayout {
  const pos = new Map([['a', { x: -aw / 2, y: 100 }], [FOCUS, { x: gap + PILL_W / 2, y: 100 }]]);
  return {
    ...fx0.base, pos, widths: new Map([['a', aw], [FOCUS, PILL_W]]),
    edges: new Map([[`a|${FOCUS}`, { cls: 'flow' as const, pts: [{ x: 0, y: 100 }, { x: gap, y: 100 }] }]]),
  };
}
const chipOf = (full: string, compact: string, at: TopoPt = { x: 0, y: 100 }): ChipIn => ({
  key: `a|${FOCUS}`, caller: 'a', callee: FOCUS, at, full: chipWidth(full, M6), compact: chipWidth(compact, M6), weight: 1,
});
const fit = (gap: number, full: string, compact: string) =>
  fitGatheredChips(twoPills(gap), new Map([['a', -1]]), FOCUS, [chipOf(full, compact, { x: gap / 2, y: 100 })])!.get(`a|${FOCUS}`)!;

describe('fitGatheredChips — oluğa sığan biçim', () => {
  it('(a) tam etiket 4 px payla sığarsa tam, boşluğun ortasında', () => {
    const gap = chipWidth(FULL, M6) + 2 * CHIP_MARGIN;
    expect(fit(gap, FULL, SHORT)).toEqual({ mode: 'full', x: gap / 2, y: 100 });
    expect(fit(gap - 1, FULL, SHORT).mode).toBe('compact');
  });
  it('(b) 110 px oluk: tam sığmaz → kısa (yalnız hız)', () => {
    expect(fit(110, FULL, SHORT)).toEqual({ mode: 'compact', x: 55, y: 100 });
    expect(fit(110, FULL, SHORT_ERR).mode).toBe('compact');
  });
  it('(b/c) 70 px oluk: hız sığar, hız + hata sığmaz → chip yok', () => {
    expect(fit(70, FULL, SHORT).mode).toBe('compact');
    expect(fit(70, FULL, SHORT_ERR).mode).toBe('hidden');
  });
  it('(c) 40 px oluk (büyüyen pil oluğa girdi): chip yok', () => {
    expect(fit(40, FULL, SHORT).mode).toBe('hidden');
  });
  it('boşluk büyüyen pilin GERÇEK genişliğinden: 240 px pil oluğu 40 px\'e indirir', () => {
    const g = twoPills(110);
    g.pos.set('a', { x: -PILL_W / 2 + 70 - 240 / 2 + PILL_W / 2, y: 100 }); // sağ kenar 70'te
    g.widths!.set('a', 240);
    const r = fitGatheredChips(g, new Map([['a', -1]]), FOCUS, [chipOf(FULL, SHORT, { x: 55, y: 100 })])!;
    expect(r.get(`a|${FOCUS}`)!.mode).toBe('hidden');
  });
  it('kısa etiket: hata yalnız ≥ %1 ise', () => {
    expect(chipCompactText('121/min', '0.3%', 0.003)).toBe('121/min');
    expect(chipCompactText('121/min', '0.99%', 0.0099)).toBe('121/min');
    expect(chipCompactText('121/min', '1%', 0.01)).toBe('121/min · 1%');
    expect(chipCompactText('6/min', '7%', 0.07)).toBe('6/min · 7%');
  });
  it('chip–chip çakışması: yüksek trafik yerini korur, düşük olan kısaya iner ya da gizlenir', () => {
    const g = twoPills(200);
    g.pos.set('b', { x: -PILL_W / 2, y: 110 });
    g.widths!.set('b', PILL_W);
    g.edges.set(`b|${FOCUS}`, { cls: 'flow', pts: [{ x: 0, y: 110 }, { x: 200, y: 110 }] });
    const colOf = new Map([['a', -1], ['b', -1]]);
    const hi = { ...chipOf(FULL, SHORT, { x: 100, y: 100 }), weight: 9 };
    const lo = { ...chipOf(FULL, SHORT, { x: 100, y: 110 }), key: `b|${FOCUS}`, caller: 'b', weight: 1 };
    const r = fitGatheredChips(g, colOf, FOCUS, [lo, hi])!;
    expect(r.get(`a|${FOCUS}`)!.mode).toBe('full');
    expect(r.get(`b|${FOCUS}`)!.mode).toBe('hidden'); // aynı x'te kısa da çakışır
  });
  it('taban yerleşim (pin yok): null → bileşen bugünkü etiketleri AYNEN çizer', () => {
    const g = gatherPinned({ base: fx0.base, colOf: fx0.colOf, focus: FOCUS, pinned: null, lit: null, edges: fx0.edges });
    expect(g).toBe(fx0.base);
    expect(fitGatheredChips(g, fx0.colOf, FOCUS, [chipOf(FULL, SHORT)])).toBeNull();
  });
});

describe('fitGatheredChips — üretilmiş graflar', () => {
  type Box = { x0: number; x1: number; y0: number; y1: number };
  const meet = (a: Box, b: Box) => a.x0 < b.x1 - EPS && b.x0 < a.x1 - EPS && a.y0 < b.y1 - EPS && b.y0 < a.y1 - EPS;
  it('bitişik sütun chip\'i hiçbir pile binmez; hiçbir chip başka chip\'e binmez; şerit chip\'i yerinde (çakışmazsa tam)', () => {
    const bad: string[] = [];
    let kinds = { full: 0, compact: 0, hidden: 0 };
    let laneShort: { c: ChipIn; o: { mode: string } }[] = [];
    for (const seed of SEEDS) {
      const gf = genGraph(seed);
      const r = rng(seed * 7);
      for (const pin of gf.base.pos.keys()) {
        if (pin === FOCUS || isMoreNode(pin)) continue;
        const lit = litFor(gf.edges, gf.colOf, pin);
        const g = gatherPinned({ base: gf.base, colOf: gf.colOf, focus: FOCUS, pinned: pin, lit, edges: gf.edges, naturalWidth: gf.natural, showSecondary: true });
        const chips: ChipIn[] = [];
        for (const [key, ge] of g.edges) {
          const [a, b] = key.split('|');
          if (!lit.has(a) || !lit.has(b)) continue; // sönük kenarın chip'i çizilmez
          const at = ge.label ?? (ge.ctrl ? cubicArrow(ge.pts[0], ge.ctrl[0], ge.ctrl[1], ge.pts[1], 0.5) : pathArrow(ge.pts, 0.5));
          const rate = `${Math.floor(r() * 2000)}/min`;
          const full = `${rate} · ${Math.floor(r() * 9)}% · p99 ${Math.floor(r() * 900)} ms`;
          chips.push({ key, caller: a, callee: b, at: { x: at.x, y: at.y }, full: chipWidth(full), compact: chipWidth(rate), weight: Math.floor(r() * 100) });
        }
        const out = fitGatheredChips(g, gf.colOf, FOCUS, chips)!;
        const col = (s: string) => (s === FOCUS ? 0 : gf.colOf.get(s)!);
        const boxes: { key: string; gutter: boolean; b: Box }[] = [];
        for (const c of chips) {
          const o = out.get(c.key)!;
          const gutter = Math.abs(col(c.caller) - col(c.callee)) === 1 && g.edges.get(c.key)!.cls !== 'peer';
          if (!gutter && (o.x !== c.at.x || o.y !== c.at.y)) bad.push(`${seed}:${pin}:${c.key} şerit chip'i yer değiştirdi`);
          if (!gutter && o.mode !== 'full') laneShort.push({ c, o });
          kinds = { ...kinds, [o.mode]: kinds[o.mode] + 1 };
          if (o.mode === 'hidden') continue;
          const w = o.mode === 'full' ? c.full : c.compact;
          boxes.push({ key: c.key, gutter, b: { x0: o.x - w / 2, x1: o.x + w / 2, y0: o.y - CHIP_H / 2, y1: o.y + CHIP_H / 2 } });
        }
        // şerit chip'i yalnız tam hâli başka bir chip'e binerse kısalır / gizlenir
        for (const { c } of laneShort) {
          const fb = { x0: c.at.x - c.full / 2, x1: c.at.x + c.full / 2, y0: c.at.y - CHIP_H / 2, y1: c.at.y + CHIP_H / 2 };
          if (!boxes.some(o => o.key !== c.key && meet(fb, o.b))) bad.push(`${seed}:${pin}:${c.key} şerit chip'i gereksiz kısaldı`);
        }
        laneShort = [];
        for (const bx of boxes) {
          for (const o of boxes) if (o !== bx && meet(bx.b, o.b)) bad.push(`${seed}:${pin}:${bx.key}→chip ${o.key}`);
          if (!bx.gutter) continue;
          for (const [s, p] of g.pos) {
            const hw = widthOf(g, s) / 2;
            if (meet(bx.b, { x0: p.x - hw, x1: p.x + hw, y0: p.y - NODE_H_FOCUS / 2, y1: p.y + NODE_H_FOCUS / 2 })) bad.push(`${seed}:${pin}:${bx.key}→pil ${s}`);
          }
        }
      }
    }
    expect(bad).toEqual([]);
    // üç biçim de gerçekten kullanılıyor (test boşa geçmiyor)
    expect(kinds.full).toBeGreaterThan(0);
    expect(kinds.compact).toBeGreaterThan(0);
    expect(kinds.hidden).toBeGreaterThan(0);
  });
});

// ── detay kartı: kartın dikdörtgeni görünür alan sayılmaz ────────────────────
describe('revealPanBeside — kart altındaki pil görünür sayılmaz', () => {
  const vp = { k: 1, x: 0, y: 0 };
  const W = 900, H = 500;
  // kart sol altta (FocusedNeighborhood: left 10, bottom 44, 240 geniş)
  const card = { x0: 10, y0: 300, x1: 250, y1: 456 };
  const box = (x: number, y: number, w = 170) => ({ x0: x, y0: y, x1: x + w, y1: y + 50 });
  const set = (pills: ReturnType<typeof box>[], must: ReturnType<typeof box>, near = must) => {
    const all = pills.reduce((a, r) => ({ x0: Math.min(a.x0, r.x0), y0: Math.min(a.y0, r.y0), x1: Math.max(a.x1, r.x1), y1: Math.max(a.y1, r.y1) }));
    return { pills, all, near, must };
  };

  it('kart yok / görünüm dışında / boş: revealPan\'in aynısı', () => {
    const s = set([box(300, 100), box(500, 100)], box(300, 100));
    expect(revealPanBeside(vp, s, W, H, null)).toBe(vp);
    const off = set([box(300, -40), box(500, 100)], box(500, 100));
    expect(revealPanBeside(vp, off, W, H, null)).toEqual(revealPan(vp, off.all, off.must, W, H));
    expect(revealPanBeside(vp, off, W, H, { x0: 950, y0: 0, x1: 1200, y1: 200 })).toEqual(revealPan(vp, off.all, off.must, W, H));
    expect(clipCard({ x0: 10, y0: 10, x1: 10.5, y1: 200 }, W, H)).toBeNull();
    expect(clipCard({ x0: -20, y0: 400, x1: 100, y1: 600 }, W, H)).toEqual({ x0: 0, y0: 400, x1: 100, y1: 500 });
  });

  it('hiçbir pil kartın altında değil: AYNI görünüm (sınır kutusu kartı kesse bile)', () => {
    // biri kartın üstünde, biri sağında: kutu kartı keser, piller kesmez
    const s = set([box(20, 100), box(400, 380)], box(20, 100));
    expect(revealPanBeside(vp, s, W, H, card)).toBe(vp);
  });

  it('kartın altındaki pil: en az kaydırmayla karta değmeyen şeride taşınır', () => {
    const s = set([box(40, 340), box(300, 340)], box(300, 340));
    const out = revealPanBeside(vp, s, W, H, card, 16);
    expect(out.k).toBe(1);
    // sağ şerit (250..900): x + 226 gerekir; üst şerit (0..300): alt kenar 390 → 284, y − 106 → üst seçilir
    expect(out).toEqual({ k: 1, x: 0, y: 284 - 390 });
    for (const p of s.pills) {
      const r = { x0: p.x0 + out.x, y0: p.y0 + out.y, x1: p.x1 + out.x, y1: p.y1 + out.y };
      expect(r.x0 < card.x1 && card.x0 < r.x1 && r.y0 < card.y1 && card.y0 < r.y1).toBe(false);
    }
  });

  it('ölçek hesaba katılır', () => {
    const s = set([box(80, 700)], box(80, 700));
    const out = revealPanBeside({ k: 0.5, x: 0, y: 0 }, s, W, H, card, 16);
    // ekranda 40..125 × 350..375 → sağ şerit: x + 226 ; üst şerit: y − (375 − 284) = −91 → üst
    expect(out).toEqual({ k: 0.5, x: 0, y: -91 });
  });

  it('küme kartın yanına sığmıyor: önce sabitlenen + doğrudan komşular, sonra yalnız sabitlenen', () => {
    const narrowCard = { x0: 10, y0: 40, x1: 250, y1: 456 }; // uzun kart: üst şerit 40 px
    const pin = box(100, 300), nb = box(400, 300);
    // üç sütunluk küme 100..1000: sağ şeride (250..900) sığmaz
    const s = set([pin, nb, box(830, 300)], pin, { x0: 100, y0: 300, x1: 570, y1: 350 });
    const out = revealPanBeside(vp, s, W, H, narrowCard, 16);
    expect(out).toEqual({ k: 1, x: 266 - 100, y: 0 }); // near (100..570) sağ şeride
    // near da sığmıyorsa yalnız sabitlenen
    const s2 = { ...s, near: { x0: 100, y0: 300, x1: 800, y1: 350 } };
    expect(revealPanBeside(vp, s2, W, H, narrowCard, 16)).toEqual({ k: 1, x: 166, y: 0 });
  });

  it('tuval kartın yanında sabitlenen pile bile yer bırakmıyor: revealPan\'e düşer', () => {
    const big = { x0: 0, y0: 0, x1: 800, y1: 500 }; // sağda 100 px: 170'lik pil sığmaz
    const s = set([box(100, 100)], box(100, 100));
    expect(revealPanBeside(vp, s, W, H, big)).toEqual(revealPan(vp, s.all, s.must, W, H));
  });

  it('şeritler: sağ, sol, üst, alt', () => {
    expect(bandsBeside(card, W, H)).toEqual([
      { x0: 250, y0: 0, x1: 900, y1: 500 }, { x0: 0, y0: 0, x1: 10, y1: 500 },
      { x0: 0, y0: 0, x1: 900, y1: 300 }, { x0: 0, y0: 456, x1: 900, y1: 500 },
    ]);
  });
});

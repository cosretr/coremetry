// sky.test — giriş gökyüzünün saf çekirdeği (operatör 2026-12-31: küçük yıldızlar, gerçek servis takımyıldızları).
import { describe, it, expect } from 'vitest';
import { mulberry32 } from './prng';
import { syntheticGraph } from './synthetic';
import {
  boxHit, buildSky, cardFade, conScale, CON_H, CON_W, discHit, driftRate, fieldR, flowPos, HUB_R, LABEL_CARD_MARGIN, LABEL_GAP, layoutSky,
  MAX_HUBS, MAX_MEMBERS, MAX_STARS, memberR, MIN_HUBS, nameBox, paceFrom, placeNames, segHit, type Box, type NameCand,
} from './sky';
import type { LoginSummaryEdge, LoginSummaryNode } from '@/lib/types';

/** Prod'a benzer: ilk gateway bağların çoğunu toplar, servisler ortak. */
function lopsided(gws: number, svcs: number) {
  const r = mulberry32(7);
  const nodes: LoginSummaryNode[] = [
    ...Array.from({ length: gws }, (_, i) => ({ id: `g${i}`, tier: 'gw' as const, weight: 1 - i * 0.05, name: `gateway-${i}` })),
    ...Array.from({ length: svcs }, (_, i) => ({ id: `s${i}`, tier: 'svc' as const, weight: r() ** 4 })),
  ];
  const edges: LoginSummaryEdge[] = [];
  for (let i = 0; i < svcs; i++) {
    edges.push({ from: 'g0', to: `s${i}`, weight: r() });
    if (r() < 0.3) edges.push({ from: `g${Math.floor(r() * gws)}`, to: `s${i}`, weight: r() * 0.4 });
    if (i) edges.push({ from: `s${Math.floor(r() * i)}`, to: `s${i}`, weight: r() * 0.5 });
  }
  return { nodes, edges };
}

describe('gökyüzü kurulumu', () => {
  const g = lopsided(8, 300), sky = buildSky(g.nodes, g.edges, 3);
  it('aynı tohum → aynı gökyüzü; farklı tohum → farklı', () => {
    expect(buildSky(g.nodes, g.edges, 3)).toEqual(sky);
    expect(buildSky(g.nodes, g.edges, 4).nodes[20].x).not.toBe(sky.nodes[20].x);
  });
  it('her gateway bir takımyıldız; yoğun gateway servislerin hepsini kapmaz', () => {
    expect(sky.cons.map(c => c.hub).sort((a, b) => a - b)).toEqual([0, 1, 2, 3, 4, 5, 6, 7]);
    for (const c of sky.cons) { expect(c.members.length).toBeGreaterThan(3); expect(c.members.length).toBeLessThanOrEqual(MAX_MEMBERS); }
    const all = sky.cons.flatMap(c => c.members);
    expect(new Set(all).size).toBe(all.length); // bir yıldız tek takımyıldızda
  });
  it('çizgiler gerçek bağlardır ve gateway\'den başlayıp bütün üyelere ulaşır', () => {
    for (const c of sky.cons) {
      const reach = new Set([c.hub]);
      for (const l of c.lines) {
        const e = sky.edges[l.edge];
        expect([e.a, e.b].sort()).toEqual([l.from, l.to].sort());
        expect(reach.has(l.from)).toBe(true);
        reach.add(l.to);
      }
      expect([...reach].sort()).toEqual([...c.members].sort());
    }
  });
  it('üyeler kutusunda kalır ve üst üste binmez', () => {
    for (const c of sky.cons) for (const i of c.members) {
      const a = sky.nodes[i];
      expect(Math.max(Math.abs(a.cx), Math.abs(a.cy))).toBeLessThanOrEqual(1 + 1e-9);
      for (const j of c.members) if (j > i) expect(Math.hypot((a.cx - sky.nodes[j].cx) * CON_W, (a.cy - sky.nodes[j].cy) * CON_H)).toBeGreaterThan(8);
    }
  });
  it('her düğüm ve servis gökyüzünde; ad ve bağ sırayla; tavan MAX_STARS', () => {
    expect(sky.nodes).toHaveLength(308);
    const s = buildSky(g.nodes, g.edges, 3, [{ w: 1, near: 0, name: 'a' }, { w: 0, near: 999 }]);
    expect(s.starNames).toEqual(['a', undefined]);
    expect(s.starNear).toEqual([0, -1]);
    expect(buildSky(g.nodes, g.edges, 3, Array.from({ length: MAX_STARS + 9 }, () => ({ w: 0.5, near: -1 }))).stars).toHaveLength(MAX_STARS);
  });
  it('parlaklık trafik sırası: ağırlıklar birbirine yakın olsa da çoğu yıldız sönük', () => {
    const s = buildSky([], [], 1, Array.from({ length: 1000 }, (_, i) => ({ w: 0.8 + i * 1e-4, near: -1 }))).stars;
    expect(s[999].m).toBe(1);
    expect(s.filter(x => x.m > 0.5).length).toBeLessThan(120);
    expect(s[10].m).toBeLessThan(s[500].m);
  });
  it('gateway yoksa bağı olan en ağır düğümler merkez; veri katmanı merkez olmaz; en çok MAX_HUBS', () => {
    const t = syntheticGraph(), none = buildSky(t.nodes.map(n => (n.tier === 'gw' ? { ...n, tier: 'svc' as const } : n)), t.edges, 1);
    expect(none.cons).toHaveLength(MIN_HUBS);
    for (const c of none.cons) expect(['db', 'queue']).not.toContain(none.nodes[c.hub].tier);
    const many = lopsided(20, 200);
    expect(buildSky(many.nodes, many.edges, 1).cons).toHaveLength(MAX_HUBS);
  });
  // Operatör 2026-12-31: "servis → servis, database olabilir … event driven Kafka ile ilgili servisler de var".
  it('zayıf bağlı da olsa her takımyıldızda veritabanı ve konu → servis zinciri görünür', () => {
    const { nodes: ns, edges: es } = lopsided(6, 200);
    for (let i = 0; i < 6; i++) {
      ns.push({ id: `d${i}`, tier: 'db', weight: 0.1 }, { id: `q${i}`, tier: 'queue', weight: 0.1 }, { id: `c${i}`, tier: 'svc', weight: 0.1 });
      es.push({ from: `g${i}`, to: `d${i}`, weight: 0.01 }, { from: `g${i}`, to: `q${i}`, weight: 0.01 }, { from: `q${i}`, to: `c${i}`, weight: 0.01 });
    }
    const s = buildSky(ns, es, 5);
    expect(s.cons).toHaveLength(6);
    for (const c of s.cons) {
      const tiers = c.members.map(i => s.nodes[i].tier);
      expect(tiers).toContain('db'); expect(tiers).toContain('queue');
      expect(c.members.length).toBeLessThanOrEqual(MAX_MEMBERS);
      expect(c.lines.some(l => s.nodes[l.from].tier === 'queue' && s.nodes[l.to].tier === 'svc')).toBe(true);
    }
  });
  it('en güçlü konunun ucu kümede doluysa zinciri tamamlanabilen konu seçilir', () => {
    const ns: LoginSummaryNode[] = [], es: LoginSummaryEdge[] = [];
    for (let g = 0; g < 6; g++) {
      const n = (id: string, tier: LoginSummaryNode['tier'], w = 0.5) => { ns.push({ id: id + g, tier, weight: w }); };
      const l = (a: string, b: string, w: number) => { es.push({ from: a + g, to: b + g, weight: w }); };
      n('gw', 'gw', 1);
      for (const x of ['A', 'B', 'C', 'D']) { n(x, 'svc'); l('gw', x, 0.9); for (const y of ['1', '2']) { n(x + y, 'svc'); l(x, x + y, 0.6); } }
      n('T1', 'queue'); n('T2', 'queue'); n('X', 'svc'); n('db', 'db');
      l('A', 'T1', 0.55); l('T1', 'B', 0.55); l('C', 'T2', 0.5); l('T2', 'X', 0.5); l('D', 'db', 0.5);
    }
    const s = buildSky(ns, es, 1);
    for (const c of s.cons) expect(c.lines.some(l => s.nodes[l.from].tier === 'queue')).toBe(true);
  });
  it('boş graf, bağsız düğüm, bilinmeyen uç ve öz-döngü patlamaz', () => {
    expect(buildSky([], [], 1).cons).toEqual([]);
    const s = buildSky([{ id: 'a', tier: 'gw', weight: NaN }], [{ from: 'a', to: 'a', weight: 1 }, { from: 'zz', to: 'a', weight: 1 }], 1);
    expect(s.cons).toEqual([]);
    expect(s.nodes[0].con).toBe(-1);
  });
  it('hiçbir yıldız 3 px yarıçapı aşmaz (operatör: "gezegenler çok büyük")', () => {
    expect(Math.max(HUB_R, memberR(1), memberR(9), fieldR(1))).toBeLessThan(3);
    expect(memberR(1)).toBeGreaterThan(memberR(0));
  });
});

describe('takımyıldız yerleşimi', () => {
  const centered = (W: number, H: number, w: number, h: number): Box => ({ l: (W - w) / 2, r: (W + w) / 2, t: (H - h) / 2, b: (H + h) / 2 });
  it.each([[1920, 1080, 340, 420], [1920, 940, 1040, 600], [1440, 800, 340, 460], [1366, 660, 1040, 560], [1100, 700, 340, 420], [2560, 1300, 1040, 600]])(
    '%ix%i, kart %ix%i: karta, birbirine, üst çubuğa ve ekran kenarına değmez', (W, H, cw, ch) => {
      const card = centered(W, H, cw, ch), k = conScale(W, H);
      const boxes = layoutSky(9, W, H, card).flatMap(p => (p ? [{ l: p.x - CON_W * k, r: p.x + CON_W * k, t: p.y - CON_H * k, b: p.y + CON_H * k }] : []));
      boxes.forEach((b, i) => {
        expect(boxHit(b, card)).toBe(false);
        expect(b.l >= 0 && b.r <= W && b.t >= 58 && b.b <= H).toBe(true);
        boxes.slice(i + 1).forEach(o => expect(boxHit(b, o)).toBe(false));
      });
      if (W - cw > 800) expect(boxes.length).toBeGreaterThanOrEqual(6);
    });
  it('kart uzayınca yeri uygun kalan takımyıldız yerinden oynamaz', () => {
    const a = layoutSky(6, 1920, 1080, centered(1920, 1080, 340, 420)), b = layoutSky(6, 1920, 1080, centered(1920, 1080, 340, 760), a);
    expect(b.slice(0, 4)).toEqual(a.slice(0, 4));
    expect(new Set(b.filter(Boolean).map(p => p!.slot)).size).toBe(b.filter(Boolean).length);
  });
  it('karta değen yıldız görünmez, ötesinde tam; kart yoksa hep tam', () => {
    const card = { l: 100, r: 200, t: 100, b: 200 };
    expect(cardFade(150, 150, 2, card)).toBe(0);
    expect(cardFade(300, 150, 2, card)).toBe(1);
    expect(cardFade(150, 150, 2, null)).toBe(1);
  });
});

describe('ad yerleşimi', () => {
  const c = (i: number, x: number, y: number, pri: 0 | 1 | 2 = 2, slot?: number): NameCand => ({ i, x, y, rad: 3, w: 80, pri, slot });
  const base = { w: 1000, h: 600, card: null, quiet: [], discs: [], segs: [] };
  it('ad kendi yıldızından LABEL_GAP uzakta; karta girmez', () => {
    for (let s = 0; s < 10; s++) expect(discHit(nameBox(c(0, 300, 300), s), { i: 0, x: 300, y: 300, r: 3 }, LABEL_GAP * 0.7)).toBe(false);
    const card = { l: 310, r: 600, t: 100, b: 500 }, out = placeNames([c(0, 300, 300)], { ...base, card });
    expect(out).toHaveLength(1);
    expect(boxHit(out[0].box, card, LABEL_CARD_MARGIN)).toBe(false);
  });
  it('çizginin ve başka yıldızın üstüne konmaz', () => {
    const seg = [300, 300, 460, 300] as const, disc = { i: 9, x: 250, y: 300, r: 4 };
    const out = placeNames([c(0, 300, 300)], { ...base, segs: [seg], discs: [disc] })[0];
    expect(segHit(out.box, seg)).toBe(false);
    expect(discHit(out.box, disc)).toBe(false);
  });
  it('segHit: içinden geçen, içinde kalan, yanından geçen', () => {
    const b = { l: 0, r: 10, t: 0, b: 10 };
    expect(segHit(b, [-5, 5, 15, 5])).toBe(true);
    expect(segHit(b, [2, 2, 4, 4])).toBe(true);
    expect(segHit(b, [-5, 12, 15, 12])).toBe(false);
    expect(segHit(b, [20, 5, 30, 5])).toBe(false);
  });
  it('adlar çakışmaz; odak önce ve hep yazılır; önceki yer korunur', () => {
    const out = placeNames([c(0, 300, 300), c(1, 305, 305, 1), c(2, 302, 302, 0)], base);
    expect(out[0].i).toBe(2);
    out.forEach((a, i) => out.slice(i + 1).forEach(b => expect(boxHit(a.box, b.box)).toBe(false)));
    const all = { l: 0, r: 1000, t: 0, b: 600 };
    expect(placeNames([c(0, 300, 300, 0), c(1, 700, 300)], { ...base, card: all }).map(p => p.i)).toEqual([0]);
    expect(placeNames([c(0, 300, 300, 2, 3)], base)[0].slot).toBe(3);
  });
});

describe('tempo', () => {
  it('tempo = son / 24 sa tepe; veri yoksa orta; kayma ve akış tempoyla hızlanır', () => {
    expect(paceFrom([10, 40, 20])).toBe(0.5);
    expect(paceFrom([5])).toBe(0.6);
    expect(paceFrom(undefined)).toBe(0.6);
    expect(paceFrom([0, 0])).toBe(0.6);
    expect(driftRate(1)).toBeGreaterThan(driftRate(0));
    expect(flowPos(0, 1, 0.5, 1)).toBeGreaterThan(flowPos(0, 1, 0.5, 0));
    expect(flowPos(0.9, 100, 1, 1)).toBeLessThan(1);
  });
});

// galaxy.test — v0.10.1928 (operatör: "veriye bağlı galaksi en iyisi").
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { mulberry32 } from './prng';
import { syntheticGraph, SYNTHETIC_SEED } from './synthetic';
import {
  buildGalaxy, depthOf, flowPos, flowSpeed, isDarkColor, nodeAlpha, nodeRadius, paceFrom, pickBackendLabels, pickLabelSet, project,
  sizeOf, spinRate, wantsLabel, DENSE_NODES, DENSE_SIZE_K, MAX_STARS, MIN_DUST, placeNames, nameBox, boxHit, discHit, cardFade, CARD_FADE, LABEL_GAP, LABEL_CARD_MARGIN, LABEL_EDGE, MAX_NAMES, LINK_EDGES, NODE_GAP, rebalanceArms, edgeVisible, MIN_ARMS, TILT0, DUST_ARM, DUST_CORE, FLOW_EDGES, alongArm, LEAD_R0, LEAD_R1, type GNode,
} from './galaxy';
import type { LoginSummaryEdge, LoginSummaryNode } from '@/lib/types';

const synth = () => { const g = syntheticGraph(SYNTHETIC_SEED); return buildGalaxy(g.nodes, g.edges, 7); };
const named = () => {
  const g = syntheticGraph(SYNTHETIC_SEED);
  return buildGalaxy(g.nodes.map((n, i) => ({ ...n, name: `svc-${i}` })), g.edges, 7);
};

describe('galaksi kurulumu', () => {
  it('aynı tohum → aynı galaksi; farklı tohum → farklı', () => {
    const g = syntheticGraph(SYNTHETIC_SEED);
    const a = buildGalaxy(g.nodes, g.edges, 7), b = buildGalaxy(g.nodes, g.edges, 7), c = buildGalaxy(g.nodes, g.edges, 8);
    expect(a.nodes.map(n => [n.r, n.th])).toEqual(b.nodes.map(n => [n.r, n.th]));
    expect(c.nodes.map(n => n.th)).not.toEqual(a.nodes.map(n => n.th));
  });
  // v0.10.1944 — kol dengesi: BFF dalları en boş kola gider (gateway'inin kolunda olmayabilir);
  // gateway'ler kendi kolunda, servis bağlı olduğu BFF ile aynı kolda.
  it('her gateway bir kol; servis BFF\'iyle aynı kolda (dal bütün kalır)', () => {
    const gx = synth();
    const gws = gx.nodes.map((n, i) => ({ n, i })).filter(x => x.n.tier === 'gw');
    expect(gx.arms).toBe(gws.length);
    expect(new Set(gws.map(x => x.n.arm)).size).toBe(gws.length);
    for (const e of gx.edges) {
      const a = gx.nodes[e.a], b = gx.nodes[e.b];
      if (a.tier === 'bff' && b.tier === 'svc' && !gx.edges.some(x => (x.a === e.b || x.b === e.b) && gx.nodes[x.a === e.b ? x.b : x.a].tier === 'gw')) {
        expect(b.arm).toBe(a.arm);
      }
    }
  });
  // Ağır düğümler (gateway dahil) kartın arkasında değil, çevresindeki görünen halkada durur.
  it('gateway\'ler ve kolun en yoğun düğümleri görünen halkada; hiçbir düğüm diskten taşmaz', () => {
    const gx = synth();
    const gws = gx.nodes.filter(n => n.tier === 'gw');
    expect(gws.every(n => n.r >= LEAD_R0 && n.r <= LEAD_R1)).toBe(true);
    for (let a = 0; a < gx.arms; a++) {
      const top = gx.nodes.filter(n => n.arm === a && n.tier === 'svc').sort((x, y) => y.weight - x.weight).slice(0, 3);
      expect(top.every(n => n.r >= LEAD_R0 && n.r <= LEAD_R1)).toBe(true);
    }
    expect(gx.nodes.every(n => n.r > 0 && n.r <= 1.01 && Number.isFinite(n.th))).toBe(true);
  });
  it('akan noktalar yalnız aynı koldaki bağlarda; alongArm iki uçta düğümün kendisi', () => {
    const gx = synth();
    expect(gx.flows.length).toBeGreaterThan(0);
    for (const i of gx.flows) expect(gx.nodes[gx.edges[i].a].arm).toBe(gx.nodes[gx.edges[i].b].arm);
    const e = gx.edges[gx.flows[0]], a = gx.nodes[e.a], b = gx.nodes[e.b];
    const p = alongArm(gx, a, b, 0), q = alongArm(gx, a, b, 1);
    expect(p.r).toBeCloseTo(a.r); expect(p.th).toBeCloseTo(a.th);
    expect(q.r).toBeCloseTo(b.r); expect(q.th).toBeCloseTo(b.th);
  });
  it('gateway yoksa en ağır düğümler kol başı olur (en az MIN_ARMS)', () => {
    const nodes: LoginSummaryNode[] = Array.from({ length: 30 }, (_, i) => ({ id: `s${i}`, tier: 'svc', weight: i / 30 }));
    const gx = buildGalaxy(nodes, [], 3);
    expect(gx.arms).toBe(MIN_ARMS);
  });
  it('boş graf, bilinmeyen uçlu kenar ve öz-döngü patlamaz', () => {
    expect(buildGalaxy([], [], 1).nodes).toEqual([]);
    const nodes: LoginSummaryNode[] = [{ id: 'a', tier: 'gw', weight: 1 }, { id: 'b', tier: 'svc', weight: 0.2 }];
    const edges: LoginSummaryEdge[] = [{ from: 'a', to: 'b', weight: 0.5 }, { from: 'zz', to: 'a', weight: 1 }, { from: 'a', to: 'a', weight: 1 }];
    expect(buildGalaxy(nodes, edges, 1).edges).toHaveLength(1);
  });
  it('toz: kol + çekirdek parçacıkları; akan nokta kenarları en ağırlar', () => {
    const gx = synth();
    expect(gx.dust.length).toBe((DUST_ARM + DUST_CORE) * 5);
    expect(gx.flows.length).toBeLessThanOrEqual(FLOW_EDGES);
    const ws = gx.flows.map(i => gx.edges[i].w);
    expect([...ws].sort((a, b) => b - a)).toEqual(ws);
  });
});

// v0.10.1928 (operatör: "gezegenlerin bir kısmı daha küçük, bir kısmı daha büyük").
describe('boyut ve parlaklık = trafik', () => {
  it('boyut geniş aralıkta: sakin servis küçük, yoğun servis büyük', () => {
    expect(sizeOf(0, 0.5)).toBeCloseTo(0.45, 2);
    expect(sizeOf(1, 0.5)).toBeCloseTo(1.95, 2);
    expect(sizeOf(1, 0.5) / sizeOf(0, 0.5)).toBeGreaterThan(4);
    const gx = synth();
    const sizes = gx.nodes.map(n => n.size);
    expect(Math.max(...sizes) / Math.min(...sizes)).toBeGreaterThan(3);
  });
  it('öndeki büyük ve parlak, odak tam opak ve büyür', () => {
    const nd = { tier: 'svc', weight: 0.5, size: 1 } as GNode;
    expect(nodeRadius(nd, 1, false)).toBeGreaterThan(nodeRadius(nd, 0, false));
    expect(nodeAlpha(nd, 1, false)).toBeGreaterThan(nodeAlpha(nd, 0, false));
    expect(nodeAlpha(nd, 0, true)).toBe(1);
    expect(nodeRadius(nd, 0.5, true)).toBeGreaterThan(nodeRadius(nd, 0.5, false));
  });
});

describe('izdüşüm ve tempo', () => {
  it('dönüş bütün galaksiyi birlikte döndürür; eğim derinlik verir', () => {
    const v = { angle: 0, tilt: TILT0, cx: 500, cy: 300, R: 400 };
    const a = project(v, 0.5, 0, 0), b = project({ ...v, angle: Math.PI / 2 }, 0.5, 0, 0);
    expect(Math.hypot(a.x - b.x, a.y - b.y)).toBeGreaterThan(10);
    const front = project(v, 0.5, Math.PI / 2, 0), back = project(v, 0.5, -Math.PI / 2, 0);
    expect(depthOf(front.z)).toBeGreaterThan(depthOf(back.z));
    expect(project(v, 0, 0, 0)).toMatchObject({ x: 500, y: 300 });
  });
  it('tempo = son / 24 sa tepe; veri yoksa orta; dönüş ve akış tempoyla hızlanır', () => {
    expect(paceFrom([10, 20, 5])).toBeCloseTo(0.25);
    expect(paceFrom([10, 20])).toBe(1);
    expect(paceFrom(undefined)).toBe(0.6);
    expect(paceFrom([7])).toBe(0.6);
    expect(paceFrom([0, 0])).toBe(0.6);
    expect(spinRate(1)).toBeGreaterThan(spinRate(0));
    expect(flowSpeed(0.5, 1)).toBeGreaterThan(flowSpeed(0.5, 0));
    const p = flowPos(0.9, 3, 0.5, 0.6);
    expect(p).toBeGreaterThanOrEqual(0); expect(p).toBeLessThan(1);
  });
  it('zemin koyuluğu (parıltı gücü)', () => {
    expect(isDarkColor('#0f1117')).toBe(true);
    expect(isDarkColor('#f2f3f5')).toBe(false);
    expect(isDarkColor('rgb(255, 255, 255)')).toBe(false);
    expect(isDarkColor('#123')).toBe(true);
    expect(isDarkColor('garip')).toBe(true);
  });
});

describe('etiketler', () => {
  it('gateway ve BFF aday; servis ve veri katmanı yalnız kümedeyse; adı olmayan hiç', () => {
    const nd = (tier: string, name?: string) => ({ tier, name, weight: 1 }) as GNode;
    expect(['gw', 'bff'].every(t => wantsLabel(nd(t, 'a'), false))).toBe(true);
    for (const t of ['svc', 'db', 'queue']) { expect(wantsLabel(nd(t, 'a'), true)).toBe(true); expect(wantsLabel(nd(t, 'a'), false)).toBe(false); }
    expect(wantsLabel(nd('gw'), true)).toBe(false);
  });
  it('veri katmanı etiketleri (v0.10.1931): her ad bir kez, en ağırında; "db"/"queue" yedek adı hiç', () => {
    const nodes = [
      { id: 'g', tier: 'gw' as const, weight: 1, name: 'api-gateway' },
      { id: 'a', tier: 'db' as const, weight: 0.4, name: 'ordersdb1' },
      { id: 'b', tier: 'db' as const, weight: 0.9, name: 'ordersdb1' },
      { id: 'c', tier: 'db' as const, weight: 0.8, name: 'db' },
      { id: 'd', tier: 'queue' as const, weight: 0.5, name: 'orders.events' },
      { id: 'e', tier: 'queue' as const, weight: 0.7, name: 'queue' },
    ];
    const gx = buildGalaxy(nodes, nodes.slice(1).map(n => ({ from: 'g', to: n.id, weight: 0.5 })), 3);
    const set = pickBackendLabels(gx);
    expect([...set].map(i => gx.nodes[i].id).sort()).toEqual(['b', 'd']);
    expect(pickBackendLabels(gx, 1).size).toBe(1);
  });
  it('rastgele etiket kümesi (v0.10.1918): yalnız adı olan servisler, tavan kadar; kaynak değişince değişir', () => {
    const gx = named();
    const a = pickLabelSet(gx, 24, mulberry32(1)), b = pickLabelSet(gx, 24, mulberry32(2));
    expect(a.size).toBe(24);
    expect([...a].every(i => gx.nodes[i].tier === 'svc')).toBe(true);
    expect([...a].sort()).not.toEqual([...b].sort());
    expect(pickLabelSet(synth(), 24, mulberry32(1)).size).toBe(0); // isimsiz kip: ad yok
  });
});

describe('yoğun grafik (v0.10.1934)', () => {
  it('çizilen düğüm DENSE_NODES\'u aşınca noktalar %15 küçülür', () => {
    const mk = (n: number) => Array.from({ length: n }, (_, i) => ({ id: `n${i}`, tier: (i < 6 ? 'gw' : 'svc') as 'gw' | 'svc', weight: 1 }));
    const maxSize = (n: number) => Math.max(...buildGalaxy(mk(n), [], 5).nodes.map(nd => nd.size));
    const top = sizeOf(1, 1);
    expect(maxSize(DENSE_NODES)).toBeGreaterThan(top * DENSE_SIZE_K);
    expect(maxSize(DENSE_NODES + 1)).toBeLessThanOrEqual(top * DENSE_SIZE_K + 1e-9);
  });
});

describe('tüm servisler: adsız yıldızlar (v0.10.1937)', () => {
  const g = syntheticGraph(SYNTHETIC_SEED);
  const base = buildGalaxy(g.nodes, g.edges, 7);
  it('yıldız yokken toz aynen, yıldız boş', () => {
    expect(base.stars.length).toBe(0);
    expect(base.dust.length / 5).toBe(DUST_ARM + DUST_CORE);
  });
  it('yıldızlar tozun yerini alır (en az MIN_DUST toz), komşusuna yakın yarıçapta durur', () => {
    const stars = Array.from({ length: 3000 }, (_, i) => ({ w: (i % 10) / 10, near: i % 2 ? 5 : -1 }));
    const gx = buildGalaxy(g.nodes, g.edges, 7, undefined, undefined, stars);
    expect(gx.stars.length / 5).toBe(3000);
    expect(gx.dust.length / 5).toBeGreaterThanOrEqual(MIN_DUST);
    expect(gx.dust.length / 5 + gx.stars.length / 5).toBeLessThanOrEqual(DUST_ARM + DUST_CORE + 2);
    for (let k = 1; k < 3000; k += 2) expect(Math.abs(gx.stars[k * 5] - gx.nodes[5].r)).toBeLessThan(0.4);
    for (let o = 3; o < gx.stars.length; o += 5) { expect(gx.stars[o]).toBeGreaterThanOrEqual(0); expect(gx.stars[o]).toBeLessThanOrEqual(1); }
  });
  it('tavan MAX_STARS; düğüm konumları yıldızlardan etkilenmez', () => {
    const many = Array.from({ length: MAX_STARS + 50 }, () => ({ w: 0.5, near: -1 }));
    const gx = buildGalaxy(g.nodes, g.edges, 7, undefined, undefined, many);
    expect(gx.stars.length / 5).toBe(MAX_STARS);
    expect(gx.nodes.map(n => [n.r, n.th])).toEqual(base.nodes.map(n => [n.r, n.th]));
  });
});

describe('ad yerleşimi (v0.10.1943)', () => {
  const c = (i: number, x: number, y: number, tier: string, weight = 0.5, w = 60) => ({ i, x, y, rad: 4, w, tier, weight });
  const base = { w: 1440, h: 860, card: null, quiet: [], discs: [] };
  const ids = (cs: Parameters<typeof placeNames>[0], o: Partial<Parameters<typeof placeNames>[1]> = {}) => placeNames(cs, { ...base, ...o }).map(p => p.i);
  it('ad kendi noktasından LABEL_GAP uzakta, kartın payına girmez', () => {
    for (let s = 0; s < 8; s++) expect(discHit(nameBox(c(0, 300, 300, 'svc'), s), { i: 0, x: 300, y: 300, r: 4 }, LABEL_GAP - 0.5)).toBe(false);
    const card = { l: 400, r: 1000, t: 200, b: 700 };
    const out = placeNames([c(0, 380, 300, 'svc'), c(1, 700, 450, 'svc')], { ...base, card });
    expect(out.map(p => p.i)).toEqual([0]); // kartın ortasındaki yazılmaz, kenardaki boş yana geçer
    expect(boxHit(out[0].box, card, LABEL_CARD_MARGIN)).toBe(false);
  });
  it('başka noktaya değen yer seçilmez; hiçbir yer yoksa ad yazılmaz, odağınki hep yazılır', () => {
    const ring = { i: 9, x: 340, y: 300, r: 5 };
    expect(discHit(placeNames([c(0, 300, 300, 'gw')], { ...base, discs: [ring] })[0].box, ring, 6)).toBe(false);
    const wall = { i: 9, x: 300, y: 300, r: 200 };
    expect(ids([c(0, 300, 300, 'gw')], { discs: [wall] })).toEqual([]);
    expect(ids([{ ...c(0, 300, 300, 'svc'), pri: 0 }], { discs: [wall] })).toEqual([0]);
  });
  it('gateway çevresinde yalnız kendi adı; ikincil adlar aralıklı ve yan kenardan uzak', () => {
    expect(ids([c(0, 300, 300, 'svc', 1), c(1, 380, 300, 'gw', 0.1)])).toEqual([1]);
    expect(ids([c(0, 300, 300, 'svc', 0.2), c(1, 400, 300, 'svc', 0.9)])).toEqual([1]);
    expect(ids([c(0, 300, 300, 'db'), c(1, 400, 300, 'bff')])).toEqual([1]);
    expect(ids([c(0, LABEL_EDGE - 5, 300, 'db')])).toEqual([]);
    expect(ids(Array.from({ length: 60 }, (_, i) => c(i, 100 + (i % 10) * 130, 100 + Math.floor(i / 10) * 130, ['bff', 'db', 'queue', 'svc'][i % 4]))).length).toBeLessThanOrEqual(MAX_NAMES);
  });
  // v0.10.2508 — odaktaki nokta (pri 0) ve bağlıları (pri 1) tür sırasının önünde yer tutar.
  it('odak ve bağlıları her türün önünde; önceki yer uygun kaldıkça korunur', () => {
    expect(ids([c(0, 300, 300, 'gw', 1), { ...c(1, 310, 302, 'svc', 0.1), pri: 1 }])[0]).toBe(1);
    expect(ids([{ ...c(0, 300, 300, 'gw', 1), pri: 1 }, { ...c(1, 310, 302, 'svc', 0.1), pri: 0 }])[0]).toBe(1);
    expect(placeNames([{ ...c(0, 300, 300, 'svc'), slot: 3 }], base)[0].slot).toBe(3);
  });
});

describe('kart kenarı, kademeler ve bağ bandı', () => {
  it('karta değen nokta görünmez, CARD_FADE ötesinde tam', () => {
    const card = { l: 400, r: 1000, t: 200, b: 700 };
    expect(cardFade(500, 300, 4, card)).toBe(0);
    expect(cardFade(1004, 300, 4, card)).toBe(0);
    expect(cardFade(1000 + 4 + 2 + CARD_FADE, 300, 4, card)).toBe(1);
    expect(cardFade(500, 300, 4, null)).toBe(1);
  });
  it('en sakin gateway bile en iri diğer noktadan büyük; yoğun servis sakin servisin iki katından büyük', () => {
    const nd = (tier: string, weight: number) => ({ tier, weight, size: sizeOf(weight, 0.5) }) as GNode;
    for (const d of [0, 0.5, 1]) {
      expect(nodeRadius(nd('gw', 0), d, false)).toBeGreaterThan(nodeRadius(nd('db', 1), d, false) * 1.25);
      expect(nodeRadius(nd('svc', 0.8), d, false)).toBeGreaterThan(nodeRadius(nd('svc', 0.2), d, false) * 2);
    }
  });
  it('çizilen bağlar kol bandında ve sınırlı; akışlar bunların alt kümesi; iri noktalar aralıklı', () => {
    const gx = synth();
    expect(gx.links.length).toBeGreaterThan(0); expect(gx.links.length).toBeLessThanOrEqual(LINK_EDGES);
    expect(gx.flows.every(i => gx.links.includes(i))).toBe(true);
    const gws = gx.nodes.filter(n => n.tier === 'gw');
    const near = gx.nodes.filter(n => n.tier !== 'gw' && n.weight > 0.5 && gws.some(g => Math.hypot(n.r * Math.cos(n.th) - g.r * Math.cos(g.th), n.r * Math.sin(n.th) - g.r * Math.sin(g.th)) < NODE_GAP));
    expect(near).toEqual([]);
  });
});

describe('kol dengesi (v0.10.1944)', () => {
  it('rebalanceArms: dallar büyükten küçüğe en boş kola; kol başları yerinde', () => {
    // 3 kol başı (0,1,2). Kol 0'ın 3 dalı: 10, 8, 2 düğüm; kol 1 ve 2'nin dalı yok.
    const arm: number[] = [0, 1, 2], branch: number[] = [-1, -1, -1];
    const add = (br: number, sz: number) => { for (let k = 0; k < sz; k++) { arm.push(0); branch.push(br); } };
    add(100, 10); add(101, 8); add(102, 2);
    const load = rebalanceArms(arm, branch, 3);
    expect(arm.slice(0, 3)).toEqual([0, 1, 2]);
    expect([...load].sort((a, b) => a - b)).toEqual([3, 9, 11]); // 10→kol0 (1+10), 8→kol1 (1+8), 2→kol2 (1+2)
    expect(new Set(arm.slice(3, 13))).toEqual(new Set([0])); // aynı dal aynı kolda
  });
  it('dengesiz grafikte hiçbir kol düğümlerin yarısından fazlasını almaz', () => {
    const nodes: { id: string; tier: 'gw' | 'bff' | 'svc'; weight: number }[] = [];
    const edges: { from: string; to: string; weight: number }[] = [];
    const gw = ['g0', 'g1', 'g2', 'g3'];
    gw.forEach(id => nodes.push({ id, tier: 'gw', weight: 1 }));
    const bffPer = [8, 1, 1, 1];
    gw.forEach((g, gi) => { for (let b = 0; b < bffPer[gi]; b++) {
      const bid = `${g}b${b}`; nodes.push({ id: bid, tier: 'bff', weight: 0.5 }); edges.push({ from: g, to: bid, weight: 1 });
      for (let s = 0; s < 6; s++) { const sid = `${bid}s${s}`; nodes.push({ id: sid, tier: 'svc', weight: 0.2 }); edges.push({ from: bid, to: sid, weight: 1 }); }
    } });
    const gx = buildGalaxy(nodes, edges, 3);
    const per = new Array(gx.arms).fill(0);
    gx.nodes.forEach(nd => { per[nd.arm]++; });
    expect(Math.max(...per) / gx.nodes.length).toBeLessThan(0.5);
  });
});

describe('sade çizgiler (v0.10.1945)', () => {
  it('kollar arası bağ yalnız odakta; aynı koldaki bağ hep', () => {
    expect(edgeVisible(1, 1, false)).toBe(true);
    expect(edgeVisible(1, 2, false)).toBe(false);
    expect(edgeVisible(1, 2, true)).toBe(true);
  });
  it('çizim kenarı edgeVisible ile süzer, akış süzülmez', () => {
    const src = readFileSync(resolve(__dirname, '../../pages/login/TopologyBackdrop.tsx'), 'utf8');
    expect(src).toContain('if (!edgeVisible(g.nodes[e.a].arm, g.nodes[e.b].arm, focus)) continue;');
    const flowLoop = src.slice(src.indexOf('for (const k of g.flows)'), src.indexOf('// düğümler: arkadan öne'));
    expect(flowLoop).not.toContain('edgeVisible');
  });
});

describe('tüm servisler düğüm (v0.10.1947)', () => {
  it('yıldız başına ad sırayla tutulur; ad yoksa undefined', () => {
    const g = syntheticGraph(SYNTHETIC_SEED);
    const gx = buildGalaxy(g.nodes, g.edges, 7, undefined, undefined, [
      { w: 0.5, near: 2, name: 'pricing-service' }, { w: 0.1, near: -1 }, { w: 0.2, near: -1, name: '' },
    ]);
    expect(gx.starNames).toEqual(['pricing-service', undefined, undefined]);
    expect(gx.stars.length / 5).toBe(gx.starNames.length);
  });
  // v0.10.1949 (operatör: "kart çıkmasına gerek yok, sadece ismi yazsa olur").
  it('üzerine gelince yalnız ad: kart ve tür satırı yok; isabet adsız yıldızı atlar', () => {
    const src = readFileSync(resolve(__dirname, '../../pages/login/TopologyBackdrop.tsx'), 'utf8');
    expect(src).not.toMatch(/hoverCard|roundRect|trafficLevel|kinds\[/);
    expect(src).toContain("if (hs && hn) want(hover, hn, hs.x, hs.y, 3, 'svc', 1, 0);");
    expect(src).toContain('if (!q || !galaxy.starNames[k] || gone.has(pos.length + k)) continue;'); // v0.10.1989 — patlayan atlanır
  });
});


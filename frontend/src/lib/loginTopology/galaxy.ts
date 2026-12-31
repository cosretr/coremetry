// galaxy — v0.10.1928 (operatör: "veriye bağlı galaksi en iyisi"; mockup
// "Login Galaksi" #galaksi). SAF galaksi çekirdeği: DOM / canvas yok.
//
// Topoloji bir sarmal galaksi olarak çizilir ve VERİYE bağlıdır:
//   - Her gateway (giriş) bir KOL; BFF'ler ve servisler kendi gateway'lerinin
//     kolu boyunca (çizgeden çok kaynaklı BFS ile en yakın gateway). Gateway
//     yoksa en ağır düğümler kol başı olur (en az MIN_ARMS kol).
//   - Düğüm boyutu ve parlaklığı = trafik (ağırlık); boyut geniş aralıkta
//     (0,45×–1,95×) — operatör: "gezegenlerin bir kısmı küçük bir kısmı büyük".
//   - Dönüş ve akan noktaların hızı = toplam throughput (`pace`, 0..1).
//   - Galaksi merkezi kartın ARKASINDA; gateway'ler ve ağır düğümler kartın çevresindeki görünen
//     halkada (LEAD_R0–LEAD_R1). Bağlar ve akan ışıklar kolu izler (alongArm), boşluğu kesmez.
//   - Disk eğik (TILT0); dönüş + eğim izdüşümü derinlik verir (öndekiler büyük
//     ve parlak). Sürükleme bütün galaksiyi BİRLİKTE döndürür / eğer.
//   - Kolların ve çekirdeğin çevresinde yıldız tozu (yalnız nokta; ad / kenar yok).
// Aynı (düğüm sırası, kenarlar, tohum) → aynı galaksi.
import type { LoginSummaryEdge, LoginSummaryNode } from '@/lib/types';
import { mulberry32 } from './prng';

const TAU = Math.PI * 2;

export const MIN_ARMS = 3;
export const MAX_ARMS = 8;
/** Sarmal sıkılığı kol sayısıyla ters orantılı: görünen halkada (r 0,6–1) kaç kol olursa olsun ~1,5 geçiş
 * kalır; kollar kopuk şerit değil kesintisiz sarmal okunur. */
export const TWIST_ARMS = 21;
/** Görünen halka: ağır düğümler (gateway dahil) bu yarıçap aralığında, kartın çevresinde durur. */
export const LEAD_R0 = 0.63;
export const LEAD_R1 = 0.98;
/** Kol başının (gateway) yarıçapı. */
const HUB_R = LEAD_R0 + (LEAD_R1 - LEAD_R0) * 0.62;
/** Kol başına halkaya dizilen ağır düğüm sayısı. */
export const LEADS_PER_ARM = 16;
/** Kol başının iki yanında boş bırakılan yarıçap payı. */
export const HUB_CLEAR = 0.03;
/** İri noktalar arası en az uzaklık (R biriminde). */
export const NODE_GAP = 0.045;
/** Açılışta en ağır gateway'in açısı (radyan): kartın sağ altı, önde. */
export const LEAD_ANGLE = 0.95;
export const DUST_ARM = 4200;
export const DUST_CORE = 900;
export const FLOW_EDGES = 40;
/** Sürekli çizilen en ağır bağ sayısı: kolu toz taşır, çizgiler yalnız dokudur. */
export const LINK_EDGES = 90;
/** Bağın iki ucunun kol çizgisinden en çok sapması (kollar arası açının oranı): dışarı taşan ya da kırılan bağ çizilmez. */
export const LINK_BAND = 0.1;
/** Kol boyunca çizilen bağ / akışın en uzun yayı (radyan). */
export const MAX_ARC = 1.9;
/** Varsayılan eğim (~62°) ve sürüklemede izin verilen aralık (radyan). */
export const TILT0 = 1.08;
export const TILT_MIN = 0.5;
export const TILT_MAX = 1.35;
/** Gateway / BFF / veri / servis taban yarıçapı (css px). */
export const BASE_R: Readonly<Record<string, number>> = { gw: 7.2, bff: 4.6, db: 4, queue: 3.9, svc: 3 };

/**
 * v0.10.1934 (operatör: 360 düğüm) — çizilen düğüm DENSE_NODES'u aşınca noktalar
 * %15 küçülür: kollar dolar ama "iri ve seyrek" görünüm (1927 şikâyeti) geri gelmez.
 */
export const DENSE_NODES = 180;
export const DENSE_SIZE_K = 0.85;

/** Veri katmanı (veritabanı ya da kuyruk). */
export const isBackendTier = (tier: string) => tier === 'db' || tier === 'queue';
/** Veri katmanında sabit etiket tavanı (v0.10.1931). */
export const MAX_BACKEND_LABELS = 12;
/** Üzerine gelinen düğümün büyüme çarpanı. */
export const FOCUS_SCALE = 1.5;

export interface GNode {
  id: string;
  tier: LoginSummaryNode['tier'];
  weight: number;
  name?: string;
  arm: number;
  /** Disk düzleminde kutupsal konum (R biriminde) ve disk kalınlığı. */
  r: number; th: number; h: number;
  /** Salınım evresi. */
  ph: number;
  /** Boyut çarpanı (trafik + düğüme özgü küçük sapma). */
  size: number;
}
export interface GEdge { a: number; b: number; w: number }
export interface Galaxy {
  nodes: GNode[];
  edges: GEdge[];
  arms: number;
  /** Sarmal: kol k'nin r yarıçapındaki açısı = phase + k/arms·2π + ln(0,18+r)·twist. */
  twist: number; phase: number;
  /** Toz: parçacık başına 5 değer (r, th, h, parlaklık, pırıltı evresi). */
  dust: Float32Array;
  /** Akan nokta çizilecek kenarlar (ağırlığa göre ilk FLOW_EDGES) ve evreleri. */
  flows: number[];
  /** Sürekli çizilen bağlar (kol bandında kalan en ağır LINK_EDGES); `flows` bunun alt kümesi. */
  links: number[];
  flowPh: number[];
  adj: number[][];
  /** v0.10.1937 — adsız servis yıldızları: yıldız başına 5 değer (r, th, h, yoğunluk, pırıltı evresi). */
  stars: Float32Array;
  /** Yoğun grafikte nokta küçültmesi (DENSE_SIZE_K ya da 1). */
  sizeK: number;
  /** v0.10.1947 — yıldız başına ad (yalnız isimli kipte; yoksa undefined); `stars` ile aynı sıra. */
  starNames: (string | undefined)[];
  /** v0.10.1973 — yıldızın bağlı olduğu düğüm (`nodes` dizini; -1 = yok); `stars` ile aynı sıra. */
  starNear: number[];
}

/** Adsız servis yıldızı girdisi: yoğunluk ve en yakın düğümün `nodes` dizini (-1 = yok). */
export interface StarIn { w: number; near: number; name?: string }
/** v0.10.1937 — istemci tavanı (sunucu da 5000) ve yıldızlar yer kaplarken korunacak en az toz. */
export const MAX_STARS = 5000;
export const MIN_DUST = 1000;

const clamp01 = (v: number) => (Number.isFinite(v) ? Math.min(1, Math.max(0, v)) : 0);

/** Boyut çarpanı: trafik geniş aralığa yayılır (0,45×–1,95×), `jitter` ∈ [0,1) düğüme özgü sapma (±%15). */
export function sizeOf(weight: number, jitter: number): number {
  return (0.45 + 1.5 * Math.pow(clamp01(weight), 0.9)) * (0.85 + 0.3 * jitter);
}

/** SAF: kol çizgisinin (sapmasız) açısı. */
export const armAngle = (g: Pick<Galaxy, 'arms' | 'twist' | 'phase'>, arm: number, r: number) =>
  g.phase + (arm / g.arms) * TAU + Math.log(0.18 + r) * g.twist;

/**
 * SAF: bağ boyunca t ∈ [0,1] noktasının (r, th, h) konumu. Aynı koldaki iki uç arasında düz kiriş yerine
 * KOL İZLENİR: r ve kol çizgisinden sapma doğrusal karışır, açı sarmaldan gelir.
 */
export function alongArm(g: Galaxy, a: GNode, b: GNode, t: number): { r: number; th: number; h: number } {
  const r = a.r + (b.r - a.r) * t;
  const oa = a.th - armAngle(g, a.arm, a.r), ob = b.th - armAngle(g, b.arm, b.r);
  return { r, th: armAngle(g, a.arm, r) + oa + (ob - oa) * t, h: a.h + (b.h - a.h) * t };
}

export function buildGalaxy(
  nodes: readonly LoginSummaryNode[], edges: readonly LoginSummaryEdge[], seed: number,
  dustArm = DUST_ARM, dustCore = DUST_CORE, starsIn: readonly StarIn[] = [],
): Galaxy {
  const rand = mulberry32(seed);
  const gauss = () => (rand() + rand() + rand() - 1.5) / 1.5;
  const n = nodes.length;
  const index = new Map<string, number>();
  nodes.forEach((nd, i) => index.set(nd.id, i));
  const gedges: GEdge[] = [];
  const adj: number[][] = nodes.map(() => []);
  for (const e of edges) {
    const a = index.get(e.from), b = index.get(e.to);
    if (a == null || b == null || a === b) continue;
    gedges.push({ a, b, w: clamp01(e.weight) });
    adj[a].push(b); adj[b].push(a);
  }

  // Kol başları: gateway'ler (ağırlığa göre); yetmezse en ağır diğer düğümler.
  const byWeight = nodes.map((nd, i) => ({ i, w: clamp01(nd.weight) + adj[i].length * 0.001 }))
    .sort((a, b) => b.w - a.w || a.i - b.i);
  let hubs = byWeight.filter(x => nodes[x.i].tier === 'gw').map(x => x.i).slice(0, MAX_ARMS);
  for (const x of byWeight) {
    if (hubs.length >= Math.min(MIN_ARMS, n)) break;
    if (!hubs.includes(x.i) && !isBackendTier(nodes[x.i].tier)) hubs.push(x.i);
  }
  if (hubs.length === 0 && n > 0) hubs = [byWeight[0].i];
  const arms = Math.max(1, hubs.length);

  // Çok kaynaklı BFS: her düğüm en yakın kol başının kolunda; hop = uzaklık.
  const arm = new Array<number>(n).fill(-1);
  const hop = new Array<number>(n).fill(0);
  const branch = new Array<number>(n).fill(-1); // kol başının hangi doğrudan komşusundan (dal) gelindi
  const queue: number[] = [];
  hubs.forEach((hIdx, k) => { arm[hIdx] = k; queue.push(hIdx); });
  for (let q = 0; q < queue.length; q++) {
    const u = queue[q];
    for (const v of adj[u]) if (arm[v] < 0) {
      arm[v] = arm[u]; hop[v] = hop[u] + 1; branch[v] = hop[u] === 0 ? v : branch[u]; queue.push(v);
    }
  }
  rebalanceArms(arm, branch, arms);
  const hubSet = new Set(hubs);
  const sizeK = n > DENSE_NODES ? DENSE_SIZE_K : 1;

  const armOf = nodes.map((_, i) => (arm[i] >= 0 ? arm[i] : i % arms)); // bağlantısız: dizine göre kol
  // Ağır düğümler GÖRÜNEN halkada: kol başına en önemli LEADS_PER_ARM düğüm (önce kol başı, sonra trafik),
  // altın oran dizisiyle halkaya eşit aralıklı; kalanlar kol boyunca rastgele. Merkez kartın arkasında kalır.
  const lead = new Map<number, number>();
  const seen = new Array<number>(arms).fill(0);
  const rank = nodes.map((nd, i) => ({ i, p: (hubSet.has(i) ? 10 : nd.tier === 'gw' ? 5 : nd.tier === 'bff' ? 0.2 : 0) + clamp01(nd.weight) }))
    .sort((x, y) => y.p - x.p || x.i - y.i);
  for (const { i } of rank) {
    const k = seen[armOf[i]]++;
    if (k < LEADS_PER_ARM) lead.set(i, (0.62 + k * 0.6180339887) % 1);
  }
  const twist = TWIST_ARMS / Math.max(MIN_ARMS, arms);
  const gap = TAU / Math.max(MIN_ARMS, arms); // iki kol arası açı: saçılma bunun oranı
  const shape = { arms, twist, phase: LEAD_ANGLE - Math.log(0.18 + HUB_R) * twist };
  const gnodes: GNode[] = nodes.map((nd, i) => {
    const a = armOf[i], u = lead.get(i);
    let r = u !== undefined ? LEAD_R0 + (LEAD_R1 - LEAD_R0) * u
      : isBackendTier(nd.tier) ? 0.45 + rand() * 0.53 : 0.26 + Math.pow(rand(), 0.7) * 0.72;
    // kol başının dibi boş kalsın: yakındakiler sınıra yığılmadan dışarı kayar
    const dr = r - HUB_R;
    if (!hubSet.has(i) && Math.abs(dr) < 2 * HUB_CLEAR) r = HUB_R + (dr < 0 ? -1 : 1) * (HUB_CLEAR + Math.abs(dr) / 2);
    return {
      id: nd.id, tier: nd.tier, weight: clamp01(nd.weight), name: nd.name, arm: a,
      r, th: armAngle(shape, a, r) + gauss() * gap * (u !== undefined ? 0.16 : 0.24),
      h: gauss() * 0.02, ph: rand() * TAU, size: sizeOf(nd.weight, rand()) * sizeK,
    };
  });

  // İri noktalar üst üste binmesin: önemliden başlayarak her biri, yer bulana dek kol boyunca kaydırılır.
  const apart = (a: GNode, b: GNode) => Math.sqrt(Math.max(0, a.r * a.r + b.r * b.r - 2 * a.r * b.r * Math.cos(a.th - b.th)));
  const settled: GNode[] = [];
  for (const { i } of rank) {
    const nd = gnodes[i];
    if (!lead.has(i) && nd.weight < 0.3) continue;
    if (!hubSet.has(i)) {
      const r0 = nd.r, side = nd.th - armAngle(shape, nd.arm, r0), lo = lead.has(i) ? LEAD_R0 : 0.26;
      const clear = () => settled.every(o => apart(nd, o) >= (o.tier === 'gw' ? NODE_GAP * 1.8 : NODE_GAP));
      for (let k = 1; k <= 24 && !clear(); k++) {
        const r = r0 + (k % 2 ? 1 : -1) * Math.ceil(k / 2) * 0.008;
        if (r >= lo && r <= LEAD_R1) { nd.r = r; nd.th = armAngle(shape, nd.arm, r) + side; }
      }
    }
    settled.push(nd);
  }

  // v0.10.1937 — gerçek servis yıldızları sentetik tozun yerini alır: toplam nokta ~aynı (en az MIN_DUST toz).
  const nStars = Math.min(MAX_STARS, starsIn.length);
  const dustTotal = dustArm + dustCore;
  if (nStars > 0 && dustTotal > 0) {
    const keep = Math.max(Math.min(MIN_DUST, dustTotal), dustTotal - nStars) / dustTotal;
    dustArm = Math.round(dustArm * keep); dustCore = Math.round(dustCore * keep);
  }
  // Toz: kol çizgisine yakın çoğunluk (sarmal belirgin) + çekirdekte yuvarlak bulut.
  const dust = new Float32Array((dustArm + dustCore) * 5);
  let o = 0;
  for (let k = 0; k < dustArm; k++) {
    const r = 0.14 + Math.pow(rand(), 0.62) * 0.92;
    const spine = rand() < 0.72; // çoğunluk kolun omurgasında yoğun, kalanı çevresinde ince pus
    const tail = Math.min(1, (1.08 - r) / 0.14); // kol ucu kesilmez, söner
    dust[o++] = r;
    dust[o++] = armAngle(shape, k % arms, r) + gauss() * gap * (spine ? 0.24 : 0.62);
    dust[o++] = gauss() * 0.025; dust[o++] = (spine ? 0.45 + rand() * 0.55 : 0.25 + rand() * 0.35) * tail; dust[o++] = rand() * TAU;
  }
  for (let k = 0; k < dustCore; k++) {
    dust[o++] = Math.abs(gauss()) * 0.22; dust[o++] = rand() * TAU;
    dust[o++] = gauss() * 0.06; dust[o++] = 0.45 + rand() * 0.55; dust[o++] = rand() * TAU;
  }

  // Akan ışıklar kolu izler: yalnız iki ucu aynı kolda ve makul yaylı bağlar (boşlukta süzülen nokta yok).
  const arc = (e: GEdge) => Math.abs(gnodes[e.a].th - gnodes[e.b].th);
  const off = (i: number) => gnodes[i].th - armAngle(shape, gnodes[i].arm, gnodes[i].r);
  const inBand = (e: GEdge) => Math.max(Math.abs(off(e.a)), Math.abs(off(e.b)), Math.abs(off(e.a) - off(e.b))) < gap * LINK_BAND;
  const links = gedges.map((e, i) => ({ i, w: e.w, ok: gnodes[e.a].arm === gnodes[e.b].arm && arc(e) > 0.12 && arc(e) < MAX_ARC && inBand(e) }))
    .filter(x => x.ok).sort((x, y) => y.w - x.w || x.i - y.i)
    .slice(0, LINK_EDGES).map(x => x.i);
  const flows = links.slice(0, FLOW_EDGES);
  const flowPh = gedges.map(() => rand());
  // Adsız servis yıldızları: bağlı olduğu düğümün kolunda, ona yakın yarıçapta; bağsızsa rastgele kol.
  const stars = new Float32Array(nStars * 5);
  const starNames: (string | undefined)[] = [];
  const starNear: number[] = [];
  let so = 0;
  for (let k = 0; k < nStars; k++) {
    const st = starsIn[k], base = st.near >= 0 ? gnodes[st.near] : undefined;
    let a: number, r: number;
    if (base) { a = base.arm; r = Math.min(1.04, Math.max(0.2, base.r + gauss() * 0.07)); }
    else { a = Math.floor(rand() * arms); r = 0.26 + Math.pow(rand(), 0.7) * 0.76; }
    stars[so++] = r;
    stars[so++] = armAngle(shape, a, r) + gauss() * gap * 0.3;
    stars[so++] = gauss() * 0.02; stars[so++] = clamp01(st.w); stars[so++] = rand() * TAU;
    starNames.push(st.name || undefined);
    starNear.push(base ? st.near : -1);
  }
  return { nodes: gnodes, edges: gedges, ...shape, dust, flows, links, flowPh, adj, stars, sizeK, starNames, starNear };
}

export interface View { angle: number; tilt: number; cx: number; cy: number; R: number }
export interface Pt { x: number; y: number; z: number }

/** Disk düzlemi (kutupsal, R biriminde) → ekran: dönüş + eğim. z ∈ [-1,1], >0 izleyiciye yakın. */
export function project(v: View, r: number, th: number, h: number): Pt {
  const a = th + v.angle;
  const x = r * Math.cos(a), y0 = r * Math.sin(a);
  const ct = Math.cos(v.tilt), st = Math.sin(v.tilt);
  return { x: v.cx + x * v.R, y: v.cy + (y0 * ct - h * st) * v.R, z: y0 * st + h * ct };
}

/** Derinlik ∈ [0,1] (0 arka, 1 ön). */
export const depthOf = (z: number) => Math.min(1, Math.max(0, (z + 1) / 2));

/** Gateway'in en küçük, diğer noktaların en büyük yarıçapı: kademeler birbirine karışmaz. */
export const GW_MIN_R = 9;
export const NODE_MAX_R = 6.4;
/** Yoğun servis orta kademeye çıkar (ağırlık 0,4 → 0,7 arası yumuşak geçiş, en çok ×1,75). */
const heavyK = (w: number) => { const u = clamp01((w - 0.4) / 0.3); return 1 + 0.75 * u * u * (3 - 2 * u); };

/** Üç kademe: gateway (tabanlı) > yoğun servis / BFF / veri > sakin servis; kademe içinde trafikle büyür. */
export function nodeRadius(nd: GNode, depth: number, focus: boolean): number {
  const persp = 0.75 + 0.35 * depth;
  const r = (BASE_R[nd.tier] ?? BASE_R.svc) * persp * nd.size * (nd.tier === 'svc' ? heavyK(nd.weight) : 1);
  return (nd.tier === 'gw' ? Math.max(GW_MIN_R * (0.94 + 0.1 * depth), r) : Math.min(NODE_MAX_R * persp, r)) * (focus ? FOCUS_SCALE : 1);
}

/** Opaklık: derinlik × trafik (sakin servis soluk); arkadaki kol da öndeki kadar okunur. Odakta tam. */
export function nodeAlpha(nd: GNode, depth: number, focus: boolean): number {
  if (focus) return 1;
  return (0.8 + 0.2 * depth) * (nd.tier === 'gw' ? 1 : 0.66 + 0.34 * Math.sqrt(clamp01(nd.weight)));
}

/** Kart kenarında kesilen nokta olmasın: karta değen ya da arkasında kalan 0, `CARD_FADE` px ötesinde 1. */
export const CARD_FADE = 12;
export function cardFade(x: number, y: number, r: number, card: Box | null): number {
  if (!card) return 1;
  const d = Math.hypot(Math.max(card.l - x, 0, x - card.r), Math.max(card.t - y, 0, y - card.b));
  const u = clamp01((d - r - 2) / CARD_FADE);
  return u * u * (3 - 2 * u);
}

/**
 * Etiket kuralı (isimli kip): gateway ve BFF her yerde aday; servis yalnız RASTGELE etiket kümesindeyse
 * (v0.10.1918), veri katmanı yalnız `pickBackendLabels` kümesindeyse (her ad BİR kez, v0.10.1931).
 * Derinlik koşulu yok: üst kollar da ad taşır; sayıyı ve aralığı `placeNames` tutar.
 */
export function wantsLabel(nd: GNode, inLabelSet: boolean): boolean {
  return !!nd.name && (nd.tier === 'gw' || nd.tier === 'bff' || inLabelSet);
}

/** Rastgele etiket kümesi: adı olan servislerden en çok `max` (Fisher–Yates; her açılışta farklı). */
export function pickLabelSet(g: Galaxy, max: number, rand: () => number): Set<number> {
  // Aday havuzu: en yoğun servisler (tavanın iki katı) — ad, gözün zaten gördüğü noktaya düşsün.
  const idx = g.nodes.map((nd, i) => ({ nd, i })).filter(x => x.nd.tier === 'svc' && !!x.nd.name)
    .sort((a, b) => b.nd.weight - a.nd.weight || a.i - b.i).slice(0, max * 2).map(x => x.i);
  for (let k = idx.length - 1; k > 0; k--) {
    const j = Math.floor(rand() * (k + 1));
    [idx[k], idx[j]] = [idx[j], idx[k]];
  }
  return new Set(idx.slice(0, max));
}

/**
 * SAF, yerinde (v0.10.1944, operatör: prod'da galaksi tek kola yığılıyordu — bir
 * gateway servislerin çoğunu topluyor). Kol başları kendi kolunda kalır; her DAL
 * (kol başının doğrudan komşusu + BFS'te onun altından ulaşılanlar) büyükten
 * küçüğe en az yüklü kola atanır. branch[i] < 0 olan düğüm (kol başı / bağsız)
 * yerinde kalır. Kol yükleri döner (test için).
 */
export function rebalanceArms(arm: number[], branch: readonly number[], arms: number): number[] {
  const load = new Array<number>(arms).fill(0);
  const size = new Map<number, number>();
  for (let i = 0; i < arm.length; i++) {
    if (branch[i] >= 0) size.set(branch[i], (size.get(branch[i]) ?? 0) + 1);
    else if (arm[i] >= 0 && arm[i] < arms) load[arm[i]]++;
  }
  const order = [...size.entries()].sort((a, b) => b[1] - a[1] || a[0] - b[0]);
  const to = new Map<number, number>();
  for (const [br, sz] of order) {
    let k = 0;
    for (let j = 1; j < arms; j++) if (load[j] < load[k]) k = j;
    to.set(br, k); load[k] += sz;
  }
  for (let i = 0; i < arm.length; i++) if (branch[i] >= 0) arm[i] = to.get(branch[i]) ?? arm[i];
  return load;
}

/**
 * SAF (v0.10.1945, operatör: kollar arası çizgiler ekranı çaprazlamasına
 * kesiyordu). Bağ çizgisi yalnız iki ucu AYNI koldaysa ya da uçlardan biri
 * odaktaysa çizilir; akan noktalar her bağda sürer.
 */
export function edgeVisible(armA: number, armB: number, focus: boolean): boolean {
  return focus || armA === armB;
}

/** Ekran kutusu (px): sol, sağ, üst, alt. */
export interface Box { l: number; r: number; t: number; b: number }
/**
 * Etiket adayı: düğüm dizini, ekran konumu, görünen yarıçap (halka dahil, px), metin genişliği, katman, ağırlık.
 * `pri`: 0 = odaktaki nokta (hep yazılır), 1 = onun bağlıları, yok = kendiliğinden ad. `slot`: önceki karedeki yeri.
 */
export interface NameCand { i: number; x: number; y: number; rad: number; w: number; tier: string; weight: number; pri?: number; slot?: number }
export interface NamePlace { i: number; slot: number; box: Box }
export interface Disc { i: number; x: number; y: number; r: number }

const LABEL_PRI: Readonly<Record<string, number>> = { gw: 0, bff: 1, db: 2, queue: 2, svc: 3 };
/** Kartın çevresinde etiket konmayan pay, ad ile kendi noktasının halkası arası boşluk, adlar arası boşluk (px). */
export const LABEL_CARD_MARGIN = 10;
export const LABEL_GAP = 9;
export const LABEL_SPACE = 12;
/** Adı yazılan noktanın ekran yan kenarına en az uzaklığı. */
export const LABEL_EDGE = 70;
export const LABEL_EDGE_GW = 24;
/** Gateway'in çevresinde yalnız kendi adı; ikincil adlar birbirinden de uzak durur. */
export const LABEL_GW_CLEAR = 130;
export const LABEL_MIN_DIST = 190;
/** Aynı anda en çok bu kadar kendiliğinden ad; tür ve ekran çeyreği başına pay (adlar bir yere yığılmaz). */
export const MAX_NAMES = 10;
const TIER_QUOTA: Readonly<Record<string, number>> = { gw: 8, bff: 2, db: 2, queue: 2, svc: 2 };
const QUADRANT_QUOTA = 2;
const LABEL_H = 14;
const SLOTS = [0, 1, 2, 3, 4, 5, 6, 7];
/** Yan yana ad en açık okunur; çapraz ancak belirgin biçimde boşsa. */
const SLOT_COST = [0, 0.1, 0.3, 0.4, 1.6, 1.7, 1.8, 1.9];

/** Adın kutusu: 0 sağ, 1 sol, 2 üst, 3 alt (ortalı), 4–7 çaprazlar. Kendi noktasından hep LABEL_GAP uzakta. */
export function nameBox(c: Pick<NameCand, 'x' | 'y' | 'rad' | 'w'>, slot: number): Box {
  const g = c.rad + LABEL_GAP, d = g * 0.72;
  const l = slot === 0 ? c.x + g : slot === 1 ? c.x - g - c.w : slot < 4 ? c.x - c.w / 2 : slot % 2 === 0 ? c.x + d : c.x - d - c.w;
  const t = slot < 2 ? c.y - LABEL_H / 2 : slot === 2 ? c.y - g - LABEL_H : slot === 3 ? c.y + g : slot < 6 ? c.y - d - LABEL_H : c.y + d;
  return { l, r: l + c.w, t, b: t + LABEL_H };
}
/** İki kutu (pay `m` ile) kesişiyor mu? */
export const boxHit = (a: Box, b: Box, m = 0) => a.r > b.l - m && a.l < b.r + m && a.b > b.t - m && a.t < b.b + m;
/** Nokta (yarıçapı ve payıyla) kutuya değiyor mu? */
export const discHit = (b: Box, d: Disc, m = 0) =>
  Math.hypot(Math.max(b.l - d.x, 0, d.x - b.r), Math.max(b.t - d.y, 0, d.y - b.b)) < d.r + m;

/**
 * SAF ad yerleşimi. Sıra: odak > bağlıları > gateway > (görünen) > BFF > veri > servis, eşitlikte ağırlık. Her ad
 * sekiz yeri dener ve başka nokta, halka, ad, kart, sakin kutu ve ekran kenarına değmeyenlerden çevresi en boş
 * olanı alır; önceki yer uygun kaldıkça korunur (dönerken titremez). Hiçbiri uymazsa ad yazılmaz (odak hariç).
 */
export function placeNames(cands: readonly NameCand[], o: { w: number; h: number; card: Box | null; quiet: readonly Box[]; discs: readonly Disc[] }): NamePlace[] {
  const sorted = [...cands].sort((a, b) => (a.pri ?? 2) - (b.pri ?? 2) || Number(b.tier === 'gw') - Number(a.tier === 'gw')
    || Number(b.slot !== undefined) - Number(a.slot !== undefined) || (LABEL_PRI[a.tier] ?? 9) - (LABEL_PRI[b.tier] ?? 9) || b.weight - a.weight || a.i - b.i);
  const gws = cands.filter(c => c.tier === 'gw');
  const out: NamePlace[] = [];
  const free: NameCand[] = [];
  const used: Record<string, number> = {}, quad = [0, 0, 0, 0];
  let auto = 0;
  for (const c of sorted) {
    const own = c.pri === undefined, second = own && c.tier !== 'gw';
    const q = (c.x < o.w / 2 ? 0 : 1) + (c.y < o.h / 2 ? 0 : 2);
    const slack = c.slot === undefined ? 1 : 0.8; // görünen ad sınırda gidip gelmesin
    if (own && (auto >= MAX_NAMES || (used[c.tier] ?? 0) >= (TIER_QUOTA[c.tier] ?? 2) || Math.min(c.x, o.w - c.x) < (second ? LABEL_EDGE : LABEL_EDGE_GW))) continue;
    if (second && (quad[q] >= QUADRANT_QUOTA
      || gws.some(g => Math.hypot(g.x - c.x, g.y - c.y) < LABEL_GW_CLEAR * slack)
      || free.some(p => Math.hypot(p.x - c.x, p.y - c.y) < LABEL_MIN_DIST * slack))) continue;
    const open = (b: Box) => b.l > 8 && b.r < o.w - 8 && b.t > 4 && b.b < o.h - 6
      && !(o.card && boxHit(b, o.card, LABEL_CARD_MARGIN)) && !o.quiet.some(x => boxHit(b, x, 6)) && !out.some(p => boxHit(b, p.box, own ? LABEL_SPACE : 3));
    const hits = (b: Box, m: number) => { let n = 0; for (const d of o.discs) if (d.i !== c.i && discHit(b, d, m)) n++; return n; };
    let best = -1, cost = Infinity;
    if (c.slot !== undefined) { const b = nameBox(c, c.slot); if (open(b) && hits(b, 3) === 0) best = c.slot; }
    if (best < 0) for (const s of SLOTS) {
      const b = nameBox(c, s);
      if (!open(b)) { if (c.pri === 0 && cost > 1e5 + s) { best = s; cost = 1e5 + s; } continue; }
      const near = hits(b, 6);
      if (near > 0 && own) continue;
      const k = near * 100 + hits(b, 18) + SLOT_COST[s];
      if (k < cost) { cost = k; best = s; }
    }
    if (best < 0) continue;
    out.push({ i: c.i, slot: best, box: nameBox(c, best) });
    if (!own) continue;
    auto++; used[c.tier] = (used[c.tier] ?? 0) + 1;
    if (second) { quad[q]++; free.push(c); }
  }
  return out;
}

/**
 * Veri katmanı etiket kümesi (v0.10.1931): her ad için yalnız EN AĞIR düğüm;
 * genel yedek adlar ("db", "queue") hiç etiket almaz; en çok `max`, ağırlığa göre.
 */
export function pickBackendLabels(g: Galaxy, max: number = MAX_BACKEND_LABELS): Set<number> {
  const best = new Map<string, number>();
  g.nodes.forEach((nd, i) => {
    if (!isBackendTier(nd.tier) || !nd.name || nd.name === 'db' || nd.name === 'queue') return;
    const cur = best.get(nd.name);
    if (cur == null || g.nodes[cur].weight < nd.weight) best.set(nd.name, i);
  });
  return new Set([...best.values()].sort((a, b) => g.nodes[b].weight - g.nodes[a].weight || a - b).slice(0, max));
}

/**
 * Throughput temposu ∈ [0,1]: son değer / 24 saatin tepesi (yoğun saatte 1,
 * gece düşük). Veri yoksa 0,6 (orta tempo).
 */
export function paceFrom(values: readonly number[] | undefined): number {
  const v = (values ?? []).filter(x => Number.isFinite(x) && x >= 0);
  if (v.length < 2) return 0.6;
  const max = Math.max(...v);
  return max > 0 ? clamp01(v[v.length - 1] / max) : 0.6;
}

/** Kendiliğinden dönüş hızı (rad/sn): tempo arttıkça hızlanır (0,008–0,024). */
export const spinRate = (pace: number) => 0.016 * (0.5 + clamp01(pace));

/** Akan noktanın hızı (tur/sn): kenar ağırlığı × tempo. */
export const flowSpeed = (edgeW: number, pace: number) => (0.04 + 0.08 * clamp01(edgeW)) * (0.6 + clamp01(pace));

/** Kenar boyunca akan noktanın [0,1) konumu. */
export function flowPos(ph: number, tSec: number, edgeW: number, pace: number): number {
  const p = ph + tSec * flowSpeed(edgeW, pace);
  return p - Math.floor(p);
}

/** Zemin rengi koyu mu (`#rgb`, `#rrggbb`, `rgb()/rgba()`)? Parıltı gücü buna göre. Ayrıştırılamazsa koyu. */
export function isDarkColor(color: string): boolean {
  const c = color.trim();
  let r: number, g: number, b: number;
  const hex = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(c);
  if (hex) {
    const v = hex[1].length === 3 ? hex[1].split('').map(x => x + x).join('') : hex[1];
    r = parseInt(v.slice(0, 2), 16); g = parseInt(v.slice(2, 4), 16); b = parseInt(v.slice(4, 6), 16);
  } else {
    const m = /^rgba?\(\s*([\d.]+)[\s,]+([\d.]+)[\s,]+([\d.]+)/i.exec(c);
    if (!m) return true;
    r = +m[1]; g = +m[2]; b = +m[3];
  }
  return (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255 < 0.45;
}

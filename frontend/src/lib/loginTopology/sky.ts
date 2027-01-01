// sky — giriş ekranının gökyüzü (operatör 2026-12-31: "galaksi gezegenler çok büyük olmuş, beğenmedim …
// uzay olabilir"; mockup docs/frontend/mockups/login-uzay.html, seçilen A: Takımyıldızlar, koyu gökyüzü).
// SAF çekirdek: DOM / canvas yok. Çizim pages/login/TopologyBackdrop.tsx'te.
//
//   - Her TAKIMYILDIZ bir servis (önce gateway) ve ona DOĞRUDAN bağlı olanlar: servis, veritabanı, Kafka konusu. Tek adım
//     (operatör 2027-01-01: "normal 1 hoplu topolojileri gözüksün"); çizgiler gerçek bağlardır.
//   - Kalan her düğüm ve servis arka plandaki gökyüzünde küçük bir yıldızdır: çoğu sönük, azı parlak
//     (parlaklık = trafik SIRASI; ağırlık dağılımı nasıl olursa olsun gökyüzü aynı dengede kalır).
//   - Takımyıldızlar kartın ÇEVRESİNDEKİ yuvalara oturur; yuvası kartla çakışan kaydırılır ya da çizilmez.
// Aynı (düğüm sırası, kenarlar, tohum) → aynı gökyüzü.
import type { LoginSummaryEdge, LoginSummaryNode } from '@/lib/types';
import { mulberry32 } from './prng';

const TAU = Math.PI * 2;

export const MIN_HUBS = 6;
export const MAX_HUBS = 9;
/** Bir takımyıldızdaki en çok yıldız (merkez dahil). */
export const MAX_MEMBERS = 9;
/** Bu kadar doğrudan bağı olan merkez önce seçilir: tek çizgilik takımyıldız bir şey anlatmaz. */
const HUB_MIN_LINKS = 3;
/** Takımyıldızın yarı eni / boyu (css px, ölçek 1). */
export const CON_W = 150;
export const CON_H = 88;
/** Adsız süs yıldızları: gökyüzü boş kalmasın. */
export const FILLER = 500;
/** İstemci tavanı (sunucu da 5000). */
export const MAX_STARS = 5000;

const clamp01 = (v: number) => (Number.isFinite(v) ? Math.min(1, Math.max(0, v)) : 0);
/** Veri katmanı (veritabanı ya da kuyruk). */
export const isBackendTier = (tier: string) => tier === 'db' || tier === 'queue';

/** Gökyüzündeki bir yıldızın yeri: ekran oranı (x, y), derinlik (kayma payı), pırıltı evresi, parlaklık 0..1. */
export interface Spot { x: number; y: number; z: number; ph: number; m: number }
export interface SNode extends Spot {
  id: string; tier: LoginSummaryNode['tier']; weight: number; name?: string;
  /** Takımyıldız dizini (-1 = gökyüzünde tek yıldız) ve onun içindeki yeri (−1..1). */
  con: number; cx: number; cy: number;
}
export interface SEdge { a: number; b: number; w: number }
export interface Constellation {
  hub: number; members: number[];
  /** Çizilen bağlar (`edges` dizini): hepsi merkezden çıkar (`from` = `hub`). */
  lines: { edge: number; from: number; to: number; ph: number }[];
  /** Salınım evresi. */
  ph: number;
}
export interface Sky {
  nodes: SNode[]; edges: SEdge[]; cons: Constellation[];
  /** Düğüm dışındaki servisler (adı yalnız isimli kipte) ve bağlı oldukları düğüm (-1 = yok). */
  stars: Spot[]; starNames: (string | undefined)[]; starNear: number[];
  filler: Spot[];
}
/** Servis yıldızı girdisi: yoğunluk ve en yakın düğümün `nodes` dizini (-1 = yok). */
export interface StarIn { w: number; near: number; name?: string }

export function buildSky(
  nodes: readonly LoginSummaryNode[], edges: readonly LoginSummaryEdge[], seed: number,
  starsIn: readonly StarIn[] = [], fillerCount = FILLER,
): Sky {
  const rand = mulberry32(seed);
  const n = nodes.length;
  const index = new Map(nodes.map((nd, i) => [nd.id, i]));
  const es: SEdge[] = [];
  const adj: { to: number; w: number; e: number }[][] = nodes.map(() => []);
  for (const e of edges) {
    const a = index.get(e.from), b = index.get(e.to);
    if (a == null || b == null || a === b) continue;
    const w = clamp01(e.weight);
    adj[a].push({ to: b, w, e: es.length }); adj[b].push({ to: a, w, e: es.length });
    es.push({ a, b, w });
  }

  // Merkezler: yeterli bağı olanlar önce, aralarında gateway'ler, sonra ağırlık.
  const isGw = (i: number) => nodes[i].tier === 'gw';
  const rich = (i: number) => new Set(adj[i].map(x => x.to)).size >= HUB_MIN_LINKS;
  const ranked = nodes.map((_, i) => i).filter(i => adj[i].length > 0 && !isBackendTier(nodes[i].tier))
    .sort((a, b) => Number(rich(b)) - Number(rich(a)) || Number(isGw(b)) - Number(isGw(a)) || clamp01(nodes[b].weight) - clamp01(nodes[a].weight) || a - b);
  const hubs: number[] = [];
  for (const i of ranked) {
    if (hubs.length >= MAX_HUBS || (!isGw(i) && hubs.length >= MIN_HUBS)) continue;
    // Az bağlı servis, seçilmiş bir merkezin komşusuysa onun yıldızı olarak kalır.
    if (rich(i) || !adj[i].some(x => hubs.includes(x.to))) hubs.push(i);
  }

  // Takımyıldızlar sırayla birer yıldız büyür: yoğun bir gateway ortak servislerin hepsini kapmaz.
  const con = new Array<number>(n).fill(-1);
  const grown: Constellation[] = hubs.map((h, k) => { con[h] = k; return { hub: h, members: [h], lines: [], ph: rand() }; });
  /** `k`. takımyıldızın merkezine en güçlü uygun doğrudan komşuyu ekler. */
  const attach = (k: number, fits: (i: number) => boolean): boolean => {
    const c = grown[k];
    if (c.members.length >= MAX_MEMBERS) return false;
    let best: { to: number; w: number; e: number } | null = null;
    for (const x of adj[c.hub]) {
      if (con[x.to] < 0 && fits(x.to) && (!best || x.w > best.w || (x.w === best.w && x.to < best.to))) best = x;
    }
    if (!best) return false;
    con[best.to] = k;
    c.members.push(best.to); c.lines.push({ edge: best.e, from: c.hub, to: best.to, ph: rand() });
    return true;
  };
  const grow = (limit: number) => {
    for (let grew = true; grew;) {
      grew = false;
      grown.forEach((c, k) => { if (c.members.length < limit && attach(k, () => true)) grew = true; });
    }
  };
  // Son iki yer ayrılır: doğrudan bağlı bir veritabanı ve bir Kafka konusu varsa görünsün (operatör 2026-12-31).
  // Bağı olmayanın yeri yine en güçlü komşuyla dolar.
  grow(MAX_MEMBERS - 2);
  grown.forEach((c, k) => {
    for (const tier of ['db', 'queue']) if (!c.members.some(i => nodes[i].tier === tier)) attach(k, i => nodes[i].tier === tier);
  });
  grow(MAX_MEMBERS);
  // Komşusu kalmayan merkez gökyüzüne döner: çizgisiz takımyıldız olmaz.
  con.fill(-1);
  const cons = grown.filter(c => c.lines.length > 0);
  cons.forEach((c, k) => { for (const i of c.members) con[i] = k; });

  // Merkezden açılan dallar: eşit açı payı, farklı uzunluk (tekerlek değil takımyıldız görünsün).
  const px = new Array<number>(n).fill(0), py = new Array<number>(n).fill(0);
  for (const c of cons) {
    const a0 = rand() * TAU, step = TAU / c.lines.length;
    c.lines.forEach((l, i) => {
      const a = a0 + (i + (rand() - 0.5) * 0.35) * step, r = 0.6 + 0.4 * rand();
      px[l.to] = Math.cos(a) * r; py[l.to] = Math.sin(a) * r;
    });
    // Kutuya ortala ve yay: az üyeli takımyıldız da okunur boyda, hiçbiri kutusundan taşmaz.
    const xs = c.members.map(i => px[i]), ys = c.members.map(i => py[i]);
    const fit = (v: number[]) => { const lo = Math.min(...v), hi = Math.max(...v), half = (hi - lo) / 2; return { mid: (lo + hi) / 2, k: half > 0 ? Math.min(1.7, 1 / half) : 1 }; };
    const fx = fit(xs), fy = fit(ys);
    for (const i of c.members) { px[i] = (px[i] - fx.mid) * fx.k; py[i] = (py[i] - fy.mid) * fy.k; }
  }

  // Parlaklık = trafik sırası (en yoğun 1): yüzde birkaçı parlak, gerisi sönük.
  const nStars = Math.min(MAX_STARS, starsIn.length);
  const all = [...nodes.map(x => clamp01(x.weight)), ...starsIn.slice(0, nStars).map(s => clamp01(s.w))];
  const m = new Array<number>(all.length).fill(0);
  all.map((w, i) => ({ w, i })).sort((a, b) => a.w - b.w || b.i - a.i).forEach((x, k) => { m[x.i] = ((k + 1) / all.length) ** 6; });
  const spot = (mag: number): Spot => ({ x: rand(), y: rand(), z: 0.35 + 0.65 * rand(), ph: rand() * TAU, m: mag });
  return {
    nodes: nodes.map((nd, i) => ({ ...spot(m[i]), id: nd.id, tier: nd.tier, weight: clamp01(nd.weight), name: nd.name || undefined, con: con[i], cx: px[i], cy: py[i] })),
    edges: es, cons,
    stars: starsIn.slice(0, nStars).map((_, k) => spot(m[n + k])),
    starNames: starsIn.slice(0, nStars).map(s => s.name || undefined),
    starNear: starsIn.slice(0, nStars).map(s => (s.near >= 0 && s.near < n ? s.near : -1)),
    filler: Array.from({ length: fillerCount }, () => spot(0.02 * rand())),
  };
}

/** Ekran kutusu (px): sol, sağ, üst, alt. */
export interface Box { l: number; r: number; t: number; b: number }
/** İki kutu (pay `m` ile) kesişiyor mu? */
export const boxHit = (a: Box, b: Box, m = 0) => a.r > b.l - m && a.l < b.r + m && a.b > b.t - m && a.t < b.b + m;

/** Yuvalar (ekran oranı), en yoğun takımyıldızdan başlayarak: köşeler önce, ekran dengeli dolsun. */
export const SLOTS: readonly (readonly [number, number])[] = [
  [0.13, 0.21], [0.87, 0.25], [0.17, 0.81], [0.73, 0.84], [0.36, 0.17], [0.65, 0.16], [0.1, 0.53], [0.89, 0.56], [0.41, 0.89]];
/** Üst çubuk, sol alt durum satırı ve yan kenar payı (px). */
const PAD_X = 34, PAD_TOP = 72, PAD_BOTTOM = 58, CARD_PAD = 22;

/** Takımyıldız ölçeği: dar pencerede küçülür. */
export const conScale = (w: number, h: number) => Math.min(1.2, Math.max(0.6, Math.min(w / 1650, h / 900)));

/** Takımyıldızın yuvası (SLOTS dizini) ve merkezi (px). */
export interface Place { slot: number; x: number; y: number }
/**
 * SAF yerleşim: takımyıldız → yeri ya da null. Ekrana sığdırılır; kartla çakışan yuva karttan dışarı kaydırılır,
 * yine çakışıyorsa (geniş kart, kısa ekran) ya da öncekine biniyorsa kullanılmaz. Yuvası hâlâ uygun olan
 * takımyıldız yerinde kalır (`prev`): kart uzayınca bütün gökyüzü yer değiştirmesin.
 */
export function layoutSky(count: number, w: number, h: number, card: Box | null, prev: readonly (Place | null)[] = []): (Place | null)[] {
  const k = conScale(w, h), hw = CON_W * k, hh = CON_H * k;
  const clampX = (x: number) => Math.min(w - PAD_X - hw, Math.max(PAD_X + hw, x));
  const clampY = (y: number) => Math.min(h - PAD_BOTTOM - hh, Math.max(PAD_TOP + hh, y));
  const boxAt = (x: number, y: number): Box => ({ l: x - hw, r: x + hw, t: y - hh, b: y + hh });
  const free: Place[] = [];
  const ok = (x: number, y: number) => !(card && boxHit(boxAt(x, y), card, CARD_PAD)) && !free.some(p => boxHit(boxAt(x, y), boxAt(p.x, p.y), 8));
  SLOTS.forEach(([fx, fy], slot) => {
    const x = clampX(fx * w), y = clampY(fy * h);
    const tries: [number, number][] = [[x, y]];
    if (card) {
      tries.push([x, clampY(y < h / 2 ? card.t - CARD_PAD - hh : card.b + CARD_PAD + hh)],
        [clampX(x < w / 2 ? card.l - CARD_PAD - hw : card.r + CARD_PAD + hw), y]);
    }
    const hit = tries.find(([a, b]) => ok(a, b));
    if (hit) free.push({ slot, x: hit[0], y: hit[1] });
  });
  const out: (Place | null)[] = Array.from({ length: count }, (_, i) => {
    const at = prev[i] ? free.findIndex(p => p.slot === prev[i]!.slot) : -1;
    return at >= 0 ? free.splice(at, 1)[0] : null;
  });
  return out.map(p => p ?? free.shift() ?? null);
}

/** Yıldızın yarıçapı (css px): gateway sabit, takımyıldız üyesi trafikle, gökyüzü parlaklıkla. Hiçbiri 3 px'i aşmaz. */
export const HUB_R = 2.9;
export const memberR = (weight: number) => 1.2 + 1.1 * clamp01(weight);
export const fieldR = (m: number) => 0.5 + 1.3 * clamp01(m);
/** Gökyüzü yıldızının opaklığı. */
export const fieldAlpha = (m: number) => 0.24 + 0.7 * Math.sqrt(clamp01(m));

/** Kart kenarında kesilen yıldız olmasın: karta değen ya da arkasında kalan 0, `CARD_FADE` px ötesinde 1. */
export const CARD_FADE = 12;
export function cardFade(x: number, y: number, r: number, card: Box | null): number {
  if (!card) return 1;
  const d = Math.hypot(Math.max(card.l - x, 0, x - card.r), Math.max(card.t - y, 0, y - card.b));
  const u = clamp01((d - r - 2) / CARD_FADE);
  return u * u * (3 - 2 * u);
}

// ── Adlar ───────────────────────────────────────────────────────────────────
/**
 * Ad adayı: düğüm dizini, ekran konumu, görünen yarıçap (px), metin genişliği.
 * `pri`: 0 = odaktaki yıldız (hep yazılır), 1 = onun bağlıları, 2 = takımyıldızın gateway'i. `slot`: önceki karedeki yeri.
 */
export interface NameCand { i: number; x: number; y: number; rad: number; w: number; pri: 0 | 1 | 2; slot?: number }
export interface NamePlace { i: number; slot: number; box: Box }
export interface Disc { i: number; x: number; y: number; r: number }
export type Seg = readonly [number, number, number, number];

/** Kart payı, ad ile kendi yıldızı ve adlar arası boşluk (px). */
export const LABEL_CARD_MARGIN = 10;
export const LABEL_GAP = 8;
export const LABEL_SPACE = 10;
const LABEL_H = 14;
/** 0 sağ, 1 sol, 2 üst, 3 alt, 4–7 çaprazlar, 8 uzak üst, 9 uzak alt. */
const NAME_SLOTS = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9];

export function nameBox(c: Pick<NameCand, 'x' | 'y' | 'rad' | 'w'>, slot: number): Box {
  const g = c.rad + LABEL_GAP, d = g * 0.72;
  const side = slot < 4 || slot > 7 ? slot : -1;
  const l = slot === 0 ? c.x + g : slot === 1 ? c.x - g - c.w : side >= 0 ? c.x - c.w / 2 : slot % 2 === 0 ? c.x + d : c.x - d - c.w;
  const t = slot < 2 ? c.y - LABEL_H / 2 : slot === 2 ? c.y - g - LABEL_H : slot === 3 ? c.y + g
    : slot === 8 ? c.y - g - 14 - LABEL_H : slot === 9 ? c.y + g + 14 : slot < 6 ? c.y - d - LABEL_H : c.y + d;
  return { l, r: l + c.w, t, b: t + LABEL_H };
}
/** Yıldız (yarıçapı ve payıyla) kutuya değiyor mu? */
export const discHit = (b: Box, d: Disc, m = 0) =>
  Math.hypot(Math.max(b.l - d.x, 0, d.x - b.r), Math.max(b.t - d.y, 0, d.y - b.b)) < d.r + m;
/** Çizgi parçası kutudan geçiyor mu (Liang–Barsky)? */
export function segHit(b: Box, [x1, y1, x2, y2]: Seg, m = 0): boolean {
  let t0 = 0, t1 = 1;
  const dx = x2 - x1, dy = y2 - y1;
  for (const [p, q] of [[-dx, x1 - b.l + m], [dx, b.r + m - x1], [-dy, y1 - b.t + m], [dy, b.b + m - y1]]) {
    if (p === 0) { if (q < 0) return false; continue; }
    const t = q / p;
    if (p < 0) t0 = Math.max(t0, t); else t1 = Math.min(t1, t);
    if (t0 > t1) return false;
  }
  return true;
}

/**
 * SAF ad yerleşimi: odak > bağlıları > gateway'ler. Ad kartın, sakin kutuların, başka adın ve ekran kenarının
 * üstüne konmaz; yıldıza ve çizgiye değmeyen ilk yer seçilir, önceki yer uygun kaldıkça korunur (titremez).
 * Temiz yer yoksa en az değen yer alınır; hiç açık yer yoksa ad yazılmaz (odak hariç).
 */
export function placeNames(cands: readonly NameCand[], o: { w: number; h: number; card: Box | null; quiet: readonly Box[]; discs: readonly Disc[]; segs: readonly Seg[] }): NamePlace[] {
  const out: NamePlace[] = [];
  for (const c of [...cands].sort((a, b) => a.pri - b.pri || a.i - b.i)) {
    const open = (b: Box) => b.l > 8 && b.r < o.w - 8 && b.t > 4 && b.b < o.h - 6
      && !(o.card && boxHit(b, o.card, LABEL_CARD_MARGIN)) && !o.quiet.some(x => boxHit(b, x, 6)) && !out.some(p => boxHit(b, p.box, c.pri === 2 ? LABEL_SPACE : 3));
    const touches = (b: Box) => o.discs.filter(d => d.i !== c.i && discHit(b, d, 3)).length + o.segs.filter(s => segHit(b, s, 1)).length;
    let best = -1, cost = Infinity;
    for (const s of c.slot === undefined ? NAME_SLOTS : [c.slot, ...NAME_SLOTS]) {
      const b = nameBox(c, s);
      const k = open(b) ? touches(b) : c.pri === 0 ? 1e6 : Infinity;
      if (k < cost) { cost = k; best = s; }
      if (cost === 0) break;
    }
    if (best >= 0) out.push({ i: c.i, slot: best, box: nameBox(c, best) });
  }
  return out;
}

// ── Tempo ───────────────────────────────────────────────────────────────────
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
/** Gökyüzünün kendiliğinden kayması (px/sn, en yakın yıldız): tempo arttıkça hızlanır. */
export const driftRate = (pace: number) => 1.6 * (0.5 + clamp01(pace));
/** Akan ışığın hızı (tur/sn): bağ ağırlığı × tempo. */
export const flowSpeed = (edgeW: number, pace: number) => (0.06 + 0.1 * clamp01(edgeW)) * (0.6 + clamp01(pace));
/** Bağ boyunca akan ışığın [0,1) konumu. */
export function flowPos(ph: number, tSec: number, edgeW: number, pace: number): number {
  const p = ph + tSec * flowSpeed(edgeW, pace);
  return p - Math.floor(p);
}

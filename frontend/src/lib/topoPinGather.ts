// topoPinGather.ts — odak kipi "yerinde toplanma" (Öneri A), SAF.
//
// Operatör 2026-12-18: "Topolojide bir servis seçtiğimde downstream karışık
// gözükebiliyor; servis isimleri seçilene göre hareket etse ve onu gösterse."
// Onaylı mockup: docs/frontend/mockups/topoloji-secim-toplanma.html (A).
//
// Sorun: odak dışı bir düğüm sabitlenince ilgisizler sönüyor ama ilgili piller
// taban yerlerinde, sönüklerin arasına dağılmış kalıyordu (uzun çapraz kenar,
// kırpık ad). Bu çekirdek taban odak yerleşimini (lib/topoFocusLayout) + bileşenin
// aydınlık kümesini (1-hop ∪ odağa yol) alır, toplanmış yerleşimi döndürür:
//
//  • SÜTUN değişmez (x = hop). Her sütunda aydınlık piller taban sırasında,
//    satır adımıyla TEK bitişik blok; blok sabitlenen pilin satırına ortalanır,
//    taban dikey aralığına ([PAD_Y, lh − PAD_Y]) kıstırılır (operatör: en üstteki
//    servis seçilince seçilen yerinde kalır, blok aşağıya yerleşir). Sabitlenen
//    pilin kendi sütununda blok, pil KIPIRDAMAYACAK biçimde hizalanır.
//  • SÖNÜK piller ("+N more" dahil; o hep bloğun altında, sütunun sonunda) taban
//    sırasını korur ve yalnız yer açacak kadar, bloktan uzağa kayar. Üst/alt
//    bölünme toplam kaymayı en aza indirir; üstte başlık satırının altında kalan
//    yer kadar pil durur, artan aşağı taşar. Taban aralığı ≥ pitch olduğundan
//    açgözlü kıstırma noktasal en az kaymadır (PAV'a gerek kalmaz). Tuvalin
//    üstüne/soluna hiçbir şey eklenmez → taban koordinatları ve görünüm (viewport)
//    aynı kalır, sabitlenen pil ekranda yerinden oynamaz.
//  • GENİŞLİK: aydınlık pil tam ada kadar büyür (en dış sütun 260, iç 240 px),
//    odaktan UZAĞA — odağa bakan kenar ve o taraftaki oluk yerinde. Odak, sönük
//    ve "+N more" PILL_W kalır. Ölçüm çağıranındır (`naturalWidth`); çekirdek DOM bilmez.
//  • ROTA: sınıf tabandaki sınıf (flow / peer / skip / back). Uçlar pil kenarında.
//    Sütunda dışa genişleyen pil varsa uç, sütunun en geniş kenarına düz saplamayla
//    çıkar (çapraz kısım olukta). Peer yayı aradaki geniş pilleri de aşar.
//  • TAŞMA BİLİNÇLİ: lw/lh TABAN kalır. Aşağı itilen sönükler ve en dış sütunda
//    genişleyen piller çerçevenin dışına düşebilir (.gathered: svg overflow
//    visible, kırpılmaz). Çerçeveyi büyütmek görünüm imzasını (sig) değiştirir →
//    yeniden sığdırma → sabitlenen pil ekranda kayardı (operatör kuralı 4).
//    İki ucu aydınlık ve ÇİZİLEN atlayan kenar (sabitlenen düğümün kendi kenarı,
//    ya da "Yan bağlantılar" açıkken hepsi), geçtiği sütunların aydınlık bloğunun
//    hemen üstünde/altında düz bir şeritten geçer ([a, p1, p2, b]; edgePathD eşit
//    y'li ara parçayı doğru çizer); o şeride sönük pil girmez. Öbür kenarlar
//    taban kuralıyla, yer değiştiren uçlarını izler.
//
// Nitelikli pin yoksa (pin yok, pin = odak, "+N more", grafta yok, küme yok)
// taban nesnesi AYNEN döner — mevcut yerleşim testleri ve çıktısı bayt bayt aynı.
// DETERMİNİZM: her sıra (taban y, ad) ile; çıktı girdi sırasından bağımsız.

import { ROW_PITCH, NODE_H_FOCUS } from './topoLayout';
import type { TopoPt } from './topoArrow';
import type { Viewport } from './topoViewport';
import {
  FULL_METRICS, PAD_Y, HEADER_H, PEER_BULGE, PORT_STEP, PORT_SPREAD_MAX,
  isMoreNode, xOfCol,
  type FocusBracket, type FocusColumn, type FocusEdgeGeom, type FocusLayoutEdge, type FocusLayoutResult,
} from './topoFocusLayout';

export const GATHER_CAP_OUTER = 260; // en dış sütunda tam ad için pil genişliği tavanı
export const GATHER_CAP_INNER = 240; // iç sütunlarda (olukta en az 40 px kalır)
export const GATHER_LANE = 30;       // aydınlık atlayan kenarın şerit yüksekliği
export const GATHER_LANE_PAD = 12;   // düz şerit geçtiği pillerden bu kadar taşar
export const GATHER_ARC_PAD = 6;     // peer yayı aradaki pilin dış kenarından en az bu kadar öte
/**
 * Pilin ad dışı yatay payı (globals.css .topo-node): dolgu 11 ×2 + kenarlık 1 ×2
 * + tür ikonu 16 + aralık 8 + 2 px ölçüm payı. Doğal genişlik = ad metni + bu pay.
 */
export const PILL_CHROME = 50;

export interface PinGatherInput {
  base: FocusLayoutResult;
  colOf: ReadonlyMap<string, number>;
  focus: string;
  pinned: string | null | undefined;
  /** bileşenin sönümde kullandığı küme: 1-hop ∪ odağa yol */
  lit: ReadonlySet<string> | null | undefined;
  edges: readonly FocusLayoutEdge[];
  /** tam adı gösteren pil genişliği (px); kaydı olmayan pil büyümez */
  naturalWidth?: ReadonlyMap<string, number>;
  /**
   * "Yan bağlantılar" açık mı. Kapalıyken yalnız sabitlenen düğümün KENDİ atlayan
   * kenarları çizilir; şerit yalnız çizilen kenara ayrılır (görünmeyen kenar için
   * sönük pil yerinden edilmez).
   */
  showSecondary?: boolean;
  pitch?: number;
}
export interface GatherEdgeGeom extends FocusEdgeGeom {
  /** aynı düz şeridi paylaşan aydınlık atlayan kenarların etiket yeri (üst üste binmesin) */
  label?: TopoPt;
}
/** Toplanmış yerleşim: `pos` pil kutusunun MERKEZİ, `widths` her pilin genişliği. */
export interface GatheredLayout extends Omit<FocusLayoutResult, 'edges'> {
  edges: Map<string, GatherEdgeGeom>;
  widths?: Map<string, number>;
}
export interface TopoRect { x0: number; y0: number; x1: number; y1: number }

const cmpStr = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);

export function gatherPinned(input: PinGatherInput): GatheredLayout {
  const { base, colOf, focus, pinned, lit } = input;
  if (!pinned || !lit || pinned === focus || isMoreNode(pinned) || !base.pos.has(pinned)) return base;
  const pitch = input.pitch ?? ROW_PITCH;
  const pillW = base.metrics.pill, half = pillW / 2;
  // iç sütunda genişleyen pil olukta en az 40 px bırakır
  const capInner = base.metrics.win ? pillW : Math.min(GATHER_CAP_INNER, Math.max(pillW, base.metrics.colW - 40));
  // daralmış yerleşimde dış pil yan payı aşmaz (yakınlaştırma düğmelerinin altına girmez)
  // pencere kipinde (telefon) hiç genişlemez: genişleyen pil odağı tuvalin dışına iterdi
  const capOuter = base.metrics === FULL_METRICS ? GATHER_CAP_OUTER : base.metrics.win ? pillW : Math.min(GATHER_CAP_OUTER, half + base.metrics.padX);
  const HL = base.hops.left, HR = base.hops.right;
  const col = (s: string) => (s === focus ? 0 : colOf.get(s) ?? 0);
  const isLit = (s: string) => lit.has(s) && !isMoreNode(s);
  const baseY = (s: string) => base.pos.get(s)!.y;
  const anchor = baseY(pinned);
  const pinCol = col(pinned);
  const yMin = PAD_Y, yMax = base.lh - PAD_Y;

  const byCol = new Map<number, string[]>();
  for (const s of base.pos.keys()) {
    const c = col(s);
    (byCol.get(c) ?? byCol.set(c, []).get(c)!).push(s);
  }
  for (const ids of byCol.values()) ids.sort((a, b) => (baseY(a) - baseY(b)) || cmpStr(a, b));
  const cols = [...byCol.keys()].sort((a, b) => a - b);

  // ── 1. aydınlık bloklar ───────────────────────────────────────────────
  const y = new Map<string, number>();
  const block = new Map<number, { top: number; bottom: number }>();
  for (const c of cols) {
    const ids = byCol.get(c)!.filter(isLit);
    const k = ids.length;
    if (k === 0) continue;
    const span = (k - 1) * pitch;
    const top = c === pinCol
      ? anchor - ids.indexOf(pinned) * pitch
      : Math.max(yMin, Math.min(anchor - span / 2, yMax - span));
    ids.forEach((s, i) => y.set(s, s === pinned ? anchor : top + i * pitch));
    block.set(c, { top, bottom: top + span });
  }

  // ── 2. genişlik: aydınlık pil tam ada kadar, odaktan uzağa ────────────
  const widths = new Map<string, number>();
  for (const s of base.pos.keys()) {
    const c = col(s);
    let w = pillW;
    if (c !== 0 && isLit(s)) {
      const cap = c === -HL || c === HR ? capOuter : capInner;
      w = Math.min(cap, Math.max(pillW, Math.ceil(input.naturalWidth?.get(s) ?? 0)));
    }
    widths.set(s, w);
  }
  const grow = (s: string) => widths.get(s)! - pillW;
  const colX = (s: string) => base.pos.get(s)!.x;
  /** pilin `side` yönündeki kenarı (odağa bakan kenar taban x ± 85'te kalır) */
  const edgeX = (s: string, side: number) => {
    const outward = col(s) < 0 ? -1 : 1;
    return colX(s) + side * half + (side === outward ? side * grow(s) : 0);
  };
  // sütunun yatay kapladığı aralık (genişleyen piller dahil)
  const spanX = new Map<number, { l: number; r: number }>();
  for (const c of cols) {
    let l = Infinity, r = -Infinity;
    for (const s of byCol.get(c)!) { l = Math.min(l, edgeX(s, -1)); r = Math.max(r, edgeX(s, 1)); }
    spanX.set(c, { l, r });
  }

  // ── kenarlar: tekil, sıralı, tabanda yerleşmiş olanlar ────────────────
  const seen = new Set<string>();
  const placed: { e: FocusLayoutEdge; key: string; g: FocusEdgeGeom }[] = [];
  for (const e of input.edges) {
    const key = `${e.caller}|${e.callee}`;
    const g = base.edges.get(key);
    if (!g || seen.has(key)) continue;
    seen.add(key);
    placed.push({ e, key, g });
  }
  placed.sort((a, b) => cmpStr(a.e.caller, b.e.caller) || cmpStr(a.e.callee, b.e.callee));

  // ── 3. aydınlık atlayan kenarların şeridi ─────────────────────────────
  const laneOf = new Map<string, { y: number; l: number; r: number; label?: number }>();
  const lanes = new Map<number, number[]>();
  const laneMates = new Map<number, string[]>(); // aynı y'deki şerit → kenar anahtarları
  for (const { e, key } of placed) {
    const cu = col(e.caller), cv = col(e.callee);
    if (Math.abs(cv - cu) < 2 || !isLit(e.caller) || !isLit(e.callee)) continue;
    if (!input.showSecondary && e.caller !== pinned && e.callee !== pinned) continue;
    const mean = (y.get(e.caller)! + y.get(e.callee)!) / 2;
    let up = Infinity, down = -Infinity;
    const lo = Math.min(cu, cv), hi = Math.max(cu, cv);
    for (let c = lo + 1; c < hi; c++) {
      const b = block.get(c);
      if (!b) continue;
      up = Math.min(up, b.top - pitch / 2 - GATHER_LANE / 2);
      down = Math.max(down, b.bottom + pitch / 2 + GATHER_LANE / 2);
    }
    // geçtiği sütunlarda aydınlık yoksa dümdüz geçer; üst şerit başlık satırına girmez
    const ly = up === Infinity ? mean : (mean <= anchor && up >= HEADER_H ? up : down);
    // düz parça: geçtiği sütunların pillerinden GATHER_LANE_PAD taşar
    let l = Infinity, r = -Infinity;
    for (let c = lo + 1; c < hi; c++) {
      const sx = spanX.get(c);
      l = Math.min(l, sx ? sx.l : xOfCol(c, HL, base.metrics) - half);
      r = Math.max(r, sx ? sx.r : xOfCol(c, HL, base.metrics) + half);
    }
    laneOf.set(key, { y: ly, l: l - GATHER_LANE_PAD, r: r + GATHER_LANE_PAD });
    const mk = Math.round(ly * 100);
    (laneMates.get(mk) ?? laneMates.set(mk, []).get(mk)!).push(key);
    for (let c = lo + 1; c < hi; c++) (lanes.get(c) ?? lanes.set(c, []).get(c)!).push(ly);
  }

  // Aynı y'deki şeridi paylaşan kenarların etiketi üst üste binmesin: şeritlerin
  // birleşik aralığına (sıra+1)/(adet+1) oranında dizilir (sıra: düz parçanın
  // başı, sonu, ad), her etiket kendi düz parçasına kıstırılır.
  for (const mates of laneMates.values()) {
    if (mates.length < 2) continue;
    const seg = (k: string) => laneOf.get(k)!;
    mates.sort((a, b) => (seg(a).l - seg(b).l) || (seg(a).r - seg(b).r) || cmpStr(a, b));
    const u0 = Math.min(...mates.map(k => seg(k).l)), u1 = Math.max(...mates.map(k => seg(k).r));
    mates.forEach((k, i) => {
      const x = u0 + (u1 - u0) * (i + 1) / (mates.length + 1);
      seg(k).label = Math.max(seg(k).l, Math.min(seg(k).r, x));
    });
  }

  // ── 4. sönükler: sıra korunur, yalnız yer açacak kadar kayar ──────────
  for (const c of cols) {
    const dims = byCol.get(c)!.filter(s => !isLit(s));
    const b = block.get(c);
    let lo = b ? b.top - pitch / 2 : Infinity;
    let hi = b ? b.bottom + pitch / 2 : -Infinity;
    for (const ly of lanes.get(c) ?? []) {
      lo = Math.min(lo, ly - GATHER_LANE / 2);
      hi = Math.max(hi, ly + GATHER_LANE / 2);
    }
    if (lo === Infinity) { for (const s of dims) y.set(s, baseY(s)); continue; }
    const A = lo - pitch / 2, B = hi + pitch / 2; // üstteki en çok A'da, alttaki en az B'de
    const m = dims.length;
    const by = dims.map(baseY);
    // "+N more" sütunun sonunda kalır: hep alt grupta
    const movable = m > 0 && isMoreNode(dims[m - 1]) ? m - 1 : m;
    const room = A >= yMin ? Math.floor((A - yMin) / pitch + 1e-9) + 1 : 0;
    const sMax = Math.min(movable, room);
    const mid = (lo + hi) / 2;
    const sNat = by.filter(v => v < mid).length;
    const place = (s: number): number[] => {
      const out = new Array<number>(m);
      let lim = A;
      for (let i = s - 1; i >= 0; i--) { out[i] = Math.min(by[i], lim); lim = out[i] - pitch; }
      lim = B;
      for (let i = s; i < m; i++) { out[i] = Math.max(by[i], lim); lim = out[i] + pitch; }
      return out;
    };
    let best: number[] = [], bestCost = Infinity, bestS = -1;
    for (let s = 0; s <= sMax; s++) {
      const out = place(s);
      let cost = 0;
      for (let i = 0; i < m; i++) cost += Math.abs(out[i] - by[i]);
      const better = cost < bestCost - 1e-9
        || (Math.abs(cost - bestCost) <= 1e-9 && Math.abs(s - sNat) < Math.abs(bestS - sNat));
      if (better) { best = out; bestCost = cost; bestS = s; }
    }
    dims.forEach((s, i) => y.set(s, best[i]));
  }

  // ── 5. konumlar (kutu merkezi) ────────────────────────────────────────
  const pos = new Map<string, { x: number; y: number }>();
  for (const s of base.pos.keys()) {
    const g = grow(s);
    const x = g === 0 ? colX(s) : colX(s) + (col(s) < 0 ? -1 : 1) * g / 2;
    pos.set(s, { x, y: y.get(s)! });
  }
  const focusPt = pos.get(focus) ?? base.focusPt;
  const port = (s: string, side: number): TopoPt => ({ x: edgeX(s, side), y: y.get(s)! });

  // ── 6. sütun özetleri + ns ayraçları ──────────────────────────────────
  const extent = new Map<number, { top: number; bottom: number }>();
  for (const c of cols) {
    let top = Infinity, bottom = -Infinity;
    for (const s of byCol.get(c)!) {
      const v = y.get(s)!;
      if (v < top) top = v;
      if (v > bottom) bottom = v;
    }
    extent.set(c, { top, bottom });
  }
  const columns: FocusColumn[] = base.columns.map(bc => {
    const ex = extent.get(bc.col);
    return ex ? { ...bc, top: ex.top, bottom: ex.bottom } : bc;
  });
  const brackets: FocusBracket[] = [];
  for (const bb of base.brackets) {
    const y0 = bb.y0 + pitch / 2 - 6 - 0.5, y1 = bb.y1 - pitch / 2 + 6 + 0.5;
    const members = (byCol.get(bb.col) ?? [])
      .filter(s => !isMoreNode(s) && baseY(s) >= y0 && baseY(s) <= y1)
      .sort((p, q) => (y.get(p)! - y.get(q)!) || cmpStr(p, q));
    let run: string[] = [];
    const flush = () => {
      if (run.length >= 2) {
        const g = Math.max(...run.map(grow));
        brackets.push({
          ns: bb.ns, col: bb.col, side: bb.side,
          x: g === 0 ? bb.x : bb.x + bb.side * g,
          y0: y.get(run[0])! - pitch / 2 + 6,
          y1: y.get(run[run.length - 1])! + pitch / 2 - 6,
        });
      }
      run = [];
    };
    for (const s of members) {
      if (run.length && Math.abs(y.get(s)! - y.get(run[run.length - 1])! - pitch) > 0.5) flush();
      run.push(s);
    }
    flush();
  }

  // Peer yayının kontrol x'i (ax'ten dışa uzaklık). Taban kuralı + iki ucun
  // büyümesi; ARADAKİ piller (bitişik blokta daha geniş olabilir) de aşılır:
  // yay her pilin satırında o pilin dış kenarından GATHER_ARC_PAD öte geçer.
  // x(t) kontrol x'ine doğrusal → gereken en az değer örneklemeyle, kapalı biçimde.
  const peerReach = (ids: readonly string[], a: string, b: string, side: number, pa: TopoPt, pb: TopoPt): number => {
    const ax0 = colX(a);
    let reach = (half + PEER_BULGE) / 0.75 + Math.max(grow(a), grow(b));
    const ylo = Math.min(pa.y, pb.y), yhi = Math.max(pa.y, pb.y);
    const oa = side * (pa.x - ax0), ob = side * (pb.x - ax0);
    for (const sv of ids) {
      if (sv === a || sv === b) continue;
      const ys = y.get(sv)!;
      if (ys < ylo || ys > yhi) continue;
      const need = side * (edgeX(sv, side) - ax0) + GATHER_ARC_PAD;
      for (let k = 1; k < 64; k++) {
        const t = k / 64, u = 1 - t;
        const yt = u * u * u * pa.y + 3 * u * u * t * pa.y + 3 * u * t * t * pb.y + t * t * t * pb.y;
        if (Math.abs(yt - ys) > NODE_H_FOCUS / 2) continue;
        const w = 1 - u * u * u - t * t * t;
        reach = Math.max(reach, (need - u * u * u * oa - t * t * t * ob) / w);
      }
    }
    return reach;
  };
  // Sütunda dışa genişleyen bir pil varsa, uç o sütunun en geniş kenarına kadar
  // düz bir saplamayla çıkar; çapraz kısım yalnız olukta kalır (komşu geniş pili kesmez).
  const stubAt = (s: string, p: TopoPt): TopoPt | null => {
    const sx = spanX.get(col(s));
    if (!sx) return null;
    const side = p.x >= colX(s) ? 1 : -1;
    const ex = side > 0 ? sx.r : sx.l;
    return Math.abs(ex - p.x) > 0.5 ? { x: ex, y: p.y } : null;
  };
  const withStubs = (pts: TopoPt[], a: string, b: string): TopoPt[] => {
    const sa = stubAt(a, pts[0]), sb = stubAt(b, pts[pts.length - 1]);
    if (!sa && !sb) return pts;
    return [pts[0], ...(sa ? [sa] : []), ...pts.slice(1, -1), ...(sb ? [sb] : []), pts[pts.length - 1]];
  };

  // ── 7. rotalar ────────────────────────────────────────────────────────
  const edges = new Map<string, GatherEdgeGeom>();
  const focusEnds: { key: string; end: 0 | 1; side: number; far: number; farName: string }[] = [];
  for (const { e, key, g: bg } of placed) {
    const cu = col(e.caller), cv = col(e.callee);
    const cls = bg.cls;
    const ax = colX(e.caller), bx = colX(e.callee);
    let g: GatherEdgeGeom;
    if (cls === 'peer') {
      const side = cu < 0 ? -1 : 1;
      const pa = port(e.caller, side), pb = port(e.callee, side);
      const cx = ax + side * peerReach(byCol.get(cu)!, e.caller, e.callee, side, pa, pb);
      g = { cls, pts: [pa, pb], ctrl: [{ x: cx, y: pa.y }, { x: cx, y: pb.y }] };
    } else if (Math.abs(cv - cu) <= 1) {
      const s = Math.sign(bx - ax);
      g = { cls, pts: [port(e.caller, s), port(e.callee, -s)] };
    } else {
      const lo = Math.min(cu, cv), hi = Math.max(cu, cv);
      const lane = laneOf.get(key);
      if (lane) {
        // aydınlık atlayan kenar: geçtiği sütunların üstünden/altından düz şerit
        const p1 = { x: lane.l, y: lane.y }, p2 = { x: lane.r, y: lane.y };
        g = bx > ax
          ? { cls, pts: [port(e.caller, 1), p1, p2, port(e.callee, -1)] }
          : { cls, pts: [port(e.caller, -1), p2, p1, port(e.callee, 1)] };
        if (lane.label !== undefined) g.label = { x: lane.label, y: lane.y };
      } else {
        // taban kuralı (lib/topoFocusLayout), yeni sütun aralıklarıyla
        const midc = (cu + cv) / 2;
        let mcol = lo + 1, bestScore = Infinity;
        for (let c = lo + 1; c < hi; c++) {
          const ex = extent.get(c);
          const h = ex ? ex.bottom - ex.top + 1 : 0;
          const score = h * 1e6 + Math.abs(c - midc) * 1e3 + Math.abs(c);
          if (score < bestScore) { bestScore = score; mcol = c; }
        }
        const lx = xOfCol(mcol, HL, base.metrics);
        const mean = (y.get(e.caller)! + y.get(e.callee)!) / 2;
        const ex = extent.get(mcol);
        let laneY = mean;
        if (ex) {
          const up = ex.top - pitch / 2, down = ex.bottom + pitch / 2;
          laneY = Math.abs(up - mean) <= Math.abs(down - mean) ? up : down;
        }
        g = { cls, pts: [port(e.caller, Math.sign(lx - ax)), { x: lx, y: laneY }, port(e.callee, Math.sign(lx - bx))] };
      }
    }
    if (cls !== 'peer') g.pts = withStubs(g.pts, e.caller, e.callee);
    edges.set(key, g);
    if (e.caller === focus) focusEnds.push({ key, end: 0, side: Math.sign(g.pts[0].x - focusPt.x), far: y.get(e.callee)!, farName: e.callee });
    if (e.callee === focus) focusEnds.push({ key, end: 1, side: Math.sign(g.pts[g.pts.length - 1].x - focusPt.x), far: y.get(e.caller)!, farName: e.caller });
  }
  // odakta port yayma (taban kuralı): uzak ucun y sırasına göre
  for (const side of [-1, 1]) {
    const list = focusEnds.filter(f => f.side === side)
      .sort((p, q) => (p.far - q.far) || cmpStr(p.farName, q.farName) || cmpStr(p.key, q.key));
    const k = list.length;
    list.forEach((f, rank) => {
      const off = Math.max(-PORT_SPREAD_MAX, Math.min(PORT_SPREAD_MAX, (rank - (k - 1) / 2) * PORT_STEP));
      const g = edges.get(f.key)!;
      const i = f.end === 0 ? 0 : g.pts.length - 1;
      g.pts[i] = { x: g.pts[i].x, y: g.pts[i].y + off };
    });
  }

  return { pos, lw: base.lw, lh: base.lh, focusPt, metrics: base.metrics, hops: base.hops, edges, columns, brackets, widths };
}

/**
 * pinSwitchShift — pin A'dan B'ye geçerken B'nin dikey kayması (yerleşim
 * birimi, önceki − yeni). Görünüm bu kadar kaydırılırsa B ekranda yerinde kalır.
 */
export function pinSwitchShift(prev: GatheredLayout, next: GatheredLayout, pinned: string): number {
  const a = prev.pos.get(pinned), b = next.pos.get(pinned);
  return a && b ? a.y - b.y : 0;
}

/** Verilen pillerin yerleşim koordinatlarında sınır kutusu (genişleyen pil dahil). */
export function pillBounds(layout: GatheredLayout, ids: Iterable<string>): TopoRect | null {
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
  for (const s of ids) {
    const p = layout.pos.get(s);
    if (!p) continue;
    const hw = (layout.widths?.get(s) ?? layout.metrics.pill) / 2;
    x0 = Math.min(x0, p.x - hw); x1 = Math.max(x1, p.x + hw);
    y0 = Math.min(y0, p.y - NODE_H_FOCUS / 2); y1 = Math.max(y1, p.y + NODE_H_FOCUS / 2);
  }
  return x0 === Infinity ? null : { x0, y0, x1, y1 };
}

// Tek eksen: [a0, a1] küme, [m0, m1] ⊂ küme = sabitlenen pil (ekran koordinatı).
function axisShift(a0: number, a1: number, m0: number, m1: number, view: number, margin: number): number {
  if (a0 >= 0 && a1 <= view) return 0; // zaten görünür
  const lo = margin, hi = view - margin;
  if (a1 - a0 <= hi - lo) return a0 < lo ? lo - a0 : a1 > hi ? hi - a1 : 0;
  // sığmıyor: görünümü dolduracak kadar, sonra sabitlenen pil tam görünür
  let d = a0 > lo ? lo - a0 : a1 < hi ? hi - a1 : 0;
  if (m1 + d > hi) d = hi - m1;
  if (m0 + d < lo) d = lo - m0;
  return d;
}

/**
 * revealPan — toplanmadan sonra görünüm kuralı: aydınlık kümenin (`all`) tamamı
 * görünüyorsa AYNI görünüm döner (kaydırma yok); değilse onu gösterecek en az
 * öteleme; küme sığmıyorsa sabitlenen pil (`must`) tam görünür kalır. Ölçek
 * değişmez. Kutular yerleşim koordinatında.
 */
export function revealPan(vp: Viewport, all: TopoRect, must: TopoRect, viewW: number, viewH: number, margin = 16): Viewport {
  const sx = (v: number) => vp.x + v * vp.k, sy = (v: number) => vp.y + v * vp.k;
  const dx = axisShift(sx(all.x0), sx(all.x1), sx(must.x0), sx(must.x1), viewW, margin);
  const dy = axisShift(sy(all.y0), sy(all.y1), sy(must.y0), sy(must.y1), viewH, margin);
  return dx === 0 && dy === 0 ? vp : { k: vp.k, x: vp.x + dx, y: vp.y + dy };
}

// ── Detay kartı (tuvalin üstünde yüzen kart) ──────────────────────────────
// Tarayıcı bulgusu 2026-12-18: pin detay kartını da açar; kart toplanmış aydınlık
// pillerin üstüne binebiliyordu. Kural: kartın dikdörtgeni görünümün parçası
// SAYILMAZ. Görünümden kart çıkınca kalan alan dikdörtgen değildir; kartın dört
// yanındaki şeritler (sağ, sol, üst, alt) aday alanlardır.

/** Kademeler: önce tüm aydınlık küme, sığmazsa sabitlenen + doğrudan komşular, sonra yalnız sabitlenen. */
export interface RevealSet {
  /** her aydınlık pilin kutusu (yerleşim koordinatı): örtülme bunlarla ölçülür */
  pills: readonly TopoRect[];
  all: TopoRect;
  /** sabitlenen + doğrudan (1-hop) komşular */
  near: TopoRect;
  /** sabitlenen pil */
  must: TopoRect;
}

const hits = (a: TopoRect, b: TopoRect) => a.x0 < b.x1 && b.x0 < a.x1 && a.y0 < b.y1 && b.y0 < a.y1;

/** Kartı görünüme kırpar; görünümle kesişmiyorsa ya da boşsa null. Ekran koordinatı. */
export function clipCard(card: TopoRect | null | undefined, viewW: number, viewH: number): TopoRect | null {
  if (!card) return null;
  const c = { x0: Math.max(0, card.x0), y0: Math.max(0, card.y0), x1: Math.min(viewW, card.x1), y1: Math.min(viewH, card.y1) };
  return c.x1 - c.x0 < 1 || c.y1 - c.y0 < 1 ? null : c;
}

/** Kartın dört yanındaki görünür şeritler (ekran koordinatı): sağ, sol, üst, alt. */
export function bandsBeside(card: TopoRect, viewW: number, viewH: number): TopoRect[] {
  return [
    { x0: card.x1, y0: 0, x1: viewW, y1: viewH },
    { x0: 0, y0: 0, x1: card.x0, y1: viewH },
    { x0: 0, y0: 0, x1: viewW, y1: card.y0 },
    { x0: 0, y0: card.y1, x1: viewW, y1: viewH },
  ];
}

// [a0, a1] aralığını [r0, r1] içine alan en az öteleme (içindeyse 0, değilse paya); sığmıyorsa null.
function fitShift(a0: number, a1: number, r0: number, r1: number, margin: number): number | null {
  if (a0 >= r0 && a1 <= r1) return 0;
  if (a1 - a0 > r1 - r0 - 2 * margin) return null;
  return a0 < r0 + margin ? r0 + margin - a0 : r1 - margin - a1;
}

/**
 * revealPanBeside — revealPan'in kartlı hali. `card` (ekran koordinatı, tuvale
 * göre) yoksa ya da görünüme düşmüyorsa revealPan'in AYNISI. Varsa:
 *  • hiçbir aydınlık pil kartın altında değil ve küme görünümdeyse AYNI görünüm;
 *  • değilse kademe kademe (all → near → must) ilk sığan kademe, kartın yanındaki
 *    şeritlerden en az kaydırmayla sığdığına taşınır (eşitlikte sağ, sol, üst, alt);
 *  • hiçbiri sığmıyorsa (tuval çok dar) revealPan'e düşer: sabitlenen pil görünür.
 * Ölçek değişmez.
 */
export function revealPanBeside(
  vp: Viewport, set: RevealSet, viewW: number, viewH: number, card: TopoRect | null | undefined, margin = 16,
): Viewport {
  const c = clipCard(card, viewW, viewH);
  if (!c) return revealPan(vp, set.all, set.must, viewW, viewH, margin);
  const scr = (r: TopoRect): TopoRect => ({ x0: vp.x + r.x0 * vp.k, y0: vp.y + r.y0 * vp.k, x1: vp.x + r.x1 * vp.k, y1: vp.y + r.y1 * vp.k });
  const a = scr(set.all);
  const inView = a.x0 >= 0 && a.x1 <= viewW && a.y0 >= 0 && a.y1 <= viewH;
  if (inView && !set.pills.some(p => hits(scr(p), c))) return vp;
  const bands = bandsBeside(c, viewW, viewH);
  for (const tier of [set.all, set.near, set.must]) {
    const t = scr(tier);
    let best: { dx: number; dy: number } | null = null;
    for (const b of bands) {
      const dx = fitShift(t.x0, t.x1, b.x0, b.x1, margin);
      const dy = fitShift(t.y0, t.y1, b.y0, b.y1, margin);
      if (dx === null || dy === null) continue;
      if (!best || Math.abs(dx) + Math.abs(dy) < Math.abs(best.dx) + Math.abs(best.dy)) best = { dx, dy };
    }
    if (best) return best.dx === 0 && best.dy === 0 ? vp : { k: vp.k, x: vp.x + best.dx, y: vp.y + best.dy };
  }
  return revealPan(vp, set.all, set.must, viewW, viewH, margin);
}

// ── Kenar chip'leri (toplanmış yerleşim) ──────────────────────────────────
// Tarayıcı bulgusu 2026-12-18: toplanınca bitişik sütunlar arasındaki aydınlık
// kenar kısa ve yataydır; chip'i ("121/min · 0% · p99 129 ms", ~150 px) iki pil
// arasındaki oluktan (110 px, büyüyen pil yanındaysa ~40 px) geniştir → pilin
// altına/üstüne biner, yazı kırpılır. Kural (YALNIZ toplanmış yerleşim; taban ve
// global harita aynen): bitişik iki sütunu bağlayan kenarın chip'i, o satırda iki
// pilin bakışan kenarları arasındaki boşluğa ortalanır (sığan tam etiket; yoksa
// kısa etiket = yalnız hız, hata ≥ %1 ise + hata; o da sığmazsa chip yok). Sonra
// chip–chip çakışması: yüksek trafikli önce yerleşir, çakışan kısaya iner ya da
// gizlenir. Şerit chip'leri (atlayan kenar) ve peer yayı chip'leri YERİNDE kalır;
// yalnız birbirine binen şerit chip'lerinden düşük trafikli olan kısalır/gizlenir.

/** chip yatay payı (her iki yanda) */
export const CHIP_MARGIN = 4;
/** chip kutusu yüksekliği (globals.css .topo-chip.v2: 12px, dolgu 2, kenarlık 1 → 20 px) */
export const CHIP_H = 20;
/** .topo-chip.v2 yazı tipi ve yatay payı: dolgu 9 ×2 + kenarlık 1 ×2 */
export const CHIP_FONT = { weight: 500, px: 12 };
const CHIP_CHROME = 20;
/**
 * chip genişliği (px) = ölçülen yazı + pay. Ölçüm çağıranın (bileşende ad
 * ölçümüyle aynı tuval); verilmezse harf başına 0.6 em kestirim (jsdom / test).
 */
export const chipWidth = (text: string, measure?: (t: string) => number): number =>
  (measure ? measure(text) : Math.ceil(text.length * CHIP_FONT.px * 0.6)) + CHIP_CHROME;
/** kısa etiket hata eşiği (bileşenin kenar rengiyle aynı: ≥ %1) */
export const CHIP_ERR_FRAC = 0.01;
/** kısa etiket: yalnız hız; hata oranı ≥ %1 ise + hata yüzdesi */
export const chipCompactText = (rate: string, pct: string, errFrac: number): string =>
  (errFrac >= CHIP_ERR_FRAC ? `${rate} · ${pct}` : rate);

export interface ChipIn {
  /** kenar anahtarı `caller|callee` */
  key: string;
  caller: string;
  callee: string;
  /** chip'in bugünkü yeri (yolun ortası ya da şerit etiketi) */
  at: TopoPt;
  /** tam / kısa etiket genişliği (px, chipWidth) */
  full: number;
  compact: number;
  /** çakışmada öncelik (trafik) */
  weight: number;
}
export type ChipMode = 'full' | 'compact' | 'hidden';
export interface ChipOut { mode: ChipMode; x: number; y: number }

/**
 * fitGatheredChips — toplanmış yerleşimde çizilecek chip'lerin biçimi ve yeri.
 * Taban yerleşimde (widths yok = toplanma yok) null döner: çağıran bugünkü
 * davranışı AYNEN uygular.
 */
export function fitGatheredChips(
  layout: GatheredLayout, colOf: ReadonlyMap<string, number>, focus: string, chips: readonly ChipIn[],
): Map<string, ChipOut> | null {
  if (!layout.widths) return null;
  const col = (s: string) => (s === focus ? 0 : colOf.get(s) ?? 0);
  const wOf = (s: string) => layout.widths?.get(s) ?? layout.metrics.pill;
  const hh = NODE_H_FOCUS / 2, ch = CHIP_H / 2;
  const out = new Map<string, ChipOut>();
  type R = { x0: number; x1: number; y0: number; y1: number };
  const rectAt = (x: number, y: number, w: number): R => ({ x0: x - w / 2, x1: x + w / 2, y0: y - ch, y1: y + ch });
  const hit = (a: R, b: R) => a.x0 < b.x1 && b.x0 < a.x1 && a.y0 < b.y1 && b.y0 < a.y1;
  const placed: R[] = [];
  const gutter: { c: ChipIn; l: number; r: number; y: number }[] = [];
  const fixed: ChipIn[] = [];
  for (const c of chips) {
    const cu = col(c.caller), cv = col(c.callee);
    const g = layout.edges.get(c.key);
    const pa = layout.pos.get(c.caller), pb = layout.pos.get(c.callee);
    if (Math.abs(cu - cv) !== 1 || !g || g.cls === 'peer' || !pa || !pb) {
      // şerit / yay chip'i: YERİ değişmez; yalnız başka chip'le çakışırsa kısalır / gizlenir
      fixed.push(c);
      continue;
    }
    const [ls, rs] = cu < cv ? [c.caller, c.callee] : [c.callee, c.caller];
    const lp = layout.pos.get(ls)!, rp = layout.pos.get(rs)!;
    let l = lp.x + wOf(ls) / 2, r = rp.x - wOf(rs) / 2;
    const y = c.at.y;
    // chip bandına giren her pil boşluğu daraltır (oluğa büyüyen komşu pil dahil)
    for (const [s, p] of layout.pos) {
      const hw = wOf(s) / 2;
      if (p.y + hh <= y - ch || p.y - hh >= y + ch) continue;
      if (p.x + hw <= l || p.x - hw >= r) continue;
      if (p.x <= (l + r) / 2) l = Math.max(l, p.x + hw); else r = Math.min(r, p.x - hw);
    }
    gutter.push({ c, l, r, y });
  }
  // yüksek trafik önce; eşitlikte anahtar (deterministik). Önce yeri sabit chip'ler.
  const byWeight = (a: ChipIn, b: ChipIn) => (b.weight - a.weight) || cmpStr(a.key, b.key);
  gutter.sort((a, b) => byWeight(a.c, b.c));
  const all = [
    ...fixed.sort(byWeight).map(c => ({ c, x: c.at.x, y: c.at.y, room: Infinity })),
    ...gutter.map(({ c, l, r, y }) => ({ c, x: (l + r) / 2, y, room: r - l - 2 * CHIP_MARGIN })),
  ];
  for (const { c, x, y, room } of all) {
    let res: ChipOut = { mode: 'hidden', x, y };
    for (const [mode, w] of [['full', c.full], ['compact', c.compact]] as const) {
      if (w > room) continue;
      const rect = rectAt(x, y, w);
      if (placed.some(p => hit(p, rect))) continue;
      placed.push(rect);
      res = { mode, x, y };
      break;
    }
    out.set(c.key, res);
  }
  return out;
}

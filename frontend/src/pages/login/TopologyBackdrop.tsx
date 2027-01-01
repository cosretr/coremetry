// TopologyBackdrop — giriş ekranının gökyüzü (operatör 2026-12-31: "galaksi gezegenler çok büyük olmuş, beğenmedim …
// uzay olabilir"; seçilen örnek A: Takımyıldızlar). Yerleşim ve adlar SAF çekirdekte
// (lib/loginTopology/sky); burada yalnız canvas çizimi, hareket ve fare.
//
// Her takımyıldız bir servis (önce gateway) ve ona doğrudan bağlı olanlar; kalan bütün servisler gökyüzündeki yıldızlar
// (parlaklık = trafik). Kayma ve akan ışığın hızı = toplam throughput (`pace`). Durum/uyarı rengi YOK.
// Sürükleme bütün gökyüzünü birlikte kaydırır, bırakınca yavaşça durur, boş yere çift tık başa alır.
// Gökyüzü zemini CSS'te (`.login-sky`); renkler tema token'larından: açık temada gündüz, koyuda gece (lib/useLoginSky).
//
// Korunan operatör kararları:
//  - üzerine gelince YALNIZ ad (kart ve tür satırı yok; v0.10.1949); bağlıların adı da yazılır (v0.10.2508)
//  - açılış hareketi yok (v0.10.1938); adlar kartın altına girmez (v0.10.1943)
//  - akan ışık Traces süre çizgisinin rengi, --orange (v0.10.1932); veritabanı mor, Kafka konusu turkuaz (v0.10.1931); log ve Kafka çekirdek konuları sunucudan hiç gelmez (2026-12-31, 2027-01-01)
//  - tık bağlılara yıldız gönderir (v0.10.1973), 10 tık yörünge + yağmur, yıldız patlar (v0.10.1978 / 1989)
//  - S R E kara delik + big bang (v0.10.1977); hepsi `prefers-reduced-motion`da da çalışır, çünkü uzak masaüstü
//    animasyonu kapalı bildirir (v0.10.2150 / 2508). O kipte kendiliğinden hareket yok.
// Performans: 30 fps tavanı, DPR ≤ 2, `document.hidden`'da rAF durur. Dekoratif: aria-hidden.
import { useEffect, useRef, useState, type RefObject } from 'react';
import { chartMonoFont, resolveVar } from '@/lib/chart/resolveVar';
import { currentTheme, isLightTheme } from '@/lib/theme';
import { useThemeTick } from '@/lib/useThemeTick';
import { loopNeeded, shouldDraw, thinGraph } from '@/lib/loginTopology/frame';
import {
  buildSky, cardFade, conScale, CON_H, CON_W, driftRate, fieldAlpha, fieldR, flowPos, HUB_R, layoutSky, memberR, placeNames,
  type Box, type Disc, type NameCand, type Place, type Seg, type Sky,
} from '@/lib/loginTopology/sky';
import { seedOfIds } from '@/lib/loginTopology/prng';
import { bigBangWarp, BH_TOTAL, NO_WARP, type Warp } from '@/lib/loginTopology/eggs';
import { burstSize, nextStreak, orbitProgress, popState, ORBIT_CLICKS, ORBIT_TARGETS, pruneSparks, sparkProgress, sparkTargets, spawnSparks, type Spark, type Streak } from '@/lib/loginTopology/sparks';
import type { LoginSummaryEdge, LoginSummaryNode } from '@/lib/types';

export interface BackdropGraph {
  nodes: LoginSummaryNode[]; edges: LoginSummaryEdge[]; seed?: number; stars?: [number, number][];
  star_names?: string[];
}

interface Colors { bg: string; strong: string; star: string; svc: string; db: string; mq: string; flow: string; otel: string; label: string }

function readColors(): Colors {
  return {
    bg: resolveVar('var(--bg0)'), strong: resolveVar('var(--text)'), label: resolveVar('var(--text2)'),
    // Gündüz zemininde yazı rengindeki yüzlerce nokta kir gibi durur: yıldız mavi.
    star: resolveVar(isLightTheme(currentTheme()) ? 'var(--accent2)' : 'var(--text)'), svc: resolveVar('var(--accent2)'), db: resolveVar('var(--purple)'), mq: resolveVar('var(--teal)'),
    flow: resolveVar('var(--orange)'), otel: resolveVar('var(--otel-blue)') || '#425cc7',
  };
}

const TAU = Math.PI * 2;
const HOVER_PX = 14;
/** Yıldızların ekran dışına taşma payı (px): kenardan çıkan öbür kenardan girer. */
const EDGE = 24;
const mod = (v: number, m: number) => ((v % m) + m) % m;

/** Yumuşak daire damgası (renk başına bir kez): kare başına yüzlerce degrade kurmak yerine drawImage. */
const SPRITE = 64;
const sprites = new Map<string, HTMLCanvasElement>();
function sprite(color: string): HTMLCanvasElement {
  let c = sprites.get(color);
  if (c) return c;
  c = document.createElement('canvas'); c.width = c.height = SPRITE;
  const x = c.getContext('2d');
  if (x) {
    // Renk düz, yalnız alfa söner: `rgba(0,0,0,0)` duraklı degrade açık zeminde gri kir bırakıyordu.
    x.fillStyle = color; x.fillRect(0, 0, SPRITE, SPRITE);
    const m = SPRITE / 2, g = x.createRadialGradient(m, m, 0, m, m, m);
    for (let k = 0; k <= 8; k++) { const u = k / 8; g.addColorStop(u, `rgba(0,0,0,${Math.round((1 - u) ** 2 * (1 + 2 * u) * 1000) / 1000})`); }
    x.globalCompositeOperation = 'destination-in'; x.fillStyle = g; x.fillRect(0, 0, SPRITE, SPRITE);
  }
  sprites.set(color, c);
  return c;
}
function halo(ctx: CanvasRenderingContext2D, x: number, y: number, r: number, color: string, a: number) {
  if (a <= 0.004 || r <= 0) return;
  ctx.globalAlpha = Math.min(1, a);
  ctx.drawImage(sprite(color), x - r, y - r, r * 2, r * 2);
}

export interface Pt { x: number; y: number }

interface Frame {
  g: Sky; w: number; h: number; dpr: number; tSec: number; still: boolean;
  /** Sürükleme + kendiliğinden kayma (px, en yakın yıldız) ve salınım saati (sn; odakta yavaşlar). */
  panX: number; panY: number; sway: number;
  /** Takımyıldız merkezleri (px); null = bu ekranda yeri yok, üyeleri gökyüzüne karışır. */
  centers: readonly (Pt | null)[];
  col: Colors; pace: number; hover: number;
  /** Tıkla gönderilen yıldızlar (kaynak/hedef `hover` kodlamasıyla: düğüm dizini ya da nodes.length + yıldız). */
  sparks: readonly Spark[];
  warp: Warp;
  orbit: { at: number; t0: number } | null;
  /** Patlayan yıldızlar (hover kodlaması → patlama başı sn); sayfa yenilenene dek kalıcı. */
  gone: ReadonlyMap<number, number>;
  /** Login kartı ve durum satırı, tuval koordinatında: arkalarında yıldız ve ad yok. */
  card: Box | null; calm: Box | null;
  /** Adın yumuşak belirme durumu (düğüm → opaklık, yer); kareler arası yaşar. */
  fade: Map<number, { slot: number; a: number }>;
  /** İlk karede adlar doğrudan yerinde (açılış hareketi yok). */
  fadeReady: boolean;
}

/** Ad belirme adımı (kare başına). */
const FADE_STEP = 0.08;

/** Ad: zemin renginde ince çerçeve + metin (yıldızlardan ayrışsın). */
function label(ctx: CanvasRenderingContext2D, text: string, x: number, y: number, col: Colors, strong = false) {
  ctx.lineJoin = 'round'; ctx.lineWidth = 4; ctx.strokeStyle = col.bg;
  ctx.strokeText(text, x, y);
  ctx.fillStyle = strong ? col.strong : col.label; ctx.fillText(text, x, y);
}

/** Bir kare: gökyüzü → çizgiler → akan ışık → takımyıldızlar → adlar. Konumları döner (isabet testi için). */
function drawFrame(ctx: CanvasRenderingContext2D, f: Frame): { pos: (Pt | null)[]; starPos: (Pt | null)[] } {
  const { g, col, hover, w, h, warp: W } = f;
  const mx = w / 2, my = h / 2, far = Math.hypot(mx, my), nN = g.nodes.length;
  // S R E: her konum merkeze doğru büzülür ve döner; normalde olduğu gibi kalır.
  const P = (x: number, y: number): Pt => {
    if (W.k === 1 && W.spin === 0) return { x, y };
    const dx = x - mx, dy = y - my, a = W.spin * (1.2 - 0.8 * Math.min(1, Math.hypot(dx, dy) / far)), c = Math.cos(a) * W.k, s = Math.sin(a) * W.k;
    return { x: mx + dx * c - dy * s, y: my + dx * s + dy * c };
  };
  ctx.setTransform(f.dpr, 0, 0, f.dpr, 0, 0);
  ctx.clearRect(0, 0, w, h);
  const tw = (ph: number) => (f.still ? 1 : 0.78 + 0.22 * Math.sin(f.tSec * 1.1 + ph));
  const seen = (x: number, y: number, r: number) => Math.min(cardFade(x, y, r, f.card), cardFade(x, y, r, f.calm));
  const dot = (x: number, y: number, r: number) => { ctx.beginPath(); ctx.arc(x, y, r, 0, TAU); ctx.fill(); };

  // Gökyüzü: süs yıldızları, servisler ve takımyıldıza girmeyen düğümler. Uzaktaki yavaş kayar (derinlik).
  const at = (s: { x: number; y: number; z: number }) => P(
    mod(s.x * (w + 2 * EDGE) + f.panX * s.z, w + 2 * EDGE) - EDGE, mod(s.y * (h + 2 * EDGE) + f.panY * s.z, h + 2 * EDGE) - EDGE);
  /** Tek yıldız; dönen değer: görünür mü. */
  const star = (p: Pt, m: number, ph: number, color: string, id: number): boolean => {
    const pop = id < 0 ? undefined : popState(f.gone.get(id), f.tSec);
    if (pop === null) return false;
    const focus = id >= 0 && id === hover, r = fieldR(m) * (focus ? 1.8 : 1) * (pop?.scale ?? 1), cf = seen(p.x, p.y, r);
    if (cf < 0.05) return false;
    if (m > 0.8 || focus) halo(ctx, p.x, p.y, r * 5, color, 0.22 * cf * (pop?.alpha ?? 1));
    ctx.globalAlpha = cf * (pop?.alpha ?? 1) * (focus ? 1 : fieldAlpha(m) * tw(ph)); ctx.fillStyle = color;
    if (r < 0.8) ctx.fillRect(p.x - r, p.y - r, r * 2, r * 2); else dot(p.x, p.y, r); // küçükler kare: ucuz
    return true;
  };
  for (const s of g.filler) star(at(s), s.m, s.ph, col.star, -1);
  const starPos = g.stars.map((s, k) => { const p = at(s); return star(p, s.m, s.ph, col.star, nN + k) ? p : null; });

  // Düğüm konumları: takımyıldız üyesi merkezinin çevresinde (hafif salınır), diğerleri gökyüzünde.
  const K = conScale(w, h), hw = CON_W * K + EDGE, hh = CON_H * K + EDGE;
  const mid = f.centers.map((c, k) => c && {
    x: mod(c.x + f.panX + Math.sin(f.sway * 0.11 + g.cons[k].ph * TAU) * 10 + hw, w + 2 * hw) - hw,
    y: mod(c.y + f.panY + Math.cos(f.sway * 0.09 + g.cons[k].ph * 9) * 6 + hh, h + 2 * hh) - hh,
  });
  const inCon = (i: number) => g.nodes[i].con >= 0 && !!mid[g.nodes[i].con];
  const tint = (i: number) => { const t = g.nodes[i].tier; return t === 'db' ? col.db : t === 'queue' ? col.mq : t === 'gw' ? col.strong : col.svc; };
  const raw = g.nodes.map((nd, i) => { const c = inCon(i) ? mid[nd.con] : null; return c ? P(c.x + nd.cx * CON_W * K, c.y + nd.cy * CON_H * K) : at(nd); });
  const pos: (Pt | null)[] = raw.map((p, i) => {
    if (inCon(i)) return popState(f.gone.get(i), f.tSec) === null || seen(p.x, p.y, 3) < 0.05 ? null : p;
    return star(p, g.nodes[i].m, g.nodes[i].ph, tint(i), i) ? p : null;
  });

  // Takımyıldız çizgileri: gerçek bağlar, yıldıza değmeden biter; üstünde tek akan ışık (hız = bağ ağırlığı × tempo).
  const segs: Seg[] = [];
  const line = (a: Pt, b: Pt, alpha: number): Seg | null => {
    const d = Math.hypot(b.x - a.x, b.y - a.y);
    if (d < 14) return null;
    const gx = ((b.x - a.x) / d) * 6, gy = ((b.y - a.y) / d) * 6;
    ctx.globalAlpha = alpha; ctx.beginPath(); ctx.moveTo(a.x + gx, a.y + gy); ctx.lineTo(b.x - gx, b.y - gy); ctx.stroke();
    return [a.x + gx, a.y + gy, b.x - gx, b.y - gy] as const;
  };
  ctx.strokeStyle = col.svc; ctx.lineWidth = 0.9;
  g.cons.forEach((c, k) => {
    if (!mid[k]) return;
    for (const l of c.lines) {
      const a = pos[l.from], b = pos[l.to];
      if (!a || !b) continue;
      const mf = seen((a.x + b.x) / 2, (a.y + b.y) / 2, 0), on = hover === l.from || hover === l.to;
      const s = line(a, b, mf * (on ? 0.8 : 0.34));
      if (s) segs.push(s);
      const t = f.still ? 0.5 : flowPos(l.ph, f.tSec, g.edges[l.edge].w, f.pace), ends = Math.min(1, t / 0.15, (1 - t) / 0.15);
      const x = a.x + (b.x - a.x) * t, y = a.y + (b.y - a.y) * t;
      halo(ctx, x, y, 5, col.flow, 0.45 * ends * mf);
      ctx.globalAlpha = 0.9 * ends * mf; ctx.fillStyle = col.flow; dot(x, y, 1.1);
    }
  });
  // Odaktaki düğümün takımyıldızda çizilmeyen diğer bağları: yalnız üzerindeyken, ince.
  // Ad yerleşimine girmez: üzerine gelince gateway adları yer değiştirmesin.
  const linked = new Set(hover >= 0 ? sparkTargets(g, hover) : []);
  const from = hover < 0 ? null : hover < nN ? pos[hover] : starPos[hover - nN];
  if (from) {
    const own = new Set(g.cons.flatMap((c, k) => (mid[k] ? c.lines : [])).flatMap(l => (l.from === hover ? [l.to] : l.to === hover ? [l.from] : [])));
    for (const i of linked) if (!own.has(i) && popState(f.gone.get(i), f.tSec) !== null) line(from, raw[i], 0.3); // karta girenler arkasında kalır
  }

  // Takımyıldız yıldızları. Gateway: beyaz nokta, yumuşak ışık, ince ışın; hiçbiri birkaç pikseli aşmaz.
  const discs: Disc[] = [];
  g.nodes.forEach((nd, i) => {
    const p = pos[i];
    if (!p) return;
    const focus = i === hover;
    if (!inCon(i)) { if (focus || linked.has(i)) discs.push({ i, x: p.x, y: p.y, r: fieldR(nd.m) * (focus ? 1.8 : 1) }); return; }
    const pop = popState(f.gone.get(i), f.tSec), hub = g.cons[nd.con].hub === i;
    const r = (hub ? HUB_R : memberR(nd.weight)) * (focus ? 1.4 : 1) * (pop?.scale ?? 1), a = seen(p.x, p.y, r) * (pop?.alpha ?? 1);
    halo(ctx, p.x, p.y, r * (hub ? 6 : 4), hub ? col.star : tint(i), a * (hub ? 0.4 : 0.22));
    ctx.globalAlpha = a * (hub || focus ? 1 : 0.92 * tw(nd.ph)); ctx.fillStyle = tint(i); dot(p.x, p.y, r);
    if (hub) {
      ctx.globalAlpha = a * 0.35; ctx.strokeStyle = col.strong; ctx.lineWidth = 0.8;
      ctx.beginPath(); ctx.moveTo(p.x - 10, p.y); ctx.lineTo(p.x + 10, p.y); ctx.moveTo(p.x, p.y - 10); ctx.lineTo(p.x, p.y + 10); ctx.stroke();
    }
    discs.push({ i, x: p.x, y: p.y, r: r + 1 });
  });

  // Tıkla gönderilen yıldızlar: kaynaktan bağlı yıldıza, kısa kuyrukla, akan ışıkla aynı renk.
  ctx.fillStyle = col.flow;
  for (const sp of f.sparks) {
    const u = sparkProgress(sp, f.tSec);
    if (u === null) continue;
    const a = sp.from < nN ? raw[sp.from] : at(g.stars[sp.from - nN]);
    // Hedef kartın arkasında kalsa da yıldız oraya uçar: tık boşa gitmiş görünmesin.
    const b = raw[sp.to];
    for (let j = 3; j >= 0; j--) {
      const t = Math.max(0, u - j * 0.035), x = a.x + (b.x - a.x) * t, y = a.y + (b.y - a.y) * t;
      if (j === 0) halo(ctx, x, y, 6, col.flow, 0.45);
      ctx.globalAlpha = j === 0 ? 1 : 0.4 - j * 0.1; dot(x, y, j === 0 ? 1.6 : 1.2 - j * 0.2);
    }
  }

  // Adlar (yalnız isimli kipte gelir): takımyıldızın gateway'i; üzerine gelince o yıldız ve bağlıları.
  ctx.font = chartMonoFont(12);
  const cands: NameCand[] = [], textOf = new Map<number, string>();
  const want = (i: number, name: string | undefined, d: { x: number; y: number; r: number }, pri: 0 | 1 | 2) => {
    if (!name || f.gone.has(i) || (W.k !== 1 && pri !== 0)) return; // S R E sürerken yalnız odağın adı
    textOf.set(i, name);
    cands.push({ i, x: d.x, y: d.y, rad: d.r, w: ctx.measureText(name).width, pri, slot: f.fade.get(i)?.slot });
  };
  for (const d of discs) {
    const nd = g.nodes[d.i], pri = d.i === hover ? 0 : linked.has(d.i) ? 1 : g.cons[nd.con]?.hub === d.i ? 2 : undefined;
    if (pri !== undefined) want(d.i, nd.name, d, pri);
  }
  if (hover >= nN && from) want(hover, g.starNames[hover - nN], { ...from, r: 3 }, 0);
  const quiet: Box[] = [{ l: 0, r: w, t: 0, b: 58 }, ...(f.calm ? [f.calm] : [])];
  const placed = placeNames(cands, { w, h, card: f.card, quiet, discs, segs });
  const shown = new Set(placed.map(p => p.i));
  for (const i of [...f.fade.keys()]) if (!shown.has(i)) f.fade.delete(i); // yer kaybeden ad hemen kalkar: iki ad üst üste binmez
  ctx.textAlign = 'left';
  for (const { i, slot, box } of placed) {
    const cur = f.fade.get(i), now = i === hover || linked.has(i) || f.still || !f.fadeReady;
    const a = now ? 1 : cur && cur.slot === slot ? Math.min(1, cur.a + FADE_STEP) : FADE_STEP;
    f.fade.set(i, { a, slot });
    ctx.globalAlpha = a;
    label(ctx, textOf.get(i) ?? '', box.l, box.t + 11, col, i === hover || !linked.has(i));
  }

  // 10 tık: yıldızın çevresinde dönen kesikli halka + üç uydu.
  if (f.orbit) {
    const u = orbitProgress(f.orbit.t0, f.tSec), c = f.orbit.at < nN ? raw[f.orbit.at] : at(g.stars[f.orbit.at - nN]);
    if (u !== null) {
      const fade = u < 0.15 ? u / 0.15 : u > 0.8 ? (1 - u) / 0.2 : 1, rr = 10 + 12 * Math.min(1, u * 4), rot = -0.35;
      halo(ctx, c.x, c.y, rr * 1.8, col.flow, 0.35 * fade);
      ctx.globalAlpha = 0.9 * fade; ctx.strokeStyle = col.flow; ctx.lineWidth = 1.2;
      ctx.setLineDash([4, 3]); ctx.lineDashOffset = -f.tSec * 20;
      ctx.beginPath(); ctx.ellipse(c.x, c.y, rr, rr * 0.55, rot, 0, TAU); ctx.stroke();
      ctx.setLineDash([]);
      ctx.fillStyle = col.otel;
      for (let m = 0; m < 3; m++) {
        const a = f.tSec * 2.4 + (m * TAU) / 3, ox = Math.cos(a) * rr, oy = Math.sin(a) * rr * 0.55;
        dot(c.x + ox * Math.cos(rot) - oy * Math.sin(rot), c.y + ox * Math.sin(rot) + oy * Math.cos(rot), 1.8);
      }
    }
  }

  // S R E: kara delik (koyu disk + turuncu halka) ve big bang parlaması.
  const R = Math.min(w, h) * 0.6;
  if (W.hole > 0) {
    const r = R * 0.07 * W.hole;
    halo(ctx, mx, my, r * 3.2, col.flow, 0.55 * W.hole);
    ctx.globalAlpha = W.hole; ctx.fillStyle = '#000'; dot(mx, my, r);
    ctx.globalAlpha = 0.8 * W.hole; ctx.strokeStyle = col.flow; ctx.lineWidth = 2;
    ctx.beginPath(); ctx.arc(mx, my, r * 1.15, 0, TAU); ctx.stroke();
  }
  if (W.flash > 0) {
    halo(ctx, mx, my, R * (0.15 + 1.4 * (1 - W.flash)), '#ffffff', W.flash);
    halo(ctx, mx, my, R * (0.05 + 0.6 * (1 - W.flash)), col.flow, W.flash * 0.8);
  }
  ctx.globalAlpha = 1;
  return { pos, starPos };
}

export default function TopologyBackdrop({ graph, animated, pace = 0.6, avoidRef, calmRef, bigBang = 0, bare = false }: {
  graph: BackdropGraph; animated: boolean;
  /** v0.10.1943 — etiketlerin girmeyeceği öğe (login kartı). */
  avoidRef?: RefObject<HTMLElement | null>;
  /** Sol alt durum satırı: arkasında nokta ve ad çizilmez. */
  calmRef?: RefObject<HTMLElement | null>;
  /** Toplam throughput temposu ∈ [0,1] (son / 24 sa tepe): kayma ve akış hızı. */
  pace?: number;
  /** v0.10.1977 — her artışında kara delik → big bang (LoginPage, S R E). 0 = hiç. */
  bigBang?: number;
  /** Space × 3: kart gizli, yalnız gökyüzü. */
  bare?: boolean;
}) {
  const ref = useRef<HTMLCanvasElement>(null);
  const bangRef = useRef<(() => void) | null>(null);
  const goneRef = useRef(new Map<number, number>());
  useEffect(() => { if (bigBang > 0) bangRef.current?.(); }, [bigBang]);
  const bareRef = useRef(bare);
  const repaintRef = useRef<(() => void) | null>(null);
  // Hareketsiz kipte kart gizlenip gelince kare yeniden çizilir (döngü yok).
  useEffect(() => { bareRef.current = bare; repaintRef.current?.(); }, [bare]);
  const themeTick = useThemeTick();
  // BİR KEZ: gökyüzü ilk gelen grafikle kurulur; `graph` sonradan değişse de yeniden kurulmaz.
  const [sky] = useState<Sky>(() => {
    const t = thinGraph(graph.nodes, graph.edges);
    // Yıldızın komşu dizini seyreltilmiş grafiğe çevrilir (düşen komşu → -1).
    const at = new Map(t.nodes.map((n, i) => [n.id, i]));
    const stars = (graph.stars ?? []).map(([w, near], k) => ({
      w, near: at.get(graph.nodes[near]?.id ?? '') ?? -1, name: graph.star_names?.[k] || undefined,
    }));
    return buildSky(t.nodes, t.edges, graph.seed ?? seedOfIds(graph.nodes.map(n => n.id)), stars);
  });
  // Görünüm (kayma/hız) efekt yeniden kurulunca (tema değişimi) korunur.
  const view = useRef({ x: 0, y: 0, vx: 0, vy: 0, drift: 0, sway: 0 });
  const paceRef = useRef(pace);
  useEffect(() => { paceRef.current = pace; }, [pace]);

  useEffect(() => {
    const canvas = ref.current;
    const ctx = canvas?.getContext('2d');
    if (!canvas || !ctx) return;
    const col = readColors(); // tema değişince (themeTick) efekt yeniden kurulur
    const st = view.current;
    const fade = new Map<number, { slot: number; a: number }>();
    let fadeReady = false;
    let w = 0, h = 0, dpr = 1;
    // Takımyıldız yerleri: pencere ya da kart değişince yeniden seçilir, yeni yerine süzülerek gider.
    let layoutKey = '', places: (Place | null)[] = [];
    const centers: (Pt | null)[] = sky.cons.map(() => null);
    let raf = 0, last = 0, prev = performance.now();
    let pos: (Pt | null)[] = [];
    let card: Box | null = null; // son çizimdeki kart kutusu (isabet testi de okur)
    let starPos: (Pt | null)[] = [];
    let calm = 1; // kayma çarpanı (odakta küçülür)
    let hover = -1, dragging = false, lx = 0, ly = 0, lt = 0;
    // v0.10.1973 — tık → yıldız: basış konumu/zamanı (sürüklemeden ayırmak için) + son tıklar (hız).
    let sparks: Spark[] = [], downX = 0, downY = 0, downT = 0;
    // v0.10.1977 — big bang başlangıcı (tSec cinsinden; -1 = yok). Nonce değişince tetiklenir.
    let bangT0 = -1;
    // v0.10.1978 — 10 tık: art arda tık sayacı + açık halka.
    let streak: Streak | null = null;
    let orbit: { at: number; t0: number } | null = null;
    // v0.10.1989 — patlayan noktalar; efekt yeniden kurulsa da (tema) sayfa yenilenene dek kalır.
    const gone = goneRef.current;
    const bangHandler = () => { bangT0 = (performance.now() - t0) / 1000; start(); }; // hareketsiz kipte: geçici döngü
    bangRef.current = bangHandler;
    const clicks: number[] = [];
    const t0 = performance.now();

    const fit = () => {
      const r = canvas.getBoundingClientRect();
      w = Math.max(1, r.width); h = Math.max(1, r.height);
      dpr = Math.min(window.devicePixelRatio || 1, 2);
      canvas.width = Math.round(w * dpr); canvas.height = Math.round(h * dpr);
    };
    const boxOf = (el: HTMLElement | null | undefined): Box | null => {
      if (!el) return null;
      const a = el.getBoundingClientRect(), c = canvas.getBoundingClientRect();
      return { l: a.left - c.left, r: a.right - c.left, t: a.top - c.top, b: a.bottom - c.top };
    };
    /** Takımyıldızları yerine oturtur; `dt` = 0 (ilk kare, durağan kip) doğrudan, aksi yumuşak. */
    const settle = (dt: number) => {
      const key = [w, h, ...(card ? [card.l, card.r, card.t, card.b] : [])].map(Math.round).join();
      // Yalnız gökyüzü kipinde (Space × 3) boşalan yer de kullanılır; S R E sürerken kart kısa süre gizlenir, yerler oynamaz.
      if (key !== layoutKey && (card || bareRef.current || !layoutKey)) { layoutKey = key; places = layoutSky(sky.cons.length, w, h, card, places); }
      const k = dt > 0 ? Math.min(1, dt * 3) : 1;
      places.forEach((p, i) => {
        const c = centers[i];
        centers[i] = !p ? null : c ? { x: c.x + (p.x - c.x) * k, y: c.y + (p.y - c.y) * k } : { x: p.x, y: p.y };
      });
    };
    const paint = (tSec: number, still: boolean, dt = 0) => {
      card = avoidRef?.current?.ariaHidden === 'true' ? null : boxOf(avoidRef?.current); // yalnız gökyüzü kipinde kart yok
      settle(dt);
      ({ pos, starPos } = drawFrame(ctx, {
        card, calm: boxOf(calmRef?.current), fade, fadeReady, centers,
        panX: st.x + st.drift, panY: st.y, sway: st.sway,
        g: sky, w, h, dpr, tSec, still, col, pace: paceRef.current, hover, sparks,
        warp: bangT0 >= 0 ? bigBangWarp(tSec - bangT0) : NO_WARP,
        orbit, gone,
      }));
      fadeReady = true;
    };
    // Durağan karede de saat işler: uçan yıldız / patlama / halka tSec'e bakar (parıltı ve akış `still` ile sabit).
    const paintStill = () => paint((performance.now() - t0) / 1000, true);
    repaintRef.current = () => { if (!animated) paintStill(); };
    const tick = (now: number) => {
      raf = 0;
      if (document.hidden) return; // görünür olunca visibilitychange yeniden başlatır
      const dt = Math.min(0.1, (now - prev) / 1000); prev = now;
      if (!dragging && animated) {
        st.x += st.vx * dt; st.y += st.vy * dt;
        const fr = Math.pow(0.12, dt); st.vx *= fr; st.vy *= fr; // bırakınca yavaşça durur
        // Odakta kayma yumuşakça yavaşlar: yıldız imlecin altından kaçmaz (on tık, ad okuma).
        calm += ((hover >= 0 ? 0.06 : 1) - calm) * Math.min(1, dt * 6);
        st.drift += driftRate(paceRef.current) * calm * dt; st.sway += calm * dt;
      }
      if (sparks.length) sparks = pruneSparks(sparks, (now - t0) / 1000);
      // yıldız uçarken kare atlanmaz (akıcı uçuş); aksi kare bütçesi aynen
      if (bangT0 >= 0 && (now - t0) / 1000 - bangT0 > BH_TOTAL) bangT0 = -1;
      if (orbit && orbitProgress(orbit.t0, (now - t0) / 1000) === null) orbit = null;
      if (sparks.length || bangT0 >= 0 || orbit || shouldDraw(now, last)) { const gap = last ? (now - last) / 1000 : 0; last = now; paint((now - t0) / 1000, !animated, animated ? gap : 0); }
      // Hareketsiz kipte döngü yalnız tıkla başlayan hareket sürerken yaşar; bitince son temiz kare.
      if (loopNeeded(animated, sparks.length, orbit !== null, bangT0 >= 0)) raf = requestAnimationFrame(tick);
      else paintStill();
    };
    const kick = () => { if (!raf && !document.hidden) { prev = performance.now(); raf = requestAnimationFrame(tick); } };
    const start = () => { if (loopNeeded(animated, sparks.length, orbit !== null, bangT0 >= 0)) kick(); };
    const onVis = () => { if (document.hidden) { if (raf) cancelAnimationFrame(raf); raf = 0; } else start(); };

    // ── sürükleme: bütün gökyüzü birlikte kayar ──
    const local = (e: PointerEvent) => { const r = canvas.getBoundingClientRect(); return { x: e.clientX - r.left, y: e.clientY - r.top }; };
    const onDown = (e: PointerEvent) => {
      if (e.button !== 0) return;
      e.preventDefault(); // metin seçimi başlamasın
      // v0.10.1982 (operatör: "arka plana tıklayıp yazınca da algılamıyor") — preventDefault odağı giriş
      // kutusunda bırakıyordu; gökyüzüne tıklayınca odak bırakılır, kısayollar (Space × 3, S R E) çalışır.
      const act = document.activeElement;
      if (act instanceof HTMLElement && act !== document.body) act.blur();
      dragging = true; const p = local(e); lx = p.x; ly = p.y; lt = performance.now(); st.vx = 0; st.vy = 0;
      downX = p.x; downY = p.y; downT = e.timeStamp || lt;
      canvas.setPointerCapture?.(e.pointerId);
      canvas.style.cursor = 'grabbing';
    };
    const hitAt = (p: { x: number; y: number }) => {
      let best = -1, bd = HOVER_PX;
      // Takımyıldız üyesi 4 px önce gelir: çevresindeki sönük yıldız adını kapmasın.
      for (let i = 0; i < pos.length; i++) {
        const q = pos[i];
        if (!q || gone.has(i)) continue;
        const d = Math.hypot(q.x - p.x, q.y - p.y) - (sky.nodes[i].con >= 0 ? 4 : 0);
        if (d < bd) { bd = d; best = i; }
      }
      for (let k = 0; k < starPos.length; k++) { // adı olan servis yıldızları
        const q = starPos[k];
        if (!q || !sky.starNames[k] || gone.has(pos.length + k)) continue;
        const d = Math.hypot(q.x - p.x, q.y - p.y);
        if (d < bd) { bd = d; best = pos.length + k; }
      }
      return best;
    };
    const onMove = (e: PointerEvent) => {
      const p = local(e);
      if (dragging) {
        const now = performance.now(), dts = Math.max(0.008, (now - lt) / 1000);
        const dx = p.x - lx, dy = p.y - ly;
        st.x += dx; st.y += dy;
        st.vx = st.vx * 0.6 + (dx / dts) * 0.4; st.vy = st.vy * 0.6 + (dy / dts) * 0.4;
        lx = p.x; ly = p.y; lt = now;
        if (!animated) paintStill();
        return;
      }
      const best = hitAt(p);
      canvas.style.cursor = best >= 0 ? 'pointer' : 'grab';
      if (best !== hover) { hover = best; if (!animated) paintStill(); }
    };
    const onUp = (e: PointerEvent) => {
      if (!dragging) return;
      dragging = false;
      // Kısa ve yerinde basış = tık: üzerindeki noktadan bağlı noktalara yıldız (hızlı tık → daha çok).
      const p = local(e), now = performance.now();
      // Basış süresi ve tık aralığı OLAYIN zaman damgasıyla: kare çizimi uzun süren makinede işleyici geç koşar.
      const ts = e.timeStamp || now;
      const hit = ts - downT < 350 && Math.hypot(p.x - downX, p.y - downY) < 6 ? hitAt(p) : -1; // dokunmatikte hover yok
      if (hit >= 0) {
        st.vx = 0; st.vy = 0; // tık gökyüzünü savurmasın
        clicks.push(ts); while (clicks.length > 20) clicks.shift();
        const nowSec = (now - t0) / 1000;
        streak = nextStreak(streak, hit, ts);
        if (streak.n === ORBIT_CLICKS) {
          // 10. tık: yörünge halkası + BÜTÜN bağlı noktalara yıldız yağmuru; v0.10.1989 — nokta patlar
          // ve sayfa yenilenene dek kaybolur (operatör: "hepsini o şekilde patlatabilsin").
          orbit = { at: hit, t0: nowSec };
          gone.set(hit, nowSec); streak = null; hover = -1;
          const all = sparkTargets(sky, hit, ORBIT_TARGETS);
          if (all.length) sparks = pruneSparks([...sparks, ...spawnSparks(hit, all, nowSec, 4)], nowSec);
        } else {
          const targets = sparkTargets(sky, hit);
          if (targets.length) sparks = pruneSparks([...sparks, ...spawnSparks(hit, targets, nowSec, burstSize(clicks, ts))], nowSec);
        }
        start(); // hareketsiz kipte: yıldız uçarken geçici döngü
      }
      canvas.releasePointerCapture?.(e.pointerId);
      canvas.style.cursor = 'grab';
    };
    const onLeave = () => { if (!dragging && hover >= 0) { hover = -1; if (!animated) paintStill(); } };
    // v0.10.1973 — nokta üzerinde hızlı tık yıldız gönderir; çift tık orada görünümü sıfırlamaz.
    const onDbl = (e: MouseEvent) => {
      const r = canvas.getBoundingClientRect();
      if (hitAt({ x: e.clientX - r.left, y: e.clientY - r.top }) >= 0) return;
      st.x = 0; st.y = 0; st.vx = 0; st.vy = 0; st.drift = 0; if (!animated) paintStill();
    };

    fit();
    canvas.style.cursor = 'grab';
    if (animated) start(); else paintStill();
    const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(() => { fit(); if (!animated) paintStill(); }) : null;
    ro?.observe(canvas);
    document.addEventListener('visibilitychange', onVis);
    canvas.addEventListener('pointerdown', onDown);
    canvas.addEventListener('pointermove', onMove);
    canvas.addEventListener('pointerup', onUp);
    canvas.addEventListener('pointercancel', onUp);
    canvas.addEventListener('pointerleave', onLeave);
    canvas.addEventListener('dblclick', onDbl);
    return () => {
      if (raf) cancelAnimationFrame(raf);
      ro?.disconnect();
      document.removeEventListener('visibilitychange', onVis);
      canvas.removeEventListener('pointerdown', onDown);
      canvas.removeEventListener('pointermove', onMove);
      canvas.removeEventListener('pointerup', onUp);
      canvas.removeEventListener('pointercancel', onUp);
      canvas.removeEventListener('pointerleave', onLeave);
      canvas.removeEventListener('dblclick', onDbl);
    };
  }, [sky, animated, themeTick, avoidRef, calmRef]);

  return <canvas ref={ref} aria-hidden="true" data-testid="login-topology"
    className="absolute inset-0 size-full select-none touch-none" />;
}

// TopologyBackdrop — giriş ekranının arkasındaki sarmal GALAKSİ (v0.10.1928; 2026-12-31'de takımyıldızlara döndü,
// 2027-01-01'de operatör ilk galaksiyi geri seçti). Yerleşim ve adlar SAF çekirdekte (lib/loginTopology/galaxy);
// burada yalnız canvas çizimi, hareket ve fare.
//
// Her gateway bir kol, servisler o kol boyunca; boyut ve parlaklık = trafik, dönüş ve akan noktaların hızı = toplam
// throughput (`pace`). Sürükleme bütün galaksiyi birlikte döndürür (yatay) ve eğer (dikey), bırakınca yavaşça durur,
// boş yere çift tık başa alır. Durum/uyarı rengi YOK; renkler tema token'larından, zemin CSS'te (`.login-sky`).
//
// Korunan operatör kararları:
//  - noktalar küçük: "gezegenler çok büyük olmuş, beğenmedim" (2026-12-31)
//  - üzerine gelince YALNIZ ad (v0.10.1949) ve doğrudan bağlıların adı (v0.10.2508; "normal 1 hoplu", 2027-01-01)
//  - açılış hareketi yok (v0.10.1938); adlar çakışmaz ve kartın altına girmez (v0.10.1943)
//  - kollar arası çizgi yalnız odakta (v0.10.1945); akan nokta Traces süre çizgisinin rengi, --orange (v0.10.1932)
//  - veritabanı mor nokta, Kafka konusu turkuaz halka, her ad bir kez (v0.10.1931); log ve Kafka çekirdek konuları
//    sunucudan hiç gelmez (2026-12-31, 2027-01-01)
//  - tık bağlılara yıldız gönderir (v0.10.1973), 10 tık yörünge + yağmur, nokta patlar (v0.10.1978 / 1989)
//  - S R E kara delik + big bang (v0.10.1977); hepsi `prefers-reduced-motion`da da çalışır, çünkü uzak masaüstü
//    animasyonu kapalı bildirir (v0.10.2150 / 2508). O kipte kendiliğinden hareket yok.
// Performans: 30 fps tavanı, DPR ≤ 2, `document.hidden`'da rAF durur. Dekoratif: aria-hidden.
import { useEffect, useRef, useState, type RefObject } from 'react';
import { chartMonoFont, resolveVar } from '@/lib/chart/resolveVar';
import { useThemeTick } from '@/lib/useThemeTick';
import { MAX_LABELS, loopNeeded, shouldDraw, thinGraph } from '@/lib/loginTopology/frame';
import {
  buildGalaxy, cardFade, depthOf, edgeVisible, flowPos, isDarkColor, labelBox, labelSide, placeLabels, type Box, type LabelCand, nodeAlpha, nodeRadius, pickBackendLabels, pickLabelSet, project, spinRate,
  TILT0, TILT_MAX, TILT_MIN, wantsLabel, type Galaxy, type Pt, type View,
} from '@/lib/loginTopology/galaxy';
import { seedOfIds } from '@/lib/loginTopology/prng';
import { bigBangWarp, BH_TOTAL, NO_WARP, type Warp } from '@/lib/loginTopology/eggs'; // v0.10.1977
import { burstSize, nextStreak, orbitProgress, popState, ORBIT_CLICKS, ORBIT_TARGETS, pruneSparks, sparkProgress, sparkTargets, spawnSparks, type Spark, type Streak } from '@/lib/loginTopology/sparks'; // v0.10.1973 / 1978
import type { LoginSummaryEdge, LoginSummaryNode } from '@/lib/types';

export interface BackdropGraph {
  nodes: LoginSummaryNode[]; edges: LoginSummaryEdge[]; seed?: number; stars?: [number, number][];
  star_names?: string[];
}

interface Colors { star: string; arm: string; mq: string; flow: string; otel: string; label: string; bg: string; glow: number; flowBoost: number }

function readColors(): Colors {
  const bg = resolveVar('var(--bg0)');
  const dark = isDarkColor(bg);
  return {
    bg,
    star: resolveVar('var(--accent2)'), arm: resolveVar('var(--purple)'), mq: resolveVar('var(--teal)'),
    // v0.10.1929 (operatör-raporlu: kurumsal temada akan noktalar altın değil) — --warn açık temalarda
    // kahverengi metin tonu (#795600); galaksiye ayrı altın token'ı.
    // v0.10.1932 (operatör: "Traces sayfasındaki süre grafiğinin sarı tonunda değil") — ayrı altın token'ı
    // kalktı; akan noktalar Traces response-time çizgisinin token'ını okur (components/traces/volumeSeries.ts).
    flow: resolveVar('var(--orange)'), otel: resolveVar('var(--otel-blue)') || '#425cc7', label: resolveVar('var(--text2)'),
    glow: dark ? 0.9 : 0.35, flowBoost: dark ? 0.7 : 1.1,
  };
}

const TAU = Math.PI * 2;
const HOVER_PX = 14;
/** v0.10.1985 — düğüm halesi opaklık çarpanı (1983'te kaldırılan halenin ~%40'ı). */
const HALO_K = 0.4;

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

interface Frame {
  g: Galaxy; v: View; w: number; h: number; dpr: number; tSec: number; still: boolean;
  col: Colors; pace: number; hover: number; labels: ReadonlySet<number>;
  /** v0.10.1973 — tıkla gönderilen yıldızlar (kaynak/hedef `hover` kodlamasıyla). */
  sparks: readonly Spark[];
  /** v0.10.1977 — S R E: kara delik → big bang (yarıçap çarpanı, ek dönüş, delik, parlama). */
  warp: Warp;
  /** v0.10.1978 — 10 tık yörünge halkası: nokta (hover kodlaması) + başlangıç (sn); yoksa null. */
  orbit: { at: number; t0: number } | null;
  /** v0.10.1989 — patlayan noktalar (hover kodlaması → patlama başı sn); sayfa yenilenene dek kalıcı. */
  gone: ReadonlyMap<number, number>;
  /** Login kartı ve durum satırı, tuval koordinatında: arkalarında nokta ve ad yok. */
  card: Box | null; calm: Box | null;
}

/** Etiket: zemin renginde ince çerçeve + metin (yıldız tozundan ayrışsın). */
function label(ctx: CanvasRenderingContext2D, text: string, x: number, y: number, col: Colors) {
  ctx.lineJoin = 'round'; ctx.lineWidth = 3.5; ctx.strokeStyle = col.bg;
  ctx.strokeText(text, x, y);
  ctx.fillStyle = col.label; ctx.fillText(text, x, y);
}

/** Bir kare: toz → kenarlar → akan noktalar → düğümler (arkadan öne) → etiketler. Düğüm konumlarını döner (isabet testi için). */
function drawFrame(ctx: CanvasRenderingContext2D, f: Frame): { pos: Pt[]; starPos: (Pt | null)[] } {
  const { g, col, hover } = f;
  // v0.10.1977 — her konum çarpıtmadan geçer (k: yarıçap, spin: ek açı); normalde k=1, spin=0.
  const v = f.v, W = f.warp;
  const P = W.k === 1 && W.spin === 0 ? (r: number, th: number, h: number) => project(v, r, th, h)
    : (r: number, th: number, h: number) => project(v, r * W.k, th + W.spin * (1 + (1.2 - Math.min(1.2, r))), h * W.k);
  ctx.setTransform(f.dpr, 0, 0, f.dpr, 0, 0);
  ctx.clearRect(0, 0, f.w, f.h);
  const seen = (x: number, y: number, r: number) => Math.min(cardFade(x, y, r, f.card), cardFade(x, y, r, f.calm));
  const tw = (ph: number, k = 1.3) => (f.still ? 1 : 0.7 + 0.3 * Math.sin(f.tSec * k + ph));

  // çekirdek parıltısı
  const core = P(0, 0, 0);
  halo(ctx, core.x, core.y, v.R * 0.5, col.star, 0.16 * col.glow);

  // yıldız tozu (1–1,5 px kareler: en ucuz çizim)
  ctx.fillStyle = col.star;
  const d = g.dust;
  for (let o = 0; o < d.length; o += 5) {
    const p = P(d[o], d[o + 1], d[o + 2]);
    if (p.x < -3 || p.y < -3 || p.x > f.w + 3 || p.y > f.h + 3) continue;
    const cf = seen(p.x, p.y, 1);
    if (cf < 0.05) continue;
    ctx.globalAlpha = cf * Math.max(0.04, (0.18 + 0.22 * p.z) * d[o + 3] * tw(d[o + 4]) * (0.6 + col.glow * 0.5));
    const s = 0.8 + 0.7 * depthOf(p.z);
    ctx.fillRect(p.x, p.y, s, s);
  }

  // v0.10.1937 — tüm servisler: adsız servis yıldızları; parlaklık ve boyut = yoğunluk (span sayısı)
  const sv = g.stars;
  const starPos: (Pt | null)[] = new Array(sv.length / 5).fill(null);
  const nN = g.nodes.length;
  for (let o = 0; o < sv.length; o += 5) {
    const p = P(sv[o], sv[o + 1], sv[o + 2]);
    if (p.x < -3 || p.y < -3 || p.x > f.w + 3 || p.y > f.h + 3) continue;
    const k = o / 5, focus = hover === nN + k;
    const pop = popState(f.gone.get(nN + k), f.tSec);
    if (pop === null) continue; // patladı: çizilmez, tıklanmaz (starPos null kalır)
    const cf = seen(p.x, p.y, 2);
    if (cf < 0.05) continue;
    starPos[k] = p;
    const depth = depthOf(p.z), lit = 0.3 + 0.7 * sv[o + 3];
    // v0.10.1947 — her servis düğüm: biraz daha belirgin (×1,3 boy, ×1,15 opaklık), odakta ×2 ve tam opak
    ctx.globalAlpha = cf * (pop?.alpha ?? 1) * (focus ? 1 : Math.min(1, (0.28 + 0.55 * lit) * (0.45 + 0.55 * depth) * (0.6 + col.glow * 0.5) * tw(sv[o + 4], 0.9) * 1.15));
    const s = (1 + 1.8 * sv[o + 3]) * g.sizeK * (0.8 + 0.4 * depth) * 1.3 * (focus ? 2 : 1) * (pop?.scale ?? 1);
    if (s < 1.6) { ctx.fillRect(p.x, p.y, s, s); continue; } // küçükler kare (ucuz)
    ctx.beginPath(); ctx.arc(p.x, p.y, s / 2 + 0.3, 0, TAU); ctx.fill();
  }

  // düğüm konumları (hafif nefes)
  const pos = g.nodes.map(nd => P(nd.r + (f.still ? 0 : Math.sin(f.tSec * 0.6 + nd.ph) * 0.004), nd.th, nd.h));

  // v0.10.1989 — tamamen patlamış düğüm (kenar, akış, etiket ve tıklama dışı).
  // Işık ve halka merkezi: yıldız patlamış ya da gizlenmiş olsa da yeri bellidir (starPos yalnız isabet ve ad için).
  const at = (i: number) => { const o = (i - nN) * 5; return i < nN ? pos[i] : P(sv[o], sv[o + 1], sv[o + 2]); };
  const dead = (i: number) => popState(f.gone.get(i), f.tSec) === null;

  // kenarlar
  ctx.strokeStyle = col.arm; ctx.lineWidth = 0.7;
  for (const e of g.edges) {
    if (dead(e.a) || dead(e.b)) continue;
    const focus = hover >= 0 && (e.a === hover || e.b === hover);
    if (!edgeVisible(g.nodes[e.a].arm, g.nodes[e.b].arm, focus)) continue;
    ctx.globalAlpha = focus ? 0.7 : Math.max(0.03, 0.07 + 0.04 * (pos[e.a].z + pos[e.b].z));
    ctx.beginPath(); ctx.moveTo(pos[e.a].x, pos[e.a].y); ctx.lineTo(pos[e.b].x, pos[e.b].y); ctx.stroke();
  }

  // akan noktalar: altın yıldız (çekirdek + küçük hale), hız = kenar ağırlığı × tempo
  for (const k of g.flows) {
    const e = g.edges[k];
    if (dead(e.a) || dead(e.b)) continue;
    const t = f.still ? 0.5 : flowPos(g.flowPh[k], f.tSec, e.w, f.pace);
    const x = pos[e.a].x + (pos[e.b].x - pos[e.a].x) * t, y = pos[e.a].y + (pos[e.b].y - pos[e.a].y) * t;
    const depth = depthOf((pos[e.a].z + pos[e.b].z) / 2);
    const sp = tw(g.flowPh[k] * 20, 3);
    const hr = 5 * (0.8 + 0.2 * col.flowBoost);
    const cf = seen(x, y, 2);
    halo(ctx, x, y, hr, col.flow, cf * Math.min(1, (0.25 + 0.35 * depth) * sp * (0.5 + col.glow * 0.5) * col.flowBoost));
    ctx.globalAlpha = cf * Math.min(1, (0.6 + 0.35 * depth) * sp * col.flowBoost); ctx.fillStyle = col.flow;
    ctx.beginPath(); ctx.arc(x, y, 1.4 * (0.85 + 0.15 * col.flowBoost), 0, TAU); ctx.fill();
  }

  // v0.10.1973 — tıkla gönderilen yıldızlar: kaynaktan bağlı noktaya, kısa kuyrukla, akan noktalarla aynı renk.
  for (const sp of f.sparks) {
    const u = sparkProgress(sp, f.tSec);
    if (u === null) continue;
    const a = at(sp.from), b = at(sp.to);
    for (let j = 3; j >= 0; j--) { // kuyruk: geride kalan 3 soluk nokta
      const t = Math.max(0, u - j * 0.035);
      const x = a.x + (b.x - a.x) * t, y = a.y + (b.y - a.y) * t;
      if (j === 0) halo(ctx, x, y, 7, col.flow, Math.min(1, 0.55 * col.flowBoost));
      ctx.globalAlpha = Math.min(1, (j === 0 ? 1 : 0.5 - j * 0.12) * col.flowBoost); ctx.fillStyle = col.flow;
      ctx.beginPath(); ctx.arc(x, y, j === 0 ? 2 : 1.4 - j * 0.25, 0, TAU); ctx.fill();
    }
  }

  // düğümler: arkadan öne
  const order = g.nodes.map((_, i) => i).sort((i, j) => pos[i].z - pos[j].z);
  for (const i of order) {
    const pop = popState(f.gone.get(i), f.tSec);
    if (pop === null) continue;
    const nd = g.nodes[i], p = pos[i], depth = depthOf(p.z), focus = i === hover;
    // v0.10.1983 (operatör: "yıldızların çevresinde gölge olmasın, bir tık daha küçük") — hale yok, %85 boy.
    const r = nodeRadius(nd, depth, focus) * 0.85 * (pop?.scale ?? 1), cf = seen(p.x, p.y, r), a = nodeAlpha(nd, depth, focus) * (pop?.alpha ?? 1) * cf;
    if (cf < 0.05) continue;
    // v0.10.1985 (operatör: "noktaların çevresinde hale tekrar olabilir ama daha az") — hale geri, eskinin
    // ~%40 opaklığı ve daha dar yarıçapla (HALO_K).
    if (nd.tier === 'queue') { // kuyruk: turkuaz halka
      halo(ctx, p.x, p.y, r * 2.2, col.mq, cf * HALO_K * (0.08 + 0.22 * col.glow) * (0.5 + depth));
      ctx.globalAlpha = a; ctx.strokeStyle = col.mq; ctx.lineWidth = 1.4;
      ctx.beginPath(); ctx.arc(p.x, p.y, r * 1.15, 0, TAU); ctx.stroke(); continue;
    }
    if (nd.tier === 'db') { // veritabanı: mor yuvarlak nokta + hafif hale
      halo(ctx, p.x, p.y, r * 2.2, col.arm, cf * HALO_K * (0.1 + 0.25 * col.glow) * (0.5 + depth));
      ctx.globalAlpha = a; ctx.fillStyle = col.arm;
      ctx.beginPath(); ctx.arc(p.x, p.y, r * 0.9, 0, TAU); ctx.fill(); continue;
    }
    if (nd.tier === 'gw' || nd.weight > 0.55 || focus) {
      halo(ctx, p.x, p.y, r * 2.8, col.star, cf * HALO_K * (0.12 + 0.3 * col.glow) * (0.35 + 0.65 * nd.weight) * (0.5 + depth));
    }
    ctx.globalAlpha = a; ctx.fillStyle = col.star;
    ctx.beginPath(); ctx.arc(p.x, p.y, r, 0, TAU); ctx.fill();
  }

  // etiketler (yalnız isimli kipte ad gelir)
  ctx.font = chartMonoFont(11);
  const cands: LabelCand[] = [];
  // Odaktaki noktanın bağlıları: etiket kümesinde olmasalar da adlarıyla, tam opak, yerleşimde önce.
  const linked = new Set(hover >= 0 ? sparkTargets(g, hover) : []);
  for (const i of order) {
    const nd = g.nodes[i], depth = depthOf(pos[i].z);
    if (f.gone.has(i) || !nd.name || seen(pos[i].x, pos[i].y, 3) < 0.05) continue;
    if (i === hover) continue; // odağın adı ayrı yerleşir ve çizilir (aşağıda)
    const pri = linked.has(i) ? 1 : undefined;
    if (pri === undefined && !wantsLabel(nd, depth, f.labels.has(i))) continue;
    cands.push({ i, x: pos[i].x, y: pos[i].y, w: ctx.measureText(nd.name).width, tier: nd.tier, weight: nd.weight, pri });
  }
  const quiet: Box[] = [{ l: 0, r: f.w, t: 0, b: 58 }, ...(f.calm ? [f.calm] : [])];
  // v0.10.1949 — üzerine gelince yalnız ad (bağlantılı düğüm ya da servis yıldızı). Hep yazılır ve önce yer tutar: ötekiler üstüne binmez.
  const hp = hover >= 0 && hover < nN ? pos[hover] : hover >= nN ? starPos[hover - nN] : null;
  const hn = hover >= 0 && hover < nN ? g.nodes[hover].name : hover >= nN ? g.starNames[hover - nN] : undefined;
  if (hp && hn) {
    ctx.globalAlpha = 1; ctx.font = chartMonoFont(12);
    const c = { x: hp.x, y: hp.y, w: ctx.measureText(hn).width };
    const left = (labelSide(c, f.card, quiet, f.w) ?? (c.x + 10 + c.w > f.w ? 'l' : 'r')) === 'l';
    label(ctx, hn, left ? Math.max(4, c.x - 9 - c.w) : c.x + 9, c.y + 4, col);
    const b = labelBox(c, left);
    quiet.push({ l: b.l - 4, r: b.r + 4, t: b.t - 2, b: b.b + 2 });
    ctx.font = chartMonoFont(11);
  }
  for (const i of placeLabels(cands, f.card, quiet, f.w)) {
    const c = { x: pos[i].x, y: pos[i].y, w: ctx.measureText(g.nodes[i].name ?? '').width };
    ctx.globalAlpha = linked.has(i) ? 1 : Math.min(0.85, (depthOf(pos[i].z) - 0.3) * 1.3);
    label(ctx, g.nodes[i].name ?? '', labelSide(c, f.card, quiet, f.w) === 'l' ? c.x - 8 - c.w : c.x + 8, c.y + 3, col);
  }
  ctx.globalAlpha = 1;
  // v0.10.1978 — yörünge halkası: noktanın çevresinde dönen kesikli halka + üç uydu, Traces süre rengi (--orange).
  if (f.orbit) {
    const u = orbitProgress(f.orbit.t0, f.tSec);
    const c = at(f.orbit.at);
    if (u !== null) {
      const fade = u < 0.15 ? u / 0.15 : u > 0.8 ? (1 - u) / 0.2 : 1;
      const rr = 10 + 12 * Math.min(1, u * 4);
      halo(ctx, c.x, c.y, rr * 1.8, col.flow, 0.35 * fade);
      ctx.globalAlpha = 0.9 * fade; ctx.strokeStyle = col.flow; ctx.lineWidth = 1.4;
      ctx.setLineDash([4, 3]); ctx.lineDashOffset = -f.tSec * 20;
      ctx.beginPath(); ctx.ellipse(c.x, c.y, rr, rr * 0.55, -0.35, 0, TAU); ctx.stroke();
      ctx.setLineDash([]);
      ctx.fillStyle = col.otel; // uydular OTel mavisi (halka Traces süre rengi)
      for (let m = 0; m < 3; m++) {
        const a = f.tSec * 2.4 + (m * TAU) / 3;
        const ox = Math.cos(a) * rr, oy = Math.sin(a) * rr * 0.55, rot = -0.35;
        const x = c.x + ox * Math.cos(rot) - oy * Math.sin(rot), y = c.y + ox * Math.sin(rot) + oy * Math.cos(rot);
        ctx.beginPath(); ctx.arc(x, y, 2, 0, TAU); ctx.fill();
      }
    }
  }

  // v0.10.1977 — kara delik (koyu disk + turuncu yığılma halkası) ve big bang parlaması.
  if (W.hole > 0) {
    const r = v.R * 0.07 * W.hole;
    halo(ctx, core.x, core.y, r * 3.2, col.flow, 0.55 * W.hole);
    ctx.globalAlpha = W.hole; ctx.fillStyle = '#000';
    ctx.beginPath(); ctx.arc(core.x, core.y, r, 0, TAU); ctx.fill();
    ctx.globalAlpha = 0.8 * W.hole; ctx.strokeStyle = col.flow; ctx.lineWidth = 2;
    ctx.beginPath(); ctx.arc(core.x, core.y, r * 1.15, 0, TAU); ctx.stroke();
  }
  if (W.flash > 0) {
    halo(ctx, core.x, core.y, v.R * (0.15 + 1.4 * (1 - W.flash)), '#ffffff', W.flash);
    halo(ctx, core.x, core.y, v.R * (0.05 + 0.6 * (1 - W.flash)), col.flow, W.flash * 0.8);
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
  /** Toplam throughput temposu ∈ [0,1] (son / 24 sa tepe): dönüş ve akış hızı. */
  pace?: number;
  /** v0.10.1977 — her artışında kara delik → big bang (LoginPage, S R E). 0 = hiç. */
  bigBang?: number;
  /** Space × 3: kart gizli, yalnız galaksi. */
  bare?: boolean;
}) {
  const ref = useRef<HTMLCanvasElement>(null);
  const bangRef = useRef<(() => void) | null>(null);
  const goneRef = useRef(new Map<number, number>());
  useEffect(() => { if (bigBang > 0) bangRef.current?.(); }, [bigBang]);
  const repaintRef = useRef<(() => void) | null>(null);
  // Hareketsiz kipte kart gizlenip gelince kare yeniden çizilir (döngü yok).
  useEffect(() => { repaintRef.current?.(); }, [bare]);
  const themeTick = useThemeTick();
  // BİR KEZ: galaksi ilk gelen grafikle kurulur; `graph` sonradan değişse de yeniden kurulmaz.
  const [galaxy] = useState<Galaxy>(() => {
    const t = thinGraph(graph.nodes, graph.edges);
    // v0.10.1937 — yıldızın komşu dizini seyreltilmiş grafiğe çevrilir (düşen komşu → -1).
    const at = new Map(t.nodes.map((n, i) => [n.id, i]));
    const stars = (graph.stars ?? []).map(([w, near], k) => ({
      w, near: at.get(graph.nodes[near]?.id ?? '') ?? -1, name: graph.star_names?.[k] || undefined,
    }));
    return buildGalaxy(t.nodes, t.edges, graph.seed ?? seedOfIds(graph.nodes.map(n => n.id)), undefined, undefined, stars);
  });
  // v0.10.1918 — etiketlenecek servisler her açılışta RASTGELE.
  // v0.10.1931 — veri katmanı: her veritabanı/konu adı bir kez (en ağır düğümde).
  const [labels] = useState<Set<number>>(() => new Set([...pickLabelSet(galaxy, MAX_LABELS, Math.random), ...pickBackendLabels(galaxy)]));
  // Görünüm (açı/eğim/hız) efekt yeniden kurulunca (tema değişimi) korunur.
  const view = useRef({ angle: 0, tilt: TILT0, vel: 0, tiltVel: 0 });
  const paceRef = useRef(pace);
  useEffect(() => { paceRef.current = pace; }, [pace]);

  useEffect(() => {
    const canvas = ref.current;
    const ctx = canvas?.getContext('2d');
    if (!canvas || !ctx) return;
    const col = readColors(); // tema değişince (themeTick) efekt yeniden kurulur
    const st = view.current;
    let w = 0, h = 0, dpr = 1, R = 1;
    let raf = 0, last = 0, prev = performance.now();
    let pos: Pt[] = [];
    let starPos: (Pt | null)[] = [];
    let card: Box | null = null; // son çizimdeki kart kutusu (isabet testi de okur)
    let calm: Box | null = null; // son çizimdeki durum satırı kutusu: arkasındaki nokta seçilmez
    let slow = 1; // dönüş çarpanı (odakta küçülür)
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
      R = Math.max(w, h) * 0.6;
    };
    const boxOf = (el: HTMLElement | null | undefined): Box | null => {
      if (!el) return null;
      const a = el.getBoundingClientRect(), c = canvas.getBoundingClientRect();
      return { l: a.left - c.left, r: a.right - c.left, t: a.top - c.top, b: a.bottom - c.top };
    };
    const paint = (tSec: number, still: boolean) => {
      card = avoidRef?.current?.ariaHidden === 'true' ? null : boxOf(avoidRef?.current); // yalnız galaksi kipinde kart yok
      calm = boxOf(calmRef?.current);
      ({ pos, starPos } = drawFrame(ctx, {
        card, calm,
        g: galaxy, v: { angle: st.angle, tilt: st.tilt, cx: w / 2, cy: h / 2, R }, w, h, dpr, tSec, still,
        col, pace: paceRef.current, hover, labels, sparks,
        warp: bangT0 >= 0 ? bigBangWarp(tSec - bangT0) : NO_WARP,
        orbit, gone,
      }));
    };
    // Durağan karede de saat işler: uçan yıldız / patlama / halka tSec'e bakar (parıltı ve akış `still` ile sabit).
    const paintStill = () => paint((performance.now() - t0) / 1000, true);
    repaintRef.current = () => { if (!animated) paintStill(); };
    const tick = (now: number) => {
      raf = 0;
      if (document.hidden) return; // görünür olunca visibilitychange yeniden başlatır
      const dt = Math.min(0.1, (now - prev) / 1000); prev = now;
      if (!dragging && animated) {
        st.angle += st.vel * dt; st.tilt += st.tiltVel * dt;
        const fr = Math.pow(0.12, dt); st.vel *= fr; st.tiltVel *= fr; // bırakınca yavaşça durur
        // Odakta dönüş yumuşakça yavaşlar: nokta imlecin altından kaçmaz (on tık, ad okuma).
        slow += ((hover >= 0 ? 0.06 : 1) - slow) * Math.min(1, dt * 6);
        st.angle += spinRate(paceRef.current) * slow * dt; // dönüş hızı = throughput temposu
        st.tilt += (TILT0 - st.tilt) * Math.min(1, dt * 0.25); // eğim yavaşça varsayılana döner
      }
      if (sparks.length) sparks = pruneSparks(sparks, (now - t0) / 1000);
      // yıldız uçarken kare atlanmaz (akıcı uçuş); aksi kare bütçesi aynen
      if (bangT0 >= 0 && (now - t0) / 1000 - bangT0 > BH_TOTAL) bangT0 = -1;
      if (orbit && orbitProgress(orbit.t0, (now - t0) / 1000) === null) orbit = null;
      if (sparks.length || bangT0 >= 0 || orbit || shouldDraw(now, last)) { last = now; paint((now - t0) / 1000, !animated); }
      // Hareketsiz kipte döngü yalnız tıkla başlayan hareket sürerken yaşar; bitince son temiz kare.
      if (loopNeeded(animated, sparks.length, orbit !== null, bangT0 >= 0)) raf = requestAnimationFrame(tick);
      else paintStill();
    };
    const kick = () => { if (!raf && !document.hidden) { prev = performance.now(); raf = requestAnimationFrame(tick); } };
    const start = () => { if (loopNeeded(animated, sparks.length, orbit !== null, bangT0 >= 0)) kick(); };
    const onVis = () => { if (document.hidden) { if (raf) cancelAnimationFrame(raf); raf = 0; } else start(); };

    // ── sürükleme: bütün galaksi BİRLİKTE döner (yatay) ve eğilir (dikey) ──
    const local = (e: PointerEvent) => { const r = canvas.getBoundingClientRect(); return { x: e.clientX - r.left, y: e.clientY - r.top }; };
    const onDown = (e: PointerEvent) => {
      if (e.button !== 0) return;
      e.preventDefault(); // metin seçimi başlamasın
      // v0.10.1982 (operatör: "arka plana tıklayıp yazınca da algılamıyor") — preventDefault odağı giriş
      // kutusunda bırakıyordu; galaksiye tıklayınca odak bırakılır, kısayollar (Space × 3, S R E) çalışır.
      const act = document.activeElement;
      if (act instanceof HTMLElement && act !== document.body) act.blur();
      dragging = true; const p = local(e); lx = p.x; ly = p.y; lt = performance.now(); st.vel = 0; st.tiltVel = 0;
      downX = p.x; downY = p.y; downT = e.timeStamp || lt;
      canvas.setPointerCapture?.(e.pointerId);
      canvas.style.cursor = 'grabbing';
    };
    const hitAt = (p: { x: number; y: number }) => {
      let best = -1, bd = HOVER_PX;
      for (let i = 0; i < pos.length; i++) { if (gone.has(i) || Math.min(cardFade(pos[i].x, pos[i].y, 3, card), cardFade(pos[i].x, pos[i].y, 3, calm)) < 0.05) continue; const d = Math.hypot(pos[i].x - p.x, pos[i].y - p.y); if (d < bd) { bd = d; best = i; } }
      // v0.10.1947 — adı olan servis yıldızları; bağlantılı düğüm 4 px öncelikli
      for (let k = 0; k < starPos.length; k++) {
        const q = starPos[k];
        if (!q || !galaxy.starNames[k] || gone.has(pos.length + k)) continue;
        const d = Math.hypot(q.x - p.x, q.y - p.y);
        if (d < bd - 4) { bd = d + 4; best = pos.length + k; }
      }
      return best;
    };
    const onMove = (e: PointerEvent) => {
      const p = local(e);
      if (dragging) {
        const now = performance.now(), dts = Math.max(0.008, (now - lt) / 1000);
        const da = (p.x - lx) / (R * 0.9), dtl = (p.y - ly) / (R * 1.6);
        st.angle += da; st.tilt = Math.min(TILT_MAX, Math.max(TILT_MIN, st.tilt - dtl));
        st.vel = st.vel * 0.6 + (da / dts) * 0.4; st.tiltVel = st.tiltVel * 0.6 + (-dtl / dts) * 0.4;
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
        st.vel = 0; st.tiltVel = 0; // tık galaksiyi savurmasın
        clicks.push(ts); while (clicks.length > 20) clicks.shift();
        const nowSec = (now - t0) / 1000;
        streak = nextStreak(streak, hit, ts);
        if (streak.n === ORBIT_CLICKS) {
          // 10. tık: yörünge halkası + BÜTÜN bağlı noktalara yıldız yağmuru; v0.10.1989 — nokta patlar
          // ve sayfa yenilenene dek kaybolur (operatör: "hepsini o şekilde patlatabilsin").
          orbit = { at: hit, t0: nowSec };
          gone.set(hit, nowSec); streak = null; hover = -1;
          const all = sparkTargets(galaxy, hit, ORBIT_TARGETS);
          if (all.length) sparks = pruneSparks([...sparks, ...spawnSparks(hit, all, nowSec, 4)], nowSec);
        } else {
          const targets = sparkTargets(galaxy, hit);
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
      st.angle = 0; st.tilt = TILT0; st.vel = 0; st.tiltVel = 0; if (!animated) paintStill();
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
  }, [galaxy, labels, animated, themeTick, avoidRef, calmRef]);

  return <canvas ref={ref} aria-hidden="true" data-testid="login-topology"
    className="absolute inset-0 size-full select-none touch-none" />;
}

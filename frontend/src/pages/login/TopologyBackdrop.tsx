// TopologyBackdrop — v0.10.1909 (Login topoloji arka planı, audit §6.3).
// v0.10.1928 (operatör: "veriye bağlı galaksi en iyisi"; mockup "Login Galaksi"):
// topoloji kartın ARKASINDA bir sarmal GALAKSİ olarak çizilir (lib/loginTopology/
// galaxy): her gateway bir kol, BFF ve servisler o kol boyunca; boyut/parlaklık =
// trafik, dönüş ve akan noktaların hızı = toplam throughput (`pace`). Sürükleme
// bütün galaksiyi BİRLİKTE döndürür (yatay) ve eğer (dikey), bırakınca yavaşça
// durur; çift tık başa alır. Üzerine gelince düğüm büyür, bağlantıları parlar,
// adı (isimli kipte) görünür. Kolların çevresinde yıldız tozu.
//
// Durum/uyarı rengi YOK; renkler yalnız tema token'ları (`resolveVar`): yıldız
// v0.10.1933: etiketler zemin renginde (--bg0) ince çerçeveyle çizilir (toz üstünde okunur).
// v0.10.1938 (operatör: "açılış efekti olmasın, direkt açılsın"): 1936'nın açılış hareketi söküldü.
// v0.10.1949 (operatör son kararı: "kart çıkmasına gerek yok, sadece ismi yazsa olur") — üzerine gelince
// YALNIZ ad (zemin çerçeveli etiket); 1946'nın kartı ve 1935'in tür satırı söküldü.
// v0.10.1947: tüm servisler düğüm — servis yıldızları biraz daha belirgin; isimli kipte üzerine gelince
// büyür ve adı yazar (bağlantılı düğüm isabette önce gelir).
// v0.10.1945: kollar arası bağ çizgisi yalnız odakta (edgeVisible); akan noktalar sürer.
// v0.10.1943: etiketler çakışmaz ve kartın altına girmez (placeLabels; kart kutusu `avoidRef`).
// --accent2, kol/veri --purple, akan noktalar --orange (Traces süre çizgisiyle AYNI token; v0.10.1932),
// etiket --text2. v0.10.1931: veritabanı mor YUVARLAK nokta + hafif hale (kare değil),
// kuyruk --teal İÇİ BOŞ halka; ikisi de adıyla (veritabanı adı / konu), her ad bir kez. Parıltı gücü zeminin koyuluğuna göre (koyu temada güçlü).
// Performans: 30 fps tavanı, DPR ≤ 2, `document.hidden`'da rAF durur,
// `prefers-reduced-motion`'da kendiliğinden hareket yok (sürükleme çalışır).
// v0.10.2150 — o kipte TIK da çalışır: yıldız uçarken geçici kare döngüsü koşar,
// bitince durur (uzak masaüstü oturumları animasyonu kapalı bildirir; tık ölüydü).
// v0.10.2508 — aynı gerekçeyle S R E (kara delik → big bang) ve Space × 3 de o kipte çalışır;
// tık süresi olayın kendi zaman damgasıyla ölçülür (yavaş makinede geciken işleyici tıkı kaçırmasın).
// v0.10.2508 (operatör: "bir nokta seçilince bağlantılı olduklarının isimleri çıkmıyor") — odaktaki
// noktanın bağlı olduğu noktalar da adlarıyla yazılır (en çok MAX_TARGETS, kenar ağırlığına göre).
// Galaksi ilk gelen grafikle BİR KEZ kurulur. Dekoratif: aria-hidden; olay alır
// (sürükleme) — kart ve üst çubuk üstte olduğundan yalnız kart DIŞINDA.
import { useEffect, useRef, useState, type RefObject } from 'react';
import { chartMonoFont, resolveVar } from '@/lib/chart/resolveVar';
import { useThemeTick } from '@/lib/useThemeTick';
import { MAX_LABELS, loopNeeded, shouldDraw, thinGraph } from '@/lib/loginTopology/frame';
import {
  alongArm, armAngle, boxHit, buildGalaxy, cardFade, depthOf, MAX_ARC, edgeVisible, flowPos, isDarkColor, placeNames, type Box, type Disc, type NameCand,
  nodeAlpha, nodeRadius, pickBackendLabels, pickLabelSet, project, spinRate, TILT0, TILT_MAX, TILT_MIN, wantsLabel, type Galaxy, type Pt, type View,
} from '@/lib/loginTopology/galaxy';
import { seedOfIds } from '@/lib/loginTopology/prng';
import { bigBangWarp, BH_TOTAL, NO_WARP, type Warp } from '@/lib/loginTopology/eggs'; // v0.10.1977
import { burstSize, nextStreak, orbitProgress, popState, ORBIT_CLICKS, ORBIT_TARGETS, pruneSparks, sparkProgress, sparkTargets, spawnSparks, type Spark, type Streak } from '@/lib/loginTopology/sparks'; // v0.10.1973 / 1978
import type { LoginSummaryEdge, LoginSummaryNode } from '@/lib/types';

export interface BackdropGraph {
  nodes: LoginSummaryNode[]; edges: LoginSummaryEdge[]; seed?: number; stars?: [number, number][];
  star_names?: string[];
}

interface Colors { star: string; arm: string; mq: string; flow: string; otel: string; label: string; bg: string; strong: string; dark: boolean; glow: number; flowBoost: number }

function readColors(): Colors {
  const bg = resolveVar('var(--bg0)');
  const dark = isDarkColor(bg);
  return {
    bg, dark, strong: resolveVar('var(--text)'),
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

/** Kol bulutunun disk düzlemindeki yarı genişliği (R biriminde) ve doku boyu (px). */
const NEB = 1.25;
const NEB_PX = 1200;
/** Bulutun ekrandaki gücü: noktalar ve adlar önde, sarmal arkada kalsın (operatör 2026-12-31: "biraz daha az parlasın"). */
const NEB_ALPHA = 0.6;
/**
 * Kolların kesintisiz bulutu: disk düzleminde (kuş bakışı) BİR KEZ çizilir, her karede döndürülüp eğilerek
 * tek drawImage ile basılır. İçte mor, dışa doğru mavi; geniş pus + ince omurga. Çekirdek ışığı da burada.
 */
function buildNebula(g: Galaxy, col: Colors): HTMLCanvasElement {
  const c = document.createElement('canvas'); c.width = c.height = NEB_PX;
  const ctx = c.getContext('2d');
  if (!ctx) return c;
  const U = NEB_PX / (2 * NEB), m = NEB_PX / 2;
  const k = col.dark ? 1.1 : 1.15;
  halo(ctx, m, m, U * 0.74, col.star, (col.dark ? 0.2 : 0.26) * k);
  halo(ctx, m, m, U * 0.42, col.arm, (col.dark ? 0.12 : 0.26) * k);
  for (let a = 0; a < g.arms; a++) {
    // eşit yay adımı: r'ye göre değil açıya göre ilerle (boncuklanma olmasın)
    const th0 = Math.log(0.18 + 0.1) * g.twist, th1 = Math.log(0.18 + 1.05) * g.twist;
    const steps = Math.ceil((th1 - th0) / 0.022);
    for (let i = 0; i <= steps; i++) {
      const u = i / steps, r = Math.exp((th0 + (th1 - th0) * u) / g.twist) - 0.18;
      const th = armAngle(g, a, r), x = m + r * Math.cos(th) * U, y = m + r * Math.sin(th) * U;
      const env = Math.min(1, u / 0.12) * Math.min(1, (1 - u) / 0.1)
        * (0.42 + 0.5 * Math.min(1, r / 0.6) + 0.45 * Math.min(1, Math.max(0, (r - 0.6) / 0.25))); // iki uç da söner; kartın arkası sakin, dış kol dolgun
      const wob = 0.82 + 0.18 * Math.sin(th * 3.1 + a * 2.3); // hafif düzensizlik: şerit değil bulut
      // geniş pus üç adımda bir, üç kat güçlü: çok düşük alfalar 8 bitte halka halka bant bırakıyordu
      if (i % 3 === 0) halo(ctx, x, y, U * (0.06 + 0.075 * r) * wob, r < 0.5 ? col.arm : col.star, 0.066 * env * wob * k);
      halo(ctx, x, y, U * (0.022 + 0.022 * r), col.star, 0.03 * env * wob * k);
    }
  }
  return c;
}

/** Maske çözünürlüğü: bulanık olduğundan çeyrek boy yeter. */
const MASK_K = 0.25;
/**
 * Sakin alan maskesi: durum satırının arkası tamamen, kartın çevresi hafifçe silinir (kenarı yumuşak).
 * Bulanıklık pahalı olduğundan yalnız kutular değişince çizilir; her karede tek drawImage.
 */
function buildMask(w: number, h: number, calm: Box | null, card: Box | null): HTMLCanvasElement {
  const c = document.createElement('canvas');
  c.width = Math.max(1, Math.round(w * MASK_K)); c.height = Math.max(1, Math.round(h * MASK_K));
  const ctx = c.getContext('2d');
  if (!ctx) return c;
  const OFF = 6000;
  const soft = (b: Box, blur: number, a: number) => {
    ctx.globalAlpha = a; ctx.fillStyle = '#000'; ctx.shadowColor = '#000';
    ctx.shadowBlur = blur * MASK_K; ctx.shadowOffsetX = OFF * MASK_K; // yalnız gölge görünür (şeklin kendisi ekran dışında)
    ctx.fillRect(b.l - 8 - OFF, b.t - 6, b.r - b.l + 16, b.b - b.t + 12);
  };
  ctx.scale(MASK_K, MASK_K);
  if (calm) soft(calm, 26, 1);
  if (card) soft(card, 34, 0.42);
  return c;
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
  /** Etiket konmayacak kutu (login kartı), tuval koordinatında; yoksa null. */
  avoid: Box | null;
  /** Etiket konmayacak diğer kutular (üst çubuk, sol alt durum satırı) */
  quiet: readonly Box[];
  /** Sakin alan maskesi (buildMask). */
  mask: HTMLCanvasElement;
  neb: HTMLCanvasElement;
  /** Etiketin yumuşak belirme durumu (düğüm → opaklık, yön); kareler arası yaşar. */
  fade: Map<number, Slot & { a: number }>;
  /** İlk karede etiketler doğrudan yerinde (açılış hareketi yok). */
  fadeReady: boolean;
}

/** Adın yeri (placeNames) ve son karedeki kutusu. */
interface Slot { slot: number; box: Box }
/** Etiket belirme adımı (kare başına). */
const FADE_STEP = 0.08;

/** Etiket: zemin renginde ince çerçeve + metin (yıldız tozundan ayrışsın). */
function label(ctx: CanvasRenderingContext2D, text: string, x: number, y: number, col: Colors, strong = false) {
  ctx.lineJoin = 'round'; ctx.lineWidth = 5; ctx.strokeStyle = col.bg;
  ctx.strokeText(text, x, y);
  ctx.fillStyle = strong ? col.strong : col.label; ctx.fillText(text, x, y);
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
  const tw = (ph: number, k = 1.3) => (f.still ? 1 : 0.7 + 0.3 * Math.sin(f.tSec * k + ph));

  const core = P(0, 0, 0);
  // kol bulutu + çekirdek ışığı: disk düzlemindeki doku, project() ile aynı dönüş ve eğimle
  // S R E çöküşünde kollar kayarak büzülür; tek parça doku buna uymaz, o sırada söner.
  const nebA = Math.max(0, 1 - Math.abs(1 - W.k) * 2.5) * Math.max(0, 1 - Math.abs(W.spin) * 0.8);
  if (nebA > 0) {
    ctx.save();
    ctx.translate(v.cx, v.cy); ctx.scale(1, Math.cos(v.tilt)); ctx.rotate(v.angle + W.spin);
    const s = v.R * NEB * W.k;
    ctx.globalAlpha = nebA * NEB_ALPHA; ctx.imageSmoothingQuality = 'high';
    ctx.drawImage(f.neb, -s, -s, s * 2, s * 2);
    ctx.restore();
  }

  // yıldız tozu (1–1,5 px kareler: en ucuz çizim)
  ctx.fillStyle = col.star;
  const d = g.dust;
  for (let o = 0; o < d.length; o += 5) {
    const p = P(d[o], d[o + 1], d[o + 2]);
    if (p.x < -3 || p.y < -3 || p.x > f.w + 3 || p.y > f.h + 3) continue;
    ctx.globalAlpha = (0.55 + 0.1 * p.z) * d[o + 3] * tw(d[o + 4]);
    const s = 1.1 + 0.4 * depthOf(p.z);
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
    const cf = cardFade(p.x, p.y, 1, f.avoid);
    if (cf < 0.05) continue; // kartın arkasında / kenarında
    starPos[k] = p;
    const depth = depthOf(p.z), lit = 0.3 + 0.7 * sv[o + 3];
    // v0.10.1947 — her servis düğüm: biraz daha belirgin (×1,3 boy, ×1,15 opaklık), odakta ×2 ve tam opak
    ctx.globalAlpha = cf * (pop?.alpha ?? 1) * (focus ? 1 : Math.min(1, (0.35 + 0.6 * lit) * (0.8 + 0.2 * depth) * tw(sv[o + 4], 0.9)));
    const s = (1 + 1.8 * sv[o + 3]) * g.sizeK * (0.8 + 0.4 * depth) * 1.3 * (focus ? 2 : 1) * (pop?.scale ?? 1);
    if (s < 1.6) { ctx.fillRect(p.x, p.y, s, s); continue; } // küçükler kare (ucuz)
    ctx.beginPath(); ctx.arc(p.x, p.y, s / 2 + 0.3, 0, TAU); ctx.fill();
  }

  // düğüm konumları (hafif nefes)
  const live = f.still ? g.nodes : g.nodes.map(nd => ({ ...nd, r: nd.r + Math.sin(f.tSec * 0.6 + nd.ph) * 0.004 }));
  const pos = live.map(nd => P(nd.r, nd.th, nd.h));

  // v0.10.1989 — tamamen patlamış düğüm (kenar, akış, etiket ve tıklama dışı).
  const dead = (i: number) => popState(f.gone.get(i), f.tSec) === null;

  // kenarlar: aynı koldaki bağ düz kiriş değil, kolu izleyen eğri (ekranı kesen çizgi yok)
  const along = (a: number, b: number, t: number) => {
    const A = live[a], B = live[b]; // nefes alan konum: eğri uçta kırılmaz
    if (A.arm === B.arm) { const q = alongArm(g, A, B, t); return P(q.r, q.th, q.h); }
    const d = Math.atan2(Math.sin(B.th - A.th), Math.cos(B.th - A.th)); // kollar arası: diskin çevresinden kısa yay
    return P(A.r + (B.r - A.r) * t, A.th + d * t, A.h + (B.h - A.h) * t);
  };
  ctx.strokeStyle = col.arm; ctx.lineWidth = 0.8; ctx.lineJoin = 'round';
  const lit = hover >= 0 && hover < nN ? g.edges.map((_, k) => k).filter(k => g.edges[k].a === hover || g.edges[k].b === hover) : [];
  for (const k of [...g.links, ...lit]) {
    const e = g.edges[k];
    if (dead(e.a) || dead(e.b)) continue;
    const focus = hover >= 0 && (e.a === hover || e.b === hover);
    if (!edgeVisible(g.nodes[e.a].arm, g.nodes[e.b].arm, focus)) continue;
    const arc = Math.abs(g.nodes[e.a].th - g.nodes[e.b].th);
    ctx.globalAlpha = focus ? 0.75 : 0.11 * (1 - 0.45 * arc / MAX_ARC);
    ctx.beginPath(); ctx.moveTo(pos[e.a].x, pos[e.a].y);
    const m = Math.max(1, Math.ceil(arc / 0.07));
    for (let k = 1; k < m; k++) { const q = along(e.a, e.b, k / m); ctx.lineTo(q.x, q.y); }
    ctx.lineTo(pos[e.b].x, pos[e.b].y); ctx.stroke();
  }

  // akan noktalar: kol boyunca süzülen küçük ışık + iki soluk iz, hız = kenar ağırlığı × tempo
  ctx.fillStyle = col.flow;
  const names = [...f.fade.values()]; // akan ışık adın altından geçerken söner
  for (const k of g.flows) {
    const e = g.edges[k];
    if (dead(e.a) || dead(e.b)) continue;
    const t = f.still ? 0.5 : flowPos(g.flowPh[k], f.tSec, e.w, f.pace);
    const ends = Math.min(1, t / 0.12, (1 - t) / 0.12); // düğümde doğar, düğümde söner (sıçrama yok)
    const back = 0.05 / Math.max(0.3, Math.abs(g.nodes[e.a].th - g.nodes[e.b].th));
    for (let j = 2; j >= 0; j--) {
      const q = along(e.a, e.b, Math.max(0, t - j * back)), depth = depthOf(q.z);
      if (names.some(n => boxHit(n.box, { l: q.x, r: q.x, t: q.y, b: q.y }, 7))) continue;
      const cf = cardFade(q.x, q.y, 2, f.avoid);
      if (j === 0) halo(ctx, q.x, q.y, 6, col.flow, cf * (0.3 + 0.25 * depth) * ends * (0.6 + 0.4 * col.flowBoost));
      ctx.globalAlpha = cf * Math.min(1, (0.7 + 0.3 * depth) * ends * (j === 0 ? 1 : 0.42 / j));
      ctx.beginPath(); ctx.arc(q.x, q.y, 1.7 - j * 0.35, 0, TAU); ctx.fill();
    }
  }

  // v0.10.1973 — tıkla gönderilen yıldızlar: kaynaktan bağlı noktaya, kısa kuyrukla, akan noktalarla aynı renk.
  for (const sp of f.sparks) {
    const u = sparkProgress(sp, f.tSec);
    if (u === null) continue;
    const a = sp.from < nN ? pos[sp.from] : starPos[sp.from - nN];
    const b = sp.to < nN ? pos[sp.to] : starPos[sp.to - nN];
    if (!a || !b) continue;
    for (let j = 3; j >= 0; j--) { // kuyruk: geride kalan 3 soluk nokta
      const t = Math.max(0, u - j * 0.035);
      // çizgiyle aynı yolu izler (yıldızdan çıkan kısa uçuş düz)
      const q = sp.from < nN && sp.to < nN ? along(sp.from, sp.to, t) : null;
      const x = q ? q.x : a.x + (b.x - a.x) * t, y = q ? q.y : a.y + (b.y - a.y) * t;
      if (j === 0) halo(ctx, x, y, 7, col.flow, Math.min(1, 0.55 * col.flowBoost));
      ctx.globalAlpha = Math.min(1, (j === 0 ? 1 : 0.5 - j * 0.12) * col.flowBoost); ctx.fillStyle = col.flow;
      ctx.beginPath(); ctx.arc(x, y, j === 0 ? 2 : 1.4 - j * 0.25, 0, TAU); ctx.fill();
    }
  }

  // görünen yarıçap (gateway yörüngesi / kuyruk halkası dahil): adlar bunların hiçbirine değmez
  const discs: Disc[] = [];
  const radOf = (i: number, r: number) => (g.nodes[i].tier === 'gw' ? r + 5 : g.nodes[i].tier === 'queue' ? r * 1.15 + 0.7 : r);

  // düğümler: arkadan öne
  const order = g.nodes.map((_, i) => i).sort((i, j) => (g.nodes[i].tier === 'gw' ? 9 : 0) - (g.nodes[j].tier === 'gw' ? 9 : 0) || pos[i].z - pos[j].z); // gateway hep üstte
  for (const i of order) {
    const pop = popState(f.gone.get(i), f.tSec);
    if (pop === null) continue;
    const nd = g.nodes[i], p = pos[i], depth = depthOf(p.z), focus = i === hover;
    // v0.10.1983 (operatör: "yıldızların çevresinde gölge olmasın, bir tık daha küçük") — hale yok, %85 boy.
    const r0 = nodeRadius(nd, depth, focus) * 0.85 * (pop?.scale ?? 1), cf = cardFade(p.x, p.y, radOf(i, r0), f.avoid);
    if (cf < 0.05) continue; // kart kenarında yarım nokta kalmaz: küçülerek söner
    const r = r0 * (0.35 + 0.65 * cf);
    const fa = cf * (pop?.alpha ?? 1), a = nodeAlpha(nd, depth, focus) * fa;
    discs.push({ i, x: p.x, y: p.y, r: radOf(i, r) });
    // v0.10.1985 (operatör: "noktaların çevresinde hale tekrar olabilir ama daha az") — hale geri, eskinin
    // ~%40 opaklığı ve daha dar yarıçapla (HALO_K).
    // İri noktanın çevresinde zemin renginde ince boşluk: toz ve komşularıyla kaynaşmasın.
    if (r > 2.6) { ctx.globalAlpha = 0.85 * fa; ctx.fillStyle = col.bg; ctx.beginPath(); ctx.arc(p.x, p.y, r + 1.5, 0, TAU); ctx.fill(); }
    if (nd.tier === 'queue') { // kuyruk: turkuaz halka
      halo(ctx, p.x, p.y, r * 2.2, col.mq, fa * HALO_K * (0.08 + 0.22 * col.glow) * (0.5 + depth));
      ctx.globalAlpha = a; ctx.strokeStyle = col.mq; ctx.lineWidth = 1.4;
      ctx.beginPath(); ctx.arc(p.x, p.y, r * 1.15, 0, TAU); ctx.stroke(); continue;
    }
    if (nd.tier === 'db') { // veritabanı: mor yuvarlak nokta + hafif hale
      halo(ctx, p.x, p.y, r * 2.2, col.arm, fa * HALO_K * (0.1 + 0.25 * col.glow) * (0.5 + depth));
      ctx.globalAlpha = a; ctx.fillStyle = col.arm;
      ctx.beginPath(); ctx.arc(p.x, p.y, r * 0.9, 0, TAU); ctx.fill(); continue;
    }
    if (nd.tier === 'gw' || nd.weight > 0.55 || focus) {
      halo(ctx, p.x, p.y, r * 2.8, col.star, fa * HALO_K * (0.12 + 0.3 * col.glow) * (0.35 + 0.65 * nd.weight) * (0.5 + depth));
    }
    ctx.globalAlpha = a; ctx.fillStyle = col.star;
    ctx.beginPath(); ctx.arc(p.x, p.y, r, 0, TAU); ctx.fill();
    if (nd.tier === 'gw') { // giriş kapısı: dolu nokta + ince dış yörünge (kuyruğun içi boş halkasından ayrı)
      ctx.globalAlpha = a * 0.45; ctx.strokeStyle = col.star; ctx.lineWidth = 1;
      ctx.beginPath(); ctx.arc(p.x, p.y, r + 4.5, 0, TAU); ctx.stroke();
    }
  }

  // sol alt satırın arkası ve kartın çevresi sakinleşir (metin çarpışması yok, kart kenarı buluttan ayrılır)
  ctx.save(); ctx.globalCompositeOperation = 'destination-out'; ctx.globalAlpha = 1;
  ctx.drawImage(f.mask, 0, 0, f.w, f.h);
  ctx.restore();

  // etiketler (yalnız isimli kipte ad gelir)
  ctx.font = chartMonoFont(12);
  // Odaktaki noktanın adı hep, bağlılarınınki (etiket kümesinde olmasalar da) önce; sonra kendiliğinden adlar.
  const linked = new Set(hover >= 0 ? sparkTargets(g, hover) : []);
  const hn = hover < 0 ? undefined : hover < nN ? g.nodes[hover].name : g.starNames[hover - nN];
  const cands: NameCand[] = [];
  const textOf = new Map<number, string>();
  const want = (i: number, name: string, x: number, y: number, rad: number, tier: string, weight: number, pri?: number) => {
    textOf.set(i, name);
    cands.push({ i, x, y, rad, w: ctx.measureText(name).width, tier, weight, pri, slot: f.fade.get(i)?.slot });
  };
  for (const d of discs) {
    const nd = g.nodes[d.i], pri = d.i === hover ? 0 : linked.has(d.i) ? 1 : undefined;
    if (!nd.name || f.gone.has(d.i) || (W.k !== 1 && pri !== 0)) continue; // S R E sürerken yalnız odağın adı
    if (pri !== undefined || wantsLabel(nd, f.labels.has(d.i))) want(d.i, nd.name, d.x, d.y, d.r, nd.tier, nd.weight, pri);
  }
  const hs = hover >= nN ? starPos[hover - nN] : null;
  if (hs && hn) want(hover, hn, hs.x, hs.y, 3, 'svc', 1, 0); // v0.10.1949 — üzerine gelince yalnız ad
  const placed = placeNames(cands, { w: f.w, h: f.h, card: f.avoid, quiet: f.quiet, discs });
  const shown = new Set(placed.map(p => p.i));
  for (const i of [...f.fade.keys()]) if (!shown.has(i)) f.fade.delete(i); // yer kaybeden ad hemen kalkar: iki ad üst üste binmez
  ctx.textAlign = 'left';
  for (const { i, slot, box } of placed) {
    const cur = f.fade.get(i), now = i === hover || linked.has(i) || f.still || !f.fadeReady;
    const a = now ? 1 : cur && cur.slot === slot ? Math.min(1, cur.a + FADE_STEP) : FADE_STEP;
    f.fade.set(i, { a, slot, box });
    ctx.globalAlpha = a;
    label(ctx, textOf.get(i) ?? '', box.l, box.t + 11, col, i === hover || (i < nN && g.nodes[i].tier === 'gw'));
  }
  ctx.globalAlpha = 1;
  // v0.10.1978 — yörünge halkası: noktanın çevresinde dönen kesikli halka + üç uydu, Traces süre rengi (--orange).
  if (f.orbit) {
    const u = orbitProgress(f.orbit.t0, f.tSec);
    const c = f.orbit.at < nN ? pos[f.orbit.at] : starPos[f.orbit.at - nN];
    if (u !== null && c) {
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

export default function TopologyBackdrop({ graph, animated, pace = 0.6, avoidRef, calmRef, bigBang = 0 }: {
  graph: BackdropGraph; animated: boolean;
  /** v0.10.1943 — etiketlerin girmeyeceği öğe (login kartı). */
  avoidRef?: RefObject<HTMLElement | null>;
  /** Sol alt durum satırı: arkasında nokta ve ad çizilmez. */
  calmRef?: RefObject<HTMLElement | null>;
  /** Toplam throughput temposu ∈ [0,1] (son / 24 sa tepe): dönüş ve akış hızı. */
  pace?: number;
  /** v0.10.1977 — her artışında kara delik → big bang (LoginPage, S R E). 0 = hiç. */
  bigBang?: number;
}) {
  const ref = useRef<HTMLCanvasElement>(null);
  const bangRef = useRef<(() => void) | null>(null);
  const goneRef = useRef(new Map<number, number>());
  useEffect(() => { if (bigBang > 0) bangRef.current?.(); }, [bigBang]);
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
    const neb = buildNebula(galaxy, col);
    const fade = new Map<number, Slot & { a: number }>();
    let fadeReady = false;
    let mask: { key: string; c: HTMLCanvasElement } | null = null;
    let w = 0, h = 0, dpr = 1, R = 1;
    let raf = 0, last = 0, prev = performance.now();
    let pos: Pt[] = [];
    let card: Box | null = null; // son çizimdeki kart kutusu (isabet testi de okur)
    let starPos: (Pt | null)[] = [];
    let calm = 1; // dönüş çarpanı (odakta küçülür)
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
      // Diskin üst ve alt ucu ekranda kalır (üst çubuk ve durum satırı payı); yanlarda taşabilir.
      R = Math.min(Math.max(w, h) * 0.6, (h / 2 - 46) / Math.cos(TILT0));
    };
    const boxOf = (el: HTMLElement | null | undefined): Box | null => {
      if (!el) return null;
      const a = el.getBoundingClientRect(), c = canvas.getBoundingClientRect();
      return { l: a.left - c.left, r: a.right - c.left, t: a.top - c.top, b: a.bottom - c.top };
    };
    const paint = (tSec: number, still: boolean) => {
      const calm = boxOf(calmRef?.current);
      const quiet: Box[] = [{ l: 0, r: w, t: 0, b: 58 }, ...(calm ? [calm] : [])];
      card = avoidRef?.current?.ariaHidden === 'true' ? null : boxOf(avoidRef?.current); // yalnız galaksi kipinde kart yok
      const key = JSON.stringify([w, h, calm, card]);
      if (mask?.key !== key) mask = { key, c: buildMask(w, h, calm, card) };
      ({ pos, starPos } = drawFrame(ctx, {
        avoid: card, quiet, mask: mask.c, neb, fade, fadeReady,
        g: galaxy, v: { angle: st.angle, tilt: st.tilt, cx: w / 2, cy: h / 2, R }, w, h, dpr, tSec, still,
        col, pace: paceRef.current, hover, labels, sparks,
        warp: bangT0 >= 0 ? bigBangWarp(tSec - bangT0) : NO_WARP,
        orbit, gone,
      }));
      fadeReady = true;
    };
    // Durağan karede de saat işler: uçan yıldız / patlama / halka tSec'e bakar (parıltı ve akış `still` ile sabit).
    const paintStill = () => paint((performance.now() - t0) / 1000, true);
    const tick = (now: number) => {
      raf = 0;
      if (document.hidden) return; // görünür olunca visibilitychange yeniden başlatır
      const dt = Math.min(0.1, (now - prev) / 1000); prev = now;
      if (!dragging && animated) {
        st.angle += st.vel * dt; st.tilt += st.tiltVel * dt;
        const fr = Math.pow(0.12, dt); st.vel *= fr; st.tiltVel *= fr; // bırakınca yavaşça durur
        // Odakta dönüş yumuşakça yavaşlar: dış halkadaki nokta imlecin altından kaçmaz (on tık, ad okuma).
        calm += ((hover >= 0 ? 0.06 : 1) - calm) * Math.min(1, dt * 6);
        st.angle += spinRate(paceRef.current) * calm * dt; // dönüş hızı = throughput temposu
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
      for (let i = 0; i < pos.length; i++) { if (gone.has(i) || cardFade(pos[i].x, pos[i].y, 5, card) < 0.05) continue; const d = Math.hypot(pos[i].x - p.x, pos[i].y - p.y) - (galaxy.nodes[i].tier === 'gw' ? 4 : 0); if (d < bd) { bd = d; best = i; } }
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

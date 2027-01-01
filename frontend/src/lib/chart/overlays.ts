import type uPlot from 'uplot';
import { resolveVar, chartMonoFont } from './resolveVar';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';
import { fmtFixed } from '@/lib/utils';

// overlays.ts (Grafana-parite M3) — paylaşımlı ÇİZİM çekirdeği: y-threshold
// çizgileri + x-ekseni zaman-bölgesi (problem/anomali penceresi) gölgeleme.
//
// Motor sözleşmesi (engine.ts): options/hooks PRESET'te kalır — burada yalnız
// draw-hook içinden çağrılan saf çizim fonksiyonları + saf piksel yardımcıları
// yaşar. Dört preset (TimeSeriesPanel / MultiLineChart / TimeChart /
// OverviewChart) kendi draw hook'undan delege eder:
//   • drawThresholds — TSP ~429-460 ve MLC ~593-640'taki birebir KOPYA
//     threshold bloğunun TEK kaynağı (çizgi + ihlal bandı + sağ-kenar etiket;
//     görsel birebir korunur — bandAlpha preset'ten gelir: TSP 0x14/255,
//     MLC/OVC/TC 0.07).
//   • drawTimeRegions — YENİ: {fromSec,toSec} bölgelerini u.valToPos ile
//     arka-plan gölgesi + üst şerit + küçük etiket olarak çizer (mockup:
//     "▮ P1 problem penceresi"). valToPos CANLI ölçeği okuduğundan zoom'la
//     doğru konumlanır — EventMarkers'ın (motordan bağımsız DOM overlay,
//     sayfa from/to %-konumu, ZOOM-KÖR) bilinen borcu burada tekrarlanmaz;
//     EventMarkers ayrı borç olarak duruyor, bu dosya ona dokunmaz.
//
// Renkler: bölge renkleri var(--token) olarak taşınır ve ÇİZİM anında
// resolveVar ile çözülür (tema-canlı); threshold renklerini preset kendi
// mevcut zamanlamasıyla çözer (TSP draw-anı, MLC build-anı) ve buraya
// çözülmüş verir — SIFIR davranış değişikliği.

// ── Tüketici tipleri ────────────────────────────────────────────────────────

// ChartThreshold — OVC/TC'nin YENİ `thresholds` prop tipi (TSP'nin
// TSThreshold'u ile aynı şekil; MLC severity-tabanlı Threshold'unu korur).
export interface ChartThreshold {
  value: number;
  label?: string;
  color?: string; // CSS rengi/token (var(--warn) default'u preset'te)
  /** v0.10.1077 — ihlal bandı hangi yanda: "<" / "<=" kuralında ihlal çizginin
   *  ALTI. Yoksa 'above' (eski davranış birebir). */
  side?: ThresholdSide;
}

export type ThresholdSide = 'above' | 'below';

// ChartTimeRegion — 4 preset'in ortak `regions` prop tipi. fromSec/toSec unix
// SANİYE (uPlot x ekseni ile aynı birim).
export interface ChartTimeRegion {
  fromSec: number;
  toSec: number;
  color?: string; // CSS token; default var(--err) (problem kırmızısı)
  label?: string; // ör. 'P1' / 'CRITICAL' / 'OPEN'
  /** v0.10.180 — tüketici anahtarı (anomali id); tıklamada geri döner. Deploy ▼'de yok. */
  id?: string;
  /** v0.10.182 — GERÇEK bitiş (sn). toSec çizim için şişirilebilir (min genişlik);
   *  tooltip «son/süre» bundan okur. Yoksa anlık olay (deploy ▼): son/süre yazılmaz. */
  endSec?: number;
  /** v0.10.1365 — etiket durumu zaten söylüyorsa (exception bandı: «sürüyor» /
   *  «son görülme …») kronik «· pencere boyu» eki basılmaz. */
  noChronicLabel?: boolean;
  /** v0.10.2044 (operatör: anomali detayında "tespit" etiketi dolu gri kutu,
   *  olay aralığı koyu blok) — çok hafif bant + başlangıçta ince çizgi + düz
   *  etiket (şerit ve ▮ yok). Yalnız verenlerde; diğer grafikler aynen. */
  subtle?: boolean;
}

// ResolvedThreshold — drawThresholds girdisi: renk canvas-hazır (preset çözdü).
export interface ResolvedThreshold {
  value: number;
  label?: string;
  color: string;
  side?: ThresholdSide;
}

// ── Saf yardımcılar (vitest: overlays.test.ts) ─────────────────────────────

// thresholdVisible — eşik canlı y-ölçeğinin içinde mi (dışındaysa çizilmez;
// TSP/MLC'deki `value < yMin || value > yMax → continue` kuralının aynısı).
export function thresholdVisible(value: number, yMin: number, yMax: number): boolean {
  return value >= yMin && value <= yMax;
}

// thresholdSoftRange — v0.10.384 (dış skill denetimi A8): eşik, y ölçeğini
// KAPSAMAK zorunda. Eskiden ölçek yalnız seriden türüyor, seri eşiğin
// altında kaldığında thresholdVisible çizgiyi eliyor ve panel eşiği hiç
// göstermiyordu (alarm önizlemesi, pod CPU limiti). Soft limit: uPlot
// yalnız veri o yöne ulaşmıyorsa ölçeği eşiğe uzatır; veri eşiği aşarsa
// ölçek yine veriden gelir. Log ölçekte dokunulmaz (decade'ler),
// çubuklarda taban 0 kalır (negatif eşik softMin'i ezmez).
const LABEL_ROOM = 0.12;
export function thresholdSoftRange(
  thresholds: ReadonlyArray<{ value: number; label?: string }> | null | undefined,
  opts: { log: boolean; bars: boolean },
): { softMin?: number; softMax?: number } {
  if (opts.log || !thresholds?.length) return {};
  const vals = thresholds.map(t => t.value).filter(v => Number.isFinite(v));
  if (!vals.length) return {};
  const hi = Math.max(...vals);
  const lo = Math.min(...vals);
  // En üstteki çizginin yazısı çizginin üstüne sığsın: tepede bir satır boşluk.
  const room = hi > 0 && thresholds.some(t => t.value === hi && t.label) ? (hi - Math.min(0, lo)) * LABEL_ROOM : 0;
  const out: { softMin?: number; softMax?: number } = { softMax: hi + room };
  if (lo < 0 && !opts.bars) out.softMin = lo;
  return out;
}

// clampRegion — bölgeyi canlı x-penceresine kırpar; pencereyle kesişmiyorsa /
// ters-bozuksa null (çizilmez). Zoom sonrası kısmi görünürlük buradan çıkar.
export function clampRegion(
  fromSec: number, toSec: number, xMin: number, xMax: number,
): { from: number; to: number } | null {
  if (!isFinite(fromSec) || !isFinite(toSec) || toSec <= fromSec) return null;
  const from = Math.max(fromSec, xMin);
  const to = Math.min(toSec, xMax);
  if (to <= from) return null; // pencere dışı
  return { from, to };
}

// fitLabel — etiketi availPx'e sığdır: sığıyorsa aynen, sığmıyorsa '…' ile
// kısalt, tek karakter+… bile sığmıyorsa '' (hiç çizme — dar bölgede etiket
// taşması yerine sessizlik). measure çağıranın ctx.measureText'i.
export function fitLabel(
  label: string, availPx: number, measure: (s: string) => number,
): string {
  if (!label || !(availPx > 0)) return '';
  if (measure(label) <= availPx) return label;
  for (let n = label.length - 1; n >= 1; n--) {
    const cand = label.slice(0, n).trimEnd() + '…';
    if (measure(cand) <= availPx) return cand;
  }
  return '';
}

// ── Çizim çekirdekleri (draw hook içinden; canvas gerektirir) ──────────────

// drawThresholds — yatay kesikli eşik çizgisi + ihlal bandı (varsayılan
// üstte; side 'below' → altta, "<" kuralları, v0.10.1077) + sağ
// kenarda etiket. TSP/MLC kopyalarının birebiri: font 10px --font-mono (v0.10.980),
// lineWidth 1.2, dash [6,4], etiket sağdan 4px içeride ve çizginin 4px
// üstünde. bandAlpha: MLC 0.07 (globalAlpha yolu); TSP 0x14/255 (eski
// hex+'14' dolgusunun alfa eşdeğeri — hex olmayan degenerate renkte eski
// kod sabit ambere düşerdi, burada rengin kendisi kullanılır; mevcut tüm
// çağıranlar token→hex çözdüğünden görünür davranış birebir).
export function drawThresholds(
  u: uPlot,
  thresholds: ResolvedThreshold[],
  opts?: { bandAlpha?: number; scaleKey?: string },
): void {
  if (thresholds.length === 0) return;
  const scaleKey = opts?.scaleKey ?? 'y';
  const bandAlpha = opts?.bandAlpha ?? 0.07;
  const yMin = u.scales[scaleKey]?.min ?? 0;
  const yMax = u.scales[scaleKey]?.max ?? 0;
  const ctx = u.ctx;
  ctx.save();
  ctx.font = chartMonoFont(10);
  // uPlot eksenden 'right' hizayı bırakır; yazı kendi boyu kadar sola kayıp
  // eksen sayılarının üstüne biniyordu (drawTimeRegions'taki sızıntının aynısı).
  ctx.textAlign = 'left';
  ctx.textBaseline = 'alphabetic';
  for (const th of thresholds) {
    if (!thresholdVisible(th.value, yMin, yMax)) continue;
    const y = u.valToPos(th.value, scaleKey, true);
    // İhlal bandı — çizginin ÜSTÜ (ya da side 'below' ise ALTI, v0.10.1077)
    // hafifçe eşik renginde (canvas fillStyle color-mix bilmez; globalAlpha
    // hex+alfa dolgusuyla aynı kompoziti verir).
    ctx.globalAlpha = bandAlpha;
    ctx.fillStyle = th.color;
    if (th.side === 'below') ctx.fillRect(u.bbox.left, y, u.bbox.width, u.bbox.top + u.bbox.height - y);
    else ctx.fillRect(u.bbox.left, u.bbox.top, u.bbox.width, y - u.bbox.top);
    ctx.globalAlpha = 1;
    // Çizginin kendisi.
    ctx.strokeStyle = th.color;
    ctx.fillStyle = th.color;
    ctx.lineWidth = 1.2;
    ctx.setLineDash([6, 4]);
    ctx.beginPath();
    ctx.moveTo(u.bbox.left, y);
    ctx.lineTo(u.bbox.left + u.bbox.width, y);
    ctx.stroke();
    // Sağ kenarda etiket.
    if (th.label) {
      ctx.setLineDash([]);
      const text = fitLabel(th.label, u.bbox.width - 8, s => ctx.measureText(s).width);
      ctx.fillText(text, u.bbox.left + u.bbox.width - ctx.measureText(text).width - 4, thresholdLabelY(y, u.bbox.top));
    }
  }
  ctx.restore();
}

// thresholdLabelY — SAF: etiket çizginin üstünde; tepede yer yoksa altında.
const LABEL_H = 12;
export function thresholdLabelY(y: number, top: number): number {
  return y - 4 - LABEL_H < top ? y + LABEL_H : y - 4;
}

// Bölge görseli (mockup chart-parity-mock.html): tüm yükseklikte %7 gölge +
// üstte 3px %55 şerit + şeridin altında küçük "▮ label". Yeni çizim olduğu
// için OVC/TC deploy-plugin emsaliyle dpr-ölçekli (retina'da mockup kalınlığı).
const REGION_FILL_ALPHA = 0.07;
const REGION_STRIP_ALPHA = 0.55;
const REGION_STRIP_H = 3;
const REGION_SUBTLE_FILL_ALPHA = 0.03;
const REGION_SUBTLE_LINE_ALPHA = 0.6;

// drawTimeRegions — {fromSec,toSec} bölgelerini canlı x-ölçeğine göre çizer.
// valToPos canlı ölçeği okur → drag-zoom / kontrollü zoomWindow'da bölge
// DOĞRU konumda kalır (EventMarkers'ın zoom-körlüğünün tersine). Threshold /
// deploy overlay'lerinden ÖNCE çağrılır ki gölge en arkada kalsın.
//
// v0.10.164 — `xUnit`: bölgeler unix SANİYE, ama CorePanel'in x ölçeği MS
// (xRange.ts timeScaleRange, Grafana frame sözleşmesi). Dönüşümsüz çağrıda
// clampRegion sn'yi ms penceresiyle kesiştirip null döndürüyordu — v0.9.945'te
// RED üçlüsü CorePanel'e taşındığından beri deploy ▼ / Problem / anomali
// bantları o panellerde HİÇ çizilmiyordu (kimse bakmadı: bant yokluğu
// sessiz). Saniye-eksenli eski motorlar (TimeChart / TimeSeriesPanel /
// OverviewChart) varsayılan 1 ile aynen. Saf yardımcı regionsToScale test
// edilir; CorePanel'in 1000 geçtiğini corePanelContracts.test.ts pinler.
export function regionsToScale(regions: ChartTimeRegion[], xUnit: number): ChartTimeRegion[] {
  return xUnit === 1 ? regions : regions.map(r => ({ ...r, fromSec: r.fromSec * xUnit, toSec: r.toSec * xUnit }));
}

// assignLanes — v0.10.166 (etüt «anomali işaretleri» dilim 2, şerit parçası):
// zamanda ÇAKIŞAN bölgelerin şerit+etiketleri aynı piksele yazılmasın diye
// her bölgeye bir şerit numarası (0..n). Açgözlü aralık bölme: başlangıca
// göre sıralı, bir bölge bitişi kendisinden önce olan ilk boş şeride girer.
// 164 canlı görüntüsü: günlerdir aktif 3 anomali tam pencere → üç 7 % dolgu
// üst üste (%20 turuncu zemin) + üç etiket aynı yerde. Şimdi: dolgu
// BİRLEŞİK aralıklarla tek kat (mergeIntervals), şerit + etiket şerit
// numarası kadar aşağıda kendi satırında. SAF, testli.
export function assignLanes(regions: { fromSec: number; toSec: number }[]): number[] {
  const order = regions.map((r, i) => i).sort((a, b) => regions[a].fromSec - regions[b].fromSec || regions[a].toSec - regions[b].toSec);
  const laneEnd: number[] = [];
  const lanes = new Array<number>(regions.length).fill(0);
  for (const i of order) {
    const r = regions[i];
    let lane = laneEnd.findIndex(end => end <= r.fromSec);
    if (lane < 0) { lane = laneEnd.length; laneEnd.push(r.toSec); } else laneEnd[lane] = r.toSec;
    lanes[i] = lane;
  }
  return lanes;
}

/** Çakışan/bitişik aralıkların birleşimi (dolgu tek kat çizilsin diye); ilk bölgenin rengi. */
export function mergeIntervals(regions: { fromSec: number; toSec: number; color?: string; subtle?: boolean }[]): { fromSec: number; toSec: number; color?: string; subtle?: boolean }[] {
  const s = regions.slice().sort((a, b) => a.fromSec - b.fromSec);
  const out: { fromSec: number; toSec: number; color?: string; subtle?: boolean }[] = [];
  for (const r of s) {
    const last = out[out.length - 1];
    if (last && r.fromSec <= last.toSec) { if (r.toSec > last.toSec) last.toSec = r.toSec; if (!r.subtle && last.subtle) delete last.subtle; }
    else out.push({ fromSec: r.fromSec, toSec: r.toSec, color: r.color, ...(r.subtle ? { subtle: true } : {}) });
  }
  return out;
}

export const LANE_H = 14; // şerit satırı (css px): 3px şerit + 10px etiket, taban çizgisi LANE_H-1 — isabet satırıyla AYNI sabit (v0.10.182 #10)

// v0.10.169 (operatör: "neden bantlar var" → "1 kalsın"): pencerenin en az
// bu kadarını kaplayan bölge KRONİKTİR (günlerdir aktif anomali) — dolgusu
// bilgi taşımaz, zemini boyar. Dolgu çizilmez; şerit + etiket («· pencere
// boyu» ekiyle) kalır. Kısa/gerçek anomali dolgusunu korur.
export const CHRONIC_COVERAGE = 0.9;
export function isChronic(from: number, to: number, xMin: number, xMax: number): boolean {
  const span = xMax - xMin;
  return span > 0 && (to - from) / span >= CHRONIC_COVERAGE;
}

// ── v0.10.180 — bant isabeti (etüt «anomali işaretleri» dilim 2: hit-test + tooltip) ──
//
// İsabet yalnız ŞERİT SATIRINDA (lane × LANE_H, çizim alanının üstü): seri
// hover'ı çalınmaz, kronik/kısa ayrımı yok — çizilen her bölgenin şeridi var.
// Koordinatlar CSS px, u.over'a göre (u.cursor.left/top ile aynı uzay).

export interface RegionLaneItem { x1: number; x2: number; lane: number }

/** SAF: (px,py) hangi bölgenin şerit satırına düşüyor; -1 = hiçbiri. Çakışmada SON çizilen üstte → son eş. */
export function regionLaneHit(items: RegionLaneItem[], px: number, py: number, laneH = LANE_H): number {
  let hit = -1;
  for (let i = 0; i < items.length; i++) {
    const it = items[i];
    const top = it.lane * laneH;
    if (py >= top && py < top + laneH && px >= it.x1 && px <= it.x2) hit = i;
  }
  return hit;
}

/** Canlı x ölçeğinde bölgelerin şerit geometrisi (CSS px); pencere dışı bölge atlanır (index korunur: x1=x2=NaN). */
export function regionLaneItems(u: uPlot, regions: ChartTimeRegion[], xUnit = 1): RegionLaneItem[] {
  const xMin = u.scales.x.min ?? 0;
  const xMax = u.scales.x.max ?? 0;
  const scaled = regionsToScale(regions, xUnit);
  const lanes = assignLanes(scaled);
  return scaled.map((rg, i) => {
    const cl = clampRegion(rg.fromSec, rg.toSec, xMin, xMax);
    if (!cl) return { x1: NaN, x2: NaN, lane: lanes[i] };
    const x1 = u.valToPos(cl.from, 'x', false);
    const x2 = Math.max(x1 + 1, u.valToPos(cl.to, 'x', false));
    return { x1, x2, lane: lanes[i] };
  });
}

/** İmleç (CSS px, u.over) bir bölgenin şeridinde mi → bölge; değilse null. */
export function regionAt(u: uPlot, regions: ChartTimeRegion[] | undefined, xUnit: number, cssX: number, cssY: number): ChartTimeRegion | null {
  if (!regions?.length) return null;
  const i = regionLaneHit(regionLaneItems(u, regions, xUnit), cssX, cssY);
  return i >= 0 ? regions[i] : null;
}

/** Bölge süresi, kısa Türkçe: 45 s · 12 dk · 3.5 sa · 2.1 g */
export function fmtRegionSpan(sec: number, lang: Lang = currentLang()): string {
  if (!(sec > 0)) return '—';
  if (sec < 90) return `${Math.round(sec)} s`;
  if (sec < 5400) return tf('ui.g.min2', lang, { a: Math.round(sec / 60) });
  if (sec < 172800) return tf('ui.g.h2', lang, { a: fmtFixed(sec / 3600, 1) });
  return tf('ui.g.d2', lang, { a: fmtFixed(sec / 86400, 1) });
}

// regionLabelPlacement — v0.10.1077: etiket bandın İÇİNE mi, SOLUNA mı?
// Yeni açılmış problemde (ör. 2 dk açık, 1 sa pencere) "başladı" bandı sağ
// kenarda ince bir şerit; fitLabel etiketi '' yapıyor, hiçbir yerde
// "başladı" okunmuyordu. Kural: etiket bant içine (2×pad ile) sığıyorsa
// içeride (eski yerleşim birebir); sığmıyorsa ve bandın solunda — çizim
// alanının içinde, aynı şeritte soldaki son bandın bitişinden (floorX) sonra —
// yer varsa solda, bant başına sağdan hizalı; o da yoksa içeride (fitLabel
// kısaltır ya da susturur, eski davranış). Piksel birimi çağıranınki. SAF.
export type RegionLabelPlacement = 'inside' | 'left';
export function regionLabelPlacement(o: {
  labelW: number; x1: number; x2: number; floorX: number; pad: number;
}): RegionLabelPlacement {
  if (o.labelW <= o.x2 - o.x1 - 2 * o.pad) return 'inside';
  if (o.x1 - o.pad - o.labelW >= o.floorX) return 'left';
  return 'inside';
}

export function drawTimeRegions(u: uPlot, regions: ChartTimeRegion[], xUnit = 1): void {
  if (regions.length === 0) return;
  const xMin = u.scales.x.min ?? 0;
  const xMax = u.scales.x.max ?? 0;
  regions = regionsToScale(regions, xUnit);
  const lanes = assignLanes(regions);
  const dpr = (typeof devicePixelRatio !== 'undefined' ? devicePixelRatio : 1) || 1;
  const ctx = u.ctx;
  ctx.save();
  ctx.font = chartMonoFont(10 * dpr);
  // v0.10.168 — hiza AÇIKÇA sol/üst: uPlot'un y-ekseni tik etiketleri
  // textAlign='right' bırakıyor ve save() o sızıntıyı yakalıyor; etiket
  // x1'den SOLA uzayıp eksen etiketlerini eziyordu (166 canlı görüntüsü:
  // «op ×175.0» kırpık). drawTimeRegions.test.ts sahte canvas'la pinler.
  ctx.textAlign = 'left';
  ctx.textBaseline = 'alphabetic';
  // Arka-plan gölgesi: birleşik aralıklar, TEK kat (çakışma koyulaştırmaz);
  // kronik (pencere boyu) bölgeler dolguya GİRMEZ (v0.10.169).
  const clamped = regions.map(r => clampRegion(r.fromSec, r.toSec, xMin, xMax));
  const chronic = clamped.map(cl => !!cl && isChronic(cl.from, cl.to, xMin, xMax));
  for (const mg of mergeIntervals(regions.filter((_, i) => clamped[i] && !chronic[i]))) {
    const cl = clampRegion(mg.fromSec, mg.toSec, xMin, xMax);
    if (!cl) continue;
    const x1 = u.valToPos(cl.from, 'x', true);
    const x2 = u.valToPos(cl.to, 'x', true);
    ctx.globalAlpha = mg.subtle ? REGION_SUBTLE_FILL_ALPHA : REGION_FILL_ALPHA;
    ctx.fillStyle = resolveVar(mg.color ?? 'var(--err)');
    ctx.fillRect(x1, u.bbox.top, Math.max(1, x2 - x1), u.bbox.height);
  }
  ctx.globalAlpha = 1;
  // v0.10.1077 — sola yerleşen etiketin tabanı: aynı şeritte bu bandın
  // solunda biten bandların en sağ ucu (etiket komşu banda binmesin).
  const xs = clamped.map(cl => cl ? [u.valToPos(cl.from, 'x', true), u.valToPos(cl.to, 'x', true)] : null);
  const pad = 4 * dpr;
  for (let ri = 0; ri < regions.length; ri++) {
    const rg = regions[ri];
    const cl = clamped[ri];
    const px = xs[ri];
    if (!cl || !px) continue;
    const colour = resolveVar(rg.color ?? 'var(--err)');
    const [x1, x2] = px;
    const w = Math.max(1, x2 - x1);
    const laneTop = u.bbox.top + lanes[ri] * LANE_H * dpr;
    if (laneTop >= u.bbox.top + u.bbox.height) continue; // çizim alanını aşan şerit çizilmez
    if (rg.subtle) {
      // v0.10.2044 — ince başlangıç çizgisi (şerit yok).
      ctx.globalAlpha = REGION_SUBTLE_LINE_ALPHA;
      ctx.fillStyle = colour;
      ctx.fillRect(x1, u.bbox.top, Math.max(1, dpr), u.bbox.height);
      ctx.globalAlpha = 1;
    } else {
      // Şerit — bölgenin "başlık çubuğu", kendi şerit satırında.
      ctx.globalAlpha = REGION_STRIP_ALPHA;
      ctx.fillStyle = colour;
      ctx.fillRect(x1, laneTop, w, REGION_STRIP_H * dpr);
      ctx.globalAlpha = 1;
    }
    // Küçük etiket — şeridin altında; bant içine sığmazsa SOLA (v0.10.1077,
    // regionLabelPlacement), orada da yer yoksa kısalt, hiç sığmazsa çizme (fitLabel).
    if (rg.label) {
      const full = (rg.subtle ? '' : '▮ ') + rg.label + (chronic[ri] && !rg.noChronicLabel ? t('ui.g.wholeWindow', currentLang()) : ''); // v0.10.1365 noChronicLabel
      const labelW = ctx.measureText(full).width;
      let floorX = u.bbox.left;
      for (let j = 0; j < regions.length; j++) {
        const pj = xs[j];
        if (j !== ri && pj && lanes[j] === lanes[ri] && pj[1] <= x1) floorX = Math.max(floorX, pj[1] + pad);
      }
      const baseY = laneTop + (LANE_H - 1) * dpr;
      ctx.fillStyle = colour;
      if (regionLabelPlacement({ labelW, x1, x2: x1 + w, floorX, pad }) === 'left') {
        // Hiza yine 'left' (v0.10.168 dersi): x'i biz hesaplıyoruz, bant başına sağdan hizalı.
        ctx.fillText(full, x1 - pad - labelW, baseY);
      } else {
        const text = fitLabel(full, w - 2 * pad, s => ctx.measureText(s).width);
        if (text) ctx.fillText(text, x1 + pad, baseY);
      }
    }
  }
  ctx.restore();
}

// ── Exemplar ◆ katmanı (v0.9.744, Explore v2) ───────────────────────────
//
// TimeSeriesPanel'in Phase 3.2 çiziminin CorePanel karşılığı: her
// (görünür seri, trace'li bucket) için elmas; panel-arka-planı halosu
// aynı renkli çizgi üstünde okunurluk sağlar. Renkler ÇİZİM anında
// çözülür (tema-canlı). CorePanel'in x ölçeği MS (Grafana frame
// sözleşmesi) — TimeSeriesPanel'deki /1e9 burada /1e6.
export interface ChartExemplar {
  time: number;   // unix NANOS (bucket başlangıcı)
  value: number;  // elmasın y konumu (seri değeri)
  traceId: string;
  kind: 'slow' | 'error' | 'otlp';
}

export function exemplarColorVar(kind: ChartExemplar['kind']): string {
  return kind === 'error' ? 'var(--err)' : kind === 'otlp' ? 'var(--purple)' : 'var(--accent2)';
}

// thinExemplars — çizilecek işaretler. Her zaman dilimine bir işaret düşünce
// (6 saatte 240 nokta) işaretler çizginin kendisini örtüyordu; aynı seride iki
// işaret arası en az EXEMPLAR_GAP_PX. Yer hatalı trace'e, sonra en yüksek değere
// verilir. Seyrek seride hiçbiri düşmez; yakınlaşınca gizlenenler açılır.
export const EXEMPLAR_GAP_PX = 28;
export function thinExemplars(exs: ChartExemplar[], xCss: (ex: ChartExemplar) => number, gapPx = EXEMPLAR_GAP_PX): ChartExemplar[] {
  const order = [...exs].sort((a, b) =>
    Number(b.kind === 'error') - Number(a.kind === 'error') || b.value - a.value);
  const kept: { ex: ChartExemplar; x: number }[] = [];
  for (const ex of order) {
    const x = xCss(ex);
    if (kept.every(k => Math.abs(k.x - x) >= gapPx)) kept.push({ ex, x });
  }
  return kept.map(k => k.ex);
}

// Görünür pencerenin çizilen işaretleri; çizim ve tık aynı kümeden okur.
function drawnExemplars(u: uPlot, exs: ChartExemplar[]): ChartExemplar[] {
  const minX = u.scales.x.min ?? 0;
  const maxX = u.scales.x.max ?? 0;
  return thinExemplars(
    exs.filter(ex => ex.time / 1e6 >= minX && ex.time / 1e6 <= maxX),
    ex => u.valToPos(ex.time / 1e6, 'x', false));
}

export function drawExemplars(
  u: uPlot,
  perSeries: (ChartExemplar[] | undefined)[],
  visible: boolean[],
  resolve: (cssVar: string) => string,
  halo: string,
): void {
  const ctx = u.ctx;
  ctx.save();
  for (let si = 0; si < perSeries.length; si++) {
    const exs = perSeries[si];
    if (!exs?.length || visible[si] === false) continue;
    for (const ex of drawnExemplars(u, exs)) {
      const x = u.valToPos(ex.time / 1e6, 'x', true); // ns → ms
      const y = u.valToPos(ex.value, 'y', true);
      ctx.beginPath();
      ctx.moveTo(x, y - 4);
      ctx.lineTo(x + 4, y);
      ctx.lineTo(x, y + 4);
      ctx.lineTo(x - 4, y);
      ctx.closePath();
      ctx.fillStyle = resolve(exemplarColorVar(ex.kind)) || '#a371f7';
      ctx.strokeStyle = halo;
      ctx.lineWidth = 1;
      ctx.fill();
      ctx.stroke();
    }
  }
  ctx.restore();
}

// exemplarAt — tık isabeti: CSS-piksel konumuna en yakın ÇİZİLEN ◆ (tolerans
// içinde) ya da null. Tık trace açar; panel tık-eylemi (navigasyon)
// İKİNCİ önceliktir — çağıran önce bunu sorar.
export function exemplarAt(
  u: uPlot,
  perSeries: (ChartExemplar[] | undefined)[],
  visible: boolean[],
  cssX: number,
  cssY: number,
  tolPx = 6,
): ChartExemplar | null {
  let best: ChartExemplar | null = null;
  let bestD = tolPx;
  for (let si = 0; si < perSeries.length; si++) {
    const exs = perSeries[si];
    if (!exs?.length || visible[si] === false) continue;
    for (const ex of drawnExemplars(u, exs)) {
      const x = u.valToPos(ex.time / 1e6, 'x', false);
      const y = u.valToPos(ex.value, 'y', false);
      const d = Math.max(Math.abs(x - cssX), Math.abs(y - cssY));
      if (d <= bestD) { bestD = d; best = ex; }
    }
  }
  return best;
}

// yScaleSoftMin — v0.10.916 (operator-reported, Trace Metrics bellek
// grafiği iki kez: 505.26–505.83 MiB "zirve", 4.997–5.006 GiB "basamak").
// Çubuk ailesi ve zeroBase isteyen çizgi paneli tabanı 0'a çeker; soft
// olduğu için negatif veri kırpılmaz. Log ölçekte 0 tanımsız → yok.
export function yScaleSoftMin(o: { bars: boolean; zeroBase?: boolean; log: boolean }): number | undefined {
  if (o.bars) return 0;
  return o.zeroBase && !o.log ? 0 : undefined;
}

// ── Oynatma imleci (v0.10.1846, öğrenme döngüsü Faz 2 "olayı oynat") ──────
// TimeChart `playhead` prop'u: dikey imleç + geçen kısmın dolgusu. Yeniden
// kurulum YOK (yapı imzasına girmez); değişince yalnız redraw. Geometri SAF
// (`playheadGeometry`), çizim ince (`drawPlayhead`).

export interface ChartPlayhead {
  cursorSec: number;
  /** Geçen kısım dolgusunun başı (ilk sapma); yoksa dolgu çizilmez. */
  fromSec?: number;
}

export interface PlayheadGeometry { x: number; fillX?: number; fillW?: number }

/** SAF: imleç x'i ve dolgu dikdörtgeni (piksel; bbox'a kelepçeli). İmleç alan dışındaysa null. */
export function playheadGeometry(
  ph: ChartPlayhead, valToPos: (v: number) => number, bbox: { left: number; width: number },
): PlayheadGeometry | null {
  const x = valToPos(ph.cursorSec);
  if (!Number.isFinite(x) || x < bbox.left - 0.5 || x > bbox.left + bbox.width + 0.5) return null;
  if (ph.fromSec == null || ph.fromSec >= ph.cursorSec) return { x };
  const fx = Math.max(bbox.left, valToPos(ph.fromSec));
  return { x, fillX: fx, fillW: Math.max(0, x - fx) };
}

export const PLAYHEAD_FILL_ALPHA = 0.16;

/** İnce çizim: dolgu (--err, düşük opaklık) + imleç çizgisi (--text). */
export function drawPlayhead(u: uPlot, ph: ChartPlayhead): void {
  const g = playheadGeometry(ph, v => u.valToPos(v, 'x', true), u.bbox);
  if (!g) return;
  const dpr = (typeof devicePixelRatio !== 'undefined' ? devicePixelRatio : 1) || 1;
  const ctx = u.ctx;
  ctx.save();
  if (g.fillX != null && g.fillW) {
    ctx.globalAlpha = PLAYHEAD_FILL_ALPHA;
    ctx.fillStyle = resolveVar('var(--err)');
    ctx.fillRect(g.fillX, u.bbox.top, g.fillW, u.bbox.height);
    ctx.globalAlpha = 1;
  }
  ctx.strokeStyle = resolveVar('var(--text)');
  ctx.lineWidth = 1.5 * dpr;
  ctx.beginPath();
  ctx.moveTo(Math.round(g.x), u.bbox.top);
  ctx.lineTo(Math.round(g.x), u.bbox.top + u.bbox.height);
  ctx.stroke();
  ctx.restore();
}

// columnType — liste şablonu FAZ 3 (kolonlar). Kolonun TÜRÜ alt sınırı, hizayı,
// fontu ve kırpmayı verir; sayfa genişlik/sınıf yazmaz.
//
// Operatör: "Kolona tür ekle; alt sınır, hizalama, font ve kırpma türden gelsin."
// Başlangıç sınırları FAZ 1 ölçümünden (docs/frontend/list-page-audit.md):
//   servis/pod 24 kar. ortadan · endpoint/operasyon 32 kar. ortadan ·
//   mesaj 40 kar. sondan · trace ID 12 kar. + kopyala · sayı/süre/zaman/durum
//   asla kırpılmaz.
//
// Karakter → piksel: tablonun GERÇEK fontu (DataTableColgroup tablo öğesinden
// bir kez okur) ve yoğunluk dolgusuyla; ölçüm canvas `measureText`, sonuç
// modül düzeyinde önbellekte. Hücre başına DOM ölçümü YOK. jsdom'da (canvas
// yok) sabit metrikler: Inter 12 px ad 6.1, rakam 7.1, mono 7.2 (× boy/12).
//
// Öncelik: açık `minWidth` > türden hesaplanan taban; açık numeric/align/
// mono/truncate > tür varsayılanı (resolveColumnFlags). Türsüz kolonun hiçbir
// yolu buradan geçmez.

export type ColumnType = 'entity' | 'operation' | 'message' | 'traceId' | 'number' | 'duration' | 'time' | 'status';

type SampleId = 'name' | 'digits' | 'mono';

export interface TypeSpec {
  /** Alt sınır (karakter). */
  chars: number;
  align: 'left' | 'right';
  font: 'sans' | 'mono';
  weight: 400 | 600;
  /** none = kırpılmaz: taban içerik ihtiyacı kadar, sığdırma onu hiç ezmez. */
  trunc: 'middle' | 'end' | 'none';
  /** Metin kolonu: geniş ekranda artan alan buraya gider. */
  text: boolean;
  numeric: boolean;
  /** Metin dışı sabit px (kopyala düğmesi vb.). */
  adornPx: number;
  priority: number;
  sample: SampleId;
}

export const TYPE_SPECS: Readonly<Record<ColumnType, TypeSpec>> = {
  entity:    { chars: 24, align: 'left',  font: 'sans', weight: 600, trunc: 'middle', text: true,  numeric: false, adornPx: 0,  priority: 1, sample: 'name' },
  operation: { chars: 32, align: 'left',  font: 'mono', weight: 400, trunc: 'middle', text: true,  numeric: false, adornPx: 0,  priority: 1, sample: 'mono' },
  message:   { chars: 40, align: 'left',  font: 'sans', weight: 400, trunc: 'end',    text: true,  numeric: false, adornPx: 0,  priority: 1, sample: 'name' },
  traceId:   { chars: 12, align: 'left',  font: 'mono', weight: 400, trunc: 'end',    text: false, numeric: false, adornPx: 24, priority: 2, sample: 'mono' },
  number:    { chars: 8,  align: 'right', font: 'sans', weight: 400, trunc: 'none',   text: false, numeric: true,  adornPx: 0,  priority: 2, sample: 'digits' },
  duration:  { chars: 10, align: 'right', font: 'sans', weight: 400, trunc: 'none',   text: false, numeric: true,  adornPx: 0,  priority: 2, sample: 'digits' },
  time:      { chars: 19, align: 'right', font: 'sans', weight: 400, trunc: 'none',   text: false, numeric: true,  adornPx: 0,  priority: 3, sample: 'digits' },
  status:    { chars: 8,  align: 'left',  font: 'sans', weight: 400, trunc: 'none',   text: false, numeric: false, adornPx: 0,  priority: 1, sample: 'name' },
};

/** Metin dışı kolonun tabanın üstündeki nefes payı (sığarken). */
export const TYPE_SLACK_PX = 16;
/** Sıralanabilir başlıktaki ok (`.sort-arrow` + aralık). */
export const SORT_ARROW_PX = 14;
/** Başlık fontu: `thead th` 11 px / 600 (globals.css; tableFontFloor.pin bağlar). */
export const HEAD_FONT_PX = 11;
export const HEAD_FONT_WEIGHT = 600;

export type DensityName = 'comfortable' | 'compact' | 'dense';
/** Hücre yatay dolgusu (px, tek yan) — globals.css `tbody td` / `thead th`
 *  kurallarına tableFontFloor.pin ile bağlı. `narrow`: ≤640 comfortable. */
export const CELL_PAD_X: Readonly<Record<DensityName | 'narrow', number>> = {
  comfortable: 12, compact: 7, dense: 5, narrow: 8,
};
export function cellPadX(density: DensityName, narrow: boolean): number {
  // ≤640 kuralı (0,0,2) yoğunluk kurallarına (0,1,2) yenilir: yalnız comfortable daralır.
  return density === 'comfortable' && narrow ? CELL_PAD_X.narrow : CELL_PAD_X[density];
}

/** Tablonun ölçüm girdisi (DataTableColgroup okur; jsdom'da yedek). */
export interface TableMetrics {
  family: string;
  monoFamily: string;
  sizePx: number;
  padX: number;
  fontsV: number;
}
export const FALLBACK_METRICS: TableMetrics = { family: 'sans-serif', monoFamily: 'monospace', sizePx: 12, padX: 12, fontsV: 0 };

/** Tablo ÖĞESİNİN fontu (hücre değil; tablo başına bir okuma) + mono ailesi
 *  `--font-mono`dan. Okunamayan değer yedeğe düşer. */
export function readTableMetrics(table: Element, padX: number, fontsV: number): TableMetrics {
  if (typeof getComputedStyle === 'undefined') return { ...FALLBACK_METRICS, padX, fontsV };
  const cs = getComputedStyle(table);
  const size = parseFloat(cs.fontSize);
  // Sade kart hücre boşluğunu kendisi bildirir (styles/sadeControls.css); yoksa yoğunluk değeri.
  const ownPad = parseFloat(cs.getPropertyValue('--cell-pad-x'));
  const mono = getComputedStyle(document.documentElement).getPropertyValue('--font-mono').trim();
  return {
    family: cs.fontFamily || FALLBACK_METRICS.family,
    monoFamily: mono || FALLBACK_METRICS.monoFamily,
    sizePx: size > 0 ? size : FALLBACK_METRICS.sizePx,
    padX: ownPad > 0 ? ownPad : padX,
    fontsV,
  };
}

// ── karakter genişliği ──────────────────────────────────────────────────
const SAMPLES: Record<SampleId, string> = {
  name: 'payment-gateway-v2-order-svc-ledger-9',
  digits: '0123456789,.%ms',
  mono: '0000000000',
};
const FALLBACK_CHAR_PX: Record<SampleId, number> = { name: 6.1, digits: 7.1, mono: 7.2 };
const FALLBACK_BOLD = 1.05;

/** (font, metin) → px genişlik. null = ölçüm yok (yedek sabitler). */
export type TextMeasurer = (font: string, text: string) => number;

let measurer: TextMeasurer | null | undefined;
const cache = new Map<string, number>();

/** Testler ve jsdom için ölçücü enjeksiyonu; önbelleği temizler. */
export function setTextMeasurer(m: TextMeasurer | null | undefined): void {
  measurer = m;
  cache.clear();
}

function canvasMeasurer(): TextMeasurer | null {
  if (typeof document === 'undefined') return null;
  // jsdom getContext'i "not implemented" diye konsola yazar; hiç denenmez.
  if (typeof navigator !== 'undefined' && /jsdom/i.test(navigator.userAgent)) return null;
  const ctx = document.createElement('canvas').getContext?.('2d');
  if (!ctx) return null;
  return (font, text) => { ctx.font = font; return ctx.measureText(text).width; };
}
function getMeasurer(): TextMeasurer | null {
  if (measurer === undefined) measurer = canvasMeasurer();
  return measurer;
}

function fontStr(weight: number, sizePx: number, family: string): string {
  return `${weight} ${sizePx}px ${family}`;
}

/** Ortalama karakter genişliği (px), önbellekli. */
export function charPx(family: string, sizePx: number, weight: number, sample: SampleId, fontsV = 0): number {
  const key = `${weight}|${sizePx}px|${family}|${sample}|f${fontsV}`;
  const hit = cache.get(key);
  if (hit !== undefined) return hit;
  const m = getMeasurer();
  const s = SAMPLES[sample];
  const v = m
    ? m(fontStr(weight, sizePx, family), s) / s.length
    : FALLBACK_CHAR_PX[sample] * (sizePx / 12) * (weight >= 600 && sample === 'name' ? FALLBACK_BOLD : 1);
  cache.set(key, v);
  return v;
}

/** Başlık etiketinin px genişliği (11 px / 600), önbellekli. */
export function headLabelPx(family: string, label: string, fontsV = 0): number {
  const key = `${HEAD_FONT_WEIGHT}|${HEAD_FONT_PX}px|${family}|L:${label}|f${fontsV}`;
  const hit = cache.get(key);
  if (hit !== undefined) return hit;
  const m = getMeasurer();
  const v = m
    ? m(fontStr(HEAD_FONT_WEIGHT, HEAD_FONT_PX, family), label)
    : label.length * FALLBACK_CHAR_PX.name * (HEAD_FONT_PX / 12) * FALLBACK_BOLD;
  cache.set(key, v);
  return v;
}

// ── fontların yüklenmesi ────────────────────────────────────────────────
// Web fontu gelmeden ölçülen genişlik yedek fonttandır: `document.fonts.ready`
// bir kez sürümü artırır, önbellek anahtarı değişir ve tabanlar yeniden ölçülür.
let fontsVersion = 0;
const fontListeners = new Set<() => void>();
let fontsHooked = false;
export function subscribeFonts(cb: () => void): () => void {
  if (!fontsHooked && typeof document !== 'undefined') {
    fontsHooked = true;
    const fonts = (document as Document & { fonts?: { ready?: Promise<unknown> } }).fonts;
    fonts?.ready?.then(() => { fontsVersion += 1; fontListeners.forEach(l => l()); }, () => {});
  }
  fontListeners.add(cb);
  return () => { fontListeners.delete(cb); };
}
export function getFontsVersion(): number { return fontsVersion; }

// ── bayraklar ve taban ──────────────────────────────────────────────────
interface FlagSource {
  type?: ColumnType;
  numeric?: boolean;
  align?: 'left' | 'right';
  mono?: boolean;
  truncate?: 'end' | 'middle' | 'wrap';
}
export interface ResolvedFlags {
  numeric: boolean;
  align: 'left' | 'right';
  mono: boolean;
  /** undefined = açıkça verilmemiş ve tür kırpmıyor (sayı ipucu kuralı aynen). */
  truncate: 'end' | 'middle' | 'wrap' | undefined;
}

/** Açık bayrak > tür varsayılanı. Türsüz kolonda bayraklar aynen döner. */
export function resolveColumnFlags(c: FlagSource): ResolvedFlags {
  const spec = c.type ? TYPE_SPECS[c.type] : null;
  const numeric = c.numeric ?? spec?.numeric ?? false;
  return {
    numeric,
    align: c.align ?? (numeric ? 'right' : spec?.align ?? 'left'),
    mono: c.mono ?? (spec?.font === 'mono'),
    truncate: c.truncate ?? (spec && spec.trunc !== 'none' ? spec.trunc : undefined),
  };
}

export interface FloorSource {
  label: string;
  type?: ColumnType;
  minChars?: number;
  adornPx?: number;
  minWidth?: number;
}

/** Türlü kolonun okunurluk tabanı (px):
 *  ceil(max(minChars × charPx + adornPx, başlık + ok)) + 2 × padX.
 *  Açık `minWidth` doğrudan kazanır. */
export function typeFloorPx(c: FloorSource, m: TableMetrics, sortable: boolean): number {
  if (c.minWidth != null) return c.minWidth;
  if (!c.type) return 0;
  const spec = TYPE_SPECS[c.type];
  const chars = c.minChars ?? spec.chars;
  const adorn = c.adornPx ?? spec.adornPx;
  const family = spec.font === 'mono' ? m.monoFamily : m.family;
  const content = chars * charPx(family, m.sizePx, spec.weight, spec.sample, m.fontsV) + adorn;
  const head = headLabelPx(m.family, c.label, m.fontsV) + (sortable ? SORT_ARROW_PX : 0);
  return Math.ceil(Math.max(content, head)) + 2 * m.padX;
}

/** Sürükleme alt sınırı: türlü kolon tür tabanının altına inmez (orta kırpma
 *  kuyruk min-genişliği 48px'te kırılıyordu); türsüz kolon `fallback`. */
export function dragFloorPx(c: FloorSource, m: TableMetrics, sortable: boolean, fallback: number): number {
  if (c.minWidth != null) return c.minWidth;
  if (c.type) return typeFloorPx(c, m, sortable);
  return fallback;
}

// ── ekran genişliği sınıfı ──────────────────────────────────────────────
// Elle ayarlanan genişlik bu sınıfa göre saklanır (FAZ 1 ölçüm genişlikleri
// 1280 / 1440 / 1920 / 2560 ayrı sınıflara düşer).
export type WidthClass = 'xs' | 's' | 'm' | 'l' | 'xl';
export function widthClassOf(px: number): WidthClass {
  if (px < 640) return 'xs';
  if (px < 1360) return 's';
  if (px < 1680) return 'm';
  if (px < 2240) return 'l';
  return 'xl';
}

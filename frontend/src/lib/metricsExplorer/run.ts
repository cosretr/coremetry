// lib/metricsExplorer/run.ts — v0.10.1863 (Metrics Explorer Faz 2 dilim 2.3).
//
// Saf: modelden "çalıştırma planı" (hangi metin, hangi adım, hangi seri
// sınırı) ve sonuç/hata okuması. Sayfa yalnız planı react-query'ye verir;
// istek anahtarı planın TÜM girdilerini taşır (v0.5.187 dersi: anahtar
// eksik girdiyle çakışırsa bir sorgunun sonucu diğerine sızar).
import { queryErrorMessage, readErrorRaw } from '@/lib/readError';
import { stepForPoints, stepForWidth } from '@/lib/chartStep';
import { compileMxFormula, compileMxQuery, substituteIntervals } from './compile';
import type { MxLimit, MxModel, MxQuery, MxRank, MxSrc } from './model';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';

/** Otomatik adımın en az nokta bütçesi. */
export const AUTO_POINTS = 240;
/** Geniş grafik ince adım isterken inilen taban (sn): dışa aktarma aralığından sık nokta yeni veri taşımaz. */
export const AUTO_FINE_FLOOR = 15;

/**
 * autoStepSec — adım grafiğin genişliğinden (~2 px'te bir nokta). 240 noktalık
 * adımdan kaba olmaz, 15 saniyenin altına ancak o adım zaten iniyorsa iner.
 * `widthPx` 200 px'lik kovalarda gelmeli (useContentWidth): sürüklerken yeniden sorgulanmaz.
 */
export function autoStepSec(rangeSec: number, widthPx = 0): number {
  const base = stepForPoints(rangeSec, AUTO_POINTS);
  return widthPx > 0 ? Math.min(base, Math.max(AUTO_FINE_FLOOR, stepForWidth(rangeSec, widthPx))) : base;
}

/**
 * v0.10.2606 — elle seçilen adımın nokta tavanı (24 sa × 1 dk). Operatör
 * (2026-12-07): 24 saatte seçilen 1 dk adım 7 güne aynen taşınıyordu (seri
 * başına ~10.000 nokta); birkaç dakikalık tepeler y eksenini ele geçirip
 * grafiği düz çizgiye çeviriyordu. Tavanı aşan elle adım bu aralıkta büyütülür
 * (model değişmez; kısa aralığa dönünce elle adım yine geçerli).
 */
export const MANUAL_MAX_POINTS = 1440;

export function effectiveStepSec(model: Pick<MxModel, 'step'>, rangeSec: number, widthPx = 0): number {
  return model.step > 0 ? Math.max(model.step, stepForPoints(rangeSec, MANUAL_MAX_POINTS)) : autoStepSec(rangeSec, widthPx);
}

export interface RunItem {
  /** Sorgu kimliği ('A', 'F1', 'code'). */
  id: string;
  kind: 'metric' | 'formula' | 'code';
  /** Yer tutucusu olan metin (ekranda "Üretilen MetricsQL"). */
  text: string;
  /** Yer tutucuları çözülmüş, sunucuya giden metin. */
  query: string;
  legend: string;
  by: string[];
  /** Görüntü birimi (ham; UCUM ya da Grafana kimliği). */
  unit?: string;
  /** Formülse başvurduğu harfler. */
  refs?: string[];
}

export interface RunPlan {
  items: RunItem[];
  /** Çalıştırılamayan satırlar (formül hatası) — satırın altında söylenir. */
  errors: { id: string; error: string }[];
  stepSec: number;
  limit: MxLimit;
  rank: MxRank;
  src: MxSrc;
}

/** Sorgunun görüntü birimi: yüzdelik/ortalama/ham değer metriğin birimi; hız ve artış birimsiz (sayı/sn). */
export function queryUnit(q: MxQuery): string | undefined {
  if (q.kind === 'formula') return q.unit;
  return q.fn === 'raw' || q.fn === 'mean' || q.fn.startsWith('p') ? q.unit : undefined;
}

export function planRun(model: MxModel, rangeSec: number, widthPx = 0): RunPlan {
  const stepSec = effectiveStepSec(model, rangeSec, widthPx);
  const items: RunItem[] = [];
  const errors: RunPlan['errors'] = [];
  const base = { stepSec, limit: model.limit, rank: model.rank, src: model.src };
  if (model.mode === 'code') {
    const text = model.code.trim();
    if (text) items.push({ id: 'code', kind: 'code', text, query: substituteIntervals(text, stepSec), legend: '', by: [] });
    return { items, errors, ...base, src: model.src };
  }
  for (const q of model.queries) {
    if (q.hidden) continue;
    if (q.kind === 'metric') {
      const text = compileMxQuery(q);
      if (!text) continue;
      items.push({ id: q.id, kind: 'metric', text, query: substituteIntervals(text, stepSec), legend: q.legend, by: q.by, unit: queryUnit(q) });
      continue;
    }
    if (!q.expr.trim()) continue;
    const c = compileMxFormula(q.expr, model.queries);
    if (!c.ok) { errors.push({ id: q.id, error: c.error }); continue; }
    const by = model.queries.find(x => x.id === c.refs[0])?.by ?? [];
    items.push({ id: q.id, kind: 'formula', text: c.expr, query: substituteIntervals(c.expr, stepSec), legend: q.legend, by, unit: q.unit, refs: c.refs });
  }
  // Builder'da kaynak sabitlenmez (kurulum varsayılanı); kod kipi kendi seçimini taşır.
  return { items, errors, ...base, src: '' };
}

// ── Hata gövdesi ────────────────────────────────────────────────────────────

export interface RunError {
  /** 400 = sorgu hatası (operatörün düzelteceği); 502 = kaynağa erişilemedi. */
  status?: number;
  message: string;
  pos?: number;
  line?: number;
  col?: number;
  detail?: string;
}

/**
 * parseRunError — request() hatası `HTTP 400: {"error":…, "pos":…}` biçiminde
 * (lib/api.ts). Gövde JSON değilse düz metin.
 */
export function parseRunError(e: unknown): RunError {
  const raw = e instanceof Error ? e.message : typeof e === 'string' ? e : t('ui.g.theQueryFailed', currentLang());
  const m = /^HTTP (\d{3}):\s*([\s\S]*)$/.exec(raw);
  const status = m ? Number(m[1]) : undefined;
  const body = (m ? m[2] : raw).trim();
  // Yalnız 400'de sunucunun cümlesi sorguyu anlatır; gerisinde düz cümle, ham metin ayrıntıda.
  if (status !== undefined && status !== 400) return { status, message: queryErrorMessage(raw, currentLang()), detail: readErrorRaw(raw) };
  if (body.startsWith('{')) {
    try {
      const j = JSON.parse(body) as Record<string, unknown>;
      const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : undefined);
      return {
        status,
        message: typeof j.error === 'string' && j.error ? j.error : body,
        pos: num(j.pos), line: num(j.line), col: num(j.col),
        detail: typeof j.detail === 'string' && j.detail ? j.detail : undefined,
      };
    } catch { /* düz metin */ }
  }
  return { status, message: queryErrorMessage(raw, currentLang()) };
}

/** Hata sınıfının tek cümlelik başlığı (audit §4 "400 ile 502 ayrı metin"). */
export function runErrorTitle(err: RunError, sourceLabel: string, lang: Lang = currentLang()): string {
  if (err.status === 400) return t('ui.g.queryError', lang);
  if (err.status === 502 || err.status === 503 || err.status === 504) return tf('ui.g.didNotAnswer', lang, { a: sourceLabel });
  if (err.status === 403) return t('ui.g.noPermission', lang);
  return t('ui.g.theQueryCouldNotBe', lang);
}

// pages/explore/contribution.ts — "Fark nereden geliyor?" ve "Yavaşlık nerede
// yoğun?" panelinin saf kuralları (explore-ab S7): boyut satırı, öne çıkan
// değer, cümle. Katkıyı sunucu hesaplar (chstore/spans_contribution.go).
import type { FilterExpr, SpansContributionResult, SpansContributionRow } from '@/lib/types';
import type { SpansContributionParams } from '@/lib/api';
import { t, tf, type Lang } from '@/lib/i18n';
import { localize, sig3Plain } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { fmtSmart } from '@/lib/chartFmt';
import { fmtNum } from '@/lib/utils';
import type { BuilderQuery } from './model';
import { canonDim, compareParams, dimLabels, dimValue } from './dims';
import { sidePins, signedMs, type Ab } from './ab';

export type WhyMeasure = 'duration' | 'slow';
const TOP = 3;
const NOTABLE = 0.2;    // farkın (ya da yavaş isteklerin) beşte biri: renk
export const LEAD = 0.5;       // yarısı tek değerde: cümleye girer
const LEAD_RISE = 0.1;  // yoğunlaşmada payı en az bu kadar artmış olmalı

export function contributionParams(q: BuilderQuery, from: number, to: number, ab: Ab | null, measure: WhyMeasure): SpansContributionParams {
  const { groupBy: _, ...p } = compareParams({ ...q, splitBy: [] }, from, to, ab);
  return ab ? { ...p, measure } : p; // tek nüfusta ölçü sabit: aynı cevap, tek anahtar
}

export interface WhyValue {
  value: string;
  contribution: number;
  slowShare?: number;
  share?: number;          // bütün isteklerdeki payı (yoğunlaşma)
  only: 'a' | 'b' | null;
  notable: boolean;
}
export type WhyRow = { key: string } & (
  | { kind: 'pinned' | 'single'; value: string }
  | { kind: 'sides' | 'noCommon' | 'low' | 'flat' }
  | { kind: 'values'; values: WhyValue[]; share: number | null; opposite: boolean });

type Measure = SpansContributionResult['measure'];
export const isAdditive = (m: Measure): boolean => m === 'count' || m === 'errors';
/** Ekranda aynı yazılan iki değerin farkı yoktur. */
export const showMeasure = (m: Measure, v: number | null | undefined, lang: Lang): string =>
  isAdditive(m) ? fmtNum(v ?? 0) : (m === 'duration' ? fmtSmart(v, 'ms') : percent(v, lang, { from: 'ratio' }));
export const signedValue = (m: Measure, v: number, lang: Lang): string =>
  isAdditive(m) ? `${v > 0 ? '+' : ''}${fmtNum(v)}` : (m === 'duration' ? signedMs(v) : tf('exploreP.why.points', lang, { v: `${v > 0 ? '+' : ''}${localize(sig3Plain(v * 100), lang)}` }));

type Status = 'ok' | 'low' | 'same' | 'noSlow';
export function whyStatus(res: SpansContributionResult, lang: Lang): Status {
  const few = (s?: { effective: number }) => !s || s.effective < res.minSamples;
  // Sayımda tek tarafın dolu olması yeter: sıfırdan başlayan artış da artıştır.
  const low = isAdditive(res.measure) ? few(res.a) && few(res.b) : few(res.a) || (res.mode === 'diff' && few(res.b));
  if (res.dims.length === 0 || low) return 'low';
  if (res.mode === 'concentration') return res.a.value ? 'ok' : 'noSlow';
  return showMeasure(res.measure, res.a.value, lang) === showMeasure(res.measure, res.b!.value, lang) ? 'same' : 'ok';
}

const lead = (res: SpansContributionResult, r: SpansContributionRow): boolean =>
  (res.mode === 'diff' ? r.contribution / res.difference! >= LEAD : (r.slowShare ?? 0) >= LEAD && r.contribution >= LEAD_RISE);

/** Boyut başına bir satır; süzgeçte ya da taraflarda sabit olan boyut da yazılır. */
export function whyRows(res: SpansContributionResult, filters: FilterExpr[], ab: Ab | null, lang: Lang): WhyRow[] {
  const status = whyStatus(res, lang);
  if (status === 'low' || status === 'noSlow') return [];
  const diff = res.mode === 'diff';
  const sides = new Set((ab ? sidePins(ab) : []).map(f => canonDim(f.k)));
  return res.dims.map((d): WhyRow => {
    const key = d.key;
    const pin = filters.find(f => f.op === '=' && f.v.length === 1 && canonDim(f.k) === canonDim(key));
    if (pin) return { key, kind: 'pinned', value: pin.v[0] };
    if (sides.has(canonDim(key))) return { key, kind: 'sides' };
    if (d.groups === 1 && d.rows.length === 1) return { key, kind: 'single', value: d.rows[0].value };
    if (diff && d.common === 0) return { key, kind: 'noCommon' };
    if (d.rows.length === 0) return { key, kind: 'low' };
    const top = d.rows.slice(0, TOP).filter(r => diff || r.contribution > 0);
    if (top.length === 0) return { key, kind: 'flat' };
    const sum = top.reduce((s, r) => s + (diff ? r.contribution : r.slowShare ?? 0), 0);
    const share = diff ? (status === 'same' ? null : sum / res.difference!) : sum;
    return {
      key, kind: 'values', opposite: diff && share != null && share > 1.005,
      share: share != null && share >= 0 ? share : null, // ilk üçü ters yöndeyse pay yazılmaz
      values: top.map(r => ({
        value: r.value, contribution: r.contribution, slowShare: r.slowShare, share: diff ? undefined : r.a?.share,
        only: diff && !r.b ? 'a' : diff && !r.a ? 'b' : null,
        notable: status === 'ok' && (diff ? Math.abs(r.contribution) >= Math.abs(res.difference!) * NOTABLE : r.contribution >= NOTABLE),
      })),
    };
  });
}

/** `head` ölçünün kendisi, `rest` farkın ya da yavaşlığın durduğu yer. */
export function whySentence(res: SpansContributionResult, rows: WhyRow[], lang: Lang): { head: string; rest: string } {
  const key = (k: string) => `exploreP.why.${k}`;
  const success = res.population === 'success' ? '.success' : '';
  const status = whyStatus(res, lang);
  const diff = res.mode === 'diff';
  if (status === 'low') return { head: t(key(diff ? 'head.low' : 'head.lowConc'), lang), rest: '' };
  if (status === 'noSlow') return { head: t(key('head.noSlow'), lang), rest: '' };
  const a = showMeasure(res.measure, res.a.value, lang), limit = fmtSmart(res.thresholdMs, 'ms');
  if (status === 'same') return { head: tf(key(`head.${res.measure}.same`), lang, { a, t: limit }), rest: '' };
  const head = diff
    ? tf(key(res.measure === 'duration' ? `head.duration${success}` : 'head.slow'), lang,
      { a, b: showMeasure(res.measure, res.b!.value, lang), d: signedValue(res.measure, res.difference!, lang), t: limit })
    : tf(key(`head.conc${success}`), lang, { t: limit, p: a });
  const shown = new Set(rows.filter(r => r.kind === 'values').map(r => r.key));
  if (diff && shown.size === 0) return { head, rest: t(key('noSplit'), lang) };
  const leads = res.dims.filter(d => shown.has(d.key) && lead(res, d.rows[0])).map(d => ({ d, r: d.rows[0], name: dimValue(d.key, d.rows[0].value, lang) }));
  if (leads.length === 0) return { head, rest: t(key(diff ? 'spread.diff' : 'spread.conc'), lang) };
  const only = (r: SpansContributionRow) => (diff && !(r.a && r.b) ? ` (${t(r.a ? 'exploreP.ab.onlyA' : 'exploreP.ab.onlyB', lang)})` : '');
  const list = leads.map(({ d, r, name }) =>
    `${dimLabels([d.key], lang)[0].toLocaleLowerCase(lang)} ${name}${diff ? only(r) : ` (${percent(r.slowShare, lang, { from: 'ratio' })})`}`).join(', ');
  const parts = [tf(key(diff ? 'lead.diff' : 'lead.conc'), lang, { list })];
  // Az kayıtlı tarafta "kendi süresi / trafik payı" ayrımı rastgele oynar.
  const last = leads[leads.length - 1];
  const enough = (s?: { effective: number }) => !!s && s.effective >= res.minSamples;
  if (diff && last.r.own != null && last.r.mix != null && enough(last.r.a) && enough(last.r.b)) {
    parts.push(tf(key(res.measure === 'duration' ? 'parts' : 'parts.slow'), lang,
      { name: last.name, own: signedValue(res.measure, last.r.own, lang), mix: signedValue(res.measure, last.r.mix, lang) }));
  }
  return { head, rest: parts.join(' ') };
}

/** Değere basınca süzgece giren anahtar. Endpoint: panel sadeleştirilmiş adı
 *  (op_group) okuduysa süzgeç de odur; ham ada çevrilse kayıt bulmazdı. */
export const whyDrillKey = (key: string): string => (key === 'op_group' ? key : canonDim(key));

// pages/explore/ab.ts — A / B karşılaştırmasının saf kuralları (explore-ab S6,
// docs/frontend/explore-ab-plan.md): adres, satırdan seçim, satır sınıfı ve
// sırası, özet cümlesi, CSV. Ağ ve React yok.
import type { FilterExpr, FilterOp, SpansCompareResult, SpansCompareSide } from '@/lib/types';
import { t, tf, type Lang } from '@/lib/i18n';
import { percent } from '@/lib/format/percent';
import { fmtSmart, seriesColorsFor } from '@/lib/chartFmt';
import { MAX_SPLIT_KEYS } from '@/lib/splitKeys';
import { urlSpec, z, zParam } from '@/lib/urlSchema';
import { exprPlainText } from '../traces/chipText';
import { csvField } from './exploreCsv';
import { bareKey, effectiveFilters, hasGroupedFilter, type BuilderQuery, type BuilderState } from './model';
import type { PanelData } from './PanelStack';
import { mergeAndChips } from './sourceHref';
import {
  canonDim, dimLabels, dimValue, dimsChartState, dimsTarget, drillQuery, errorRate, isLow, nextDim, rowValues, sideLatency,
  valueFilter, withValue, type LatencyAgg,
} from './dims';

// ── Durum ve adres ──────────────────────────────────────────────────────────

/** Tarafların süzgeçleri. Boş taraf = henüz seçilmedi (elle seçim açık). */
export interface Ab { a: FilterExpr[]; b: FilterExpr[] }

const OPS = ['=', '!=', 'LIKE', 'NOT LIKE', 'IN', 'NOT IN', '>', '>=', '<', '<=', 'EXISTS', 'NOT EXISTS'] as const satisfies readonly FilterOp[];
const AB_MAX = 6000;
const zSide = z.array(z.object({
  k: z.string().check(z.minLength(1), z.maxLength(256)),
  op: z.enum(OPS),
  v: z.array(z.string()).check(z.maxLength(100)),
})).check(z.maxLength(20));
const zAb = z.pipe(
  z.pipe(z.string().check(z.maxLength(AB_MAX)), z.transform((s): unknown => { try { return JSON.parse(s); } catch { return null; } })),
  z.object({ a: zSide, b: zSide }),
);

/** `?ab=` — sorgunun (`?q=`) yanında durur; kayıtlı görünüm ve link taşır. */
export const AB_URL_SPEC = urlSpec({ ab: zParam<Ab | null>(zAb, null, v => JSON.stringify(v)) });

export const EMPTY_AB: Ab = { a: [], b: [] };
export const abReady = (ab: Ab | null | undefined): ab is Ab => !!ab && ab.a.length > 0 && ab.b.length > 0;

const sideKeys = (ab: Ab): string[] => {
  const out: string[] = [];
  for (const f of [...ab.a, ...ab.b]) if (!out.some(k => canonDim(k) === canonDim(f.k))) out.push(f.k);
  return out;
};
/** Tarafların boyutları sabitlenmiş sayılır: bölmede önerilmez. */
export const sidePins = (ab: Ab): FilterExpr[] => sideKeys(ab).map(k => ({ k, op: '=', v: [''] }));
/** Pod tek cluster'da çalışır; iki tarafta ortak olmaz, en son seçilir. */
const LAST = ['resource.k8s.pod.name'];

// ── Seçim ───────────────────────────────────────────────────────────────────

// pickSides — iki satırdan A ve B: ortak değerler süzgece geçer, farklı olanlar
// tarafları yapar, bölme sıradaki boyuta geçer. null = satırlar aynı ya da
// süzgeç gruplu (düz çip eklenemez).
export function pickSides(
  q: BuilderQuery, a: (string | undefined)[], b: (string | undefined)[], scope: FilterExpr[] = [],
): { q: BuilderQuery; ab: Ab } | null {
  if (hasGroupedFilter(q) || q.splitBy.some((_, i) => a[i] === undefined || b[i] === undefined)) return null;
  const ab: Ab = { a: [], b: [] };
  let base = q;
  q.splitBy.forEach((k, i) => {
    if (a[i] === b[i]) base = withValue(base, k, a[i]!) ?? base;
    else { ab.a.push(valueFilter(k, a[i]!)); ab.b.push(valueFilter(k, b[i]!)); }
  });
  if (ab.a.length === 0) return null;
  const next = nextDim(ab.a[ab.a.length - 1].k, [], [...scope, ...effectiveFilters(base), ...sidePins(ab)], LAST);
  return { q: { ...base, splitBy: next ? [next] : [] }, ab };
}

/** Karşılaştırma açıkken değere basma: tarafların boyutları atlanır. */
export const drillAb = (q: BuilderQuery, k: string, v: string, scope: FilterExpr[], ab: Ab): BuilderQuery | null =>
  drillQuery(q, k, v, [...scope, ...sidePins(ab)], LAST);

/** Kapatınca tarafların boyutları bölmeye döner: aynı tablo, iki satırıyla. */
export function closeAb(q: BuilderQuery, ab: Ab): BuilderQuery {
  const keys = sideKeys(ab).slice(0, MAX_SPLIT_KEYS);
  return keys.length ? { ...q, splitBy: keys } : q;
}

/** Taraflardan biri cluster'a göre mi seçildi? */
export const usesCluster = (ab: Ab): boolean => sideKeys(ab).some(k => canonDim(k) === 'cluster');

/** Cluster'ı belli olmayan kayıtlar: karşılaştırma kapanır, servisler listelenir. */
export function unknownCluster(q: BuilderQuery): BuilderQuery {
  const rest = { ...q, filters: q.filters.filter(f => canonDim(f.k) !== 'cluster') };
  return { ...(withValue(rest, 'cluster', '') ?? rest), splitBy: ['service.name'] };
}

/** Tarafın okunur adı: değerler; `=` dışındaki işleçte süzgecin kendisi. */
export function sideName(fs: FilterExpr[], lang: Lang): string {
  return fs.map(f => {
    if (f.op === 'NOT EXISTS') return dimValue(f.k, '', lang);
    if (f.op === '=' && f.v.length === 1) return dimValue(f.k, f.v[0], lang);
    return exprPlainText({ ...f, k: bareKey(f.k) }, lang);
  }).join(' · ');
}

// ── Grafik ──────────────────────────────────────────────────────────────────

/** Grafiğin iki sorgusu (A, B), bölmesiz. null = gruplu süzgeç çiple birleşmiyor. */
export function abChartState(s: BuilderState, ab: Ab): BuilderState | null {
  const q = dimsTarget(s);
  if (!q) return dimsChartState(s);
  const one = (letter: 'A' | 'B', chips: FilterExpr[]): BuilderQuery | null => {
    const grouped = hasGroupedFilter(q) && q.filterGroup ? mergeAndChips(q.filterGroup, chips) : q.filterGroup;
    if (hasGroupedFilter(q) && !grouped) return null;
    return { ...q, letter, splitBy: [], filters: [...q.filters, ...chips], filterGroup: grouped ?? undefined };
  };
  const a = one('A', ab.a), b = one('B', ab.b);
  return a && b ? { ...dimsChartState(s), queries: [a, b] } : null;
}

/** İki sorgunun paneli tek grafikte: aynı eksende A ve B çizgisi. */
export function mergeAbPanels(panels: PanelData[], desc: string, names: { a: string; b: string }): PanelData[] {
  const a = panels.find(p => p.letter === 'A'), b = panels.find(p => p.letter === 'B');
  if (!a || !b) return panels;
  const pick = (st: PanelData['state']) => (a.state === st ? a : b.state === st ? b : null);
  const bad = pick('error') ?? pick('loading') ?? pick('idle');
  if (bad) return [{ ...bad, key: 'ab', letter: 'AB', desc, series: [] }];
  const labels = [`A: ${names.a}`, `B: ${names.b}`];
  const colors = seriesColorsFor(labels);
  const series = [a, b].flatMap((p, i) => p.series.slice(0, 1).map(s => (
    { ...s, label: labels[i], color: colors.get(labels[i]) ?? s.color, pivot: undefined })));
  // İşaretler iki tarafın birleşimi: taraflar farklı servisse B'ninki kaybolmaz.
  const merge = <T,>(x?: T[], y?: T[]) => [...new Map([...(x ?? []), ...(y ?? [])].map(v => [JSON.stringify(v), v])).values()];
  return [{
    ...a, key: 'ab', letter: 'AB', desc, series, emptyReason: a.emptyReason ?? b.emptyReason,
    deploys: merge(a.deploys, b.deploys), events: merge(a.events, b.events), thresholds: merge(a.thresholds, b.thresholds),
  }];
}

// ── Satırlar ────────────────────────────────────────────────────────────────

export type AbKind = 'both' | 'onlyA' | 'onlyB' | 'low';
export interface AbRow {
  id: string;
  values: (string | undefined)[];
  a: SpansCompareSide | null;  // null = bu tarafta kayıt yok
  b: SpansCompareSide | null;
  aMs: number | null;
  bMs: number | null;
  kind: AbKind;
  diff: number | null;         // B − A, ms; yalnız `both`
  pct: number | null;
}

const present = (s: SpansCompareSide | undefined): SpansCompareSide | null => (s && s.stored > 0 ? s : null);

export function abSides(
  r: { a: SpansCompareSide; b?: SpansCompareSide }, agg: LatencyAgg, min: SpansCompareResult['minSamples'],
): Omit<AbRow, 'id' | 'values'> {
  const a = present(r.a), b = present(r.b);
  const aMs = a && sideLatency(a, agg), bMs = b && sideLatency(b, agg);
  // Az kayıt tek taraflılıktan önce gelir: 3 kayıtlı "yalnız B'de" bir bulgu değil.
  const low = (!a && !b) || (a != null && isLow(a, agg, min)) || (b != null && isLow(b, agg, min));
  const kind: AbKind = low ? 'low' : !b ? 'onlyA' : !a ? 'onlyB' : 'both';
  const diff = kind === 'both' ? bMs! - aMs! : null;
  return { a, b, aMs, bMs, kind, diff, pct: diff != null && aMs! > 0 ? (diff / aMs!) * 100 : null };
}

const RANK: Record<AbKind, number> = { both: 0, onlyA: 1, onlyB: 1, low: 2 };
const slower = (r: AbRow) => Math.max(r.aMs ?? 0, r.bMs ?? 0);
const records = (r: AbRow) => (r.a?.stored ?? 0) + (r.b?.stored ?? 0);

/** Eşleşenler (büyük fark önce), tek taraflılar (yavaş önce), en sonda az kayıtlılar. */
export function abRows(res: SpansCompareResult, splitBy: string[], agg: LatencyAgg): AbRow[] {
  const values = rowValues(res, splitBy);
  return res.rows
    .map((r): AbRow => ({ id: JSON.stringify(r.key), values: values(r.key), ...abSides(r, agg, res.minSamples) }))
    .sort((x, y) => RANK[x.kind] - RANK[y.kind]
      || (x.kind === 'both' ? Math.abs(y.diff!) - Math.abs(x.diff!) : x.kind === 'low' ? records(y) - records(x) : slower(y) - slower(x)));
}

// ── Metin ───────────────────────────────────────────────────────────────────

export const signedMs = (v: number): string => `${v > 0 ? '+' : ''}${fmtSmart(v, 'ms')}`;
export const signedPct = (v: number, lang: Lang): string => `${v > 0 ? '+' : ''}${percent(v, lang, { from: 'pct' })}`;
export const diffText = (r: Pick<AbRow, 'diff' | 'pct'>, lang: Lang): string =>
  (r.diff == null ? '' : `${signedMs(r.diff)}${r.pct == null ? '' : ` · ${signedPct(r.pct, lang)}`}`);

const NOTABLE_PCT = 20;
const ONLY_SHARE = 0.1; // bir tarafın kayıtlarının %10'undan fazlası

/** Özet: `head` farkın kendisi, `rest` en büyük fark ve tek taraflı satır. */
export function abSentence(
  res: SpansCompareResult, rows: AbRow[], splitBy: string[], agg: LatencyAgg, names: { a: string; b: string }, lang: Lang,
): { head: string; rest: string } {
  const tot = abSides(res.total, agg, res.minSamples);
  const label = (r: AbRow) => splitBy.map((k, i) => dimValue(k, r.values[i], lang)).join(' · ');
  const key = (k: string) => `exploreP.ab.sum.${k}`;
  if (tot.kind !== 'both') return { head: t(key('low'), lang), rest: '' };
  const same = fmtSmart(tot.aMs, 'ms') === fmtSmart(tot.bMs, 'ms');
  const head = tf(key(same ? 'same' : tot.diff! > 0 ? 'slower' : 'faster'), lang, {
    a: names.a, b: names.b, d: fmtSmart(Math.abs(tot.diff!), 'ms'), am: fmtSmart(tot.aMs, 'ms'), bm: fmtSmart(tot.bMs, 'ms'),
  });
  if (splitBy.length === 0 || rows.length === 0) return { head, rest: '' };
  const both = rows.filter(r => r.kind === 'both');
  const only = rows.filter(r => r.kind === 'onlyA' || r.kind === 'onlyB');
  if (both.length === 0) {
    return { head, rest: only.length ? tf(key('noCommon'), lang, { dim: dimLabels(splitBy, lang).join(' + ').toLocaleLowerCase(lang) }) : t(key('rowsLow'), lang) };
  }
  const top = both[0]; // abRows sırası: en büyük mutlak fark
  const parts = [top.pct != null && Math.abs(top.pct) > NOTABLE_PCT
    ? tf(key('biggest'), lang, { name: label(top), v: signedMs(top.diff!) }) : t(key('noNotable'), lang)];
  const one = only.find(r => (r.a ? r.a.stored / tot.a!.stored : r.b!.stored / tot.b!.stored) > ONLY_SHARE);
  if (one) parts.push(tf(key(one.kind), lang, { name: label(one), v: fmtSmart(one.aMs ?? one.bMs, 'ms') }));
  return { head, rest: parts.join(' ') };
}

/** Farkın neden henüz güvenilir olmadığı; null = düzeltme bütün aralıkta açık. */
export function trustNote(w: SpansCompareResult['weight']): 'off' | 'noRules' | 'partial' | null {
  if (!w.applied) return 'off';
  if (w.rules === 0) return 'noRules';
  return w.coversRange ? null : 'partial';
}

// abCSV — ekrandaki satırlar + "Diğer"; iki tarafın süresi, sayıları ve farkı.
export function abCSV(res: SpansCompareResult, rows: AbRow[], splitBy: string[], agg: LatencyAgg, names: { a: string; b: string }, lang: Lang): string {
  const { applied } = res.weight;
  const num = (v: number | null | undefined) => (v == null || !Number.isFinite(v) ? '' : String(v));
  const err = (s: SpansCompareSide | null) => num(applied ? s && errorRate(s) : s?.errors ?? 0);
  const cells = (r: Omit<AbRow, 'id' | 'values'>) => [
    num(r.aMs), num(r.bMs), num(r.diff), num(r.pct), num(r.a?.count ?? 0), num(r.b?.count ?? 0), err(r.a), err(r.b), r.kind,
  ];
  const oneLine = (s: string) => s.replace(/\s+/g, ' ');
  const lines = [`# A: ${oneLine(names.a)}`, `# B: ${oneLine(names.b)}`];
  if (res.others) lines.push(`# ${rows.length} of ${res.total.groups} combinations; the last row combines the rest`);
  if (!applied) lines.push('# counts are stored spans, not corrected for sampling');
  const e = applied ? 'error_rate_pct' : 'errors';
  lines.push([...splitBy.map(csvField), `a_${agg}_ms`, `b_${agg}_ms`, 'diff_ms', 'diff_pct', 'a_count', 'b_count', `a_${e}`, `b_${e}`, 'kind'].join(','));
  for (const r of rows) lines.push([...r.values.map(v => csvField(v ?? '')), ...cells(r)].join(','));
  if (res.others) {
    const name = csvField(tf('exploreP.dims.others', lang, { n: res.others.groups }));
    lines.push([name, ...splitBy.slice(1).map(() => ''), ...cells(abSides(res.others, agg, res.minSamples))].join(','));
  }
  return lines.join('\n') + '\n';
}

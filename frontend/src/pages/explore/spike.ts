// pages/explore/spike.ts — grafikteki sıçrama ve onun YERİ. SAF.
//
// Bulma ekrandaki noktalardan yapılır, ek istek yoktur. "Nereden geliyor?" ayrı
// bir okumadır ve yalnız basınca koşar (explore-ab kararı: açılış ham tarama
// başlatmaz): seçilen aralık ile hemen öncesindeki aynı uzunlukta aralık.
// Yerini söyler, nedenini söylemez.
import type { SpansContributionDim, SpansContributionResult, SpansContributionRow, FilterExpr } from '@/lib/types';
import type { SpansContributionParams } from '@/lib/api';
import { t, tf, type Lang } from '@/lib/i18n';
import { percent } from '@/lib/format/percent';
import { clock } from '@/lib/format/time';
import type { BuilderQuery } from './model';
import type { PanelData } from './PanelStack';
import { LEAD, showMeasure, whyDrillKey, whyRows, whyStatus, type WhyRow } from './contribution';
import { canonDim, compareParams, dimLabels, dimValue, nextDim, withValue } from './dims';
import { spanMetricOf } from './spanMetric';
import { MIN_CALLS } from './seriesGrid';

/** Seçilen aralık, unix ns. */
export interface Span { from: number; to: number }
export interface Spike extends Span { letter: string; label: string }
export type SpikeMeasure = 'duration' | 'count' | 'errors';

/** Aralık ucu: "05:41", dakikanın içindeyse "05:41:30". */
export function edgeTime(ns: number): string {
  const s = clock(Math.round(ns / 1e9) * 1000);
  return s.endsWith(':00') ? s.slice(0, -3) : s;
}

/** Ölçü katkılara ayrılabiliyor mu? null = işaret de düğme de çıkmaz. */
export function spikeMeasure(q: Pick<BuilderQuery, 'source' | 'agg' | 'metric'>): SpikeMeasure | null {
  if (q.source !== 'span') return null;
  const m = spanMetricOf(q);
  return m === 'latency' ? 'duration' : m === 'requests' ? 'count' : m === 'failures' ? 'errors' : null;
}

const MIN_POINTS = 12;   // altında "olağan" düzey kestirilemez
const RISE = 1.5;        // olağanın en az bu katı
const NOISE = 5;         // olağan oynamanın (MAD) en az bu katı
const MAX_SHARE = 1 / 3; // daha uzunu sıçrama değil, yeni düzeydir

const median = (v: number[]): number => {
  const s = [...v].sort((a, b) => a - b);
  const m = s.length >> 1;
  return s.length % 2 ? s[m] : (s[m - 1] + s[m]) / 2;
};

// findSpike — görünen serilerin en büyük kısa süreli yükselişi. Tek noktalık
// yükseliş sayılmaz (tek yavaş istek de öyle görünür), kaydı az olan seri de.
export function findSpike(panels: readonly PanelData[], queries: readonly BuilderQuery[]): Spike | null {
  let best: { spike: Spike; score: number } | null = null;
  for (const p of panels) {
    const q = queries.find(x => x.letter === p.letter);
    if (p.state !== 'ready' || p.isFormula || !q || !spikeMeasure(q)) continue;
    const min = MIN_CALLS[q.agg] ?? 0;
    for (const s of p.series) {
      if (s.others || (s.calls ?? Infinity) < min) continue;
      const pts = s.points.filter((x): x is { time: number; value: number } => x.value != null);
      if (pts.length < MIN_POINTS) continue;
      const mid = median(pts.map(x => x.value));
      const noise = median(pts.map(x => Math.abs(x.value - mid))) * 1.4826;
      const over = Math.max(mid * RISE, mid + noise * NOISE);
      const step = median(pts.slice(1).map((x, i) => x.time - pts[i].time));
      for (let i = 0; i < pts.length; i++) {
        if (pts[i].value <= over) continue;
        let j = i;
        let area = 0;
        while (j < pts.length && pts[j].value > over) area += pts[j++].value - mid;
        const n = j - i;
        const score = area * (s.calls ?? 1);
        if (n >= 2 && n <= pts.length * MAX_SHARE && (!best || score > best.score)) {
          best = { score, spike: { letter: p.letter, label: s.label, from: pts[i].time, to: pts[j - 1].time + step } };
        }
        i = j;
      }
    }
  }
  return best && best.spike;
}

export function spikeParams(q: BuilderQuery, at: Span): SpansContributionParams | null {
  const measure = spikeMeasure(q);
  if (!measure) return null;
  const { groupBy: _, ...p } = compareParams({ ...q, splitBy: [] }, at.from, at.to);
  return { ...p, measure, before: 1 };
}

// ── Yer ─────────────────────────────────────────────────────────────────────

export interface SpikeLead { key: string; value: string; share: number }

// Pod kendi cluster'ının içindedir: payı onunkine bu kadar yakınsa artış o tek
// pod'dadır ve daha dar olanı yazmak doğrudur.
const SAME = 0.05;

/** Farkın en az yarısını açıklayan değerler, payı büyük olan önce. */
export function spikeLeads(res: SpansContributionResult, rows: WhyRow[]): SpikeLead[] {
  if (!res.difference) return [];
  const shown = new Set(rows.filter(r => r.kind === 'values').map(r => r.key));
  const share = (d: SpansContributionDim, r: SpansContributionRow) => ({ key: d.key, value: r.value, share: r.contribution / res.difference! });
  const leads = res.dims.filter(d => shown.has(d.key) && d.rows.length > 0).map(d => share(d, d.rows[0]))
    .filter(l => l.share >= LEAD).sort((a, b) => b.share - a.share);
  const pod = leads.findIndex(l => canonDim(l.key) === 'resource.k8s.pod.name');
  if (pod > 0 && leads[0].share - leads[pod].share <= SAME && canonDim(leads[0].key) !== 'name') leads.unshift(...leads.splice(pod, 1));
  return leads;
}

export interface SpikeAnswer { lead?: SpikeLead; leads: SpikeLead[]; rows: WhyRow[]; title: string; detail: string }

export function spikeAnswer(res: SpansContributionResult, filters: FilterExpr[], at: Span, lang: Lang): SpikeAnswer {
  const key = (k: string) => `exploreP.spike.${k}`;
  const rows = whyRows(res, filters, null, lang);
  const v = (x: number | null | undefined) => showMeasure(res.measure, x, lang);
  const detail = res.b ? tf(key(`detail.${res.measure}${res.population === 'success' ? '.success' : ''}`), lang,
    { from: edgeTime(at.from), to: edgeTime(at.to), b: v(res.b.value), a: v(res.a.value) }) : '';
  const status = whyStatus(res, lang);
  if (status !== 'ok') return { leads: [], rows: status === 'low' ? [] : rows, title: t(key(status === 'low' ? 'low' : 'same'), lang), detail };
  const dir = res.difference! > 0 ? 'up' : 'down';
  const leads = spikeLeads(res, rows);
  const lead = leads[0];
  if (!lead) return { leads, rows, title: t(key(`${dir}.spread`), lang), detail };
  const name = `${dimLabels([lead.key], lang)[0].toLocaleLowerCase(lang)} ${dimValue(lead.key, lead.value, lang)}`;
  return {
    lead, leads, rows, detail,
    title: tf(key(lead.share >= 0.995 ? `${dir}.all` : `${dir}.lead`), lang, { p: percent(lead.share, lang, { from: 'ratio', digits: 0 }), name }),
  };
}

/** Öne çıkan değere daralt; bölme artışı en çok açıklayan ÖTEKİ boyuta geçer. */
export function spikeDrill(q: BuilderQuery, lead: SpikeLead, others: readonly SpikeLead[], scope: FilterExpr[] = []): BuilderQuery | null {
  const k = whyDrillKey(lead.key);
  const next = withValue(q, k, lead.value);
  if (!next) return null;
  const c = canonDim(k);
  const splitBy = q.splitBy.filter(x => canonDim(x) !== c);
  if (splitBy.length === 0) {
    const other = others.find(l => canonDim(l.key) !== c);
    const n = other ? whyDrillKey(other.key) : nextDim(c, [], [...scope, ...next.filters, ...(q.scope ? [{ k: 'service.name', op: '=' as const, v: [q.scope] }] : [])]);
    if (n) splitBy.push(n);
  }
  return { ...next, splitBy };
}

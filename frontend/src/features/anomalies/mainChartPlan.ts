// mainChartPlan — Problem detayının TEK ana grafiği, SAF: hangi ölçü çizilir ve
// çizilen seriden hangi gerçekler okunur (operatör 2027-01-01). Ölçü Problem'in
// kendisininki; okunamayan türde boş liste = grafik yok, boş kutu değil. Hata Problem'inde
// başarılı ve hatalı istek AYNI serilerden (istek hızı × hata yüzdesi) bölünür.
import type { Problem, ProblemStandard, SpanMetricSeries } from '@/lib/types';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import type { PlainProblem } from '@/lib/problemPlain';
import { externalSummaryKind, parseDbHealthRuleId, PROMOTED_ANOMALY_RULE_PREFIX, subjectKind } from '@/lib/problemSubject';
import { isMLAnomalyProblem } from './alertDetailBoxes';
import { hasAlertMetricChart } from './alertMetricSeries';
import type { RedScope, RedSignal } from './problemRedScope';

type SpanMetricPoint = SpanMetricSeries['points'][number];

export type MainChartPlan =
  | { kind: 'red'; signal: RedSignal }
  | { kind: 'rule' }
  | { kind: 'ml' }
  | { kind: 'pattern' }
  | { kind: 'kafka'; service: string; panel: 'lag' | 'errors' }
  | { kind: 'db'; signal: 'latency' | 'errors'; system: string; instance: string; dbName: string }
  | { kind: 'memory'; service: string; places: string[] }
  | { kind: 'disk'; host: string; drive: string }
  | { kind: 'extHost'; host: string; signal: 'latency' | 'errors' }
  | { kind: 'extSeries' };

/** Uygulamanın bellek hatası (Go chstore.RuleAppOOM). */
export const APP_OOM_RULE = 'exception:out-of-memory';

/** Veritabanında olmayan nesne (Go chstore.RuleDBMissing). */
export const DB_MISSING_RULE = 'exception:db-object-missing';

/** SAF: hatanın görüldüğü pod'lar ya da sunucular (başlık anahtarından; kesilen ad yazılmaz). */
export function appOomPlaces(std: ProblemStandard | null | undefined): string[] {
  const names = std?.headlineMsg?.a?.names;
  return typeof names === 'string' ? names.replace(/ \+\d+$/, '').split(', ').filter(Boolean) : [];
}

/** SAF: bellek ölçüsü → pod başına tek çizgi; nesil ve havuz parçaları toplanır. */
export function memoryByPlace(data: readonly SpanMetricSeries[] | undefined, scale: number): SpanMetricSeries[] {
  const by = new Map<string, Map<number, number>>();
  for (const s of data ?? []) {
    const pts = by.get(s.groupKey[0] ?? '') ?? new Map<number, number>();
    for (const p of s.points ?? []) if (Number.isFinite(p.value)) pts.set(p.time, (pts.get(p.time) ?? 0) + p.value * scale);
    by.set(s.groupKey[0] ?? '', pts);
  }
  return [...by].map(([name, pts]) => ({ groupKey: [name], points: [...pts].sort((a, b) => a[0] - b[0]).map(([time, value]) => ({ time, value })) }));
}

type PlanProblem = Pick<Problem, 'id' | 'ruleId' | 'service' | 'metric' | 'threshold'> & Partial<Pick<Problem, 'kind' | 'ruleName'>>;

/**
 * SAF: Problem → ana grafiği, tercih sırasıyla; öndekinin ölçüsü yoksa sıradaki
 * denenir. Boş liste: ölçüsü ürünün bugünkü uçlarıyla okunamıyor, grafik yok.
 */
export function mainChartPlans(p: PlanProblem, plain: Pick<PlainProblem, 'family'>, red: RedScope | null, std?: ProblemStandard | null): MainChartPlan[] {
  const id = p.ruleId ?? '', metric = p.metric ?? '', svc = p.service ?? '', fam = plain.family;
  const errors = fam === 'errors';
  const db = parseDbHealthRuleId(id);
  if (db) return [{ kind: 'db', signal: errors ? 'errors' : 'latency', ...db }];
  if (id === 'host-disk') {
    const disk = /^host-disk:([^:]+):(.+)$/.exec(p.id);
    return disk ? [{ kind: 'disk', host: disk[1], drive: disk[2] }] : [];
  }
  if (id.startsWith('anomaly:ext:')) return externalSummaryKind(id) ? [] : [{ kind: 'extSeries' }];
  const kind = subjectKind(svc, p.kind);
  if (kind === 'external') {
    const host = svc.replace(/^ext:/, '');
    return host.includes('.') && !host.includes('/') && (errors || fam === 'slow')
      ? [{ kind: 'extHost', host, signal: errors ? 'errors' : 'latency' }] : [];
  }
  if (kind !== 'service' || !svc) return [];
  const ml = isMLAnomalyProblem(id);
  const own: MainChartPlan[] = [...(hasAlertMetricChart(p as Problem) ? [{ kind: 'rule' as const }] : []), ...(ml ? [{ kind: 'ml' as const }] : [])];
  if (id === APP_OOM_RULE) {
    const places = appOomPlaces(std);
    return places.length ? [{ kind: 'memory', service: svc, places }] : [];
  }
  if (/^kafka_producer/.test(metric)) return [{ kind: 'kafka', service: svc, panel: 'errors' }];
  if (fam === 'lag') return [...own, { kind: 'kafka', service: svc, panel: 'lag' }];
  if (red && (errors || id === DB_MISSING_RULE)) return [{ kind: 'red', signal: 'errors' }, ...own];
  if (red && fam === 'slow') return [...own, { kind: 'red', signal: 'latency' }];
  if (red && fam === 'traffic') return [...own, { kind: 'red', signal: 'rate' }];
  if (own.length) return own;
  return id.startsWith(PROMOTED_ANOMALY_RULE_PREFIX) ? [{ kind: 'pattern' }] : [];
}

// ── Çizilen seriden okunan gerçekler ────────────────────────────────────────
export interface ChartFacts {
  /** Problem aralığında en yüksek hata oranı (yüzde). */
  peakPct?: number;
  /** Başlangıçtan önceki ortanca hata oranı (yüzde); Problem'in kendi normali bilinmiyorsa gösterilir. */
  beforePct?: number;
  /** Aynı aralıkta saniyede en çok başarısız istek. */
  failedPerSec?: number;
  /** İstek sayısı başlangıçtakinin kaç katına çıktı; ölçülemediyse ya da 2 kattan azsa yok. */
  jump?: number;
}
export interface OkFailed { ok: SpanMetricSeries[]; failed: SpanMetricSeries[]; pct: SpanMetricPoint[] }

function byTime(ss: readonly SpanMetricSeries[] | null | undefined): Map<number, number> {
  const m = new Map<number, number>();
  for (const s of ss ?? []) for (const p of s.points ?? []) if (Number.isFinite(p.value)) m.set(p.time, (m.get(p.time) ?? 0) + p.value);
  return m;
}
const series = (points: SpanMetricPoint[]): SpanMetricSeries[] => [{ groupKey: [], points }];

/** SAF: istek hızı + hata yüzdesi (aynı kaynak, aynı dilim) → başarılı / hatalı; biri yoksa null. */
export function okFailed(rps: readonly SpanMetricSeries[] | null | undefined, errPct: readonly SpanMetricSeries[] | null | undefined): OkFailed | null {
  const r = byTime(rps), e = byTime(errPct);
  const ok: SpanMetricPoint[] = [], failed: SpanMetricPoint[] = [], pct: SpanMetricPoint[] = [];
  for (const [time, v] of [...r].sort((a, b) => a[0] - b[0])) {
    const x = e.get(time);
    if (x === undefined) {
      if (v === 0) { ok.push({ time, value: 0 }); failed.push({ time, value: 0 }); } // isteksiz dilim: oranı yok, sayısı sıfır
      continue;
    }
    const f = v * Math.min(100, Math.max(0, x)) / 100;
    ok.push({ time, value: v - f }); failed.push({ time, value: f }); pct.push({ time, value: x });
  }
  return ok.length ? { ok: series(ok), failed: series(failed), pct } : null;
}

const MIN = 60e9;
const median = (xs: number[]) => { const s = [...xs].sort((a, b) => a - b); return s.length ? s[Math.floor(s.length / 2)] : undefined; };

/** SAF: çizilen serinin gerçekleri. Tespit başlangıçtan sonra gelir: önceki 10 dk hiçbir tarafa sayılmaz. */
export function chartFacts(d: OkFailed, startNs: number, endNs: number): ChartFacts {
  const inside = <T extends { time: number }>(ps: T[]) => ps.filter(p => p.time >= startNs - 10 * MIN && p.time <= endNs);
  const before = d.pct.filter(p => p.time < startNs - 10 * MIN);
  const peak = Math.max(...inside(d.pct).map(p => p.value));
  const failed = Math.max(...inside(d.failed[0].points ?? []).map(p => p.value));
  const out: ChartFacts = {};
  if (peak > 0 && Number.isFinite(peak)) out.peakPct = peak;
  if (failed > 0 && Number.isFinite(failed)) out.failedPerSec = failed;
  if (before.length >= 5) out.beforePct = median(before.map(p => p.value));
  const total = (d.ok[0].points ?? []).map((p, i) => ({ time: p.time, value: p.value + (d.failed[0].points?.[i]?.value ?? 0) }));
  const j = trafficJump(total, startNs, endNs);
  if (j) out.jump = j;
  return out;
}

/** SAF: istek sayısının sıçraması — üçlü ortalamanın doruğu / önceki ortanca; < 2 kat ya da az ölçü → undefined. */
export function trafficJump(points: readonly SpanMetricPoint[], startNs: number, endNs: number): number | undefined {
  const base = points.filter(p => p.time < startNs - 10 * MIN).map(p => p.value);
  const mid = median(base);
  if (base.length < 10 || !mid || !(mid > 0)) return undefined;
  const cur = points.filter(p => p.time >= startNs - 10 * MIN && p.time <= endNs).map(p => p.value);
  let top = 0;
  for (let i = 2; i < cur.length; i++) top = Math.max(top, (cur[i] + cur[i - 1] + cur[i - 2]) / 3);
  const x = top / mid;
  return x >= 2 ? x : undefined;
}

/** SAF: o anın hata oranı (ipucu kutusu) — en yakın nokta, bir dilimden uzaksa yok. */
export function pctAt(pct: readonly SpanMetricPoint[], timeSec: number): number | undefined {
  let best: SpanMetricPoint | undefined;
  for (const p of pct) if (!best || Math.abs(p.time / 1e9 - timeSec) < Math.abs(best.time / 1e9 - timeSec)) best = p;
  const step = pct.length > 1 ? Math.abs(pct[1].time - pct[0].time) / 1e9 : 60;
  return best && Math.abs(best.time / 1e9 - timeSec) <= step ? best.value : undefined;
}

/** SAF: grafiğin aralığı — kısa süre önceki kurulumu da içine alır. */
export function withDeploy(win: { fromNs: number; toNs: number }, deployNs: number | undefined, startNs: number): { fromNs: number; toNs: number } {
  if (!deployNs || deployNs > startNs || startNs - deployNs > 120 * MIN) return win;
  return { fromNs: Math.min(win.fromNs, deployNs - 5 * MIN), toNs: win.toNs };
}

/** SAF: kurulum çizgisi; aralığın dışındaysa yok. */
export function deployRegion(d: { version?: string; timeUnixNs?: number } | null | undefined, win: { fromNs: number; toNs: number }, label: string): ChartTimeRegion | null {
  const t = d?.timeUnixNs;
  if (!t || t < win.fromNs || t > win.toNs) return null;
  const sec = t / 1e9;
  return { fromSec: sec, toSec: sec + (win.toNs - win.fromNs) / 1e9 * 0.004, color: 'var(--purple)', label };
}


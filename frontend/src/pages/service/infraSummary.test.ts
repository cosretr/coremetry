import { describe, it, expect } from 'vitest';
import type { ClusterPodRow, ServicePodRow } from '@/lib/types';
import { coresText, infraAttention, infraCounts, infraSentence, limitLineNeeded, limitShare, pctOfLimit, podIssue, usageTone, USAGE_ERR_PCT, USAGE_WARN_PCT } from './infraSummary';
import { summarizeInfraClusters, podTotals, whereRows } from './infraClusters';
import { isTraceOnly, knownPods, mergePods } from './podsMerge';

// v0.10.2144 (S5) + 2027-01-01 onaylı Pod'lar yerleşimi — üst cümle, Dikkat listesi, limit payı.
const pod = (cluster: string, name: string, over: Partial<ClusterPodRow> = {}): ClusterPodRow => ({
  cluster, pod: name, namespace: 'ns-a', cpuCores: 0.1, memBytes: 1e8, phase: 'Running', restarts: 0, ...over,
});
const many = (n: number, over: Partial<ClusterPodRow> = {}, c = 'c1', pre = 'p') => Array.from({ length: n }, (_, i) => pod(c, `${pre}${i}`, over));
const say = (pods: ClusterPodRow[], o: { traceOnly?: number; unreachable?: string[] } = {}, lang: 'tr' | 'en' = 'tr') => {
  const r = infraSentence({ pods, traceOnly: o.traceOnly ?? 0, unreachable: o.unreachable ?? [] }, lang);
  return [r.head, ...r.notes].filter(Boolean).join(' | ');
};

describe('infraSentence', () => {
  it.each<[string, string, string, string]>([
    ['pod yok: cümle yok', say([]), say([], {}, 'en'), '|'],
    ['tek pod', say(many(1)), say(many(1), {}, 'en'), '1 pod çalışıyor|1 pod is running'],
    ['tek pod, bekliyor', say(many(1, { phase: 'Pending' })), say(many(1, { phase: 'Pending' }), {}, 'en'), "1 pod var, başlayamıyor|1 pod, it can't start"],
    ['tek pod, düştü', say(many(1, { phase: 'Failed' })), say(many(1, { phase: 'Failed' }), {}, 'en'), '1 pod var, çalışmıyor|1 pod, it is not running'],
    ['hepsi çalışıyor', say(many(14)), say(many(14), {}, 'en'), '14 podun hepsi çalışıyor|All 14 pods are running'],
    ['biri başlayamıyor', say([...many(13), pod('c1', 'x', { phase: 'Pending' })]), say([...many(13), pod('c1', 'x', { phase: 'Pending' })], {}, 'en'),
      "14 podun 13'ü çalışıyor, 1'i başlayamıyor|14 pods: 13 running, 1 can't start"],
    ['Pending değilse "çalışmıyor"', say([...many(6), ...many(2, { phase: 'Failed' }, 'c1', 'f')]), say([...many(6), ...many(2, { phase: 'Failed' }, 'c1', 'f')], {}, 'en'),
      "8 podun 6'sı çalışıyor, 2'si çalışmıyor|8 pods: 6 running, 2 not running"],
    ['hiçbiri çalışmıyor', say(many(3, { phase: 'Failed' })), say(many(3, { phase: 'Failed' }), {}, 'en'), "3 podun 3'ü çalışmıyor|3 pods: 3 not running"],
    ['faz bilinmiyor: çalışıyor DENMEZ', say(many(4, { phase: undefined })), say(many(4, { phase: undefined }), {}, 'en'),
      '4 podun çalışma durumu bilinmiyor|4 pods, status unknown'],
    ['kısmen bilinmiyor + tamamlanan', say([...many(9), ...many(3, { phase: undefined }, 'c1', 'u'), pod('c1', 'd', { phase: 'Succeeded' })]),
      say([...many(9), ...many(3, { phase: undefined }, 'c1', 'u'), pod('c1', 'd', { phase: 'Succeeded' })], {}, 'en'),
      "13 podun 9'u çalışıyor, 1'i tamamlandı, 3'ünün durumu bilinmiyor|13 pods: 9 running, 1 completed, 3 with unknown status"],
    ['çok cluster', say([...many(40), ...many(1, {}, 'c2'), ...many(1, { phase: 'Pending' }, 'c3')]), say([...many(40), ...many(1, {}, 'c2'), ...many(1, { phase: 'Pending' }, 'c3')], {}, 'en'),
      "3 cluster'daki 42 podun 41'i çalışıyor, 1'i başlayamıyor|42 pods across 3 clusters: 41 running, 1 can't start"],
    ['yalnız trace: Thanos yok', say([], { traceOnly: 3 }), say([], { traceOnly: 3 }, 'en'),
      "3 pod yalnız trace'lerde görülüyor, çalışma durumu bilinmiyor|3 pods seen only in traces, status unknown"],
  ])('%s', (_n, tr, en, want) => expect(`${tr}|${en}`).toBe(want));

  it('yanıt vermeyen ve bayat cluster ile yalnız trace\'te görülenler ayrı söylenir', () => {
    expect(say([...many(2), ...many(1, {}, 'c2')], { traceOnly: 3, unreachable: ['c2', 'c9'] })).toBe(
      "2 cluster'daki 3 podun hepsi çalışıyor | 3 pod daha yalnız trace'lerde görülüyor | 1 cluster yanıt vermedi, oradaki pod'lar sayılmadı | 1 cluster yanıt vermedi, sayısı eksik olabilir");
  });
  it('cluster\'ı eşlenmemiş aynı adlı pod ek pod gibi sayılmaz, ayrıca söylenir', () => {
    const inp = { pods: many(1), traceOnly: 0, unmapped: 1, unreachable: [] };
    expect(infraSentence(inp, 'tr')).toEqual({ head: '1 pod çalışıyor', notes: ["1 podun trace'teki cluster adı tanınmıyor, sayılan bir podla aynı olabilir"] });
    expect(infraSentence(inp, 'en').notes[0]).toContain('1 pod with an unrecognized cluster name');
  });
  it('sayımlar', () => {
    expect(infraCounts({ pods: [pod('c1', 'a'), pod('c2', 'b', { phase: 'Failed' }), pod('c2', 'd', { phase: 'Succeeded' })], traceOnly: 0, unreachable: ['c9', 'c1'] }))
      .toEqual({ pods: 3, clusters: 2, running: 1, failing: 1, allPending: false, succeeded: 1, unknown: 0, unreachable: 1, stale: 1 });
  });
});

describe('infraAttention', () => {
  it('sapma yoksa boş; restart bilinmiyorsa ya da limit yoksa sapma uydurulmaz', () => {
    expect(infraAttention([pod('c1', 'a'), pod('c1', 'done', { phase: 'Succeeded' }), pod('c1', 'r', { restartsUnknown: true, restarts: 5 }), pod('c1', 'big', { cpuCores: 9 })])).toEqual([]);
  });
  it('önem sırası; bir pod tek satır', () => {
    const items = infraAttention([
      pod('c1', 'ok'), pod('c1', 'r2', { restarts: 2 }), pod('c1', 'r9', { restarts: 9 }),
      pod('c1', 'warm', { cpuCores: 1.6, cpuLimitCores: 2 }),
      pod('c1', 'hot', { cpuCores: 1.9, cpuLimitCores: 2, restarts: 4 }),
      pod('c2', 'oom', { lastTermReason: 'OOMKilled', restarts: 4 }),
      pod('c2', 'pend', { phase: 'Pending', restarts: 7, lastTermReason: 'OOMKilled', memBytes: 99, memLimitBytes: 100 }),
    ]);
    expect(items.map(i => `${i.subject}:${i.tone}:${i.badge}`)).toEqual([
      'pend:err:Pending', 'oom:err:OOMKilled', "hot:err:CPU limitinin %95'i · 4 restart", 'r9:warn:9 restart', 'r2:warn:2 restart', "warm:warn:CPU limitinin %80'i",
    ]);
    expect(items[0].text).toBe('çalışmıyor (Pending)');
  });
  it('EN ve bellek', () => {
    expect(podIssue(pod('c1', 'm', { memBytes: 92, memLimitBytes: 100 }), 'en')).toMatchObject({ kind: 'usage', tone: 'err', badge: '92% of memory limit' });
  });
});

describe('limit payı', () => {
  it.each<[number | null, string | undefined]>([[null, undefined], [USAGE_WARN_PCT - 1, undefined], [USAGE_WARN_PCT, 'warn'], [USAGE_ERR_PCT - 1, 'warn'], [USAGE_ERR_PCT, 'err'], [140, 'err']])(
    'eşik %s', (pct, tone) => expect(usageTone(pct)).toBe(tone));
  it.each<[number | undefined, number | null | undefined, number | null]>([[1, 4, 25], [0, 4, 0], [1, 0, null], [1, null, null], [undefined, 4, null]])(
    'pctOfLimit(%s, %s)', (u, l, want) => expect(pctOfLimit(u, l)).toBe(want));
  it('TR eki sayıya uyar', () => {
    expect([24, 43, 96, 100].map(p => limitShare(p, 'tr'))).toEqual(["limitin %24'ü", "limitin %43'ü", "limitin %96'sı", "limitin %100'ü"]);
    expect(limitShare(24, 'en')).toBe('24% of limit');
  });
  it('CPU hep çekirdek, dilde; çok küçük 0 yazılmaz', () => {
    expect([0, 0.004, 0.42, 6.581, 28.44].map(v => coresText(v, 'tr'))).toEqual(['0,00', '<0,01', '0,42', '6,58', '28,4']);
    expect(coresText(0.42, 'en')).toBe('0.42');
  });
  it('limit çizgisi yalnız yakınken (şimdi ya da grafiğin tepesi)', () => {
    const s = (v: number) => [{ points: [{ value: 1 }, { value: v }] }];
    expect(limitLineNeeded(28, 6.58, s(7))).toBe(false);
    expect(limitLineNeeded(8, 6.58, s(5))).toBe(true);
    expect(limitLineNeeded(8, 1, s(7.5))).toBe(true);
    expect(limitLineNeeded(null, 1, s(7))).toBe(false);
  });
  it('limitsiz pod toplam paya karışmaz', () => {
    const t = podTotals([pod('c1', 'a', { cpuCores: 1, cpuLimitCores: 4 }), pod('c1', 'b', { cpuCores: 3 })]);
    expect(t).toMatchObject({ cpuCores: 4, cpuLimitCores: 4, cpuLimited: { pods: 1, used: 1 }, memLimited: { pods: 0, used: 0 } });
  });
});

// Operatör ekranı 2027-01-01: üst cümle 14 pod derken tabloda 20 satır vardı (17 çalışan + 3
// durumu bilinmeyen). Adı servise benzemeyen pod Thanos listesinde yok, durumu entity okumasında var.
describe('tek sayım: cümle = toplam = cluster satırı = tablo', () => {
  const ent = (name: string, known: boolean): ServicePodRow => ({
    cluster: 'c1', namespace: 'ns-a', pod: name, service: 'orders', spans: 5, errors: 0, avgMs: 1, firstSeen: '', lastSeen: '',
    ...(known ? { statusKnown: true, phase: 'Running', restarts: 0, cpuCores: 0.5, memBytes: 10 } : {}),
  });
  it('iki okumanın farkı kapanır', () => {
    const thanos = many(14, { cpuCores: 0.1 }, 'c1', 'orders-');
    const merged = mergePods([ent('orders-0', true), ent('odd-1', true), ent('odd-2', true), ent('odd-3', true), ent('old-1', false), ent('old-2', false), ent('old-3', false)], thanos, x => x);
    const known = knownPods(merged), traceOnly = merged.filter(isTraceOnly).length;
    expect([merged.length, known.length, traceOnly]).toEqual([20, 17, 3]);
    expect(say(known, { traceOnly })).toBe("17 podun hepsi çalışıyor | 3 pod daha yalnız trace'lerde görülüyor");
    expect(podTotals(known).cpuCores).toBeCloseTo(merged.reduce((a, r) => a + (r.cpuCores ?? 0), 0));
    const [row] = whereRows(summarizeInfraClusters(known, ['c1']), merged, []);
    expect(row).toMatchObject({ kind: 'thanos', pods: 17, running: 17, traceOnly: 3 });
  });
});

// traceCallChain.test.ts — "Ne oldu" durak çizgisi: bağlantı yalnız veride varsa çizilir.
import { describe, it, expect } from 'vitest';
import { traceCallChain, type ChainItem, type ChainLeaf } from './traceCallChain';
import type { TraceEvidenceFlow } from './types';

const row = (from: string, to: string, o: Partial<TraceEvidenceFlow> = {}): TraceEvidenceFlow =>
  ({ spanId: `${from}>${to}`, from, to, op: 'GET /x', result: 'HTTP 200', failed: false, durMs: 1, ...o });

// Okunur özet: "ad" durak, "~ad" kesik çizgiyle gelen durak, "#n" çağrı, "#n." servisin kendi adımı, "…n" atlanan,
// "[ad: …]" bağlı kol, "{ad: …}" çizgisiz kol, "(n ad: …)" n. adımın içi, "<ad: …>" yeri bilinmeyen ek satır, "+n" n. satırın çıktığı durağın öteki çağrıları.
const leaf = (x: ChainLeaf) => x.t === 'stop' ? `${x.rail.in?.dash ? '~' : ''}${x.name}` : x.t === 'call' ? `#${x.row + 1}${x.inner ? '.' : ''}` : x.t === 'others' ? `+${x.row + 1}` : `…${x.n}`;
const show = (items: ChainItem[]) => items.map(x => {
  if (x.t !== 'arm') return leaf(x);
  const body = `${x.from}: ${x.items.map(leaf).join(' ')}`;
  if (x.kind === 'inside') return `(${x.inside} ${body})`;
  return x.kind === 'apart' ? `<${body}>` : x.linked ? `[${body}]` : `{${body}}`;
}).join(' ');
const chain = (...rows: TraceEvidenceFlow[]) => traceCallChain(rows, 'istemci');
/** Son satır, zincirde olmayan en yavaş adım. */
const withSlow = (...rows: TraceEvidenceFlow[]) => traceCallChain(rows, 'istemci', true);
const SLOW = { durMs: 900 };

describe('traceCallChain', () => {
  it.each<[string, TraceEvidenceFlow[], string]>([
    ['boş', [], ''],
    ['tek satır', [row('', 'a')], 'istemci #1 a'],
    ['art arda: hedef = kaynak tek durak', [row('', 'a'), row('a', 'b'), row('b', 'c')], 'istemci #1 a #2 b #3 c'],
    ['istemci span içinde istemci span: önceki adımın içi, kol değil', [row('', 'a'), row('a', 's3'), row('a', 's3-host')], 'istemci #1 a #2 s3 (2 a: #3 s3-host)'],
    ['istemci span içinde iç adım', [row('', 'a'), row('a', 's3'), row('a', '')], 'istemci #1 a #2 s3 (2 a: #3.)'],
    ['iç içe iki düzey', [row('', 'a'), row('a', 's3'), row('a', 'h'), row('a', '')], 'istemci #1 a #2 s3 (2 a: #3 h) (3 a: #4.)'],
    ['içteki çağrı kendi içinde sürer', [row('', 'a'), row('a', 'b'), row('a', 'c'), row('c', 'd')], 'istemci #1 a #2 b (2 a: #3 c #4 d)'],
    ['hiç geçmeyen çağıran: yeni durak, kesik çizgi', [row('', 'a'), row('x', 'y')], 'istemci #1 a ~x #2 y'],
    ['adı bilinmeyen çağıran ilk istemciye bağlanmaz', [row('', 'a'), row('', 'b')], 'istemci #1 a ~istemci #2 b'],
    ['aynı serviste iç SERVER: servisin kendi adımı', [row('', 'a'), row('', 'a'), row('a', 'b')], 'istemci #1 a #2. #3 b'],
    ['atlanan adımdan sonra iç SERVER: uydurma istemci yok', [row('', 'a'), row('', 'c', { skip: 2 }), row('c', 'd')], 'istemci #1 a …2 ~c #2. #3 d'],
    ['hedefi boş satır durak açmaz', [row('', 'a'), row('a', ''), row('a', 'b')], 'istemci #1 a #2. #3 b'],
    ['kendini çağıran servis', [row('', 'a'), row('a', 'a')], 'istemci #1 a #2.'],
    ['atlanan adım, çağıran aynı durak', [row('', 'a'), row('a', 'b', { skip: 2 })], 'istemci #1 a …2 #2 b'],
    ['atlanan adım, yeni durak', [row('', 'a'), row('x', 'y', { skip: 2 })], 'istemci #1 a …2 ~x #2 y'],
    ['atlanan adım, önceki adımın içi', [row('a', 'b'), row('a', 'c', { skip: 3 })], 'a #1 b …3 (1 a: #2 c)'],
    ['ad iki kez geçti, son durak o: sürer', [row('', 'a'), row('a', 'b'), row('b', 'a'), row('a', 'c')], 'istemci #1 a #2 b #3 a #4 c'],
  ])('%s', (_n, rows, want) => { expect(show(traceCallChain(rows, 'istemci'))).toBe(want); });

  // Kol yalnız sona eklenen en yavaş adım için, o da yeri veriden kesinse.
  it.each<[string, TraceEvidenceFlow[], string]>([
    ['son duraktan sürer', [row('', 'a'), row('a', 'b'), row('b', 'db', SLOW)], 'istemci #1 a #2 b #3 db'],
    ['önceki duraktan ayrı kol', [row('', 'a'), row('a', 'b'), row('b', 'c'), row('a', 'd')], 'istemci #1 a #2 b #3 c [a: #4 d]'],
    ['son çağrıdan uzun: onun içinde olamaz, ayrı kol', [row('', 'a'), row('a', 'b'), row('a', 'db', SLOW)], 'istemci #1 a #2 b [a: #3 db]'],
    ['son çağrıdan kısa: içinde de olabilir, iddia yok', [row('', 'a'), row('a', 's3', SLOW), row('a', 's3-host', { durMs: 800 })], 'istemci #1 a #2 s3 <a: #3 s3-host>'],
    ['ad iki kez geçti: çizgisiz kol', [row('', 'a'), row('a', 'b'), row('b', 'a'), row('a', 'c'), row('a', 'd', SLOW)], 'istemci #1 a #2 b #3 a #4 c {a: #5 d}'],
    ['iç adımın durağından ayrılan kol çizgisiz', [row('', 'a'), row('a', 'b'), row('a', 'c'), row('c', 'd'), row('c', 'e', SLOW)], 'istemci #1 a #2 b (2 a: #3 c #4 d) {c: #5 e}'],
    ['atlanan satır varsa o satırlardan biri olabilir: kol değil', [row('', 'a'), row('c', 'd', { skip: 2 }), row('d', 'e'), row('e', 'f'), row('f', 'g'), row('a', 'b', SLOW)], 'istemci #1 a …2 ~c #2 d #3 e #4 f #5 g <a: #6 b>'],
    ['atlanan satır varsa son duraktan da sürmez', [row('', 'a'), row('c', 'g', { skip: 2 }), row('g', 'x', SLOW)], 'istemci #1 a …2 ~c #2 g <g: #3 x>'],
    ['içteki adımın servisinden, dıştaki çağrıdan uzun: içinden sürmez, ayrı kol', [row('', 'a'), row('a', 's3', { durMs: 300 }), row('a', '', { durMs: 250 }), row('a', 'db', SLOW)], 'istemci #1 a #2 s3 (2 a: #3.) [a: #4 db]'],
    ['içteki adımdan uzun, dıştaki çağrıdan kısa: iddia yok', [row('', 'a'), row('a', 's3', { durMs: 300 }), row('a', ''), row('a', 'db', { durMs: 200 })], 'istemci #1 a #2 s3 (2 a: #3.) <a: #4 db>'],
    ['içteki çağrı başka servise geçti, dıştaki çağrıdan kısa: iddia yok', [row('', 'a'), row('a', 's3', { durMs: 300 }), row('a', 'c'), row('c', 'd'), row('a', 'e', { durMs: 200 })], 'istemci #1 a #2 s3 (2 a: #3 c #4 d) <a: #5 e>'],
    ['çağıranı zincirde yok', [row('', 'a'), row('x', 'y', SLOW)], 'istemci #1 a <x: #2 y>'],
    ['zincir boş', [row('a', 'b', SLOW)], 'a #1 b'],
  ])('en yavaş adım: %s', (_n, rows, want) => { expect(show(withSlow(...rows))).toBe(want); });

  it('çizgi son durakta biter; atlanan adım komşu duraklara kesik bağlanır', () => {
    const c = chain(row('', 'a'), row('x', 'y', { skip: 2 })) as ChainLeaf[];
    expect(c.at(-1)!.rail).toEqual({ in: { bad: false } });
    expect(c[2].rail.out).toEqual({ bad: false, dash: true });
    expect((chain(row('', 'a'), row('a', '')) as ChainLeaf[]).at(-1)!.rail.out).toBeUndefined();
  });

  it('kol çizgisi ayrıldığı duraktan kolun ilk durağına iner', () => {
    const c = withSlow(row('', 'a'), row('a', 'b'), row('a', 'c', { failed: true, ...SLOW }));
    const arm = c.at(-1)!;
    expect((c[2] as ChainLeaf).rail.fork).toEqual({ bad: true });
    expect(c.slice(0, 2).every(x => !x.rail.side)).toBe(true);
    expect(c.slice(3).every(x => x.rail.side?.bad)).toBe(true);
    if (arm.t !== 'arm') throw new Error('kol bekleniyordu');
    expect(arm.items.map(x => [!!x.rail.side, !!x.rail.join])).toEqual([[true, false], [false, true]]);
  });

  it('kol çizgisi aradaki iç adımların yanından kesintisiz geçer', () => {
    const c = withSlow(row('', 'a'), row('a', 'b'), row('a', 'c'), row('a', 'd', SLOW));
    expect(show(c)).toBe('istemci #1 a #2 b (2 a: #3 c) [a: #4 d]');
    const inside = c[5];
    expect(inside.t === 'arm' && !!inside.rail.side && inside.items.every(x => x.rail.side)).toBe(true);
  });

  // Hatalı kollar: [satır, ayrıldığı satırın indeksi].
  const O = { others: { calls: 1 } };
  const BASE = [row('', 'a', { failed: true }), row('a', 'b', { failed: true, ...O }), row('b', 'c', { failed: true, ...O })];
  const withArms = (rows: TraceEvidenceFlow[], arms: [TraceEvidenceFlow, number][], slow = false) =>
    traceCallChain(rows, 'istemci', slow, arms.map(([r, at]) => ({ row: { ...r, failed: true }, at })));
  it.each<[string, ChainItem[], string]>([
    ['öteki çağrılar durak adının altında', withArms(BASE, []), 'istemci #1 a +2 #2 b +3 #3 c'],
    ['aynı duraktan iki kol çizgiyi paylaşır', withArms(BASE, [[row('a', 'x'), 1], [row('a', 'y'), 1]]), 'istemci #1 a +2 #2 b +3 #3 c [a: #4 x] [a: #5 y]'],
    ['farklı duraklardan: yalnız ilkinin çizgisi', withArms(BASE, [[row('b', 'x'), 2], [row('a', 'y'), 1]]), 'istemci #1 a +2 #2 b +3 #3 c [b: #4 x] {a: #5 y}'],
    ['durak atlanan adımlarda: Ayrıca', withArms(BASE, [[row('z', 'x'), -1]]), 'istemci #1 a +2 #2 b +3 #3 c <z: #4 x>'],
    ['aynı ad iki kez geçse de durak satırdan bilinir', withArms([row('', 'a'), row('a', 'b'), row('b', 'a'), row('a', 'c')], [[row('a', 'x'), 3]]), 'istemci #1 a #2 b #3 a #4 c [a: #5 x]'],
    ['en yavaş ek adım önce, hatalı kol sonra, aynı çizgi', withArms([...BASE, row('a', 's', SLOW)], [[row('a', 'x'), 1]], true), 'istemci #1 a +2 #2 b +3 #3 c [a: #4 s] [a: #5 x]'],
    ['önceki adımın içi', withArms([row('', 'a'), row('a', 's3', O), row('a', 'h')], [[row('a', 'x'), 1]]), 'istemci #1 a +2 #2 s3 (2 a: #3 h) [a: #4 x]'],
  ])('hatalı kol: %s', (_n, got, want) => { expect(show(got)).toBe(want); });

  it('paylaşılan çizgi ilk kolun durağından geçip ikincide biter', () => {
    const c = withArms(BASE, [[row('a', 'x'), 1], [row('a', 'y'), 1]]);
    const arms = c.filter(x => x.t === 'arm');
    expect(arms.map(a => a.items.map(x => [!!x.rail.side, !!x.rail.join]))).toEqual([[[true, false], [true, true]], [[true, false], [false, true]]]);
    expect(c.slice(3).every(x => x.rail.side?.bad)).toBe(true);
    // Farklı duraktan ayrılan ikinci kolun yanından çizgi geçmez.
    expect(withArms(BASE, [[row('a', 'x'), 1], [row('b', 'y'), 2]]).at(-1)!.rail.side).toBeUndefined();
  });

  it('başarılı en yavaş adımın çizgisi, altında hatalı kol varsa oraya dek kırmızı', () => {
    const c = withArms([row('', 'a'), row('a', 'b'), row('a', 's', SLOW)], [[row('a', 'x'), 1]], true);
    expect((c[2] as ChainLeaf).rail.fork).toEqual({ bad: true });
  });

  it('bütün satırlar başarılıysa hiçbir parça hata renginde değil', () => {
    expect(JSON.stringify(withSlow(row('', 'a'), row('a', 'b'), row('a', 'c', SLOW)))).not.toContain('"bad":true');
  });
});

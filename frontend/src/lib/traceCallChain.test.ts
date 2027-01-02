// traceCallChain.test.ts — "Ne oldu" durak çizgisi: bağlantı yalnız veride varsa çizilir.
import { describe, it, expect } from 'vitest';
import { traceCallChain, type ChainItem, type ChainLeaf } from './traceCallChain';
import type { TraceEvidenceFlow } from './types';

const row = (from: string, to: string, o: Partial<TraceEvidenceFlow> = {}): TraceEvidenceFlow =>
  ({ spanId: `${from}>${to}`, from, to, op: 'GET /x', result: 'HTTP 200', failed: false, durMs: 1, ...o });

// Okunur özet: "ad" durak, "~ad" kesik çizgiyle gelen durak, "#n" çağrı, "#n." servisin kendi adımı, "…n" atlanan,
// "[ad: …]" bağlı kol, "{ad: …}" çizgisiz kol.
const leaf = (x: ChainLeaf) => x.t === 'stop' ? `${x.rail.in?.dash ? '~' : ''}${x.name}` : x.t === 'call' ? `#${x.row + 1}${x.inner ? '.' : ''}` : `…${x.n}`;
const show = (items: ChainItem[]) => items.map(x => x.t === 'arm'
  ? (x.linked ? `[${x.from}: ${x.items.map(leaf).join(' ')}]` : `{${x.from}: ${x.items.map(leaf).join(' ')}}`) : leaf(x)).join(' ');
const chain = (...rows: TraceEvidenceFlow[]) => traceCallChain(rows, 'istemci');

describe('traceCallChain', () => {
  it.each<[string, TraceEvidenceFlow[], string]>([
    ['boş', [], ''],
    ['tek satır', [row('', 'a')], 'istemci #1 a'],
    ['art arda: hedef = kaynak tek durak', [row('', 'a'), row('a', 'b'), row('b', 'c')], 'istemci #1 a #2 b #3 c'],
    ['daha önce geçen durak: ayrı kol', [row('', 'a'), row('a', 'b'), row('a', 'c')], 'istemci #1 a #2 b [a: #3 c]'],
    ['kol kendi içinde sürer', [row('', 'a'), row('a', 'b'), row('a', 'c'), row('c', 'd')], 'istemci #1 a #2 b [a: #3 c #4 d]'],
    ['hiç geçmeyen çağıran: yeni durak, kesik çizgi', [row('', 'a'), row('x', 'y')], 'istemci #1 a ~x #2 y'],
    ['adı bilinmeyen çağıran ilk istemciye bağlanmaz', [row('', 'a'), row('', 'b')], 'istemci #1 a ~istemci #2 b'],
    ['hedefi boş satır durak açmaz', [row('', 'a'), row('a', ''), row('a', 'b')], 'istemci #1 a #2. #3 b'],
    ['kendini çağıran servis', [row('', 'a'), row('a', 'a')], 'istemci #1 a #2.'],
    ['atlanan adım, çağıran aynı durak', [row('', 'a'), row('a', 'b', { skip: 2 })], 'istemci #1 a …2 #2 b'],
    ['atlanan adım, yeni durak', [row('', 'a'), row('x', 'y', { skip: 2 })], 'istemci #1 a …2 ~x #2 y'],
    ['atlanan adım, ayrı kol', [row('', 'a'), row('a', 'b'), row('a', 'c', { skip: 3 })], 'istemci #1 a #2 b …3 [a: #3 c]'],
    ['ad iki kez geçti, son durak o: sürer', [row('', 'a'), row('a', 'b'), row('b', 'a'), row('a', 'c')], 'istemci #1 a #2 b #3 a #4 c'],
    ['ad iki kez geçti, son durak değil: çizgisiz kol', [row('', 'a'), row('a', 'b'), row('b', 'a'), row('a', 'c'), row('a', 'd')], 'istemci #1 a #2 b #3 a #4 c {a: #5 d}'],
    ['kolun durağından ayrılan kol çizgisiz', [row('', 'a'), row('a', 'b'), row('a', 'c'), row('c', 'd'), row('c', 'e')], 'istemci #1 a #2 b [a: #3 c #4 d] {c: #5 e}'],
  ])('%s', (_n, rows, want) => { expect(show(traceCallChain(rows, 'istemci'))).toBe(want); });

  it('çizgi son durakta biter; atlanan adım komşu duraklara kesik bağlanır', () => {
    const c = chain(row('', 'a'), row('x', 'y', { skip: 2 })) as ChainLeaf[];
    expect(c.at(-1)!.rail).toEqual({ in: { bad: false } });
    expect(c[2].rail.out).toEqual({ bad: false, dash: true });
    expect((chain(row('', 'a'), row('a', '')) as ChainLeaf[]).at(-1)!.rail.out).toBeUndefined();
  });

  it('kol çizgisi ayrıldığı duraktan kolun ilk durağına iner, sonrasında yoktur', () => {
    const c = chain(row('', 'a'), row('a', 'b'), row('a', 'c', { failed: true }), row('c', 'd'));
    const arm = c.at(-1)!;
    expect((c[2] as ChainLeaf).rail.fork).toEqual({ bad: true });
    expect(c.slice(0, 2).every(x => !x.rail.side)).toBe(true);
    expect(c.slice(3).every(x => x.rail.side?.bad)).toBe(true);
    if (arm.t !== 'arm') throw new Error('kol bekleniyordu');
    expect(arm.items.map(x => [!!x.rail.side, !!x.rail.join])).toEqual([[true, false], [false, true], [false, false], [false, false]]);
  });

  it('aynı duraktan iki kol: çizgi ikinciye kadar sürer; başka duraktan ayrılan kol ona karışmaz', () => {
    const two = chain(row('', 'a'), row('a', 'b'), row('a', 'c'), row('a', 'd'));
    expect(show(two)).toBe('istemci #1 a #2 b [a: #3 c] [a: #4 d]');
    const first = two[5];
    expect(first.t === 'arm' && first.items.at(-1)!.rail).toMatchObject({ join: { bad: false }, side: { bad: false } });
    expect(show(chain(row('', 'a'), row('a', 'b'), row('b', 'c'), row('b', 'd'), row('a', 'e')))).toBe('istemci #1 a #2 b #3 c [b: #4 d] {a: #5 e}');
  });

  it('bütün satırlar başarılıysa hiçbir parça hata renginde değil', () => {
    expect(JSON.stringify(chain(row('', 'a'), row('a', 'b'), row('a', 'c')))).not.toContain('"bad":true');
  });
});

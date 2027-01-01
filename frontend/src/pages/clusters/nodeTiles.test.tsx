// @vitest-environment jsdom
// Node doluluğu karoları: ad ayırt eder, yüzde yazar, en dolu önde, karo node sayfasını açar.
import { describe, it, expect } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router';
import type { ClusterNodeRow } from '@/lib/types';
import { percent } from '@/lib/format/percent';
import { activeLang } from '@/lib/format/lang';
import { NodeHeatmap } from './NodeHeatmap';
import { orderNodeTiles, shortNodeNames } from './nodeTiles';

const node = (name: string, p: Partial<ClusterNodeRow> = {}): ClusterNodeRow => ({ cluster: 'c1', node: name, cpuCores: 1, memBytes: 1, ready: 'true', ...p });

describe('nodeTiles', () => {
  it('sıra: hazır olmayan / yeni pod almayan, sonra en dolu, ölçümü olmayan sonda', () => {
    const order = orderNodeTiles([
      node('bos'), node('a', { cpuPct: 20, memPct: 71 }), node('b', { cpuPct: 82, memPct: 10 }),
      node('kapali', { cpuPct: 5, unschedulable: true }), node('dustu', { ready: 'false', cpuPct: 9 }),
    ]).map(n => n.node);
    expect(order).toEqual(['dustu', 'kapali', 'b', 'a', 'bos']);
  });

  it('alan adı yalnız hepsinde aynıysa ve kısa adlar benzersizse düşer', () => {
    expect([...shortNodeNames([node('w-1.x.local'), node('w-2.x.local')])!.values()]).toEqual(['w-1', 'w-2']);
    expect(shortNodeNames([node('w-1.x.local'), node('w-2.y.local')])).toBeNull();
    expect(shortNodeNames([node('w-1.x.local'), node('w-1.x.local')])).toBeNull();
    expect(shortNodeNames([node('w-1'), node('w-2')])).toBeNull();
  });
});

it('NodeHeatmap: kısa ad, tam ad ipucunda, yüzde ve "—"; bağlantı yalnız adres varsa', () => {
  const nodes = [node('w-1.x.local', { cpuPct: 28 }), node('w-2.x.local', { cpuPct: 82, memPct: 64 })];
  const html = (hrefOf?: (c: string, n: string) => string | null) => {
    const el = document.createElement('div');
    el.innerHTML = renderToStaticMarkup(<MemoryRouter><NodeHeatmap nodes={nodes} hrefOf={hrefOf} /></MemoryRouter>);
    return el;
  };
  const el = html((_c, n) => (n.startsWith('w-2') ? `/entity?id=${n}` : null));
  const tiles = [...el.querySelectorAll('.cl-heat__tile')];
  expect(tiles.map(x => [x.tagName, x.getAttribute('title'), x.querySelector('.cl-heat__name')!.textContent])).toEqual([
    ['A', 'w-2.x.local', 'w-2'], ['DIV', 'w-1.x.local', 'w-1'],
  ]);
  const pct = (v: number) => percent(v, activeLang(), { from: 'pct', digits: 0 });
  expect(tiles.map(x => [...x.querySelectorAll('b')].map(b => b.textContent))).toEqual([[pct(82), pct(64)], [pct(28), '—']]);
  expect(html().querySelector('a')).toBeNull();
});

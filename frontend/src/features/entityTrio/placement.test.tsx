// @vitest-environment jsdom
// Endpoint sayfasının node / workload satırları hiç bakılmadan "bilinmiyor" yazıyordu;
// boş grafikler de okunmayan kaynağı söylüyordu. Adlar sentetik.
import { describe, expect, it, vi } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router';
import type { ServicePodRow } from '@/lib/types';

vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
import { placementOf } from './placement';

import { CappedList } from './frame';
import { redEmptyText } from './data';

const pod = (name: string, o: object) => ({ pod: name, cluster: 'kume-a', clusterId: 'c-1', namespace: 'shop', ...o }) as unknown as ServicePodRow;

describe('placementOf', () => {
  const rows = [
    pod('a', { node: 'worker-2', entity: { parentId: 'wl:c-1/shop/Deployment/checkout' } }),
    pod('b', { entity: { parentId: 'wl:c-1/shop/Deployment/checkout', labels: { node: 'worker-1' } } }),
    pod('other', { node: 'worker-9', entity: { parentId: 'wl:c-1/shop/Deployment/worker' } }),
  ];
  it('yalnız endpointi sunan podların node ve workload adları, tekrarsız', () => {
    const p = placementOf(rows, new Set(['a', 'b']));
    expect(p.nodes).toEqual([{ name: 'worker-1', clusterId: 'c-1' }, { name: 'worker-2', clusterId: 'c-1' }]);
    expect(p.workloads).toEqual([{ name: 'Deployment/checkout', clusterId: 'c-1', id: 'wl:c-1/shop/Deployment/checkout' }]);
  });
  it("tek pod seçiliyse aynı adlı başka cluster'daki pod karışmaz", () => {
    const two = [pod('db-0', { node: 'worker-1' }), pod('db-0', { node: 'worker-5', cluster: 'kume-b', clusterId: 'c-2' })];
    expect(placementOf(two, new Set(['db-0']), { clusters: ['kume-a'], namespace: 'shop' }).nodes.map(n => n.name)).toEqual(['worker-1']);
  });
  it('veri yoksa ad uydurulmaz', () => {
    expect(placementOf([pod('a', {})], new Set(['a']))).toEqual({ nodes: [], workloads: [] });
  });
});

it('adresi olmayan ad düz metin kalır', () => {
  const html = renderToStaticMarkup(<MemoryRouter><CappedList items={['n1', 'n2', 'n3']} hrefAt={i => (i ? `/x${i}` : null)} /></MemoryRouter>);
  expect(html).toContain('<span>n1</span>');
  expect(html).toContain('href="/x1"');
  expect(html).toContain('+1');
});

it('boş grafik okunan kaynağı yazar', () => {
  const s = (k: string) => k;
  expect(redEmptyText({ state: 'nometric', source: 'span' }, 'metrik yok', s)).toBe('e.noReqSpan');
  expect(redEmptyText({ state: 'nometric', source: 'vm' }, 'metrik yok', s)).toBe('metrik yok');
  expect(redEmptyText({ state: 'error', source: 'span' }, 'metrik yok', s)).toBe('e.error');
  expect(redEmptyText({ state: 'ok', source: 'span' }, 'metrik yok', s)).toBeUndefined();
});

// @vitest-environment jsdom
// Explore'dan gelen cluster adı kuralı çipi okunur yazılır (explore-ab S3).
import { createRoot } from 'react-dom/client';
import { act } from 'react';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, expect, it, vi } from 'vitest';
import { FilterBuilder } from './FilterBuilder';
import { queryDesc, blankQuery } from '@/pages/explore/model';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
afterEach(() => { vi.unstubAllGlobals(); document.body.innerHTML = ''; });

it('cluster.resolved çipi "cluster" yazar, anahtarı değişmez', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response('[]', { status: 200 })));
  const host = document.body.appendChild(document.createElement('div'));
  const root = createRoot(host);
  const filters = [{ k: 'cluster.resolved', op: '=' as const, v: ['east-1'] }, { k: 'http.route', op: '=' as const, v: ['/a'] }];
  await act(async () => root.render(
    <QueryClientProvider client={new QueryClient()}><MemoryRouter>
      <FilterBuilder value={filters} onChange={() => {}} />
    </MemoryRouter></QueryClientProvider>));
  const chips = [...host.querySelectorAll('.fb-chip')];
  expect(chips.map(c => c.querySelector('b')!.textContent)).toEqual(['cluster', 'http.route']);
  expect(chips[0].getAttribute('title')).toMatch(/cluster/i);
  expect(filters[0].k).toBe('cluster.resolved');
  await act(async () => root.unmount());
});

it('başlıkta da "cluster"', () => {
  const q = { ...blankQuery('A'), filters: [{ k: 'cluster.resolved', op: '=' as const, v: ['east-1'] }] };
  expect(queryDesc(q)).toContain('cluster=east-1');
});

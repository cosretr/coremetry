// @vitest-environment jsdom
// Kardinalite raporu (2027-01-01): okunamayan tablo "No data" demez, gerçekten
// boş tablo okunamadı demez.
import { it, expect, vi } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const h = vi.hoisted(() => ({ failed: undefined as string[] | undefined }));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { role: 'admin' } }) }));
vi.mock('@/lib/queries', async orig => ({
  ...(await orig<typeof import('@/lib/queries')>()),
  useCardinality: () => ({ data: { services: null, metrics: null, attrKeys: null, columns: null, generatedAt: 0, failed: h.failed } }),
  useSystemStats: () => ({ data: undefined }),
}));
import AdminCardinalityPage from './AdminCardinality';

const render = () => renderToStaticMarkup(
  <MemoryRouter><QueryClientProvider client={new QueryClient()}><AdminCardinalityPage /></QueryClientProvider></MemoryRouter>);

it.each([
  [undefined, 2, 0],
  [['services'], 1, 1],
  [['services', 'metrics', 'attrKeys', 'columns'], 0, 4],
] as [string[] | undefined, number, number][])('failed=%s', (failed, empty, unread) => {
  h.failed = failed;
  const html = render();
  expect(html.split('No data in the last 24h').length - 1).toBe(empty);
  expect(html.split('⚠').length - 1).toBe(unread);
});

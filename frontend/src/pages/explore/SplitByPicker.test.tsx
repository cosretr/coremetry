// @vitest-environment jsdom
//
// explore-ab S1 — bölme önerileri kapsamıyla gelir (Y5) ve bir span
// sorgusunda en çok 3 boyut seçilir; eski geniş sorgu olduğu gibi durur.
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { wideSplitParam } from '@/lib/splitKeys';
import { SplitByPicker } from './SplitByPicker';

const seen = vi.hoisted(() => ({ options: [] as string[], drawn: 0 }));
vi.mock('@/components/Combobox', () => ({
  Combobox: (p: { options: string[] }) => { seen.options = p.options; seen.drawn++; return <input data-testid="pick" />; },
}));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, api: { ...(mod.api as Record<string, unknown>),
    attributeKeys: () => Promise.resolve([
      { scope: 'resource', key: 'k8s.pod.name', count: 9 },
      { scope: 'span', key: 'tenant.id', count: 5 },
    ]),
    metricAttrKeys: () => Promise.resolve(['pod']),
  } };
});

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let root: Root | null = null;
let host: HTMLDivElement | null = null;
beforeEach(() => { seen.options = []; seen.drawn = 0; host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host); });
afterEach(() => { act(() => root?.unmount()); host?.remove(); });

async function draw(value: string[], metric?: string) {
  const qc = new QueryClient();
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}><MemoryRouter>
        <SplitByPicker value={value} onChange={() => {}} metric={metric} />
      </MemoryRouter></QueryClientProvider>);
  });
  await act(async () => { await new Promise(r => setTimeout(r, 0)); });
}

describe('SplitByPicker', () => {
  it('kaynak özniteliği resource. önekiyle, span özniteliği öneksiz önerilir', async () => {
    await draw([]);
    expect(seen.options).toContain('resource.k8s.pod.name');
    expect(seen.options).not.toContain('k8s.pod.name');
    expect(seen.options).toContain('tenant.id');
  });

  it('3 boyutta ekleme kapanır ve nedeni yazar', async () => {
    await draw(['a', 'b', 'c']);
    expect(host!.querySelector('[data-testid="pick"]')).toBeNull();
    expect(host!.textContent).toMatch(/3/);
  });

  it('4 boyutlu eski sorgu olduğu gibi durur', async () => {
    await draw(['a', 'b', 'c', 'd']);
    for (const k of ['a', 'b', 'c', 'd']) expect(host!.textContent).toContain(k);
  });

  it('metrik sorgusunda sınır yok', async () => {
    await draw(['a', 'b', 'c'], 'http_requests_total');
    expect(host!.querySelector('[data-testid="pick"]')).not.toBeNull();
  });
});

describe('wideSplitParam', () => {
  it('yalnız 3\'ten çok anahtarda 1', () => {
    expect(wideSplitParam(undefined)).toBeUndefined();
    expect(wideSplitParam('a,b,c')).toBeUndefined();
    expect(wideSplitParam('a,b,,c, ')).toBeUndefined();
    expect(wideSplitParam('a,b,c,d')).toBe(1);
  });
});

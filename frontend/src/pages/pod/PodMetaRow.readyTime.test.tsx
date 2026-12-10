// @vitest-environment jsdom
// PodMetaRow — v0.10.2622: "Hazır olma süresi" meta satırında yalnız değer
// bilinirken; bilinmiyorsa alan hiç çizilmez.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';

vi.mock('@/lib/i18n', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, useLang: () => 'tr' };
});

import { PodMetaRow, type PodMeta } from './PodMetaRow';

let host: HTMLDivElement | null = null;
let root: Root | null = null;
function mount(meta: PodMeta): HTMLElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  act(() => {
    root = createRoot(host!);
    root.render(
      <MemoryRouter>
        <PodMetaRow meta={meta} cluster="c1" namespace="shop" pod="api-1" range={{ preset: '1h' }} nowMs={0} />
      </MemoryRouter>,
    );
  });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  host = null; root = null;
});

describe('PodMetaRow — hazır olma süresi (v0.10.2622)', () => {
  it('değer varken "Hazır olma süresi: 2 dk 10 sn"', () => {
    const el = mount({ node: 'node-a', readySeconds: 130 });
    const item = el.querySelector('[data-testid="pod-meta-ready"]');
    expect(item?.querySelector('dt')?.textContent).toBe('Hazır olma süresi');
    expect(item?.querySelector('dd')?.textContent).toBe('2 dk 10 sn');
    expect(item?.querySelector('dt')?.getAttribute('title')).toContain('kube_pod_status_ready_time');
  });
  it('değer yokken alan çizilmez', () => {
    const el = mount({ node: 'node-a' });
    expect(el.querySelector('[data-testid="pod-meta-ready"]')).toBeNull();
    expect(el.textContent).not.toContain('Hazır olma süresi');
  });
});

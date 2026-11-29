// @vitest-environment jsdom
//
// EntityViewPanel — v0.10.2498: Ayarlar › Branding "yeni görünüm" kutusu.
// Viewer durumu GÖRÜR ama değiştiremez; admin tıklayınca PUT atılır ve kutu
// sunucunun döndürdüğü değeri gösterir.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({ role: 'viewer', newView: false, put: vi.fn() }));
vi.mock('@/components/AuthProvider', () => ({ useAuthRole: () => m.role }));
vi.mock('@/lib/toast', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock('@/lib/api', () => ({
  api: {
    entityViewSettings: () => Promise.resolve({ newView: m.newView, updatedBy: 'admin@example.test', updatedAt: '2026-11-29T10:00:00Z' }),
    putEntityViewSettings: (v: boolean) => { m.put(v); return Promise.resolve({ newView: v }); },
  },
}));

import { EntityViewPanel } from './EntityViewPanel';

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 25)); });
async function mount() {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => { root!.render(<QueryClientProvider client={qc}><EntityViewPanel /></QueryClientProvider>); });
  await settle();
  return host;
}
const box = (h: HTMLElement) => h.querySelector<HTMLElement>('#entity-view-new')!;
const checked = (el: HTMLElement) => el.getAttribute('aria-checked') === 'true' || (el as HTMLInputElement).checked === true;
const disabled = (el: HTMLElement) => el.hasAttribute('disabled') || el.getAttribute('aria-disabled') === 'true';

afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove(); host = null; root = null;
  m.role = 'viewer'; m.newView = false; m.put.mockReset();
});

describe('EntityViewPanel', () => {
  it('viewer: durum görünür (kapalı), kutu kilitli, son değiştiren yazılı', async () => {
    const h = await mount();
    expect(checked(box(h))).toBe(false);
    expect(disabled(box(h))).toBe(true);
    expect(h.textContent).toContain('admin@example.test');
    expect(h.textContent).toContain('yalnız yönetici');
  });
  it('admin: tıklayınca PUT {newView:true} ve kutu işaretlenir', async () => {
    m.role = 'admin';
    const h = await mount();
    expect(disabled(box(h))).toBe(false);
    await act(async () => { box(h).click(); });
    await settle();
    expect(m.put).toHaveBeenCalledWith(true);
    expect(checked(box(h))).toBe(true);
  });
});

// @vitest-environment jsdom
// SadeShellPanel — kurulum bayrağı yalnız admin; "bu tarayıcıda dene" sunucuya yazmaz.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({ role: 'viewer', put: vi.fn(), mem: new Map<string, string>() }));
vi.mock('@/lib/storage', () => ({ getRaw: (k: string) => m.mem.get(k) ?? null, setRaw: (k: string, v: string) => { m.mem.set(k, v); } }));
vi.mock('@/components/AuthProvider', () => ({ useAuthRole: () => m.role }));
vi.mock('@/lib/toast', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock('@/lib/api', () => ({
  api: {
    sadeShellSettings: () => Promise.resolve({ enabled: false }),
    putSadeShellSettings: (v: boolean) => { m.put(v); return Promise.resolve({ enabled: v }); },
  },
}));
import { SadeShellPanel } from './SadeShellPanel';
import { offeredThemes } from '@/lib/theme';

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 25)); });
async function mount() {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => { root!.render(<QueryClientProvider client={qc}><SadeShellPanel /></QueryClientProvider>); });
  await settle();
  return (id: string) => host!.querySelector<HTMLElement>(`#${id}`)!;
}
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove(); host = null; root = null;
  m.role = 'viewer'; m.put.mockReset(); m.mem.clear();
});

describe('SadeShellPanel', () => {
  it('viewer: kurulum kutusu kilitli, deneme kutusu açık ve yalnız bu tarayıcıya yazar', async () => {
    m.mem.set('coremetry-sade', '0');
    const el = await mount();
    expect(el('sade-shell-enabled').hasAttribute('disabled')).toBe(true);
    expect(offeredThemes()).not.toContain('coremetry');
    await act(async () => { el('sade-shell-try').click(); });
    expect(m.put).not.toHaveBeenCalled();
    expect(m.mem.get('coremetry-sade-try')).toBe('1');
    expect(offeredThemes()).toContain('coremetry');
  });
  it('admin: PUT {enabled:true}; bayrak bu sekmede hemen geçerli', async () => {
    m.role = 'admin';
    const el = await mount();
    await act(async () => { el('sade-shell-enabled').click(); });
    await settle();
    expect(m.put).toHaveBeenCalledWith(true);
    expect(offeredThemes()).toContain('gece');
  });
});

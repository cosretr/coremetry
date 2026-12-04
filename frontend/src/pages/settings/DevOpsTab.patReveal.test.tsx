// @vitest-environment jsdom
// DevOpsTab.patReveal.test.tsx — v0.10.2539 (operatör, 2026-12-04): kayıtlı PAT admin
// isteyince gösterilir / kopyalanır. Secret sözleşmesinin kalanı AYNEN (DevOpsTab.secret.test):
//   - tıklamadan önce istek yok; ayar yanıtındaki değer forma hiç girmez;
//   - gösterilen PAT formun taslağı DEĞİLDİR: gösterimden sonra "Kaydet" gövdesi `pat` taşımaz;
//   - admin değilse ya da kayıtlı PAT yoksa düğme yok.
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import type { DevOpsSnapshot } from '@/lib/types';
import { ConfirmGate } from '@/components/coremetry/Confirm';
import { settleUntil } from '@/test/actWait';

const FAKE = 'Vq3z-FAKE-not-a-real-pat';
const h = vi.hoisted(() => ({
  snap: { current: {} as Record<string, unknown> },
  put: vi.fn<(s: Record<string, unknown>) => Promise<DevOpsSnapshot>>(),
  reveal: vi.fn<() => Promise<{ pat: string }>>(),
  role: 'admin' as string | undefined,
}));
vi.mock('@/lib/api', () => ({
  api: {
    getDevOpsSettings: () => Promise.resolve(h.snap.current),
    putDevOpsSettings: (s: Record<string, unknown>) => h.put(s),
    testDevOpsSettings: () => Promise.resolve({ ok: true, projectCount: 1 }),
    resolveDevOpsDryRun: () => Promise.resolve(null),
    getSchemaCatalog: () => Promise.resolve({ tables: 0, columns: 0, importedAt: 0, snapshotSql: {} }),
    revealDevOpsPat: () => h.reveal(),
  },
}));
vi.mock('@/components/AuthProvider', () => ({ useAuthRole: () => h.role }));

import { DevOpsTab } from './DevOpsTab';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const BASE = {
  baseUrl: 'https://devops.example.invalid/tfs', collection: 'DefaultCollection',
  hasPat: true, flavor: 'auto', effectiveLookupLimit: 6,
};
const SHOW = 'Kayıtlı PAT’i göster', HIDE = 'PAT’i gizle', COPY = 'Kayıtlı PAT’i kopyala';

let host: HTMLDivElement | null = null; let root: Root | null = null;
async function render(): Promise<HTMLElement> {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  await act(async () => { root!.render(<ConfirmGate><DevOpsTab /></ConfirmGate>); });
  await act(async () => { await new Promise(r => setTimeout(r, 0)); });
  return host;
}
beforeEach(() => {
  h.role = 'admin';
  h.reveal.mockReset(); h.reveal.mockImplementation(async () => ({ pat: FAKE }));
  h.put.mockReset();
});
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); root = null; host = null; });

const btn = (el: HTMLElement, label: string) => el.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`);
const patInput = (el: HTMLElement) =>
  [...el.querySelectorAll<HTMLInputElement>('input')].find(i => i.labels?.[0]?.textContent?.startsWith('Personal Access Token (PAT)'))!;

describe('DevOpsTab — kayıtlı PAT göster / kopyala', () => {
  it('admin + kayıtlı PAT: göz tıklanınca getirir ve gösterir; gizleyince alan yine boş password', async () => {
    h.snap.current = { ...BASE };
    const el = await render();
    expect(h.reveal).not.toHaveBeenCalled();
    expect(patInput(el).type).toBe('password');
    expect(btn(el, COPY)).not.toBeNull();

    act(() => { btn(el, SHOW)!.click(); });
    await settleUntil(() => patInput(el).type === 'text', 'PAT gösterildi');
    expect(h.reveal).toHaveBeenCalledTimes(1);
    expect(patInput(el).value).toBe(FAKE);
    expect(patInput(el).readOnly).toBe(true);

    act(() => { btn(el, HIDE)!.click(); });
    expect(patInput(el).type).toBe('password');
    expect(patInput(el).value).toBe('');
    expect(el.innerHTML).not.toContain(FAKE);
  });

  it('gösterilen PAT taslak değildir: gösterimden sonra Kaydet gövdesi pat taşımaz', async () => {
    h.snap.current = { ...BASE };
    h.put.mockResolvedValue({ ...BASE } as unknown as DevOpsSnapshot);
    const el = await render();
    act(() => { btn(el, SHOW)!.click(); });
    await settleUntil(() => patInput(el).type === 'text', 'PAT gösterildi');
    await act(async () => { patInput(el).form!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })); });
    await act(async () => { await new Promise(r => setTimeout(r, 0)); });
    expect(h.put).toHaveBeenCalledTimes(1);
    expect(h.put.mock.calls[0][0]).not.toHaveProperty('pat');
  });

  it('admin değilse ya da kayıtlı PAT yoksa düğme yok', async () => {
    h.role = 'editor';
    h.snap.current = { ...BASE };
    let el = await render();
    expect(btn(el, SHOW)).toBeNull();
    expect(btn(el, COPY)).toBeNull();
    act(() => { root?.unmount(); }); host?.remove();

    h.role = 'admin';
    h.snap.current = { ...BASE, hasPat: false };
    el = await render();
    expect(btn(el, SHOW)).toBeNull();
    expect(h.reveal).not.toHaveBeenCalled();
  });
});

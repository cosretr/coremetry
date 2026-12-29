// @vitest-environment jsdom
// BusinessCodesTab.test.tsx — v0.10.2514 (iş kodları sözlüğü). Sözleşme:
// tablo durumları (yükleniyor / boş / hata) tablonun içinde; viewer listeyi
// salt-okunur görür (boş değil, yazma düğmesi yok); toplu yapıştırma önizlemesi
// hatalı satırları gösterir ve hatalıyken Kaydet kilitli; "Tümünü değiştir"
// silinecek kayıt sayısını onay diyaloğunda söyler, onaysız yazım yok.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import '@/test/radixJsdom';
import type { BusinessCodeImportResult, BusinessCodeList } from '@/lib/types';

const api = vi.hoisted(() => ({
  businessCodes: vi.fn(async (..._a: unknown[]): Promise<unknown> => null),
  importBusinessCodes: vi.fn(async (..._a: unknown[]): Promise<unknown> => null),
  createBusinessCode: vi.fn(async (..._a: unknown[]): Promise<unknown> => null),
  updateBusinessCode: vi.fn(async (..._a: unknown[]): Promise<unknown> => null),
  deleteBusinessCode: vi.fn(async (..._a: unknown[]): Promise<unknown> => null),
  resolveBusinessCodes: vi.fn(async (..._a: unknown[]): Promise<unknown> => ({ items: [] })),
}));
vi.mock('@/lib/api', () => ({ api }));
const auth = vi.hoisted(() => ({ role: 'admin' }));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { role: auth.role, email: `${auth.role}@example.test` } }) }));

import { BusinessCodesTab } from './BusinessCodesTab';
import { ConfirmGate } from '@/components/coremetry/Confirm';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

const LIST: BusinessCodeList = {
  items: [{ kind: 'channel', code: 'MOB', name: 'Mobil' }, { kind: 'function', code: 'FN1024', name: 'Sipariş Oluşturma', note: 'örnek' }],
  total: 2, offset: 0, limit: 50, count: 2, channels: 1, functions: 1, cap: 20000, bytes: 120, byteCap: 3145728,
};
const EMPTY: BusinessCodeList = { ...LIST, items: [], total: 0, count: 0, channels: 0, functions: 0, bytes: 0 };

let host: HTMLDivElement | null = null; let root: Root | null = null;
function render(role = 'admin'): HTMLElement {
  auth.role = role;
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root!.render(<MemoryRouter><QueryClientProvider client={qc}><ConfirmGate><BusinessCodesTab /></ConfirmGate></QueryClientProvider></MemoryRouter>); });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); }); host?.remove(); root = null; host = null;
  document.body.innerHTML = '';
  vi.clearAllMocks();
});
const tick = async (n = 3) => {
  for (let i = 0; i < n; i++) await act(async () => { await new Promise(r => setTimeout(r, 20)); });
};
const button = (label: string) => Array.from(document.querySelectorAll('button')).find(b => b.textContent?.trim().startsWith(label)) as HTMLButtonElement | undefined;
function typeInto(el: HTMLTextAreaElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!;
  act(() => { set.call(el, v); el.dispatchEvent(new Event('input', { bubbles: true })); });
}

describe('BusinessCodesTab', () => {
  it('yükleniyor → liste; sayaç tavana karşı', async () => {
    let done: (v: unknown) => void = () => {};
    api.businessCodes.mockReturnValueOnce(new Promise(r => { done = r; }));
    const el = render();
    expect(el.querySelector('[data-state-kind="loading"], [aria-busy="true"]') || el.textContent?.match(/Yükleniyor|Loading/)).toBeTruthy();
    await act(async () => { done(LIST); });
    await tick();
    expect(el.textContent).toContain('MOB');
    expect(el.textContent).toContain('Sipariş Oluşturma');
    expect(el.querySelector('[data-testid="business-codes-cap"]')!.textContent).toMatch(/2 \/ 20\.000 kayıt/);
    expect(button('Kayıt ekle')).toBeTruthy();
    expect(button('Toplu yapıştır')).toBeTruthy();
  });

  it('boş ve hata durumları tablonun içinde', async () => {
    api.businessCodes.mockResolvedValueOnce(EMPTY);
    const el = render();
    await tick();
    expect(el.textContent).toContain('Sözlükte kayıt yok');
    act(() => { root?.unmount(); }); host?.remove();
    api.businessCodes.mockRejectedValue(new Error('HTTP 500: {"error":"ch down"}'));
    const el2 = render();
    await tick();
    expect(el2.textContent).toContain('Sözlük okunamadı: ch down');
    api.businessCodes.mockReset();
  });

  it('viewer listeyi salt-okunur görür: satırlar var, yazma düğmesi ve ⋯ yok', async () => {
    api.businessCodes.mockResolvedValueOnce(LIST);
    const el = render('viewer');
    await tick();
    expect(el.textContent).toContain('MOB');
    expect(el.querySelector('[data-testid="business-codes-readonly"]')).not.toBeNull();
    expect(button('Kayıt ekle')).toBeUndefined();
    expect(button('Toplu yapıştır')).toBeUndefined();
    expect(el.querySelector('button[aria-label$="eylemleri"]')).toBeNull();
  });

  it('toplu yapıştırma: önizleme hatalı satırı gösterir, hatalıyken Kaydet kilitli', async () => {
    api.businessCodes.mockResolvedValue(LIST);
    const prev: BusinessCodeImportResult = {
      applied: false, mode: 'merge', lines: 2, valid: 1, invalid: 1,
      counts: { added: 1, updated: 0, unchanged: 0, removed: 0, total: 3 },
      preview: [{ line: 2, error: 'tür channel ya da function olmalı' }, { line: 1, kind: 'channel', code: 'WEB', name: 'Web' }],
    };
    api.importBusinessCodes.mockResolvedValueOnce(prev);
    render();
    await tick();
    act(() => { button('Toplu yapıştır')!.click(); });
    const ta = document.querySelector('textarea') as HTMLTextAreaElement;
    typeInto(ta, 'channel,WEB,Web\nregion,EU,Avrupa');
    expect(button('Kaydet')!.disabled).toBe(true); // önizlemesiz kayıt yok
    act(() => { button('Önizle')!.click(); });
    await tick();
    expect(api.importBusinessCodes).toHaveBeenCalledWith(expect.objectContaining({ dryRun: true, mode: 'merge', text: 'channel,WEB,Web\nregion,EU,Avrupa' }));
    const summary = document.querySelector('[data-testid="bulk-summary"]')!.textContent!;
    expect(summary).toContain('1 geçerli');
    expect(summary).toContain('1 hatalı');
    expect(document.body.textContent).toContain('tür channel ya da function olmalı');
    expect(button('Kaydet')!.disabled).toBe(true);
    // metin değişince önizleme bayatlar
    typeInto(ta, 'channel,WEB,Web');
    expect(document.querySelector('[data-testid="bulk-summary"]')).toBeNull();
    api.businessCodes.mockReset();
  });

  it('tümünü değiştir: onay silinecek sayıyı söyler; vazgeçince yazım yok, onayla confirmReplace', async () => {
    api.businessCodes.mockResolvedValue(LIST);
    const prev: BusinessCodeImportResult = {
      applied: false, mode: 'replace', lines: 1, valid: 1, invalid: 0,
      counts: { added: 1, updated: 0, unchanged: 0, removed: 2, total: 1 }, preview: [{ line: 1, kind: 'channel', code: 'WEB', name: 'Web' }],
    };
    api.importBusinessCodes.mockResolvedValueOnce(prev).mockResolvedValueOnce({ ...prev, applied: true });
    render();
    await tick();
    act(() => { button('Toplu yapıştır')!.click(); });
    typeInto(document.querySelector('textarea') as HTMLTextAreaElement, 'channel,WEB,Web');
    act(() => { (Array.from(document.querySelectorAll('[role="radio"], button')).find(b => b.textContent === 'Tümünü değiştir') as HTMLElement).click(); });
    act(() => { button('Önizle')!.click(); });
    await tick();
    expect(document.querySelector('[data-testid="bulk-summary"]')!.textContent).toContain('2 silinecek');
    act(() => { button('Kaydet')!.click(); });
    await tick();
    const dialog = Array.from(document.querySelectorAll('[role="alertdialog"], [role="dialog"]')).find(d => d.textContent?.includes('Sözlüğün tamamı değiştirilsin mi?'))!;
    expect(dialog).toBeTruthy();
    expect(dialog.textContent).toContain('2 kayıt silinecek');
    act(() => { (Array.from(dialog.querySelectorAll('button')).find(b => b.textContent === 'Vazgeç') as HTMLButtonElement).click(); });
    await tick();
    expect(api.importBusinessCodes).toHaveBeenCalledTimes(1);
    act(() => { button('Kaydet')!.click(); });
    await tick();
    act(() => { button('Değiştir (2 kayıt silinir)')!.click(); });
    await tick();
    expect(api.importBusinessCodes).toHaveBeenLastCalledWith(expect.objectContaining({ mode: 'replace', confirmReplace: true, dryRun: false }));
    api.businessCodes.mockReset();
  });
});

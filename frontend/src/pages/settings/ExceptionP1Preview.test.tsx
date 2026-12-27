// @vitest-environment jsdom
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const get = vi.hoisted(() => vi.fn());
vi.mock('@/lib/api', () => ({ api: { exceptionP1Preview: get }, isCanceled: () => false }));

import { ExceptionP1Preview } from './ExceptionP1Preview';

const BODY = {
  exceptions: { now: 1657, new: 2, returned: 1, burst: 3, surge: 19, chronic: 1632 },
  httpErrors: { now: 454, new: 10, returned: 0, burst: 1, surge: 11, chronic: 432 },
  active: true, tracked: true, capped: false, p1MinOccurrences: 500, entryDays: 7, surgeFactor: 3, surgeMinHour: 30,
};

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement; let root: Root;
async function show(rev = 0) {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const draw = async (r: number) => {
    await act(async () => { root.render(<QueryClientProvider client={qc}><ExceptionP1Preview rev={r} /></QueryClientProvider>); });
    await vi.waitFor(() => { if (!host.textContent) throw new Error('boş'); });
  };
  await draw(rev);
  return draw;
}
const cells = () => [...host.querySelectorAll('tbody tr')].map(tr => [...tr.children].map(td => td.textContent));
afterEach(() => { act(() => root.unmount()); host.remove(); get.mockReset(); });

describe('ExceptionP1Preview', () => {
  it('eski ve yeni sayıyı yan yana yazar, nedenler toplamı tutar', async () => {
    get.mockResolvedValue(BODY);
    await show();
    const c = cells();
    expect(c[0]).toEqual(['Eski kuralda P1', '1.657', '454']);
    expect(c[1]).toEqual(['Yeni kuralda P1', '25', '22']);
    expect(c.slice(2, 6).map(r => r.slice(1))).toEqual([['2', '10'], ['1', '0'], ['3', '1'], ['19', '11']]);
    expect(c[6]!.slice(1)).toEqual(['1.632', '432']);
    expect(host.textContent).toContain('yeni kural geçerli');
    expect(host.textContent).not.toContain('henüz eklenmedi');
  });

  it('eksik kapsamı söyler; ayar kaydedilince yeniden okur', async () => {
    get.mockResolvedValue({ ...BODY, active: false, tracked: false, capped: true });
    const draw = await show();
    expect(host.textContent).toContain('eski kural geçerli');
    expect(host.textContent).toContain('henüz eklenmedi');
    expect(host.textContent).toContain('en az bu kadardır');
    await draw(1);
    expect(get).toHaveBeenCalledTimes(2);
  });

  it('okunamazsa sayı yazmaz', async () => {
    get.mockRejectedValue(new Error('boom'));
    await show();
    expect(host.textContent).toContain('P1 sayımı okunamadı');
    expect(host.querySelector('table')).toBeNull();
  });
});

// @vitest-environment jsdom
//
// v0.10.2317 — pin: arayüz dili İngilizceyken Pager (imleç / ofset / ters
// kip) bilinen Türkçe metin ÇİZMEZ (metin + title / aria-label / placeholder);
// Türkçe arayüzde metin aynen.
import { describe, it, expect, vi } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({ lang: 'en' as 'en' | 'tr' }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => m.lang }));
import { Pager } from '@/components/Pager';
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const tick = () => act(async () => { await new Promise(r => setTimeout(r, 260)); });

async function all(): Promise<string> {
  const out: string[] = [];
  const host = document.createElement('div');
  document.body.appendChild(host);
  const root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const draw = async (n: ReactNode) => { await act(async () => { root.render(<QueryClientProvider client={qc}><MemoryRouter>{n}</MemoryRouter></QueryClientProvider>); }); await tick(); };
  const snap = (l: string) => { void l; const attrs = [...host.querySelectorAll('[title],[aria-label],[placeholder]')].flatMap(e => ['title', 'aria-label', 'placeholder'].map(a => e.getAttribute(a) ?? '')); out.push(host.textContent ?? '', ...attrs); };
  const noop = () => {};
  for (const [l, el] of [
    ['cursor-more', <Pager mode="cursor" count="skip" hasMore onMore={noop} loaded={50} />],
    ['cursor-done-n', <Pager mode="cursor" count="skip" hasMore={false} onMore={noop} loaded={1234} />],
    ['cursor-done', <Pager mode="cursor" count="skip" hasMore={false} onMore={noop} />],
    ['offset', <Pager mode="offset" count="exact" total={500} pageSize={50} page={2} hasMore onPage={noop} lastReachablePage={9} />],
    ['offset-jump', <Pager mode="offset" count="skip" pageSize={50} page={2} hasMore onPage={noop} lastReachablePage={9} />],
    ['offset-end', <Pager mode="offset" count="skip" pageSize={50} page={0} hasMore onPage={noop} onEnd={noop} />],
    ['rev1', <Pager mode="offset" count="skip" pageSize={50} page={0} hasMore onPage={noop} onEnd={noop} reverse reverseTitle="rt" />],
    ['rev3', <Pager mode="offset" count="exact" total={500} pageSize={50} page={2} hasMore onPage={noop} onEnd={noop} reverse />],
  ] as [string, ReactNode][]) { await draw(el); snap(l); }

  act(() => { root.unmount(); });
  host.remove();
  return out.join('\n');
}

const TR_CHARS = /[çğıöşüÇĞİÖŞÜ]/;

describe('Pager — İngilizce arayüz (v0.10.2317)', () => {
  it('Türkçe metin yok', async () => {
    m.lang = 'en';
    const text = await all();
    expect(text.split('\n').filter(l => TR_CHARS.test(l))).toEqual([]);
    for (const en of [
      'all matches in the window loaded (1,234 rows)', 'all loaded', 'Press Enter to go', 'Go to the end of the list', 'Go to the last page (10)',
      'Last page', '3 from the end', 'One position back towards "Last page"', 'Next page from the end (towards the start of the list)',
    ]) expect(text, en).toContain(en);
  }, 30000);

  it('Türkçe arayüzde bilinen metin aynen', async () => {
    m.lang = 'tr';
    const text = await all();
    for (const tr of [
      'penceredeki tüm eşleşmeler yüklendi (1,234 satır)', 'tümü yüklendi', 'Enter ile git', 'Listenin sonuna git', 'Son sayfaya git (10)',
      'Son sayfa', 'Sondan 3.', '"Son sayfa" yönünde bir konum geri', 'Sondan bir sonraki sayfa (listenin başına doğru)',
    ]) expect(text, tr).toContain(tr);
  }, 30000);
});

// @vitest-environment jsdom
//
// ExceptionSamplesSheet — v0.10.2529 (operatör: "İsterse tüm traceleri
// görebilmeli kullanıcı; sample traces yeterli olmuyor bazen yeni gelen
// tracelerle.").
//
// NE ÇİVİLİYOR:
//   • çekmece açılır, ilk sayfa traced=1 ve imleçsiz istenir;
//   • "↓ Daha eski" sonraki sayfayı ilk sayfanın imleciyle (before + beforeId)
//     ister, satırlar birikir, en yeni önce;
//   • "Yalnız trace'li satırlar" varsayılan açık; kapatınca traced=0 + trace
//     id'siz satır "—" ile görünür;
//   • üç trace durumu kartla aynı: link / Tempo rozeti / "Coremetry'de yok";
//   • global ↻ (bumpRefresh) ilk sayfayı yeniden ister — kendi yoklayıcı yok;
//   • ProblemDetail kartı: 14 satır + sayaç aynen, başlıkta "tümü ▸" tembel çekmece.
import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';

vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import type { ExceptionSample, ExceptionSamplePage } from '@/lib/types';

const pageFn = vi.hoisted(() => vi.fn());
vi.mock('@/lib/api', () => ({
  api: { exceptionGroupSamplePage: pageFn },
  isCanceled: () => false,
}));

import ExceptionSamplesSheet from './ExceptionSamplesSheet';
import { bumpRefresh, __resetRefreshStore } from '@/lib/autoRefresh';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const hex = (n: number) => n.toString(16).padStart(32, 'a');
const smp = (n: number, extra: Partial<ExceptionSample> = {}): ExceptionSample => ({
  traceId: hex(n), spanId: `sp${n}`, time: 1_700_000_000e9 + n * 1e9, message: `boom ${n}`,
  stacktrace: '', spanName: 'op-alpha', statusMsg: 'kanal X1', ...extra,
});
const page = (samples: ExceptionSample[], more = false): ExceptionSamplePage => ({
  samples, scanned: samples.length, scanCapped: false, hasMore: more,
  ...(more ? { nextBefore: samples[samples.length - 1].time, nextBeforeId: samples[samples.length - 1].spanId } : {}),
});

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const tick = (ms = 20) => act(async () => { await new Promise(r => setTimeout(r, ms)); });

async function mount() {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter><ExceptionSamplesSheet fingerprint="fp-test" open onOpenChange={() => {}} /></MemoryRouter>
      </QueryClientProvider>,
    );
  });
  await tick();
}
const dialog = () => document.querySelector<HTMLElement>('[data-detail-sheet]');
const bodyRows = () => Array.from(document.querySelectorAll<HTMLTableRowElement>('[data-exc-all-list] tbody tr'));
const button = (label: string) => Array.from(document.querySelectorAll<HTMLButtonElement>('button')).find(b => b.textContent?.includes(label));

beforeEach(() => { pageFn.mockReset(); __resetRefreshStore(); });
afterEach(async () => {
  await act(async () => { root?.unmount(); });
  host?.remove(); host = null; root = null;
  document.body.innerHTML = '';
});

describe('ExceptionSamplesSheet', () => {
  it('açılır; ilk sayfa traced ve imleçsiz', async () => {
    pageFn.mockResolvedValue(page([smp(3), smp(2)]));
    await mount();
    expect(dialog()?.textContent).toContain('Tüm oluşumlar');
    expect(pageFn).toHaveBeenCalledTimes(1);
    const [fp, p] = pageFn.mock.calls[0];
    expect(fp).toBe('fp-test');
    expect(p).toMatchObject({ traced: true, limit: 50 });
    expect(p.before).toBeUndefined();
    expect(bodyRows()).toHaveLength(2);
    expect(bodyRows()[0].textContent).toContain('boom 3');
    expect(bodyRows()[0].textContent).toContain('op-alpha');
    expect(bodyRows()[0].textContent).toContain('kanal X1');
  });

  it('"Daha eski" imleçle sonraki sayfayı ister, satırlar birikir', async () => {
    const first = page([smp(9), smp(8)], true);
    pageFn.mockImplementation((_fp: string, p: { before?: number }) =>
      Promise.resolve(p.before ? page([smp(5), smp(4)]) : first));
    await mount();
    const more = button('Daha eski');
    expect(more).toBeTruthy();
    await act(async () => { more!.click(); });
    await tick();
    expect(pageFn).toHaveBeenCalledTimes(2);
    expect(pageFn.mock.calls[1][1]).toMatchObject({ before: smp(8).time, beforeId: 'sp8', traced: true });
    expect(bodyRows().map(r => r.textContent?.match(/boom \d/)?.[0])).toEqual(['boom 9', 'boom 8', 'boom 5', 'boom 4']);
    expect(button('Daha eski')).toBeUndefined();
  });

  it('trace süzgeci varsayılan açık; kapatınca traced=0 ve id\'siz satır görünür', async () => {
    pageFn.mockImplementation((_fp: string, p: { traced: boolean }) =>
      Promise.resolve(p.traced ? page([smp(2)]) : page([smp(2), smp(1, { traceId: '' })])));
    await mount();
    const box = document.querySelector<HTMLButtonElement>('[role="checkbox"]');
    expect(box?.getAttribute('aria-checked')).toBe('true');
    await act(async () => { box!.click(); });
    await tick();
    expect(pageFn.mock.calls.at(-1)?.[1]).toMatchObject({ traced: false });
    expect(bodyRows()).toHaveLength(2);
    expect(bodyRows()[1].querySelector('a')).toBeNull();
  });

  it('üç trace durumu: link / Tempo / Coremetry\'de yok', async () => {
    pageFn.mockResolvedValue(page([
      smp(3),
      smp(2, { traceInCoremetry: true, traceSource: 'tempo' }),
      smp(1, { traceInCoremetry: false }),
    ]));
    await mount();
    const [a, b, c] = bodyRows();
    expect(a.querySelector('a')?.getAttribute('href')).toContain(hex(3));
    expect(b.querySelector('a')?.getAttribute('href')).toContain(hex(2));
    expect(b.textContent).toContain('Tempo');
    expect(c.querySelector('a')).toBeNull();
    expect(c.textContent).toContain(hex(1));
    expect(c.textContent).toContain("Coremetry'de yok");
  });

  it('global ↻ ilk sayfayı yeniden ister (kendi yoklayıcısı yok)', async () => {
    pageFn.mockResolvedValue(page([smp(1)]));
    await mount();
    await tick(50);
    expect(pageFn).toHaveBeenCalledTimes(1);
    pageFn.mockResolvedValue(page([smp(7), smp(1)]));
    await act(async () => { bumpRefresh(Date.now() + 1000); });
    await tick();
    expect(pageFn).toHaveBeenCalledTimes(2);
    expect(pageFn.mock.calls[1][1].before).toBeUndefined();
    expect(bodyRows()[0].textContent).toContain('boom 7');
  });
});

describe('ProblemDetail "Sample traces" kartı — işlev eşliği', () => {
  const src = readFileSync(resolve(__dirname, 'ProblemDetail.tsx'), 'utf8');
  it('14 satır, sayaç ve ExceptionSampleRow aynen', () => {
    expect(src).toContain('{(ora ? openableFirst(samples) : samples).slice(0, 14).map((s, i) => (');
    expect(src).toContain('<ExceptionSampleRow key={i} s={s} isEv={!!s.traceId && evTraces.includes(s.traceId)} />');
    expect(src).toContain("{Math.min(samples.length, 14)}{samples.length > 14 ? ` / ${samples.length}` : ''}");
    expect(src).toContain('api.exceptionGroupSamples(group.fingerprint, 100)');
  });
  it('"tümü ▸" LinkButton tembel çekmeceyi açar', () => {
    expect(src).toContain("const ExceptionSamplesSheet = lazy(() => import('./ExceptionSamplesSheet'));");
    expect(src).toMatch(/<LinkButton onClick=\{\(\) => \{ setAllMounted\(true\); setAllOpen\(true\); \}\}[^>]*>\{tl\('excAll\.open', lang\)\}<\/LinkButton>/);
  });
});

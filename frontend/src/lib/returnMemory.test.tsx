// @vitest-environment jsdom
// Liste → detay → geri: kaydırma yeri ve son satırlar durur; menüden yeniden açılan liste baştan başlar.
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { act, useEffect, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { createMemoryRouter, Outlet, RouterProvider, useLocation } from 'react-router';
import { useReturnSnapshot, useScrollMemory } from './returnMemory';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | null = null;
/** #content içeriğinin boyu: geç dolan listeyi canlandırır. */
let tall = 5000;
const content = () => document.getElementById('content')!;
const frames = (ms = 60) => act(async () => { await new Promise(r => setTimeout(r, ms)); });

function Shell() {
  useScrollMemory(useLocation().pathname);
  return <main id="main"><Outlet /></main>;
}
function List() {
  const [back, keep] = useReturnSnapshot<string[]>('t');
  const [rows, setRows] = useState<string[] | undefined>(back);
  useEffect(() => { if (!rows) { const h = setTimeout(() => setRows(['a', 'b']), 20); return () => clearTimeout(h); } }, [rows]);
  useEffect(() => { keep(rows); }, [rows, keep]);
  return <div id="content">{rows ? rows.join(',') : 'yükleniyor'}</div>;
}

async function mount() {
  const router = createMemoryRouter([{ element: <Shell />, children: [
    { path: '/list', element: <List /> }, { path: '/detail', element: <div id="content">detay</div> },
  ] }], { initialEntries: ['/list'] });
  root = createRoot(document.body.appendChild(document.createElement('div')));
  await act(async () => { root!.render(<RouterProvider router={router} />); });
  return router;
}
const scrollTo = (y: number) => act(() => { content().scrollTop = y; content().dispatchEvent(new Event('scroll')); });

beforeEach(() => {
  tall = 5000;
  Object.defineProperty(HTMLElement.prototype, 'scrollHeight', { configurable: true, get: () => tall });
  Object.defineProperty(HTMLElement.prototype, 'clientHeight', { configurable: true, get: () => 800 });
});
afterEach(() => {
  act(() => root?.unmount());
  document.body.innerHTML = '';
  delete (HTMLElement.prototype as { scrollHeight?: number }).scrollHeight;
  delete (HTMLElement.prototype as { clientHeight?: number }).clientHeight;
});

describe('returnMemory', () => {
  it('geri dönünce satırlar ilk çizimde, kaydırma yeri aynı', async () => {
    const router = await mount();
    expect(content().textContent).toBe('yükleniyor');
    await frames();
    scrollTo(1200);
    await act(() => router.navigate('/detail'));
    expect(content().scrollTop).toBe(0);
    await act(() => router.navigate(-1));
    expect(content().textContent).toBe('a,b');
    expect(content().scrollTop).toBe(1200);
  });

  it('içerik geç uzarsa beklenir; süzgeç yazımı (replace) yeri kaybettirmez', async () => {
    const router = await mount();
    await frames();
    scrollTo(1500);
    await act(() => router.navigate('/list?q=x', { replace: true }));
    await act(() => router.navigate('/detail'));
    tall = 900;
    await act(() => router.navigate(-1));
    expect(content().scrollTop).toBe(0);
    tall = 5000;
    await frames();
    expect(content().scrollTop).toBe(1500);
  });

  it('kullanıcı araya girerse geri yükleme bırakılır', async () => {
    const router = await mount();
    await frames();
    scrollTo(1500);
    await act(() => router.navigate('/detail'));
    tall = 900;
    await act(() => router.navigate(-1));
    window.dispatchEvent(new Event('wheel'));
    tall = 5000;
    await frames();
    expect(content().scrollTop).toBe(0);
  });

  it('menüden yeniden açılan liste baştan başlar', async () => {
    const router = await mount();
    await frames();
    scrollTo(700);
    await act(() => router.navigate('/detail'));
    await act(() => router.navigate('/list'));
    expect(content().scrollTop).toBe(0);
    expect(content().textContent).toBe('yükleniyor');
  });
});

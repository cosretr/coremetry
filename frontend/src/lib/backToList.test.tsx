// @vitest-environment jsdom
// backToList — listeden açılan detay bir adım geri döner; başka yerden açılan
// detay parametreyi siler. Gerçek BrowserRouter ile (geçmiş sırası orada).
import { describe, it, expect, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter, Link, Route, Routes, useNavigate, useSearchParams } from 'react-router';
import { FROM_LIST, readListSteps, useBackToList } from './backToList';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let back: () => void = () => {};
let setSp: ReturnType<typeof useSearchParams>[1];
let go: ReturnType<typeof useNavigate>;
function Page() {
  const [sp, set] = useSearchParams();
  setSp = set;
  go = useNavigate();
  back = useBackToList(sp.get('id'), () => set(p => { const n = new URLSearchParams(p); n.delete('id'); return n; }, { replace: true }));
  return <Link id="open" to="?q=1&id=a" state={FROM_LIST}>a</Link>;
}
let host: HTMLDivElement; let root: Root;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
const idx = () => (window.history.state as { idx: number }).idx;
const url = () => window.location.pathname + window.location.search;
async function mount(at: string) {
  window.history.replaceState(null, '', at);
  host = document.body.appendChild(document.createElement('div'));
  root = createRoot(host);
  act(() => root.render(
    <BrowserRouter useTransitions={false}><Routes><Route path="/list" element={<Page />} /><Route path="/other" element={<Other />} /></Routes></BrowserRouter>));
  await settle();
}
function Other() { go = useNavigate(); return null; }
const open = async () => { act(() => { document.getElementById('open')!.click(); }); await settle(); };

beforeEach(() => { document.body.innerHTML = ''; });
afterEach(() => { act(() => root.unmount()); });

describe('useBackToList', () => {
  it('listeden açılan: yeni adım; geri aynı liste kaydına döner, çift kayıt yok', async () => {
    await mount('/list?q=1');
    const at = idx();
    await open();
    expect([url(), idx()]).toEqual(['/list?q=1&id=a', at + 1]);
    act(() => back()); await settle();
    expect([url(), idx()]).toEqual(['/list?q=1', at]);
  });
  it('detay içindeki replace durumu düşürse de, art arda iki Esc tek adım gider', async () => {
    await mount('/list?q=1');
    const at = idx();
    await open();
    act(() => setSp(p => { p.set('tab', 'x'); return p; }, { replace: true })); await settle();
    act(() => { back(); back(); }); await settle();
    expect([url(), idx()]).toEqual(['/list?q=1', at]);
  });
  it('detayda açılan yeni adım da sayılır; başka sayfadan Geri gelince de bilinir', async () => {
    await mount('/list?q=1');
    const at = idx();
    await open();
    act(() => setSp(p => { p.set('ns', 'x'); return p; })); await settle();
    act(() => { void go('/other'); }); await settle();
    act(() => { void go(-1); }); await settle();
    expect(url()).toBe('/list?q=1&id=a&ns=x');
    act(() => back()); await settle();
    expect([url(), idx()]).toEqual(['/list?q=1', at]);
  });
  it('paylaşılan bağlantı: parametre silinir, geçmişte geri gidilmez', async () => {
    await mount('/list?q=1&id=a');
    const at = idx();
    act(() => back()); await settle();
    expect([url(), idx()]).toEqual(['/list?q=1', at]);
  });
  it('durum okuma: yalnız pozitif tam sayı', () => {
    expect([null, {}, { listSteps: 0 }, { listSteps: 'x' }, { listSteps: 2 }].map(readListSteps)).toEqual([null, null, null, null, 2]);
  });
});

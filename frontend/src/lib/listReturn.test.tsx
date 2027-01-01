// @vitest-environment jsdom
// Ayrıntı → liste dönüşü (2027-01-02): kırıntı aralığı ve listenin aramasını geri getirir.
import { describe, it, expect, afterEach, beforeEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter, Link, Route, Routes } from 'react-router';
import { backHref, navHref } from './navHref';
import { listBackHref, useListBackHref, useRememberList } from './listReturn';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

describe('backHref', () => {
  it('hazır aralığı da taşır; navHref taşımaz', () => {
    expect(backHref('/databases', '?range=6h&env=prod&x=1')).toBe('/databases?range=6h&env=prod');
    expect(navHref('/databases', '?range=6h')).toBe('/databases');
  });
  it('aralık yoksa adres çıplak kalır', () => { expect(backHref('/databases', '')).toBe('/databases'); });
});

describe('listBackHref', () => {
  const left = { search: '?range=6h&q=object&env=test', next: '/external/host?host=a&range=6h' };
  const call = (search: string, l: typeof left | null = left) => listBackHref('/external', l, '/external/host', search, ['host']);
  it('aynı ayrıntı: arama döner, ayrıntıdaki aralık geçer, ortam ayrıntınınki', () => {
    expect(call('?host=a&range=24h')).toBe('/external?range=24h&q=object');
    expect(call('?host=a')).toBe('/external?range=6h&q=object');
  });
  it('başka ayrıntı ya da kayıt yok: eski arama geri gelmez', () => {
    expect(call('?host=b&range=24h')).toBe('/external?range=24h');
    expect(call('?host=a&range=24h', null)).toBe('/external?range=24h');
  });
});

describe('gezinme', () => {
  let root: Root;
  function List() {
    useRememberList('/external');
    return <><Link id="h" to="/external/host?host=a&range=6h">h</Link><Link id="g" to="/external/group?group=x&range=6h">g</Link></>;
  }
  function Detail({ id }: { id: string }) {
    return <><Link id="back" to={useListBackHref('/external', id)}>geri</Link><Link id="h2" to="/external/host?host=b&range=6h">h2</Link></>;
  }
  const click = (id: string) => act(() => { document.getElementById(id)!.click(); });
  const back = () => document.getElementById('back')!.getAttribute('href');
  beforeEach(() => {
    sessionStorage.clear();
    window.history.replaceState(null, '', '/external?range=6h&q=object');
    const el = document.createElement('div');
    document.body.appendChild(el);
    root = createRoot(el);
    act(() => { root.render(
      <BrowserRouter useTransitions={false}><Routes>
        <Route path="/external" element={<List />} />
        <Route path="/external/host" element={<Detail key="h" id="host" />} />
        <Route path="/external/group" element={<Detail key="g" id="group" />} />
      </Routes></BrowserRouter>); });
  });
  afterEach(() => { act(() => { root.unmount(); }); document.body.innerHTML = ''; });
  it('liste → ayrıntı: kırıntı aramayı taşır', () => {
    click('h');
    expect(back()).toBe('/external?range=6h&q=object');
  });
  it('liste → grup → hedef: arama zincirde kaybolmaz', () => {
    click('g'); click('h2');
    expect(window.location.search).toContain('host=b');
    expect(back()).toBe('/external?range=6h&q=object');
  });
});

// @vitest-environment jsdom
// v0.10.2529 (operatör: "Open in Logs dediğim zaman da Logs sayfasında o pod'a göre filtreli açsın";
// "Logs page, Traces page gelsin; diğer tab'lara gerek yok") — başlıkta Logs / Traces SAYFASI
// düğmeleri (gerçek <a href>, varlığa süzülü, sayfa aralığıyla); başlıktan sekmeye geçiş yok.
import { afterEach, describe, expect, it } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { entityLogsHref, podTracesHref } from './headLinks';
import { Header, type HeadInfo } from './frame';
import { trioNavFrom } from './nav';
import { tracesLink } from '@/pages/endpoints/links';
import type { TimeRange } from '@/lib/types';

const R: TimeRange = { preset: '1h' } as TimeRange;
const qs = (href: string) => new URLSearchParams(href.split('?')[1]);

describe('başlık bağlantıları (saf)', () => {
  it('pod Logs: /logs, pod alanına tam eşleşme pili, aralık; seviye süzgeci yok', () => {
    const h = entityLogsHref({ window: R, service: 'svc-alpha', cluster: 'c-test', env: 'env-a', pod: 'pod-alpha-7f9c' });
    expect(h.startsWith('/logs?')).toBe(true);
    const q = qs(h);
    expect(q.get('service')).toBe('svc-alpha');
    expect(q.get('cluster')).toBe('c-test');
    expect(q.get('env')).toBe('env-a');
    expect(q.get('range')).toBe('1h');
    expect(q.get('severity')).toBeNull();
    expect(q.get('lv')).toBeNull();
    expect(q.get('filters')).toContain('kubernetes.pod_name');
    expect(q.get('filters')).toContain('pod-alpha-7f9c');
  });
  it('servis Logs: pod çipi yokken pil yok, servis + aralık', () => {
    const q = qs(entityLogsHref({ window: R, service: 'svc-alpha' }));
    expect([q.get('service'), q.get('range'), q.get('filters')]).toEqual(['svc-alpha', '1h', null]);
  });
  it('pod Traces: /traces, k8s.pod.name tam eşleşme, aralık', () => {
    const h = podTracesHref({ window: R, service: 'svc-alpha', cluster: 'c-test', pod: 'pod-alpha-7f9c' });
    expect(h.startsWith('/traces?')).toBe(true);
    const q = qs(h);
    expect(JSON.parse(q.get('filters')!)).toEqual([{ k: 'k8s.pod.name', op: '=', v: ['pod-alpha-7f9c'] }]);
    expect([q.get('service'), q.get('cluster'), q.get('range')]).toEqual(['svc-alpha', 'c-test', '1h']);
  });
  it('endpoint Traces: endpoint kimliğiyle süzülü /traces (önceki "Traces page" aynen)', () => {
    const h = tracesLink({ service: 'svc-alpha', path: '/v1/items' }, R, 'env-a', 'c-test');
    expect(h.startsWith('/traces?')).toBe(true);
    expect(qs(h).get('filters')).toContain('/v1/items');
    expect(qs(h).get('range')).toBe('1h');
  });
});

let host: HTMLDivElement | null = null;
let root: Root | null = null;
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; });

function mount(head: HeadInfo): HTMLElement {
  const nav = trioNavFrom('pod', new URLSearchParams('cluster=c-test&namespace=ns-test&pod=pod-alpha-7f9c'), () => {})!;
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(<MemoryRouter><Header nav={nav} head={head} env="" /></MemoryRouter>); });
  return host;
}
const base: HeadInfo = { name: 'pod-alpha-7f9c', kpis: [], stack: [], health: { state: 'none', problems: [] } as unknown as HeadInfo['health'] };

describe('başlık eylemleri', () => {
  it('Logs / Traces düğmeleri gerçek bağlantı; başlıkta sekmeye geçen bağlantı yok; tek geri bağlantısı düz bağlantı', () => {
    const h = mount({ ...base, logsHref: '/logs?x=1', tracesHref: '/traces?y=1', extraLinks: [{ label: '← svc-alpha · Pods', href: '/service?name=svc-alpha&tab=pods' }] });
    expect(h.querySelector('a[data-head="logs"]')?.getAttribute('href')).toBe('/logs?x=1');
    expect(h.querySelector('a[data-head="traces"]')?.getAttribute('href')).toBe('/traces?y=1');
    const hrefs = [...h.querySelectorAll('header a')].map(a => a.getAttribute('href') ?? '');
    expect(hrefs).toContain('/service?name=svc-alpha&tab=pods');
    expect(hrefs.filter(x => x.startsWith('/pod?'))).toEqual([]);
    expect(h.textContent).not.toContain('Open in');
  });
  it('ikiden fazla sayfa bağlantısı tek menüde', () => {
    const links = ['a', 'b', 'c'].map(x => ({ label: `L-${x}`, href: `/x/${x}` }));
    const h = mount({ ...base, extraLinks: links });
    expect(h.textContent).toContain('Open in');
    expect(h.textContent).not.toContain('L-a');
  });
});

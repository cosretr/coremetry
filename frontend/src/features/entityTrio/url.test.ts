import { describe, it, expect } from 'vitest';
import { writeUrlParams } from '@/lib/urlParams';
import { TRIO_SPECS, readTrio } from './url';
import { epId, idFromSearch, podId, tabFromUrl, tabToUrl, TABS_BY_KIND, trioHref, type Kind, type TrioState } from './model';
import { trioNavFrom } from './nav';
import { endpointDetailHref } from '@/pages/endpoints/endpointParam';
import { podDetailPath } from '@/pages/service/podDetailPath';
import { serviceHref } from '@/lib/serviceHref';

const EP = epId({ service: 'svc-a', method: 'GET', path: '/v1/a,b|c' });
const POD = podId({ cluster: 'c-1', namespace: 'ns', pod: 'p-1' });
const noop = () => {};
const sp = (href: string) => new URLSearchParams(href.split('?')[1] ?? '');

describe('entityTrio URL codec (lib/urlSchema)', () => {
  it('kapsam + iz yolu + an + sekme gidiş-dönüş (writeUrlParams → readTrio)', () => {
    const v = {
      scope: [{ kind: 'service' as const, id: 'svc-a' }, { kind: 'endpoint' as const, id: EP }],
      trail: [{ kind: 'service' as const, id: 'svc-a', scope: [] }, { kind: 'endpoint' as const, id: EP, scope: [{ kind: 'service' as const, id: 'svc-a' }] }],
      tab: 'log' as const, t: 1795846000, panel: `trace:abc123`, open: 'svc-a', c: 'api', lv: 'warn' as const, f: 'all' as const, src: 'span' as const,
    };
    const q = writeUrlParams(new URLSearchParams('range=1h&foreign=1'), TRIO_SPECS.pod, v);
    expect(q.get('foreign')).toBe('1');
    expect(q.get('tab')).toBe('logs');
    expect(readTrio('pod', q)).toEqual(v);
  });
  it('trioHref çıktısı aynı codec ile okunur', () => {
    const st: TrioState = { kind: 'pod', id: POD, scope: [{ kind: 'endpoint', id: EP }], trail: [{ kind: 'endpoint', id: EP, scope: [] }],
      tab: 'metrik', t: 1795846001, panel: 'info', open: '', c: '', lv: '', f: '', src: '' };
    const q = readTrio('pod', sp(trioHref(st)));
    expect(q.scope).toEqual(st.scope);
    expect(q.trail).toEqual(st.trail);
    expect(q.tab).toBe('metrik');
    expect(q.t).toBe(1795846001);
    expect(q.panel).toBe('info');
  });
  it('varsayılanlar adrese yazılmaz; bozuk değer varsayılana düşer', () => {
    const q = writeUrlParams(new URLSearchParams(), TRIO_SPECS.service, { scope: [], trail: [], tab: 'genel', t: null, panel: '', lv: '', f: '' });
    expect(q.toString()).toBe('');
    const bad = readTrio('service', new URLSearchParams('tab=hack&t=-5&lv=debug&f=x&panel=evil'));
    expect(bad).toMatchObject({ tab: 'genel', t: null, lv: '', f: '', panel: '' });
  });
});

describe('ortak adres: klasik bağlantılar yeni görünümde aynı varlığı / sekmeyi açar', () => {
  it('her sekme anahtarı gidiş-dönüş; servis sekmeleri klasik Service.tsx anahtarlarıyla', () => {
    for (const kind of ['service', 'endpoint', 'pod'] as Kind[]) {
      for (const tab of TABS_BY_KIND[kind]) expect(tabFromUrl(kind, tabToUrl(kind, tab))).toBe(tab);
    }
    const classic: Record<string, string> = { operations: 'operasyon', details: 'metrik', metrics: 'metrik', logs: 'log', topology: 'topoloji', infra: 'altyapi', pods: 'altyapi', gitops: 'gitops', http: 'http', messaging: 'mesaj' };
    for (const [url, tab] of Object.entries(classic)) expect(tabFromUrl('service', url)).toBe(tab);
    // Yeni görünümün yazdığı anahtar klasik sayfanın tanıdığı anahtar (tersi de).
    expect(tabToUrl('service', 'operasyon')).toBe('operations');
    expect(tabToUrl('service', 'metrik')).toBe('details');
    expect(tabFromUrl('service', 'traces')).toBe('genel'); // klasik: /traces'e yönlenir (ServicePage aynı yönlendirmeyi yapar)
  });
  it('gelen derin bağlantılar: serviceHref / endpointDetailHref / podDetailPath çıktısı kimliğe çözülür', () => {
    const svc = trioNavFrom('service', sp(serviceHref('svc-a', { tab: 'operations' })), noop);
    expect(svc?.state).toMatchObject({ kind: 'service', id: 'svc-a', tab: 'operasyon' });
    expect(idFromSearch('service', new URLSearchParams('service=svc-a'))).toBe('svc-a'); // elle yazılmış ?service=
    const ep = trioNavFrom('endpoint', sp(endpointDetailHref({ service: 'svc-a', path: '/v1/a,b|c', sig: false, method: 'GET' }, { range: '1h', env: 'prod', cluster: 'c-1' })), noop);
    expect(ep?.state.id).toBe(EP);
    expect(ep?.keep).toMatchObject({ range: '1h', env: 'prod' });
    const rpc = trioNavFrom('endpoint', sp(endpointDetailHref({ service: 'svc-a', path: 'Orders/Get', sig: false }, { entry: 'rpc' })), noop);
    expect(rpc?.state.id).toBe(epId({ service: 'svc-a', method: '', path: 'Orders/Get', entry: 'rpc' }));
    const pod = trioNavFrom('pod', sp(podDetailPath({ pod: 'p-1', cluster: 'c-1', namespace: 'ns', service: 'svc-a', from: 'infra' })), noop);
    expect(pod?.state.id).toBe(POD);
    // Çizilemeyen adres → null (kapı klasik sayfayı çizer): şekil kipi, namespace'siz pod.
    expect(trioNavFrom('endpoint', new URLSearchParams('service=svc-a&path=/v1/:id&sig=1'), noop)).toBeNull();
    expect(trioNavFrom('pod', new URLSearchParams('pod=p-1&cluster=c-1'), noop)).toBeNull();
  });
  it('durum yaması yabancı parametreleri korur (cluster, compare, lat, at, hc, op)', () => {
    const nav = trioNavFrom('endpoint', new URLSearchParams('service=svc-a&path=/v1/x&method=GET&cluster=c-1&compare=1&lat=p95&range=6h'), noop)!;
    const q = sp(nav.href({ tab: 'trace' }));
    expect(q.get('tab')).toBe('traces');
    expect([q.get('cluster'), q.get('compare'), q.get('lat'), q.get('range'), q.get('method')]).toEqual(['c-1', '1', 'p95', '6h', 'GET']);
    expect(nav.href({ tab: 'trace' }).startsWith('/endpoint?')).toBe(true);
  });
  it('geçişler klasik rotalara: pod → servis, servis → endpoint, endpoint → pod', () => {
    const pod = trioNavFrom('pod', new URLSearchParams('cluster=c-1&namespace=ns&pod=p-1&range=1h&env=prod'), noop)!;
    const toSvc = pod.hopHref('service', 'svc-a');
    expect(toSvc.startsWith('/service?')).toBe(true);
    expect(sp(toSvc).get('name')).toBe('svc-a');
    expect([sp(toSvc).get('range'), sp(toSvc).get('env')]).toEqual(['1h', 'prod']);
    expect(readTrio('service', sp(toSvc)).scope).toEqual([{ kind: 'pod', id: POD }]); // geldiği pod kapsam çipi
    const svc = trioNavFrom('service', new URLSearchParams('name=svc-a'), noop)!;
    const toEp = svc.hopHref('endpoint', EP);
    expect(toEp.startsWith('/endpoint?')).toBe(true);
    expect([sp(toEp).get('service'), sp(toEp).get('path'), sp(toEp).get('method')]).toEqual(['svc-a', '/v1/a,b|c', 'GET']);
    const ep = trioNavFrom('endpoint', sp(toEp), noop)!;
    const toPod = ep.hopHref('pod', POD);
    expect(toPod.startsWith('/pod?')).toBe(true);
    expect([sp(toPod).get('cluster'), sp(toPod).get('namespace'), sp(toPod).get('pod')]).toEqual(['c-1', 'ns', 'p-1']);
  });
});

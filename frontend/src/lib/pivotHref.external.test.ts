import { describe, it, expect } from 'vitest';
import { externalTracesHref, externalExploreLinks, externalGatewayNeedle, externalPathNeedle } from './pivotHref';
import { decodeFilterGroup, decodeFilters } from './urlState';

// v0.10.2671 (External audit Dilim 4) — çekmecenin F11 "Explore'da aç"
// linki yalnız `peer.service = <host>` süzüyordu; server.address ile adlanan
// hostta (çoğu SDK) boş liste dönüyordu. Trace pivotu artık host kimliğinin
// üç özniteliğini OR grubunda sorar, Explore iki AND-only link verir; geçit
// düğümü (`<Svc>@<ip>:<port>`) url.full önekinden tanınır.
const W = { preset: '1h' };

describe('externalTracesHref', () => {
  it('düz host: kind=client + üç özniteliğin OR grubu, rootOnly=false, pencere taşınır', () => {
    const { href, pathScoped } = externalTracesHref({ window: W, host: 'api.vendor.test' });
    const sp = new URLSearchParams(href.split('?')[1]);
    expect(href.startsWith('/traces?')).toBe(true);
    expect(sp.get('rootOnly')).toBe('false');
    expect(sp.get('range')).toBe('1h');
    const g = decodeFilterGroup(sp.get('filterGroup'))!;
    expect(g.filters).toEqual([{ k: 'kind', op: '=', v: ['client'] }]);
    expect(g.groups?.[0].join).toBe('OR');
    expect(g.groups?.[0].filters.map(f => f.k)).toEqual(['peer.service', 'server.address', 'net.peer.name']);
    expect(pathScoped).toBe(false);
  });

  it('yol: literal önek url.full LIKE olur; servis, hata ve env pivotta', () => {
    const { href, pathScoped } = externalTracesHref({
      window: W, host: 'api.vendor.test', path: '/v1/orders/{id}', service: 'checkout', hasError: true, env: 'prod',
    });
    const sp = new URLSearchParams(href.split('?')[1]);
    const g = decodeFilterGroup(sp.get('filterGroup'))!;
    expect(g.filters).toContainEqual({ k: 'url.full', op: 'LIKE', v: ['/v1/orders/'] });
    expect(sp.get('service')).toBe('checkout');
    expect(sp.get('hasError')).toBe('true');
    expect(sp.get('env')).toBe('prod');
    expect(pathScoped).toBe(true);
  });

  it('geçit düğümü: OR grubu yok, url.full önek süzgeci (düz filters)', () => {
    const { href } = externalTracesHref({ window: W, host: 'OrderSvc@10.0.0.5:8443' });
    const sp = new URLSearchParams(href.split('?')[1]);
    expect(sp.get('filterGroup')).toBeNull();
    expect(decodeFilters(sp.get('filters'))).toEqual([
      { k: 'kind', op: '=', v: ['client'] },
      { k: 'url.full', op: 'LIKE', v: ['/10.0.0.5_8443/OrderSvc'] },
    ]);
  });
});

describe('externalExploreLinks', () => {
  it('düz host: yalnız server.address (F11; peer.service kullanılmıyor)', () => {
    const links = externalExploreLinks('api.vendor.test', W);
    expect(links.map(l => l.label)).toEqual(['server.address']); // 2026-12-20: peer.service kullanılmıyor
    const dsl = new URLSearchParams(links[0].href.split('?')[1]);
    expect(dsl.get('dsl')).toBe('kind = client\nserver.address = "api.vendor.test"');
    expect(dsl.get('mode')).toBe('advanced');
    expect(dsl.get('result')).toBe('traces');
    expect(dsl.get('range')).toBe('1h');
  });
  it('geçit: tek url.full linki; tırnak kaçışı', () => {
    expect(externalExploreLinks('Svc@h:1', W).map(l => l.key)).toEqual(['url']);
    const l = externalExploreLinks('a"b', W)[0];
    expect(new URLSearchParams(l.href.split('?')[1]).get('dsl')).toBe('kind = client\nserver.address = "a\\"b"');
  });
});

describe('yardımcılar', () => {
  it.each([
    ['Svc@10.1.2.3:80', '/10.1.2.3_80/Svc'],
    ['api.vendor.test', null],
    ['a@b', null],
  ])('externalGatewayNeedle(%s)', (h, want) => expect(externalGatewayNeedle(h)).toBe(want));
  it.each([
    ['/v1/a/{id}', '/v1/a/'],
    ['/v1/b', '/v1/b'],
    ['/a/b/c/d/…', '/a/b/c/d'],
    ['/{id}', ''],
    ['/', ''],
    ['', ''],
  ])('externalPathNeedle(%s)', (p, want) => expect(externalPathNeedle(p)).toBe(want));
});

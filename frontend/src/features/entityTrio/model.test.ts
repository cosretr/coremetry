import { describe, it, expect } from 'vitest';
import {
  crumbTarget, decodeScope, decodeTrail, effectiveScope, encodeScope, encodeTrail, epId, hop, MAX_TRAIL,
  parseEpId, parsePodId, podId, TABS_BY_KIND, trioHref, type TrioState,
} from './model';

const EP = epId({ service: 'svc-a', method: 'post', path: '/v1/orders/{id},x|y~z%' });
const POD = podId({ cluster: 'c-1', namespace: 'ns-a', pod: 'svc-a-7d9c-x2k8p' });
const base = (p: Partial<TrioState>): TrioState => ({
  kind: 'service', id: 'svc-a', scope: [], trail: [], tab: 'genel', t: null, panel: '', open: '', c: '', lv: '', f: '', src: '', ...p,
});

describe('entityTrio kimlikleri', () => {
  it('endpoint ve pod kimliği gidiş-dönüş', () => {
    expect(parseEpId(EP)).toEqual({ service: 'svc-a', method: 'POST', path: '/v1/orders/{id},x|y~z%' });
    expect(parseEpId(epId({ service: 's', method: '', path: '/p' }))).toEqual({ service: 's', method: '', path: '/p' });
    expect(parsePodId(POD)).toEqual({ cluster: 'c-1', namespace: 'ns-a', pod: 'svc-a-7d9c-x2k8p' });
    expect(parsePodId('c-1//p')).toEqual({ cluster: 'c-1', namespace: '', pod: 'p' });
    expect(parsePodId('nope')).toBeNull();
  });
});

describe('kapsam taşıma kuralı (hop) — tablo', () => {
  const cases: { name: string; from: TrioState; to: [TrioState['kind'], string]; scope: string[]; trail: string[] }[] = [
    { name: 'servis → endpoint: servis çip olur', from: base({}), to: ['endpoint', EP], scope: ['service:svc-a'], trail: ['service:svc-a'] },
    { name: 'endpoint → pod: endpoint çip olur, servis çipi kalır', from: base({ kind: 'endpoint', id: EP, scope: [{ kind: 'service', id: 'svc-a' }] }),
      to: ['pod', POD], scope: ['service:svc-a', `endpoint:${EP}`], trail: ['endpoint:' + EP] },
    { name: 'endpoint (servis kimlikte, kapsamda değil) → pod: servis + endpoint çip olur', from: base({ kind: 'endpoint', id: EP }),
      to: ['pod', POD], scope: ['service:svc-a', `endpoint:${EP}`], trail: ['endpoint:' + EP] },
    { name: 'endpoint → servis: endpoint çip olur, servis çipi eklenmez', from: base({ kind: 'endpoint', id: EP }),
      to: ['service', 'svc-a'], scope: [`endpoint:${EP}`], trail: ['endpoint:' + EP] },
    { name: 'pod → servis: hedef türdeki servis çipi düşer, pod çip olur', from: base({ kind: 'pod', id: POD, scope: [{ kind: 'service', id: 'svc-a' }, { kind: 'endpoint', id: EP }] }),
      to: ['service', 'svc-a'], scope: [`endpoint:${EP}`, `pod:${POD}`], trail: ['pod:' + POD] },
    { name: 'pod → kardeş pod: aynı tür, kendisi çip OLMAZ', from: base({ kind: 'pod', id: POD, scope: [{ kind: 'service', id: 'svc-a' }] }),
      to: ['pod', 'c-1/ns-a/other'], scope: ['service:svc-a'], trail: ['pod:' + POD] },
  ];
  for (const c of cases) {
    it(c.name, () => {
      const next = hop(c.from, c.to[0], c.to[1]);
      expect(next.kind).toBe(c.to[0]);
      expect(next.scope.map(r => `${r.kind}:${r.id}`)).toEqual(c.scope);
      expect(next.trail.map(r => `${r.kind}:${r.id}`)).toEqual(c.trail);
      expect(next.tab).toBe('genel');
    });
  }
  it('sabitlenen an taşınır, panel kapanır; aynı varlığa geçiş yalnız paneli kapatır', () => {
    const cur = base({ t: 1795846000, panel: 'info', tab: 'metrik' });
    expect(hop(cur, 'endpoint', EP).t).toBe(1795846000);
    expect(hop(cur, 'endpoint', EP).panel).toBe('');
    const same = hop(cur, 'service', 'svc-a');
    expect(same.tab).toBe('metrik');
    expect(same.panel).toBe('');
    expect(same.trail).toEqual([]);
  });
  it('iz yolu en çok 6 adım; kırıntıya dönüş o adımın kapsamını geri getirir', () => {
    let s = base({});
    for (let i = 0; i < 9; i++) s = hop(s, i % 2 ? 'service' : 'pod', i % 2 ? `svc-${i}` : `c/ns/p-${i}`);
    expect(s.trail).toHaveLength(MAX_TRAIL);
    const back = crumbTarget(s, 2);
    expect(back.kind).toBe(s.trail[2].kind);
    expect(back.scope).toEqual(s.trail[2].scope);
    expect(back.trail).toHaveLength(2);
  });
  it('sayfaya göre geçerli kapsam: endpoint sayfasında servis çipi kimlikte; başka servisin endpointi düşer', () => {
    expect(effectiveScope('endpoint', EP, [{ kind: 'service', id: 'svc-a' }, { kind: 'pod', id: POD }])).toEqual([{ kind: 'pod', id: POD }]);
    expect(effectiveScope('service', 'svc-a', [{ kind: 'endpoint', id: epId({ service: 'svc-b', method: 'GET', path: '/' }) }])).toEqual([]);
    expect(effectiveScope('service', 'svc-a', [{ kind: 'service', id: 'svc-a' }])).toEqual([]);
  });
});

describe('kapsam / iz yolu metin kodlaması', () => {
  it('ayırıcı içeren kimlikler gidiş-dönüş', () => {
    const scope = [{ kind: 'pod' as const, id: POD }, { kind: 'endpoint' as const, id: EP }, { kind: 'service' as const, id: 'svc-a' }];
    const enc = encodeScope(scope);
    expect(decodeScope(enc).map(r => r.kind)).toEqual(['service', 'endpoint', 'pod']);
    expect(decodeScope(enc).find(r => r.kind === 'endpoint')?.id).toBe(EP);
    const trail = [{ kind: 'service' as const, id: 'svc-a', scope: [] }, { kind: 'endpoint' as const, id: EP, scope: [{ kind: 'service' as const, id: 'svc-a' }] }];
    expect(decodeTrail(encodeTrail(trail))).toEqual(trail);
  });
  it('bozuk öğe düşer, sayfa kırılmaz', () => {
    expect(decodeScope('svc:ok,zzz:bad,pod:no-slash,ep:%E0%A4%A')).toEqual([{ kind: 'service', id: 'ok' }]);
    expect(decodeTrail('x:1|s:ok')).toEqual([{ kind: 'service', id: 'ok', scope: [] }]);
  });
  it('trioHref: yol + sorgu; range/env taşınır', () => {
    const h = trioHref(base({ kind: 'pod', id: POD, tab: 'log', t: 1795846000 }), { range: '1h', env: 'prod' });
    expect(h.startsWith('/pod?')).toBe(true);
    const q = new URLSearchParams(h.split('?')[1]);
    // Kimlik klasik parametrelerle, sekme klasik anahtarla (ortak adres).
    expect([q.get('cluster'), q.get('namespace'), q.get('pod')]).toEqual(['c-1', 'ns-a', 'svc-a-7d9c-x2k8p']);
    expect(q.get('tab')).toBe('logs');
    expect(q.get('t')).toBe('1795846000');
    expect(q.get('range')).toBe('1h');
    expect(q.get('env')).toBe('prod');
  });
});

describe('endpoint kimliği — klasik kaynak niteleyicileri', () => {
  it('RPC girişi ve gRPC ailesi kimlikte taşınır (gidiş-dönüş)', () => {
    for (const k of [
      { service: 's', method: '', path: 'Svc.Get', entry: 'rpc' as const },
      { service: 's', method: '', path: 'Get', family: 'grpc' as const },
      { service: 's', method: 'pkg.Svc', path: 'Get', family: 'grpc' as const },
      { service: 's', method: 'GET', path: '/a b' },
    ]) expect(parseEpId(epId(k))).toEqual(k);
  });
});

describe('TABS_BY_KIND', () => {
  it('servis: Trace sekmesi yok, sıra operatörün listesi; endpoint / pod Trace sekmesini korur', () => {
    expect(TABS_BY_KIND.service).toEqual(['genel', 'operasyon', 'metrik', 'log', 'iliski', 'topoloji', 'backtrace', 'altyapi', 'gitops', 'http', 'mesaj', 'problem', 'sunucu']); // v0.10.2721 — Sunucu yalnız sunucu servisinde görünür (hiddenTabs)
    expect(TABS_BY_KIND.endpoint).toContain('trace');
    expect(TABS_BY_KIND.pod).toContain('trace');
  });
});

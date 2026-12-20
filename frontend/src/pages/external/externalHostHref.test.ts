// externalHostHref — 2026-12-20 (dış host tam sayfası). Adres üreticisi,
// eski çekmece yönlendirmesi, trend → seri dönüşümü ve entity modelinin
// her giriş noktasının (EntityTarget, kayıt, topoloji düğümü) aynı sayfaya
// indiği pinlenir.
import { describe, it, expect } from 'vitest';
import {
  externalHostHref, externalDrawerRedirect, externalTrendSeries, externalHostFromEntityId, externalEntityId,
  EXTERNAL_BUCKET_SEC,
} from './externalHostHref';
import { entityTargetHref, entityTargetKind, entityTargetName } from '@/lib/entityKinds';
import { entityHref } from '@/lib/entityHref';
import { nodeDetailHref } from '@/components/topology/nodeDetailHref';
import type { GraphNode } from '@/lib/types';

const HOST = 'api.example.test';

describe('externalHostHref', () => {
  it('host + pencere + env taşır; boşlar yazılmaz', () => {
    expect(externalHostHref(HOST)).toBe('/external/host?host=api.example.test');
    expect(externalHostHref(HOST, { range: '1h', env: 'prod' })).toBe('/external/host?host=api.example.test&range=1h&env=prod');
    expect(externalHostHref(HOST, { range: null, env: '' })).toBe('/external/host?host=api.example.test');
  });

  it('host adı kodlanır (":" "/" taşıyabilir)', () => {
    const href = externalHostHref('svc.example.test:8443/v1');
    expect(new URLSearchParams(href.split('?')[1]).get('host')).toBe('svc.example.test:8443/v1');
  });

  it('entity kimliği ext:<host> gidiş-dönüş', () => {
    expect(externalEntityId(HOST)).toBe('ext:api.example.test');
    expect(externalHostFromEntityId('ext:api.example.test')).toBe(HOST);
    expect(externalHostFromEntityId('ext:')).toBeNull();
    expect(externalHostFromEntityId('svc:api')).toBeNull();
  });
});

describe('externalDrawerRedirect — eski /external?host= bağlantıları', () => {
  it('host varsa sorgu dizesi AYNEN yeni sayfaya', () => {
    expect(externalDrawerRedirect('?host=api.example.test&range=1h&env=prod'))
      .toBe('/external/host?host=api.example.test&range=1h&env=prod');
  });
  it('host yoksa / boşsa yönlendirme yok (liste kalır)', () => {
    expect(externalDrawerRedirect('?range=1h')).toBeNull();
    expect(externalDrawerRedirect('?host=&range=1h')).toBeNull();
    expect(externalDrawerRedirect('')).toBeNull();
  });
});

describe('externalTrendSeries', () => {
  it('kova ortası ns, çağrı → req/s, hata → % (çağrısız kova değer almaz), p99 ms', () => {
    const s = externalTrendSeries([
      { bucket: 1_700_000_300, calls: 0, errors: 0, avgMs: 0, p99Ms: 0 },
      { bucket: 1_700_000_000, calls: 600, errors: 30, avgMs: 20, p99Ms: 120 },
    ]);
    expect(s.calls[0].points).toEqual([
      { time: (1_700_000_000 + EXTERNAL_BUCKET_SEC / 2) * 1e9, value: 2 },
      { time: (1_700_000_300 + EXTERNAL_BUCKET_SEC / 2) * 1e9, value: 0 },
    ]);
    expect(s.errors[0].points).toEqual([{ time: (1_700_000_000 + EXTERNAL_BUCKET_SEC / 2) * 1e9, value: 5 }]);
    expect(s.p99[0].points.map(p => p.value)).toEqual([120, 0]);
  });
  it('trend yok → boş seriler (grafik boş durumu söyler)', () => {
    expect(externalTrendSeries(undefined)).toEqual({ calls: [], errors: [], p99: [] });
    expect(externalTrendSeries([])).toEqual({ calls: [], errors: [], p99: [] });
  });
});

describe('entity modeli → dış host sayfası', () => {
  it('EntityTarget external', () => {
    const t = { kind: 'external' as const, host: HOST, opts: { range: '1h' } };
    expect(entityTargetHref(t)).toBe('/external/host?host=api.example.test&range=1h');
    expect(entityTargetKind(t)).toBe('external');
    expect(entityTargetName(t)).toBe(HOST);
  });

  it('entity kaydı ext:<host> (ilişki listeleri, /entity sayfası) yeni sayfaya', () => {
    const href = entityHref({ type: 'external', id: 'ext:api.example.test', name: HOST, clusterId: '' }, { range: '6h' });
    expect(href).toBe('/external/host?host=api.example.test&range=6h');
  });

  it('topoloji dış düğümü (servis Relations / odaklı komşuluk / CoSRE topoloji kartı) yeni sayfaya', () => {
    const node = { id: 'ext:api.example.test', name: HOST, kind: 'external', rate: 0 } as unknown as GraphNode;
    expect(nodeDetailHref(node, { range: '1h', env: 'prod' })).toBe('/external/host?host=api.example.test&range=1h&env=prod');
  });

  it('adsız dış düğüm ve internal düğüm hâlâ link çizmez', () => {
    expect(nodeDetailHref({ id: 'ext:', name: ' ', kind: 'external', rate: 0 } as unknown as GraphNode)).toBeNull();
    expect(nodeDetailHref({ id: 'x', name: 'x', kind: 'internal', rate: 0 } as unknown as GraphNode)).toBeNull();
  });
});

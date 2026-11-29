import { describe, it, expect } from 'vitest';
import { pickRedSrc, podMatcher } from './data';
import { RED_FAMILIES } from '@/lib/redFamily';
import { serverSel } from '@/lib/httpMetrics';

// Endpoint "No RED metric in VM" kök nedeni (2026-11-28): yeni görünüm her
// endpoint'i VM'den okuyordu; klasik sayfa RPC girişinde, aile kaynağı
// örneklenmiş span olan serviste ve metrik boş döndüğünde span'e düşer.
describe('pickRedSrc — klasik kaynak seçimi (tablo)', () => {
  const known = (source: string) => ({ state: 'known' as const, source: source as never });
  const cases: [string, Parameters<typeof pickRedSrc>[0], string, string][] = [
    ['RPC girişi her zaman span', { entry: 'rpc', forced: 'metric', fam: known('http'), metricEmpty: false }, 'span', 'rpc'],
    ['?src= zorlar', { forced: 'span', fam: known('http'), metricEmpty: false }, 'span', 'forced'],
    ['aile çözülmeden karar yok', { forced: '', fam: { state: 'pending', source: undefined }, metricEmpty: null }, 'pending', 'family-pending'],
    ['aile kaynağı spans → span', { forced: '', fam: known('spans'), metricEmpty: null }, 'span', 'family-spans'],
    ['aile bilinmiyor → span', { forced: '', fam: { state: 'unknown', source: undefined }, metricEmpty: null }, 'span', 'family-spans'],
    ['metrik boş → span', { forced: '', fam: known('http'), metricEmpty: true }, 'span', 'metric-empty'],
    ['metrik var → metrik', { forced: '', fam: known('http'), metricEmpty: false }, 'metric', 'metric'],
    ['metrik sonucu beklenirken metrik', { forced: '', fam: known('grpc'), metricEmpty: null }, 'metric', 'metric'],
    // Pod sayfası (2026-11-28): kapsam metrikte kurulamazsa zorlama bile span (süzgeçsiz sorgu servis geneli olurdu).
    ['pod: ailede pod etiketi yok → span', { forced: '', fam: known('spanmetrics'), metricEmpty: null, noScope: 'no-pod-label' }, 'span', 'no-pod-label'],
    ['pod: ?src=metric de pod etiketi olmadan span', { forced: 'metric', fam: known('http'), metricEmpty: false, noScope: 'no-pod-label' }, 'span', 'no-pod-label'],
    ["pod: tek servis yok → span", { forced: '', fam: { state: 'pending', source: undefined }, metricEmpty: null, noScope: 'pod-svc' }, 'span', 'pod-svc'],
    ['pod: pod etiketli seri boş → span özeti', { forced: '', fam: known('http'), metricEmpty: true }, 'span', 'metric-empty'],
    ['pod: pod etiketli seri var → metrik', { forced: '', fam: known('http'), metricEmpty: false }, 'metric', 'metric'],
  ];
  for (const [name, input, value, why] of cases) {
    it(name, () => expect(pickRedSrc(input)).toEqual({ value, why }));
  }
});

describe('podMatcher — pod etiketi aileden', () => {
  const k = { cluster: 'prod-eu-west', namespace: 'channels', pod: 'gw-prod-1-r6898' };
  const cases: [string, string, string | null][] = [
    ['http', 'http', 'k8s_pod_name="gw-prod-1-r6898", k8s_namespace_name="channels", k8s_cluster_name="prod-eu-west"'],
    ['http_legacy', 'http_legacy', 'k8s_pod_name="gw-prod-1-r6898", k8s_namespace_name="channels", k8s_cluster_name="prod-eu-west"'],
    ['grpc_stable', 'grpc_stable', 'k8s_pod_name="gw-prod-1-r6898", k8s_namespace_name="channels", k8s_cluster_name="prod-eu-west"'],
    ['spanmetrics: pod etiketi tanımsız', 'spanmetrics', null],
  ];
  for (const [name, id, want] of cases) {
    it(name, () => expect(podMatcher(RED_FAMILIES.find(f => f.id === id)!, k)).toBe(want));
  }
  it('boş namespace / cluster eklenmez', () => expect(podMatcher({ id: 'http' }, { cluster: '', namespace: '', pod: 'p' })).toBe('k8s_pod_name="p"'));
  it('pod eşleyicisi ortam eşleyicisinin yanında seçiciye girer', () => {
    const sel = podMatcher({ id: 'http' }, k)!;
    expect(serverSel({ app: 'api-gateway', route: '/x', envSel: sel })).toBe(`{service_name="api-gateway", ${sel}, http_route="/x"}`);
  });
});

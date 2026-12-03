import { describe, it, expect } from 'vitest';
import { pickRedSrc, podSelCandidates } from './data';
import { httpQueries, serverSel, windowQueries } from '@/lib/httpMetrics';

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

// v0.10.2529 (operatör: "Grafikler kötü çıkıyor; sanırım span, VictoriaMetrics değil") — pod
// eşleyicisi ortak tanımdan (lib/podIdentity = Go PodGroupBy sırası); prod serisi şekli
// {service_name, http_route, http_request_method, host_name=<pod>}: namespace / cluster yok.
describe('podSelCandidates — pod etiketi adayları', () => {
  it('sıra host_name → k8s_pod_name → service_instance_id; namespace / cluster eşleyicisi yok', () => {
    expect(podSelCandidates('pod-alpha-7f9c')).toEqual([
      { label: 'host_name', sel: 'host_name="pod-alpha-7f9c"' },
      { label: 'k8s_pod_name', sel: 'k8s_pod_name="pod-alpha-7f9c"' },
      { label: 'service_instance_id', sel: 'service_instance_id="pod-alpha-7f9c"' },
    ]);
    expect(podSelCandidates('')).toEqual([]);
  });
  it('prod şekli: ilk aday servis eşleyicisiyle aynı seçiciye girer (host_name, namespace / cluster yok)', () => {
    const sel = podSelCandidates('pod-alpha-7f9c')[0].sel;
    expect(serverSel({ app: 'svc-alpha', envSel: sel })).toBe('{service_name="svc-alpha", host_name="pod-alpha-7f9c"}');
    const q = httpQueries({ app: 'svc-alpha', envSel: sel }, 1800);
    for (const id of ['rps', 'err5', 'p95', 'p50']) {
      expect(q[id]).toContain('host_name="pod-alpha-7f9c"');
      expect(q[id]).not.toMatch(/k8s_namespace_name|k8s_cluster_name/);
    }
    expect(windowQueries({ app: 'svc-alpha', envSel: sel }, 1800).total).toContain('service_name="svc-alpha", host_name="pod-alpha-7f9c"');
  });
});

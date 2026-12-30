import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// v0.10.1429 — Overview metrik kipi RED ailesi (yalnız gRPC sunan servis): rozet
// "kaynak: metrik (vm) · gRPC", /metric-red + /metric-throughput aile parametresi,
// route kırılımı rpc.method; çözüm gelene dek metrik sorgusu yok; ikisi → HTTP + not.
// v0.10.2530 — Overview'un iki by-route kartı RouteMetricCards.tsx'e çıkarıldı; tarama ikisini birlikte okur.
const src = readFileSync(resolve(__dirname, 'Overview.tsx'), 'utf8') + readFileSync(resolve(__dirname, 'RouteMetricCards.tsx'), 'utf8');

describe('Overview RED ailesi (v0.10.1429)', () => {
  it('aile çözümü metrik sorgularından önce; rozet eki; gRPC/both rozetleri', () => {
    expect(src).toContain("const fam = useRedFamily(service, env, cluster, to, !!service && wantMetric);");
    expect(src).toContain('const famSec = pickFamilySection(fam);');
    expect(src).toContain("const famOpt = { ...(famGrpc ? { family: 'grpc' as const } : family.id === 'http_legacy' ? { family: 'http_legacy' as const } : {}), ...infraOpt };"); // v0.10.2434
    expect(src).toContain('const redFamOpt = { ...(redFamParam ? { family: redFamParam } : {}), ...infraOpt };'); // v0.10.2434 — aile + tesisat süzgeci
    expect(src).toContain('enabled: !!service && wantMetric && fam.ready,');
    // v0.10.2315 — rozet metni katalogda (ov.badge.metric); TR değeri aynen.
    expect(src).toContain("tf('ov.badge.metric', lang, { src: metricRedQ.data?.source ?? '…' }) + familyBadgeSuffix(fam)");
    expect(readFileSync(resolve(__dirname, '../../lib/i18n.tr.ts'), 'utf8')).toContain("'ov.badge.metric': 'kaynak: metrik ({src})',");
    expect(src).toContain('{metricMode && famGrpc && (');
    expect(src).toContain('{metricMode && fam.both && (');
    expect(src).toContain("{tl('ov.bothBadge', lang)}"); // v0.10.2315 — katalog anahtarı
    expect(readFileSync(resolve(__dirname, '../../lib/i18n.tr.ts'), 'utf8')).toContain("'ov.bothBadge': 'gRPC de var → HTTP/GRPC',");
  });
  it('throughput kimliği ve kırılım aileden; Response time by rpc.method', () => {
    // v0.10.2530 — sorgu RouteMetricCards.useRouteMetrics'te; Overview aileyi geçirir, pod yalnız pod sayfasında.
    expect(src).toContain("{ breakdown: famGrpc ? (o.byCluster ? 'rpc_method_cluster' : 'rpc_method') : o.byCluster ? 'route_cluster' : 'route', rateWindow: RATE_WINDOW_FLOOR_S, env: env || undefined, ...o.famOpt, ...(pod ? { pod } : {}), ...(cluster ? { cluster } : {}) }");
    expect(src).toContain('from, to, redMdp, env, cluster, familyId: family.id, famGrpc, famOpt, showInfra, byCluster,');
    expect(src).toContain("const routeDim = famGrpc ? 'rpc.method' : 'http.route';");
    expect(src).toContain('const rtGroupBy = split ? `${routeDim},${clusterLabel}` : routeDim;');
    expect(src).toContain('groupBy: rtGroupBy,');
    expect(src).toContain(`title={uiT('ui.m.responseTimeAvgBy', { a: famGrpc ? 'method' : 'route' })}`);
    expect(src).toContain("statusCodeSeries(httpStatusQ.data, family)");
    expect(src).toContain("totalRequestsQuery(service, Math.max(60, (to - from) / 1e9), envSel, family, infraEx)"); // v0.10.2434 tesisat süzgeci
  });
});

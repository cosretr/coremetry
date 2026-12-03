// v0.9.794 (operatör-raporlu regresyon) — Overview'ün metrik panellerinden
// Metrics sayfasına giden tıkların KIRILIMI taşıması.
//
// OLAY: v0.9.774'te Response time paneli "avg BY http.route" çizmeye geçti
// (başlığı bile öyle diyor) ama onExpandClick hâlâ `metricsHref()` — yani
// `by`sız — çağırıyordu. Tık, route kırılımı olmayan tek toplam çizgiye
// açılıyordu; operatör "üstüne basınca by http.route grafiğini göstermiyor,
// eskiden gösteriyordu" diye bildirdi. Throughput paneli aynı dosyada DOĞRU
// deseni taşıyordu, yani kusur bir unutmaydı — ve 774'ün self-review'unda
// işaretlenmişti.
//
// KAPI KAYNAK TARAMASIDIR: Overview.tsx bir sayfa bileşeni (fetch + router +
// uPlot); saf bir fonksiyona çıkarılacak bir "href kararı" yok — metricsHref
// zaten tek satırlık ve doğru, hata ÇAĞRI YERİNDEYDİ. Bu yüzden korunan şey
// çağrı yeri: v2 metrik panellerinin HER onExpandClick'i bir `by` taşımalı.
// Regresyon buradan geri sızarsa test kızarır.

import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// v0.10.2530 — Overview'un iki by-route kartı RouteMetricCards.tsx'e çıkarıldı; tarama ikisini birlikte okur.
const src = (readFileSync(resolve(__dirname, './Overview.tsx'), 'utf8') + readFileSync(resolve(__dirname, './RouteMetricCards.tsx'), 'utf8'))
  .replace(/\/\/.*$/gm, '');
// v0.10.2346 — URL yazımı paylaşılan üreticiye taşındı (lib/metricsLink.ts);
// URL satırlarının pinleri oraya bakar, çağrı yeri pinleri Overview'da kalır.
const linkSrc = readFileSync(resolve(__dirname, '../../lib/metricsLink.ts'), 'utf8')
  .replace(/\/\/.*$/gm, '');

describe('Overview → Metrics tık hedefi (v0.9.794 + v0.10.370)', () => {
  it('🔴 hiçbir onExpandClick çıplak metricsHref() çağırmaz', () => {
    const bare = src.match(/navigate\(metricsHref\(\)\)/g) ?? [];
    expect(bare, 'by taşımayan metricsHref() çağrısı').toEqual([]);
  });

  it('Response time paneli route kırılımlı, rtMetric + avg ile açılır', () => {
    const i = src.indexOf('ov-response-time-metric-v2');
    expect(i).toBeGreaterThan(0);
    // v0.10.2530 — Overview hedefi karta verir, kart Response time paneline bağlar.
    expect(src).toMatch(/onRtExpand=\{\(\) => navigate\(rtExploreHref\(\)\)\}/);
    expect(src.slice(i, i + 200)).toMatch(/onExpandClick=\{p\.onRtExpand\}/);
    // v0.10.512 — kapı RED'in bildiği birimi de taşır (unit:); by/metric/agg değişmez.
    // v0.10.1429 — kırılım aileden: HTTP http.route, gRPC rpc.method (routeDim).
    expect(src).toMatch(/const routeDim = famGrpc \? 'rpc\.method' : 'http\.route';/);
    expect(src).toMatch(/const rtExploreHref = \(\) => metricsHref\(\{\s*by: routeDim, metric: metricName, agg: 'avg', mtype: 'histogram',\s*unit: metricRedQ\.data\?\.latencyUnitKnown && metricRedQ\.data\.latencyUnit \? metricRedQ\.data\.latencyUnit : undefined,\s*\}\);/);
  });

  // v0.10.370 — operator-reported: "Overview'daki metrik grafiği artan trend
  // gösterirken üstüne basıp açılan Explore grafiği dümdüz". Kapı `_count`
  // sayacını `avg` ile açıyordu (kümülatif sayacın ortalaması, eksen
  // "4.63 days"). Throughput = _count + RATE; ad soruya göre çözülür
  // (v0.9.1274 dersinin kapı hâli).
  it('🔴 Throughput paneli _count adını RATE ile açar, avg ile değil', () => {
    expect(src).toMatch(/const tputExploreHref = \(\) => metricsHref\(\{ by: routeDim, metric: metricTputQ\.data\?\.metric \?\? '', agg: 'rate' \}\);/);
    expect(src).toMatch(/onTputExpand=\{\(\) => navigate\(tputExploreHref\(\)\)\}/);
    expect(src).toMatch(/onExpandClick=\{p\.onTputExpand\}/); // v0.10.2530
  });

  // v0.10.1887 — operator-reported: "grafiğe tıkladığımda yeni Metrics
  // sayfasında açılamıyor, grafik yok; eskiden açılıyordu". rtMetric histogram
  // ailesinin TABAN adı; tür taşınmazsa Metrics onu gösterge sanıp VM'de
  // olmayan `avg(taban)` sorar. Kapı türü de yazar (`mtype=histogram`).
  it('🔴 Response time kapısı metriğin türünü taşır (mtype=histogram)', () => {
    expect(src).toMatch(/metricName, agg: 'avg', mtype: 'histogram'/);
    expect(linkSrc).toMatch(/q\.mtype \? `&mtype=\$\{q\.mtype\}` : ''/);
  });

  it('iki panel AYNI kırılımı taşır', () => {
    const calls = (src.match(/metricsHref\(\{\s*by: ([\w']+)/g) ?? []).map(c => c.replace(/\s+/g, ' '));
    expect(calls.length).toBe(2);
    expect(new Set(calls).size, 'iki panel aynı kırılımı kullanmalı').toBe(1);
  });

  it('metricsHref `by` ve `agg` parametrelerini gerçekten URL\'e yazar', () => {
    expect(linkSrc).toMatch(/by \? `&by=\$\{encodeURIComponent\(by\)\}` : ''/);
    expect(linkSrc).toMatch(/`&agg=\$\{q\.agg\}`/);
    // Overview'un metricsHref'i paylaşılan üreticiye by/agg dahil TÜM seçenekleri geçirir.
    expect(src).toMatch(/sharedMetricsHref\(\{ service, rangeParam: searchParams\.get\('range'\), range \}, opts\)/);
    // agg'siz bir kapı = Metrics sayfasının varsayılanı (avg) = sayaç için yanlış.
    expect(src).not.toMatch(/metricsHref\(\{ by: 'http\.route' \}\)/);
  });
});

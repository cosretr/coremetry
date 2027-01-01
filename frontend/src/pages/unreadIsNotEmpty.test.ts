// 2027-01-01 — okuma düşünce "kayıt yok" yazan yerler: sayaç "0 dashboards", grafik "No data in this
// window", İşlemler tablosu "No operations seen in this range" diyordu. Okunamayan sayı "—", okunamayan
// grafik "okunamadı" der.
import { describe, expect, it } from 'vitest';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { NoSeries } from './service/httpMetricsViz';

const src = (p: string) => readFileSync(resolve(__dirname, p), 'utf8');

describe('okunamadı ≠ yok', () => {
  it('boş panel: sorgu düştüyse okunamadı, düşmediyse veri yok', () => {
    const html = (failed: boolean) => renderToStaticMarkup(createElement(NoSeries, { failed }));
    expect(html(true)).not.toBe(html(false));
    expect(html(true)).toMatch(/could not be read|okunamadı/);
    expect(html(false)).not.toMatch(/could not be read|okunamadı/);
  });
  it.each(['Monitors.tsx', 'Events.tsx', 'Users.tsx', 'AdminAudit.tsx', 'Dashboards.tsx'])('%s sayacı okunamayınca 0 yazmaz', f => {
    expect(src(f)).not.toMatch(/(?:items|rows|data|filteredUsers|filtered)\?\.length \?\? 0 ?\}/);
  });
  it('sorgulu her HTTP / Kafka paneli hatasını geçirir', () => {
    for (const f of ['endpoints/MetricModeSections.tsx', 'service/ServiceHttpMetricsTab.tsx', 'service/ServiceMessagingTab.tsx',
      'service/ServiceKafkaTopics.tsx', '../features/dependencies/KafkaTopicMetrics.tsx']) {
      const panels = src(f).split(/<Http(?:Chart|Donut)Panel\b/).slice(1).map(x => x.slice(0, x.indexOf('/>', x.indexOf('loading='))));
      expect(panels.length, f).toBeGreaterThan(0);
      for (const p of panels) expect(p, f).toContain('failed={');
    }
  });
  it('servis Loglar sayacı okunamayınca 0 yazmaz', () => {
    expect(src('../components/coremetry/logs/CompactLogSearch.tsx')).toContain("q.data && !q.data.degraded ? count(rows.length, uiLang) : '—'");
  });
  it('ham İşlemler tablosu sayfa okuması düşünce hata söyler', () => {
    expect(src('Service.tsx')).toContain("opsUnread ? readErrorMessage(bundleErr ?? '', lang) : undefined}");
  });
  it('Kafka: tek sorgu düşünce "metrik yok" denmez', () => {
    expect(src('service/ServiceMessagingTab.tsx')).toContain("const noKafka = !optsErr && !opts.pending('cons')");
    expect(src('../features/dependencies/KafkaTopicMetrics.tsx')).toContain('const none = !pending && !readErr && clients.length === 0;');
  });
  it('sunucunun 200 ile bildirdiği okunamayan bölüm servis sayfasında söylenir', () => {
    const s = src('Service.tsx');
    expect(s).toContain('setBundleFailed(b?.failed ?? [])');
    for (const k of ['service', 'problems', 'operations', 'endpoints']) expect(s).toContain(`bundlePart('${k}')`);
  });
  it.each(['sre/SreReport.tsx', 'CoSREShared.tsx'])('%s sunucu hatasını "bulunamadı" diye yazmaz', f => {
    expect(src(f)).toContain('isUnread(q) ? <QueryError');
  });
  it('düşen tazeleme açık ML olayını silmez', () => {
    expect(src('../components/coremetry/anomalies/MLReplaySheet.tsx')).not.toContain('q.error || !card');
  });
});

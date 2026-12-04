// @vitest-environment jsdom
//
// v0.10.2551 — kısmi trace'te başlık ve sayaçlar bütün trace'e göre: servis
// sayısı şeritten (tavanlıysa "N+"), sekme sayacı "5.000 / 842.617", gruplu
// kipte dilime özgü öğeler gizli. 50.000 altı trace'te hiçbir şey değişmez.
import { describe, it, expect, afterEach } from 'vitest';
import { createRoot } from 'react-dom/client';
import { act } from 'react';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { setUserLang } from '@/lib/i18n';
import type { TraceDetailPartial } from '@/lib/types';
import { TraceMeasures } from '@/components/traces/TraceMeasures';
import { traceHeaderServices, traceTabCounter } from './tracePartial';

const P = { total: 842617, shown: 5000, errorsShown: 0, firstN: 5000, reason: 'too_large' } as TraceDetailPartial;

describe('saf', () => {
  it('servis sayısı: kısmi trace şeritten, tam trace yüklü listeden', () => {
    expect(traceHeaderServices(3, { services: 30, servicesCapped: false })).toEqual({ n: 30, capped: false });
    expect(traceHeaderServices(3, { services: 500, servicesCapped: true })).toEqual({ n: 500, capped: true });
    expect(traceHeaderServices(3, undefined)).toEqual({ n: 3, capped: false }); // ≤50.000: bugünkü
    expect(traceHeaderServices(3, { services: 0 })).toEqual({ n: 3, capped: false });
  });
  it('sekme sayacı', () => {
    expect(traceTabCounter(5000, undefined, false, 'tr')).toBe('5000'); // tam trace: ham sayı, aynen
    expect(traceTabCounter(5000, P, false, 'tr')).toBe('5.000 / 842.617');
    expect(traceTabCounter(5000, P, false, 'en')).toBe('5,000 / 842,617');
    expect(traceTabCounter(5000, P, true, 'tr')).toBe('842.617');
    expect(traceTabCounter(12, { ...P, total: 0 }, false, 'tr')).toBe('12');
  });
});

describe('TraceMeasures', () => {
  afterEach(() => setUserLang(null));
  it('servis sayısı tavanlıysa "N+"', () => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    setUserLang('en');
    const host = document.createElement('div');
    const root = createRoot(host);
    act(() => root.render(<TraceMeasures totalNs={1e9} criticalNs={null} criticalSpans={0} spanCount={842617} svcCount={500} svcCapped startNs={undefined} />));
    expect(host.textContent).toContain('500+');
    act(() => root.render(<TraceMeasures totalNs={1e9} criticalNs={null} criticalSpans={0} spanCount={12} svcCount={3} startNs={undefined} />));
    expect(host.textContent).not.toContain('+');
    act(() => root.unmount());
  });
});

describe('Trace.tsx kaynak pini', () => {
  const src = readFileSync(resolve(__dirname, '..', 'Trace.tsx'), 'utf8');
  it('başlık / sekme / gruplu kip', () => {
    expect(src).toContain('enabled: !!id && canNavigatePartial(partial),'); // şerit isteği yalnız kısmi trace'te
    expect(src).toContain("queryKey: ['trace-timeline', id],"); // TracePartialNav ile aynı anahtar: tek istek
    expect(src).toContain('svcCount={hdrSvc.n} svcCapped={hdrSvc.capped}');
    expect(src).toContain('data-testid="trace-tab-count">{traceTabCount}</span>');
    expect(src).toContain('{!serverGrouped && <TraceServiceBreakdown');
    expect(src).toContain('{!serverGrouped && <SpanFilterBar');
    expect(src).toContain('criticalNs={!serverGrouped && criticalPath');
    expect(src).toContain("{!serverGrouped && partial && canNavigatePartial(partial) && (");
  });
});

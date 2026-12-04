import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { expandTraceResources } from './traceWire';
import type { SpanRow } from './types';

// v0.10.2546 — tekil kaynak sözlüğü tek noktada açılır; span.resourceAttributes
// okuyan kod değişmez, aynı kaynak aynı nesne.
describe('expandTraceResources', () => {
  it('resIdx → resourceAttributes, paylaşılan nesne, tel alanları silinir', () => {
    const d: { spans: SpanRow[]; resources?: Array<Record<string, string>> } = {
      spans: [{ spanId: 'a', resIdx: 0 }, { spanId: 'b', resIdx: 1 }, { spanId: 'c', resIdx: 0 }] as unknown as SpanRow[],
      resources: [{ 'k8s.pod.name': 'batch-job-1' }, {}],
    };
    const out = expandTraceResources(d);
    expect(out.spans[0].resourceAttributes).toEqual({ 'k8s.pod.name': 'batch-job-1' });
    expect(out.spans[0].resourceAttributes).toBe(out.spans[2].resourceAttributes);
    expect(out.spans[1].resourceAttributes).toEqual({});
    expect('resIdx' in out.spans[0]).toBe(false);
    expect('resources' in out).toBe(false);
  });
  it('eski biçim (resources yok) aynen geçer', () => {
    const d = { spans: [{ spanId: 'a', resourceAttributes: { x: '1' } }] as unknown as SpanRow[] };
    expect(expandTraceResources(d).spans[0].resourceAttributes).toEqual({ x: '1' });
  });
  it('api.trace ve api.traceBundle çözücüden geçer', () => {
    const src = readFileSync(resolve(__dirname, 'api.ts'), 'utf8');
    expect(src).toContain("get<TraceDetailResponse>(`/api/traces/${id}${cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''}`, signal).then(expandTraceResources)");
    expect(src).toContain(".then(expandTraceResources);");
  });
});

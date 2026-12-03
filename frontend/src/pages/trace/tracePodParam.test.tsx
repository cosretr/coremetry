// @vitest-environment jsdom
// v0.10.2530 — /trace?pod=: pod sayfasından açılan trace'te şelale o pod'un span'lerini vurgular
// (.wf-here); parametre yoksa şelale aynen.
import { describe, it, expect, beforeEach, afterEach } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { TraceWaterfall } from '@/components/TraceWaterfall';
import { traceHref } from '@/lib/traceHref';
import type { SpanRow } from '@/lib/types';
import { podSpanIds, readTracePod } from './tracePodParam';

function span(p: Partial<SpanRow> & { spanId: string }): SpanRow {
  return { traceId: 't1', parentSpanId: '', serviceName: 'svc-alpha', name: 'op', startTime: 0, endTime: 10_000_000, statusCode: 'ok', kind: 'server', attributes: {}, ...p } as unknown as SpanRow;
}
const SPANS = [
  span({ spanId: 'root', name: 'GET /v1/items', startTime: 0, endTime: 100_000_000, resourceAttributes: { 'k8s.pod.name': 'pod-alpha-1' } }),
  span({ spanId: 'mine', parentSpanId: 'root', name: 'work', serviceName: 'svc-beta', startTime: 5_000_000, endTime: 8_000_000, resourceAttributes: { 'k8s.pod.name': 'pod-beta-2' } }),
  span({ spanId: 'other', parentSpanId: 'root', name: 'other', startTime: 9_000_000, endTime: 12_000_000 }),
];

describe('traceHref pod ↔ readTracePod', () => {
  it('pod verilirse ?pod= yazılır ve okunur', () => {
    const h = traceHref('a'.repeat(32), { pod: 'pod-beta-2' });
    expect(readTracePod(new URLSearchParams(h.split('?')[1]))).toBe('pod-beta-2');
  });
  it('pod yoksa param yok; bozuk / aşırı uzun değer boşa düşer', () => {
    expect(traceHref('a'.repeat(32))).toBe(`/trace?id=${'a'.repeat(32)}`);
    expect(readTracePod(new URLSearchParams('id=x'))).toBe('');
    expect(readTracePod(new URLSearchParams(`pod=${'p'.repeat(300)}`))).toBe('');
    expect(readTracePod(new URLSearchParams('pod=%20%20'))).toBe('');
  });
  it('podSpanIds: yalnız o pod; pod yoksa / eşleşme yoksa undefined', () => {
    expect([...(podSpanIds(SPANS, 'pod-beta-2') ?? [])]).toEqual(['mine']);
    expect(podSpanIds(SPANS, '')).toBeUndefined();
    expect(podSpanIds(SPANS, 'pod-none')).toBeUndefined();
  });
});

let host: HTMLDivElement;
let root: Root;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
beforeEach(() => {
  if (!('ResizeObserver' in globalThis)) {
    (globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;
  }
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
});
afterEach(() => { act(() => root.unmount()); host.remove(); });

describe('TraceWaterfall × hereIds', () => {
  it('?pod= ile: yalnız o pod\'un satırı .wf-here', () => {
    act(() => { root.render(<TraceWaterfall spans={SPANS} selectedId={null} onSelect={() => {}} hereIds={podSpanIds(SPANS, 'pod-beta-2')} />); });
    const rows = host.querySelectorAll('.wf-row.wf-here');
    expect(rows.length).toBe(1);
    expect(rows[0].textContent).toContain('work');
  });
  it('parametresiz: vurgu yok', () => {
    act(() => { root.render(<TraceWaterfall spans={SPANS} selectedId={null} onSelect={() => {}} hereIds={podSpanIds(SPANS, '')} />); });
    expect(host.querySelectorAll('.wf-here').length).toBe(0);
    expect(host.querySelectorAll('.wf-row').length).toBeGreaterThan(0);
  });
});

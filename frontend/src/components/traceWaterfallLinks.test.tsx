// @vitest-environment jsdom
// traceWaterfallLinks.test.tsx — v0.10.274 (Dilim 1a): linkedSpanIds verilen
// span satırında ⛓ rozeti çizilir, diğerlerinde çizilmez; prop yoksa hiç yok.
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, it, expect, beforeEach, afterEach } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { TraceWaterfall } from './TraceWaterfall';
import type { SpanRow } from '@/lib/types';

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

function span(p: Partial<SpanRow> & { spanId: string }): SpanRow {
  return { traceId: 't1', parentSpanId: '', serviceName: 'orders', name: 'op', startTime: 0, endTime: 10_000_000, statusCode: 'ok', kind: 'client', attributes: {}, ...p } as unknown as SpanRow;
}
const SPANS = [span({ spanId: 'root', name: 'GET /x', startTime: 0, endTime: 100_000_000 }), span({ spanId: 'child', parentSpanId: 'root', name: 'publish', startTime: 5_000_000, endTime: 8_000_000 })];

describe('TraceWaterfall × span link rozeti', () => {
  it('linkedSpanIds içindeki satırda ⛓, diğerinde yok', () => {
    act(() => { root.render(<TraceWaterfall spans={SPANS} selectedId={null} onSelect={() => {}} linkedSpanIds={new Set(['child'])} />); });
    const badges = host.querySelectorAll('.wf-link');
    expect(badges.length).toBe(1);
    expect(badges[0].closest('.wf-row')?.textContent).toContain('publish');
  });
  it('prop verilmezse rozet yok', () => {
    act(() => { root.render(<TraceWaterfall spans={SPANS} selectedId={null} onSelect={() => {}} />); });
    expect(host.querySelectorAll('.wf-link').length).toBe(0);
  });
});

// v0.10.922 (sade palet adım 1) — kategori etiketi (DB/MQ/RPC/HTTP) renksiz:
// kategori sapma değil, sınıf. Dört etiketin HEPSİ aynı nötr tonu taşır;
// ayrımı kelime yapar (renk tek başına bilgi taşımaz).
describe('TraceWaterfall × kategori etiketi nötr', () => {
  it('DB/MQ/RPC/HTTP: kategori rengi yok; ton sınıfta (v0.10.2557: kutusuz, sönük)', () => {
    const cats = [
      span({ spanId: 'root', name: 'GET /x', startTime: 0, endTime: 100_000_000, attributes: { 'http.request.method': 'GET' } }),
      span({ spanId: 'db', parentSpanId: 'root', name: 'SELECT', attributes: { 'db.system': 'postgresql' } }),
      span({ spanId: 'mq', parentSpanId: 'root', name: 'publish', attributes: { 'messaging.system': 'kafka' } }),
      span({ spanId: 'rpc', parentSpanId: 'root', name: 'Get', attributes: { 'rpc.system': 'grpc' } }),
    ];
    act(() => { root.render(<TraceWaterfall spans={cats} selectedId={null} onSelect={() => {}} />); });
    const tags = Array.from(host.querySelectorAll<HTMLElement>('.wf-cat'));
    expect(tags.map(t => t.textContent).sort()).toEqual(['DB', 'HTTP', 'MQ', 'RPC']);
    // Satır içi renk / çerçeve yok: nötr ton tek yerde, globals.css .wf-cat.
    for (const t of tags) expect(t.getAttribute('style')).toBeNull();
    const css = readFileSync(resolve(__dirname, '..', 'styles', 'globals.css'), 'utf8');
    const rule = css.slice(css.indexOf('\n.wf-cat {'), css.indexOf('}', css.indexOf('\n.wf-cat {')));
    expect(rule).toContain('color: var(--text3);');
    expect(rule).toContain('border: 0;');
  });
});

// v0.10.2558 (operatör: "Tempo'da span parantez içinde süre de yazıyordu").
describe('TraceWaterfall × adın yanında süre', () => {
  it('tek span: süre yalnız çubukta; ×N satırı: (ortalama | en uzun)', () => {
    const spans = [
      span({ spanId: 'root', name: 'GET /x', startTime: 0, endTime: 100_000_000 }),
      span({ spanId: 'a', parentSpanId: 'root', name: 'SELECT', startTime: 0, endTime: 10_000_000 }),
      span({ spanId: 'b', parentSpanId: 'root', name: 'SELECT', startTime: 20_000_000, endTime: 50_000_000 }),
    ];
    act(() => { root.render(<TraceWaterfall spans={spans} selectedId={null} onSelect={() => {}} groupSimilar />); });
    const durs = Array.from(host.querySelectorAll('.wf-name-dur')).map(e => e.textContent);
    expect(durs).toEqual(['(20 ms | 30 ms)']);
    expect(host.querySelector('.wf-name')!.textContent).toBe('GET /x');
  });
});

// Operatör (2027-01-01): cetvelde geçen süre ana yazı, saat yalnız başta ve sonda.
describe('TraceWaterfall × zaman cetveli', () => {
  it('beş çizgide süre, iki uçta saat; aradakinin saati ipucunda', () => {
    act(() => { root.render(<TraceWaterfall spans={[span({ spanId: 'r', startTime: 0, endTime: 100_000_000 })]} selectedId={null} onSelect={() => {}} />); });
    const ticks = Array.from(host.querySelectorAll<HTMLElement>('.wf-tick-label'));
    expect(ticks.map(t => t.firstElementChild!.textContent)).toEqual(['0 ms', '25 ms', '50 ms', '75 ms', '100 ms']);
    expect(ticks.map(t => !!t.querySelector('.wf-tick-abs'))).toEqual([true, false, false, false, true]);
    expect(ticks[2].title).toMatch(/\d\d:\d\d:\d\d/);
  });
});

// Operatör (2026-12-17): küme adı çağrı tipiyle yan yana aynı gri yazıydı, ayırt edilmiyordu.
describe('TraceWaterfall × küme ve servis çizgisi', () => {
  it('tek küme bir kez yazar, başlık yazıyorsa yalnız ipucunda; renkli çizgi yalnız servis girişinde', () => {
    const res = { 'k8s.cluster.name': 'east-1' };
    const spans = [
      span({ spanId: 'root', name: 'GET /x', endTime: 100_000_000, attributes: { 'http.request.method': 'GET' }, resourceAttributes: res }),
      span({ spanId: 'db', parentSpanId: 'root', name: 'SELECT', attributes: { 'db.system': 'postgresql' }, resourceAttributes: res }),
    ];
    act(() => { root.render(<TraceWaterfall spans={spans} selectedId={null} onSelect={() => {}} />); });
    expect(host.querySelector('.wf-svc')?.getAttribute('title')).toContain('Cluster: east-1');
    expect(host.querySelector('.wf-cluster')?.textContent).toBe('east-1');
    expect(host.querySelectorAll('.wf-row').length).toBe(2);
    expect(host.querySelectorAll('.wf-svc-line').length).toBe(1);
    act(() => { root.render(<TraceWaterfall spans={spans} selectedId={null} onSelect={() => {}} clusterInHeader />); });
    expect(host.querySelector('.wf-cluster')).toBeNull();
    expect(host.querySelector('.wf-cat')?.previousElementSibling?.className).toBe('wf-name');
  });
});

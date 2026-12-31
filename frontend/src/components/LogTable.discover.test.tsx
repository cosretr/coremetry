// @vitest-environment jsdom
//
// LogTable `discover` (2026-12-31, yalnız /logs): milisaniyeli zaman, açılan
// satırda tam zaman + çekirdek alanlar, alan süzme, "alan var", açık kaynak
// alanları. Prop verilmeyen yüzeyler eski görünümde kalır.
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { LogTable } from './LogTable';
import { setUserLang } from '@/lib/i18n';
import type { LogRow } from '@/lib/types';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };

const ts = new Date(2026, 11, 31, 9, 5, 7, 42).getTime() * 1e6;
const row = {
  id: 1, timestamp: ts, severity: 17, severityText: 'ERROR', serviceName: 'checkout', body: 'boom', traceId: 'abc', spanId: '',
  attributes: { 'http.route': '/pay' }, resourceAttributes: { 'k8s.pod.name': 'pay-1' },
} as unknown as LogRow;

let root: Root; let host: HTMLDivElement;
beforeEach(() => { localStorage.clear(); setUserLang('tr'); host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host); });
afterEach(() => { act(() => root.unmount()); host.remove(); });
const render = (el: React.ReactElement) => act(() => {
  root.render(<QueryClientProvider client={new QueryClient()}><MemoryRouter>{el}</MemoryRouter></QueryClientProvider>);
});
const keys = () => [...host.querySelectorAll('.keyval dt')].map(e => e.textContent);
const search = () => host.querySelector('input[aria-label="Alan süz"]') as HTMLInputElement | null;
const type = (v: string) => act(() => {
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(search()!, v);
  search()!.dispatchEvent(new Event('input', { bubbles: true }));
});

describe('LogTable discover', () => {
  it('zaman ms; ilk alan tam zaman; kaynak açık; süzme anahtar ve değerde', () => {
    render(<LogTable logs={[row]} discover expandedIds={new Set([1])} onToggleExpand={() => {}} />);
    expect(host.querySelector('tr[data-row-idx] td')!.textContent).toMatch(/09:05:07\.042$/);
    expect(keys()).toEqual(['@timestamp', 'service.name', 'level', 'trace.id', 'http.route', 'k8s.pod.name']);
    expect(host.querySelector('.keyval dd')!.textContent).toContain('31.12.2026 09:05:07.042');
    expect(host.querySelector('details')!.open).toBe(true);
    type('PAY');
    expect(keys()).toEqual(['@timestamp', 'http.route', 'k8s.pod.name']);
    type('yok-boyle');
    expect(keys()).toEqual(['@timestamp']);
    expect(host.textContent).toContain('"yok-boyle" ile eşleşen alan yok');
  });

  it('alan var → onFieldExists; servis alanı yerleşik sütunu açar, trace alanında sütun eylemi yok', () => {
    const exists = vi.fn(); const col = vi.fn();
    render(<LogTable logs={[row]} discover expandedIds={new Set([1])} onToggleExpand={() => {}} columns={['message']}
      onFieldExists={exists} onToggleColumn={col} />);
    act(() => { (host.querySelector('button[aria-label^="Yalnız http.route alanı OLAN"]') as HTMLButtonElement).click(); });
    expect(exists).toHaveBeenCalledWith('http.route');
    const line = (k: string) => [...host.querySelectorAll('.keyval__row')].find(r => r.querySelector('dt')?.textContent === k)!;
    const btns = (k: string) => line(k).querySelectorAll('button');
    expect(btns('trace.id')).toHaveLength(1);
    act(() => { btns('service.name')[1].click(); });
    expect(col).toHaveBeenCalledWith('service');
  });

  it('çekirdek satır süzgeci gerçek alan ve ham değerle; seviyesiz kayıtta süzgeç yok', () => {
    const add = vi.fn(); const exists = vi.fn();
    const l = { ...row, severity: 0, severityText: '', attributes: {}, resourceAttributes: { 'kubernetes.container_name': 'checkout' } } as unknown as LogRow;
    render(<LogTable logs={[l]} discover expandedIds={new Set([1])} onToggleExpand={() => {}} onFilterAdd={add} onFieldExists={exists} />);
    const btns = (k: string) => [...host.querySelectorAll('.keyval__row')].find(r => r.querySelector('dt')?.textContent === k)!.querySelectorAll('button');
    act(() => { btns('service.name')[0].click(); btns('trace.id')[1].click(); });
    expect(add).toHaveBeenCalledWith('kubernetes.container_name', 'checkout');
    expect(exists).toHaveBeenCalledWith('trace');
    expect(btns('level')).toHaveLength(0);
  });

  it('prop yokken eski görünüm: saniyeli zaman, arama kutusu yok, kaynak kapalı', () => {
    render(<LogTable logs={[row]} expandedIds={new Set([1])} onToggleExpand={() => {}} />);
    expect(host.querySelector('tr[data-row-idx] td')!.textContent).toMatch(/09:05:07$/);
    expect(search()).toBeNull();
    expect(keys()).toEqual(['http.route', 'k8s.pod.name']);
    expect(host.querySelector('details')!.open).toBe(false);
  });
});

// @vitest-environment jsdom
// Üstlenilmiş Problem servis sayfasında açık kalır ve kimin ilgilendiğini söyler (2026-12-31).
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { Problem } from '@/lib/types';

const calls = vi.hoisted(() => [] as string[]);
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
vi.mock('@/lib/api', async (orig) => {
  const mod = await orig<typeof import('@/lib/api')>();
  return { ...mod, api: { ...mod.api, problems: (p: { status: string }) => {
    calls.push(p.status);
    return Promise.resolve({ items: p.status === 'open' ? [P('a', 'open', 1), P('b', 'open', 2)] : [P('b', 'acknowledged', 2, 'ali@example.com'), P('c', 'acknowledged', 3)] });
  } } };
});
function P(id: string, status: string, startedAt: number, assignee = ''): Problem {
  return { id, status, assignee, ruleId: 'r', ruleName: `kural-${id}`, severity: 'critical', service: 'svc-a', metric: 'm', value: 1, threshold: 0, description: '', startedAt } as Problem;
}

import { useOpenProblems } from './data';
import { healthFromProblems } from './health';
import { healthFromProblems as dot } from '@/components/coremetry/HealthDot';
import { ProblemsTab } from './tabs';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };
window.matchMedia ??= (() => ({ matches: false, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;

let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); document.body.innerHTML = ''; });

function Harness() {
  const { items } = useOpenProblems(['svc-a']);
  const h = healthFromProblems(items, 'service', 'svc-a');
  return <><i data-n={h.problems.length} data-dot={dot(h.problems)} /><ProblemsTab health={h} kind="service" /></>;
}

describe('servis sayfası — üstlenilmiş Problem', () => {
  it('açık ve üstlenilmiş birlikte sayılır; satır kişiyi söyler', async () => {
    const el = document.body.appendChild(document.createElement('div'));
    root = createRoot(el);
    await act(async () => { root!.render(<QueryClientProvider client={new QueryClient()}><MemoryRouter><Harness /></MemoryRouter></QueryClientProvider>); });
    await act(async () => { await new Promise(r => setTimeout(r, 30)); });
    expect(calls.sort()).toEqual(['acknowledged', 'open']);
    expect(el.querySelector('[data-n]')?.getAttribute('data-n')).toBe('3');
    const row = (n: string) => [...el.querySelectorAll('tbody tr')].find(r => r.textContent?.includes(n))?.textContent ?? '';
    expect(row('kural-a')).not.toContain('ilgileniyor');
    expect(row('kural-b')).toContain('ali ilgileniyor');
    expect(row('kural-c')).toContain('biri ilgileniyor');
  });
  it('yalnız üstlenilmiş: durum açık, nokta yeşil değil; çözülmüş sayılmaz', () => {
    const h = healthFromProblems([P('b', 'acknowledged', 2)], 'service', 'svc-a');
    expect([h.state, dot(h.problems)]).toEqual(['open', 'critical']);
    expect(healthFromProblems([P('b', 'resolved', 2)], 'service', 'svc-a').state).toBe('none');
  });
});

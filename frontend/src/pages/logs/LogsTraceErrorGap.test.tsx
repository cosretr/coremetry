// @vitest-environment jsdom
//
// 2026-12-19 audit S10 (B10, D7 a) — trace'te hata var, logda 0 ERROR satırı:
// tek bilgi rozeti. Log sayımı sayfadan gelir (ek istek yok); trace sayısı
// mevcut /api/services?name= ucundan, yalnız log tarafı "0 ERROR" iken.
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({ calls: [] as unknown[], errorCount: 56 }));
vi.mock('@/lib/api', () => ({
  api: {
    servicesPage: (r: unknown, o: unknown) => {
      m.calls.push([r, o]);
      return Promise.resolve({ services: [{ name: 'sms-service-v2', errorCount: 999 }, { name: 'sms-service', errorCount: m.errorCount }], hasMore: false, offset: 0, limit: 20 });
    },
  },
}));
import { LogsTraceErrorGap, traceLogGap, type LogsTraceErrorGapProps } from './LogsTraceErrorGap';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let root: Root | null = null; let host: HTMLDivElement | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 20)); });
beforeEach(() => { m.calls = []; m.errorCount = 56; });
afterEach(() => { act(() => root?.unmount()); host?.remove(); root = null; host = null; });
const base: LogsTraceErrorGapProps = { service: 'sms-service', env: '', from: 1, to: 2, errorLogs: 0, totalLogs: 340, enabled: true };
async function mount(p: Partial<LogsTraceErrorGapProps> = {}) {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  act(() => root!.render(<QueryClientProvider client={qc}><LogsTraceErrorGap {...base} {...p} /></QueryClientProvider>));
  await settle();
  return host.querySelector('[data-testid="logs-trace-error-gap"]');
}

describe('traceLogGap (saf)', () => {
  it('yalnız trace hatası > 0, log var, ERROR 0 iken', () => {
    expect(traceLogGap({ traceErrors: 56, errorLogs: 0, totalLogs: 10 })).toBe(56);
    expect(traceLogGap({ traceErrors: 56, errorLogs: 1, totalLogs: 10 })).toBeNull();
    expect(traceLogGap({ traceErrors: 0, errorLogs: 0, totalLogs: 10 })).toBeNull();
    expect(traceLogGap({ traceErrors: 56, errorLogs: 0, totalLogs: 0 })).toBeNull();
    expect(traceLogGap({ traceErrors: undefined, errorLogs: 0, totalLogs: 10 })).toBeNull();
  });
});

describe('LogsTraceErrorGap', () => {
  it('sms-service: trace\'te 56 hata, logda 0 ERROR → rozet; ad tam eşleşir', async () => {
    const el = await mount();
    expect(el?.textContent).toBe('56 errors in traces, 0 ERROR logs');
    expect(m.calls).toHaveLength(1);
  });
  it('logda ERROR varsa istek de yok, rozet de', async () => {
    expect(await mount({ errorLogs: 3 })).toBeNull();
    expect(m.calls).toHaveLength(0);
  });
  it('kapsam uymuyorsa (enabled=false) istek yok', async () => {
    expect(await mount({ enabled: false })).toBeNull();
    expect(m.calls).toHaveLength(0);
  });
  it('trace hatası 0 → rozet yok', async () => {
    m.errorCount = 0;
    expect(await mount()).toBeNull();
  });
});

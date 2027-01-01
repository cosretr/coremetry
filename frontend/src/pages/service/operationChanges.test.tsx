// @vitest-environment jsdom
// Operasyon tablosunun "önceki döneme göre" işaretleri: yalnız belirgin değişim; okunamayan kıyas "değişim yok" görünmez.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { api } from '@/lib/api';
import type { OperationRow } from '@/lib/types';
import { operationChange, useOperationChanges } from './operationChanges';
import { OperationsTable } from './OperationsTable';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
const row = (p: Partial<OperationRow> = {}): OperationRow => ({
  name: 'Send', spanCount: 1000, errorCount: 0, errorRate: 0, avgDurationMs: 10, p50DurationMs: 8, p95DurationMs: 20, p99DurationMs: 100, apdex: 1,
  hasPrior: true, priorSpanCount: 1000, priorErrorCount: 0, priorErrorRate: 0, priorP99DurationMs: 100, ...p });
const H = { cur: 3600, prior: 3600 };

describe('operationChange', () => {
  it.each<[string, Partial<OperationRow>, { cur: number; prior: number }, unknown]>([
    ['aynı', {}, H, null],
    ['P99 2,4 kat', { p99DurationMs: 240 }, H, { p99Times: 2.4 }],
    ['P99 düştü: işaret yok', { p99DurationMs: 20 }, H, null],
    ['P99 2 ms → 6 ms önemsiz', { p99DurationMs: 6, priorP99DurationMs: 2 }, H, null],
    ['az çağrıda P99 rastlantı', { p99DurationMs: 900, spanCount: 40, priorSpanCount: 40 }, H, null],
    ['hata %0 → %5', { errorCount: 50, errorRate: 5 }, H, { errorsWere: 0 }],
    ['hep %100 hatalı', { errorCount: 1000, errorRate: 100, priorErrorRate: 100 }, H, null],
    ['3 hata gürültü', { errorCount: 3, errorRate: 3 }, H, null],
    ['trafik yarının altı', { spanCount: 250 }, H, { calls: { up: false, times: 4 } }],
    ['trafik 3 kat', { spanCount: 3000 }, H, { calls: { up: true, times: 3 } }],
    ['önceki taraf kısa: hız aynı', { spanCount: 1000, priorSpanCount: 400 }, { cur: 3600, prior: 1440 }, null],
    ['önceki dönem yok', { hasPrior: false, p99DurationMs: 900 }, H, null],
  ])('%s', (_n, p, secs, want) => { expect(operationChange(row(p), secs)).toEqual(want); });
});

describe('tablo', () => {
  let host: HTMLDivElement; let root: Root;
  beforeEach(() => { host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host); });
  afterEach(() => { act(() => root.unmount()); host.remove(); vi.restoreAllMocks(); });
  const TO = 1_800_000_000e9;
  function Probe({ rows, env = '', hours = 3 }: { rows: OperationRow[]; env?: string; hours?: number }) {
    const changes = useOperationChanges({ service: 'svc', from: TO - hours * 3600e9, to: TO, env, normalized: false, ready: rows.length > 0 });
    return <OperationsTable service="svc" rows={rows} changes={changes} range={{ preset: '3h' }} loading={false} normalized={false} onToggleNormalized={() => {}} />;
  }
  async function draw(ui: React.ReactNode) {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    await act(async () => { root.render(<MemoryRouter><QueryClientProvider client={qc}>{ui}</QueryClientProvider></MemoryRouter>); });
    await act(async () => { await new Promise(r => setTimeout(r, 20)); });
  }
  const marks = () => [...host.querySelectorAll('[data-testid=op-change]')].map(e => e.textContent);
  const plain = (p: Partial<OperationRow> = {}) => row({ hasPrior: undefined, ...p });

  it('işaret yalnız değişen satırda; rotasına bölünmüş satıra bütün GET farkı yazılmaz', async () => {
    const get = vi.spyOn(api, 'serviceOperations').mockResolvedValue([row({ p99DurationMs: 300 }), row({ name: 'Calm' }), row({ name: 'GET', p99DurationMs: 900 })]);
    await draw(<Probe rows={[plain({ p99DurationMs: 300 }), plain({ name: 'Calm' }), plain({ name: 'GET', route: '/a' }), plain({ name: 'GET', route: '', splitResidual: true })]} />);
    expect(marks()).toHaveLength(1);
    expect(marks()[0]).toMatch(/▲ 3/);
    expect(get).toHaveBeenCalledTimes(1);
  });
  it('satırlar gelmeden kıyas istenmez', async () => {
    const get = vi.spyOn(api, 'serviceOperations').mockResolvedValue([]);
    await draw(<Probe rows={[]} />);
    expect(get).not.toHaveBeenCalled();
  });
  it.each<[string, () => void]>([
    ['istek düştü', () => vi.spyOn(api, 'serviceOperations').mockRejectedValue(new Error('x'))],
    ['sunucu önceki dönemi okuyamadı', () => vi.spyOn(api, 'serviceOperations').mockResolvedValue([plain()])],
  ])('%s: tablo durur, okunamadığı yazılır', async (_n, mock) => {
    mock();
    await draw(<Probe rows={[plain()]} />);
    await vi.waitFor(() => expect(host.textContent).toMatch(/previous period could not be read|önceki dönem okunamadı/), { timeout: 4000 });
    expect(host.textContent).toContain('Send');
  });
  it('ortam seçiliyken ve çok uzun aralıkta ek sorgu yok, nedeni yazılır', async () => {
    const get = vi.spyOn(api, 'serviceOperations').mockResolvedValue([]);
    await draw(<Probe rows={[plain()]} env="prod" />);
    expect(host.textContent).toMatch(/environment is selected|ortam seçiliyken/);
    await draw(<Probe rows={[plain()]} hours={24 * 14} />);
    expect(host.textContent).toMatch(/in this time range|bu aralıkta/);
    expect(get).not.toHaveBeenCalled();
  });
});

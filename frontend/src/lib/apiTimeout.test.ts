// apiTimeout.test.ts — v0.8.413 regression. Operator-reported: "purge
// telemetry data" died with "Request timed out after 60s" — the global
// fetch abort fired mid-purge (and the server, then bound to
// r.Context(), stopped half-way). v0.10.2632: the purge no longer rides
// one long request at all (start + status read); the 60s default stays.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from './api';

describe('request timeout override (v0.8.413)', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  // v0.10.2632 — operator-reported: the purge answered "gateway timeout".
  // Waiting longer on the client (the v0.8.413 5-minute window) could not
  // help: the gateway in front of the app cut the request first. The call
  // now only STARTS the run; the result comes from the status read.
  it('purgeTelemetry starts the run and returns its status; the result is a separate read', async () => {
    const calls: string[] = [];
    vi.stubGlobal('fetch', (url: unknown, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${String(url)}`);
      const body = String(url).endsWith('/status')
        ? { state: 'done', done: 2, total: 2, result: { tablesPurged: ['a', 'b'] } }
        : { state: 'running', done: 0, total: 0 };
      return Promise.resolve(new Response(JSON.stringify(body), {
        status: String(url).endsWith('/status') ? 200 : 202, headers: { 'content-type': 'application/json' },
      }));
    });
    await expect(api.purgeTelemetry()).resolves.toMatchObject({ state: 'running' });
    await expect(api.purgeTelemetryStatus()).resolves.toMatchObject({ state: 'done', result: { tablesPurged: ['a', 'b'] } });
    expect(calls).toEqual(['POST /api/admin/purge-telemetry', 'GET /api/admin/purge-telemetry/status']);
  });

  it('default requests still abort at 60s', async () => {
    vi.stubGlobal('fetch', (_url: unknown, init?: RequestInit) => {
      return new Promise<Response>((_resolve, reject) => {
        init?.signal?.addEventListener('abort', () =>
          reject(Object.assign(new Error('aborted'), { name: 'AbortError' })));
      });
    });
    const p = api.health();
    const assertion = expect(p).rejects.toThrow(/timed out after 60s/);
    await vi.advanceTimersByTimeAsync(61_000);
    await assertion;
  });
});

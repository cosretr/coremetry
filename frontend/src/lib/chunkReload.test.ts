// @vitest-environment jsdom
// v0.10.2633 — operator-reported: a 404 for a lazy chunk was cached for a
// year, so the Trace page stayed on the error screen and a plain reload kept
// using the stored 404. Before reloading, the failed chunk is requested again
// past the HTTP cache so the stored answer is replaced.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { isChunkLoadError, failedChunkUrl, reloadPastStaleChunk } from './chunkReload';

const ORIGIN = window.location.origin;

describe('chunk load recovery', () => {
  afterEach(() => { vi.unstubAllGlobals(); });

  it('recognises the chunk failure of each engine', () => {
    expect(isChunkLoadError(`Failed to fetch dynamically imported module: ${ORIGIN}/assets/Trace-abc.js`)).toBe(true);
    expect(isChunkLoadError('error loading dynamically imported module: /assets/Trace-abc.js')).toBe(true);
    expect(isChunkLoadError('Importing a module script failed.')).toBe(true);
    expect(isChunkLoadError("Cannot read properties of undefined (reading 'spans')")).toBe(false);
  });

  it('takes only a same-origin /assets/ address from the message', () => {
    expect(failedChunkUrl(`Failed to fetch dynamically imported module: ${ORIGIN}/assets/Trace-abc.js`, ORIGIN))
      .toBe(`${ORIGIN}/assets/Trace-abc.js`);
    expect(failedChunkUrl('Failed to fetch dynamically imported module: https://other.example/assets/Trace-abc.js', ORIGIN)).toBeNull();
    expect(failedChunkUrl(`Failed to fetch dynamically imported module: ${ORIGIN}/api/services`, ORIGIN)).toBeNull();
    expect(failedChunkUrl('Importing a module script failed.', ORIGIN)).toBeNull();
  });

  it('requests the chunk past the cache, then reloads — also when that request fails', async () => {
    for (const outcome of ['ok', 'fail'] as const) {
      const order: string[] = [];
      const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) => {
        order.push('fetch');
        if (outcome === 'fail') throw new TypeError('Failed to fetch');
        return new Response('export {}');
      });
      vi.stubGlobal('fetch', fetchMock);
      const reload = vi.fn(() => { order.push('reload'); });
      reloadPastStaleChunk(`Failed to fetch dynamically imported module: ${ORIGIN}/assets/Trace-abc.js`, reload);
      await vi.waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
      expect(order).toEqual(['fetch', 'reload']);
      expect(fetchMock.mock.calls[0][0]).toBe(`${ORIGIN}/assets/Trace-abc.js`);
      expect(fetchMock.mock.calls[0][1]?.cache).toBe('reload');
    }
  });

  it('reloads at once when the message names no chunk address', () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    const reload = vi.fn();
    reloadPastStaleChunk('Importing a module script failed.', reload);
    expect(reload).toHaveBeenCalledTimes(1);
    expect(fetchMock).not.toHaveBeenCalled();
  });
});

// "İptal" süren aramaları keser, alan listesini kesmez (2026-12-31): kesilen
// liste hatasız ve verisiz kalıp "eşleme keşfi yok" yazdırıyordu.
import { describe, it, expect } from 'vitest';
import { QueryClient } from '@tanstack/react-query';
import { cancelLogSearches } from './logs';

describe('cancelLogSearches', () => {
  it('liste isteği kesilir; alan listesi ve alan araması sürer', async () => {
    const qc = new QueryClient();
    const signals: Record<string, AbortSignal> = {};
    for (const kind of ['list', 'fieldstats', 'fields', 'fields-search']) {
      void qc.fetchQuery({
        queryKey: ['logs', kind], retry: false,
        queryFn: ({ signal }) => { signals[kind] = signal; return new Promise(() => {}); },
      }).catch(() => {});
    }
    await Promise.resolve();
    cancelLogSearches(qc);
    expect(Object.fromEntries(Object.entries(signals).map(([k, s]) => [k, s.aborted])))
      .toEqual({ list: true, fieldstats: true, fields: false, 'fields-search': false });
    qc.clear();
  });
});

import { describe, expect, it } from 'vitest';
import { decideLanding } from './serviceLanding';

const base = { settled: true, noTraces: true, serversPending: false, isServer: true };

describe('decideLanding', () => {
  it.each([
    ['no traces + server: server tab', {}, 'server'],
    ['traces: Overview, even on a server service', { noTraces: false }, 'overview'],
    ['traces: decided without waiting for the mapping', { noTraces: false, serversPending: true }, 'overview'],
    ['no traces, not a server', { isServer: false }, 'overview'],
    ['no traces, mapping pending: no decision yet', { serversPending: true, isServer: false }, null],
    ['bundle not read yet: no decision', { settled: false }, null],
  ] as const)('%s', (_n, patch, want) => {
    expect(decideLanding({ ...base, ...patch })).toBe(want);
  });
});

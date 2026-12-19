import { describe, expect, it } from 'vitest';
import {
  defaultLogsScope, LOGS_EXPLAIN_PARITY, LOGS_EXPLAIN_SCOPES, logsExplainChips, logsExplainIntent, logsExplainPayload,
  logsScopeAvailable, logsScopeLabel, type LogsExplainContext,
} from './logsExplainScope';
import type { ExplainLogsRow } from './types';

// S16 — tek "Logları açıkla": varsayılan kapsam kuralı, uygunluk, giden bağlam,
// servis kapsamının süzgeç notu ve eski dört girişin eşlemesi.

const row: ExplainLogsRow = { tsNs: '1700000000000000000', service: 'svc-a', severity: 'ERROR', body: 'boom', traceId: '' };
const base: LogsExplainContext = {
  service: 'svc-a', env: 'prod', search: 'timeout', severity: 17,
  fromNs: 1_700_000_000_000_000_000, toNs: 1_700_000_000_000_000_000 + 3600e9,
};

describe('logsScopeAvailable', () => {
  it('rows needs a selected row, pattern a selected pattern, service a service', () => {
    expect(logsScopeAvailable('rows', base)).toBe(false);
    expect(logsScopeAvailable('rows', { ...base, rows: [row] })).toBe(true);
    expect(logsScopeAvailable('pattern', base)).toBe(false);
    expect(logsScopeAvailable('pattern', base, 'logs')).toBe(false);
    // Desenler görünümünde seçimsiz de uygun: "Bu kapsamdaki desenler" (A11)
    expect(logsScopeAvailable('pattern', base, 'patterns')).toBe(true);
    expect(logsScopeAvailable('pattern', { ...base, patternPick: { label: 'p', query: 'q' } })).toBe(true);
    expect(logsScopeAvailable('pattern', { ...base, pattern: 'oom' })).toBe(true);
    expect(logsScopeAvailable('service', { ...base, service: undefined })).toBe(false);
    expect(logsScopeAvailable('query', {})).toBe(true);
  });
});

describe('defaultLogsScope', () => {
  it('selected row → rows (any surface)', () => {
    expect(defaultLogsScope({ ...base, rows: [row] }, 'logs')).toBe('rows');
    expect(defaultLogsScope({ ...base, rows: [row], patternPick: { label: 'p', query: 'q' } }, 'patterns')).toBe('rows');
  });
  it('patterns view → pattern scope with or without a selection (Bu desen / Bu kapsamdaki desenler)', () => {
    expect(defaultLogsScope({ ...base, patternPick: { label: 'p', query: 'q' } }, 'patterns')).toBe('pattern');
    expect(defaultLogsScope(base, 'patterns')).toBe('pattern');
  });
  it('logs view → query otherwise', () => {
    expect(defaultLogsScope(base, 'logs')).toBe('query');
    expect(defaultLogsScope({ ...base, patternPick: { label: 'p', query: 'q' } }, 'logs')).toBe('query');
  });
  it('service tab → query with an on-screen filter, service without', () => {
    expect(defaultLogsScope(base, 'service-tab', ['query', 'service'])).toBe('query');
    expect(defaultLogsScope({ ...base, search: '', severity: 0 }, 'service-tab', ['query', 'service'])).toBe('service');
  });
  it('never picks a scope that is not offered', () => {
    expect(defaultLogsScope({ ...base, rows: [row] }, 'service-tab', ['query', 'service'])).toBe('query');
  });
});

describe('logsExplainPayload — the context each scope sends', () => {
  const ctx: LogsExplainContext = { ...base, cluster: 'c1', team: 't1', mine: true, traceId: 'a'.repeat(32), lang: 'lucene', pattern: 'oom', rows: [row], patternPick: { label: 'db pool wait', query: 'body:"db pool"' } };
  it('query: whole screen filter, no rows', () => {
    const p = logsExplainPayload('query', ctx);
    expect(p).toMatchObject({ scope: 'query', service: 'svc-a', cluster: 'c1', env: 'prod', search: 'timeout', severity: 17, team: 't1', mine: true, lang: 'lucene', pattern: 'oom' });
    expect(p.rows).toBeUndefined();
  });
  it('rows: same filter + the selected rows', () => {
    expect(logsExplainPayload('rows', ctx).rows).toEqual([row]);
  });
  it('pattern: search narrowed to the pattern (AND), template label, no team/mine/rows', () => {
    const p = logsExplainPayload('pattern', ctx);
    expect(p.search).toBe('timeout AND (body:"db pool")');
    expect(p.patternLabel).toBe('db pool wait');
    expect(p.pattern).toBe('oom');
    expect(p.team).toBeUndefined();
    expect(p.mine).toBeUndefined();
    expect(p.rows).toBeUndefined();
  });
  it('service: service + env + cluster + window only (search / level dropped)', () => {
    expect(logsExplainPayload('service', ctx)).toEqual({ scope: 'service', service: 'svc-a', cluster: 'c1', env: 'prod', fromNs: base.fromNs, toNs: base.toNs });
  });
});

describe('pattern scope without a selection = old A11', () => {
  it('label, payload without focus, no pattern chip', () => {
    expect(logsScopeLabel('pattern', 'tr', base)).toBe('Bu kapsamdaki desenler');
    expect(logsScopeLabel('pattern', 'en', base)).toBe('Patterns in this scope');
    expect(logsScopeLabel('pattern', 'tr', { ...base, patternPick: { label: 'p', query: 'q' } })).toBe('Bu desen');
    const p = logsExplainPayload('pattern', base);
    expect(p).toEqual({ scope: 'pattern', service: 'svc-a', env: 'prod', severity: 17, search: 'timeout', fromNs: base.fromNs, toNs: base.toNs });
    expect(logsExplainChips('pattern', base, 'tr').on.some(c => c.startsWith('desen'))).toBe(false);
    expect(logsExplainIntent('pattern', base, 'tr').userText.startsWith('Logları açıkla · Bu kapsamdaki desenler · ')).toBe(true);
  });
});

describe('logsExplainChips — service scope filter note', () => {
  it('service scope lists the on-screen search and level as NOT carried', () => {
    const c = logsExplainChips('service', base, 'tr');
    expect(c.off).toEqual(['arama "timeout"', 'seviye ≥ ERROR']);
    expect(c.on).not.toContain('arama "timeout"');
  });
  it('query scope carries them; nothing is struck', () => {
    const c = logsExplainChips('query', base, 'tr');
    expect(c.on).toEqual(expect.arrayContaining(['arama "timeout"', 'seviye ≥ ERROR', 'servis svc-a', 'env prod']));
    expect(c.off).toEqual([]);
  });
  it('without a filter the service scope strikes nothing', () => {
    expect(logsExplainChips('service', { ...base, search: '', severity: 0 }, 'tr').off).toEqual([]);
  });
});

describe('logsExplainIntent', () => {
  it('user turn states the scope and the context; ask carries kind/id/payload', () => {
    const x = logsExplainIntent('rows', { ...base, rows: [row] }, 'tr');
    expect(x.userText.startsWith('Logları açıkla · Seçili satırlar · 1 seçili satır · servis svc-a')).toBe(true);
    expect(x.explainAsk).toMatchObject({ kind: 'logs', id: 'rows', src: 'logs' });
    expect(x.explainAsk.logs?.rows).toHaveLength(1);
  });
  it('EN catalogue', () => {
    expect(logsExplainIntent('service', base, 'en').userText.startsWith('Explain logs · Service logs · service svc-a')).toBe(true);
  });
});

describe('LOGS_EXPLAIN_PARITY', () => {
  it('maps all four old entries to a scope; every scope is reachable', () => {
    expect(LOGS_EXPLAIN_PARITY.map(p => p.old.match(/A1[0-3]/)?.[0])).toEqual(['A10', 'A11', 'A12', 'A13']);
    const reached = new Set(LOGS_EXPLAIN_PARITY.flatMap(p => p.now));
    for (const s of LOGS_EXPLAIN_SCOPES) expect(reached.has(s)).toBe(true);
  });
});

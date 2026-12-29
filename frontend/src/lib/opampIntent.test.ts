import { describe, expect, it, vi } from 'vitest';
import { diffLines, EMPTY_INTENT_FORM, formFromIntent, intentFromForm } from './opampIntent';
import type { OpampIntent } from './types';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

describe('opampIntent', () => {
  it('niyet → form → niyet aynı kalır; boş liste ile "alan yok" ayrı', () => {
    const cases: OpampIntent[] = [
      {},
      { agent: 'off' },
      { receivers: { windowseventlog: [] }, exclude: [] },
      { agent: 'on', instrumentation: 'auto', collectionInterval: '30s',
        receivers: { hostmetrics: 'on', windowsperfcounters: 'off', iis: 'on', windowseventlog: ['Application', 'System'] },
        exclude: ['svc:Legacy*'], serviceNames: { 'svc:Order=X': 'order-service' } },
    ];
    for (const c of cases) expect(intentFromForm(formFromIntent(c))).toEqual({ intent: c, error: '' });
  });

  it('bozuk satırları söyler', () => {
    expect(intentFromForm({ ...EMPTY_INTENT_FORM, serviceNames: 'svc:A' }).error).toContain('svc:A');
    expect(intentFromForm({ ...EMPTY_INTENT_FORM, serviceNames: 'svc:A = a\nsvc:A = b' }).error).toContain('iki kez');
    expect(intentFromForm({ ...EMPTY_INTENT_FORM, channelMode: 'list' }).error).not.toBe('');
  });

  it('satır farkı', () => {
    expect(diffLines('a\nb\nc\n', 'a\nx\nc\n').map(l => l.kind[0] + l.text)).toEqual(['sa', 'db', 'ax', 'sc']);
    expect(diffLines('', 'a\n')).toEqual([{ kind: 'add', text: 'a' }]);
    expect(diffLines('a\n', 'a\n')).toEqual([{ kind: 'same', text: 'a' }]);
  });
});

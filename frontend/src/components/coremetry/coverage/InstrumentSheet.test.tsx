// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { CoverageWorkload } from '@/lib/types';
import { t } from '@/lib/i18n';
import { TR } from '@/lib/i18n.tr';
import { EN } from '@/lib/i18n.en';
import { InstrumentSheet, type InstrumentSheetProps } from './InstrumentSheet';

const state = vi.hoisted(() => ({ row: null as unknown, lang: 'tr' as 'tr' | 'en' }));
const copy = vi.hoisted(() => vi.fn(async (_s: string) => true));
vi.mock('@/lib/clipboard', () => ({ copyToClipboard: copy }));
vi.mock('@/lib/i18n', async orig => ({ ...await orig<typeof import('@/lib/i18n')>(), useLang: () => state.lang }));
vi.mock('@/lib/queries', () => ({
  useCoverageWorkloads: () => ({ data: { items: state.row ? [state.row] : [] }, isPending: false, isError: false, isFetching: false, refetch: vi.fn() }),
}));

const ID = 'wl:c-1/shop/Deployment/web';
const row = (over: Partial<CoverageWorkload> = {}): CoverageWorkload => ({
  id: ID, clusterId: 'c-1', cluster: 'edge', namespace: 'shop', kind: 'Deployment', name: 'web', pods: 2,
  signals: { trace: 'no', metric: 'no', log: 'unknown' }, services: [], status: 'none', ...over,
});

let host: HTMLDivElement; let root: Root;
beforeEach(() => {
  (globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  state.lang = 'tr'; state.row = row(); copy.mockClear();
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
});
afterEach(() => { act(() => root.unmount()); host.remove(); });

function show(over: Partial<InstrumentSheetProps> = {}) {
  act(() => root.render(
    <MemoryRouter><InstrumentSheet id={ID} appLang="" onAppLang={() => {}} onClose={() => {}}
      sources={[{ clusterId: 'c-1', cluster: 'edge', spanCluster: 'edge-spans', state: 'ok', workloads: 1, derived: 0, derivedRatio: 0 }]} {...over} /></MemoryRouter>));
  return document.body.textContent ?? '';
}

describe('InstrumentSheet', () => {
  it('dil seçilmeden komut yok, dil ön seçili değil', () => {
    const txt = show();
    expect(txt).toContain(t('coverage.how.needLang', 'tr'));
    expect(txt).not.toContain('kubectl patch');
    expect(document.querySelectorAll('[role="radio"][aria-checked="true"]')).toHaveLength(0);
    expect(txt).toContain('http://<COLLECTOR-ADRESI>:4318');
    expect(txt).toContain('k8s.cluster.name: "edge-spans"');
  });

  it.each(['tr', 'en'] as const)('%s: komut + yeniden başlatma uyarısı, kopyalanan metin görünenle aynı', async lang => {
    state.lang = lang;
    const txt = show({ appLang: 'java' });
    expect(txt).toContain(t('coverage.how.restart', lang));
    const label = t('coverage.how.cmdLabel', lang);
    const pre = document.querySelector(`pre[aria-label="${label}"]`)!;
    expect(pre.textContent).toMatch(/^kubectl patch deployment web -n shop /);
    const btn = [...document.querySelectorAll('button')].find(b => b.getAttribute('aria-label')?.startsWith(`${label}:`))!;
    await act(async () => { btn.click(); });
    expect(copy).toHaveBeenCalledWith(pre.textContent);
  });

  it('türetilmiş tür sorulur, bilinmeyen türde komut üretilmez', () => {
    state.row = row({ kind: 'Derived' });
    expect(show({ appLang: 'java' })).toContain(t('coverage.how.needKind', 'tr'));
    state.row = row({ kind: 'Rollout' });
    const txt = show({ appLang: 'java' });
    expect(txt).not.toContain('kubectl patch');
    expect(txt).toContain('inject-java');
  });

  it('durum kapsama okumasından gelir', () => {
    expect(show()).toContain(t('coverage.how.st.none', 'tr'));
    state.row = row({ signals: { trace: 'yes', metric: 'no', log: 'unknown' } });
    expect(show()).toContain(t('coverage.how.st.arrived', 'tr'));
    state.row = row({ signals: { trace: 'unknown', metric: 'unknown', log: 'unknown' } });
    expect(show()).toContain(t('coverage.how.st.unknown', 'tr'));
  });

  it('okumada olmayan iş yükü açıkça söylenir', () => {
    state.row = null;
    expect(show()).toContain(t('coverage.how.notFound', 'tr'));
  });

  it('TR ve EN anahtarları ve yer tutucuları eş', () => {
    const pick = (c: Record<string, string>) => Object.fromEntries(Object.entries(c)
      .filter(([k]) => k.startsWith('coverage.how.')).map(([k, v]) => [k, (v.match(/\{\w+\}/g) ?? []).sort().join()]));
    expect(pick(TR)).toEqual(pick(EN));
  });
});

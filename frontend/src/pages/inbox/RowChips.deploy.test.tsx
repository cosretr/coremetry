// @vitest-environment jsdom
//
// v0.10.2564 (operatör kuralı) — deploy çipinin sürümü konteyner imaj tag'idir;
// sunucu tag'i bilmiyorsa sürüm boş gelir ve çip yalnız "deploy" der (eski
// "deploy 2.1.6.Final-redhat-00001" sızıntısı). Uzun tag kendi sınıfıyla
// kesilir, tam metin title'da.
import { describe, it, expect, vi } from 'vitest';

vi.mock('uplot', () => ({ default: function UPlot() {} })); // InboxCells → ProblemDetail zinciri
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router';
import { RowChips } from './InboxCells';
import type { InboxItem } from '@/lib/types';

function chip(version: string) {
  const it = { kind: 'problem', id: 'p-1', service: 'svc-a', startedAt: 0,
    recentDeploy: { version, timeUnixNs: 1_700_000_000e9, ageSeconds: 60 } } as unknown as InboxItem;
  const div = document.createElement('div');
  div.innerHTML = renderToStaticMarkup(<MemoryRouter><RowChips it={it} real={false} /></MemoryRouter>);
  return div.querySelector('.triage-deploy-chip') as HTMLElement | null;
}

describe('RowChips deploy chip (v0.10.2564)', () => {
  it('shows the image tag when known, full text in title', () => {
    const c = chip('release.20261205.1');
    expect(c?.textContent).toContain('deploy release.20261205.1');
    expect(c?.getAttribute('title')).toContain('svc-a release.20261205.1');
  });
  it('reads just "deploy" without a tag — no version string at all', () => {
    const c = chip('');
    expect(c?.textContent?.trim()).toBe('⟳ deploy');
    expect(c?.getAttribute('title')).toMatch(/^svc-a — /);
  });
});

// @vitest-environment jsdom
// PipelineTab.render.test.tsx — Faz 2 dilim 1 R14. ui/ DataTable kancası →
// coremetry DataTable, Modal → coremetry/overlay Dialog geçişinin davranış
// pini (işaretlemeden bağımsız: rol/etiket/metin):
//   - kural satırı kolonları basılır (ad, tür rozeti, yüklem + AND koşulu);
//   - "Enabled" kutusu tersini upsert eder (gövde kuralın tamamı);
//   - "+ New rule" gerçek bir diyalog açar (role=dialog + başlık), Cancel kapatır.
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import type { PipelineRule } from '@/lib/api';
import { ConfirmGate } from '@/components/coremetry/Confirm';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const RULE: PipelineRule = {
  id: 'r1', name: 'drop health', kind: 'drop', signal: 'spans', enabled: true,
  when: { key: 'http.route', op: '=~', value: '^/health' },
  and: [{ key: 'metric', op: '=', value: 'http.server.duration' }],
} as PipelineRule;

const h = vi.hoisted(() => ({
  upsert: vi.fn(async () => ({})),
  save: vi.fn(async (s: { mode: string; keepPercent: number; fullDays: number }) => ({ ...h.status, settings: s })),
  retention: vi.fn(async () => ({})),
  rules: vi.fn(),
  status: {
    settings: { mode: 'off', keepPercent: 10, fullDays: 1 }, days: [], bandDays: 28, pending: 28, generated: 1, retentionDays: 30,
    totals: { days: 0, spans: 0, bytes: 0, traces: 0, keepTraces: 0, keepSpans: 0, bytesSaved: 0, byClass: {} },
    run: { days: [] as unknown[], doneDays: 0, bytesSaved: 0 },
  },
}));
vi.mock('@/lib/api', () => ({
  apiErrorDetail: (e: unknown) => ({ message: String(e) }),
  api: {
    traceThinningStatus: async () => h.status,
    traceThinningSave: h.save,
    putRetention: h.retention,
    listPipelineRules: async () => { h.rules(); return { rules: [RULE] }; },
    upsertPipelineRule: h.upsert,
    deletePipelineRule: async () => ({}),
    getMetricExclusions: async () => ({ rules: [] }),
    putMetricExclusions: async () => ({ rules: [] }),
    // v0.10.2430 — SamplingWeightPanel (same tab).
    ingestSampling: async () => ({
      settings: { mode: 'off', defaultWeight: 1, rules: [] }, columnStored: true,
      pod: { host: 'h', ingestRole: true, tally: [], overflow: 0 },
    }),
  },
}));

import { PipelineTab } from './PipelineTab';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let host: HTMLDivElement | null = null; let root: Root | null = null;
async function render(advanced = true): Promise<HTMLElement> {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  await act(async () => { root!.render(<QueryClientProvider client={new QueryClient()}><MemoryRouter><ConfirmGate><PipelineTab /></ConfirmGate></MemoryRouter></QueryClientProvider>); });
  await act(async () => { await new Promise(r => setTimeout(r, 0)); });
  if (advanced) {
    await act(async () => { btn('Gelişmiş').click(); });
    await act(async () => { await new Promise(r => setTimeout(r, 0)); });
  }
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); }); host?.remove(); root = null; host = null;
  h.upsert.mockClear(); h.save.mockClear(); h.retention.mockClear(); h.rules.mockClear();
});
const btn = (txt: string) => [...document.querySelectorAll('button')].find(b => b.textContent?.trim() === txt)!;

describe('PipelineTab — coremetry DataTable + Dialog', () => {
  it('kural satırı: ad, DROP rozeti, yüklem ve AND koşulu', async () => {
    const el = await render();
    const row = [...el.querySelectorAll('tbody tr')].find(tr => tr.textContent?.includes('drop health'));
    expect(row, 'kural satırı yok').toBeTruthy();
    expect(row!.textContent).toContain('DROP');
    expect(row!.textContent).toContain('http.route =~ "^/health"');
    expect(row!.textContent).toContain('AND metric = "http.server.duration"');
  });

  it('Enabled kutusu tersini upsert eder', async () => {
    const el = await render();
    const cb = el.querySelector<HTMLElement>('[role="checkbox"][aria-label="drop health enabled"]')!;
    expect(cb.getAttribute('aria-checked')).toBe('true');
    await act(async () => { cb.click(); });
    expect(h.upsert).toHaveBeenCalledTimes(1);
    expect(h.upsert.mock.calls[0]).toEqual([{ ...RULE, enabled: false }]);
  });

  it('"+ New rule" diyalog açar, Cancel kapatır', async () => {
    await render();
    await act(async () => { btn('+ New rule').click(); });
    const dlg = document.querySelector('[role="dialog"]');
    expect(dlg, 'diyalog yok').toBeTruthy();
    expect(dlg!.textContent).toContain('New pipeline rule');
    expect((document.getElementById([...dlg!.querySelectorAll('label')].find(l => l.textContent === 'Rule name')!.htmlFor) as HTMLInputElement).required).toBe(true);
    await act(async () => { btn('Cancel').click(); });
    await act(async () => { await new Promise(r => setTimeout(r, 0)); });
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });
});

const field = (label: string) => document.getElementById([...document.querySelectorAll('label')].find(l => l.textContent === label)!.htmlFor) as HTMLInputElement;
const type = async (label: string, v: string) => {
  const el = field(label);
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(el, v);
    el.dispatchEvent(new Event('input', { bubbles: true }));
  });
};
const tick = () => act(async () => { await new Promise(r => setTimeout(r, 0)); });
// CI'da (2026-12-18, shard 1/4) onay penceresi tek tick'te DOM'a girmedi ve
// test null okudu; pencere ve düğmesi görünene kadar beklenir.
const dialog = async () => {
  await vi.waitFor(async () => { await tick(); expect(document.querySelector('[role="alertdialog"],[role="dialog"]')).not.toBeNull(); }, { timeout: 4000 });
  return document.querySelector('[role="alertdialog"],[role="dialog"]')!;
};
const btnWhenReady = async (txt: string) => {
  await vi.waitFor(async () => { await tick(); expect(btn(txt)).toBeTruthy(); }, { timeout: 4000 });
  return btn(txt);
};

describe('PipelineTab — trace saklama kartı', () => {
  it('açılışta yalnız kart: gelişmiş ayarlar kapalı ve okunmaz', async () => {
    const el = await render(false);
    expect(field('İlk kaç gün %100').value).toBe('1');
    expect(field('Sonraki günler (%)').value).toBe('10');
    expect(field('Toplam saklama (gün)').value).toBe('30');
    expect(el.textContent).toContain('Kapalı: bütün trace');
    expect(btn('+ New rule')).toBeUndefined();
    expect(h.rules).not.toHaveBeenCalled();
    expect(btn('Kaydet').disabled).toBe(true);
  });

  it('açmak onay ister: vazgeçince hiçbir şey gitmez, onaylayınca confirmDelete gider', async () => {
    await render(false);
    await act(async () => { btn('Açık').click(); });
    await act(async () => { btn('Kaydet').click(); });
    const dlg = await dialog();
    expect(dlg.textContent).toContain('geri getirilemez');
    expect(dlg.textContent).toContain('%10');
    await act(async () => { [...dlg.querySelectorAll('button')].find(b => b.textContent !== 'Kaydet ve sil')!.click(); });
    await tick();
    expect(h.save).not.toHaveBeenCalled();
    await act(async () => { btn('Kaydet').click(); });
    const confirmBtn = await btnWhenReady('Kaydet ve sil');
    await act(async () => { confirmBtn.click(); });
    await tick();
    expect(h.save.mock.calls).toEqual([[{ mode: 'on', keepPercent: 10, fullDays: 1, confirmDelete: true }]]);
    expect(h.retention).not.toHaveBeenCalled();
  });

  it('yalnız ölçmek onaysız kaydedilir; saklama süresi değişince Spans ayarı yazılır', async () => {
    await render(false);
    await act(async () => { btn('Yalnız ölç').click(); });
    await type('Toplam saklama (gün)', '45');
    await act(async () => { btn('Kaydet').click(); });
    await tick();
    expect(document.querySelector('[role="alertdialog"]')).toBeNull();
    expect(h.save.mock.calls).toEqual([[{ mode: 'shadow', keepPercent: 10, fullDays: 1 }]]);
    expect(h.retention.mock.calls).toEqual([[{ spans: '45d', logs: '', metrics: '', profiles: '' }]]);
  });

  it('geçersiz yüzde alanın altında söylenir, kaydedilemez', async () => {
    const el = await render(false);
    await type('Sonraki günler (%)', '0');
    expect(el.textContent).toContain('1 ile 100 arasında olmalı');
    expect(btn('Kaydet').disabled).toBe(true);
  });
});

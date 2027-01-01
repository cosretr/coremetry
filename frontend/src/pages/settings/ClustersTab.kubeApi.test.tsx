// @vitest-environment jsdom
// Remote Cluster kaydının "OpenShift API" bölümü: saklı token yankılanmaz ve boş
// girdi onu korur; silme açıkça gider; eski pod'un satırı düzenlenemez;
// adres değişince form söyler; "Dene" yalnız olayları düz cümleyle yazar.
import '@/test/radixJsdom';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ClusterKubeApiTestInput, ClusterKubeApiTestResult, ThanosSettingsInput, ThanosSnapshot } from '@/lib/types';

const A = 'https://api.cluster-a.example.invalid:6443';
const { getThanosSettings, putThanosSettings, clusterKubeApiTest } = vi.hoisted(() => {
  const snap = {
    clusters: [
      // Sunucu token'ı hiç göndermez; gönderirse de forma girmemeli.
      { id: 'c-aaaaaaaa', name: 'cluster-a', url: 'http://thanos-a.example.invalid', hasToken: false, enabled: true, authType: 'none',
        apiServerUrls: ['https://api.cluster-a.example.invalid:6443'],
        kubeApiEnabled: true, kubeApiHasToken: true, kubeApiToken: 'LEAKED-SECRET', kubeApiCaCert: 'PEM-A' },
      // Eski pod'un yanıtı: kubeApi* alanları yok.
      { id: 'c-bbbbbbbb', name: 'cluster-b', url: 'http://thanos-b.example.invalid', hasToken: false, enabled: true, authType: 'none',
        apiServerUrls: ['https://api.cluster-b.example.invalid:6443'] },
    ],
  } as unknown as ThanosSnapshot;
  return {
    getThanosSettings: vi.fn(async () => snap),
    putThanosSettings: vi.fn(async (_s: ThanosSettingsInput) => snap),
    clusterKubeApiTest: vi.fn(async (_b: ClusterKubeApiTestInput): Promise<ClusterKubeApiTestResult> => ({ access: [
      { resource: 'events', ok: true, status: 200 },
    ] })),
  };
});
vi.mock('@/lib/api', () => ({ api: { getThanosSettings, putThanosSettings, clusterKubeApiTest, getArgoCDSettings: async () => { throw new Error('503'); } } }));
vi.mock('@/lib/queries', () => ({ useClusters: () => ({ data: ['cluster-a', 'cluster-b'] }) }));
vi.mock('./SpanClusterValuesPanel', () => ({ SpanClusterValuesPanel: () => null }));
vi.mock('./K8sEventsCard', () => ({ K8sEventsCard: () => null }));
vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig()));

import { ClustersTab } from './ClustersTab';
import { kubeAccessLines, kubeErrorText, kubeTestFailure } from './kubeApiFields';
import { K8S_EVENTS_KEY } from './k8sEventsText';
import { TR } from '@/lib/i18n.tr';
import { EN } from '@/lib/i18n.en';
import { COSRE_REPO_ROOT } from '@/test/cosreSse';

const CODES = ['disabled', 'off', 'table', 'store', 'waiting', 'api_error', 'unreachable', 'no_permission', 'token_expired', 'unknown_ca', 'redirect', 'token_ref', 'no_address',
  'cert_host', 'cert_expired', 'not_tls', 'dns', 'timeout', 'refused', 'bad_token', 'bad_ca'];

let qc = new QueryClient();
let host: HTMLDivElement | null = null; let root: Root | null = null;
const tick = async () => { await act(async () => { await new Promise(r => setTimeout(r, 20)); }); };
async function render() {
  qc = new QueryClient();
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root!.render(<MemoryRouter><QueryClientProvider client={qc}><ClustersTab /></QueryClientProvider></MemoryRouter>); });
  await tick();
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); }); host?.remove(); root = null; host = null;
  putThanosSettings.mockClear(); clusterKubeApiTest.mockClear();
});
const card = (el: HTMLElement, name: string) => el.querySelector<HTMLElement>(`[role="group"][aria-label="${name} kaydı"]`)!;
const section = (el: HTMLElement, name: string) => card(el, name).querySelector<HTMLElement>('[data-testid="kube-api"]')!;
const pw = (s: HTMLElement) => s.querySelector<HTMLInputElement>('input[type="password"]')!;
const button = (el: HTMLElement, text: string) => [...el.querySelectorAll('button')].find(b => b.textContent?.trim() === text)!;
const click = async (b: HTMLElement) => { act(() => { b.click(); }); await tick(); };
function setValue(ctl: HTMLInputElement | HTMLTextAreaElement, text: string) {
  const proto = ctl instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
  act(() => {
    Object.getOwnPropertyDescriptor(proto, 'value')!.set!.call(ctl, text);
    ctl.dispatchEvent(new Event('input', { bubbles: true }));
  });
}
async function save(el: HTMLElement) {
  await click(button(el, 'Kaydet'));
  expect(putThanosSettings).toHaveBeenCalledTimes(1);
  return JSON.parse(JSON.stringify(putThanosSettings.mock.calls[0][0].clusters)) as Record<string, unknown>[];
}

describe('ClustersTab — OpenShift API bölümü', () => {
  it('saklı token yankılanmaz, "kayıtlı" yazar; dokunulmadan kaydetmek onu korur, eski pod satırında alan gitmez', async () => {
    const el = await render();
    const s = section(el, 'cluster-a');
    expect(el.innerHTML).not.toContain('LEAKED-SECRET');
    expect(pw(s).value).toBe('');
    expect(s.textContent).toContain('· kayıtlı');
    expect(s.textContent).toContain('Kubernetes olayları bu adresten okunur');
    expect(s.textContent, 'rollout okunmuyor, söz verilmez').not.toMatch(/rollout/i);
    expect(s.textContent).toContain(`Adres: ${A}`);
    expect(pw(section(el, 'cluster-b')), 'kapalı ve boş kayıtta alanlar görünmez').toBeNull();
    const sent = await save(el);
    expect(sent[0]).toMatchObject({ kubeApiEnabled: true, kubeApiToken: '', kubeApiTokenRef: '', kubeApiCaCert: 'PEM-A', kubeApiInsecure: false });
    expect(sent[0]).not.toHaveProperty('kubeApiClearToken');
    expect(Object.keys(sent[1]).filter(k => k.startsWith('kubeApi'))).toEqual([]);
  });

  it('eski pod satırı düzenlenemez ve neden yazar; kaydetmek saklı CA / referansı silmez', async () => {
    const el = await render();
    const s = section(el, 'cluster-b');
    const box = s.querySelector<HTMLButtonElement>('[role="checkbox"]')!;
    expect(box.disabled).toBe(true);
    expect(s.textContent).toContain('eski sürümde çalışan');
    await click(box);
    expect(pw(s)).toBeNull();
    expect(Object.keys((await save(el))[1]).filter(k => k.startsWith('kubeApi'))).toEqual([]);
  });

  it('kaydetmek olay kartının durumunu geçersizler', async () => {
    const el = await render();
    qc.setQueryData(K8S_EVENTS_KEY, {});
    expect(qc.getQueryState(K8S_EVENTS_KEY)?.isInvalidated).toBe(false);
    await save(el);
    expect(qc.getQueryState(K8S_EVENTS_KEY)?.isInvalidated).toBe(true);
  });

  it('token referansı varken adres değişince token istenmez', async () => {
    const el = await render();
    const ref = section(el, 'cluster-a').querySelector<HTMLInputElement>('input[placeholder^="env:"]')!;
    setValue(ref, 'env:COREMETRY_KUBE_TOKEN_A');
    setValue(card(el, 'cluster-a').querySelector('textarea')!, 'https://api.cluster-x.example.invalid');
    expect(section(el, 'cluster-a').textContent).not.toContain("token'ı yeniden girin");
    setValue(ref, '');
    expect(section(el, 'cluster-a').textContent).toContain("token'ı yeniden girin");
  });

  it('erişim açıkken http adresi alan hatasıdır ve kaydedilmez; erişim kapanınca sorun olmaz', async () => {
    const el = await render();
    const urls = card(el, 'cluster-a').querySelector('textarea')!;
    setValue(urls, 'http://api.cluster-a.example.invalid:6443');
    expect(urls.getAttribute('aria-invalid')).toBe('true');
    expect(card(el, 'cluster-a').textContent).toContain('https:// ile başlamalı');
    expect(button(section(el, 'cluster-a'), 'Dene').disabled).toBe(true);
    await click(button(el, 'Kaydet'));
    expect(putThanosSettings).not.toHaveBeenCalled();
    await click(section(el, 'cluster-a').querySelector<HTMLElement>('[role="checkbox"]')!);
    expect(card(el, 'cluster-a').textContent).not.toContain('https:// ile başlamalı');
    await save(el);
  });

  it('silme açıkça istenir ve geri alınabilir', async () => {
    const el = await render();
    const s = section(el, 'cluster-a');
    await click(button(s, "Kayıtlı token'ı sil"));
    expect(s.textContent).toContain('Kaydedince kayıtlı token silinecek.');
    await click(button(s, 'Silmekten vazgeç'));
    expect(s.textContent).toContain('· kayıtlı');
    await click(button(s, "Kayıtlı token'ı sil"));
    expect((await save(el))[0].kubeApiClearToken).toBe(true);
  });

  it('ilk adres değişince token yeniden istenir; aynı adresin başka yazımı uyarmaz', async () => {
    const el = await render();
    const urls = card(el, 'cluster-a').querySelector('textarea')!;
    const moved = 'Kayıtlı token yeni adrese gönderilmez';
    setValue(urls, 'HTTPS://API.cluster-a.example.invalid/');
    expect(section(el, 'cluster-a').textContent).not.toContain(moved);
    setValue(urls, 'https://api.cluster-x.example.invalid');
    expect(section(el, 'cluster-a').textContent).toContain(moved);
    setValue(pw(section(el, 'cluster-a')), 'new-tok');
    expect(section(el, 'cluster-a').textContent).not.toContain(moved);
  });

  it('"Dene": formdaki değerler gider, sonuç yalnız olaylar; alan değişince sonuç kalkar', async () => {
    const el = await render();
    const s = section(el, 'cluster-a');
    await click(button(s, 'Dene'));
    expect(clusterKubeApiTest).toHaveBeenCalledWith({ id: 'c-aaaaaaaa', url: A, token: '', tokenRef: '', caCert: 'PEM-A', insecure: false });
    const status = s.querySelector('[role="status"]')!;
    expect([...status.children].map(c => c.textContent)).toEqual(['Olaylar: okunuyor']);
    expect(putThanosSettings).not.toHaveBeenCalled();
    setValue(pw(s), 'other');
    expect(status.children).toHaveLength(0);
  });

  it('"Dene" nedeni koddan okunur, sunucu metni yalnız yedek; tek satır', () => {
    const ev = (o: object) => [{ resource: 'events', ok: false, error: 'HAM METİN', ...o }];
    const text = (r: ClusterKubeApiTestResult) => kubeAccessLines(r).map(l => l.text);
    expect(text({ access: ev({ errorCode: 'token_expired', status: 401 }) })).toEqual(['Olaylar: okunamadı, token geçersiz ya da süresi dolmuş (HTTP 401)']);
    expect(text({ access: [], error: 'HAM METİN', errorCode: 'unknown_ca' })).toEqual(['Olaylar: okunamadı, sunucu sertifikası tanınmıyor, CA sertifikasını ekleyin']);
    expect(text({ access: ev({}) })).toEqual(['Olaylar: okunamadı, HAM METİN']);
  });

  it('"Dene": token yoksa istek gitmez; reddedilen istekte kod konuşur, kod yoksa sunucu metni', async () => {
    const el = await render();
    const s = section(el, 'cluster-a');
    await click(button(s, "Kayıtlı token'ı sil"));
    await click(button(s, 'Dene'));
    expect(clusterKubeApiTest).not.toHaveBeenCalled();
    expect(s.querySelector('[role="status"]')!.textContent).toBe('Önce token ya da token referansı girin.');
    expect(kubeTestFailure(new Error('HTTP 400: {"error":"HAM","errorCode":"token_ref"}')).text).toBe('token ya da token referansı kullanılamıyor');
    expect(kubeTestFailure(new Error('HTTP 400: {"error":"HAM"}')).text).toBe('HAM');
  });

  it('her hata kodunun iki dilde metni var', () => {
    for (const code of CODES) for (const cat of [TR, EN]) expect(cat[`ui.m.k8sErr.${code}`], code).toBeTruthy();
    expect(CODES.every(c => kubeErrorText(c) !== '')).toBe(true);
    expect(kubeErrorText('bilinmeyen')).toBe('');
  });

  it('sunucuya ulaşılan hatalar bağlantı hatası diye yazılmaz; metinler birbirinden farklı', () => {
    for (const cat of [TR, EN]) {
      const texts = CODES.map(c => cat[`ui.m.k8sErr.${c}`]);
      expect(new Set(texts).size).toBe(CODES.length);
    }
    expect(kubeErrorText('cert_host')).toContain('sertifikası bu adı');
    expect(kubeTestFailure(new Error('HTTP 400: {"error":"HAM","errorCode":"bad_ca"}')).text).toBe(TR['ui.m.k8sErr.bad_ca']);
  });

  it('operatör belgesi kartın cümlelerini aynen taşır', () => {
    const doc = readFileSync(join(COSRE_REPO_ROOT, 'docs', 'operator', 'openshift-api.md'), 'utf8');
    // Kartın kendi durum satırı olanlar: kapalı kayıt, kapalı ayar, hazır olmayan tablo, bekleme.
    for (const c of [...CODES.filter(x => !['off', 'table', 'waiting'].includes(x)), 'no_token']) expect(doc, c).toContain(TR[`ui.m.k8sErr.${c}`]);
  });
});

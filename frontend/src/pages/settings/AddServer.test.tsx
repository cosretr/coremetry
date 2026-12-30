// @vitest-environment jsdom
// Sunucu ekle + Kurulum + "Veri gitmiyor". Sözleşme: yalnız yönetici görür;
// paket hazırlanamıyorsa nedeni yazılır ve indirme düğmesi çıkmaz; paketteki
// token ekrana, URL'ye ve depolamaya hiç düşmez; yoklama gizli sekmede durur,
// pencere kapanınca biter; sertifika yalnız istenince gönderilir.
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider, focusManager } from '@tanstack/react-query';
import { MemoryRouter, useLocation } from 'react-router';
import '@/test/radixJsdom';
import type { OpampAgent, OpampAgentDetail, OpampInstall } from '@/lib/types';

const auth = vi.hoisted(() => ({ role: 'admin' }));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { role: auth.role, email: `${auth.role}@example.test` } }) }));

import { AgentsTab } from './AgentsTab';
import { ConfirmGate } from '@/components/coremetry/Confirm';
import { deliveryReason, joinState } from './agentDelivery';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

const SECRET = 'cma_verysecrettokenvalue';
const INSTALL: OpampInstall = {
  settings: {
    collectorEndpoint: 'otel-collector.example.internal:4317', allowedDomains: ['example.internal'],
    coremetryEndpoint: 'https://coremetry.example.internal', proxy: '', noProxy: '',
    certificates: [{ subject: 'Example Root CA', notAfter: Date.now() + 9e10 }], ready: true,
  },
  packages: [
    { id: 'pkg_a', env: 'prep', fleet: 'web', createdBy: 'admin@example.test', createdAt: Date.now() - 1e6, expiresAt: Date.now() + 1e8, revoked: false, servers: 3 },
    { id: 'pkg_b', env: 'lab', createdBy: 'admin@example.test', createdAt: Date.now() - 1e9, expiresAt: Date.now() - 1e6, revoked: false, servers: 1 },
    { id: 'pkg_c', env: 'demo', createdBy: 'admin@example.test', createdAt: Date.now() - 2e9, expiresAt: Date.now() + 1e8, revoked: true, servers: 0 },
  ],
  ready: true, agentIncluded: true, listener: 'on',
};
const AGENT: OpampAgent = {
  uid: '01932b4c-5d6e-7f80-91a2-b3c4d5e6f708', host: 'win-app-01', kind: 'windows-agent', env: 'prep', serviceName: 'coremetry-windows-agent',
  version: '1.2.3', health: 'healthy', delivery: 'ok', connected: true, issueCount: 0, firstSeen: 1_700_000_000_000, lastSeen: 1_700_000_100_000,
};
const DETAIL: OpampAgentDetail = {
  found: true, ready: true, agent: { ...AGENT, health: 'no_data', delivery: 'failing' },
  deliveryError: 'rpc error: context deadline exceeded', deliverySince: 1_700_000_000_000, issues: [], events: [],
};

// Gerçek api.ts koşar, yalnız fetch sahte: "token URL'de değil" istek düzeyinde ölçülür.
let install: OpampInstall; let joined: OpampAgent[]; let packageStatus: number;
let calls: { url: string; method: string; body: string }[]; let loc = '';
const saved: string[] = []; const blobs: Blob[] = [];
const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status, headers: { 'Content-Type': 'application/json' } });
function serve(url: string, method: string): Response {
  if (url.includes('/api/admin/opamp/packages')) {
    if (method === 'DELETE') return json({ ok: true });
    if (packageStatus !== 200) return json({ error: 'paket hazırlanamadı' }, packageStatus);
    return new Response(`ZIP ${SECRET}`, { headers: {
      'Content-Type': 'application/zip', 'Content-Disposition': 'attachment; filename="coremetry-agent-prep-web.zip"', 'X-Coremetry-Package': 'pkg_new' } });
  }
  if (url.includes('/api/admin/opamp/install')) return json(method === 'PUT' ? { settings: install.settings } : install);
  if (url.includes('/api/environments')) return json({ environments: ['prep', 'prod'] });
  if (url.includes(`/api/opamp/agents/${AGENT.uid}`)) return json(DETAIL);
  if (url.includes('token=pkg_new')) return json({ items: joined, total: joined.length, counts: {}, ready: true, listener: 'on' });
  if (url.includes('/api/opamp/agents')) return json({ items: [], total: 0, counts: {}, ready: true, listener: 'on' });
  return json({});
}

let host: HTMLDivElement; let root: Root | null = null;
function Loc() { const l = useLocation(); loc = l.pathname + l.search; return null; }
function render(url = '/settings/agents', role = 'admin') {
  auth.role = role;
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root!.render(<MemoryRouter initialEntries={[url]}><Loc /><QueryClientProvider client={qc}><ConfirmGate><AgentsTab /></ConfirmGate></QueryClientProvider></MemoryRouter>); });
}
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'setTimeout', 'clearTimeout', 'Date'] });
  install = structuredClone(INSTALL); joined = []; packageStatus = 200; calls = []; saved.length = 0; blobs.length = 0;
  vi.stubGlobal('fetch', vi.fn(async (u: string, i?: RequestInit) => {
    calls.push({ url: String(u), method: i?.method ?? 'GET', body: String(i?.body ?? '') });
    return serve(String(u), i?.method ?? 'GET');
  }));
  URL.createObjectURL = (b: Blob | MediaSource) => { blobs.push(b as Blob); return 'blob:test'; };
  URL.revokeObjectURL = () => {};
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) { saved.push(this.download); });
});
afterEach(() => {
  act(() => { root?.unmount(); }); root = null; document.body.innerHTML = '';
  focusManager.setFocused(undefined);
  vi.useRealTimers(); vi.restoreAllMocks(); vi.unstubAllGlobals();
});
const tick = async (ms = 50) => { await act(async () => { await vi.advanceTimersByTimeAsync(ms); }); await act(async () => { await vi.advanceTimersByTimeAsync(5); }); };
const page = () => document.body.textContent ?? '';
const button = (label: string) => Array.from(document.querySelectorAll('button')).find(b => b.textContent?.trim() === label);
const press = async (label: string) => { act(() => { button(label)!.click(); }); await tick(); };
const field = (label: string) => {
  const l = Array.from(document.querySelectorAll('label')).find(x => x.textContent === label)!;
  return document.getElementById(l.htmlFor) as HTMLInputElement;
};
function change(el: HTMLInputElement | HTMLSelectElement, v: string) {
  const proto = Object.getPrototypeOf(el) as object;
  act(() => { Object.getOwnPropertyDescriptor(proto, 'value')!.set!.call(el, v); el.dispatchEvent(new Event(el.tagName === 'SELECT' ? 'change' : 'input', { bubbles: true })); });
}
const polls = () => calls.filter(c => c.url.includes('token=pkg_new')).length;
async function download() {
  render(); await tick();
  await press('Sunucu ekle');
  change(field('Ortam'), 'prep'); change(field('Grup'), 'web');
  await press('Paketi indir');
}

describe('Sunucu ekle', () => {
  it('paketi POST ile indirir, komutu gösterir; token ekranda, URL\'de ve depoda yok', async () => {
    await download();
    const post = calls.find(c => c.method === 'POST')!;
    expect(post.url).toMatch(/\/api\/admin\/opamp\/packages$/);
    expect(JSON.parse(post.body)).toEqual({ env: 'prep', fleet: 'web', days: 7 });
    expect(saved).toEqual(['coremetry-agent-prep-web.zip']);
    expect(await blobs[0].text()).toContain(SECRET); // dosyada var …
    expect(document.querySelector('[data-testid="install-command"]')?.textContent).toBe('.\\coremetry-agent.exe install');
    expect(page()).toContain('Sunucu bekleniyor');
    expect(document.documentElement.outerHTML).not.toContain('cma_very'); // … ekranda yok
    expect(calls.map(c => c.url).join(' ') + loc + window.location.href).not.toContain('cma_');
    expect(JSON.stringify({ ...localStorage, ...sessionStorage })).not.toContain('cma_');
  });

  it('sunucu bağlanınca görünür; yoklama 10 sn\'den sık değil, gizli sekmede durur, kapanınca biter', async () => {
    await download();
    const first = polls();
    expect(first).toBe(1);
    await tick(9_000);
    expect(polls()).toBe(first);
    focusManager.setFocused(false);
    await tick(35_000);
    expect(polls()).toBe(first);
    joined = [AGENT, { ...AGENT, uid: 'u2', host: 'win-app-02', health: 'no_data', delivery: 'failing' }, { ...AGENT, uid: 'u3', host: 'win-app-03', health: 'offline' }];
    await act(async () => { focusManager.setFocused(true); });
    await tick(10_100);
    expect(page()).toContain('3 sunucu bağlandı');
    expect(document.querySelector('[data-testid="joined-servers"]')?.textContent).toBe('win-app-01Veri geliyorwin-app-02Veri gitmiyorNe yapmalı?win-app-03ÇevrimdışıAyrıntı');
    await press('Bitti');
    const n = polls();
    await tick(40_000);
    expect(polls()).toBe(n);
  });

  it('"Ne yapmalı?" sunucunun çekmecesini açar, neden düz cümleyle yazılır', async () => {
    joined = [{ ...AGENT, health: 'no_data', delivery: 'failing' }];
    await download();
    await press('Ne yapmalı?');
    expect(loc).toContain(`agent=${AGENT.uid}`);
    expect(page()).toContain('Sunucu Collector\'a ulaşamıyor, yanıt gelmiyor.');
    expect(page()).toContain('Hata metni');
  });

  it.each([
    ['tablolar hazır değil', { ready: false }, 'Ajan tabloları henüz hazır değil'],
    ['ajan dosyası yok', { agentIncluded: false }, 'Windows ajanının dosyası yok'],
    ['adres yok', { settings: { ...INSTALL.settings, ready: false } }, 'Önce Collector ve Coremetry adresini girin'],
  ])('%s: neden yazılır, indirme yok', async (_n, patch, text) => {
    install = { ...install, ...patch };
    render(); await tick(); await press('Sunucu ekle');
    expect(page()).toContain(text);
    expect(button('Paketi indir')).toBeUndefined();
  });

  it('adres yoksa Kurulum bölümüne götürür', async () => {
    install.settings.ready = false;
    render(); await tick(); await press('Sunucu ekle'); await press('Kurulum ayarlarını aç');
    expect(loc).toContain('asub=install');
    expect(page()).toContain('Paketlere yazılan adresler');
  });

  it('sunucu hatası formda kalır; geçersiz ortam ve grup gönderilmez', async () => {
    packageStatus = 503;
    await download();
    expect(page()).toContain('Paket indirilemedi: paket hazırlanamadı');
    expect(saved).toEqual([]);
    change(field('Grup'), 'Web 1');
    expect(button('Paketi indir')!.disabled).toBe(true);
    change(field('Grup'), ''); change(field('Ortam'), '__other__'); change(field('Ortamın adı'), 'a b');
    expect(button('Paketi indir')!.disabled).toBe(true);
    change(field('Ortamın adı'), 'staging');
    expect(button('Paketi indir')!.disabled).toBe(false);
  });

  it.each(['viewer', 'editor'])('%s: düğme, Kurulum bölümü ve yönetici çağrısı yok; liste görünür', async role => {
    render('/settings/agents?asub=install', role); await tick();
    expect(button('Sunucu ekle')).toBeUndefined();
    expect(page()).not.toContain('Kurulum');
    expect(page()).toContain('Henüz OpAMP ile bağlanan ajan yok');
    expect(calls.some(c => c.url.includes('/admin/'))).toBe(false);
  });
});

describe('Kurulum', () => {
  it('paketler: durum, sunucu sayısı; iptal yalnız geçerlide ve onayla', async () => {
    render('/settings/agents?asub=install'); await tick();
    const row = (t: string) => Array.from(document.querySelectorAll('tr')).find(r => r.textContent?.includes(t))!;
    expect(row('prep / web').textContent).toContain('Geçerli');
    expect(row('lab').textContent).toContain('Süresi doldu');
    expect(row('demo').textContent).toContain('İptal edildi');
    expect(Array.from(document.querySelectorAll('button')).filter(b => b.textContent === 'İptal et')).toHaveLength(1);
    await press('İptal et');
    // Onay penceresi tembel yüklenir (gerçek import, sahte saatle ilerlemez).
    await act(async () => { await vi.dynamicImportSettled(); });
    await tick();
    expect(calls.some(c => c.method === 'DELETE')).toBe(false);
    expect(page()).toContain('3 sunucu bağlı kalır');
    await press('Paketi iptal et');
    expect(calls.find(c => c.method === 'DELETE')?.url).toMatch(/packages\/pkg_a$/);
  });

  it('sertifika: kayıtlı göstergesi; dokunulmazsa gönderilmez, kaldırınca boş gider', async () => {
    render('/settings/agents?asub=install'); await tick();
    expect(document.querySelector('[data-testid="install-cert"]')?.textContent).toContain('Kayıtlı: Example Root CA');
    expect(button('Kaydet')!.disabled).toBe(true);
    change(field('Vekil sunucu'), 'http://proxy.example.internal:3128');
    await press('Kaydet');
    const puts = () => calls.filter(c => c.method === 'PUT').map(c => JSON.parse(c.body) as Record<string, unknown>);
    expect(puts()[0]).toMatchObject({ proxy: 'http://proxy.example.internal:3128', allowedDomains: ['example.internal'] });
    expect('caPem' in puts()[0]).toBe(false);
    await press('Kaldır'); await press('Kaydet');
    expect(puts()[1].caPem).toBe('');
  });

  it('özel anahtar içeren dosya seçilmez', async () => {
    render('/settings/agents?asub=install'); await tick();
    const input = document.querySelector('input[type="file"]') as HTMLInputElement;
    Object.defineProperty(input, 'files', { value: [new File(['-----BEGIN PRIVATE KEY-----\nGIZLI'], 'ca.pem')], configurable: true });
    Object.defineProperty(input, 'value', { value: '', writable: true });
    act(() => { input.dispatchEvent(new Event('change', { bubbles: true })); });
    await tick();
    expect(page()).toContain('Dosyada özel anahtar var');
    expect(page()).not.toContain('GIZLI');
    expect(button('Kaydet')!.disabled).toBe(true);
  });

  it('ayar okunamazsa form çizilmez', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json({ error: 'okunamadı' }, 500)));
    render('/settings/agents?asub=install'); await tick();
    expect(page()).toContain('Kurulum ayarı okunamadı');
    expect(button('Kaydet')).toBeUndefined();
  });
});

describe('Veri gitmiyor nedeni', () => {
  it.each([
    ['dial tcp: lookup otel.example.internal: no such host', 'DNS'],
    ['connectex: No connection could be made because the target machine actively refused it.', 'reddediyor'],
    ['tls: failed to verify certificate: x509: certificate signed by unknown authority', 'sertifikasını tanımıyor'],
    ['answered 401 Unauthorized', 'kabul etmiyor'],
    ['answered with a web page: this is not a Collector address', 'Collector değil'],
    ['answered 503 Service Unavailable', 'çalışmıyor'],
    ['bilinmeyen', 'verisini almıyor'],
    [undefined, 'verisini almıyor'],
  ])('%s', (err, want) => { expect(deliveryReason(err).why).toContain(want); });

  it('başarısızlık sürerken sağlıklı görünen ajan için "geliyor" denmez', () => {
    expect(joinState({ ...AGENT, delivery: 'waiting' })?.label).toBe('İlk veri bekleniyor');
    expect(joinState({ ...AGENT, delivery: undefined })?.label).toBe('Bağlandı');
    expect(joinState({ ...AGENT, health: 'offline' })).toBeNull();
  });
});

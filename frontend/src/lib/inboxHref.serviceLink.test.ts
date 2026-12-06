// v0.10.1508 regresyon (operator-reported, prod): servis şeridi "4 açık konu"
// derken "Inbox'ta gör →" boş kuyruk açıyordu. Link ↔ Inbox süzgeci
// gidiş-dönüşü: linkin parametreleri Inbox'ın KENDİ codec'leriyle (aynı
// sabitler Inbox.tsx'ten okunur) çözülünce şeridin isteğiyle aynı kapsam
// çıkmalı — servis, open, TÜM öncelikler, Problems rozetinin türleri
// (v0.10.2482; önce TÜM türler), env YOK — ve bu, localStorage'da yapışkan
// bir env seçimi varken de doğru olmalı.
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { serviceInboxHref, serviceSignalsHref, serviceStripKinds } from './inboxHref';
import { decodeCsvSet } from './inboxUrl';
import { resolveEnv } from './useUrlEnv';

// v0.10.2170 (Problems S10) — sabitler pages/inbox/inboxFilters.ts'te.
const inboxSrc = ['Inbox.tsx', 'inbox/inboxFilters.ts']
  .map(f => readFileSync(resolve(__dirname, '../pages', f), 'utf8')).join('\n');
function arr(name: string): string[] {
  const m = new RegExp(`const ${name}[^=]*=\\s*\\[([^\\]]*)\\]`).exec(inboxSrc);
  if (!m) throw new Error(`${name} bulunamadı`);
  return m[1].split(',').map(s => s.trim().replace(/['"]/g, '')).filter(Boolean);
}
const PRIO_ALL = arr('PRIO_ALL');
const PRIO_DEFAULT = arr('PRIO_DEFAULT');
const KIND_ALL = arr('KIND_ALL');
const KIND_DEFAULT = arr('KIND_DEFAULT');
// v0.10.1827 — Incidents emekliyken Inbox'ın kullandığı sözlük + varsayılan.
const KIND_ALL_RETIRED = arr('KIND_ALL_RETIRED');
const KIND_DEFAULT_RETIRED = arr('KIND_DEFAULT_RETIRED');

// Inbox.tsx'in URL → istek çözümü (statusFilter / prioSet / kindSet /
// serviceFilter / useUrlEnv) — aynı codec'ler, aynı sabitler.
function inboxScope(href: string, storedEnv: string | null, incidentsOn = true) {
  const kAll = incidentsOn ? KIND_ALL : KIND_ALL_RETIRED;
  const kDef = incidentsOn ? KIND_DEFAULT : KIND_DEFAULT_RETIRED;
  const sp = new URL(href, 'http://x').searchParams;
  const st = sp.get('status');
  return {
    path: new URL(href, 'http://x').pathname,
    status: st === 'all' ? 'all' : st === 'ignored' ? 'ignored' : 'open',
    service: sp.get('service') ?? '',
    prio: decodeCsvSet(sp.get('prio'), PRIO_ALL, PRIO_DEFAULT),
    kind: decodeCsvSet(sp.get('kind'), kAll, kDef),
    env: resolveEnv(sp.get('env'), storedEnv),
    q: sp.get('q') ?? '', since: sp.get('since') ?? '', minOcc: sp.get('minOcc'),
  };
}

// Şeridin isteği: api.inbox({ service, status: 'open', limit: 20, kind:
// serviceStripKinds(incidentsOn) }) — v0.10.2482: "açık konu" = Problem
// (+ incident); v0.10.2598'den beri Problems sayfasının varsayılanından AYRI
// (sayfa tüm türleri açtı, şerit sayısı anomali / exception'la şişmez).
const stripScope = (service: string, incidentsOn = true) => ({
  path: '/inbox', status: 'open', service,
  prio: ['P1', 'P2', 'P3'], kind: serviceStripKinds(incidentsOn).split(','), env: '', q: '', since: '', minOcc: null,
});

describe('serviceInboxHref ↔ Inbox süzgeci gidiş-dönüşü', () => {
  it.each([
    ['yapışkan env yok', null],
    ['yapışkan env seçili (ör. uat)', 'uat'],
    ['yapışkan env prod', 'production'],
  ])('%s → şeridin kapsamı', (_n, stored) => {
    for (const svc of ['orders-api', 'callcenter-ivr-prod', 'a b/c?d&e']) {
      for (const on of [true, false]) {
        expect(inboxScope(serviceInboxHref(svc, on), stored, on)).toEqual(stripScope(svc, on));
      }
    }
  });

  it('v0.10.2598 — şerit yalnız Problem (+ incident) sayar; sayfa varsayılanının alt kümesi', () => {
    expect(serviceStripKinds(true).split(',')).toEqual(['problem', 'incident']);
    expect(serviceStripKinds(false).split(',')).toEqual(['problem']);
    for (const k of serviceStripKinds(true).split(',')) expect(KIND_DEFAULT).toContain(k);
    expect(serviceSignalsHref('a b')).toBe('/inbox?tab=signals&service=a%20b');
  });

  it('v0.10.1827 — emekliyken link incident türü yazmaz; eski ?kind=incident varsayılana düşer', () => {
    expect(serviceInboxHref('orders-api', false)).not.toContain('incident');
    expect(serviceInboxHref('orders-api', true)).toContain('incident');
    expect(inboxScope('/inbox?kind=incident', null, false).kind).toEqual(KIND_DEFAULT_RETIRED);
    expect(KIND_DEFAULT_RETIRED).toEqual(['problem', 'exception', 'httperror', 'anomaly']); // v0.10.2598
  });

  it('eski link (?service=&status=open) bu kapsamı VERMİYORDU — hata sınıfı pinli', () => {
    const old = `/inbox?service=orders-api&status=open`;
    const s = inboxScope(old, 'uat');
    expect(s.prio).toEqual(PRIO_DEFAULT); // v0.10.2196: varsayılan artık hepsi
    expect(s.kind).toEqual(KIND_DEFAULT); // v0.10.2598: varsayılan tüm türler
    expect(s.env).toBe('uat');            // yapışkan env → servis elenir
  });

  it('şerit ve servis haritası çekmecesi linki tek yardımcıdan kurar', () => {
    const strip = readFileSync(resolve(__dirname, '../components/ServiceAttentionStrip.tsx'), 'utf8');
    const drawer = readFileSync(resolve(__dirname, '../components/ServiceMapNodeDrawer.tsx'), 'utf8');
    expect(strip).toContain('const inboxHref = serviceInboxHref(service, incidentsOn);');
    expect(drawer).toContain('to={serviceInboxHref(service, incidentsOn)}');
    expect(strip + drawer).not.toMatch(/`\/inbox\?service=/);
    // Şerit Inbox'ın triage görünümünü uygular (noise imzaları gizli).
    expect(strip).toContain("filterByVerdictView(q.data.items, verdictIndex(verdictsQ.data?.verdicts), 'triage')");
  });
});

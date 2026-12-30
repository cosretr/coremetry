// @vitest-environment jsdom
// Bakım pencereleri ekranı: tek seferlik akışın gövdesi aynı kalır; tekrar
// seçilince kural + önizleme; tablo sunucunun active/nextStart alanlarını okur.
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import type { MaintenanceWindow } from '@/lib/api';
import { uiT } from '@/lib/i18n';
import { tsCompact } from '@/lib/utils';
import { ConfirmGate } from '@/components/coremetry/Confirm';
import { MaintenanceTab } from './MaintenanceTab';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const ns = (d: number) => Date.UTC(2027, 0, d, 2) * 1e6;
const base: MaintenanceWindow = {
  id: 'one', service: 'svc-one', severity: '*', startAt: ns(1), endAt: ns(2), reason: '', createdBy: 'a@example.test',
  createdAt: ns(1), disabled: false, active: false, nextStart: ns(1), nextEnd: ns(2),
};
const recurring: MaintenanceWindow = {
  ...base, id: 'rec', service: 'svc-rec', active: true, nextStart: ns(10), nextEnd: ns(11),
  recurrence: { freq: 'weekly', days: [7], from: '02:00', to: '04:00', tz: 'Europe/Berlin', since: '2027-01-01' },
};

let rows: MaintenanceWindow[]; let calls: { url: string; method: string; body: unknown }[];
let respond: (url: string, method: string) => Response | undefined;
const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status, headers: { 'Content-Type': 'application/json' } });
const OCC = [{ startAt: ns(3), endAt: ns(3) + 72e11, startLocal: '2027-01-03T03:00:00+01:00', endLocal: '2027-01-03T05:00:00+01:00' }];

let host: HTMLDivElement; let root: Root; const realFetch = globalThis.fetch;
const settle = (ms = 0) => act(async () => { await new Promise(r => setTimeout(r, ms)); });
async function render() {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  await act(async () => { root.render(<QueryClientProvider client={new QueryClient()}><MemoryRouter><ConfirmGate><MaintenanceTab /></ConfirmGate></MemoryRouter></QueryClientProvider>); });
  await settle();
}
const button = (t: string) => [...document.querySelectorAll('button')].find(b => b.textContent?.trim() === t)!;
const click = async (el: HTMLElement) => { await act(async () => { el.click(); }); await settle(); };
function control(label: string) {
  const l = [...document.querySelectorAll('label')].find(x => x.textContent === label);
  return l ? document.getElementById(l.htmlFor) as HTMLInputElement : null;
}
async function set(label: string, value: string) {
  const el = control(label)!;
  const proto = el.tagName === 'SELECT' ? HTMLSelectElement.prototype : HTMLInputElement.prototype;
  await act(async () => {
    Object.getOwnPropertyDescriptor(proto, 'value')!.set!.call(el, value);
    el.dispatchEvent(new Event(el.tagName === 'SELECT' ? 'change' : 'input', { bubbles: true }));
  });
}
const posts = (suffix: string) => calls.filter(c => c.method === 'POST' && c.url.endsWith(suffix));
const rowOf = (service: string) => [...document.querySelectorAll('tbody tr')].find(r => r.textContent?.includes(service))!;

beforeEach(() => {
  localStorage.clear(); rows = [base, recurring]; calls = []; respond = () => undefined;
  globalThis.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input), method = init?.method ?? 'GET';
    calls.push({ url, method, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    return respond(url, method) ?? (url.endsWith('/preview') ? json({ occurrences: OCC }) : method === 'GET' ? json(rows) : json(base));
  }) as unknown as typeof fetch;
});
afterEach(async () => {
  await act(async () => { root.unmount(); }); host.remove(); document.body.innerHTML = '';
  globalThis.fetch = realFetch;
});

describe('tablo', () => {
  it('pencere bitince ne olacağını söyler', async () => {
    await render();
    expect(host.textContent).toContain(uiT('maint.afterWindow'));
  });

  it('tekrarlayan satır sonraki açılışı, tek seferlik satır kendi saatini gösterir', async () => {
    await render();
    const rec = rowOf('svc-rec').textContent!, one = rowOf('svc-one').textContent!;
    expect(rec).toContain('Every Sun 02:00-04:00');
    expect(rec).toContain(tsCompact(recurring.nextStart));
    expect(rec).not.toContain(tsCompact(recurring.startAt));
    expect(rec).toContain('ACTIVE');
    expect(one).toContain(tsCompact(base.startAt));
    expect(one).toContain('UPCOMING');
  });
  it('boş tablo, tekrarlayan pencerenin kendiliğinden bitmeyebileceğini söyler', async () => {
    rows = [];
    await render();
    expect(host.textContent).toContain('bitiş günü olmayan tekrarlayan pencere silinene kadar sürer');
    expect(host.textContent).not.toContain('temizlik gerekmez');
  });
  it('okunamayan kural ve kalan açılışı olmayan pencere', async () => {
    rows = [{ ...recurring, recurrence: undefined, recurrenceError: 'bad json', active: false, nextStart: 0, nextEnd: 0 },
      { ...base, nextStart: 0, nextEnd: 0 }];
    await render();
    expect(rowOf('svc-rec').textContent).toContain('UNREADABLE');
    expect(rowOf('svc-rec').textContent).toContain('does not silence');
    expect(rowOf('svc-one').textContent).toContain('PAST');
  });
});

describe('form', () => {
  it('varsayılan tek seferlik: gövdede recurrence yok, önizleme istenmez', async () => {
    await render(); await click(button('+ New maintenance window'));
    expect(control('Repeats')!.value).toBe('none');
    await set('Starts at', '2027-01-05 10:00:00'); await set('Ends at', '2027-01-05 11:00:00');
    await click(button('Create'));
    expect(posts('/maintenance-windows')[0].body).toEqual({
      service: '*', severity: '*', reason: '',
      startAt: new Date(2027, 0, 5, 10).getTime() * 1e6, endAt: new Date(2027, 0, 5, 11).getTime() * 1e6,
    });
    expect(posts('/preview')).toHaveLength(0);
  });
  it('tekrar: önizleme görünür, gövde kuralı taşır ve startAt/endAt taşımaz', async () => {
    await render(); await click(button('+ New maintenance window'));
    await set('Repeats', 'monthly'); await set('Day of the month', '31');
    await set('Time zone (IANA)', 'Europe/Berlin'); await set('First day', '2027-01-01');
    expect(control('Starts at')).toBeNull();
    expect(document.body.textContent).toContain('Shorter months use their last day');
    expect(document.body.textContent).toContain('No end date');
    await vi.waitFor(async () => { await settle(50); expect(document.body.textContent).toContain('Sun 03.01.2027 03:00 - 05:00'); }, 4000);
    expect(posts('/preview')).toHaveLength(2); // ilk kural + son hali; ara değerler istek üretmez
    await click(button('Create'));
    const want = { freq: 'monthly', day: 31, from: '02:00', to: '04:00', tz: 'Europe/Berlin', since: '2027-01-01' };
    expect(posts('/preview')[1].body).toEqual({ recurrence: want });
    expect(posts('/maintenance-windows')[0].body).toEqual({ service: '*', severity: '*', reason: '', recurrence: want });
  });
  it('sunucunun reddi cümle olarak görünür, form açık kalır', async () => {
    respond = (url, method) => method !== 'POST' ? undefined : url.endsWith('/preview')
      ? json({ error: 'recurrence: tz: unknown' }, 400) : json({ error: 'not available yet' }, 503);
    await render(); await click(button('+ New maintenance window')); await set('Repeats', 'daily');
    await vi.waitFor(async () => {
      await settle(50); expect(document.querySelector('[role="status"]')!.textContent).toContain('recurrence: tz: unknown');
    }, 4000);
    await click(button('Create'));
    expect(document.querySelector('[role="dialog"] [role="alert"]')!.textContent).toBe('not available yet');
  });
});

describe('silme', () => {
  const openConfirm = async (service: string) => {
    await click(rowOf(service).querySelector('button')!); await settle(50);
    await vi.waitFor(() => expect(document.querySelector('[role="alertdialog"]')).toBeTruthy());
    return document.querySelector('[role="alertdialog"]')!;
  };
  it('yalnız tekrarlayanda gelecek açılışların kalkacağını söyler; 404 listeyi yeniler', async () => {
    respond = (_, method) => method === 'DELETE' ? json({ error: 'maintenance window not found' }, 404) : undefined;
    await render();
    const dlg = await openConfirm('svc-rec');
    expect(dlg.textContent!.replace(/\s+/g, ' ')).toContain('bütün gelecek açılışlar kalkar');
    await click(button('Pencereyi sil')); await settle();
    expect(calls.filter(c => c.method === 'GET')).toHaveLength(2);
    expect(document.body.textContent).toContain('maintenance window not found');
  });
  it('tek seferlikte metin eskisi gibi', async () => {
    await render();
    expect((await openConfirm('svc-one')).textContent).not.toContain('açılışlar');
  });
});

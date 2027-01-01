// İkincil okumaların tek cümlesi + yutulan hata mandalı.
import { describe, expect, it, vi } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { readErrorMessage, queryErrorMessage } from './readError';
import { unreadParts } from './unreadParts';

const fail = (data?: unknown, error: unknown = new Error('HTTP 500: x')) => ({ isError: true, data, error, refetch: vi.fn() });

describe('unreadParts', () => {
  it('düşen okuma yoksa (boş cevap dahil) null', () => {
    expect(unreadParts([['Alarmlar', { isError: false, data: [] }], ['Host', { isError: false }]], 'tr')).toBeNull();
  });
  it('düşenler tek cümlede, aynı ad bir kez; yalnız düşenler yeniden okunur', () => {
    const a = fail(); const b = fail(); const ok = { isError: false, data: 1, refetch: vi.fn() };
    const u = unreadParts([['Alarmlar', a], ['Alarmlar', b], ['Host', fail()], ['CPU', ok]], 'tr')!;
    expect(u.text).toBe('Okunamadı: Alarmlar, Host. Bu, kayıt yok demek değil.');
    u.onRetry();
    expect([a.refetch, b.refetch, ok.refetch].map(f => f.mock.calls.length)).toEqual([1, 1, 0]);
  });
  it('eski veri duruyorsa "son okuma başarısız"; 404 okuma hatası değil', () => {
    expect(unreadParts([['CPU', fail([1])]], 'tr')!.text).toBe('Son okuma başarısız; önceki değerler gösteriliyor: CPU.');
    expect(unreadParts([['CPU', fail(undefined, new Error('HTTP 404: yok'))]], 'tr')).toBeNull();
  });
});

// Hatayı boş değere çeviren `.catch(() => setX([]))`: yalnız azalır. Yenisi
// yerine hata durumu tutulur (QueryErrorInline / unreadParts). Ayarlar ve
// yönetim sayfaları ayrı işte.
const SWALLOW = /\.catch\(\(\) => \{?\s*(?:if \([^()]*(?:\(\))?[^()]*\) \{?\s*)?(?:set\w+\((?:\[\]|\{\}|new \w+\(\))\);?\s*)+\}?\s*\}?\)/g;
const MAX_SWALLOWED = 3;

it('hatayı boş listeye çeviren catch sayısı yalnız azalır', () => {
  const hits = (readdirSync('src', { recursive: true }) as string[])
    .filter(f => /\.tsx?$/.test(f) && !/\.test\.|pages\/(settings|Admin|adminstats)/.test(f))
    .flatMap(f => [...readFileSync(join('src', f), 'utf8').matchAll(SWALLOW)].map(() => f));
  expect(hits.length, hits.join('\n')).toBe(MAX_SWALLOWED);
});

it('tek kayıt ya da grafik için "liste" denmez; tür aynı kalır', () => {
  expect(readErrorMessage(new Error('HTTP 500: x'), 'tr', false, true)).toBe('Veri okunamadı. Bu, veri yok demek değil; tekrar deneyin.');
  expect(readErrorMessage(new Error('HTTP 504: '), 'tr', false, true)).toBe(readErrorMessage(new Error('HTTP 504: '), 'tr'));
});

it('kullanıcının sorgusu: 400 cümlesi ve istemci cümlesi kalır, durum kodu ve ham gövde çıkmaz', () => {
  expect(queryErrorMessage(new Error('HTTP 400: {"error":"unknown label"}'), 'tr')).toBe('unknown label');
  expect(queryErrorMessage('Önce bir metrik seçin', 'tr')).toBe('Önce bir metrik seçin');
  expect(queryErrorMessage('HTTP 500: {"error":"boom"}', 'tr')).toBe('Veri okunamadı. Bu, veri yok demek değil; tekrar deneyin.');
});

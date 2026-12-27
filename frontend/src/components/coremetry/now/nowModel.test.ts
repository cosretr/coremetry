// "Şu an" sayfasının saf metinleri ve çizgisi. Adlar uydurma.
import { describe, it, expect } from 'vitest';
import type { NowRow } from '@/lib/types';
import { nowChangeText, nowIsComplete, nowLane, nowRowText, nowRowWindow, nowSince, nowTeams } from './nowModel';

const MIN = 60 * 1e9;
const T0 = 1_770_000_000 * 1e9;
const page = { fromNs: T0, toNs: T0 + 60 * MIN, releasesOn: true, partial: [] as string[] };
const row = (r: Partial<NowRow>): NowRow => ({ service: 'checkout', state: 'worse', signal: 'err', ...r });

describe('nowModel', () => {
  it('Problem manşeti servis adı tekrarlanmadan yazılır; manşet yoksa başlık', () => {
    const p = { id: 'p-1', title: 'Hata oranı', startedAt: T0 };
    expect(nowRowText(row({ state: 'problem', problems: [{ ...p, headline: 'checkout: istekler başarısız' }] }), 'tr')).toBe('istekler başarısız');
    expect(nowRowText(row({ state: 'problem', problems: [p] }), 'tr')).toBe('Hata oranı');
    expect(nowRowText(row({ state: 'lost', signal: 'rate' }), 'tr')).toBe('Trafiği kesildi');
    expect(nowRowText(row({ signal: 'p99' }), 'tr')).toBe('Yavaşladı');
  });

  it('pencere başında zaten bozuksa süre "en az" diye yazılır; bilinmeyen başlangıç uydurulmaz', () => {
    expect(nowSince(row({ sinceNs: T0 + 38 * MIN }), page.toNs, 'tr').text).toBe('22 dk');
    expect(nowSince(row({ sinceNs: T0, sinceEdge: true }), page.toNs, 'tr').text).toBe('en az 1 sa');
    expect(nowSince(row({}), page.toNs, 'tr')).toEqual({ text: '—' });
  });

  it('zaman çizgisi pencereye kırpılır', () => {
    expect(nowLane(row({ sinceNs: T0 + 30 * MIN, releases: [T0 + 15 * MIN] }), page)).toEqual({ badFrom: 50, badTo: 100, marks: [25] });
    expect(nowLane(row({ sinceNs: T0 - 90 * MIN }), page).badFrom).toBe(0);
    expect(nowLane(row({ sinceNs: T0 + 15 * MIN, endedNs: T0 + 30 * MIN }), page)).toMatchObject({ badFrom: 25, badTo: 50 });
    const none = nowLane(row({}), page);
    expect(none.badTo - none.badFrom).toBe(0);
  });

  it('yayın cümlesi yalnız yayınlar okunduysa ve başlangıç biliniyorsa kurulur', () => {
    const since = T0 + 20 * MIN;
    const release = { workload: 'checkout', namespace: 'shop', version: 'v3.8.0', startedAt: T0 + 14 * MIN };
    expect(nowChangeText(row({ sinceNs: since, release }), page, 'tr')).toBe('Başlamadan 6 dk önce v3.8.0 yayınlandı.');
    expect(nowChangeText(row({ sinceNs: since }), page, 'tr')).toBe('Öncesindeki yarım saatte yayın yok.');
    expect(nowChangeText(row({ sinceNs: T0, sinceEdge: true }), page, 'tr')).toBeNull();
    expect(nowChangeText(row({ sinceNs: since }), { ...page, partial: ['releases'] }, 'tr')).toBeNull();
    expect(nowChangeText(row({ sinceNs: since }), { ...page, releasesOn: false }, 'tr')).toBeNull();
    expect(nowChangeText(row({ sinceNs: since, subjectKind: 'db' }), page, 'tr')).toBeNull();
  });

  it('bağlantı penceresi başlangıçtan yarım saat önce açılır', () => {
    expect(nowRowWindow(row({ sinceNs: T0 + 40 * MIN }), page)).toEqual({ fromNs: T0 + 10 * MIN, toNs: page.toNs });
    expect(nowRowWindow(row({}), page)).toEqual({ fromNs: T0, toNs: page.toNs });
  });

  it('"bozuk servis yok" ancak iki kaynak da okunduysa söylenir', () => {
    expect(nowIsComplete({ partial: [] })).toBe(true);
    expect(nowIsComplete({ partial: ['errors', 'points'] })).toBe(true);
    expect(nowIsComplete({ partial: ['changes'] })).toBe(false);
  });

  it('ekip seçenekleri tekil ve sıralı', () => {
    expect(nowTeams([row({ team: 'b' }), row({ team: 'a' }), row({ team: 'b' }), row({})])).toEqual(['a', 'b']);
  });
});

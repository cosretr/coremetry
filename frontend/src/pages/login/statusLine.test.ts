// v0.10.1994 — login sol alt durum satırı.
import { describe, it, expect } from 'vitest';
import { loginStatusLine, fmtLong, fmtStorage } from './statusLine';

describe('loginStatusLine', () => {
  it('servis sayısı · ClickHouse sıkıştırılmamış · durum', () => {
    expect(loginStatusLine({ enabled: true, ready: true, services_monitored: 1300,
      components: { state: 'ok', checked_at: 0, clickhouse_uncompressed_bytes: 12.4e12 } }, 0))
      .toBe('1,300 services · ClickHouse 12 TB uncompressed · All operational');
  });
  it('özet paneli kapalıyken servis sayısı topolojiden; eksik parça atlanır; hiçbiri yoksa null', () => {
    expect(loginStatusLine({ enabled: false, ready: true }, 420)).toBe('420 services');
    expect(loginStatusLine({ enabled: true, ready: true, components: { state: 'degraded', checked_at: 0 } }, 0)).toBe('Degraded');
    expect(loginStatusLine(undefined, 0)).toBeNull();
  });
  it('birim', () => {
    expect([fmtStorage(1.1e12), fmtStorage(980e9), fmtStorage(2.5e15)]).toEqual(['1.1 TB', '980 GB', '2.5 PB']);
  });
  it('v0.10.2165 — saklanan toplam span servislerin hemen ardında; yoksa/0 ise atlanır', () => {
    expect(loginStatusLine({ enabled: true, ready: true, services_monitored: 1300,
      components: { state: 'ok', checked_at: 0, spans_stored: 4_230_000_000 } }, 0))
      .toBe('1,300 services · 4.2 billion spans · All operational');
    expect(loginStatusLine({ enabled: true, ready: true, services_monitored: 5,
      components: { state: 'ok', checked_at: 0, spans_stored: 0 } }, 0)).toBe('5 services · All operational');
    expect(loginStatusLine({ enabled: true, ready: true,
      components: { state: 'ok', checked_at: 0, spans_stored: 340_000_000, clickhouse_uncompressed_bytes: 12.4e12 } }, 0))
      .toBe('340 million spans · ClickHouse 12 TB uncompressed · All operational');
  });
  it('v0.10.2165 — yalnız spans_today varsa span parçası YOK (bugünkü sayıya geri düşülmez)', () => {
    expect(loginStatusLine({ enabled: true, ready: true, services_monitored: 1300, spans_today: 4_230_000_000,
      components: { state: 'ok', checked_at: 0 } }, 0))
      .toBe('1,300 services · All operational');
    // İkisi de varsa satır saklananı yazar; bugünkü sayı satıra hiç girmez.
    expect(loginStatusLine({ enabled: true, ready: true, services_monitored: 1300, spans_today: 61_000_000,
      components: { state: 'ok', checked_at: 0, spans_stored: 4_230_000_000 } }, 0))
      .toBe('1,300 services · 4.2 billion spans · All operational');
  });
});

it('2026-12-31 — host sayısı servislerin ardında; yoksa ya da 0 ise atlanır', () => {
  const line = (hosts_monitored?: number) => loginStatusLine({ enabled: true, ready: true, services_monitored: 1300,
    components: { state: 'ok', checked_at: 0, spans_stored: 70e9, hosts_monitored } }, 0);
  expect(line(1240)).toBe('1,300 services · 1,240 hosts · 70 billion spans · All operational');
  expect(line(0)).toBe('1,300 services · 70 billion spans · All operational');
  expect(line()).toBe(line(0));
});
it('fmtLong — birim yazıyla, sınırda üst birime geçer', () => {
  expect([950, 4.23e9, 70e9, 999.9e6, 9.97e9, 1.2e12].map(fmtLong))
    .toEqual(['950', '4.2 billion', '70 billion', '1.0 billion', '10 billion', '1.2 trillion']);
});

// 2026-12-31 — altbilgide "OpenTelemetrytabanlı" bitişik yazılıyordu: ek, bağlantının hemen ardına gelir.
it('Türkçe altbilgi eki boşlukla, İngilizce eki tireyle başlar', async () => {
  const [{ TR }, { EN }] = await Promise.all([import('@/lib/i18n.tr'), import('@/lib/i18n.en')]) as unknown as [{ TR: Record<string, string> }, { EN: Record<string, string> }];
  expect(TR['ui.m.nativePlatform']).toBe(' tabanlı platform');
  expect(EN['ui.m.nativePlatform']).toBe('-native platform');
});

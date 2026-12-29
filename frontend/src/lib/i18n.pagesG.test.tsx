import { describe, it, expect } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { TR } from './i18n.tr';
import { EN } from './i18n.en';
import { CM_STRINGS } from '@/components/coremetry/strings';
import { addressScopeNotice } from '@/pages/databases/addressScope';
import { problemDurationText } from '@/pages/databases/databaseProblems';
import { vizDisabledFor } from '@/pages/explore/model';
import { fmtStep } from '@/pages/explore/stepAlign';
import { historyRelTime } from '@/pages/explore/useQueryHistory';
import { RowsCappedNote } from '@/pages/explore/RowsCappedNote';
import { heapBandSentence } from '@/pages/service/HeapBaselineCard';
import { deploysSummary } from '@/pages/service/detailsSummaries';
import { buildDetailsMetricPanels } from '@/pages/service/detailsMetricPanels';
import { stateCellText } from '@/pages/trace/traceMetrics';
import { fmtRegionSpan } from '@/lib/chart/overlays';
import { fmtTraceDuration } from '@/components/coremetry/logs/TraceChip';
import type { PanelData } from '@/pages/explore/PanelStack';
import type { Lang } from './i18n';
import type { HeapBaselinePod, MetricInfo, PhysicalAddrs } from './types';

// İngilizce arayüzde kalan sabit Türkçe metinler (CoSRE ve /ai dışındaki
// sayfalar, bileşenler, lib): `ui.g.*` anahtarları iki katalogda da var,
// İngilizce değer Türkçe harf taşımaz, Türkçe metin eskisiyle aynıdır.
const TR_LETTER = /[çğıöşüÇĞİÖŞÜ]/;
const keys = Object.keys(TR).filter(k => k.startsWith('ui.g.'));
const vars = (s: string) => [...new Set(s.match(/\{\w+\}/g) ?? [])].sort();
// Yalnız Türkçe'de olan yer tutucu: sayının iyelik eki ("%90'ı").
const TR_ONLY: Record<string, string[]> = {
  'ui.g.ofTheLimitLimitNow': ['{s}'],
  'ui.g.ofTheRequestNow': ['{s}'],
};

describe('ui.g.* katalog', () => {
  it('iki dilde aynı anahtar kümesi', () => {
    expect(keys.length).toBeGreaterThan(700);
    expect(Object.keys(EN).filter(k => k.startsWith('ui.g.'))).toEqual(keys);
  });
  it('İngilizce değerde Türkçe harf yok', () => {
    expect(keys.filter(k => TR_LETTER.test(EN[k]))).toEqual([]);
  });
  it('yer tutucular eşleşir', () => {
    expect(keys.filter(k => {
      const extra = TR_ONLY[k] ?? [];
      return vars(TR[k]).filter(v => !extra.includes(v)).join() !== vars(EN[k]).join();
    })).toEqual([]);
  });
});

const NOW = 1_800_000_000_000;
const HOUR = 3_600_000;
// [ad, fonksiyon, eski Türkçe metin]
const CASES: Array<[string, (l: Lang) => string, string]> = [
  ['databases · adres notu', l => addressScopeNotice({ probed: true, addrs: ['10.0.0.1:1521'] } as PhysicalAddrs, 'ORDERS', l)?.detail ?? '',
    'Bu pencerede ORDERS tek bir fiziksel adrese çözüldü: 10.0.0.1:1521'],
  ['databases · süre', l => problemDurationText({ status: 'resolved', startedAt: 0, resolvedAt: 90 * 60e9 }, 0, l), '1.5 sa'],
  ['explore · görsel kapalı', l => vizDisabledFor(['ms', 'ms'], l).pie ?? '',
    'Birim toplanamaz (ms): pay/yığın anlamsız — oran, sayaç ya da bayt seçin'],
  ['explore · adım', l => fmtStep(300, l), '5dk'],
  ['explore · geçmiş', l => historyRelTime(NOW - 3 * HOUR, NOW, l), '3 sa önce'],
  ['servis · rollout özeti', l => deploysSummary([], NOW, l), 'Son 7 günde rollout yok.'],
  ['trace · okunamadı', l => stateCellText({ kind: 'error', message: '', timeout: true }, l).tip,
    'Veri okunamadı — bu bir hata, boş sonuç değil. 10 sn zaman aşımı'],
  ['servis · heap bandı yok', l => heapBandSentence({ band: { status: 'no_baseline' } } as HeapBaselinePod, { needBuckets: 6, bucketSec: 300, historyHours: 24 }, l),
    'baseline yok (< 30 dk veri)'],
  ['servis · metrik paneli', l => buildDetailsMetricPanels([{ name: 'process.runtime.go.goroutines', instrument: 'gauge', description: '', unit: '', type: 'gauge' } as MetricInfo], l)[0]?.title ?? '',
    'Goroutine sayısı'],
  ['grafik · bölge süresi', l => fmtRegionSpan(720, l), '12 dk'],
  ['log · trace süresi', l => fmtTraceDuration(1250, l), '1,25 sn'],
];

describe('yardımcılar arayüz dilinde', () => {
  it.each(CASES)('%s', (_, fn, tr) => {
    expect(fn('tr')).toBe(tr);
    const en = fn('en');
    expect(en).not.toBe('');
    expect(en).not.toBe(tr);
    expect(en).not.toMatch(TR_LETTER);
  });
});

describe('bileşen metni (test dili İngilizce)', () => {
  it('CM_STRINGS ve satır tavanı notu Türkçe harf basmaz', () => {
    expect(Object.values(CM_STRINGS).filter(v => typeof v === 'string' && TR_LETTER.test(v))).toEqual([]);
    expect(CM_STRINGS.close).toBe('Close');
    const html = renderToStaticMarkup(<RowsCappedNote panels={[{ letter: 'A', rowsCapped: true } as PanelData]} />);
    expect(html).toContain('row limit');
    expect(html).not.toMatch(TR_LETTER);
  });
});

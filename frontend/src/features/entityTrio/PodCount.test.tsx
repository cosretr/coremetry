// Pod sayısı yazısı: çalışan + aralıkta görülen; bilinmeyen durum ne "çalışıyor" ne "kapandı" sayılır. Adlar sentetik.
import { describe, expect, it, vi } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
vi.mock('@/lib/i18n', async orig => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));

import { PodCount, podStates, podTally } from './PodCount';
import type { ServicePodRow } from '@/lib/types';

const p = (name: string, phase: string | null = null) => ({ name, phase });
const text = (rows: ReturnType<typeof p>[], hosts: string[] = []) => renderToStaticMarkup(<PodCount rows={rows} hosts={hosts} />).replace(/<[^>]+>/g, '');

describe('podTally', () => {
  it('çalışan, çalışmayan ve bilinmeyen ayrı; host pod sayılmaz', () => {
    expect(podTally([p('a', 'Running'), p('b', 'Failed'), p('c'), p('h1')], ['h1'])).toEqual({ seen: 3, running: 1, stopped: 1, unknown: 1 });
  });
  it('statusKnown olmadan gelen phase okunmaz', () => {
    const row = (o: object) => ({ pod: 'a', ...o }) as ServicePodRow;
    expect(podStates([row({ phase: 'Running' }), row({ phase: 'Running', statusKnown: true })])).toEqual([p('a'), p('a', 'Running')]);
  });
});

describe('PodCount', () => {
  it('onaylı yazı', () => {
    expect(text([p('a', 'Running'), p('b', 'Running'), p('c', 'Running'), p('d'), p('e'), p('f')])).toBe('3 çalışıyor · aralıkta 6 görüldü');
  });
  it('hiçbir durum okunamadıysa "0 çalışıyor" denmez', () => {
    expect(text([p('a'), p('b')])).toBe('aralıkta 2 görüldü');
  });
  it('hepsi durmuşsa 0 çalışıyor; hiç pod yoksa 0 pod', () => {
    expect(text([p('a', 'Succeeded')])).toBe('0 çalışıyor · aralıkta 1 görüldü');
    expect(text([p('h1')], ['h1'])).toBe('0 pod');
  });
});

// servicesSource.ts — 2026-12-18 (operatör): /services liste kaynağı.
// 'span' (varsayılan) = sıra ve değerler ClickHouse span'lerinden, v0.10.2437
// öncesi gibi; 'metric' = metrik RED'li bugünkü davranış (v0.10.2437–2633).
// Süzgeç spec'inden (servicesUrlSpec) AYRI: Reset kaynağı değiştirmez; zod
// yalnız bu tembel sayfanın yolundan yüklenir. Varsayılan URL'e yazılmaz;
// ?source=metric derin linki geri yükler.
import { urlSpec, zParam, z } from './urlSchema';

export type ServicesSource = 'span' | 'metric';
const SERVICES_SOURCES: readonly string[] = ['span', 'metric'];

export const SERVICES_SOURCE_SPEC = urlSpec<{ source: ServicesSource }>({
  source: zParam<ServicesSource>(
    z.pipe(z.string(), z.transform(s => s as ServicesSource)).check(z.refine(v => SERVICES_SOURCES.includes(v))),
    'span'),
});

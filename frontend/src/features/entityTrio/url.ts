// entityTrio/url — prototipin adres durumu lib/urlSchema codec'leriyle
// (zod yalnız bu tembel chunk'ta). Metin kodlaması model.ts'te (saf);
// burada şema: bozuk / elle kurcalanmış değer varsayılana düşer, geçersiz
// değer adrese yazılmaz.
import { urlSpec, zParam, zInt, z, readUrlParams } from '@/lib/urlSchema';
import {
  decodeScope, decodeTrail, encodeScope, encodeTrail, tabFromUrl, tabToUrl,
  type Crumb, type Kind, type Ref, type TrioState, type TrioTab,
} from './model';

const MAX_RAW = 4000;
const raw = () => z.string().check(z.maxLength(MAX_RAW));

const scopeSchema = z.pipe(raw(), z.transform(s => decodeScope(s)));
const trailSchema = z.pipe(raw(), z.transform(s => decodeTrail(s)));
// Sekme: adreste klasik anahtar (?tab=operations); tanınmayan değer Genel'e düşer ve yazılmaz.
const tabSchema = (kind: Kind) => z.pipe(z.string().check(z.maxLength(40)), z.transform(s => tabFromUrl(kind, s))).check(z.refine(t => t !== 'genel'));
const panelSchema = z.string().check(z.maxLength(700), z.regex(/^(info|(trace|pod|ep|svc|log):.+)$/s));
const lvSchema = z.pipe(z.string(), z.transform(s => s as '' | 'error' | 'warn')).check(z.refine(s => s === 'error' || s === 'warn'));
const fSchema = z.pipe(z.string(), z.transform(s => s as '' | 'err' | 'all')).check(z.refine(s => s === 'err' || s === 'all'));
const textSchema = (max: number) => z.string().check(z.minLength(1), z.maxLength(max));

const NONE_SCOPE: Ref[] = [];
const NONE_TRAIL: Crumb[] = [];

/** Yeni görünümün kendi sorgu parametreleri (kimlik klasik parametrelerden: model.idFromSearch). */
const spec = (kind: Kind) => urlSpec({
  scope: zParam(scopeSchema, NONE_SCOPE, v => encodeScope(v)),
  trail: zParam(trailSchema, NONE_TRAIL, v => encodeTrail(v)),
  tab: zParam(tabSchema(kind), 'genel' as TrioTab, v => tabToUrl(kind, v)),
  t: zParam(z.pipe(zInt({ min: 1 }), z.transform(n => n as number | null)), null as number | null, v => (v == null ? '' : String(Math.round(v)))),
  panel: zParam(panelSchema, ''),
  open: zParam(textSchema(600), ''),
  c: zParam(textSchema(200), ''),
  lv: zParam(lvSchema, '' as '' | 'error' | 'warn'),
  f: zParam(fSchema, '' as '' | 'err' | 'all'),
  src: zParam(z.pipe(z.string(), z.transform(s => s as '' | 'span' | 'metric')).check(z.refine(s => s === 'span' || s === 'metric')), '' as '' | 'span' | 'metric'),
});

/** Modül düzeyinde sabit kimlik (urlSpec kuralı): tür başına bir spec. */
export const TRIO_SPECS = { service: spec('service'), endpoint: spec('endpoint'), pod: spec('pod') };

export type TrioQuery = Omit<TrioState, 'kind' | 'id'>;

/** SAF: adres → durum (kimlik çağırandan). */
export function readTrio(kind: Kind, sp: URLSearchParams): TrioQuery {
  return readUrlParams(sp, TRIO_SPECS[kind]);
}

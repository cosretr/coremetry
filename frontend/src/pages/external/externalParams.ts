// externalParams — v0.10.2671 (External / giden çağrı audit'i Dilim 4).
// /external listesi ve /external/host sayfasının URL sözleşmesi
// (lib/urlSchema — zod doğrulamalı; bozuk değer varsayılana düşer, geçersiz
// değer URL'e yazılmaz → sunucu önbellek anahtarına sınırsız kardinalite
// taşınmaz). SAF; tablo testi externalParams.test.ts.
//
//   /external        ?range= &env= &scope=all &q=<host araması>
//                    &view=list (varsayılan gruplu) &open=<açık grup anahtarları, virgüllü>
//   /external/host   ?host= &range= &env= &scope=all
//                    &path=<normalize yol (odak)> &method=<metot süzgeci>
//                    &pq=<yol araması> &poff=<yol sayfası ofseti>
//                    &s_external-host-paths=<sıralama>  (DataTable, urlOnly)
//   /external/group  ?group=<caller:servis | rest> + host sayfasının aynı
//                    parametreleri; path = o yolun hedefleri
//                    &s_external-group-paths=<sıralama>
//
// Adres üretimi (satır → sayfa, eski çekmece yönlendirmesi) TEK yerde:
// externalHostHref.ts (entity modeli `ext:<host>` üzerinden). Kapsam
// (operatör kararı 2026-12-20 soru 3): varsayılan "Dış" URL'e yazılmaz;
// "Tümü" `scope=all`.
import { urlSpec, zParam, zText, zInt, z } from '@/lib/urlSchema';
import type { ExternalPathRow, OutboundScope } from '@/lib/types';
import { EXTERNAL_HOST_PATH } from './externalHostHref';

/** Sunucu tavanları (internal/api/external.go) ile aynı. */
export const EXTERNAL_Q_MAX = 200;
export const EXTERNAL_HOST_MAX = 512;
export const EXTERNAL_PATH_MAX = 1024;
export const EXTERNAL_METHOD_MAX = 32;
export const EXTERNAL_GROUP_MAX = 512;
/** chstore.OutboundPathsMaxOffset. */
export const EXTERNAL_PATHS_MAX_OFFSET = 10000;
/** Yol sayfası boyu (sunucu varsayılanı 50, tavan 200). */
export const EXTERNAL_PATHS_PAGE = 50;
/** Liste tavanı (chstore outboundHostsLimit / externalHostsSQL). */
export const EXTERNAL_LIST_CAP = 500;

const scopeParam = zParam<OutboundScope>(z.enum(['external', 'all']), 'external');

/** v0.10.2687 — liste görünümü (operatör onayı 2026-12-24, seçenek A). */
export type ExternalView = 'grouped' | 'list';
/** URL'de en çok bu kadar açık grup (fazlasında en eski açılan kapanır). */
export const EXTERNAL_OPEN_MAX = 8;
/** Açılan grubun ilk çizilen satırı ve "Sonraki" adımı. */
export const EXTERNAL_GROUP_STEP = 50;

/** `?open=` ↔ grup anahtarları. SAF. */
export function parseOpenGroups(v: string): string[] {
  return v.split(',').filter(Boolean).slice(-EXTERNAL_OPEN_MAX);
}
export function toggleOpenGroup(v: string, key: string): string {
  const cur = parseOpenGroups(v);
  return (cur.includes(key) ? cur.filter(k => k !== key) : [...cur, key]).slice(-EXTERNAL_OPEN_MAX).join(',');
}

export const EXTERNAL_LIST_URL_SPEC = urlSpec({
  scope: scopeParam,
  view: zParam<ExternalView>(z.enum(['grouped', 'list']), 'grouped'),
  open: zParam(zText(2048), ''),
  q: zParam(zText(EXTERNAL_Q_MAX), ''),
});

const pathTableParams = {
  scope: scopeParam,
  path: zParam(zText(EXTERNAL_PATH_MAX), ''),
  method: zParam(zText(EXTERNAL_METHOD_MAX), ''),
  pq: zParam(zText(EXTERNAL_Q_MAX), ''),
  poff: zParam(zInt({ min: 0, max: EXTERNAL_PATHS_MAX_OFFSET }), 0),
};

export const EXTERNAL_HOST_URL_SPEC = urlSpec({ host: zParam(zText(EXTERNAL_HOST_MAX), ''), ...pathTableParams });

/** v0.10.2689 — /external/group. */
export const EXTERNAL_GROUP_URL_SPEC = urlSpec({ group: zParam(zText(EXTERNAL_GROUP_MAX), ''), ...pathTableParams });

/** Sunucu sayfalı yol tablosunun sıralama kimlikleri (chstore outboundPathSortCols). */
export const EXTERNAL_PATH_SORT_IDS = ['path', 'calls', 'errors', 'errorRate', 'avgMs', 'p50Ms', 'p95Ms', 'p99Ms'] as const;
/** Grup tablosu: + yolun çağrıldığı hedef sayısı (ParseOutboundGroupPathsSort). */
export const EXTERNAL_GROUP_PATH_SORT_IDS = [...EXTERNAL_PATH_SORT_IDS, 'targets'] as const;

/**
 * Yol satırının trace pivotu yola daraltılabilir mi? Yol süzgeci url.full
 * LIKE (lib/pivotHref externalTracesHref); URL'siz RPC yolu
 * (`/<rpc.service>/<rpc.method>`, metot `grpc` gibi rpc.system) url.full
 * taşımaz → host düzeyinde kalır. HTTP metotları büyük harf fiillerdir.
 */
export function pathTracesNarrowable(row: Pick<ExternalPathRow, 'path' | 'methods'>): boolean {
  if (!row.path) return false;
  const ms = row.methods ?? [];
  return ms.every(m => m === '' || /^[A-Z]+$/.test(m));
}

/**
 * Detay → liste kırıntısının hedefi: kapsam "Tümü" ise taşınır (pencere ve
 * ortamı navHref ekler). SAF.
 */
export function externalListPath(scope: OutboundScope): string {
  return scope === 'all' ? '/external?scope=all' : '/external';
}

/** Yol satırının odak bağlantısı (`?path=`); ofset ve sayfa paramları korunur. URL'siz satır → undefined. */
export function externalPathFocusHref(search: string, path: string, base: string = EXTERNAL_HOST_PATH): string | undefined {
  if (!path) return undefined;
  const next = new URLSearchParams(search);
  next.set('path', path);
  return `${base}?${next.toString()}`;
}

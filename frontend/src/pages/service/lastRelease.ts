// lastRelease — v0.10.2720 (servis Genel planı, dilim D11): "son sürüm bozdu mu"
// cümlesinin saf hesabı. Sürümün önceki ve sonraki 10 dakikası karolarla aynı
// pencere sorgularından okunur; `/rollouts` kullanılmaz (ham span tarar ve bütün
// span'leri sayar, karolarla tutmaz).
import { scalarOf, windowQueries } from '@/lib/httpMetrics';
import type { HttpPromqlItem, HttpPromqlResult } from '@/lib/queries/httpMetrics';
import { HTTP_FAMILY, type RedFamilySpec } from '@/lib/redFamily';
import { errorPct } from './overviewKpi';

export const RELEASE_SIDE_SEC = 600;

/** Sonraki 10 dakika doldu mu; dolmadan cümle yazılmaz. */
export function releaseSettled(releaseNs: number, nowMs: number): boolean {
  return releaseNs > 0 && nowMs >= releaseNs / 1e6 + RELEASE_SIDE_SEC * 1000;
}

/** Bir tarafın üç anlık sorgusu; hangi taraf olduğunu pencere (from/to) belirler. */
export function releaseItems(service: string, envSel?: string, family: RedFamilySpec = HTTP_FAMILY, routeExclude?: readonly string[]): HttpPromqlItem[] {
  const w = windowQueries({
    app: service, ...(envSel ? { envSel } : {}), ...(family.id === 'http' ? {} : { family }), ...(routeExclude?.length ? { routeExclude } : {}),
  }, RELEASE_SIDE_SEC);
  return [{ id: 'total', expr: w.total, instant: true }, { id: 'err5', expr: w.err5Count, instant: true }, { id: 'avg', expr: w.avg, instant: true }];
}

/** errPct null = hata oranı bilinmiyor; cümle o parçayı yazmaz. */
export interface ReleaseSide { requests: number; avgMs: number; errPct: number | null }

/** İstek yoksa, süre yoksa ya da okunamadıysa null: o taraf kıyaslanamaz. */
export function releaseSide(res: Pick<HttpPromqlResult, 'data' | 'error'>): ReleaseSide | null {
  const read = (id: string) => { const v = res.error(id) ? null : scalarOf(res.data[id]); return v != null && Number.isFinite(v) && v >= 0 ? v : null; };
  const requests = read('total'), avg = read('avg');
  if (!requests || avg == null) return null;
  return { requests, avgMs: avg * 1000, errPct: errorPct({ requests, errors: read('err5') }) };
}

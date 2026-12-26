// pages/adminch/healthTiles.ts — ClickHouse sayfasının üst kutuları (saf).
// Sayılar sunucuda ayrı sayılır (Go CHTotals); burada yalnız metin ve ton.
// Ölçülemeyen kutu 0 değil "ölçülemedi" yazar.
import { fmtNum } from '@/lib/utils';

export interface CHTotal { value: number; measured: boolean; error?: string }
export interface CHTotals {
  slowQueries: CHTotal; merges: CHTotal; maxParts: CHTotal; maxPartsAt?: string;
  partsDelay?: number; partsThrow?: number;
  replicationLag: CHTotal; mutations: CHTotal;
  nodes?: number; nodesAnswered?: number; nodesError?: string;
}
export interface Tile { value: string; sub: string; title?: string; cls: '' | 'warn' | 'err' }

/** Parça tonu: sunucunun insert'i yavaşlattığı sınır (yoksa reddettiği sınır)
 *  aşıldıysa err, yarısı geçildiyse warn — sağlık kontrolüyle aynı kural.
 *  Sınır okunamadıysa ton yok. */
export function partsLimitTone(parts: number, delay?: number, throwAt?: number): '' | 'warn' | 'err' {
  const limit = delay || throwAt || 0;
  if (!limit) return '';
  if (parts >= limit) return 'err';
  return parts >= limit / 2 ? 'warn' : '';
}

/** Kutuya sığan hata metni; tamamı title'da. */
const short = (e: string) => (e.length > 70 ? `${e.slice(0, 70)}…` : e);

/** Sayı kutusu. t yok = sayfa yükleniyor. */
export function countTile(t: CHTotal | undefined, sub: string, warnAbove?: number): Tile {
  if (!t) return { value: '—', sub: '', cls: '' };
  if (!t.measured) return { value: 'ölçülemedi', sub: short(t.error ?? ''), title: t.error, cls: '' };
  return { value: fmtNum(t.value), sub, cls: warnAbove !== undefined && t.value > warnAbove ? 'warn' : '' };
}

export function partsTile(t: CHTotals | undefined): Tile {
  const base = countTile(t?.maxParts, t?.maxPartsAt ?? '');
  if (!t?.maxParts.measured) return base;
  const limit = t.partsDelay || t.partsThrow;
  return {
    ...base,
    sub: [t.maxPartsAt, limit ? `sınır ${fmtNum(limit)}` : 'sınır okunamadı'].filter(Boolean).join(' · '),
    cls: partsLimitTone(t.maxParts.value, t.partsDelay, t.partsThrow),
  };
}

/** Kutuların altındaki kapsam notu; düğüm eksik değilse boş. */
export function coverageNote(t: CHTotals | undefined): string {
  if (t?.nodesError) return 'Sunucu listesi okunamadı; cevap vermeyen sunucu varsa sayılara girmedi.';
  if (!t?.nodes || t.nodesAnswered === undefined || t.nodesAnswered >= t.nodes) return '';
  return `${t.nodes} sunucudan ${t.nodesAnswered} tanesi cevap verdi; sayılara gerisi girmedi.`;
}

/** Tablo boşken: gerçekten boş mu, okunamadı mı. */
export function emptyState(t: CHTotal | undefined, empty: string): { kind: 'empty' | 'error'; message: string } {
  return t && !t.measured
    ? { kind: 'error', message: `Ölçülemedi: ${t.error ?? 'sorgu başarısız'}` }
    : { kind: 'empty', message: empty };
}

// causeTarget — "Olası neden"deki şüphelinin kendi sayfası (2026-12-31, operatör
// onaylı). Şüpheli çoğunlukla servis adıdır; topoloji önekli kimlik de olabilir.
// Sayfası olmayan şüpheli (veritabanı öznesi, kuyruk, dış metrik kaynağı) null:
// ad düz metin kalır, boş sayfaya götüren bağlantı kurulmaz.
import type { SubjectTarget } from '@/components/coremetry/entity/EntityLink';
import { externalHostHref } from '@/pages/external/externalHostHref';
import { serviceHref } from '@/lib/serviceHref';

export type CauseTarget = { to: SubjectTarget | { kind: 'external'; host: string; opts: { range: { fromNs: number; toNs: number } } }; href: string };

export function causeTarget(suspect: string, win: { fromNs: number; toNs: number }): CauseTarget | null {
  if (!suspect) return null;
  if (suspect.startsWith('ext:')) {
    // `ext:<kaynak>/<değer>` dış metrik öznesidir (sayfası yok); `ext:<host>` dış host düğümü.
    const host = suspect.slice(4);
    if (!host.includes('.') || host.includes('/')) return null;
    return { to: { kind: 'external', host, opts: { range: win } }, href: externalHostHref(host, { range: win }) };
  }
  if (/^(db|queue|q|node|host|rollout):/.test(suspect)) return null;
  return { to: { kind: 'subject', service: suspect, subjectKind: 'service', opts: { range: win } }, href: serviceHref(suspect, { range: win }) };
}

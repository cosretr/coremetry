import { cn } from '@/lib/cn';
import { useBusinessCodeName, useBusinessCodeNames } from '@/lib/queries/businessCodes';
import type { BusinessCodeKind } from '@/lib/types';

// BusinessCode — v0.10.2514 (operatör kararı 2026-11-30): bir iş kodunu
// (kanal / fonksiyon) sözlükteki adıyla gösterir: "MOB · Mobil".
//
// Kod HEMEN çizilir; ad toplu çözüm ucundan (lib/queries/businessCodes,
// aynı tikteki kodlar tek istek, 5 dk önbellek) gelince kodun SAĞINA eklenir.
// Hiçbir şeyi beklemez: istek düşerse ya da kod sözlükte yoksa yalnız kod
// kalır (bugünkü görünüm). Kodun kendisi kaymaz; ad yalnız sona eklenir.

/** Kodun sözlük adı (yoksa / gelmediyse undefined). */
export function useBusinessCodeLabel(kind: BusinessCodeKind, code: string | null | undefined): string | undefined {
  const q = useBusinessCodeName(kind, code);
  return q.data?.found && q.data.name ? q.data.name : undefined;
}

/** v0.10.2525 — kod listesinin sözlük adları, kodlarla aynı sırada ('' = ad yok);
 *  lib/traceChain codesWithNames ile "MOB · Mobil, WEB" yazılır. */
export function useBusinessCodeLabels(kind: BusinessCodeKind, codes: readonly string[] | null | undefined): string[] {
  return useBusinessCodeNames(kind, codes).map(q => (q.data?.found && q.data.name ? q.data.name : ''));
}

export function BusinessCode({ kind, code, className }: { kind: BusinessCodeKind; code: string; className?: string }) {
  const name = useBusinessCodeLabel(kind, code);
  return (
    <span className={cn('font-mono', className)} data-business-code={kind} title={name ? `${code} · ${name}` : undefined}>
      {code}
      {name && <span className="font-sans text-(--text3)" data-business-code-name="">{` · ${name}`}</span>}
    </span>
  );
}

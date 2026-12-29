import type { ReactNode } from 'react';
import { errorTone } from '@/lib/format/tone';
import { cn } from '@/lib/cn';

// ErrRate — tablodaki hata oranı hücresi. Renk yalnız sapan değerde: ≥%5 dolu kırmızı
// hap, ≥%1 kalın uyarı metni, altı düz sayı, 0 soluk (eşik: lib/format/tone errorTone).
// Yan dolgu her durumda aynı: haplı ve hapsız satırların basamakları alt alta gelir.
export function ErrRate({ pct, title, children }: {
  pct: number;
  title?: string;
  /** Biçimlenmiş değer; sayfa kendi basamak kuralını korur. */
  children: ReactNode;
}) {
  const tone = errorTone(pct);
  return (
    <span data-err-tone={tone ?? 'none'} title={title}
      className={cn('inline-block rounded-[10px] px-[7px] leading-5 whitespace-nowrap tabular-nums',
        tone === 'err' && 'bg-(--err-solid) font-semibold text-(--on-accent)',
        tone === 'warn' && 'font-semibold text-(--warn)',
        !tone && !(pct > 0) && 'text-(--text3)')}>
      {children}
    </span>
  );
}

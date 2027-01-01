// UsageCells — yüzdeyi her zaman gösteren küçük parçalar (pod satırı, node
// karosu) ve düzgün karo ızgarası. Tailwind sınıfları yalnız bu klasörde
// üretilir, sayfalar bu yüzden buradan alır.
import type { ReactNode } from 'react';

/** Sabit genişlikte yüzde: çubuklar ve değerler hizalı kalır. */
export const TilePct = ({ text }: { text: string }) => <b className="w-10 shrink-0 text-right tabular-nums text-(--text)">{text}</b>;

/** Kullanım + limit yüzdesi; yer daralınca değer kısalır, yüzde kısalmaz. Limitsiz pod'da yüzdenin yeri boş durur. */
export function UsageWithPct({ value, pct, tone, title }: { value: string; pct: string; tone: 'err' | 'warn' | 'faint'; title: string }) {
  return (
    <span className="flex justify-end gap-1" title={value ? `${value} · ${title}` : title}>
      <span className="min-w-0 truncate">{value || '—'}</span>
      <span className="w-9 shrink-0"><span className={tone === 'err' ? 'cell-err' : tone === 'warn' ? 'cell-warn' : 'cell-faint'}>{pct}</span></span>
    </span>
  );
}

/** Eşit genişlikte karolar: dar ekranda iki, geniş ekranda dört sütun. */
export const StatGrid = ({ children }: { children: ReactNode }) => <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">{children}</div>;
/** Karoya ipucu ekler, ızgaradaki boyunu bozmaz. */
export const StatTip = ({ title, children }: { title: string; children: ReactNode }) => <div className="grid" title={title}>{children}</div>;

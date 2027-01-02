// MetricSections — servisin HTTP / gRPC ve Mesajlaşma görünümlerinin ortak küçük parçaları (2027-01-02 onaylı örnek):
// düz panel başlığı, bölüm başlığı + ikişerli grafik ızgarası, sıralı çubuklar, açılır bölüm başlığı, bağlantı satırı.
import type { ReactNode } from 'react';
import { Button } from '@/components/shadcn/button';

/** Grafiksiz panelin başlığı: grafiğin kendi başlığıyla (CorePanel) aynı boy. */
export const FlatTitle = ({ children }: { children: ReactNode }) => <h3 className="mb-2 text-xs" style={{ marginTop: 0 }}>{children}</h3>;

/** Kart içi alt başlık; `right` sağ uçta soluk not. */
export function SubHead({ title, right }: { title: ReactNode; right?: ReactNode }) {
  return <div className="mt-4"><h3 className="trio-card__h">{title}{right && <span className="trio-card__r">{right}</span>}</h3></div>;
}

/** İkişerli grafik ızgarası (dar ekranda tek sütun). */
export const PairGrid = ({ children }: { children: ReactNode }) => <div className="trio-grid2" style={{ rowGap: 18, columnGap: 20 }}>{children}</div>;

/** Büyükten küçüğe yatay çubuklar; renk çizgi grafiğindeki serinin rengi. */
export function RankBars({ rows, fmt, colorOf }: { rows: { label: string; value: number }[]; fmt: (v: number) => string; colorOf: (label: string) => string | undefined }) {
  const max = Math.max(0, ...rows.map(r => r.value));
  return (
    <div className="grid gap-3">
      {rows.map(r => (
        <div key={r.label}>
          <div className="flex justify-between gap-3 mb-1 text-xs">
            <span className="mono truncate" title={r.label}>{r.label}</span><b className="whitespace-nowrap tabular-nums">{fmt(r.value)}</b>
          </div>
          <div className="h-2 rounded-full" style={{ background: 'var(--bg2)' }}>
            <div className="h-2 rounded-full" style={{ width: `${max > 0 ? (r.value / max) * 100 : 0}%`, background: colorOf(r.label) ?? 'var(--text3)' }} />
          </div>
        </div>
      ))}
    </div>
  );
}

/** Açılır bölüm başlığındaki özet: renk yalnız eşik aşılınca. */
export function SectionSummary({ tone, children }: { tone?: 'warn' | 'err'; children: ReactNode }) {
  return <span className={`font-normal ${tone === 'err' ? 'cell-err' : tone === 'warn' ? 'cell-warn' : 'cell-muted'}`}>{children}</span>;
}

/** "Etiket: bağlantı  bağlantı" satırı; bağlantı altındaki içeriği açar / kapatır. */
export function ToggleLine({ label, items, children }: { label: string; items: { id: string; text: string; title?: string; open: boolean; onToggle: () => void }[]; children?: ReactNode }) {
  return (
    <div className="mb-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span>{label}</span>
        {items.map(i => (
          <Button key={i.id} variant="link" size="sm" className="px-0" style={{ color: 'var(--accent2)' }} aria-expanded={i.open} title={i.title} onClick={i.onToggle}>{i.text}</Button>
        ))}
      </div>
      {children}
    </div>
  );
}

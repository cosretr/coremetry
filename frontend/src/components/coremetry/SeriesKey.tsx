// SeriesKey + ChartHeadSlot — RED kartlarının başlık satırı (v0.10.2689; Dış API
// host kartından çıkarıldı, Database süre kartı da kullanır). Renk anahtarı hep
// görünür, yükseklik eklemez; min / maks / ortalama tablosu "Series" düğmesinde.
import type { ReactNode } from 'react';
import { redSeriesColor } from '@/lib/chart/redChart';
import './SeriesKey.css';

/** `color` verilmezse ad RED renk tablosundan okunur (P50 / P95 / P99 …). */
export function SeriesKey({ items }: { items: ReadonlyArray<{ name: string; color?: string }> }) {
  return (
    <span className="series-key" data-testid="series-key">
      {items.map(i => (
        <span key={i.name} className="series-key__item">
          <span className="series-key__swatch" style={{ background: i.color ?? redSeriesColor(i.name) }} aria-hidden="true" />{i.name}
        </span>
      ))}
    </span>
  );
}

/** Panelin başlık satırında, ⋯ düğmesinin soluna oturan yuva (CorePanel'de başlık yuvası yok). */
export function ChartHeadSlot({ children }: { children: ReactNode }) {
  return <div className="chart-head-slot" data-metric-tile-picker="">{children}</div>;
}

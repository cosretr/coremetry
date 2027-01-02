// PanelLegend.tsx — v0.10.290 (chart audit B3 / Dilim 1.4): CorePanel'in
// iç lejantı KENDİ bileşeni. Saf sunum: istatistikler, görünürlük, odak ve
// katlanma durumu CorePanel'de kalır (sahibi uPlot instance'ı), burada
// yalnız DOM + jest sözleşmesi (legendVisibility: tık = izole, Ctrl/Cmd-tık
// = gizle/göster; Enter/Space klavye ikizleri, v0.9.711) yaşar.
//
// Kanonik lejant BUDUR (audit "StatsLegend kanonik" demişti; ölçüm tersini
// gösterdi: iç lejant hover/klavye vurgusu, tam-ad title'ı, display
// processor biçimlendirmesi ve toplanabilir-birim kuralı taşıyor,
// StatsLegend taşımıyor). StatsLegend hat B (TimeChart/OverviewChart) ile
// birlikte emekli olur (Dilim 2.5); yeni yüzey ona bağlanmaz.
import { Button } from '@/components/ui';
import { resolveVar } from '@/lib/chart/resolveVar';
import { seriesRoleColor, type SeriesRole } from '@/lib/chart/seriesRole';
import { isolateSeriesVisibility, toggleSeriesVisibility } from '@/lib/chart/legendVisibility';
import type { SeriesStat } from '@/lib/chart/legendStats';
import { useState } from 'react';
import { QuickLegend } from '@/components/coremetry/QuickLegend';
import { t, tf, useLang } from '@/lib/i18n';
import { legendOrder, nextLegendSort, type LegendSort, type LegendSortKey } from '@/lib/chart/legendSort';

export interface PanelLegendRow { name: string; stat: SeriesStat }

// LegendSwatch — düz seri kare; desenli seri (seriesCueDashes) kısa kesikli
// çizgi: renk 9. seriden sonra tekrar ettiği için ayrımı desen taşır.
function LegendSwatch({ color, dash }: { color: string; dash?: readonly number[] }) {
  if (dash) {
    return <span data-dash={dash.join(',')} style={{
      display: 'inline-block', width: 12, height: 0, verticalAlign: 'middle', marginRight: 6,
      borderTop: `${dash.length ? 2 : 3}px ${!dash.length ? 'solid' : dash[0] <= 2 ? 'dotted' : 'dashed'} ${color}`,
    }} />;
  }
  return <span style={{ display: 'inline-block', width: 8, height: 8, borderRadius: 2, background: color, marginRight: 6 }} />;
}

// Kısa lejantın düz serisi: kare yerine çizgi işareti (boş desen = düz çizgi).
const LINE: readonly number[] = [];

export function PanelLegend({
  count, open, onToggle, stats, vis, onVisChange, focusName, onHover, roles, colors, dashes, fullNames, fmtCell, sumAdditive, quick, namePrefix,
}: {
  count: number;
  open: boolean;
  onToggle: () => void;
  stats: PanelLegendRow[];
  vis: boolean[];
  onVisChange: (fn: (v: boolean[]) => boolean[]) => void;
  focusName: string | null;
  // onHover(name) vurgular; onHover(null, leaving) yalnız o satır vurguluysa bırakır.
  onHover: (name: string | null, leaving?: string) => void;
  roles?: SeriesRole[];
  // v0.10.968 — CorePanel.colors ile aynı: açık renk varsa swatch da onu çizer.
  colors?: (string | undefined)[];
  // 2026-11-21 — seriesCueDashes: desenli seri swatch'ı kesikli çizgi olarak.
  dashes?: (readonly number[] | undefined)[];
  fullNames: (string | undefined)[];
  fmtCell: (i: number, v: number | null) => string;
  sumAdditive: boolean;
  /** Tablonun üstünde kısa, tıklanır lejant (tık = yalnız o seri; tablo kapalıyken de görünür). */
  quick?: boolean;
  /** Kısa lejantta atılan ortak baş kısım; tam ad ipucunda. */
  namePrefix?: string;
}) {
  // v0.10.1248 — sütun başlığı tıkı sıralar (Grafana legend sortBy). Yalnız
  // görüntü sırası; renk/görünürlük orijinal indeksle kalır.
  const lang = useLang();
  const [sort, setSort] = useState<LegendSort | null>(null);
  const order = legendOrder(stats, sort);
  const color = (i: number) => resolveVar(colors?.[i] ?? seriesRoleColor(stats[i].name, roles?.[i] ?? 'data'));
  const head = (key: LegendSortKey, label: string, left = false) => (
    <th className={left ? undefined : 'num'} style={left ? { textAlign: 'left' } : undefined}
      aria-sort={sort?.key === key ? (sort.desc ? 'descending' : 'ascending') : 'none'}>
      <Button variant="ghost" size="xs" onClick={() => setSort(cur => nextLegendSort(cur, key))}>
        {label}{sort?.key === key ? (sort.desc ? ' ▼' : ' ▲') : ''}
      </Button>
    </th>
  );
  return (
    <div style={{ fontSize: 11 }}>
      {quick && (
        <QuickLegend names={stats.map(s => s.name)} fullNames={fullNames} vis={vis} namePrefix={namePrefix}
          swatch={i => <LegendSwatch color={color(i)} dash={dashes?.[i] ?? LINE} />}
          onPick={(i, toggle) => onVisChange(v => (toggle ? toggleSeriesVisibility(v, i) : isolateSeriesVisibility(v, i)))}
          onHover={onHover} onMore={open ? undefined : onToggle} />
      )}
      <Button variant="secondary" size="xs"
        aria-expanded={open} onClick={onToggle}>
        {open ? '▼' : '▶'} {t('legend.series', lang)} ({count})
      </Button>
      {open && (
        // v0.10.1547 (operatör: "çok fazla series dönen var, panel aşağıya
        // uzuyor; Grafana'daki gibi olsun") — Grafana tablo lejantı: sabit
        // yükseklik + kaydırma + yapışkan başlık; panel boyu seri sayısından bağımsız.
        <div className="cp-legend-scroll">
        <table style={{ width: '100%', marginTop: 4 }}>
          <thead><tr>
            {head('name', t('legend.series', lang), true)}
            {head('last', t('panelEd.rank.last', lang))}{head('min', t('panelEd.min', lang))}
            {head('max', t('panelEd.rank.max', lang))}{head('mean', t('panelEd.rank.avg', lang))}
            {sumAdditive && head('sum', t('legend.total', lang))}
          </tr></thead>
          <tbody>
            {order.map(i => stats[i]).map((s, k) => { const i = order[k]; return (
              <tr key={`${i}:${s.name}`}
                tabIndex={0}
                // eslint-disable-next-line ui/no-raw-element -- lejant <tr>'si satır boyu tık hedefi; Enter=izole / Boşluk=gizle AYRI eylem (rowKeyboard tek eylemli), <tr> bir button atomu olamaz
                role="button"
                aria-pressed={vis[i] !== false}
                aria-label={tf('legend.rowAria', lang, { name: s.name })}
                style={{
                  opacity: vis[i] === false ? 0.35 : 1,
                  background: focusName === s.name ? 'var(--bg2)' : undefined,
                }}
                // v0.9.793 — hover/fokus SERİYİ VURGULAR (TSP sözleşmesi).
                // Klavye fokusu da aynı kanaldan geçer: vurgu yalnız fareye
                // ait olsaydı Tab'la gezen operatör hangi satırın hangi
                // çizgi olduğunu göremezdi (v0.9.711 erişim dersi).
                onMouseEnter={() => onHover(s.name)}
                onMouseLeave={() => onHover(null, s.name)}
                onFocus={() => onHover(s.name)}
                onBlur={() => onHover(null, s.name)}
                onClick={e => onVisChange(v =>
                  e.ctrlKey || e.metaKey
                    ? toggleSeriesVisibility(v, i)
                    : isolateSeriesVisibility(v, i))}
                onKeyDown={e => {
                  // v0.9.711 — Ctrl+tık klavyeden ERİŞİLEMEZ (review
                  // bulgusu): Enter=izole, Space=tekil gizle/göster.
                  if (e.key === 'Enter') { e.preventDefault(); onVisChange(v => isolateSeriesVisibility(v, i)); }
                  if (e.key === ' ') { e.preventDefault(); onVisChange(v => toggleSeriesVisibility(v, i)); }
                }}>
                <td>
                  <LegendSwatch color={color(i)} dash={dashes?.[i]} />
                  {/* v0.9.1369 — tam ad title'da: lejant Grafana
                      yoğunluğunda kısa kalır (v0.9.539 operatör
                      isteği) ama operatör pod adını üzerine gelerek
                      okuyabilir/kopyalayabilir. */}
                  <span title={fullNames[i] || s.name}>{s.name}</span>
                </td>
                <td className="num">{fmtCell(i, s.stat.last)}</td>
                <td className="num">{fmtCell(i, s.stat.min)}</td>
                <td className="num">{fmtCell(i, s.stat.max)}</td>
                <td className="num">{fmtCell(i, s.stat.mean)}</td>
                {sumAdditive && <td className="num">{fmtCell(i, s.stat.sum)}</td>}
              </tr>
            ); })}
          </tbody>
        </table>
        </div>
      )}
    </div>
  );
}

import { queryErrorMessage, readErrorRaw } from '@/lib/readError';
import './GroupTable.css';
import { memo, lazy, Suspense } from 'react';
import { msSyncKey } from '@/lib/chart/syncNamespace';
import { type TSMode } from '@/components/viz/TimeSeriesPanel';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/ui/Button';
import { isAdditiveUnit } from '@/lib/chart/legendStats';
import { publishCursor } from '@/lib/chart/cursorBus';
import { t, tf, useLang, uiT } from '@/lib/i18n';
import type { PanelData } from './PanelStack';
import type { ChartTimeRegion, ChartThreshold } from '@/lib/chart/overlays';
import { metricPanelMenuAction } from '@/components/ai/metricPanelAsk'; // v0.10.1435

// v0.9.745 (Explore v2) — line modunda panel gövdesi CorePanel'e
// (@grafana/ui motoru, Overview ile AYNI render). Lazy: corePanelEntry
// vendor'ı sayfaya statik bağlamaz (708 bundle dersi).
//
// v0.9.788 — DÖRT mark da yeni motorda (line · bars · area · stacked).
// Kademeli geçiş bitti: mod motoru SEÇMİYOR.
//
// Bunun doğrudan sonucu: SAYFADAKİ ÇİFT SENKRON GRUBU ayrımı SONA ERDİ.
// Eskiden karma bir sayfa (bars paneli + stacked paneli) iki ayrı uPlot
// sync grubuna bölünüyordu ve crosshair motorlar arasında geçmiyordu;
// artık bir sayfadaki tüm paneller aynı motorda, yani tek grupta.
//
// v0.9.793 — son iki fark da kapandı: focusedLabel (GroupTable hover
// vurgusu) CorePanel'in kontrollü odak kanalına, formül panelinin kesikli
// çizgisi de item.dashed'e bağlandı.
//
// v0.9.844 — eski motor SÖKÜLDÜ: TimeSeriesPanel dalı ve onu seçen bayrak
// gitti, panelin TEK gövdesi CorePanelMulti. `TSMode` tipi TSP'den gelmeye
// devam ediyor — dosyanın kendisi YAŞIYOR (RuntimeCharts bayraksız tek-yol
// tüketicisi, PanelStack tipleri oradan alıyor).
const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

// QueryPanel (explore-v2 Phase 2) — one query's chart card in the stack.
// Crosshair syncs across panels via uPlot.sync('explore-v2'); drag-zoom on
// any panel fans out through the parent's zoomWindow. React.memo per the
// plan's perf guards — only the touched panel re-renders on hover/zoom
// state changes that don't concern it.

// Sayfa başına TEK senkron grubu; anahtar motorun x birimini taşır
// (CorePanel = ms). Mod anahtara karışmaz.
//
// v0.9.844 — SYNC_KEY / SYNC_KEY_V2 ikilisi tek anahtara indi. İkisi
// vardı çünkü sayfada iki motor olabiliyordu (saniye-eksenli TSP ve
// ms-eksenli CorePanel); TSP dalı sökülünce ayrım anlamını yitirdi.
// '-ms' eki KALIYOR ve süs değil: uPlot.sync değeri karşı grafiğin
// ölçeğine VALUE olarak taşır, yani ad alanı motorun x birimini
// söylemeye devam etmeli (repoda saniye-eksenli motorlar hâlâ var).
const SYNC_KEY = msSyncKey('explore-v2'); // v0.10.289 — ad alanı tek yerden
const PANEL_HEIGHT = 200;

export const QueryPanel = memo(function QueryPanel({
  panel, mode, hiddenLabels, focusedLabel, zoomWindow, onZoom, onZoomReset, onExemplarClick, logScale, onPin, xRange, onAsk, legend, regions, onRegionClick, onBucket,
}: {
  panel: PanelData;
  mode: TSMode;
  hiddenLabels: Set<string>;
  focusedLabel: string | null;
  zoomWindow: { from: number; to: number } | null;
  xRange?: { from: number; to: number } | null;
  onZoom: (fromSec: number, toSec: number) => void;
  // Grafana-parite M1 — çift-tık: Explore'un lokal zoom geri-yığınını pop eder.
  onZoomReset?: () => void;
  onExemplarClick?: (traceId: string) => void;
  logScale?: boolean;   // v0.8.418 (DE3) — TimeSeriesPanel's log10 y-axis
  // v0.8.419 (DE4) — pin this query to a dashboard. Absent for formula
  // panels and OR-group queries (no dashboard equivalent — see
  // pinToDashboard.ts header), so the button simply doesn't render.
  onPin?: () => void;
  // v0.10.1435 — "✨ CoSRE'ye sor" (panelin ⋯ menüsünde; formül panelinde yok).
  onAsk?: () => void;
  legend?: boolean;     // kendi lejantı (altında GroupTable yoksa)
  /** Deploy ve olay çizgilerine eklenen bantlar (sıçrama, seçilen aralık). */
  regions?: ChartTimeRegion[];
  onRegionClick?: () => void;
  onBucket?: (letter: string, fromNs: number, toNs: number) => void;
}) {
  // S2/Y9 — "Diğer" toplanabilir ölçüde (istek sayısı) öteki çizgilerin hepsinden
  // büyük olabilir ve ekseni ezer: orada yalnız yığında çizilir. Tabloda hep var.
  const lang = useLang();
  const chartSeries = panel.series.filter(s => !s.others || mode === 'stacked' || !isAdditiveUnit(panel.unit));
  return (
    <div style={{
      background: 'var(--bg1)', border: '1px solid var(--border)',
      borderRadius: 8, padding: '10px 14px 8px',
    }}>
      <div style={{
        display: 'flex', alignItems: 'center', gap: 8,
        fontSize: 11, color: 'var(--text2)', marginBottom: 6,
      }}>
        <span style={{
          display: 'inline-flex', alignItems: 'center', justifyContent: 'center',
          width: 18, height: 18, borderRadius: 4, flexShrink: 0,
          background: panel.isFormula ? 'var(--bg3)' : 'var(--accent2)',
          color: panel.isFormula ? 'var(--text2)' : 'var(--bg)',
          border: panel.isFormula ? '1px dashed var(--border)' : '1px solid var(--accent2)',
          fontSize: 11, fontWeight: 700,
        }}>{panel.letter}</span>
        <span className="explore-panel-desc" title={panel.desc}>{panel.desc}</span>
        <span style={{ flex: 1 }} />
        {panel.state === 'ready' && (
          <span style={{ color: 'var(--text3)', flexShrink: 0 }}>
            {tf('mx.x.nSeries', lang, { n: panel.series.filter(s => !s.others).length })}{panel.more > 0 ? tf('ui.g.moreCutByArea', lang, { n: panel.more }) : ''}
            {panel.rowsCapped && (
              <span style={{ color: 'var(--warn)' }}
                title={t('ui.t.queryHit50kRow2', lang)}>
                {' '}{t('ui.t.rowCapReachedList', lang)}
              </span>
            )}
            {panel.unit ? ` · ${panel.unit}` : ''}
          </span>
        )}
        {/* v0.9.824 — karşılaştırma açık ama hayalet çizilmediyse SEBEBİ.
            Sessiz düşürme "önceki dönemde veri yokmuş" diye okunurdu. */}
        {panel.state === 'ready' && panel.compareNote && (
          <span style={{ color: 'var(--warn)' }} title={panel.compareNote}>
            ⚠ {panel.compareNote}
          </span>
        )}
        {onPin && (
          <Button variant="secondary" size="sm" onClick={onPin} style={{ flexShrink: 0 }}
            title={t('ui.t.pinDashboardQueryAdded', lang)}
            aria-label={`${uiT('ui.m.addToDashboard')} (${panel.letter})`}>
            {uiT('ui.m.addToDashboard')}
          </Button>
        )}
      </div>
      {/* v0.9.804 — DÖRT durum, dördü de kendi cümlesini kuruyor. Tek
          `loading` bayrağı varken "hiç sorulmadı" ve "sorgu hata verdi"
          durumları da spinner'a düşüyor ve panel SONSUZA DEK dönüyordu. */}
      {panel.state === 'idle' ? (
        <div style={{
          height: PANEL_HEIGHT, display: 'grid', placeItems: 'center',
          color: 'var(--text3)', fontSize: 12, textAlign: 'center', padding: '0 16px',
        }}>
          {panel.emptyReason}
        </div>
      ) : panel.state === 'loading' ? (
        <div style={{ height: PANEL_HEIGHT, display: 'grid', placeItems: 'center' }}><Spinner /></div>
      ) : panel.state === 'error' ? (
        <div role="alert" style={{
          height: PANEL_HEIGHT, display: 'flex', flexDirection: 'column',
          alignItems: 'center', justifyContent: 'center', gap: 6,
          color: 'var(--err)', fontSize: 12, textAlign: 'center', padding: '0 16px',
        }}>
          <span style={{ fontSize: 18 }}>⚠</span>
          <span>{tf('ui.g.queryFailed', lang, { q: panel.letter })}</span>
          <span title={readErrorRaw(panel.errorMessage)} style={{ color: 'var(--text2)', wordBreak: 'break-word' }}>
            {panel.errorMessage && queryErrorMessage(panel.errorMessage, lang)}
          </span>
        </div>
      ) : panel.series.length === 0 ? (
        <div style={{
          height: PANEL_HEIGHT, display: 'grid', placeItems: 'center',
          color: 'var(--text3)', fontSize: 12, textAlign: 'center', padding: '0 16px',
        }}>
          {panel.emptyReason}
        </div>
      ) : (
        <Suspense fallback={<div style={{ height: PANEL_HEIGHT, display: 'grid', placeItems: 'center' }}><Spinner /></div>}>
          <CorePanelMultiLazy
            title=""
            storageKey={`explore-panel-${panel.key}`}
            height={PANEL_HEIGHT}
            // TSMode ile CorePanel'in viz union'ı artık AYNI dört değer:
            // eşleme yok, düşürme yok — mark olduğu gibi geçer.
            viz={mode}
            unit={panel.unit || undefined}
            items={chartSeries.map(ts => ({
              name: ts.label,
              role: ts.others ? 'muted' as const : 'data' as const,
              series: [{ groupKey: [], points: ts.points
                .filter(pt => pt.value != null)
                .map(pt => ({ time: pt.time, value: pt.value as number })) }],
              exemplars: ts.exemplars,
              // v0.9.793 — formül serisi KESİKLİ: "ölçülmedi, hesaplandı".
              // Panelin ƒ rozeti (yukarıda) zaten kesikli kenarlık kullanıyor;
              // çizgi o dili sürdürür. Lejantta değişiklik yok.
              dashed: panel.isFormula,
            }))}
            // v0.9.824 — önceki dönem. Noktalar buildPanels'te ZATEN bugünün
            // eksenine kaydırıldı; burada yalnız kanala veriliyor. Ad ekini
            // (" (önceki)"), kesikliliği ve soluk rolü CorePanelMulti kendi
            // basıyor — v0.9.764'ün ghost dilinin tek sahibi orası.
            //
            // v0.9.824'te eski motorda hayalet YOKTU (TimeSeriesPanel'in
            // karşılaştırma kanalı hiç olmadı) ve ikinci bir uygulama
            // yazmak, silinmeye aday bir motorda ikinci bir hizalama
            // hatası kaynağı açmak olurdu. v0.9.844'te o motor söküldü —
            // karar geriye dönük olarak doğrulandı.
            ghostItems={panel.ghosts?.length
              ? panel.ghosts.map(g => ({
                  name: g.label,
                  role: 'muted' as const,
                  series: [{ groupKey: [], points: g.points
                    .filter(pt => pt.value != null)
                    .map(pt => ({ time: pt.time, value: pt.value as number })) }],
                }))
              : undefined}
            hiddenNames={legend ? undefined : hiddenLabels}
            focusedLabel={focusedLabel}
            hideLegend={!legend}
            xRange={zoomWindow ?? xRange}
            regions={exploreRegions(panel, regions)}
            onRegionClick={onRegionClick && (() => onRegionClick())}
            regionClickHint={onRegionClick && t('exploreP.spike.markTip', lang)}
            onBucketClick={onBucket && ((from, to) => onBucket(panel.letter, from, to))}
            thresholds={exploreThresholds(panel)}
            logScale={logScale}
            syncKey={SYNC_KEY}
            onCursorTime={publishCursor}
            onExemplarClick={onExemplarClick}
            onZoom={onZoom}
            onZoomReset={onZoomReset}
            menuExtra={onAsk ? [metricPanelMenuAction(onAsk)] : undefined}
          />
        </Suspense>
      )}
    </div>
  );
});


// Saf eşlemeler — deploy ▼ (ns) ve operatör olayları (A7) CorePanel'in
// region kanalına iner: fromSec===toSec ince dikey bant çizer.
function exploreRegions(panel: PanelData, extra?: ChartTimeRegion[]): ChartTimeRegion[] | undefined {
  const out: ChartTimeRegion[] = [...(extra ?? [])];
  for (const d of panel.deploys ?? []) {
    out.push({ fromSec: d / 1e9, toSec: d / 1e9, color: 'var(--accent2)', label: 'deploy' });
  }
  for (const e of panel.events ?? []) {
    out.push({ fromSec: e.timeUnixNs / 1e9, toSec: e.timeUnixNs / 1e9, label: e.label });
  }
  return out.length ? out : undefined;
}

function exploreThresholds(panel: PanelData): ChartThreshold[] | undefined {
  if (!panel.thresholds?.length) return undefined;
  return panel.thresholds.map(t => ({ value: t.value, label: t.label, color: t.color }));
}

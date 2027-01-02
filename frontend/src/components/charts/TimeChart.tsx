import { useEffect, useMemo, useRef, useState } from 'react';
import { useEscLayer } from '@/lib/escLayer';
import uPlot from 'uplot';
import { useThemeTick } from '@/lib/useThemeTick';
import { fmtXTicks, fmtAxisTick, fmtTooltipTime, isByteUnit } from '@/lib/chartFmt';
import { integerSplits, roundCountSplits } from '@/lib/chart/integerSplits';
import { iecTickPlan, measuredAxisSize } from '@/lib/chart/axisSize';
import { timeChartBuildSignature } from '@/lib/chartBuildSig';
import { resolveVar, chartMonoFont } from '@/lib/chart/resolveVar';
import { yRangeHeadroom } from '@/lib/chart/yRange';
import { yRefitScale } from '@/lib/chart/zoomState';
import { xRangePinned, type XPin } from '@/lib/chart/xRange';
import { startBarAlpha, startBarIdx, startBarLineIdx } from '@/lib/chart/startBars';
import { useChartEngine } from '@/lib/chart/engine';
import { buildCursorOpts } from '@/lib/chart/cursorOpts';
import { StatsLegend } from '@/components/chart/StatsLegend';
import { stepGapsRefiner, nearestFilledIdx, isolatedPointsFilter } from '@/lib/chart/gapPolicy';
import { sortedTooltipRows, capTooltipRows } from '@/lib/chart/tooltipModel';
import { decidePinClick, applyPinStyle, clearPinStyle } from '@/lib/chart/tooltipPin';
import { toggleSeriesVisibility, isolateSeriesVisibility, resetSeriesVisibility } from '@/lib/chart/legendVisibility';
import { drawPlayhead, drawThresholds, drawTimeRegions, regionAt, type ChartPlayhead, type ChartThreshold, type ChartTimeRegion } from '@/lib/chart/overlays';
import { drawXMarks, X_MARK_PAD, type ChartXMark } from '@/lib/chart/xMarks';
import { placeTooltip } from '@/lib/chartTooltip';
import { escapeHTML } from '@/lib/utils';
import { stackMatrix } from '@/lib/chart/timeStack';

// TimeChart (v0.8.91) — the ONE time-series primitive. Per-series type
// (bar | line | area), an optional right (dual) axis, drag-to-brush, deploy
// markers, a hover crosshair + per-series tooltip, cross-chart cursor sync.
//
// v0.8.531 — rebuild-vs-setData split (STRUCTURE signature + theme tick
// rebuild; data-only refresh rides setData; live callbacks via refs).
//
// v0.9.98 (chart-consolidation Adım 2) — new uPlot / destroy / ResizeObserver
// / setData fast-path (v0.9.78-79 zoom-koruma) İSKELETİ engine.ts::
// useChartEngine'e çıkarıldı; bu bileşen bir PRESET. TC dual-axis olduğu için
// refitScales'i override eden İLK preset (y/y2 seri-kümeleri ayrı refit).
// DAVRANIŞ birebir korunur (OVC Adım 1 ile aynı seam).

export interface TimeChartSeries {
  key: string;
  label: string;
  // aligned to `times`. null = veri yok → line/area GAP çizer (bar 0).
  // v0.9.73 — sparse metrik serilerinde (p50 gibi trafik-boş bucket)
  // 0 basıp çizgiyi tabana çakmak yerine gerçek boşluk gösterir.
  // v0.10.2477 — undefined = bu x'te bu serinin örneği YOK (uPlot hizalı veri
  // sözleşmesi): ince ızgarada seyrek çubuk (Traces şeridi) — uPlot çubuk
  // genişliğini yalnız undefined olmayan komşulardan ölçer. null'dan farkı:
  // null "boşluk" (çizgi kırılır), undefined "örnek yok" (ölçüme girmez).
  data: (number | null | undefined)[];
  color: string;           // a CSS var() token, resolved at draw time
  // v0.10.1872 — 'points': çizgisiz nokta serisi (az çağrılan servisin tek
  // tek çağrıları); null nokta çizilmez.
  type: 'bar' | 'line' | 'area' | 'points';
  axis?: 'left' | 'right'; // default 'left'
  width?: number;          // line width (line/area)
  // v0.9.73 — line/area üzerinde nokta göster (seyrek serilerde her
  // gerçek örnek okunur; bar'da yok sayılır).
  pointsShow?: boolean;
  // v0.10.1871 (ADDITIVE; öğrenme döngüsü Faz 2 parti B) — yığılı çubuk:
  // aynı anahtarlı 'bar' serileri verildiği sırada üst üste (ilk = en alt;
  // lib/chart/timeStack.ts). Tooltip ve lejant HAM değeri gösterir.
  stack?: string;
  // v0.10.1871 — soluk (gölge) çubuk: daha geniş, düşük opaklık, arkada
  // (beklenen değer). Yalnız 'bar'.
  faint?: boolean;
  // v0.10.1872 — 'points' kipinde içi boş nokta (zemin dolgu, renkli kenar).
  hollow?: boolean;
  // v0.10.2480 (operator-reported: Traces süre çizgisi boşlukları birleştiriyor) —
  // line/area: null HER ZAMAN kırar (stepGapsRefiner'ın tek-kova köprüsü yok);
  // iki yanı boş tek örnek nokta olarak basılır (isolatedPointsFilter), yoksa
  // segment çizilemediği için görünmezdi.
  strictGaps?: boolean;
}

interface Props {
  times: number[];                  // unix seconds, ascending — shared x axis
  series: TimeChartSeries[];
  height?: number;                  // default 150
  leftUnit?: string;
  rightUnit?: string;
  deployMarkers?: number[];         // unix seconds → dashed red vlines
  // Grafana-parite M3 — yatay eşik çizgileri (kesikli çizgi + ihlal bandı +
  // etiket; lib/chart/overlays.ts, TSP/MLC ile aynı görsel dil). Sol ('y')
  // eksene çizilir. Renk default'u var(--warn).
  thresholds?: ChartThreshold[];
  // Grafana-parite M3 — problem/anomali x-bölgeleri (arka-plan gölge + üst
  // şerit + etiket). ProblemDetail problem penceresini geçirir; valToPos
  // canlı ölçeği okur → zoom/brush'ta doğru konum.
  regions?: ChartTimeRegion[];
  onBrush?: (fromMs: number, toMs: number) => void;
  // Grafana-parite M1 — çift-tık: sayfa geri-yığını bir adım pop eder.
  // Verilmezse no-op (mevcut davranış; TC'nin drag'i setScale:false, yerel
  // zoom yok — geri alma tamamen sayfa katmanının işi).
  onZoomReset?: () => void;
  syncKey?: string;                 // uPlot.sync group for cross-chart crosshair
  fmtLeft?: (v: number) => string;  // y label formatter (left)
  fmtRight?: (v: number) => string; // y label formatter (right)
  // Optional x-tick formatter override (unix seconds → label). Default
  // stays the house day-boundary formatter (fmtXTicks); the Problems
  // detail passes its windowed rule (problemTime.fmtHistTick) here.
  fmtX?: (tsSec: number) => string;
  // v0.9.83 pin — v0.9.94'te inert (veriye-fit revert); imza korunuyor.
  xRange?: XPin | null;
  // v0.9.245 — istatistik lejantını kapalı başlat (StatsLegend eşiğini
  // atlar). Trace listesi gibi ASIL içeriğin ekranın üstünde kalması
  // gereken sayfalar için.
  legendCollapsed?: boolean;
  // v0.10.268 — bar genişlik oranı (0..1, varsayılan 0.86). Traces genel
  // bakış şeridi Dynatrace gibi ince çubuk + boşluk ister (0.62); diğer
  // grafikler dokunulmadan kalır.
  barSize?: number;
  // v0.9.489 (operatör: "Series gözükmesine ihtiyacım yok") — lejantı
  // tamamen kaldırır (kapalı tek satır bile yok). Log histogramları gibi
  // seri kimliğinin zaten yüzeydeki chip'lerden okunduğu yerler için.
  hideLegend?: boolean;
  // v0.10.503 (log arama denetimi B8) — lejant satırından süzgece geçiş
  // (StatsLegend.onPick/pickable geçişi); seri indeksiyle çağrılır.
  onSeriesPick?: (i: number) => void;
  seriesPickable?: (i: number) => boolean;
  // v0.10.1066 (operatör: "occurrences decimal yazıyor, düz adet yazsa daha
  // iyi") — sol eksen tam SAYIM: tick'ler tam sayıya yuvarlanır ve yinelenen
  // atılır (max 1.1 → "0, 1"; eskiden "0, 0.55, 1.1"). Oran/süre eksenleri
  // dokunulmadan kalır.
  leftInteger?: boolean;
  // v0.10.1846 (ADDITIVE; öğrenme döngüsü Faz 2 "olayı oynat") — oynatma
  // imleci: dikey çizgi + [fromSec, cursorSec] dolgusu. Yapı imzasına GİRMEZ
  // (her kare yeniden kurulum olurdu); değişince yalnız redraw.
  playhead?: ChartPlayhead | null;
  // v0.10.1895 (ADDITIVE; Log Search Faz 4 dilim 4.1) — bölge şeridine düz
  // tık (CorePanel onRegionClick emsali, aynı isabet: yalnız şerit satırı).
  // İsabet varsa pin işlenmez; verilmezse davranış bayt bayt eski.
  onRegionClick?: (region: ChartTimeRegion) => void;
  // v0.10.2036 (ADDITIVE; operatör ekranı: anomali detayının dar grafiğinde
  // y ekseni değerleri ÜSTTE yatay diziliyordu) — sol y eksenini uPlot'un sol
  // şeridine (side 3, dikey; oluk genişliği ölçülür) koyar. Yalnız mount
  // başına sabit verilir (leftInteger emsali, yapı imzasına girmez);
  // verilmezse eksen bayt bayt eski (üst şerit).
  yAxisLeft?: boolean;
  // 2026-12-31 (ADDITIVE; exception oluşum grafiği, operatör "Öneri A") —
  // sayım çubuğu: `minPx` sıfırdan büyük en küçük çubuğun boyu (büyük dalganın
  // yanındaki tek hata görünür kalır; ipucu ham sayıyı yazar), `maxPx` genişlik
  // tavanı. Sol eksen yuvarlak tik alır. Mount başına sabit.
  countBars?: { minPx: number; maxPx: number };
  // 2027-01-01 (ADDITIVE; Traces şeridi, operatör onaylı) — çubuk BAŞLANGICINDAN sağa, kendi
  // aralığının içinde çizilir; eksen `xRange`e (bütün kovalar) oturur, sıfırdan büyük çubuk en az
  // 2 px, `partialSec`te başlayan (dolmamış) çubuk %45 güçte. Varlığı mount başına sabit.
  startBars?: { partialSec: number | null };
  // Eksen yazı boyu (px, varsayılan 10). Mount başına sabit.
  axisPx?: number;
  // Dikey işaretler (ilk/son görülme); etiket çizim alanının üstünde.
  xMarks?: ChartXMark[];
  // İpucunun zaman satırı (varsayılan fmtTooltipTime) — toplanmış çubuk aralık yazar.
  fmtTipX?: (tsSec: number) => string;
}

// v0.9.75 (chart-consolidation Adım 0) — cssVar/yRange lib/chart/'a çıkarıldı
// (OVC ile byte-identical'dı). v0.9.102 (#3) — local kfmt yerine paylaşılan
// fmtAxisTick (birim-farkında, SI); tek tick formatlayıcı tüm panellerde.

// Bir barın çizilebileceği en büyük piksel genişliği (v0.9.245).
const MAX_BAR_PX = 18;
// startBars: tek hatanın çubuğu büyük sayımın yanında kaybolmasın.
const START_BAR_MIN_PX = 2;

export function TimeChart({
  times, series, height = 150, leftUnit = '', rightUnit = '',
  deployMarkers, thresholds, regions, onBrush, onZoomReset, syncKey, fmtLeft, fmtRight, fmtX, xRange, leftInteger = false,
  legendCollapsed, hideLegend, barSize = 0.86, onSeriesPick, seriesPickable, playhead, onRegionClick, yAxisLeft = false,
  countBars, xMarks, fmtTipX, startBars, axisPx = 10,
}: Props) {
  const hostRef = useRef<HTMLDivElement>(null);
  const ttRef = useRef<HTMLDivElement>(null);
  // Live callbacks + formatters held in refs (v0.8.531): the once-per-build
  // hooks / axis formatters read `.current`, so a caller passing a fresh arrow
  // each render (VolumeChart's inline `fmtRight`) never churns a rebuild — only
  // its PRESENCE (tracked in the build signature) does.
  const onBrushRef = useRef(onBrush); onBrushRef.current = onBrush;
  const xRangeRef = useRef(xRange); xRangeRef.current = xRange;
  const fmtLeftRef = useRef(fmtLeft); fmtLeftRef.current = fmtLeft;
  const fmtRightRef = useRef(fmtRight); fmtRightRef.current = fmtRight;
  const fmtXRef = useRef(fmtX); fmtXRef.current = fmtX;
  const fmtTipXRef = useRef(fmtTipX); fmtTipXRef.current = fmtTipX;
  const startBarsRef = useRef(startBars); startBarsRef.current = startBars;
  // İmlecin altındaki çubuğun başlangıcı (sn): tam renk kalır, diğerleri soluklaşır.
  const hoverBarRef = useRef<number | null>(null);
  const playheadRef = useRef(playhead); playheadRef.current = playhead;
  const regionClickRef = useRef(onRegionClick); regionClickRef.current = onRegionClick;
  const regionsRef = useRef(regions); regionsRef.current = regions;
  const themeTick = useThemeTick();

  // ── Grafana-parite #2: tooltip pin + interaktif lejant (OVC ile aynı) ────
  const [pinned, setPinned] = useState(false);
  const pinRef = useRef<number | null>(null);
  const unpinTooltip = () => {
    pinRef.current = null;
    setPinned(false);
    if (ttRef.current) clearPinStyle(ttRef.current, 'display');
  };
  const visRef = useRef<boolean[] | null>(null);
  const [legendVis, setLegendVis] = useState<boolean[] | null>(null);

  // Pin tetiği (TC): çizim alanına DÜZ TIK — düz tık bu preset'te boştaydı
  // (drag = brush yalnız onBrush'la, çift tık = reset). mousedown→click
  // mesafesi brush kuyruğunu eler — eşik TC'nin brush eşiğiyle AYNI (2px,
  // buildCursorOpts minWidthPx:2): brush'ın ateşlediği her drag pin'den de
  // elenir, 2-4px "hem brush hem pin" aralığı kapanır (review 8/8 #2).
  // detail çift-tık click'lerini eler, dblclick pin'i çözer (#3).
  const attachPinListener = (u: uPlot) => {
    let downX: number | null = null;
    u.over.addEventListener('mousedown', e => { downX = e.clientX; });
    u.over.addEventListener('dblclick', () => unpinTooltip());
    u.over.addEventListener('click', e => {
      // v0.10.1895 — bölge şeridine tık (sürükleme değil, tek tık).
      const onRegion = regionClickRef.current;
      if (onRegion && e.detail <= 1 && (downX == null || Math.abs(e.clientX - downX) < 2)) {
        const r0 = u.over.getBoundingClientRect();
        const hit = regionAt(u, regionsRef.current, 1, e.clientX - r0.left, e.clientY - r0.top);
        if (hit) { onRegion(hit); return; }
      }
      const tt = ttRef.current;
      if (!tt) return;
      const d = decidePinClick({
        pinnedIdx: pinRef.current, cursorIdx: u.cursor.idx,
        dragPx: downX == null ? 0 : Math.abs(e.clientX - downX),
        dragThresholdPx: 2,
        detail: e.detail,
      });
      if (d.action === 'unpin') unpinTooltip();
      else if (d.action === 'pin' && tt.style.display !== 'none') { pinRef.current = d.idx; setPinned(true); applyPinStyle(tt); }
    });
  };

  // Esc → pin çöz. v0.9.950 (E2/Ö28) — KATMAN: pin, altındaki sayfa
  // kısayollarının ÜSTÜNDE ama açık bir menü/modalın ALTINDA. Öncesinde
  // bağımsız bir document dinleyicisiydi ve menüyü kapatan Esc pinlenmiş
  // tooltip'i de çözüyordu. `pinned` state aynası bunun için var: katman
  // yalnız GERÇEKTEN pin varken yığında durmalı, yoksa no-op bir tepe
  // katmanı alttakinin Esc'ini yerdi.
  useEscLayer(pinned, unpinTooltip); // unpinTooltip yalnız ref'lere dokunur — stable

  // uPlot's aligned data — memoised on the DATA inputs only so a poll recomputes
  // it once and either seeds a rebuild (structure changed) or rides setData.
  // v0.10.1871 — yığılı çubuklar: çizim matrisi kümülatif üst, taban ayrı
  // (stackRef; bars disp.y0). Yığın yoksa matris ham veriyle birebir.
  const stacked = useMemo(() => stackMatrix(series), [series]);
  const stackRef = useRef(stacked); stackRef.current = stacked;
  const seriesRef = useRef(series); seriesRef.current = series;
  const chartData = useMemo<uPlot.AlignedData>(
    () => [times, ...stacked.draw] as uPlot.AlignedData,
    [times, stacked],
  );

  // Build signature — everything that forces a full re-create. Series POINT
  // VALUES + the x `times` array are absent (they ride setData). `renderable`
  // (≥2 x points) flips the sig so an empty→data first paint creates the plot.
  const buildSig = timeChartBuildSignature({
    series,
    height, leftUnit, rightUnit, deployMarkers, syncKey,
    hasBrush: !!onBrush, hasFmtLeft: !!fmtLeft, hasFmtRight: !!fmtRight, hasFmtX: !!fmtX,
    renderable: times.length >= 2 && series.length > 0,
    // Grafana-parite M3 — overlay plugin dizileri build anında closure'lar;
    // değer değişimi (yeni eşik / problem penceresi) rebuild ister.
    thresholds, regions, xMarks,
  });

  // buildOptions — renkleri REBUILD ANINDA çöz (tema flip'te motor yeniden
  // çağırır); eski build effect'in opts'unun birebiri. width motordan gelir.
  const buildOptions = (width: number): uPlot.Options => {
    const colors = series.map(s => resolveVar(s.color));
    const gridc = resolveVar('var(--border)');
    const text3 = resolveVar('var(--text3)');
    const axisFont = chartMonoFont(axisPx); // v0.10.980 — tek yığın (--font-mono)
    const hasRight = series.some(s => s.axis === 'right');

    // v0.9.245 — bar genişliğine TAVAN. `Infinity` (maks yok) demek, bucket
    // sayısı azaldıkça barın kartın genişliğini paylaşması demekti: 30 dakikada
    // 7 bucket ~150px'lik bloklar üretiyordu ve grafik bir histogramdan çok
    // renkli sütunlara benziyordu (operatör: "barlar çok büyük"). Grafana da
    // maxBarWidth ile aynı tavanı koyar. Oran (0.86) korunuyor, yani bucket
    // yoğunken davranış birebir aynı — tavan yalnız seyrek bucket'ta devreye
    // girer.
    const minHeight = (minPx: number): uPlot.Series.BarsPathBuilderDisplay => ({
      y0: { unit: 1, values: (u, si) => (u.data[si] as (number | null)[]).map(() => 0) },
      y1: { unit: 1, values: (u, si) => {
        const floor = minPx * (u.scales.y.max ?? 0) * (window.devicePixelRatio || 1) / Math.max(1, u.bbox.height);
        return (u.data[si] as (number | null)[]).map(v => (v ? Math.max(v, floor) : v));
      } },
    });
    // Soluklaşan yalnız ilk (toplam) çubuk; üstündeki hata hep tam kırmızı kalır.
    const firstBar = series.findIndex(s => s.type === 'bar') + 1;
    const barPath = uPlot.paths.bars!(countBars ? {
      size: [barSize, countBars.maxPx], align: 0, radius: 0.12, disp: minHeight(countBars.minPx),
    } : startBars ? {
      size: [barSize, MAX_BAR_PX], align: 1, radius: [0.25, 0],
      disp: { ...minHeight(START_BAR_MIN_PX),
        fill: { unit: 3, values: (u, si) => (u.data[0] as number[]).map(x => colors[si - 1] + startBarAlpha(x, si === firstBar ? hoverBarRef.current : null, startBarsRef.current?.partialSec ?? null)) },
      },
    } : { size: [barSize, MAX_BAR_PX], align: 0 });
    // v0.10.1871 — gölge çubuk: biraz daha geniş (yığının arkasında görünür).
    const faintPath = uPlot.paths.bars!({ size: [Math.min(1, barSize + 0.1), MAX_BAR_PX + 4], align: 0 });
    // v0.10.1871 — yığın katmanı: y0 = kümülatif taban, y1 = kümülatif üst.
    const stackPath = uPlot.paths.bars!({
      size: [barSize, MAX_BAR_PX], align: 0,
      disp: {
        y0: { unit: 1, values: (u, si) => stackRef.current.base[si - 1] ?? [] },
        y1: { unit: 1, values: (u, si) => u.data[si] as (number | null)[] },
      },
    });

    // Overlay plugin — regions (background-most) + threshold lines (Grafana-
    // parite M3) + dashed red deploy vlines. Drawn in a hook so they re-paint
    // on every redraw (incl. setData), tracking the live x/y scales.
    const deployPlugin: uPlot.Plugin = {
      hooks: {
        draw: u => {
          if (regions?.length) drawTimeRegions(u, regions);
          if (xMarks?.length) drawXMarks(u, xMarks);
          if (playheadRef.current) drawPlayhead(u, playheadRef.current);
          if (thresholds?.length) {
            drawThresholds(u, thresholds.map(th => ({
              value: th.value,
              label: th.label,
              side: th.side,
              color: resolveVar(th.color ?? 'var(--warn)'),
            })));
          }
          if (!deployMarkers?.length) return;
          const ctx = u.ctx;
          ctx.save();
          ctx.strokeStyle = resolveVar('var(--err)');
          ctx.globalAlpha = 0.8;
          ctx.lineWidth = 1.4 * devicePixelRatio;
          ctx.setLineDash([4 * devicePixelRatio, 3 * devicePixelRatio]);
          for (const sec of deployMarkers) {
            const x = Math.round(u.valToPos(sec, 'x', true));
            if (x < u.bbox.left || x > u.bbox.left + u.bbox.width) continue;
            ctx.beginPath();
            ctx.moveTo(x, u.bbox.top);
            ctx.lineTo(x, u.bbox.top + u.bbox.height);
            ctx.stroke();
          }
          ctx.restore();
        },
      },
    };

    // Axis whose ticks/splits derive from the LIVE scale max so a setData
    // re-fit updates the gridlines (the old build-time `max` closure would go
    // stale on the fast-path). fmt read through its ref for live formatting.
    // v0.10.1102 — oluk SABİT 38 px değil, axisSize.ts measuredAxisSize.
    // DİKKAT: ana eksen side 0 = uPlot'ta ÜST şerit (v0.8.91'den beri; sola
    // taşımak operatör kararı bekliyor). Orada oluk YÜKSEKLİKtir: punto
    // ölçülür, tabana kelepçelenir (32 px). Etiket GENİŞLİĞİ yalnız sağ (y2,
    // side 1) eksende ölçülür — sol kırpma sınıfı bu presette yalnız orada var.
    const yAxis = (scale: string, side: 0 | 1 | 3, fmtRef: React.MutableRefObject<((v: number) => string) | undefined>, showGrid: boolean, unit: string, integer = false): uPlot.Axis => ({
      scale, side, stroke: text3, size: measuredAxisSize(axisFont), font: axisFont,
      grid: showGrid ? { stroke: gridc, width: 1, dash: [3, 4] } : { show: false },
      // v0.9.245 — kısa tick çentikleri. Etiketler eksene "yapışık" durduğu
      // için hangi sayının hangi çizgiye ait olduğu okunmuyordu (operatör:
      // "x y aksisleri belli belirsiz").
      ticks: { show: true, stroke: gridc, width: 1, size: 3 },
      // 2026-12-18 (A7) — DİKEY bayt ekseni (sağ y2, ya da yAxisLeft ile sol):
      // tick'ler gösterilen IEC biriminde yuvarlak ("2 GiB / 4 GiB"). ÜST şerit
      // (side 0) [0, yarı, tepe] kalır: orada etiketler yatay dizilir, yuvarlak
      // plan 72 px kartta yalnız "0" bırakıyordu (tarayıcıda görüldü).
      splits: u => {
        const mx = (u.scales[scale].max ?? 1);
        if (integer) return countBars ? roundCountSplits(mx) : integerSplits(mx);
        if (side !== 0 && isByteUnit(unit)) return iecTickPlan(u.scales[scale].min ?? 0, mx, u.bbox.height / (window.devicePixelRatio || 1));
        return [0, mx / 2, mx];
      },
      // Consumer fmtLeft/fmtRight still wins; v0.9.102 (Grafana-parity #3) the
      // FALLBACK is now the shared unit-aware fmtAxisTick (was local kfmt) —
      // "125ms" / "1.2k" instead of a bare count.
      values: (_u, sp) => sp.map(v => (fmtRef.current ? fmtRef.current(v) : integer ? String(v) : fmtAxisTick(v, unit))),
    });

    const axes: uPlot.Axis[] = [
      {
        stroke: text3,
        // v0.9.245 — DİKEY gridline + tick. Zaman ekseninde hiç çizgi yoktu,
        // yani bir bar'ın hangi dakikaya düştüğü ancak hover ile anlaşılıyordu.
        // Y ekseniyle aynı faint token + aynı dash, böylece ızgara tek bir
        // görsel dil oluyor.
        grid: { stroke: gridc, width: 1, dash: [3, 4] },
        ticks: { show: true, stroke: gridc, width: 1, size: 3 },
        size: axisPx > 10 ? 22 : 20,
        font: axisFont,
        // v0.8.402 — house day-boundary formatter (fmtXTicks stamps MM-DD on
        // the first tick of each new day); space thins ticks so wider
        // date+time labels never overlap.
        values: (_u, sp) => (fmtXRef.current ? sp.map(fmtXRef.current) : fmtXTicks(sp)),
        space: fmtX || axisPx > 10 ? 90 : 70,
      },
      yAxis('y', yAxisLeft ? 3 : 0, fmtLeftRef, true, leftUnit, leftInteger),
    ];
    if (hasRight) axes.push(yAxis('y2', 1, fmtRightRef, false, rightUnit));

    // Grafana-parite M1 — drag(+sync)+setSelect paylaşımlı buildCursorOpts'tan.
    // TC şekli birebir: drag x yalnız onBrush varken, setScale:false (zoom
    // isteği parent'a gider, yerel rescale yok), 2px eşik, ms'e çevirip
    // onBrushRef'ten canlı çağrı.
    const cz = buildCursorOpts({
      syncKey,
      dragX: !!onBrush,
      setScale: false,
      minWidthPx: 2,
      onZoom: onBrush
        ? (f, t) => onBrushRef.current?.(Math.round(f * 1000), Math.round(t * 1000))
        : undefined,
    });

    const barCells = (u: uPlot) => u.data[firstBar] as (number | null | undefined)[];
    // Yalnız çubuk DEĞİŞİNCE yeniden çizer; fare aynı çubuğun içinde gezerken iş yok.
    const setHoverBar = (u: uPlot, sec: number | null) => {
      if (!startBars || hoverBarRef.current === sec) return;
      hoverBarRef.current = sec;
      u.redraw(true, false);
    };

    return {
      width,
      height,
      ...(xMarks?.length ? { padding: [X_MARK_PAD, null, null, null] as uPlot.Padding } : {}),
      cursor: {
        // v0.10.656 (operatör: "süre çizgisinde kayan nokta olsun, diğer
        // grafiklerdeki gibi") — `show: true` YAZILMAZ: uPlot points.show'u
        // fnOrSelf'ten geçirip HTMLElement bekler; `true` element değil →
        // nokta HİÇ oluşturulmaz (CorePanel.tsx aynı ders). Boyut CorePanel ile
        // aynı (10 px, 2 px kenar).
        x: true, y: false, points: { size: 10, width: 2 },
        // v0.9.84 (madde 4) — seyrek (null'lu) line/area seride hover en
        // yakın DOLU örneğe snap'ler (±2 bucket, sınırsız arama yok).
        dataIdx: (u, sidx, idx, x) => {
          const st = series[sidx - 1];
          if (startBars && st) {
            // Çubukta imleç noktası yok (sol köşede yarım dururdu); ipucu indeksi kendisi bulur.
            return st.type === 'bar' ? null : startBarLineIdx(u.data[0] as number[], barCells(u), u.data[sidx] as (number | null)[], x);
          }
          if (!st || st.type === 'bar') return idx;
          return nearestFilledIdx(u.data[sidx] as (number | null)[], idx, 2);
        },
        ...cz.cursor,
      },
      legend: { show: false },
      scales: {
        // countBars: kenar payı GERÇEKTEN uygulanır (xRangePinned etkisiz; v0.10.734
        // payı hiç çizilmiyor, ilk ve son çubuğun yarısı kesiliyordu).
        x: { time: true, range: (u, mn, mx) => (countBars || startBars) && xRangeRef.current
          ? [xRangeRef.current.from, xRangeRef.current.to] : xRangePinned(u.data[0] as number[], xRangeRef.current, mn, mx) },
        y: { range: yRangeHeadroom },
        ...(hasRight ? { y2: { range: yRangeHeadroom } } : {}),
      },
      axes,
      series: [
        {},
        ...series.map((s, i) => {
          const scale = s.axis === 'right' ? 'y2' : 'y';
          if (s.type === 'bar') {
            if (s.faint) {
              const c = colors[i] + '42'; // ≈ %26 opaklık (mockup .sh)
              return { label: s.label, scale, stroke: c, fill: c, width: 0, paths: faintPath, points: { show: false } } as uPlot.Series;
            }
            return { label: s.label, scale, stroke: colors[i], fill: colors[i], width: 0, paths: s.stack ? stackPath : barPath, points: { show: false } } as uPlot.Series;
          }
          if (s.type === 'points') {
            // v0.10.1872 — çizgisiz nokta: path yok, her dolu örnek bir nokta.
            const fill = s.hollow ? resolveVar('var(--bg1)') : colors[i];
            // SERİ noktası (imleç noktası değil — cursor.points tuzağı ayrı, timeChartCursorPoints.test).
            const dot: uPlot.Series.Points = { show: true, size: 9, width: 1.5, stroke: colors[i], fill };
            return { label: s.label, scale, stroke: colors[i], width: 1.5, paths: () => null, points: dot } as uPlot.Series;
          }
          const base: uPlot.Series = {
            label: s.label, scale, stroke: colors[i], width: s.width ?? 1.8,
            // v0.9.389 (grafik-audit Faz A) — pointsShow yoğunluk tavanlı:
            // sparse-seri varsayımıyla eklenmişti; 2k-nokta seride caller
            // pointsShow geçerse 2k işaret çiziliyordu. TSP'nin ≤300 tier
            // eşiğinin (TimeSeriesPanel.tsx:364) TimeChart karşılığı.
            points: s.pointsShow && (s.data?.length ?? 0) <= 300
              ? { show: true, size: 4 }
              : s.strictGaps ? { show: false, size: 5, filter: isolatedPointsFilter } : { show: false },
            // null = gap; v0.9.84 (madde 3) — tek kaçmış scrape köprülenir
            // (< 1.5×step), gerçek kesinti kırık kalır (stepGapsRefiner).
            // v0.10.2480 — strictGaps: köprü yok (uPlot varsayılanı: null kırar).
            ...(s.strictGaps ? {} : { gaps: stepGapsRefiner }),
          };
          if (s.type === 'area') base.fill = colors[i] + '33';
          return base;
        }),
      ],
      hooks: {
        setSelect: cz.setSelect,
        setCursor: [u => {
          const tt = ttRef.current;
          if (!tt) return;
          // Grafana-parite #2 — pinliyken tooltip donuk (içerik/pozisyon
          // dokunulmaz; crosshair yaşamaya devam eder).
          if (pinRef.current != null) return;
          const idx = u.cursor.idx;
          if (idx == null || u.cursor.left == null || u.cursor.left < 0) { tt.style.display = 'none'; setHoverBar(u, null); return; }
          // Read x + values LIVE from u.data — the setData fast-path may have
          // swapped them without rebuilding this closure. series labels/colours/
          // axis are structural (rebuild on change), so closing over them is safe.
          const xs = u.data[0] as number[];
          const bar = startBars ? startBarIdx(xs, barCells(u), u.posToVal(u.cursor.left, 'x')) : null;
          const tSec = xs[bar ?? idx] as number;
          if (tSec == null) { tt.style.display = 'none'; setHoverBar(u, null); return; }
          setHoverBar(u, bar === null ? null : tSec);
          // v0.8.402 gün ekleme kuralının yerini v0.9.488 aldı (operatör:
          // "burada ay gün yıl yazmıyor"): tarih artık KOŞULSUZ — OVC ile
          // aynı fmtTooltipTime, saniye çözünürlüğü adımdan türer.
          const stepSec = xs.length > 1 ? Math.abs((xs[1] as number) - (xs[0] as number)) : null;
          const ts = fmtTipXRef.current ? escapeHTML(fmtTipXRef.current(tSec)) : fmtTooltipTime(tSec, stepSec);
          // v0.9.101 (Grafana-parity Adım 1) — sorted "all series" tooltip via
          // the shared model: value desc + fmtSmart units (per-axis left/right
          // unit); was naive in-order kfmt with 0-for-gap. Per-series snapped
          // idx (v0.9.84); a genuine gap now drops out instead of reading "0".
          // v0.9.944 (D1/Ö23) — SATIR TAVANI. v0.9.750'de CorePanel'e
          // eklenmişti (operatör: "tooltip grafiği kapatıyor"); v1
          // preset'leri geride kalmıştı ve 40 pod'lu bir panelde 40
          // satırlık tooltip grafiği TAMAMEN örtüyordu. ≤8 satırda no-op,
          // yani dar panellerin çıktısı bayt-bayt aynı.
          const rows = capTooltipRows(sortedTooltipRows(series.map((s, i) => {
            const si = bar !== null && s.type === 'bar' ? bar : u.cursor.idxs?.[i + 1] ?? idx;
            return {
              label: s.label, color: colors[i],
              // Grafana-parite #2 — lejanttan gizlenen seri tooltip'ten de
              // düşer (value null → model satırı atar).
              value: visRef.current?.[i] === false || (startBars && s.type !== 'bar' && u.cursor.idxs?.[i + 1] == null) ? null
                // v0.10.1871 — yığın katmanı HAM değerini gösterir (çizim kümülatif).
                : s.stack ? (seriesRef.current[i]?.data[si] ?? null)
                : ((u.data[i + 1] as (number | null)[])?.[si] ?? null),
              unit: s.axis === 'right' ? rightUnit : leftUnit,
            };
          })));
          if (rows.length === 0) { tt.style.display = 'none'; return; }
          tt.innerHTML = `<div class="ov-tt-t">${ts}</div>` + rows.map(r =>
            `<div class="ov-tt-r"><span class="ov-lbl"><i class="ov-sw" style="background:${escapeHTML(r.color)}"></i><span class="ov-lbl-t" title="${escapeHTML(r.label)}">${escapeHTML(r.label)}</span></span><b>${escapeHTML(r.text)}</b></div>`,
          ).join('');
          tt.style.display = 'block';
          // placeTooltip flip/clamp (MLC/TSP parity) — host is the uPlot mount.
          const host = hostRef.current;
          if (host) {
            const p = placeTooltip(
              u.cursor.left ?? 0, u.cursor.top ?? 0,
              tt.offsetWidth, tt.offsetHeight,
              u.over.clientWidth, u.over.clientHeight,
              u.over.offsetLeft, u.over.offsetTop,
              host.clientWidth, host.clientHeight,
            );
            tt.style.left = `${p.x}px`;
            tt.style.top = `${p.y}px`;
          } else {
            tt.style.left = `${u.cursor.left}px`;
            tt.style.top = `${Math.max(8, u.cursor.top ?? 20)}px`;
          }
        }],
      },
      plugins: [deployPlugin],
    };
  };

  // Yaşam döngüsü motorda (v0.9.98). TC dual-axis → refitScales OVERRIDE:
  // zoomlu fast-path'te y (left seriler) + y2 (right seriler) ayrı refit
  // (motorun batch/setData(false)'i içinde çağrılır). series canlı okunur;
  // chartData zaten series'ten türer → [chartData] dep'i yeterli.
  const plotRef = useChartEngine(hostRef, {
    signature: buildSig,
    height,
    renderable: times.length >= 2 && series.length > 0,
    data: chartData,
    buildOptions,
    // Grafana-parite #2 — rebuild: pin çözülür + lejant görünürlüğü
    // sıfırlanır (MLC emsali) + pin tık dinleyicisi taze u.over'a bağlanır.
    afterBuild: u => {
      if (pinRef.current != null) unpinTooltip();
      visRef.current = null; setLegendVis(null);
      hoverBarRef.current = null;
      attachPinListener(u);
    },
    // Grafana-parite M1 — çift-tık: sayfa geri-yığınına devret (spec canlı
    // okunur, ref gerekmez; verilmezse motor no-op).
    onZoomReset,
    refitScales: (u, data) => {
      const leftIdxs: number[] = [];
      const rightIdxs: number[] = [];
      series.forEach((s, i) => {
        // Grafana-parite #2 — gizli seri y-refit'e girmez (uPlot'un görünür-
        // seri autoscale'i ile uyum); hepsi görünürken eski davranışın birebiri.
        if (visRef.current?.[i] === false) return;
        (s.axis === 'right' ? rightIdxs : leftIdxs).push(i + 1);
      });
      if (leftIdxs.length) u.setScale('y', yRefitScale(data as (number | null)[][], leftIdxs));
      if (rightIdxs.length && u.scales.y2) {
        u.setScale('y2', yRefitScale(data as (number | null)[][], rightIdxs));
      }
    },
  }, themeTick);

  // v0.10.1846 — oynatma imleci değişince yalnız yeniden çiz (rebuild yok).
  useEffect(() => { plotRef.current?.redraw(false); }, [plotRef, playhead?.cursorSec, playhead?.fromSec]);

  // Lejant tıkı → görünürlük (Grafana-parite #2, OVC ile aynı sözleşme):
  // düz tık isolate, Ctrl/Cmd toggle — MLC/TSP v0.5.364 + Grafana ile aynı
  // jest dili (review 8/8 #8); semantik lib/chart/legendVisibility.ts.
  const handleLegendToggle = (i: number, additive: boolean) => {
    const u = plotRef.current;
    if (!u) return;
    const cur = visRef.current ?? resetSeriesVisibility(series.length);
    if (i < 0 || i >= cur.length) return;
    const next = additive ? toggleSeriesVisibility(cur, i) : isolateSeriesVisibility(cur, i);
    visRef.current = next;
    setLegendVis(next);
    next.forEach((show, k) => u.setSeries(k + 1, { show }));
  };

  return (
    <>
      <div className="ov-chart-wrap" style={{ position: 'relative' }}>
        {/* v0.10.24xx (CLS) — uPlot kurulana dek host 0 px'ti: veri gelince grafik
            önce çöküp sonra açılıyor, altındaki tabloyu iki kez itiyordu (/logs). */}
        <div ref={hostRef} style={{ width: '100%', minHeight: height }} />
        <div ref={ttRef} className="ov-tt" style={{ display: 'none' }} />
      </div>
      {/* v0.9.103 (Grafana-parity #1) — grafik altında seri istatistikleri;
          birim seri-başı (dual eksende left/right). Grafana-parite #2 —
          interaktif: tık gizle/göster, Ctrl/Cmd izole. v0.9.489 —
          hideLegend ile tamamen kapatılabilir (log histogramları). */}
      {!hideLegend && <StatsLegend
        series={series.map(s => ({
          label: s.label, color: s.color, values: s.data,
          unit: s.axis === 'right' ? rightUnit : leftUnit,
        }))}
        isVisible={i => legendVis?.[i] ?? true}
        onToggle={handleLegendToggle}
        defaultCollapsed={legendCollapsed}
        onPick={onSeriesPick}
        pickable={seriesPickable}
      />}
    </>
  );
}

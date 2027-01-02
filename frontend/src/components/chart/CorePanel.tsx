// CorePanel — @grafana/ui üzerine kurulan TEK panel sarmalayıcısı (FAZ 2).
//
// Spec: "TEK sarmalayıcı; sayfa başına kopya yok." Kopya sınıfının bedeli
// bu depoda ölçülü: dört uPlot bileşeni byte-benzer yaşam döngüsünü ayrı
// ayrı taşıdı ve v0.9.97 engine.ts o borcu tek yerde kapattı. CorePanel
// aynı hatayı @grafana/ui katmanında BAŞTAN engelliyor — UPlotChart
// importu yalnız burada yasal (corePanelMonopoly testi tarar).
//
// KATMANLAR (tek yönlü akış, FAZ 1 sözleşmesinin devamı):
//   API → DataFrame (dataFrame.ts köprüsü: birim/eşik/null)
//       → AlignedData (framesToAligned)
//       → UPlotChart (@grafana/ui, @internal işaretli — bkz. RİSK)
//   Legend/istatistik/görünürlük bizim saf çekirdeklerden:
//   legendStats + visibleStats + legendVisibility (v0.9.103/483 hattı).
//
// RİSK, AÇIKÇA: UPlotChart ve UPlotConfigBuilder dışa aktarılıyor ama
// docblock'ları "@internal -- not a public API". Majör sürüm göçünde
// kırılabilirler. Bilinçli kabul (operatör kararı, Grafana lisansı
// alınacak; project-grafana-license-decision) — tazmini bu dosyanın TEK
// tüketim noktası olması: kırılırsa değişecek dosya sayısı BİR.
//
// ZAMAN BAĞLAMI BURADA DEĞİL: drag-zoom'un URL-state sahibi
// usePageZoomRange (v0.9.429, "tek sahip"). CorePanel yalnız onZoom/
// onZoomReset callback'i alır ve saniye cinsinden iletir — kendi zoom
// yığını YOK, ikinci bir sahip doğurmayız.
//
// DÖRT DURUM discriminated union: yükleniyor/boş/hata/kısmi. Spec: boş
// durum NEDENİNİ ve sonraki adımı söyler; kısmi veri görsel işaretlenir.

import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useEscLayer } from '@/lib/escLayer';
import type uPlot from 'uplot';
import {
  UPlotChart, UPlotConfigBuilder,
  AxisPlacement, ScaleOrientation, ScaleDirection, ScaleDistribution,
  GraphGradientMode, DrawStyle, PointVisibility,
} from '@grafana/ui';
import type { DataFrame, DecimalCount } from '@grafana/data';
import { framesToAligned, chartTheme } from '@/lib/chart/dataFrame';
import {
  AXIS_FONT_SIZE, axisTickPlan, decimalsForIncr, measuredAxisSize, type MeasuredAxisSize,
  measuredRightPad, type EdgePadFn,
  decimalsForScaledIncr, displayScaleOf, scaleRefTick,
  seriesExtent, paddedExtent,
} from '@/lib/chart/axisSize';
import { IconButton } from '@/components/ui/IconButton';
import { PanelLegend } from './PanelLegend';
import { panelSeriesColors, seriesRoleColor, type SeriesRole } from '@/lib/chart/seriesRole';
import { visibleRangeStats } from '@/lib/chart/visibleStats';
import { resolveLegendCollapsed, isAdditiveUnit } from '@/lib/chart/legendStats';
import {
  toggleSeriesVisibility, isolateSeriesVisibility, resetSeriesVisibility,
  selectedSeriesNames, // v0.10.1435
} from '@/lib/chart/legendVisibility';
import { resolveVar } from '@/lib/chart/resolveVar';
import { bandFillColor } from '@/lib/chart/bandFill';
import { seriesFillOpacity } from '@/lib/chart/seriesFill';
import { isolatedPointsFilter, bridgeGapsRefiner, bridgedPointsFilter } from '@/lib/chart/gapPolicy';
import {
  drawThresholds, drawTimeRegions, drawExemplars, exemplarAt, regionAt, fmtRegionSpan, thresholdSoftRange, yScaleSoftMin,
  type ChartThreshold, type ChartTimeRegion, type ChartExemplar,
} from '@/lib/chart/overlays';
import {
  stackData, stackBands, seriesDrawOrder, drawPosOf, reorderSeries,
} from '@/lib/chart/stacking';
import { bucketWindowNs } from '@/lib/chart/bucketWindow';
import { timeScaleRange } from '@/lib/chart/xRange';
import { alignedToCsv } from '@/lib/chart/exportCsv';
import { keepSmall } from '@/lib/chart/smallValue';
import { sortedTooltipRows, capTooltipRows } from '@/lib/chart/tooltipModel';
import { decidePinGesture, applyPinStyle, clearPinStyle } from '@/lib/chart/tooltipPin';
import { resolveFocusIdx, focusSeriesStyle } from '@/lib/chart/seriesFocus';
import { placeTooltip, tooltipClampBox } from '@/lib/chartTooltip';
import { axisLabel, numericText } from '@/lib/chart/localizeDisplay';
import { fmtTooltipTime } from '@/lib/chartFmt';
import { getItem, setItem, legendCollapseKey } from '@/lib/storage';
import { useThemeTick } from '@/lib/useThemeTick';
import { fmtSmart, seriesCueDashes } from '@/lib/chartFmt';
import { Spinner, Empty } from '@/components/Spinner';
import { Button, MenuItem } from '@/components/ui';
import type { PanelMenuAction } from '@/lib/chart/panelMenu';
import { PANEL_GAP, fullscreenPlotHeight } from '@/lib/chart/fullscreenHeight';
import { escapeHTML } from '@/lib/utils';
import { t, useLang, type Lang } from '@/lib/i18n';

// bucketWindowAt (v0.9.789) — sayfa koordinatındaki bir tıkı, tıklanan
// bucket'ın ns penceresine çevirir. Çizim alanı DIŞINDA (eksen şeridi,
// başlık boşluğu, lejant kenarı) kalan tık null döner: bucket-tık
// "grafiğe tıkladım" jestidir, karta değil.
//
// Modül kapsamında ve saf: tek iş, uPlot'un canlı ölçeğinden x değerini
// okuyup saf bucketWindow çekirdeğine devretmek. Eksen MİLİSANİYE
// (dataFrame.ts köprü sözleşmesi) → unitsPerSec = 1000.
function bucketWindowAt(u: uPlot, clientX: number, clientY: number) {
  const r = u.over.getBoundingClientRect();
  const left = clientX - r.left;
  const top = clientY - r.top;
  if (left < 0 || left > u.over.clientWidth) return null;
  if (top < 0 || top > u.over.clientHeight) return null;
  const xMs = u.posToVal(left, 'x');
  if (!isFinite(xMs)) return null;
  const xs = u.data[0] as number[] | undefined;
  if (!xs || xs.length === 0) return null;
  return bucketWindowNs(xs, xMs, 1000);
}

// v0.9.792 — pin AFORDANSI. Tooltip'in ALT satırına soluk tek satır; yalnız
// pin YOKKEN yazılır (pinliyken setCursor erken döner, yerine applyPinStyle'ın
// "📌 sabit — tık / Esc çözer" başlık satırı geçer). Token'lar note satırıyla
// aynı (10px / var(--text3)) — panelde üçüncü bir tipografi dili doğmaz.
// v0.9.799 — imleç noktası ölçüleri. Kutu 10px, kenarlık 2px → görünen
// dolu çekirdek 6px (uplot.css: box-sizing border-box + background-clip
// padding-box), kenarlık yarı saydam bir hale olur. Grafana TimeSeries'in
// imleç noktası ölçüsü de bu civarda (seri nokta çapı × 2).
const CURSOR_POINT_PX = 10;
const CURSOR_POINT_BORDER_PX = 2;
// v0.10.1355 — yalıtık örnek noktası çapı (Grafana TimeSeries varsayılan
// pointSize'ı 5). Çizgi kalınlığından (1.5) büyük olmalı: builder
// `pointSize < lineWidth` iken size'ı undefined yazar → uPlot çapı NaN olur
// ve nokta görünmez (v0.9.799'daki imleç zincirinin aynısı).
const ISOLATED_POINT_PX = 5;

// v0.10.1102 — y oluğu ÖLÇEN builder. @grafana/ui'nin AxisProps.size'ı
// yalnız sayı kabul ediyor (verilmezse sabit 'Inter' ile ölçen
// calculateAxisSize devreye girer — v0.9.799 kusuru). uPlot ise size'ı
// `(self, values, axisIdx, cycleNum)` geri çağrısı olarak da alır ve
// ÇİZECEĞİ etiketlerle çağırır. Kurulan config'te y ekseninin size'ı
// measuredAxisSize ile değiştirilir; builder config'i önbelleğe aldığı için
// yazım her çağrıda aynı nesneye iner (idempotent). Grafana yüzeyi değişmez:
// aynı sınıf, yalnız getConfig'in son adımı.
//
// 2026-12-18 — `bridgeNullRuns` > 0 ise (açık tercih, CorePanelProps) çizgi
// serilerine kısa boşluk köprüsü + köprüye duyarlı yalıtık-nokta süzgeci
// aynı son adımda yazılır; @grafana/ui'nin seri kurucusu `gaps` alanını
// taşımıyor. 0 / verilmedi → config bayt-aynı (SIKI doktrin).
//
// 2026-12-19 — sağ pay ÖLÇÜLÜR (axisSize.measuredRightPad): @grafana/ui'nin
// sabit 8 px sağ payı, sağ uca yakın son x etiketini tuvalde kırpıyordu.
// Diğer kenarlar @grafana/ui varsayılanı; dizi KOPYALANIR (DEFAULT_PLOT_CONFIG
// paylaşılan nesne, yerinde değiştirilmez).
class MeasuredAxisConfigBuilder extends UPlotConfigBuilder {
  private readonly ySize: MeasuredAxisSize;
  private readonly bridgeRuns: number;
  private readonly rightPad: EdgePadFn;
  constructor(ySize: MeasuredAxisSize, bridgeRuns = 0, rightPad: EdgePadFn) {
    super();
    this.ySize = ySize;
    this.bridgeRuns = bridgeRuns;
    this.rightPad = rightPad;
  }
  getConfig() {
    const cfg = super.getConfig();
    const pad = cfg.padding ?? [null, null, null, null];
    cfg.padding = [pad[0], this.rightPad, pad[2], pad[3]];
    for (const a of cfg.axes ?? []) {
      if (a.scale === 'y') a.size = this.ySize;
      if (a.scale === 'y2') a.size = this.ySize; // v0.10.2443 — sağ eksen de ölçülür
    }
    if (this.bridgeRuns > 0) {
      const gaps = bridgeGapsRefiner(this.bridgeRuns);
      const pts = bridgedPointsFilter(this.bridgeRuns);
      for (const sr of (cfg.series ?? []).slice(1)) {
        // Yalnız çizgi/alan dalı (yalıtık-nokta süzgeci orada kurulu); çubuk değil.
        if (sr.points?.filter !== isolatedPointsFilter) continue;
        sr.gaps = gaps;
        sr.points.filter = pts;
      }
    }
    return cfg;
  }
}

// v0.10.928 — ipucu içindeki ayraç iç çizgi: --divider.
const pinTipHtml = (lang: Lang) =>
  '<div class="ov-tt-tip" style="margin-top:4px;padding-top:4px;' +
  'border-top:1px solid var(--divider);color:var(--text3);font-size:10px">' +
  `${escapeHTML(t('mx.x.pinTip', lang))}</div>`;

export type PanelData =
  | { state: 'loading' }
  | { state: 'error'; message: string }
  // Boş durum SEBEP taşır: "veri yok" bir hüküm değil, bir açıklamadır.
  | { state: 'empty'; reason: string; hint?: string }
  // partial: kısmi veri açıklaması (ör. "son 2 dk henüz eksik") — spec
  // "kısmi veri görsel işaretlenir".
  | { state: 'ready'; frames: DataFrame[]; partial?: string };

export interface CorePanelProps {
  // v0.10.1247 — lejant varsayılan AÇIK (Grafana paritesi: HTTP Metrics
  // sekmesi). Verilmezse v0.9.743 kararı: varsayılan kapalı. Kullanıcının
  // kayıtlı tercihi her iki durumda da kazanır.
  legendDefaultOpen?: boolean;
  // Görünen başlık. BOŞ ya da yalnız boşluk → başlık öğesi HİÇ çizilmez
  // (v0.10.978): görsel başlığı kendi kabuğunda taşıyan çağıranlar
  // (MultiLineChart, PanelRenderer, QueryPanel, MetricQueryEditor,
  // TracePodCharts) title="" verir; boş bir <h3> ekran okuyucuda içeriksiz
  // bir başlık düğümüydü (v0.10.976 incelemesi). Başlık satırının kendisi
  // kalır («kısmi» rozeti + ⋯ menüsü), kardeş paneller kaymaz.
  title: string;
  // v0.10.978 — Kökün ERİŞİLEBİLİR ADI, açıkça. Verilirse kök `role="group"`
  // + `aria-label` taşır (TracePodCharts kabıyla aynı dil). Verilmezse kök ad
  // TAŞIMAZ: role=group ile saran çağıran çift duyurmasın, başlıklı panelde
  // ad zaten <h3>'ten okunur.
  ariaLabel?: string;
  data: PanelData;
  height?: number;
  // Seri rolleri (indeksle hizalı, eksikse 'data'): hata serisi kırmızı,
  // başarı yeşil — ROL ÇAĞIRANDAN gelir, etiketten tahmin edilmez
  // (seriesRole.ts gerekçesi).
  roles?: SeriesRole[];
  // v0.10.968 — seri başına AÇIK renk (indeksle hizalı, eksik/undefined →
  // rolün adı-hash rengi). Trace › Metrics karşılaştırması aynı panelde iki
  // pod'un hash'i aynı yuvaya düşünce ikisini aynı renkte çiziyordu; çağıran
  // çakışmasız atamayı (seriesColorsFor, karşılaştırma sırası) buradan verir.
  colors?: (string | undefined)[];
  // uPlot saniye cinsinden brush aralığı — usePageZoomRange.handleZoom'a.
  onZoom?: (fromSec: number, toSec: number) => void;
  // Çift tık: bir adım geri (usePageZoomRange.handleZoomReset).
  onZoomReset?: () => void;
  // Aynı sayfadaki paneller aynı anahtarı verir → uPlot native cursor
  // senkronu (spec: senkron crosshair).
  syncKey?: string;
  logScale?: boolean;
  // v0.10.916 (operator-reported: Trace Metrics bellek grafiği) — çizgi
  // panelde de y tabanı 0. Varsayılan otomatik aralık veriye oturur:
  // 505.26–505.83 MiB arasında gezen bir seri paneli boydan boya dolduran
  // "zirveler" gibi çizilir, oysa değişim %0.1. Kaynak (CPU/bellek)
  // panelleri miktardır; Datadog/Dynatrace bunları sıfırdan çizer.
  zeroBase?: boolean;
  // Legend tablosunun localStorage kimliği (resolveLegendCollapsed).
  storageKey: string;
  // Eşikler KONFİGÜRASYONDAN gelir (spec: hard-coded değil). Çizgi +
  // ihlal bandı + sağ-kenar etiket — overlays.drawThresholds (M3
  // çekirdeği, dört preset'le birebir aynı görsel).
  thresholds?: ChartThreshold[];
  // Annotation'lar (deploy/incident pencereleri) AYRI VERİ YOLU: chart
  // sorgusuna karışmaz, çağıran kendi fetch'inden verir (spec şartı).
  // {fromSec,toSec} — fromSec===toSec dikey çizgi gibi ince bant çizer.
  regions?: ChartTimeRegion[];
  // Başlangıçta GİZLİ seriler (ada göre) — ChartCard defaultHidden
  // paritesi (v0.9.720): Response time P99'u kapalı açar, lejant açar.
  // Kullanıcı dokunuşu seri kümesi değişene dek kalıcıdır.
  defaultHidden?: string[];
  // v0.9.725 — x ekseni SORGU aralığına mıhlanır (saniye, epoch).
  // Grafana her zaman seçili [from,to]'yu çizer: kenarlar = aralık
  // kenarı; verilmezse uPlot veriden türetir (eski davranış) ve
  // eksende sağlı-sollu ölü boşluk kalır (operatör bulgusu).
  xRange?: { from: number; to: number } | null;
  // Dürüstlük notu ("+N operasyon daha…", satır tavanı) — grafiğin
  // altında soluk tek satır. ChartCard.note paritesi.
  note?: string | null;
  // "Sorguyu göster" menü kalemi için: paneli besleyen sorgunun/isteğin
  // insan-okur özeti. Verilmezse kalem çizilmez.
  queryText?: string;
  // v0.10.284 (chart audit B2, Dilim 1.1) — dört ölü prop kanalı SİLİNDİ:
  // bands (p50-p99 prop bandı), connectNulls (spanNulls eşiği),
  // headerExtra (başlık yuvası), logScaleToggle (menü log anahtarı).
  // Hiçbirinin tüketicisi yoktu; yeni prop tüketicisiyle birlikte iner
  // (corePanelEntry.tsx "yarım kablo bırakmıyoruz"). Boşluk doktrini
  // artık koşulsuz SIKI (spanNulls: false); log ölçek yalnız logScale prop'u.
  // v0.9.1163 (operatör-raporlu: "panellerde çift ⋯") — DEVREDİLEN menü
  // satırları. Paneli SARAN bir kabuk (MetricPanel'in "her metrik bir
  // kapıdır" affordance'ı) kendi kebabını bastırıp eylemlerini buraya
  // verir; panelin ⋯'ü onları listesinin BAŞINA, ayraçla, kendi satır
  // atomuyla basar. Sözleşme + gerekçeler: lib/chart/panelMenu.ts.
  //
  // Bir ÇİZİM girdisi DEĞİL: hiçbir config bağımlılık dizisine girmez
  // (v0.9.704 destroy/recreate dersi) — her render'da yeni bir dizi
  // kimliği gelmesi uPlot'a dokunmaz.
  menuExtra?: PanelMenuAction[];
  // v0.9.737 tek-tık büyütme → v0.9.742 (operatör tercihi): tık artık
  // ÇAĞIRANIN verdiği eyleme gider (ör. Metrics sayfasına navigasyon);
  // tam ekran menüde duruyor. Drag-zoom ve çift-tık (zoom reset) ile
  // çatışmaz: >5px sürüklenen basış tık sayılmaz, tek tık 250ms
  // çift-tık beklemesinden sonra işler.
  onExpandClick?: () => void;
  // v0.9.744 (Explore v2) — seri-hizalı exemplar ◆ listeleri (frames ile
  // aynı indeks). Tık önceliği: ◆ isabeti trace açar (onExemplarClick),
  // panel tık-eylemi (onExpandClick) ancak isabet yoksa çalışır.
  exemplars?: (ChartExemplar[] | undefined)[];
  onExemplarClick?: (traceId: string) => void;
  // v0.10.180 — bant şeridine tık (etüt «anomali işaretleri» dilim 2). Öncelik
  // exemplar ◆'dan sonra, bucket/expand'dan önce; hover'da tooltip bölgeyi
  // anlatır (etiket · başlangıç → son · süre · «tıkla → çekmece» ipucu).
  onRegionClick?: (region: ChartTimeRegion) => void;
  /** v0.10.182 — tıklanabilir bant ipucu (varsayılan «tıkla → çekmece»; /pod «tıkla → servis sayfası») */
  regionClickHint?: string;
  // v0.9.789 — "spike → exemplar": çizim alanına DÜZ TIK, tıklanan
  // bucket'ın zaman penceresini NANOSANİYE olarak çağırana verir
  // (çağıran tipik olarak o pencerenin temsilci trace'ini açar).
  // v0.7.22'den beri MultiLineChart'ın kancasıydı; v2 motoruna taşındı
  // ve Service sayfasının error-rate/latency panelleri buradan çiziliyor.
  //
  // Pencere hesabı SAF: lib/chart/bucketWindow. v0.9.789'da MLC'nin eski
  // gövdesi de AYNI fonksiyonu çağırsın diye ayrıştırılmıştı (iki kopya =
  // aynı tıkta iki farklı exemplar); o gövde v0.9.844'te söküldü, modül
  // kaldı — hesap hâlâ tek yerde ve testli.
  //
  // JEST ÖNCELİĞİ (yukarıdan aşağı): exemplar ◆ isabeti > bucket-tık >
  // onExpandClick. Sürükleme (>5px) ve çift-tık (zoom-geri) elenir —
  // onExpandClick'in 250ms bekleme koruması bucket-tık için de geçerli.
  onBucketClick?: (fromNs: number, toNs: number) => void;
  /** Köşedeki ipucu; verilmezse "tık → örnek trace", boş dize gizler. */
  bucketClickHint?: string;
  // v0.9.745 (Explore v2) — KONTROLLÜ görünürlük modu: Explore'da lejant
  // GroupTable'dadır; hiddenNames verildiğinde iç lejant durumu değil BU
  // küme görünürlüğün kaynağıdır (ada göre). hideLegend iç tabloyu
  // gizler. onCursorTime crosshair zamanını (unix sn; null=ayrıldı)
  // yayınlar — cursorBus buradan beslenir.
  hiddenNames?: Set<string>;
  hideLegend?: boolean;
  onCursorTime?: (timeSec: number | null) => void;
  /** İpucu kutusunun sonuna o anın ek satırı (ör. hata oranı); null = satır yok. */
  tipExtra?: (timeSec: number) => { label: string; text: string } | null;
  // v0.9.793 — KONTROLLÜ odak (TimeSeriesPanel.focusedLabel sözleşmesinin
  // birebiri): verilen etiketin serisi tam opaklıkta + yarım piksel kalın
  // çizilir, ötekiler soluklaşır. Explore'da lejant GroupTable'dadır ve
  // satır hover'ı buradan iner (QueryPanel:27'de "v2'de henüz yok" diye
  // belgelenen boşluk). Panel KENDİ lejantını çiziyorsa satır hover'ı da
  // aynı kanaldan geçer — prop verilmediğinde iç hover kazanır.
  focusedLabel?: string | null;
  // v0.10.1435 — operatörün SEÇİLİ serileri (panelden "Bu grafiği açıkla"):
  // lejant tıkıyla izole edilen / gizlenmeyen ≤3 seri. Hepsi görünürken ya da
  // 3'ten fazla seri görünürken boş liste. Yalnız seçim DEĞİŞİNCE çağrılır;
  // bir çizim girdisi değil (config bağımlılığına girmez).
  onFocusChange?: (names: string[]) => void;
  // v0.9.764 (mockup dilim 3) — frame-hizalı KESİKLİ çizim işareti:
  // önceki-dönem hayaleti (Grafana timeShift görünümü). true olan
  // frame 5-4 kesikli, dolgusuz çizilir; rol rengi aynen (muted
  // öneriliyor ama çağıranın kararı).
  dashed?: boolean[];
  // v0.10.2443 (Runtime kartları, madde 1) — SAĞ EKSEN, frame-hizalı. true
  // olan seri ikinci ölçeğe ('y2') biner; sağda kendi birimiyle (o frame'in
  // display processor'ı) bir eksen çizilir, ızgara solun. Verilmezse ya da
  // hepsi false ise config bayt bayt eskisi (tek 'y' ölçeği). Eşik / ◆ /
  // yığın sol ölçekte kalır; sağ seri yığına katılmaz (kesikli gibi ham).
  rightAxis?: boolean[];
  /** Sağ eksen etiketi (ör. "p99 gecikme (ms)"); PRİMİTİF — config kimliği yıkılmaz. */
  rightAxisLabel?: string;
  // v0.10.2443 (madde 3) — ALT–ÜST BANT: [alt frame, üst frame] arası dolgu
  // (uPlot band). Dolgu üst kenarın renginden ~%13 alfa (bandFillColor).
  // Yığın ailesinde yok sayılır (orada bantlar kümülatif katmanların).
  fillBetween?: [number, number];
  // v0.9.799 — emphasis[] KANALI KALDIRILDI. v0.9.798'de tek tüketicisi
  // Overview'ın "Toplam" çizgisiydi; operatör o çizgiyi büyük
  // grafiklerden geri aldırınca kanal tüketicisiz kaldı. Ölü bir prop
  // bırakmak, bir sonraki okuyucuya "bu kablo çalışıyor" diye yalan
  // söylerdi (CLAUDE.md: geriye-uyum şimi YOK).
  // v0.9.785 — çizim markı. 'line' varsayılan (bugünkü davranış, bayt
  // bayt); 'bars' Grafana'nın Bars draw-style'ı. PRİMİTİF string olarak
  // taşınır — nesne/dizi bir prop config kimliğini her render'da yıkar
  // (v0.9.704 destroy/recreate dersi).
  //
  // v0.9.788 — union DÖRDE çıktı, Explore'un mark kümesiyle birebir:
  //   • 'area'    = line dalı + kalın dolgu (başka fark yok).
  //   • 'stacked' = yığılmış ALAN. Kümülatif matris yalnız ÇİZİME gider;
  //     tooltip/lejant/CSV ham değeri okur (aşağıdaki ham-veri kanalı).
  // Union genişledi ve QueryPanel kapısı da genişledi — ikisi birlikte,
  // "gelemeyecek mark'ı tipte vaat etme" kuralı gereği.
  //
  // v0.9.808 — union BEŞE çıktı: 'stacked-bars' = yığılmış ÇUBUK. Aynı
  // kümülatif matris, farklı mark (DrawStyle.Bars) ve TERS çizim sırası
  // (stacking.seriesDrawOrder — gerekçe orada). Dashboard'ın
  // 'stacked-bar' markı buraya düşer; bant YOKTUR, çubuklar opaktır ve
  // tooltip yine HAM katman değerini okur.
  viz?: 'line' | 'bars' | 'area' | 'stacked' | 'stacked-bars';
  // v0.10.1908 (Login HTTP kartı, audit §6.2) — GÖMÜLÜ mod: çerçevesiz kök
  // (`.card` yok), üst satır (başlık/rozet/⋯ menü) yok, sürükle-seçim kapalı.
  // Tooltip, imleç eşlemesi (syncKey) ve lejant aynen çalışır. Kabuğu çağıran
  // çizer (kendi kartının içine gömmek için). PRİMİTİF boolean: config kimliği
  // yıkılmaz. Verilmediğinde davranış bayt bayt eskisi.
  embedded?: boolean;
  // v0.10.2464 (operatör-raporlu, Metrics sekmesi runtime kartları) — DÜZ
  // ÇİZGİ: line/area dalında seri dolgusu yok, 9.+ seriye renk-dışı kesikli
  // desen yok (kesikli yalnız çağıranın `dashed` işaretlediği eşik / sınır /
  // sağ eksen serisi). fillBetween bandı etkilenmez. PRİMİTİF boolean;
  // verilmezse config bayt-aynı. Karar: lib/chart/seriesFill.
  plain?: boolean;
  // 2026-12-18 (operatör: /database detay grafikleri 1 dk kovada parça parça)
  // — AÇIK KÖPRÜLEME: en çok bu kadar ardışık null kova komşuları arasında
  // çizgiyle bağlanır, daha uzun sessizlik boşluk kalır; köprüyle bağlı örnek
  // nokta basılmaz. Verilmezse / 0 → SIKI doktrin (spanNulls: false, her null
  // kırar; operatör onayı 2026-08-06), config bayt-aynı. PRİMİTİF sayı.
  // Tüketiciler: pages/databases DatabaseTrendCards ve (v0.10.2673)
  // pages/external HostTrendCharts (Hata % · gecikme).
  bridgeNullRuns?: number;
  // 2026-12-30 (Service › Metrics pod kartları). Hepsi eklemeli; verilmezse çıktı ve config aynıdır.
  /** Seri başına çizgi kalınlığı (indeksle hizalı, eksikse 1.5; çubukta yok sayılır). */
  widths?: (number | undefined)[];
  /** İlk seri EN ÜSTE boyanır (çizim sırası ters): öne çıkan pod'lar soluk pod'ların altında kalmaz. */
  frontFirst?: boolean;
  /** İmleç kutusu yalnız Shift / Alt basılıyken ve bant üzerinde çıkar; seri başına imleç noktası
   *  çizilmez. Değerleri kart kendi başlığında yazar. Shift+tık sabitleme aynen çalışır. */
  quietTip?: boolean;
  /** Başlıksız panelin (pano: ad çerçevede) yalnız tam ekranda yazılan adı; yoksa ariaLabel. */
  fullscreenTitle?: string;
  /** Başlığın hemen sağı (bilgi simgesi). */
  titleExtra?: ReactNode;
  /** ⋯ menüsünün solundaki büyük değer. */
  headValue?: ReactNode;
  /** Tablonun üstünde kısa, tıklanır lejant. */
  quickLegend?: boolean;
  /** Kısa lejantta atılan ortak ad başı (ör. "/api/v1"); ipucu, tablo ve CSV tam adla. */
  namePrefix?: string;
  /** Başlığın altındaki satır. */
  subline?: ReactNode;
  /** Kartın kendi lejantı. Verilince seri tablosu yalnız tam ekranda çizilir. */
  footer?: ReactNode;
  /** uPlot örneği kurulunca (ve her yeniden kurulumda) çağrılır. */
  onPlot?: (u: uPlot) => void;
}

/** fullNameOf — frame'in kısaltılmamış seri adı (v0.9.1369).
 *  Kırpma yapılmamış panellerde undefined döner ve çağıran kısa ada
 *  düşer, yani davranış değişmez. `meta.custom` Grafana'nın serbest
 *  alanı; okuma dar tutuldu ki tip zorlaması (as any) gerekmesin. */
function fullNameOf(frame: { meta?: { custom?: Record<string, unknown> } } | undefined):
  string | undefined {
  const v = frame?.meta?.custom?.fullName;
  return typeof v === 'string' && v ? v : undefined;
}

export function CorePanel({
  title, ariaLabel, data, height: panelHeight = 200, roles, colors, onZoom, onZoomReset, syncKey, logScale, zeroBase, storageKey, legendDefaultOpen,
  thresholds, regions, queryText,
  defaultHidden, xRange, note, onExpandClick, exemplars, onExemplarClick, onRegionClick, regionClickHint,
  onBucketClick, bucketClickHint, hiddenNames, hideLegend, onCursorTime, dashed, viz = 'line',
  tipExtra, focusedLabel, menuExtra, onFocusChange, embedded, rightAxis, rightAxisLabel, fillBetween, plain, bridgeNullRuns,
  widths, frontFirst, quietTip, fullscreenTitle, titleExtra, headValue, subline, footer, onPlot, quickLegend, namePrefix,
}: CorePanelProps) {
  const lang = useLang();
  const wrapRef = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  // Tema değişince config yeniden kurulmalı (renkler draw anında çözülür;
  // useThemeTick data-theme mutasyonunda sayaç artırır — mevcut desen).
  const themeTick = useThemeTick();
  // v0.9.704 (self-review 🟠) — config'i KİMLİK değişimi yıkmasın.
  // Grafana UPlotChart config'i === ile karşılaştırır; farklıysa uPlot
  // DESTROY+RECREATE eder. Inline thresholds={[...]} her parent render'da
  // yeni kimlik üretir → her poll tick'inde canvas yıkılırdı (flicker,
  // sync kaybı, 16ms ihlali). Callback ref'e, overlay props içerik
  // imzasına biner; yalnız İÇERİK değişince rebuild.
  const onZoomRef = useRef(onZoom);
  onZoomRef.current = onZoom;
  // FAZ 2D — panel menüsü durumları. Tam ekran CSS overlay: route/DOM
  // taşıma yok, ESC ile çıkılır. Log toggle logScale prop'unu TOHUM alır.
  const [menuOpen, setMenuOpen] = useState(false);
  const [fullscreen, setFullscreen] = useState(false);
  // Tam ekranda grafik, başlık / not / lejanttan kalan yüksekliği doldurur
  // (ölçülür; lejant açılıp kapanınca yeniden). Normal boyda panelin kendi boyu.
  const [fullHeight, setFullHeight] = useState(0);
  const height = fullscreen && fullHeight > 0 ? fullHeight : panelHeight;
  // Tam ekranda lejant açık gelir; düğmesi yalnız bu görünümü kapatır.
  const [fullLegendOpen, setFullLegendOpen] = useState(true);
  const toggleFullscreen = (on: boolean) => { setFullscreen(on); setFullLegendOpen(true); setFullHeight(0); };
  // v0.9.737 — tek-tık/tam-ekran ayrımı için basış konumu + bekleme.
  const clickRef = useRef<{ x: number; y: number } | null>(null);
  const clickTimerRef = useRef<number | null>(null);
  // v0.9.744 — exemplar'lar draw-hook'ta REF'ten okunur: poll'da yeni
  // dizi gelse de config yeniden kurulmaz (704 kimlik dersi).
  const exemplarsRef = useRef(exemplars);
  exemplarsRef.current = exemplars;
  const exemplarClickRef = useRef(onExemplarClick);
  exemplarClickRef.current = onExemplarClick;
  const regionClickRef = useRef(onRegionClick);
  regionClickRef.current = onRegionClick;
  const regionClickHintRef = useRef(regionClickHint);
  regionClickHintRef.current = regionClickHint;
  const regionsRef = useRef(regions);
  regionsRef.current = regions;
  // v0.9.789 — bucket-tık callback'i de REF'te (onZoomRef deseni).
  // Çağıranlar her render'da taze bir ok fonksiyonu veriyor; kimliği bir
  // bağımlılık dizisine sokmak uPlot'u her poll tick'inde destroy/recreate
  // ederdi (v0.9.704 dersi). Bu yüzden hiçbir dep dizisinde YOK —
  // corePanelContracts 'onBucketClick,' pini bunu çiviler.
  const bucketClickRef = useRef(onBucketClick);
  bucketClickRef.current = onBucketClick;
  const onCursorTimeRef = useRef(onCursorTime);
  onCursorTimeRef.current = onCursorTime;
  const tipExtraRef = useRef(tipExtra);
  tipExtraRef.current = tipExtra;
  const [showQuery, setShowQuery] = useState(false);
  const effLog = !!logScale;

  // v0.9.950 (E2/Ö28) — Esc KATMAN yığınında. Tam ekran ve menü AYRI
  // katmanlar: tam ekranken menüyü açan operatörün ilk Esc'i menüyü,
  // ikincisi tam ekranı kapatır (LIFO). Öncesinde ikisi de bağımsız
  // document dinleyicisiydi ve tek Esc İKİSİNİ birden kapatıyordu.
  useEscLayer(fullscreen, () => toggleFullscreen(false));
  // Bağımlılık dizisi yok: tam ekranda her çizimde ölçer (aynı değer yeniden çizmez).
  useLayoutEffect(() => {
    if (!fullscreen) return;
    const measure = () => {
      const wrap = wrapRef.current;
      const box = wrap?.parentElement;
      if (!wrap || !box) return;
      const rest = Array.from(box.children).filter(c => c !== wrap).map(c => (c as HTMLElement).offsetHeight);
      setFullHeight(fullscreenPlotHeight(window.innerHeight, rest, panelHeight));
    };
    measure();
    window.addEventListener('resize', measure);
    return () => window.removeEventListener('resize', measure);
  });

  // v0.9.711 (self-review WCAG bulgusu, kendim doğruladım) — menü
  // klavye sözleşmesi: role=menu vaat edip ESC/dış-tık vermemek ekran
  // okuyucuya yalan söylemek. ESC kapatır, dışarı tık kapatır.
  const menuRef = useRef<HTMLSpanElement | null>(null);
  // v0.9.950 (E2/Ö28) — menü kendi katmanı; tam ekranın ÜSTÜNDE açılırsa
  // ilk Esc menüyü kapatır (LIFO), tam ekranı değil.
  useEscLayer(menuOpen, () => setMenuOpen(false));
  useEffect(() => {
    if (!menuOpen) return;
    // v0.9.950 (E2/Ö28) — Esc katmanda (useEscLayer, aşağıda); burada
    // yalnız dış-tık kaldı.
    const onDown = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) setMenuOpen(false);
    };
    window.addEventListener('mousedown', onDown);
    return () => {
      window.removeEventListener('mousedown', onDown);
    };
  }, [menuOpen]);

  useEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    setWidth(el.clientWidth);
    return () => ro.disconnect();
  }, []);

  const frames = data.state === 'ready' ? data.frames : [];
  const aligned = useMemo(() => framesToAligned(frames), [frames]);

  // Görünürlük: tıkla = izole, Ctrl/Cmd = çoklu seçim (spec). Sorgu
  // TETİKLEMEZ — yalnız çizim gizlenir.
  const [visLocal, setVis] = useState<boolean[]>([]);
  useEffect(() => {
    const v = resetSeriesVisibility(aligned.names.length);
    // v0.9.720 — defaultHidden tohumu (yalnız seri kümesi değişince).
    if (defaultHidden?.length) {
      aligned.names.forEach((n, i) => { if (defaultHidden.includes(n)) v[i] = false; });
    }
    setVis(v);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [aligned.names.join('|')]);
  // v0.9.745 — kontrollü mod: hiddenNames verildiyse görünürlüğün kaynağı
  // ODUR (iç lejant durumu değil); ada göre türetilir.
  const vis = useMemo(
    () => hiddenNames
      ? aligned.names.map(n => !hiddenNames.has(n))
      : visLocal,
    [hiddenNames, visLocal, aligned.names.join('|')]);
  // v0.10.1435 — seçili seriler → çağıran (yalnız değişince; geri çağrı ref'te).
  const onFocusChangeRef = useRef(onFocusChange);
  onFocusChangeRef.current = onFocusChange;
  const selectedKey = useMemo(() => selectedSeriesNames(aligned.names, vis).join('\u001f'), [aligned.names, vis]);
  useEffect(() => {
    onFocusChangeRef.current?.(selectedKey ? selectedKey.split('\u001f') : []);
  }, [selectedKey]);

  // ── v0.9.788 — HAM VERİ KANALI (yığılmış alan) ────────────────────────
  //
  // Kümülatif matris `aligned`'a YAZILMAZ. aligned ham kalır ve lejant
  // istatistikleri, CSV ve tooltip ONDAN okur; uPlot'a giden `drawData`
  // ayrı bir türetmedir. Tek matris tutsaydık stacked'te tooltip
  // KÜMÜLATİF değeri "bu serinin değeri" diye gösterirdi — grafiğin en
  // çok güvenilen parçası yalan söylerdi (TSP:609-625 aynı dersi
  // bundleRef ile öğrenmişti).
  // v0.9.808 — yığın AİLESİ iki marklı: alan ('stacked') ve çubuk
  // ('stacked-bars'). Kümülatif matris, gizleme yeniden hesabı, pxAlign,
  // düz dolgu ve exemplar bastırması İKİSİNDE de aynı — o yüzden `stacked`
  // aileyi temsil eder. Ayrışan iki şey var ve ikisi de aşağıda ADIYLA
  // ayrılmış: bantlar (çubukta YOK) ve çizim sırası (çubukta TERS).
  const stackedBars = viz === 'stacked-bars';
  const stacked = viz === 'stacked' || stackedBars;
  // v0.9.811 — `bars` config useMemo'sunun İÇİNDEYDİ, artık bileşen
  // kapsamında: y ölçeği (config'in en başında kurulur) de çubuk mu
  // çiziyoruz sorusunu sormak zorunda. İki ayrı tanım yerine tek yer —
  // ikisi ayrışsaydı taban bir markta sıfırlanır ötekinde kalırdı.
  const bars = viz === 'bars' || stackedBars;
  const hiddenIdx = useMemo(() => {
    const s = new Set<number>();
    vis.forEach((show, i) => { if (show === false) s.add(i); });
    return s;
  }, [vis]);
  // Gizleme = YENİDEN HESAP: bir katman kapanınca üsttekiler gerçekten
  // aşağı iner. Bu bir VERİ memo'su, config değil — ' vis,' config
  // bağımlılığına girmez (corePanelContracts 🟠 pini korunur).
  // v0.10.383 (dış skill denetimi A2) — kesikli (hayalet/karşılaştırma)
  // seriler yığının evrenine ait değil: toplama katılmaz, ham çizilir.
  const rawIdx = useMemo(() => {
    const s = new Set<number>();
    dashed?.forEach((d, i) => { if (d) s.add(i); });
    // v0.10.2443 — sağ eksen serisi başka bir ölçekte: yığına katılmaz.
    rightAxis?.forEach((r, i) => { if (r) s.add(i); });
    return s;
  }, [dashed, rightAxis]);
  // v0.10.2443 — sağ eksen var mı + içerik imzası (config bağımlılığı; dizi
  // kimliği değil — inline [] her render'da yeni kimlik = sürekli yıkım).
  const rightSig = rightAxis?.some(Boolean) ? rightAxis.map(r => (r ? 1 : 0)).join('') : '';
  const hasRight = rightSig !== '';
  // Sağ eksen biçimi ilk sağ frame'in display processor'ından; ref'ten CANLI
  // (framesRef deseni — birim değişimi config'i yıkmaz).
  const rightIdxRef = useRef(-1);
  rightIdxRef.current = rightAxis ? rightAxis.findIndex(Boolean) : -1;
  // Sol eksen biçimi ilk SOL frame'den (sağ seri ilk sırada olsa da).
  const leftIdxRef = useRef(0);
  leftIdxRef.current = hasRight ? Math.max(0, frames.findIndex((_, i) => !rightAxis?.[i])) : 0;
  const stackedData = useMemo(
    () => (stacked ? stackData(aligned.data, hiddenIdx, rawIdx) : aligned.data),
    [stacked, aligned, hiddenIdx, rawIdx]);
  // ÇİZİM SIRASI (v0.9.808). uPlot sonraki seriyi ÜSTE boyar ve bars path
  // builder her çubuğu TABANDAN çizer: kümülatifte en üst katman en uzun
  // olduğundan mantıksal sırada çizmek alttakileri tamamen örter. Ters
  // sırada (en uzun önce) doğru yığın görünür. Kimlik sırası dışındaki her
  // markta bu tablo [0..n-1]'dir, yani ek bir kod yolu doğmaz.
  const drawOrder = useMemo(
    () => seriesDrawOrder(aligned.names.length, stackedBars || !!frontFirst),
    [aligned.names.length, stackedBars, frontFirst]);
  // Ters tablo: MANTIKSAL indeks → çizim pozisyonu. uPlot'un 1-tabanlı
  // series[] dizisine dokunan üç yol bundan geçer (görünürlük, tooltip'in
  // cursor.idxs okuması, odak stilleri); lejant/istatistik/CSV mantıksal
  // sırada kalır.
  const drawPos = useMemo(() => drawPosOf(drawOrder), [drawOrder]);
  const drawData = useMemo(
    () => reorderSeries(stackedData, drawOrder), [stackedData, drawOrder]);
  // Bantlar TÜRETİLMİŞ veridir: liste her render'da yeni kimlik alır, o
  // yüzden config imzasına İÇERİKÇE katılır (v0.9.704 — kimliğe bağlansa
  // her poll tick'i uPlot'u destroy/recreate ederdi).
  //
  // v0.9.808 — yığılmış ÇUBUKTA bant YOK: bant iki çizgi ARASINI doldurur,
  // çubuk zaten tabandan dolu çizilir. Bant eklemek üst üste binen iki
  // dolgu üretirdi (ve uPlot'un "bir seri en fazla bir bandın üst kenarı"
  // kuralına gereksizce yüklenirdi).
  const stackedBands = useMemo(
    () => (stacked && !stackedBars ? stackBands(aligned.names.length, hiddenIdx, rawIdx) : null),
    [stacked, stackedBars, aligned.names.length, hiddenIdx, rawIdx]);
  // v0.9.788 — bant imzası: yalnız yığın bantları (prop bands v0.10.284'te
  // silindi); imzada tutmak sahte rebuild üretirdi.
  const PIN_TIP_HTML = pinTipHtml(lang);
  const overlaySig = JSON.stringify([
    thresholds ?? null, regions ?? null, stackedBands,
    // v0.10.2443 — alt–üst bant çifti (içerikçe; prop bands değil).
    fillBetween ?? null,
  ]);

  // Görünen aralık (uPlot x scale) — legend istatistikleri bundan.
  const [xWin, setXWin] = useState<[number, number] | null>(null);

  // v0.9.793 — "uPlot canlı mı" TEK ifade. Hem JSX kapısı hem de plotRef'e
  // bağımlı efektlerin tetiği: örnek MOUNT ANINDA doğar (ilk render'da
  // width 0'dır, ResizeObserver ölçene kadar UPlotChart hiç çizilmez), o
  // yüzden yalnız kendi girdisine bakan bir efekt plotRef'i sonsuza dek
  // null görebilir. focusedLabel bunu canlı yakaladı: mount'ta verilen odak
  // hiç uygulanmıyordu (hover'la gelen odak çalıştığı için gözden kaçardı).
  const plotMounted = data.state === 'ready' && width > 0 && aligned.data[0].length >= 2;

  // Görünürlük uPlot'a setSeries ile uygulanır — config rebuild DEĞİL.
  const plotRef = useRef<uPlot | null>(null);
  // v0.9.710 — tooltip. Kapanışlar config rebuild'ine bağlı kalmasın
  // diye canlı durum ref'lerde (TimeChart deseni: veri u.data'dan LIVE
  // okunur, yapısal olanlar rebuild'de tazelenir).
  const ttRef = useRef<HTMLDivElement | null>(null);
  const visRef = useRef<boolean[]>([]);
  visRef.current = vis;
  const framesRef = useRef(frames);
  framesRef.current = frames;
  // v0.9.788 — HAM matris ref'i. Tooltip bugüne dek u.data'dan okuyordu;
  // stacked'te u.data KÜMÜLATİF olduğu için oradan okumak yalan olurdu.
  // Her modda buradan okunur: line/bars/area'da drawData === aligned.data
  // olduğundan davranış bayt bayt aynıdır, stacked'te ise doğru olur.
  const rawRef = useRef(aligned.data);
  rawRef.current = aligned.data;

  // ── v0.9.792 — tooltip sabitleme (Grafana-parite #2, v2 motorunda) ────────
  // pinRef: pinli veri index'i (null = pin yok). Dört preset'in (OVC/TC/MLC/
  // TSP) taşıdığı sözleşmenin CorePanel karşılığı; karar mantığı saf ve
  // paylaşımlı (tooltipPin.decidePinGesture), burada yalnız DOM tarafı var.
  // Ad da paylaşımlı: dört preset'in hepsinde `pinRef`.
  //
  // Ref, state DEĞİL — ve hiçbir bağımlılık dizisine GİRMEZ (v0.9.704 kimlik
  // dersi): pin bir çizim durumu değil, tooltip DOM'unun donma anahtarıdır.
  // State olsaydı her pin/unpin panelin tümünü yeniden render ederdi; config
  // dizisine sızsaydı uPlot'u destroy/recreate ederdi. corePanelContracts'ın
  // 'pinRef' + 'pinnedIdx' dep yasağı pinleri bunu çiviler.
  const [pinned, setPinned] = useState(false);
  // Sessiz kartta Shift+tık: kutu gizliyse aynı imleçte bir kez çizdirilir.
  const forceTipRef = useRef(false);
  const onPlotRef = useRef(onPlot);
  onPlotRef.current = onPlot;
  const pinRef = useRef<number | null>(null);
  const unpinTooltip = () => {
    pinRef.current = null;
    setPinned(false);
    if (ttRef.current) clearPinStyle(ttRef.current, 'display');
  };
  // Esc → pin çöz. v0.9.950 (E2/Ö28) — KATMAN: pin, altındaki sayfa
  // kısayollarının ÜSTÜNDE ama açık bir menü/modalın ALTINDA. Öncesinde
  // bağımsız bir document dinleyicisiydi ve menüyü kapatan Esc pinlenmiş
  // tooltip'i de çözüyordu. `pinned` state aynası bunun için var: katman
  // yalnız GERÇEKTEN pin varken yığında durmalı, yoksa no-op bir tepe
  // katmanı alttakinin Esc'ini yerdi.
  useEscLayer(pinned, unpinTooltip);

  useEffect(() => {
    const u = plotRef.current;
    if (!u) return;
    // v0.9.808 — döngü ÇİZİM pozisyonunda: uPlot'un series[i+1]'i çizim
    // sırasındaki seridir, görünürlük bayrağı ise mantıksal seriye ait.
    // Kimlik sırasında (yığılmış çubuk dışındaki her mark) drawOrder[i]===i
    // olduğundan davranış bayt bayt eskisidir.
    drawOrder.forEach((li, i) => {
      const show = vis[li];
      if (u.series[i + 1] && u.series[i + 1].show !== show) {
        u.setSeries(i + 1, { show }, false);
      }
    });
    u.redraw(false, true); // v0.9.744 — gizlenen serinin ◆'ları da kalksın
  }, [drawOrder, vis]);

  // ── v0.9.1368 — y tick ONDALIĞI (operatör: "memory hep aynı değer") ─────
  //
  // Ondalık, değerin büyüklüğünden DEĞİL tick adımından türer; adım da
  // GÖSTERİLEN birimde ölçülür. Gerekçenin tamamı
  // axisSize.ts/decimalsForScaledIncr'de. Tick kümesi ÇİZİMDEN ÖNCE
  // tahmin edilir (1/2/5 merdiveni); uçlar TÜM seriden + eşikten okunur.
  //
  // Buradan çıkan sayı eksen + tooltip + lejant hücrelerinin ORTAK
  // ondalığı: üçü aynı display processor'ı çağırıyor, üçü de aynı
  // çözünürlükte okunmalı (v0.9.774'ün "tek kaynak" sözleşmesi). 0 ise
  // hiç geçilmez ve bugünkü Grafana otomatiği aynen sürer.
  //
  // v0.10.1102 — OLUK bu plandan ARTIK ölçülmüyor. Tahmin edilen etiket
  // uPlot'un çizdiğiyle ayrışıyordu (uPlot 1/2/2.5/5 merdiveni: "12.5"
  // planda yoktu, oluk "10" genişliğinde kaldı → "2.5"). Oluk uPlot'un
  // size geri çağrısında çizilen etiketlerden ölçülür (config'te
  // measuredAxisSize); eski "yalnız büyür" mandalı da gereksizleşti —
  // genişlik config kimliğinin parçası değil, uPlot rebuild'siz yerleştirir.
  const yTickDecimals = useMemo((): number => {
    if (data.state !== 'ready' || frames.length === 0) return 0;
    // v0.10.384 — plan eşiği de görsün (ölçek eşiğe uzar).
    const thrRow = (thresholds ?? []).map(t => t.value).filter(v => Number.isFinite(v));
    // v0.10.2443 — sağ eksen serileri sol eksenin ondalığını sürmez.
    const leftCols = (drawData.slice(1) as (number | null)[][]).filter((_, k) => !rightAxis?.[drawOrder[k]]);
    const ext = seriesExtent([...leftCols, ...(thrRow.length ? [thrRow] : [])]);
    if (!ext) return 0;
    // Log ölçekte dolgu yok (decade'ler zaten sınırları kapsıyor).
    const [lo, hi] = effLog ? ext : paddedExtent(ext);
    // Çizim yüksekliği ≈ panel yüksekliği − x ekseni şeridi.
    const plan = axisTickPlan(lo, hi, Math.max(40, height - 34), effLog);
    if (plan.ticks.length === 0) return 0;
    const disp = frames[leftIdxRef.current]?.fields[1].display;
    // Ölçek en BÜYÜK tick'ten geri okunur: biçimlendirici birimi ona
    // göre seçiyor ("0" tick'i 6.85 TiB'lik eksende ölçeği ele vermez).
    const ref = scaleRefTick(plan.ticks);
    return disp
      ? decimalsForScaledIncr(plan.incr, displayScaleOf(ref, numericText(disp(ref).text)))
      : decimalsForIncr(plan.incr);
  }, [data.state, frames, drawData, effLog, height, thresholds, rightAxis, drawOrder]);

  // uPlot hook'ları (eksen/tooltip) config kurulduğu anki closure'ı taşır;
  // ondalık ref'ten CANLI okunur ki veri değişimi grafiği
  // destroy/recreate ETMESİN (v0.9.704 kimlik dersi, framesRef emsali).
  const yDecRef = useRef(yTickDecimals);
  yDecRef.current = yTickDecimals;

  // Panel içi çakışmasız renkler (panelSeriesColors); çizim, tooltip ve lejant aynı diziyi okur.
  // Her çizimde hesaplanır (ucuz); config yalnız değer değişince kurulur (deps'te join).
  const lineCols = panelSeriesColors(aligned.names, roles, colors);
  const config = useMemo(() => {
    const theme = chartTheme();
    // v0.10.1102 — ölçüm fontu = @grafana/ui'nin eksene yazdığı font
    // (UPlotAxisBuilder: `${12}px ${theme.typography.fontFamily}`).
    const axisFont = `${AXIS_FONT_SIZE}px ${theme.typography.fontFamily}`;
    const b = new MeasuredAxisConfigBuilder(
      measuredAxisSize(axisFont), bridgeNullRuns ?? 0, measuredRightPad(axisFont));
    b.addScale({
      scaleKey: 'x', isTime: true,
      orientation: ScaleOrientation.Horizontal, direction: ScaleDirection.Right,
      // v0.9.725 — Grafana paritesi: x SORGU aralığına mıhlı (kenar =
      // aralık kenarı). uPlot x ms cinsinden (onZoom /1000 gerekçesi),
      // xRange sn gelir.
      //
      // v0.9.1042 (operator-reported: Clusters ekseni 3h pencerede
      // 00:00–21:00) — xRange YOKKEN `undefined` bırakmak "veriden
      // türet" DEĞİLDİ: @grafana/ui zaman eksenine kendi sayısal
      // rangeFn'ini kuruyor (pad 0.1 + nice-number yuvarlama) ve eksen
      // veriden saatlerce taşıyordu. Veri-fit artık açık kimlik
      // fonksiyonu (timeScaleRange, tablo-testli).
      range: ((_u, dataMin, dataMax) =>
        timeScaleRange(xRange, dataMin, dataMax)) as uPlot.Scale['range'],
    });
    b.addScale({
      scaleKey: 'y',
      orientation: ScaleOrientation.Vertical, direction: ScaleDirection.Up,
      distribution: effLog ? ScaleDistribution.Log : ScaleDistribution.Linear,
      log: effLog ? 10 : undefined,
      // ── v0.9.811 — ÇUBUK AİLESİNDE TABAN SIFIR ────────────────────────
      //
      // Bir çubuğun UZUNLUĞU değeri kodlar; okur onu tabandan ölçer. uPlot
      // otomatik aralığı ise veriye göre kayıyor: 1200-1260 arasında gezen
      // bir seride taban ~1190 olur ve 1200'lük çubuk 1260'lık çubuğun
      // BEŞTE BİRİ boyunda çizilir. Aynı grafik çizgi olarak çizilseydi
      // doğru olurdu (çizgide kodlanan KONUM, uzunluk değil) — o yüzden
      // line/area DOKUNULMADAN kalıyor; bu bir mark kuralı, panel kuralı
      // değil. Grafana'nın Bar chart varsayılanı da budur.
      //
      // `min: 0` DEĞİL `softMin: 0`: negatif değer taşıyan bir seride
      // (delta metriği, fark paneli) sıfırı sert taban yapmak veriyi
      // KIRPARDI. @grafana/ui softMin'i uPlot'un soft-mode 1'ine çevirir
      // ve uPlot yalnız veri minimumu ≥ 0 iken tabanı 0'a çeker; negatif
      // veride soft limit yok sayılır. Log ölçekte de güvenli: builder
      // softMin ≤ 0'ı Log dağılımında null'lar (sıfır log'da tanımsız).
      softMin: yScaleSoftMin({ bars, zeroBase, log: effLog }),
      // v0.10.384 (dış skill denetimi A8) — eşik ölçeğe girer; aksi hâlde
      // seri eşiğin altındayken thresholdVisible çizgiyi eler ve panel
      // "eşik yok" gibi görünür (alarm önizlemesi, pod CPU limiti).
      ...thresholdSoftRange(thresholds, { log: effLog, bars }),
    });
    // v0.10.2443 — sağ ölçek (yalnız sağ seri varken). Doğrusal, taban 0
    // yumuşak: gecikme / oran miktardır; negatif veri kırpılmaz (softMin).
    if (hasRight) {
      b.addScale({
        scaleKey: 'y2',
        orientation: ScaleOrientation.Vertical, direction: ScaleDirection.Up,
        distribution: ScaleDistribution.Linear,
        softMin: 0,
      });
    }
    b.addAxis({ scaleKey: 'x', isTime: true, placement: AxisPlacement.Bottom, theme });
    b.addAxis({
      scaleKey: 'y', placement: AxisPlacement.Left, theme,
      // v0.9.774 — eksen BİRİMLİ. Tooltip (aşağıda) v0.9.710'dan beri
      // display processor'dan geçiyordu, eksen ise ham fmtSmart'taydı:
      // aynı panelde tooltip "1.04 s" derken eksen "1042" yazıyordu.
      // Birim ÇEVİRİSİ elle yazılmaz (dataFrame.ts sözleşmesi) — ilk
      // frame'in display'i çağrılır. Frame'ler ref'ten CANLI okunur:
      // config bağımlılığına girmezler, yani birim değişimi uPlot'u
      // destroy/recreate ETMEZ (v0.9.704 kimlik dersi).
      //
      // v0.9.799 (operatör-bildirimi: "failure-rate panelinde her tick
      // '0 req/s'") — İKİNCİ PARAMETRE artık geçiriliyor. @grafana/ui'nin
      // eksen sarmalayıcısı tick ARTIŞINDAN ondalık türetip
      // formatValue(v, decimals) diye çağırıyor; biz onu YUTUYORDUK ve
      // display processor kendi otomatiğine düşüyordu — küçük aralıkta
      // ya "0.0500" gibi gereksiz uzun ya da (kırpılınca) "0" okunuyordu.
      // Adı `adjacentDecimals`: verildiğinde processor sondaki sıfırları
      // da kırpar, yani 0-0.2 aralığı "0.05 / 0.1 / 0.15" olur, 0-300
      // aralığı tam sayı kalır. Grafana TimeSeries ekseninin birebiri.
      formatValue: (v: unknown, decimals?: DecimalCount) => {
        const n = typeof v === 'number' ? v : Number(v);
        const disp = framesRef.current[leftIdxRef.current]?.fields[1].display;
        if (!disp || n == null || !isFinite(n)) return fmtSmart(n);
        // v0.9.1368 — @grafana/ui'nin ondalığı ile bizimki MAKSİMUMLANIR:
        // onunki ham tick artışından türüyor (bytes ekseninde hep 0 →
        // `undefined` geçiyor), bizimki gösterilen birimden. Hassasiyet
        // hiçbir panelde DÜŞMEZ, yalnız gerektiğinde artar.
        const dec = Math.max(decimals ?? 0, yDecRef.current);
        return axisLabel(n, disp(n, dec > 0 ? dec : undefined));
      },
      // v0.9.799 — OLUK GENİŞLİĞİ BİZDEN (operatör-bildirimi: "eksende
      // 00 req/s yazıyor"). Grafana'nın otomatiği en uzun etiketi SABİT
      // 'Inter' fontuyla ölçüyor; Coremetry'de o font yok, ölçüm çizilen
      // fonttan dar çıkıyor ve etiketin baş rakamı kırpılıyor
      // (axisSize.ts dosya başı). v0.10.1102 — AxisProps.size yalnız SAYI
      // alıyor; ölçen geri çağrıyı MeasuredAxisConfigBuilder getConfig'te
      // y eksenine yazar (sabit sayı = tahmin edilen etiket = kırpma).
    });
    // v0.10.2443 — sağ eksen: kendi frame'inin birimi (ör. ms), ızgara yok
    // (iki ızgara okunmaz), etiket çağırandan. Ondalık Grafana otomatiği.
    if (hasRight) {
      b.addAxis({
        scaleKey: 'y2', placement: AxisPlacement.Right, theme,
        grid: { show: false },
        label: rightAxisLabel || undefined,
        formatValue: (v: unknown, decimals?: DecimalCount) => {
          const n = typeof v === 'number' ? v : Number(v);
          const disp = framesRef.current[rightIdxRef.current]?.fields[1].display;
          if (!disp || n == null || !isFinite(n)) return fmtSmart(n);
          return axisLabel(n, disp(n, decimals ?? undefined));
        },
      });
    }
    // v0.9.785 — bars markı. Grafana'nın kendi UPlotSeriesBuilder'ı
    // drawStyle=Bars görünce path builder'ı `bars({size:[barWidthFactor,
    // barMaxWidth]})` ile kurar. İKİ alan da ŞART:
    //   • barWidthFactor 0.6 → bucket'ın %60'ı çubuk, %40'ı nefes payı.
    //   • barMaxWidth 40px → v0.9.245 dersi ("barlar çok büyük"): eski
    //     motor [0.85, Infinity] kullanıyordu ve seyrek pencerede tek
    //     çubuk yarım paneli kaplıyordu. Tavan olmadan bars okunmuyor.
    // showPoints AÇIKÇA geçilir: builder Auto'yu görmezse points.show'u
    // hiç set etmez ve uPlot çubukların TEPESİNE nokta basar
    // (UPlotSeriesBuilder.mjs — Auto + Bars = points kapalı).
    //
    // v0.9.788 — area/stacked dalları. area SADECE dolgu kalınlığıdır
    // (Grafana'nın "Fill opacity" kaydırağı); stacked'in çizgi/mark
    // ayarı da line'ın aynısıdır — farkı VERİ (kümülatif matris) ve
    // BANTLAR yapar, mark değil.
    //
    // v0.9.808 — 'stacked-bars' İKİ dala birden girer: mark tarafında
    // `bars` (DrawStyle.Bars + genişlik tavanı), veri tarafında `stacked`
    // (kümülatif matris + pxAlign + düz dolgu). Ayrıştığı tek yer dolgu
    // OPAKLIĞI: kümülatif çubuklar tabandan çizildiği için üst üste
    // biner ve yarı saydam bir çubuk altındaki daha uzun çubuğu gösterip
    // rengi kirletir — 100 bir tercih değil, ters çizim sırasının şartı.
    //
    // DÖNGÜ ÇİZİM SIRASINDA, `i` MANTIKSAL indeks: rol/kesikli/renk hep
    // mantıksal seriye ait, uPlot'a eklenme SIRASI ise drawOrder'dan gelir.
    // 2026-11-21 — renk dışı ipucu: 9. veri serisinden itibaren desen (seriesDash).
    const cue = plain ? [] : seriesCueDashes(aligned.names.length, roles, dashed);
    // v0.10.2443 — çözülmüş çizgi renkleri (mantıksal indeks): alt–üst bant
    // dolgusu üst kenarın rengini buradan okur (ikinci bir renk çözümü yok).
    const lineColors: string[] = [];
    drawOrder.forEach((i) => {
      const name = aligned.names[i];
      lineColors[i] = resolveVar(lineCols[i] ?? seriesRoleColor(name, roles?.[i] ?? 'data'));
      b.addSeries({
        scaleKey: rightAxis?.[i] ? 'y2' : 'y', theme,
        lineColor: lineColors[i],
        // Çubuk kenarı ince (1) — 1.5px stroke dar çubuğu şişman gösterir.
        lineWidth: bars ? 1 : (widths?.[i] ?? 1.5),
        // v0.9.93 (uPlot Aşama 3) dersinin bu motordaki karşılığı: yığın
        // dolguları arasında saç-teli beyaz dikişler kalır çünkü komşu
        // katmanların kenarları ayrı ayrı piksele yuvarlanır. pxAlign
        // kapatılınca dolgular sürekli hizalanır. `false` uPlot'ta 0'a
        // eşittir (`s.pxAlign = +ifNull(s.pxAlign, 1)`); non-stacked'te
        // dokunulmaz, crisp gridline için varsayılan 1 kalır.
        pxAlign: stacked ? false : undefined,
        // v0.9.756 (operatör: "çizgiler basit geldi") — Grafana'nın imza
        // görünümü: çizgi renginden türeyen hafif opaklık-degradeli alan
        // dolgusu (fillOpacity 12, Opacity gradyanı). Tema-canlı: renk
        // rebuild'de çözülür (themeTick dep'i zaten var).
        // Bars'ta dolgu ASIL gövdedir (12 solgun kalırdı) → 35.
        // v0.9.788 — area 60 (dolgu markın kendisi); stacked 28, eski
        // motorun '47' alpha'sının (0x47/0xff ≈ %28) birebiri.
        // v0.9.808 — stackedBars dalı EN ÖNDE: `bars` onu da kapsıyor ama
        // 35 saydamlık kümülatif çubuklarda yanlış renk üretir (yukarıya bkz).
        // v0.10.2464 — karar SAF (seriesFill); `plain` line/area dolgusunu kapatır.
        fillOpacity: seriesFillOpacity(viz, !!dashed?.[i], !!plain),
        // Stacked'te dolgu DÜZ olmalı: bantlar üst serinin dolgusunu
        // yeniden kullanıyor (aşağıya bkz.) ve degrade bir bandın içinde
        // katman sınırını bulanıklaştırır. None + fillOpacity =
        // alpha(lineColor, %28) — renk yine token kanalından gelir.
        gradientMode: stacked ? GraphGradientMode.None : GraphGradientMode.Opacity,
        // Bar alanları yalnız bars'ta; line dalında yalnız yalıtık-nokta ayarı (v0.10.1355).
        ...(bars ? {
          drawStyle: DrawStyle.Bars,
          showPoints: PointVisibility.Auto,
          barWidthFactor: 0.6,
          barMaxWidth: 40,
        } : {
          // v0.10.1355 (operatör-raporlu: seyrek 5xx serisi) — çizgi/alan
          // dalında noktalar KAPALI (bugünkü görünüm: builder pointSize'sız
          // size'ı undefined yazdığı için uPlot'un yoğunluk-otomatiği zaten
          // görünmez nokta basıyordu), YALNIZ iki yanı null olan tek örnek
          // nokta olarak çizilir — aksi hâlde SIKI boşluk doktrininde o örnek
          // hiç görünmez. Grafana TimeSeries pointsFilter karşılığı; karar
          // saf ve tablo-testli (lib/chart/gapPolicy isolatedPointIdxs).
          showPoints: PointVisibility.Never,
          pointSize: ISOLATED_POINT_PX,
          pointsFilter: isolatedPointsFilter,
        }),
        lineStyle: dashed?.[i] ? { fill: 'dash' as const, dash: [5, 4] }
          : cue[i] ? { fill: 'dash' as const, dash: [...cue[i]!] } : undefined,
        // show BURADA SABİT true: görünürlük setSeries ile uygulanıyor
        // (aşağıdaki effect). Config'e gömmek her legend tıkını full
        // rebuild yapardı — uPlot'un ucuz toggle'ı varken.
        show: true,
        // Doktrin (operatör onayı 2026-08-06): SIKI — null boşluk çizilir,
        // Grafana'nın "Connect null values: Never" karşılığı. Köprüleme
        // eşiği (connectNulls) v0.10.284'te tüketicisiz diye silindi;
        // gerekirse tüketicisiyle birlikte geri gelir.
        spanNulls: false,
      });
    });
    // ── v0.9.799 — İMLEÇ NOKTALARI (operatör: "çizgiler üzerinde imleçle
    // ilerlediğimde nokta hareket etse güzel olur") ─────────────────────
    //
    // uPlot'un imleç noktaları ZATEN açıktı ama GÖRÜNMÜYORDU, ve sebebi
    // kaynakta okunabilir bir zincir: @grafana/ui'nin seri kurucusu
    // `points.size`ı KOŞULLU yazıyor (`!pointSize || pointSize < lineWidth
    // ? undefined : pointSize`) ve biz pointSize vermiyoruz → nesnede
    // `size: undefined` ALANI var. uPlot varsayılanları Object.assign ile
    // birleştiriyor, yani tanımlı-ama-undefined alan varsayılan çapı
    // (ptDia) EZİYOR. Grafana'nın imleç varsayılanı da o çapı okuyor
    // (`series[i].points.size * 2`) → NaN → `width: NaNpx` → sıfır
    // boyutlu, görünmez bir div. Grafana'nın kendi TimeSeries'inde bu
    // olmuyor çünkü orada pointSize her zaman bir sayı.
    //
    // Düzeltme SAYIYI BURADA vermek: 10px kutu + 2px kenarlık = 6px dolu
    // çekirdek + hale halkası (uplot.css'te box-sizing:border-box ve
    // background-clip:padding-box). Renk kanalına DOKUNMUYORUZ — dolgu
    // seri rengi, kenarlık aynı renk %50 alfa; ikisi de Grafana'nın
    // pointColorFn'inden geliyor ve seri rengi zaten tema token'ından
    // çözülüyor (seriesRoleColor → resolveVar).
    //
    // `show` GEÇİLMEZ ve geçilmemeli: uPlot `points.show`u fnOrSelf'ten
    // geçirip dönen değerin HTMLElement olmasını bekliyor. `show: true`
    // yazmak `() => true` üretir, `true instanceof HTMLElement` false'tur
    // ve noktalar HİÇ oluşturulmaz — yani "açmak" için true yazmak tam
    // tersini yapar.
    //
    // STATİK ayar: bir bağımlılık gerektirmez (v0.9.704 kimlik disiplini).
    b.setCursor({
      points: quietTip ? { show: false } : { size: CURSOR_POINT_PX, width: CURSOR_POINT_BORDER_PX },
      ...(syncKey ? { sync: { key: syncKey } } : {}),
      // v0.10.1908 — gömülü kartta sürükle-seçim kapalı (zoom sahibi yok).
      ...(embedded ? { drag: { x: false, y: false, setScale: false } } : {}),
    });
    // v0.9.788 — bant kaynağı TEK: yığın bantları (prop p50-p99 bandı
    // v0.10.284'te tüketicisiz diye silindi; uPlot'ta bir seri en fazla BİR
    // bandın üst kenarı olabilir, iki liste çakışınca dolgu sessizce kayardı).
    if (stacked) {
      // Yığın bantları: ardışık görünür katmanların arası. fill BİLEREK
      // verilmez — uPlot bant dolgusu boşsa üst serinin kendi dolgusuna
      // düşer (`b.fill(self, bi) || fillStyle`), yani katman rengi tek
      // kanaldan (seriesRoleColor → fillOpacity) gelir ve burada ikinci
      // bir palet doğmaz.
      for (const sb of stackedBands ?? []) b.addBand({ series: sb.series });
    } else if (fillBetween) {
      // v0.10.2443 — alt–üst bant: uPlot band [üst, alt] (1-tabanlı ÇİZİM
      // pozisyonu). Dolgu AÇIK verilir: kenar serileri dolgusuz (kesikli)
      // çizildiğinde uPlot'un "üst serinin dolgusu" yedeği boş kalırdı.
      const [lo, hi] = fillBetween;
      const n = aligned.names.length;
      if (lo !== hi && lo >= 0 && hi >= 0 && lo < n && hi < n) {
        b.addBand({
          series: [drawPos[hi] + 1, drawPos[lo] + 1],
          fill: bandFillColor(lineColors[hi]),
        });
      }
    }
    // Eşik çizgileri + annotation bölgeleri: M3 çizim çekirdeği. Renk
    // token'ları DRAW anında çözülür (tema-canlı) — build anında değil;
    // themeTick yalnız seri renklerini tazeler.
    {
      b.addHook('draw', (u) => {
        // v0.10.164 — x ölçeği MS: bölgeler saniye gelir, 1000 ile ölçeklenir
        // (yoksa clampRegion hepsini eler — bant sessizce yok olurdu).
        if (regions?.length) drawTimeRegions(u, regions, 1000);
        // v0.9.744 — exemplar ◆'ları en son (çizgilerin üstünde);
        // ref'ten canlı okunur, halo panel arka planından.
        //
        // v0.9.788 — stacked'te BASTIRILIR. ◆'ın y'si HAM değerden
        // valToPos ile bulunuyor (overlays.ts:219/254) ama çizilen çizgi
        // KÜMÜLATİF: elmas katmandan kopar, rastgele bir yükseklikte
        // asılı kalır ve tık isabeti (exemplarAt, aynı ham hesap)
        // görünenle uyuşmaz. Yığın kümülatif olduğu sürece "bu noktadaki
        // trace" diye gösterilecek dürüst bir konum yok — çizmemek,
        // yanlış yere çizmekten iyidir.
        if (!stacked && exemplarsRef.current?.some(e => e?.length)) {
          drawExemplars(u, exemplarsRef.current, visRef.current, resolveVar,
            resolveVar('var(--bg1)') || '#0d1117');
        }
        if (thresholds?.length) {
          drawThresholds(u, thresholds.map(th => ({
            value: th.value, label: th.label, side: th.side,
            color: resolveVar(th.color ?? 'var(--warn)'),
          })));
        }
      });
    }
    // Brush → zoom. uPlot select değeri px; setSelect hook'unda scale'e
    // çevrilir (posToVal) — cursorOpts.selectRangeSec ile aynı yaklaşım.
    b.addHook('setSelect', (u) => {
      if (!onZoomRef.current || u.select.width < 5) return;
      // v0.9.704 (self-review 🔴) — posToVal MİLİSANİYE döndürür: köprü
      // x'i ms üretir ve @grafana/ui ms:1 kurar. Sözleşme SANİYE
      // (usePageZoomRange.handleZoom ×1000 yapar); bölmeden geçirmek
      // URL'i yıl ~58.000'e götürüyordu. /1000 BURADA — çağıranda değil,
      // yoksa her çağıran ayrı hatırlamak zorunda kalır.
      const fromSec = u.posToVal(u.select.left, 'x') / 1000;
      const toSec = u.posToVal(u.select.left + u.select.width, 'x') / 1000;
      u.setSelect({ left: 0, top: 0, width: 0, height: 0 }, false);
      // v0.9.792 — pencere değişiyorsa pin bayatlar (pinli index başka bir
      // zamana denk gelir): zoom pin'i çözer. "ikinci tık / Esc / pan çözer".
      unpinTooltip();
      onZoomRef.current(fromSec, toSec);
    });
    // v0.9.710 — tooltip: "tüm seriler, değere göre sıralı" (spec
    // varsayılanı). Saf çekirdekler TimeChart'la ORTAK: sortedTooltipRows
    // (gizli seri düşer, gap 0 okumaz) + placeTooltip (flip/clamp) +
    // fmtTooltipTime (tarih koşulsuz, çözünürlük adımdan). Değer biçimi
    // DataFrame display processor'dan — birim çevirisi köprü sözleşmesi
    // gereği elle yazılmaz.
    b.addHook('setCursor', (u) => {
      // v0.9.745 — crosshair zaman kanalı (cursorBus): tooltip'ten
      // bağımsız, ref üzerinden canlı.
      const idx0 = u.cursor.idx;
      if (onCursorTimeRef.current) {
        if (idx0 == null || u.cursor.left == null || u.cursor.left < 0) {
          onCursorTimeRef.current(null);
        } else {
          const t = (u.data[0] as number[])[idx0];
          if (t != null) onCursorTimeRef.current(t / 1000);
        }
      }
      const tt = ttRef.current;
      if (!tt) return;
      // v0.10.182 (#7) — imleç şekli pin'den bağımsız her seferinde sıfırlanır.
      u.over.style.cursor = '';
      // v0.9.792 — PİNLİYKEN tooltip donuk: içerik de konum da dokunulmaz.
      // Guard cursorTime kanalının SONRASINDA (TSP:600 sırası): crosshair ve
      // senkron paneller yaşamaya devam eder, yalnız kutu donar.
      if (pinRef.current != null) return;
      const idx = u.cursor.idx;
      if (idx == null || u.cursor.left == null || u.cursor.left < 0) {
        tt.style.display = 'none';
        return;
      }
      // v0.10.585 (operatör: "tüm pencerelerde popup çıkmasın, kalabalık") —
      // tooltip YALNIZ gerçek hover'daki panelde. Senkron kardeşlere gelen
      // setCursor UZAKTIR: uPlot cursor.event yalnız kaynakta dolu. Crosshair
      // ve cursorTime kanalı yukarıda yaşamaya devam eder (senkron bozulmaz),
      // yalnız kutu çizilmez. Pin guard'ı bunun ÜSTÜNDE: sabitlenmiş kutu
      // uzak imleçte de donuk kalır, kaybolmaz.
      const ev = (u.cursor as { event?: MouseEvent | null }).event;
      const realHover = forceTipRef.current || ev != null;
      if (!realHover) {
        tt.style.display = 'none';
        return;
      }
      // v0.10.928 (Y1) — el imleci eskiden KARTTAN geliyordu (silinen ikinci
      // `.card` bloğu her karta pointer veriyordu). Kart artık sabit; yalnız
      // ◆ tıkı olan panelde ◆ işaretinin ÜSTÜNDE pointer (tıkla isabetiyle
      // aynı exemplarAt hesabı). Panel/kova tıkı olan panelde imleci sarmalayıcı
      // zaten veriyor. Bant şeridi aşağıda kendi imlecini yazar.
      if (!stacked && exemplarClickRef.current && exemplarsRef.current?.some(x => x?.length)
        && exemplarAt(u, exemplarsRef.current, visRef.current, u.cursor.left ?? 0, u.cursor.top ?? 0)) {
        u.over.style.cursor = 'pointer';
      }
      // v0.10.180/182 — imleç bir bant ŞERİDİNDEYSE tooltip'in BAŞINA bölge
      // başlığı eklenir (seri satırları KALIR — tepe değeri kaybolmasın, #4).
      // Yalnız GERÇEK hover: senkron kardeşte cursor.top kaynağın y-değeridir,
      // pointer değil (#3) — uPlot cursor.event yalnız kaynakta dolu.
      const hitRegion = realHover ? regionAt(u, regionsRef.current, 1000, u.cursor.left ?? 0, u.cursor.top ?? 0) : null;
      let regionHTML = '';
      if (hitRegion) {
        const clickable = !!regionClickRef.current && !!hitRegion.id;
        u.over.style.cursor = clickable ? 'pointer' : 'default';
        const span = hitRegion.endSec != null ? hitRegion.endSec - hitRegion.fromSec : null;
        regionHTML = `<div class="ov-tt-t">▮ ${escapeHTML(hitRegion.label ?? t('mx.x.region', lang))}</div>` +
          `<div class="ov-tt-r"><span class="ov-lbl">${escapeHTML(span != null ? t('mx.x.start', lang) : t('mx.x.instant', lang))}</span><b>${escapeHTML(fmtTooltipTime(hitRegion.fromSec, span ?? null))}</b></div>` +
          (span != null ? `<div class="ov-tt-r"><span class="ov-lbl">${escapeHTML(t('mx.x.end', lang))}</span><b>${escapeHTML(fmtTooltipTime(hitRegion.endSec as number, span))}</b></div>` +
            `<div class="ov-tt-r"><span class="ov-lbl">${escapeHTML(t('mx.x.dur', lang))}</span><b>${escapeHTML(fmtRegionSpan(span, lang))}</b></div>` : '') +
          (clickable ? `<div class="ov-tt-hint">${escapeHTML(regionClickHintRef.current || t('mx.x.drawer', lang))}</div>` : '');
      }
      // Sessiz kartta kutu yalnız istenince (Shift / Alt); bant başlığı her zaman.
      const quiet = !!quietTip && !forceTipRef.current && !ev?.shiftKey && !ev?.altKey;
      if (quiet && !regionHTML) { tt.style.display = 'none'; return; }
      const xs = u.data[0] as number[];
      const tMs = xs[idx];
      if (tMs == null) { tt.style.display = 'none'; return; }
      const stepSec = xs.length > 1 ? Math.abs(xs[1] - xs[0]) / 1000 : null;
      const rows = quiet ? [] : capTooltipRows(sortedTooltipRows(aligned.names.map((label, i) => {
        // v0.9.808 — satırlar MANTIKSAL sırada kurulur (lejantla aynı),
        // ama uPlot'un imleç indeksi ÇİZİM pozisyonundan okunur: yığılmış
        // çubukta ikisi ters. Ham değer yine rawRef[i+1]'den, yani mantıksal
        // seriden — tooltip hangi çizim sırasında olursa olsun doğru katmanı
        // gösterir.
        const si = u.cursor.idxs?.[drawPos[i] + 1] ?? idx;
        // v0.9.788 — değer u.data'dan DEĞİL ham matris ref'inden. Stacked
        // panelde u.data kümülatiftir; oradan okunan "değer" katmanın
        // kendi değeri değil altındakilerin toplamıdır.
        const v = visRef.current[i] === false ? null
          : ((rawRef.current[i + 1] as (number | null)[] | undefined)?.[si] ?? null);
        const disp = framesRef.current[i]?.fields[1].display;
        // v0.9.1369 — tooltip TAM adı gösterir (lejant kısa kalır).
        // Renk KISA addan çözülür: tam ada geçseydi aynı seri lejantta
        // ve grafikte farklı renk alırdı (seriesRoleColor etiketi
        // hash'liyor).
        const full = fullNameOf(framesRef.current[i]);
        return {
          label: full || label,
          color: resolveVar(lineCols[i] ?? seriesRoleColor(label, roles?.[i] ?? 'data')),
          value: v,
          // display processor varsa text'i o üretir; TooltipRow.text'i
          // model kurar ama biz biçimli metni unit alanına gömmüyoruz —
          // fmt override'ı aşağıda satır basarken uygulanıyor.
          unit: undefined,
          // v0.9.1368 — eksenle AYNI ondalık: tooltip "6.85 TiB" derken
          // eksen "6.852 TiB" deseydi operatör iki farklı sayı okurdu.
          fmt: v != null && disp
            // v0.10.2443 — sağ eksen serisi sol eksenin ondalığını almaz.
            ? (() => { const d = rightAxis?.[i] ? disp(v) : keepSmall(disp(v, yDecRef.current > 0 ? yDecRef.current : undefined), () => disp(v), yDecRef.current); return `${d.text}${d.suffix ?? ''}`; })()
            : undefined,
        };
      })));
      if (rows.length === 0 && !regionHTML) { tt.style.display = 'none'; return; }
      const extra = rows.length ? tipExtraRef.current?.(tMs / 1000) : null;
      const extraHTML = extra ? `<div class="ov-tt-r"><span class="ov-lbl">${escapeHTML(extra.label)}</span><b>${escapeHTML(extra.text)}</b></div>` : '';
      tt.innerHTML = regionHTML + (rows.length ? `<div class="ov-tt-t">${fmtTooltipTime(tMs / 1000, stepSec)}</div>` : '') + rows.map(r =>
        `<div class="ov-tt-r"><span class="ov-lbl"><i class="ov-sw" style="background:${escapeHTML(r.color)}"></i><span class="ov-lbl-t" title="${escapeHTML(r.label)}">${escapeHTML(r.label)}</span></span><b>${escapeHTML(r.text)}</b></div>`,
      ).join('') + extraHTML + (embedded || quiet ? '' : PIN_TIP_HTML); // v0.10.1921 — gömülü panelde sabitleme ipucu yok (yer kaplar)
      tt.style.display = 'block';
      const host = wrapRef.current;
      if (host) {
        // v0.9.755 (operatör: "tooltip imlecin üzerinde kalıyor") —
        // kıstırma sınırı KART değil EKRAN: 200px'lik panelde 8 satırlık
        // kutu iki eksende de yer bulamayıp imlece ortalanıyordu.
        // Kutu kartın dışına taşabilir (absolute + z-index), yalnız
        // viewport'a kıstırılır → "imlecin sonrası/öncesi" hemen her
        // zaman yer bulur, işaretçi kutunun ÜSTÜNE gelmez.
        const hr = host.getBoundingClientRect();
        // v0.10.1921 — gömülü panelde yatay kıstırma panelin kendisi (login kartı kırpar).
        const box = tooltipClampBox(!!embedded, host.clientWidth, host.clientHeight,
          window.innerWidth, window.innerHeight, hr.left, hr.top);
        const pl = placeTooltip(
          u.cursor.left ?? 0, u.cursor.top ?? 0,
          tt.offsetWidth, tt.offsetHeight,
          u.over.clientWidth, u.over.clientHeight,
          u.over.offsetLeft, u.over.offsetTop,
          box.cw, box.ch,
        );
        tt.style.left = `${pl.x}px`;
        tt.style.top = `${pl.y}px`;
      }
    });
    // Görünen pencereyi legend istatistiklerine bildir.
    b.addHook('setScale', (u, key) => {
      if (key !== 'x') return;
      const s = u.scales.x;
      if (s.min != null && s.max != null) setXWin([s.min, s.max]);
    });
    return b;
    // themeTick: tema değişince renkler yeniden çözülsün diye bağımlılıkta.
    //
    // v0.9.785 — ÜÇ eksik bağımlılık kapatıldı. Bu useMemo config'i kurar
    // ve config === ile karşılaştırılır (v0.9.704): dizide OLMAYAN bir
    // girdi değiştiğinde uPlot ESKİ config'le çizmeye devam eder, yani
    // değişiklik sessizce YUTULUR. Üçü de gövdede OKUNUYORDU:
    //   • viz      — bars↔line geçişi seri ADLARINI değiştirmez, o yüzden
    //                names.join() imzası sabit kalır ve panel çizgi
    //                kalırdı (bu sürümün asıl hatası; yeni prop olduğu
    //                için ilk günden latent değil, doğrudan bozuk olurdu).
    //   • dashed   — join(',') ile İÇERİK imzası (dizi kimliği değil:
    //                inline [] her render'da yeni kimlik = sürekli yıkım).
    // v0.10.1102 — eksen oluğu (v0.9.799'dan beri buradaydı) bağımlılıktan
    // çıktı: oluk uPlot'un size geri çağrısında ölçülür, config kimliğine
    // girmez (measuredAxisSize).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [aligned.names.join(' '), roles?.join(), lineCols.join(), syncKey, effLog, zeroBase, themeTick, overlaySig, xRange?.from, xRange?.to, viz, dashed?.join(','), embedded, rightSig, rightAxisLabel, plain, bridgeNullRuns, widths?.join(), frontFirst, quietTip, lang]);

  // ── v0.9.793 — focusedLabel (lejant hover vurgusu) ───────────────────────
  //
  // İki sürücü, TEK kanal: kontrollü prop (Explore → GroupTable satırı) ya da
  // panelin KENDİ lejant satırı hover'ı. Prop kazanır; verilmezse iç hover.
  const [hoverName, setHoverName] = useState<string | null>(null);
  const focusName = focusedLabel ?? hoverName;
  useEffect(() => {
    const u = plotRef.current;
    if (!u) return;
    // Taban genişlik config'in KENDİSİNDEN okunur (builder props'u) — burada
    // ikinci bir "1.5 / bars ise 1" kopyası tutmuyoruz; mark değişince taban
    // kendiliğinden doğru gelir.
    // v0.9.808 — config.getSeries() ÇİZİM sırasındadır, resolveFocusIdx ise
    // MANTIKSAL indeks döndürür (adlar mantıksal sırada). Yığılmış çubukta
    // ikisi ters: çeviri yapılmazsa lejantın en üst satırına gelen imleç
    // en alttaki seriyi vurgulardı.
    const focusIdx = resolveFocusIdx(aligned.names, focusName);
    const styles = focusSeriesStyle(
      config.getSeries().map(s => s.props.lineWidth),
      focusIdx < 0 ? -1 : (drawPos[focusIdx] ?? -1));
    let changed = false;
    styles.forEach((st, i) => {
      const s = u.series[i + 1];
      if (!s) return;
      if (s.alpha !== st.alpha) { s.alpha = st.alpha; changed = true; }
      if (s.width !== st.width) { s.width = st.width; changed = true; }
    });
    // rebuildPaths=true: kalınlık path'e giriyor, cache'li Path2D eskir.
    // uPlot'u YIKMIYORUZ — bu sadece bir yeniden çizim (v0.9.704 dersi).
    if (changed) u.redraw(true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusName, config, drawPos, aligned.names.join('|'), plotMounted]);

  // v0.9.792 — config kimliği değişince UPlotChart destroy/recreate eder ve
  // pinli index bayat bir kutuya işaret eder (eksen/seri kümesi değişmiş
  // olabilir). Rebuild pin'i çözer — TSP'nin afterBuild sözleşmesi.
  useEffect(() => {
    if (pinRef.current != null) unpinTooltip();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [config]);

  // CSV: ekranda ne varsa o iner (görünen veri, ayrı export sorgusu yok).
  const downloadCsv = () => {
    if (data.state !== 'ready') return;
    const csv = alignedToCsv(aligned.names, aligned.data as (number | null)[][]);
    const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv' }));
    const a = document.createElement('a');
    a.href = url;
    a.download = `${title.replace(/[^\w-]+/g, '_')}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  // v0.9.774 — lejant hücreleri de BİRİMLİ (eksen + tooltip ile aynı
  // kaynak). field.display'i köprü (dataFrame.ts) frame'i kurarken
  // yarattı; burada yalnız ÇAĞRILIYOR — hücre başına yeni nesne/işlemci
  // üretilmiyor (sıcak yol), ve birim mantığı köprünün tekelinde kalıyor.
  const fmtCell = (i: number, v: number | null): string => {
    if (v == null || !isFinite(v)) return fmtSmart(v);
    const disp = frames[i]?.fields[1].display;
    if (!disp) return fmtSmart(v);
    // v0.9.1368 — lejant Son/Min/Maks sütunları da eksenin ondalığında;
    // dar bantta hepsi "6.85 TiB" okunuyordu (aynı kök neden).
    const d = keepSmall(disp(v, yTickDecimals > 0 ? yTickDecimals : undefined), () => disp(v), yTickDecimals); // v0.10.2696 — 0,04 çekirdek "0" okunmaz
    return axisLabel(v, d);
  };
  // TOPLAM yalnız toplanabilir birimde anlamlı — v1 StatsLegend paritesi
  // (legendStats.isAdditiveUnit): pod'lar arası p95 latency'yi toplamak
  // anlamsız, yüzdeleri toplamak yanlış. Birimsiz panel bugünkü davranışta
  // kalır (isAdditiveUnit('') === true).
  const sumAdditive = isAdditiveUnit(frames[0]?.fields[1].config.unit);

  // Legend istatistikleri — GÖRÜNEN aralıktan (spec). Zoom bir sorgu
  // değil pencerelemedir; visibleRangeStats saf.
  const stats = useMemo(() => {
    const t = aligned.data[0] as number[];
    const [mn, mx] = xWin ?? [-Infinity, Infinity];
    return aligned.names.map((name, i) => ({
      name,
      stat: visibleRangeStats(t, aligned.data[i + 1] as (number | null)[], mn, mx),
    }));
  }, [aligned, xWin]);

  // v0.9.704 (self-review 🟠) — İKİ kusur: (a) initializer yalnız
  // mount'ta koşar ve panel loading (0 seri) ile mount olur → ">6 seri
  // kapalı" kuralı HİÇ tetiklenmezdi; (b) storageKey belgeliydi ama
  // hiç KULLANILMIYORDU — tercih kalıcılaşmıyordu. Şimdi: kayıt
  // legendCollapseKey ailesinden okunur/yazılır (v0.9.483), seri sayısı
  // İLK KEZ öğrenildiğinde (0→n) kural yeniden değerlendirilir; kullanıcı
  // dokunduysa (touchedRef) otomatik karar bir daha ezmez.
  const [legendOpen, setLegendOpen] = useState(true);
  const legendTouchedRef = useRef(false);
  const legendCountRef = useRef(0);
  useEffect(() => {
    const n = aligned.names.length;
    if (n === 0 || legendCountRef.current === n) return;
    legendCountRef.current = n;
    if (legendTouchedRef.current) return;
    const stored = getItem<boolean | null>(legendCollapseKey(storageKey), null);
    // v0.9.743 (operatör): Series lejantı VARSAYILAN KAPALI gelir —
    // kullanıcı isterse açar; localStorage'daki kullanıcı tercihi
    // (stored) her zaman kazanır.
    setLegendOpen(!resolveLegendCollapsed(stored, !legendDefaultOpen, n, 6));
  }, [aligned.names.length, storageKey, legendDefaultOpen]);
  const toggleLegend = () => {
    legendTouchedRef.current = true;
    setLegendOpen(o => {
      // Kayıt COLLAPSED anlamında (resolveLegendCollapsed sözleşmesi):
      // yeni durum açık(=!o true) ise collapsed=false yazılır.
      setItem(legendCollapseKey(storageKey), o);
      return !o;
    });
  };

  const shownTitle = (title.trim() || (fullscreen ? fullscreenTitle || ariaLabel || '' : '')).trim();

  return (
    // v0.9.735 (operatör: "arka plan PatternFly'da gri kalıyor") — "panel"
    // sınıfı globals.css'te TANIMLI DEĞİLDİ; kök çıplak kalıp sayfa
    // arka planını gösteriyordu. ChartCard'ın çizdiği kart kabuğu (.card:
    // bg1 + border + radius + gölge) buraya taşındı — redhat/light'ta
    // beyaz, dark'ta koyu; tema token'ları karar verir.
    <div className={embedded ? undefined : 'card'}
      // v0.10.978 — ad yalnız ÇAĞIRAN açıkça verdiğinde (role + aria-label
      // birlikte: rolsüz bir div'de aria-label okunmaz). Aksi hâlde kök
      // adsız kalır — TracePodCharts gibi role=group ile saran kabuk tek
      // duyurucu olsun.
      role={ariaLabel ? 'group' : undefined}
      aria-label={ariaLabel || undefined}
      style={{
        display: 'flex', flexDirection: 'column', gap: PANEL_GAP,
        // Tam ekran: CSS overlay. Route/DOM taşınmaz — uPlot instance'ı
        // yaşamaya devam eder, ResizeObserver genişliği kendisi yakalar.
        ...(fullscreen ? {
          position: 'fixed', inset: 12, zIndex: 'var(--z-modal)',
          background: 'var(--bg0)', padding: 12, overflow: 'auto',
        } : {}),
      }}>
      {!embedded && <div style={{ display: 'flex', alignItems: 'baseline', gap: 8 }}>
        {/* v0.10.978 — boş/yalnız boşluk başlıkta <h3> HİÇ yok; satır
            (rozet + ⋯) olduğu gibi kalır. Boş h3 zaten 0 yükseklikti,
            yalnız gap'e bir öğe katıyordu — yerleşim kaymaz. */}
        {shownTitle !== '' && <h3 style={{ margin: 0, fontSize: 12 }}>{shownTitle}</h3>}
        {titleExtra}
        {data.state === 'ready' && data.partial && (
          <span className="badge b-warn" title={data.partial}>{t('mx.x.partial', lang)}</span>
        )}
        {/* FAZ 2D — panel menüsü: tam ekran / CSV / sorguyu göster / log.
            v0.9.1163 (operatör-raporlu) — PANEL BAŞINA TEK ⋯. Saran kabuğun
            kapı eylemleri menuExtra ile buraya iner; artık ikinci bir tetik
            YOK. Satırlar paylaşılan MenuItem atomundan basılıyor: bu dört
            satır elle kurulmuş <Button variant="secondary"> idi ve v0.9.890'ın
            BB10 dalgası (dört dropdown kopyasını MenuItem'a çeviren) bu
            beşincisini atlamıştı. Devredilenler MenuItem'ken yerliler Button
            kalsaydı tek listede iki dropdown dialekti okunurdu — ve
            `role="menu"` içindeki satırlar `role="menuitem"` taşımadığı için
            menü ekran okuyucuya menü OLARAK tanıtılmıyordu (BB10'un kendi
            gerekçesi). minWidth 150 → 188: Dashboard PanelMenu ve MetricPanel
            dropdown'larıyla aynı ölçü, ve devredilen etiketler daha uzun. */}
        {headValue}
        {fullscreen && (
          <Button variant="secondary" size="xs" style={{ marginLeft: headValue ? undefined : 'auto' }}
            // Düğme kaybolur: klavye odağı menü düğmesinde kalsın.
            onClick={() => { toggleFullscreen(false); menuRef.current?.querySelector('button')?.focus(); }}>{t('mx.x.exitFull', lang)}</Button>
        )}
        <span ref={menuRef} style={{ marginLeft: headValue || fullscreen ? undefined : 'auto', position: 'relative' }}>
          <IconButton variant="secondary" size="xs"
            aria-label={t('mx.x.panelMenu', lang)} aria-haspopup="menu" aria-expanded={menuOpen}
            onClick={() => setMenuOpen(o => !o)} icon="⋯" />
          {menuOpen && (
            <div role="menu" style={{
              position: 'absolute', right: 0, top: '100%', zIndex: 'var(--z-dropdown)',
              background: 'var(--bg1)', border: '1px solid var(--border)',
              borderRadius: 6, padding: 4, display: 'flex',
              flexDirection: 'column', gap: 2, minWidth: 188,
            }}>
              {/* DEVREDİLEN aile ÜSTTE: sarmalayıcının vaadi "bu panel bir
                  kapıdır", yani ⋯ önce kapıyı açar. Kapanış kararı BURADA
                  (keepOpen sözleşmesi) — çağıran menuOpen'a erişemez. */}
              {(menuExtra ?? []).map(a => (
                <MenuItem key={a.key} disabled={a.disabled}
                  onClick={() => { if (!a.keepOpen) setMenuOpen(false); a.onClick(); }}>
                  {a.label}
                </MenuItem>
              ))}
              {!!menuExtra?.length && (
                <div role="separator" style={{
                  height: 1, background: 'var(--divider)', margin: '2px 0',
                }} />
              )}
              <MenuItem onClick={() => { toggleFullscreen(!fullscreen); setMenuOpen(false); }}>
                {fullscreen ? t('mx.x.exitFull', lang) : t('mx.x.full', lang)}
              </MenuItem>
              <MenuItem disabled={data.state !== 'ready'}
                onClick={() => { downloadCsv(); setMenuOpen(false); }}>
                {t('mx.x.csv', lang)}
              </MenuItem>
              {queryText && (
                <MenuItem onClick={() => { setShowQuery(q => !q); setMenuOpen(false); }}>
                  {t('mx.x.showQuery', lang)}
                </MenuItem>
              )}
            </div>
          )}
        </span>
      </div>}
      {subline}
      {showQuery && queryText && (
        <pre style={{
          margin: 0, padding: 8, fontSize: 11, background: 'var(--bg2)',
          border: '1px solid var(--border)', borderRadius: 6,
          overflowX: 'auto', whiteSpace: 'pre-wrap',
        }}>{queryText}</pre>
      )}

      <div ref={wrapRef} style={{ minHeight: height, position: 'relative', cursor: (onExpandClick || onBucketClick) && !fullscreen ? 'pointer' : undefined }}
        // v0.9.792 — dinleyiciler KOŞULSUZ bağlı: pin jesti her panelde
        // çalışır (bir tık callback'i olmayan panelde de). Zincirin geri
        // kalanı aşağıda kendi kapılarını koruyor.
        onPointerDown={(e) => { clickRef.current = { x: e.clientX, y: e.clientY }; }}
        onClick={(e) => {
          const d = clickRef.current;
          const u = plotRef.current;
          // v0.9.792 — PIN ÖNCE. Shift+tık (operatör jesti) VE Alt+tık (MLC
          // v1 kas hafızası) pinler; PİNLİYKEN her tık unpin eder ve alttaki
          // zincire DÜŞMEZ (MLC:387 sözleşmesinin birebiri). Karar saf
          // çekirdekte: sürükleme kuyruğu / çift-tık click'i / boş imleç
          // 'swallow' döner — Shift'li bir sürükleme exemplar açamaz.
          const g = decidePinGesture({
            pinnedIdx: pinRef.current,
            cursorIdx: u?.cursor.idx,
            shiftKey: e.shiftKey, altKey: e.altKey,
            dragPx: d ? Math.abs(e.clientX - d.x) : 0,
            detail: e.detail,
          });
          if (g.action === 'unpin') { unpinTooltip(); return; }
          if (g.action === 'pin') {
            const tt = ttRef.current;
            if (u && tt && quietTip) {
              forceTipRef.current = true;
              u.setCursor({ left: u.cursor.left ?? 0, top: u.cursor.top ?? 0 });
              forceTipRef.current = false;
            }
            if (tt && tt.style.display !== 'none') { pinRef.current = g.idx; setPinned(true); applyPinStyle(tt); }
            return;
          }
          if (g.action === 'swallow') return;
          // ── mevcut jest zinciri (◆ > bucket > panel eylemi) ─────────────
          if (!onExpandClick && !onExemplarClick && !onBucketClick && !onRegionClick) return;
          if (fullscreen) return;
          // Drag-zoom basışı tık değildir (5px eşiği).
          if (d && Math.hypot(e.clientX - d.x, e.clientY - d.y) > 5) return;
          // v0.9.744 — ◆ isabeti ÖNCELİKLİ: trace açar, panel eylemi
          // (navigasyon) devreye girmez. Bekleme yok — anında.
          // stacked'te ◆ çizilmiyor (draw hook'u bastırıyor) → isabet
          // testi de kapalı: görünmeyen bir işarete tıklatmak olmaz.
          if (u && !stacked && exemplarClickRef.current && exemplarsRef.current?.some(x => x?.length)) {
            const r = u.over.getBoundingClientRect();
            const hit = exemplarAt(u, exemplarsRef.current, visRef.current,
              e.clientX - r.left, e.clientY - r.top);
            if (hit) {
              if (clickTimerRef.current) window.clearTimeout(clickTimerRef.current);
              exemplarClickRef.current(hit.traceId);
              return;
            }
          }
          // v0.9.789 — bucket-tık: ◆ isabeti YOKSA sıra burada (MLC'nin
          // v0.7.22 sırası: ◆ varsa o kazanır). Çift-tık zoom-geri
          // jestidir ve ilk tıkı bir exemplar çekmecesi açmamalı — bu
          // yüzden onExpandClick'le AYNI 250ms bekleme kullanılır:
          // ikinci tık/dblclick zamanlayıcıyı iptal eder.
          // v0.10.180/182 — bant şeridi tıkı: ◆'dan SONRA (#1), bucket/expand'dan
          // önce; 250 ms zamanlayıcıda (çift-tık zoom-geri ilk tıkı sayfayı
          // götürmesin, #5); id'siz bölge (deploy ▼) tıkı YUTULUR — hover ile
          // aynı nesne (#13).
          if (u && regionsRef.current?.length) {
            const r0 = u.over.getBoundingClientRect();
            const rg = regionAt(u, regionsRef.current, 1000, e.clientX - r0.left, e.clientY - r0.top);
            if (rg) {
              if (clickTimerRef.current) window.clearTimeout(clickTimerRef.current);
              const cb = regionClickRef.current;
              if (rg.id && cb) clickTimerRef.current = window.setTimeout(() => cb(rg), 250);
              return;
            }
          }
          if (bucketClickRef.current) {
            if (clickTimerRef.current) window.clearTimeout(clickTimerRef.current);
            const w = u ? bucketWindowAt(u, e.clientX, e.clientY) : null;
            if (!w) return;
            const cb = bucketClickRef.current;
            clickTimerRef.current = window.setTimeout(() => cb(w.fromNs, w.toNs), 250);
            return;
          }
          if (!onExpandClick) return;
          if (clickTimerRef.current) window.clearTimeout(clickTimerRef.current);
          clickTimerRef.current = window.setTimeout(() => onExpandClick(), 250);
        }}
        onDoubleClick={(e) => {
          if (clickTimerRef.current) { window.clearTimeout(clickTimerRef.current); clickTimerRef.current = null; }
          // v0.9.792 — çift-tık (zoom-geri) pin'i DETERMİNİSTİK çözer: aksi
          // halde geri adımdan sonra bayat bir pinli kutu asılı kalırdı
          // (dört preset'in dblclick dinleyicisiyle aynı gerekçe).
          unpinTooltip();
          onZoomReset?.();
          void e;
        }}
        // v0.9.792 — pinliyken imleç ayrılması kutuyu KAPATMAZ: pin'in tek
        // vaadi bu ("imleç ayrılınca da sabit kalır").
        onMouseLeave={() => { if (pinRef.current == null && ttRef.current) ttRef.current.style.display = 'none'; }}>
        {/* v0.9.710 — tooltip overlay; .ov-tt sınıfları evdeki tooltip
            görseliyle birebir (OVC/TC/MLC aynı CSS'i kullanıyor). */}
        <div ref={ttRef} className="ov-tt" style={{ display: 'none', position: 'absolute', zIndex: 10, pointerEvents: 'none' }} />
        {/* v0.9.789 — bucket-tık afordansı. MLC'nin "click → exemplar"
            rozetinin v2 karşılığı; dil ve token'lar panelin note satırıyla
            aynı (10px / var(--text3)), imleç zaten pointer. pointerEvents
            none: rozet kendi üstündeki tıkı yutmaz. */}
        {onBucketClick && bucketClickHint !== '' && data.state === 'ready' && (
          <div style={{
            position: 'absolute', top: 2, right: 6, zIndex: 6,
            fontSize: 10, color: 'var(--text3)', pointerEvents: 'none', opacity: 0.75,
          }}>
            {bucketClickHint ?? t('mx.x.sampleTrace', lang)}
          </div>
        )}
        {data.state === 'loading' && <Spinner />}
        {data.state === 'error' && (
          <Empty icon="⚠" title={t('mx.x.chartFailed', lang)}>{data.message}</Empty>
        )}
        {data.state === 'empty' && (
          <Empty icon="◫" title={data.reason}>{data.hint ?? ''}</Empty>
        )}
        {plotMounted && (
          // v0.9.788 — ÇİZİME giden matris (stacked'te kümülatif); ham
          // matris aligned'da durur ve tooltip/lejant/CSV oradan okur.
          <UPlotChart data={drawData} width={width} height={height} config={config}
            plotRef={(u) => { plotRef.current = u; if (u) onPlotRef.current?.(u); }} />
        )}
        {data.state === 'ready' && aligned.data[0].length < 2 && (
          <Empty icon="◫" title={t('mx.x.noPoints', lang)}>
            {t('mx.x.widen', lang)}
          </Empty>
        )}
      </div>

      {footer}
      {note && (
        <div style={{ fontSize: 10, color: 'var(--text3)' }}>{note}</div>
      )}

      {data.state === 'ready' && aligned.names.length > 0 && !hideLegend && (!footer || fullscreen) && (
        <PanelLegend
          count={aligned.names.length} open={fullscreen ? fullLegendOpen : legendOpen} onToggle={fullscreen ? () => setFullLegendOpen(o => !o) : toggleLegend}
          stats={stats} vis={vis} onVisChange={setVis}
          focusName={focusName}
          onHover={(name, leaving) => setHoverName(n => (name !== null ? name : (n === leaving ? null : n)))}
          roles={roles} colors={lineCols} dashes={plain ? undefined : seriesCueDashes(aligned.names.length, roles, dashed)} fullNames={frames.map(f => fullNameOf(f))}
          fmtCell={fmtCell} sumAdditive={sumAdditive} quick={quickLegend} namePrefix={namePrefix} />
      )}
    </div>
  );
}


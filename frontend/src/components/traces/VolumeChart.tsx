// VolumeChart — Span Volume, now a thin adapter over the shared <TimeChart>
// primitive (v0.8.91; was a hand-drawn DOM/SVG chart). Keeps its identity (card
// + legend above the bars + "spans / Nm bucket" note) but delegates the axes,
// gridlines, hover crosshair/tooltip, deploy-free brush and Canvas rendering to
// TimeChart. ok-span bars (accent) with the error share overlaid red at the
// bottom + a response-time line (p95 default, selectable). Drag to brush a time range.
//
// v0.9.843 → v0.10.268 → v0.10.656 → v0.10.1180 (operatör): SPAN/TRACE
// SAYISI (bar'lar) SOL eksende, SÜRE çizgisi SAĞ eksende. Eşleme + biçimlendirici
// sözleşmesi volumeSeries.ts'te, tablo-testli.

import { useMemo } from 'react';
import { t, useLang } from '@/lib/i18n'; // v0.10.2314 — bucket ipucu arayüz dilinde (TR aynı)
import type { SpanMetricSeries } from '@/lib/types';
import { TimeChart } from '@/components/charts/TimeChart';
import { volumeHint, buildVolumeSeries, fmtVolumeDuration, volumeBucketCaption, volumeAxis, volumeTipTime } from './volumeSeries';
import { partialBar } from '@/lib/chart/startBars';
import { STRIP_STAT_DEFAULT, type StripStat } from './stripStat';

export function VolumeChart({
  count, errors, latency, stat = STRIP_STAT_DEFAULT, grid, height = 140, onBrush, onZoomReset, xRange, cut = false, header, headerRight, unit = 'traces', collapsed = false, emptyNote, hint, note,
}: {
  count: SpanMetricSeries[] | null;
  errors: SpanMetricSeries[] | null;
  // v0.10.513 — yanıt-süresi serisi + hangi istatistik olduğu (p50/p95/p99,
  // varsayılan p95; stripStat.ts). Etiket istatistiği söyler.
  latency: SpanMetricSeries[] | null;
  stat?: StripStat;
  // v0.10.2477 — seriler ince çizgi adımında; çubuklar barStepSec'e toplanır
  // (buildVolumeSeries). Verilmezse tek ızgara (eski davranış).
  grid?: { lineStepSec: number; barStepSec: number };
  height?: number;
  onBrush?: (fromMs: number, toMs: number) => void;
  // v0.9.390 (Faz A-3) — çift-tık = brush'ı geri al; TimeChart'ın mevcut
  // dblclick altyapısına aynen iletilir. Verilmezse eski davranış.
  onZoomReset?: () => void;
  // Seçili aralık (unix sn). 2027-01-01 (operatör onayı): eksen hep bu aralığın bütününü
  // kapsar, v0.9.93'ün "veriye otur" kuralı bu şeritte kalktı; boş kova 0, tek kayıt tek çubuk.
  xRange?: { from: number; to: number } | null;
  // Yalnız en yeni kayıtlar sayıldı (sunucu tavanı): daha eskisi 0 değil, bilinmiyor.
  cut?: boolean;
  // v0.9.246 — kartın başlık şeridine gömülen içerik (Volume/Latency anahtarı
  // + pencere istatistikleri). Grafiği kontrol eden düğme grafiğin İÇİNDE
  // durur; daha önce kartın üstünde ayrı bir satırdı ve trace tablosunu
  // aşağı itiyordu.
  header?: React.ReactNode;
  // Aynı şeridin SAĞ ucu — pencere istatistikleri (TOTAL / ERROR SPANS /
  // ERR RATE / P95 MAX + istatistik seçici). Ayrı slot, çünkü aradaki bucket ipucu ikisinin
  // ortasına giriyor.
  headerRight?: React.ReactNode;
  // v0.10.268 — çubuk birimi ("traces" | "requests"), volumeUnitLabel.
  unit?: string;
  // v0.10.724 — katlı: yalnız başlık şeridi (anahtar + istatistikler) kalır,
  // çizim ve bucket ipucu çizilmez. Durumu çağıran tutar (Traces:
  // localStorage). Şerit sayfanın aracı; tablo sayfanın kendisi.
  collapsed?: boolean;
  // v0.10.1011 — boş durum cümlesi (volumeEmptyNote); verilmezse genel boş metin.
  emptyNote?: string;
  // v0.10.1082 — başlık ipucunu çağıran verir (Errors şeridi: errorStripHint);
  // verilmezse birimden (volumeHint).
  hint?: string;
  // Şeride uygulanmayan süzgeçlerin notu; çizimin altında.
  note?: string;
}) {
  const lang = useLang();
  const winFrom = xRange?.from, winTo = xRange?.to;
  // "Şimdi" = bu sayıların geldiği an (count bağımlılığı bilerek): sonraki çizimlerde kova dolmuş sayılmaz.
  const now = useMemo(() => { void count; return Date.now() / 1000; }, [count]);
  const { times, series, barStepSec, lineStepSec } = useMemo(
    // Seri adları etkin dilde (uiT): dil değişince yeniden kurulur.
    () => { void lang; return buildVolumeSeries(count, errors, latency, unit, stat, grid, winFrom && winTo ? { from: winFrom, to: winTo, cut, now } : null); },
    [count, errors, latency, unit, stat, grid, winFrom, winTo, cut, now, lang],
  );
  const axis = useMemo(() => volumeAxis(times, barStepSec), [times, barStepSec]);
  const partial = useMemo(() => (winTo ? partialBar(barStepSec, winTo, now) : null), [barStepSec, winTo, now]);

  return (
    // v0.9.301 — tighter card. The chart is the brush/overview TOOL for
    // the table below it (this file has said so since v0.9.246); at
    // 12px padding + 10px margin around a 140px plot it read as the
    // headline instead, and the trace rows — the point of the page —
    // started below the fold. Operator-reported.
    <div className="trl-vol"
      data-collapsed={collapsed || undefined}>
      {/* v0.9.103 (Grafana-parity #1) — renk-anahtarı kaldırıldı; TimeChart
          artık altında StatsLegend (swatch+label+istatistik) gösteriyor.
          Yalnız bucket/sürükle ipucu üstte kalır (StatsLegend'de yok). */}
      <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap', marginBottom: collapsed ? 0 : 4, fontSize: 12, color: 'var(--text2)' }}>
        {header}
        {!collapsed && (
          <span title={hint ?? volumeHint(unit ?? 'traces', lang)}>
            {/* v0.10.2480 — çubuk + çizgi kovasının GERÇEK boyu (farklıysa ikisi) */}
            {volumeBucketCaption(unit ?? 'traces', barStepSec, lineStepSec, lang)}</span>
        )}
        {headerRight && (
          <span style={{ marginLeft: 'auto', display: 'flex', alignItems: 'center', gap: 18, flexWrap: 'wrap' }}>
            {headerRight}
          </span>
        )}
      </div>

      {collapsed ? null : times.length === 0 ? (
        <div style={{ height, display: 'flex', alignItems: 'center', justifyContent: 'center', color: 'var(--text2)', fontSize: 12 }}>
          {emptyNote ?? t('trc.vol.empty', lang)}
        </div>
      ) : (
        <TimeChart
          times={times}
          series={series}
          height={height}
          // v0.10.759 (operatör, prod: ipucu "response time (median) 1.3k") —
          // birimler ipucu + lejant için: sol süre (ms → fmtSmart "1.3s"),
          // sağ sayım (tam sayı). Eksen biçimleyicisi (fmtLeft) aynen; boş
          // birim ipucuyu k-sonekli sayıya düşürüyordu.
          leftUnit="count"
          rightUnit="ms"
          onBrush={onBrush}
          onZoomReset={onZoomReset}
          // v0.10.656 (operatör) — SÜRE sol eksende (fmtLeft = ms/s
          // biçimlendirici), SAYIM sağ eksende (fmtRight verilmez → TimeChart'ın
          // kısaltması "30.9k"). Biçimlendirici eksenle birlikte taşındı
          // (sayıya "ms" yazma tuzağı, v0.10.268 dersi).
          // v0.10.1180 (operatör: "solda adet, sağda süre") — eksenler yer
          // değiştirdi; süre biçimleyicisi sağ eksene taşındı (sayım varsayılan kısaltma).
          fmtRight={fmtVolumeDuration}
          // v0.10.2480 (operator-reported: sağ eksende "1.2s"in üstünde başıboş
          // "0") — sayım ekseni varsayılan side 0'da (ÜST şerit) yatay
          // diziliyordu: "150 … 75 … 0" çizimin üstünde, sıfırı süre ekseninin
          // tepesine düşüyordu. Sayım SOL dikey eksende (v0.10.1180 sözleşmesi).
          yAxisLeft
          xRange={axis}
          startBars={{ partialSec: partial?.startSec ?? null }}
          fmtTipX={sec => volumeTipTime(sec, barStepSec, partial, lang)}
          axisPx={12}
          // v0.10.321 (operatör, prod ekran görüntüsü: "Series paneli kapalı
          // olsun. Shrink mode gelsin.") — lejant VARSAYILAN KAPALI: şerit
          // sayfanın aracı, tablo sayfanın kendisi; açık lejant ~150 px
          // yiyip tabloyu katlanın altına itiyordu. v0.10.268'in "açık"
          // kararı geri alındı; ▶ Series (3) tıkla açılır (oturumluk).
          // İnce çubuk + boşluk (0.62).
          legendCollapsed={true}
          barSize={0.62}
        />
      )}
      {!collapsed && note && <div className="trl-heat-note cell-warn">{note}</div>}
    </div>
  );
}

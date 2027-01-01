import { lazy, Suspense } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { Spinner } from '@/components/Spinner';
import type { CorePanelMultiItem } from '@/components/chart/corePanelEntry';
import { cosreChartDSL, cosreChartItems, cosreEmptyNoteTR, COSRE_SERIES_CAP, compareLabelTR, metricRedSeries, metricRedUnit, shiftSeries } from './cosreChartSpec';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import type { SpanMetricSeries } from '@/lib/types';

// CosreChart — sohbete gömülen CANLI grafik (```chart``` çiti).
//
// v0.9.1186 (AI Faz 4.4) — iki değişiklik, biri diğerini gerektiriyor:
//
//   1. SPEC genişledi: `groupBy` (tek anahtar kırılım) + mutlak pencere
//      (fromNs/toNs). Kırılım N seri demek.
//   2. MOTOR değişti: ChartCard (tek çizgi) → CorePanel. Kırılım tek-çizgi
//      bir kartta çizilemezdi; ve geçişle birlikte zoom, lejant, imleç
//      senkronu ve exemplar altyapısı BEDAVA geldi — uygulamanın geri
//      kalanı zaten o motorda (v0.9.743+).
//
// Lazy import zorunlu: CorePanel @grafana/data'ya bağlı ve statik bağlamak
// vendor'ı 35 KB'dan 1 MB'a çıkarıyor (corePanelEntry.tsx'in ölçümü).
// Sohbet balonu her sayfada mount olabildiği için burada bedeli ödemek
// bütün uygulamayı şişirirdi.
const CorePanelMulti = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

// v0.10.1738 — rota RED grafiği (CoSRE v2 rota incelemesi) ayrı, tembel parça.
const CosreRouteChart = lazy(() => import('@/components/cosre/CosreRouteChart').then(m => ({ default: m.CosreRouteChart })));
// 2026-12-19 — hata oranı artış grafiği (veri gömülü; api/chat_error_rate_chart.go).
const CosreErrorRateCard = lazy(() => import('@/components/cosre/CosreErrorRateCard').then(m => ({ default: m.CosreErrorRateCard })));

export type { CosreChartSpec } from './cosreChartSpec';
import type { CosreChartSpec } from './cosreChartSpec';

// CosreChartPresentation — v0.10.1032 (anomali tam sayfası, operatör:
// "Anlaşılır olsun"). Başlık / tek serinin adı / boş not, GÜVENİLEN çağıranın
// verdiği SUNUM bilgisi — spec'in DEĞİL. Spec sohbette modelin yazdığı çitten
// gelebilir ve o yüzden başlığı/birimi belirleyemez (aşağıdaki v0.10.43 notu);
// bu prop'u yalnız kod çağıranlar (AnomalyEventDetail) verir, sohbet balonu
// vermez — sohbet grafiği davranışı bire bir aynı.
export interface CosreChartPresentation {
  title: string;
  /** Kırılımsız tek serinin lejant adı (ham agg kimliği yerine). */
  seriesName?: string;
  /** Sıfır seri döndüğünde basılacak not (sohbetin çit-dili notu yerine). */
  emptyNote?: string;
  /** Başlıktaki "veri yok" ve okuma hatası, sayfanın dilinde (sohbet Türkçe kalır). */
  noData?: string;
  errorNote?: string;
  /** İşaretli zaman aralıkları (olayın başlangıcı → bitişi). */
  regions?: ChartTimeRegion[];
  /** Kabın tamamını kaplar; sohbet balonunun 560 px sınırı uygulanmaz. */
  wide?: boolean;
}

export function CosreChart({ spec, presentation }: { spec: CosreChartSpec; presentation?: CosreChartPresentation }) {
  // v0.10.1738 — rota RED grafiği (CoSRE v2 rota incelemesi): veri ayrı uçtan.
  if (spec.source === 'route') return <Suspense fallback={<Spinner />}><CosreRouteChart spec={spec} /></Suspense>;
  if (spec.source === 'error_rate') return <Suspense fallback={<Spinner />}><CosreErrorRateCard spec={spec} /></Suspense>;
  return <CosreSpanChart spec={spec} presentation={presentation} />;
}

function CosreSpanChart({ spec, presentation }: { spec: CosreChartSpec; presentation?: CosreChartPresentation }) {
  const rangeS = spec.rangeS && spec.rangeS > 0 ? spec.rangeS : 1800;
  // Mutlak pencere doluysa RangeS'i EZER. Guided/insight yolları olayın
  // penceresini zaten biliyor; "son 30dk" onların cevabını kaydırırdı.
  const absolute = !!(spec.fromNs && spec.toNs && spec.toNs > spec.fromNs);
  const groupBy = spec.groupBy ?? '';

  // v0.10.547 (Faz 3.5) — kaynak: 'metric' = metrik deposu (VM) /metric-red,
  // aksi hâlde span rollup. Karşılaştırma: aynı pencere shiftS önce, aynı
  // kaynaktan, kesikli ikinci seri (CorePanelMulti dashed).
  const source: 'span' | 'metric' = spec.source === 'metric' ? 'metric' : 'span';
  const shiftS = spec.compare?.shiftS && spec.compare.shiftS > 0 ? spec.compare.shiftS : 0;
  const fetchWindow = async (from: number, to: number): Promise<{ series: SpanMetricSeries[]; unit?: string }> => {
    if (source === 'metric') {
      const resp = await api.serviceMetricRED(spec.service, from, to, 300);
      return { series: metricRedSeries(resp, spec.agg), unit: metricRedUnit(resp, spec.agg) };
    }
    const d = await api.spanMetricBatch({
      from, to,
      dsl: cosreChartDSL(spec),
      ...(groupBy && !shiftS ? { groupBy: [groupBy] } : {}),
      maxDataPoints: 300,
      aggs: [{ name: 'v', agg: spec.agg, field: AGG_FIELD[spec.agg] }],
    });
    return { series: d.series?.v ?? [] };
  };
  const windowNs = () => {
    const to = absolute ? spec.toNs! : Date.now() * 1e6;
    return { from: absolute ? spec.fromNs! : to - rangeS * 1e9, to };
  };
  const q = useQuery({
    queryKey: ['cosre-chart', source, spec.service, spec.operation ?? '', spec.agg,
      rangeS, groupBy, absolute ? spec.fromNs : 0, absolute ? spec.toNs : 0],
    queryFn: () => { const w = windowNs(); return fetchWindow(w.from, w.to); },
    enabled: !!spec.service,
    staleTime: 30_000,
  });
  const qc = useQuery({
    queryKey: ['cosre-chart-cmp', source, spec.service, spec.operation ?? '', spec.agg,
      rangeS, shiftS, absolute ? spec.fromNs : 0, absolute ? spec.toNs : 0],
    queryFn: () => { const w = windowNs(); const sh = shiftS * 1e9; return fetchWindow(w.from - sh, w.to - sh); },
    enabled: !!spec.service && shiftS > 0,
    staleTime: 30_000,
  });
  const base = cosreChartItems(spec, q.data?.series ?? []);
  const unit = q.data?.unit || base.unit;
  const { truncated, total } = base;
  const maxWidth = presentation?.wide ? undefined : 560;
  const items: CorePanelMultiItem[] = presentation?.seriesName && !groupBy
    ? base.items.map(it => ({ ...it, name: presentation.seriesName! }))
    : [...base.items];
  if (shiftS > 0 && (qc.data?.series?.length ?? 0) > 0) {
    // Karşılaştırma tek seri: kırılım karşılaştırmayla birlikte okunmaz (sunucu da kırılımı düşürür).
    items.push({ series: shiftSeries(qc.data!.series.slice(0, 1), shiftS * 1e9), name: compareLabelTR(shiftS), role: 'muted', dashed: true });
  }

  // v0.10.46 — SESSİZ BOŞ TUVAL YOK.
  //
  // İki yol buraya düşüyor ve ikisi de eskiden AYNI şeyi üretiyordu: boş
  // bir grafik kartı. (a) çit servis taşımıyor → sorgu hiç koşmuyor
  // (enabled:false), (b) sorgu koştu ve sıfır seri döndü. Boş tuvalin
  // okunuşu "bu servis sessiz" — yani grafik, hiç ölçmediği bir şey
  // hakkında sağlık beyanı veriyordu.
  const noScope = !spec.service;
  const emptied = noScope || (q.isSuccess && items.length === 0);

  if (emptied) {
    return (
      <div style={{ margin: '10px 0', maxWidth }}>
        <div style={{
          border: '1px solid var(--border)', borderRadius: 6,
          padding: '10px 12px', background: 'var(--bg2)',
          fontSize: 11, lineHeight: 1.5, color: 'var(--text2)',
        }}>
          <div style={{ color: 'var(--text)', marginBottom: 4 }}>
            {noScope ? 'Grafik kurulamadı' : `${presentation?.title ?? defaultTitle(spec)} — ${presentation?.noData ?? 'veri yok'}`}
          </div>
          {/* v0.10.1032 — güvenilen çağıran kendi notunu verir; servissiz
              (kapsamsız) çit notu ise HER ZAMAN çitin kendi açıklaması. */}
          {!noScope && presentation?.emptyNote ? presentation.emptyNote : cosreEmptyNoteTR(spec)}
        </div>
      </div>
    );
  }

  return (
    <div style={{ margin: '10px 0', maxWidth }}>
      <Suspense fallback={<Spinner />}>
        <CorePanelMulti
          // v0.10.43 — BAŞLIK SPEC'TEN DEĞİL, agg'DEN. Sunucunun
          // render_chart aracı spec'i tam üç anahtarla kuruyor
          // (service, agg, rangeS) — title'ı HİÇ üretmiyor. Yani
          // spec.title'a saygı duymak yalnız MODELİN kendi yazdığı çiti
          // onurlandırırdı; meşru grafik zaten defaultTitle'a düşüyordu,
          // dolayısıyla bu değişiklik hiçbir gerçek grafiği etkilemiyor.
          // v0.10.1032 — kodun verdiği `presentation.title` (spec DEĞİL)
          // düz Türkçe başlık getirir; sohbet çağrısı prop vermez.
          title={presentation?.title ?? defaultTitle(spec)}
          height={180}
          // storageKey lejant katlanma durumunun kimliği. Spec'in
          // KAPSAMINDAN türetiliyor, sohbet turundan değil: aynı grafiği
          // ikinci kez soran operatör lejantı yeniden katlamak zorunda
          // kalmasın, farklı bir kırılım ise kendi durumunu taşısın.
          storageKey={`cosre-chart:${spec.service}:${spec.operation ?? ''}:${spec.agg}:${groupBy}`}
          loading={q.isLoading}
          error={q.isError ? presentation?.errorNote ?? 'Grafik verisi alınamadı' : undefined}
          items={items}
          regions={presentation?.regions}
          // ⚠ BİRİM MODEL KONTROLÜNDE OLAMAZ. Eskiden spec.unit,
          // agg'den türetilen birimi EZİYORDU: model bir p99 grafiğine
          // "%" yazabiliyor ve grafik GERÇEK gecikme verisiyle
          // çiziliyordu. Doğru veri + yanlış birim, düzyazıdan daha ikna
          // edici bir hata — grafik daha yüksek güven taşır.
          // Birim artık YALNIZ AGG_UNIT[agg]'den.
          unit={unit}
        />
      </Suspense>
      {/* Kırpma İLAN EDİLİR. Sessizce ilk N'i çizmek, operatöre "evren bu"
          dedirtir — kırılımın amacı tam da hangi değerin farklı olduğunu
          görmekken. (Aynı dürüstlük kuralı: RowsCapped, v0.9.809.) */}
      {truncated && (
        <div style={{ fontSize: 10, color: 'var(--text3)', marginTop: 2 }}>
          {total} seriden ilk {COSRE_SERIES_CAP}'i çizildi (en yüksek değerliler)
        </div>
      )}
    </div>
  );
}

// AGG_FIELD — gecikme yüzdelikleri bir ALAN üstünde hesaplanır; sayım
// sınıfı aggler alansız. cosreChartSpec.ts'teki AGG_META'nın alan yarısı.
const AGG_FIELD: Record<string, string | undefined> = {
  rate: undefined, error_rate: undefined, errors: undefined, // v0.10.1032 — hata SAYISI (alansız sayım)
  p50: 'duration_ms', p95: 'duration_ms', p99: 'duration_ms',
};

function defaultTitle(spec: CosreChartSpec): string {
  const base = spec.operation || spec.service;
  const t = spec.groupBy ? `${base} · ${spec.agg} · ${spec.groupBy}` : `${base} · ${spec.agg}`;
  const cmp = spec.compare?.shiftS ? ` · ${compareLabelTR(spec.compare.shiftS)}` : ''; // v0.10.547
  const src = spec.source === 'metric' ? ' · metrik' : '';
  return t + cmp + src;
}

export type { CorePanelMultiItem };

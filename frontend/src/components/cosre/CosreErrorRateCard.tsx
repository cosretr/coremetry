// CosreErrorRateCard — 2026-12-19 (operatör: "hata oranı artıyorsa CoSRE cevapta
// grafikle göstersin"). Sohbetin grafik yolunun (typed chart bloğu → chartBlocks →
// CosreChart) source 'error_rate' dalı; CosreChart tembel yükler.
//   • Veri GÖMÜLÜ (sunucu, api/chat_error_rate_chart.go): istemci sorgu yapmaz.
//   • Başlık kısa, cari oran + puan rozeti, servis sayfası bağlantısı (aynı pencere);
//     ölçünün adı ve kesikli çizginin anlamı ipucunda (açıklama cümlesi yok).
import { lazy, Suspense } from 'react';
import { Link } from 'react-router';
import { Spinner } from '@/components/Spinner';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { t, tf, useLang } from '@/lib/i18n';
import { percent } from '@/lib/format/percent';
import { fixed } from '@/lib/format/number';
import type { CosreChartSpec } from '@/components/cosreChartSpec';
import { errRateChartHref, errRateChartItems, errRateChartScope } from '@/components/cosreChartSpec';

// CorePanel @grafana/data'ya bağlı: statik bağlamak vendor'ı şişirir (CosreChart notu).
const CorePanelMulti = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

export function CosreErrorRateCard({ spec }: { spec: CosreChartSpec }) {
  const lang = useLang();
  const items = errRateChartItems(spec, { current: t('cosre.errChart.series', lang), baseline: t('cosre.errChart.prev', lang) });
  if (items.length === 0) return null; // sunucu yalnız artışta yollar; biçimsiz yük çizilmez
  const title = tf('cosre.errChart.title', lang, { svc: spec.service });
  const href = errRateChartHref(spec);
  const delta = typeof spec.deltaPt === 'number' ? spec.deltaPt : null;
  const sc = errRateChartScope(spec);
  const scope = !sc ? '' : sc.kind === 'env' ? tf('cosre.errChart.env', lang, { env: sc.env })
    : sc.kind === 'allEnvs' ? t('cosre.errChart.allEnvs', lang) : tf('cosre.errChart.spanWin', lang, { m: sc.min });
  const tip = tf('cosre.errChart.tip', lang, { base: percent(spec.baselineValue, lang, { from: 'pct' }) })
    + (spec.unequal ? ` ${t('cosre.errChart.unequal', lang)}` : '');
  const xRange = spec.fromNs && spec.toNs && spec.toNs > spec.fromNs ? { from: spec.fromNs / 1e9, to: spec.toNs / 1e9 } : null;
  return (
    <div className="my-2.5 max-w-[560px] rounded-md border border-border bg-card p-2" data-err-rate-chart={spec.service}>
      <div className="mb-1 flex flex-wrap items-center gap-2 text-xs">
        <span className="font-semibold text-foreground">{title}</span>
        <span className="font-semibold tabular-nums text-destructive" data-err-rate-current="">{percent(spec.current, lang, { from: 'pct' })}</span>
        {delta != null && (
          <span className="rounded bg-destructive/10 px-1.5 py-px text-[11px] font-medium tabular-nums text-destructive" data-err-rate-delta="">
            {tf('cosre.errChart.delta', lang, { v: fixed(delta, 1, lang) })}
          </span>
        )}
        {scope && <span className="rounded border border-border px-1.5 py-px text-[11px] text-muted-foreground" data-err-rate-scope="">{scope}</span>}
        <HelpTip text={tip} />
        {href && <Link to={href} className="ml-auto text-[11px] text-primary hover:underline" data-err-rate-link="">{t('cosre.errChart.open', lang)}</Link>}
      </div>
      <Suspense fallback={<Spinner />}>
        <CorePanelMulti title="" ariaLabel={title} height={150} zeroBase xRange={xRange}
          storageKey={`cosre-err-rate:${spec.service}`} items={items} unit="%" />
      </Suspense>
    </div>
  );
}

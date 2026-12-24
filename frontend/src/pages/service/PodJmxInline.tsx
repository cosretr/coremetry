import { useMemo } from 'react';
import { useQuery, useQueries } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { Card, Button } from '@/components/ui';
import { Spinner } from '@/components/Spinner';
import { MultiLineChart } from '@/components/MultiLineChart';
import { namedSeriesToSeries } from '@/pages/clusters/trendSeries';
import { PodInlineResourceCharts } from './PodInlineResourceCharts';
import { t, useLang, type Lang } from '@/lib/i18n';
import { RUNTIME_SOURCE_LABEL } from './runtimeSource';

// PodJmxInline (v0.9.155) — Infrastructure açılır-grup tasarımında (operatör
// onaylı mock A) bir pod satırı açılınca YERİNDE gösterilen JVM/JBoss JMX
// paneli: keşfedilen her jvm_/jboss_ metriği bu pod'a filtreli (clusterJmxTrend
// pod arg, v0.9.149; byPod=false → tek pod, jboss datasource'a gruplanır).
// Kendi keşfini yapar ama query anahtarı ServiceInfraTab'ınkiyle AYNI
// (['jmx-metrics', cluster, ns, deploy]) → aynı cluster'da ek fetch yok.
// "Tam detay → /pod" tam sayfaya gider (onFull). Fetch yalnız açılınca
// (bileşen ancak o zaman mount olur = fetch-on-expand).
// jmxTitle — v0.10.1210 (operatör: "BFF'lerde JVM/JBoss yazmaya gerek yok, onlar
// Spring Boot"): başlık keşfedilen metriklerden — JMX yoksa kaynak kullanımı,
// JBoss/WildFly metriği varsa JBoss, aksi hâlde yalnız JVM. SAF.
// v0.10.2258 — dil parametresi (varsayılan 'tr'; TR metin aynı).
export function jmxTitle(metrics: string[], lang: Lang = 'tr'): string {
  if (metrics.length === 0) return t('jmx.title.resources', lang);
  return metrics.some(m => /jboss|wildfly|undertow/i.test(m)) ? 'JBoss / JVM (JMX)' : 'JVM (JMX)';
}

export function PodJmxInline({ cluster, ns, deploy, pod, cFrom, cTo, onFull, jmx = true, chartHeight = 130, onZoom, onZoomReset }: {
  cluster: string;
  /** 2026-11-21 — servis runtime'ı JVM değilse (.NET / Go / Node / Python) JMX
   *  keşfi hiç yapılmaz; yalnız pod kaynak kullanımı (JVM etiketi yok). */
  jmx?: boolean;
  ns: string;
  deploy: string;
  pod: string;
  cFrom: number;
  cTo: number;
  /** Verilmezse "Tam detay" düğmesi çizilmez (pod sayfasının kendisi). */
  onFull?: () => void;
  chartHeight?: number;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}) {
  const lang = useLang();
  const metricsQ = useQuery({
    queryKey: ['jmx-metrics', cluster, ns, deploy],
    queryFn: () => api.clusterJmxMetrics(cluster, ns, deploy),
    staleTime: 60_000, retry: 1, enabled: jmx && !!cluster && !!ns && !!deploy,
  });
  const metrics = useMemo(() => (jmx ? metricsQ.data?.metrics ?? [] : []), [metricsQ.data, jmx]);
  const panelQs = useQueries({
    queries: metrics.map(m => ({
      queryKey: ['jmx-trend', cluster, ns, deploy, m, false, pod, cFrom, cTo],
      queryFn: () => api.clusterJmxTrend(cluster, ns, deploy, m, false, cFrom, cTo, pod),
      staleTime: 60_000, retry: 1,
    })),
  });
  const anyData = panelQs.some(q => (q.data?.series?.length ?? 0) > 0);
  // Keşif ya da her seri okuması düştüyse "seri yok" değil, okunamadı.
  const failed = metricsQ.isError || (panelQs.length > 0 && panelQs.every(q => q.isError));
  const loading = metricsQ.isLoading || (metrics.length > 0 && panelQs.some(q => q.isLoading) && !anyData);

  return (
    <div style={{
      padding: '12px 16px 14px', borderLeft: '2px solid var(--accent)',
      background: 'var(--panel2, var(--bg))',
    }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 10 }}>
        <span style={{ fontSize: 12, fontWeight: 600, color: 'var(--text2)' }}
          title={jmx && metrics.length > 0 ? t('rt.src.tip', lang).replace('{m}', metrics.join(', ')).replace('{s}', RUNTIME_SOURCE_LABEL.jmx) : undefined}>
          {jmxTitle(metrics, lang)} · <span className="mono">{pod}</span>
        </span>
        {onFull && (
          <Button variant="accent" size="sm" onClick={onFull}
            title={t('jmx.fullDetailTitle', lang)}>
            {t('jmx.fullDetail', lang)}
          </Button>
        )}
      </div>
      {!jmx ? (
        <PodInlineResourceCharts cluster={cluster} ns={ns} deploy={deploy}
          pod={pod} cFrom={cFrom} cTo={cTo} onZoom={onZoom} onZoomReset={onZoomReset} />
      ) : metricsQ.isSuccess && metrics.length === 0 ? (
        // v0.9.574 (operatör: "podlara tıklayınca cpu memory
        // utilizasyon gelsin demiştik") — JMX yoksa panel eskiden TEK
        // CÜMLEYLE bitiyordu: bir açıklama, ama bir veri değil.
        // Servisin dilini bilmek, kaynak kullanımını göstermemek için
        // sebep değil.
        <>
          <div style={{ fontSize: 12, color: 'var(--text3)', marginBottom: 10 }}>
            {t('jmx.none', lang)}
          </div>
          <PodInlineResourceCharts cluster={cluster} ns={ns} deploy={deploy}
            pod={pod} cFrom={cFrom} cTo={cTo} onZoom={onZoom} onZoomReset={onZoomReset} />
        </>
      ) : loading ? (
        <Spinner />
      ) : !anyData ? (
        <div style={{ fontSize: 12, color: 'var(--text3)' }} role={failed ? 'alert' : undefined}>{t(failed ? 'jmx.failed' : 'jmx.noSeries', lang)}</div>
      ) : (
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 12 }}>
          {metrics.map((m, i) => {
            const data = panelQs[i]?.data?.series;
            if (!data || data.length === 0) return null;
            const unit = m.includes('bytes') ? 'bytes' : m.includes('seconds') ? 's' : undefined;
            const isJboss = m.startsWith('jboss_');
            return (
              <Card key={m} header={m}>
                {/* Madde 4 sweep — pod'un JMX panelleri ortak crosshair
                    grubu (Pod.tsx JMX bölümüyle aynı anahtar). */}
                <MultiLineChart series={namedSeriesToSeries(data, m)} height={chartHeight}
                  unit={unit} maxSeries={isJboss ? 40 : undefined}
                  syncKey={`podjmx:${pod}`} onZoom={onZoom} onZoomReset={onZoomReset} />
              </Card>
            );
          })}
        </div>
      )}
    </div>
  );
}

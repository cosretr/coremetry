import { useQuery } from '@tanstack/react-query';
import { useSyncBase } from '@/lib/chart/syncGroup';
import { thanosMaxDataPoints } from '@/lib/chartStep';
import { clampSuffix } from '@/lib/thanosWindow';
import { api } from '@/lib/api';
import { MetricArea } from '@/pages/clusters/MetricArea';
import { t, useLang, uiT } from '@/lib/i18n';
import { QueryErrorInline } from '@/components/QueryError';
import { unreadParts } from '@/lib/unreadParts';

// PodResourceCharts — v0.9.546. Pods sekmesinin OTel-runtime YEDEĞİ.
//
// Operatör: "Pods sayfasında jvm metrikleri yoksa cpu memory NETWORK
// grafikleri gözükebilir."
//
// Bugüne kadar Runtime bölümü yalnız BİLİNEN bir dil ailesi varken
// çiziliyordu (jvm / dotnet / go — RuntimeCharts.familyOf); Node.js,
// Python ya da dili hiç raporlanmayan bir servis Pods sekmesinin
// altında BOŞLUK görüyordu. Oysa o servisin CPU/bellek/ağ verisi
// Thanos'ta zaten var ve pod tablosunda ANLIK kolon olarak
// gösteriliyor — eksik olan yalnız zaman serisiydi.
//
// Kaynak bilinçli olarak Thanos: OTel runtime metriği YOK diye buraya
// düşüyoruz, yani OTel'den ikinci bir aile denemek anlamsız. Aynı
// endpoint Infrastructure sekmesinin CPU/Mem grafiklerini de besliyor,
// yani yeni sorgu yolu açmıyoruz — cache paylaşılıyor.
//
// Ağ ayrı bir not hak ediyor: cAdvisor ağ sayaçlarını pod'un ALTYAPI
// (pause) container'ına yazar, o yüzden sunucudaki seçici CPU/Mem'den
// farklı (promql.go v0.9.546). Burada görünmeyen ama sessizce boş
// grafik üretebilecek bir ayrım.
export function PodResourceCharts({ service, cluster, ns, deploy, cFrom, cTo, clamped, onZoom, onZoomReset }: {
  service: string;
  cluster: string;
  ns: string;
  deploy: string;
  cFrom: number;
  cTo: number;
  clamped: boolean;
  onZoom?: (fromSec: number, toSec: number) => void;
  onZoomReset?: () => void;
}) {
  const lang = useLang();
  const syncBase = useSyncBase(`podres:${service}`);
  const ok = cluster !== '' && ns !== '' && deploy !== '';
  // Dört sorgu AÇIK yazıldı: hook'ları bir yardımcı fonksiyondan
  // çağırmak Rules of Hooks ihlali (çağrı sırası sabit olsa bile
  // eslint haklı olarak uyarır ve okuyan "koşullu mu?" diye durur).
  // retry:false — v0.9.539 gerekçesi: yanıt vermeyen cluster'ı
  // yeniden denemek beklemeyi ikiye katlıyor, 60s poll zaten doğal
  // yeniden deneme.
  // v0.10.291 (chart Dilim 1.8, /pod pilotu) — sunucu nokta bütçesi: iki
  // sütunlu grid; anahtara girer, aynı istek Pod.tsx/Inline ile paylaşılır.
  const mdp = thanosMaxDataPoints(2);
  const cpuQ = useQuery({
    queryKey: ['deploy-trend', cluster, ns, deploy, 'cpu', true, cFrom, cTo, mdp],
    queryFn: () => api.clusterDeployTrend(cluster, ns, deploy, 'cpu', true, cFrom, cTo, mdp),
    staleTime: 60_000, retry: false, enabled: ok,
  });
  const memQ = useQuery({
    queryKey: ['deploy-trend', cluster, ns, deploy, 'mem', true, cFrom, cTo, mdp],
    queryFn: () => api.clusterDeployTrend(cluster, ns, deploy, 'mem', true, cFrom, cTo, mdp),
    staleTime: 60_000, retry: false, enabled: ok,
  });
  const inQ = useQuery({
    queryKey: ['deploy-trend', cluster, ns, deploy, 'netin', true, cFrom, cTo, mdp],
    queryFn: () => api.clusterDeployTrend(cluster, ns, deploy, 'netin', true, cFrom, cTo, mdp),
    staleTime: 60_000, retry: false, enabled: ok,
  });
  const outQ = useQuery({
    queryKey: ['deploy-trend', cluster, ns, deploy, 'netout', true, cFrom, cTo, mdp],
    queryFn: () => api.clusterDeployTrend(cluster, ns, deploy, 'netout', true, cFrom, cTo, mdp),
    staleTime: 60_000, retry: false, enabled: ok,
  });

  const any =
    (cpuQ.data?.series?.length ?? 0) > 0 || (memQ.data?.series?.length ?? 0) > 0 ||
    (inQ.data?.series?.length ?? 0) > 0 || (outQ.data?.series?.length ?? 0) > 0;
  // Hiç seri yoksa bölüm hiç çizilmez — boş kart duvarı göstermek,
  // "veri yok" demenin en gürültülü hâli (ServiceInfraTab emsali).
  const unread = unreadParts([['CPU', cpuQ], [t('ui.m.memory', lang), memQ], [t('ui.m.networkInBS', lang), inQ], [t('ui.m.networkOutBS', lang), outQ]], lang);
  const note = unread && <QueryErrorInline {...unread} />;
  if (!any) return note;

  const suffix = `${cluster}${clampSuffix(clamped)}`;
  return (
    <div style={{ marginTop: 18 }}>
      <div style={{ fontSize: 13, fontWeight: 700, color: 'var(--text)' }}>
        {t('ui.t.resourceUsagePerPod', lang)}
      </div>
      <div style={{ fontSize: 12, color: 'var(--text2)', marginBottom: 8 }}>
        {t('ui.t.serviceHasNoOtel', lang)}
      </div>
      {note}
      <div className="grid-2" style={{ display: 'grid', gap: 14 }}>
        <MetricArea lang={lang} title={uiT('ui.m.cpuCores2', { a: suffix })} labelTrimPrefix={deploy}
          series={cpuQ.data?.series} seriesName="CPU" totalSeries={cpuQ.data?.totalSeries}
          onZoom={onZoom} onZoomReset={onZoomReset} syncKey={syncBase} />
        <MetricArea lang={lang} title={uiT('ui.m.memory2', { a: suffix })} unit="bytes" labelTrimPrefix={deploy}
          series={memQ.data?.series} seriesName="Memory" totalSeries={memQ.data?.totalSeries}
          onZoom={onZoom} onZoomReset={onZoomReset} syncKey={syncBase} />
        <MetricArea lang={lang} title={uiT('ui.m.networkInBS2', { a: suffix })} unit="bytes" labelTrimPrefix={deploy}
          series={inQ.data?.series} seriesName="In" totalSeries={inQ.data?.totalSeries}
          onZoom={onZoom} onZoomReset={onZoomReset} syncKey={syncBase} />
        <MetricArea lang={lang} title={uiT('ui.m.networkOutBS2', { a: suffix })} unit="bytes" labelTrimPrefix={deploy}
          series={outQ.data?.series} seriesName="Out" totalSeries={outQ.data?.totalSeries}
          onZoom={onZoom} onZoomReset={onZoomReset} syncKey={syncBase} />
      </div>
    </div>
  );
}

// v0.9.574 — pod açılır panelinde CPU / bellek / ağ.
//
// Operatör: "Podlara tıklayınca cpu memory utilizasyon gelsin demiştik."
//
// v0.9.546'da bu vardı ama YANLIŞ KAPIDAYDI: PodResourceCharts sekme
// seviyesinde ve `!runtimeFamily` koşuluna bağlıydı — yani servisin
// runtime ailesi HİÇ tespit edilmediğinde çiziliyordu.
//
// Operatörün vakası tam aradaki boşluk: aile TESPİT EDİLMİŞ (JVM/JBoss)
// ama Thanos'ta o metrikler YOK. Kapı kapalı kaldığı için pod açılınca
// tek gördüğü "Bu servis için Thanos'ta JMX metriği keşfedilmedi"
// cümlesiydi — bir açıklama, ama bir veri değil.
//
// Doğru kural: aile tespit edilmiş olsa bile METRİK GERÇEKTEN YOKSA
// kaynak grafikleri gelir. Bir servisin dilini bilmek, o servisin
// kaynak kullanımını göstermemek için sebep değil.
import { useQuery } from '@tanstack/react-query';
import { thanosMaxDataPoints } from '@/lib/chartStep';
import { api } from '@/lib/api';
import { MetricArea } from '@/pages/clusters/MetricArea';
import type { ClusterNamedSeries } from '@/lib/types';
import { t, useLang, uiT } from '@/lib/i18n';
import { QueryErrorInline } from '@/components/QueryError';
import { unreadParts } from '@/lib/unreadParts';

// keepPod — byPod serilerinden YALNIZ bu pod'unkini süzer.
//
// /api/clusters/deploy-trend pod parametresi almıyor (JMX ikizinin
// aksine), o yüzden daraltma istemcide. Maliyet yok: aynı sorgu
// anahtarı sekme seviyesindeki PodResourceCharts ile PAYLAŞILIYOR —
// o bileşen çizildiğinde bu fetch cache'ten gelir.
export function keepPod(series: ClusterNamedSeries[] | null | undefined, pod: string): ClusterNamedSeries[] {
  if (!series || !pod) return [];
  return series.filter(s => s.name === pod);
}

export function PodInlineResourceCharts({ cluster, ns, deploy, pod, cFrom, cTo, onZoom, onZoomReset }: {
  cluster: string;
  ns: string;
  deploy: string;
  pod: string;
  cFrom: number;
  cTo: number;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}) {
  const lang = useLang();
  const ok = cluster !== '' && ns !== '' && deploy !== '' && pod !== '';
  // Dört sorgu AÇIK yazıldı (PodResourceCharts emsali): hook'ları bir
  // yardımcıdan çağırmak Rules of Hooks ihlali.
  // retry:false — yanıt vermeyen cluster'ı yeniden denemek beklemeyi
  // ikiye katlıyor; panel zaten açılınca mount oluyor.
  const mdp = thanosMaxDataPoints(2); // v0.10.287 — sunucu nokta bütçesi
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

  const cpu = keepPod(cpuQ.data?.series, pod);
  const mem = keepPod(memQ.data?.series, pod);
  const nin = keepPod(inQ.data?.series, pod);
  const nout = keepPod(outQ.data?.series, pod);
  const any = cpu.length > 0 || mem.length > 0 || nin.length > 0 || nout.length > 0;

  const loading = cpuQ.isLoading || memQ.isLoading || inQ.isLoading || outQ.isLoading;
  if (loading && !any) {
    return <div style={{ fontSize: 12, color: 'var(--text3)' }}>{t('ui.t.loadingResourceMetrics', lang)}</div>;
  }
  // Hiç seri yoksa DÜRÜST kal: uydurma bir boş kart duvarı yerine tek
  // cümle. Bu pod Thanos'ta hiç görünmüyor olabilir (yeni pod, farklı
  // cluster, cAdvisor kapalı) ve bunu söylemek, dört boş grafik
  // çizmekten bilgilendirici.
  const unread = unreadParts([['CPU', cpuQ], [t('ui.m.memory', lang), memQ], [t('ui.m.networkInBS', lang), inQ], [t('ui.m.networkOutBS', lang), outQ]], lang);
  if (!any && unread) return <QueryErrorInline {...unread} />;
  if (!any) {
    return (
      <div style={{ fontSize: 12, color: 'var(--text3)' }}>
        {t('ui.t.thanosHasNoResource', lang)}
      </div>
    );
  }

  return (<>
    {unread && <QueryErrorInline {...unread} />}
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 12 }}>
      <MetricArea lang={lang} title={uiT('ui.m.cpuCores')} series={cpu} seriesName="CPU" height={150} onZoom={onZoom} onZoomReset={onZoomReset} />
      <MetricArea lang={lang} title={uiT('ui.m.memory')} unit="bytes" series={mem} seriesName="Memory" height={150} onZoom={onZoom} onZoomReset={onZoomReset} />
      <MetricArea lang={lang} title={uiT('ui.m.networkInBS')} unit="bytes" series={nin} seriesName="In" height={150} onZoom={onZoom} onZoomReset={onZoomReset} />
      <MetricArea lang={lang} title={uiT('ui.m.networkOutBS')} unit="bytes" series={nout} seriesName="Out" height={150} onZoom={onZoom} onZoomReset={onZoomReset} />
    </div>
  </>);
}

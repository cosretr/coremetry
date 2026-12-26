// v0.10.2451 — metrik-yalnız servis: penceredeki span'leri yok (upstream tail
// sampling hepsini düşürdü ya da servis trace'lenmiyor), RED VictoriaMetrics'ten.
// Services listesi bu servisleri artık gösteriyor (/api/services-metric-rank
// metricOnly); servis sayfası boş span bölümlerini hata gibi değil, nedeniyle
// ilan eder. Overview metrik RED'i info=null iken de çizer (v0.9.170).
import { useT } from '@/lib/i18n';
import { serviceHasNoTraces, type NoTracesInput } from './serviceNoTraces';

export function ServiceNoTracesNote(props: NoTracesInput) {
  const t = useT();
  if (!serviceHasNoTraces(props)) return null;
  return (
    <div className="pod-cap" role="status" data-testid="service-no-traces"
      title={t('svc.noTraces.tip')}>
      {t('svc.noTraces')}
    </div>
  );
}

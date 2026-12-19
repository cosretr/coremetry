// LogsTraceErrorGap — 2026-12-19 (sağlık/log/CoSRE audit S10, B10, D7 a).
//
// Aynı servis ve aynı pencerede trace'lerde hata var ama loglarda 0 ERROR
// satırı varsa bunu tek bir bilgi rozetiyle söyler: "trace'lerde 56 hata,
// loglarda 0 ERROR". Uygulama hatayı loglamıyor olabilir; kullanıcı boş ERROR
// çipine bakıp "hata yok" sonucuna varmasın.
//
// Veri: log tarafı sayfanın ZATEN çektiği seviye sayımı (facetCounts; ek
// istek yok). Trace tarafı mevcut `/api/services?name=` ucu (servis listesinin
// kullandığı, önbellekli; pencere ≥ MV adımıysa service_summary_5m MV yolu).
// Yeni sorgu yazılmadı. Cluster seçiliyken çizilmez: o süzgeç ucu ham span
// yoluna zorlar ve kapsam log tarafıyla aynı olmaz.
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { count } from '@/lib/format/number';
import { t, tf, useLang } from '@/lib/i18n';

/** SAF: rozet çizilecekse trace hata sayısı, değilse null. */
export function traceLogGap(p: { traceErrors: number | null | undefined; errorLogs: number; totalLogs: number }): number | null {
  if (typeof p.traceErrors !== 'number' || p.traceErrors <= 0) return null;
  // Hiç log yoksa sorun başka (log gelmiyor); bu rozet yalnız "log var, ERROR yok" der.
  if (p.totalLogs <= 0 || p.errorLogs > 0) return null;
  return p.traceErrors;
}

export interface LogsTraceErrorGapProps {
  /** Tek servis seçiliyken; boşsa çizilmez. */
  service: string;
  env: string;
  from: number | undefined;
  to: number | undefined;
  /** Seviye çiplerinin sayımı (sayfanın kendi sorgusu). */
  errorLogs: number;
  totalLogs: number;
  /** Sayım yükleniyor / kapsam yanlış (arama, desen, trace, cluster, canlı) → false. */
  enabled: boolean;
}

export function LogsTraceErrorGap(p: LogsTraceErrorGapProps) {
  const lang = useLang();
  const on = p.enabled && !!p.service && p.from !== undefined && p.to !== undefined
    && p.totalLogs > 0 && p.errorLogs === 0;
  const q = useQuery({
    queryKey: ['logs', 'trace-errors', p.service, p.env, p.from, p.to],
    queryFn: async () => {
      const r = await api.servicesPage({ from: p.from!, to: p.to! }, { name: p.service, env: p.env || undefined, limit: 20 });
      const hit = (r?.services ?? []).find(s => s.name === p.service);
      return hit ? hit.errorCount : 0;
    },
    enabled: on,
    staleTime: 60_000,
  });
  const n = on ? traceLogGap({ traceErrors: q.data, errorLogs: p.errorLogs, totalLogs: p.totalLogs }) : null;
  if (n === null) return null;
  return (
    <div className="ld-notices" role="status">
      <span className="badge b-info" data-testid="logs-trace-error-gap" title={t('logs.gap.title', lang)}>
        {tf('logs.gap.text', lang, { n: count(n, lang) })}
      </span>
    </div>
  );
}

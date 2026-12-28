// hostServiceProblem — "Windows servisi hatayla durdu" Problem'inin detayı, SAF.
// Öznesi bir sunucudur, trace gönderen bir servis değil: istek grafikleri, hatalı
// trace ve servis sayfası bağlantıları boş açılırdı; yerine sunucunun sayfası.
// Kimlik internal/chstore/host_service.go, cümle parçaları açıklamadan
// (internal/evaluator/host_service.go hostServiceReason / hostServiceFleetReason).
import type { Problem } from '@/lib/types';
import { tf, type Lang } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { windowsServiceWhy } from '@/lib/windowsService';

const RULE = 'host-service';

export interface HostServiceProblem {
  /** Sunucu; '' = aynı servis birçok sunucuda durdu (tek satır). */
  host: string;
  name: string;
  /** "Ne oluyor" cümlesi. */
  what: string;
  /** Çok sunuculu satırda sunucu adları; teklide null (cümlede zaten var). */
  who: string | null;
  /** Sunucunun sayfası ya da sunucu listesi. */
  href: string;
}

/** SAF: başka kuralın Problem'inde null. */
export function hostServiceProblem(p: Pick<Problem, 'id' | 'ruleId' | 'value' | 'description'>, lang: Lang = 'tr'): HostServiceProblem | null {
  const m = p.ruleId === RULE ? /^host-service:([^:]+):(.+)$/.exec(p.id) : null;
  if (!m) return null;
  const [, host, name] = m;
  const text = p.description ?? '';
  if (host !== '*') {
    const why = windowsServiceWhy(text.includes('açıldığından beri') ? '0' : /hata kodu (\d+)/.exec(text)?.[1], lang);
    return { host, name, who: null, href: `/entity?id=${encodeURIComponent(`host:${host}`)}`,
      what: tf(why ? 'pd.plain.hostSvcWhy' : 'pd.plain.hostSvc', lang, { h: host, s: name, why }) };
  }
  const list = /^(.*?)(?: ve (\d+) sunucu daha)?$/.exec(text.split(' · ')[1] ?? '');
  const names = list?.[1] ?? '';
  return { host: '', name, href: '/hosts',
    what: tf('pd.plain.hostSvcs', lang, { s: name, n: count(p.value, lang) }),
    who: !names ? null : list?.[2] ? tf('pd.plain.hostSvcsMore', lang, { names, n: count(Number(list[2]), lang) }) : `${names}.` };
}

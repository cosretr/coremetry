// entityTrio/health — sağlık noktası YALNIZ açık Problem'den (mockup "Sağlık
// noktası": hata oranı eşiği değil). SAF; health.test.ts pinler.
//
//   servis   → öznesi bu servis olan açık Problem (kind boş ya da 'service')
//   pod      → Problem.pod = pod adı (runtime pod alarmları); yoksa pod'un
//              servislerinde açık Problem varsa 'inherited' (nokta nötr, metin söyler)
//   endpoint → Problem'de endpoint alanı yok: servisinde açık Problem varsa
//              'inherited' (endpoint'e bağlanması audit'e kalır), yoksa 'none'
import type { Problem } from '@/lib/types';
import { parseEpId, parsePodId, type Kind } from './model';

export type HealthState = 'open' | 'inherited' | 'none' | 'unknown';
export interface Health { state: HealthState; problems: Problem[] }

const isOpen = (p: Problem) => p.status === 'open';
const isServiceSubject = (p: Problem) => !p.kind || p.kind === 'service';

export function healthFromProblems(problems: Problem[] | null | undefined, kind: Kind, id: string, services: string[] = []): Health {
  if (!problems) return { state: 'unknown', problems: [] };
  const open = problems.filter(isOpen);
  const svcOpen = (names: string[]) => open.filter(p => isServiceSubject(p) && names.includes(p.service));
  if (kind === 'service') {
    const own = svcOpen([id]);
    return { state: own.length ? 'open' : 'none', problems: own };
  }
  if (kind === 'pod') {
    const name = parsePodId(id)?.pod ?? '';
    const own = open.filter(p => !!p.pod && p.pod === name);
    if (own.length) return { state: 'open', problems: own };
    const inh = svcOpen(services);
    return { state: inh.length ? 'inherited' : 'none', problems: inh };
  }
  const svc = parseEpId(id)?.service ?? '';
  const inh = svcOpen([svc]);
  return { state: inh.length ? 'inherited' : 'none', problems: inh };
}

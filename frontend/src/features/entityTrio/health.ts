// entityTrio/health — sağlık noktası YALNIZ açık Problem'den (mockup "Sağlık
// noktası": hata oranı eşiği değil). SAF; health.test.ts pinler.
//
//   servis   → öznesi bu servis olan açık Problem (kind boş ya da 'service')
//   pod      → Problem.pod = pod adı (runtime pod alarmları); yoksa pod'un
//              servislerinde açık Problem varsa 'inherited' (nokta nötr, metin söyler)
//   endpoint → Problem'de endpoint alanı yok: servisinde açık Problem varsa
//              'inherited' (endpoint'e bağlanması audit'e kalır), yoksa 'none'
import type { Problem } from '@/lib/types';
import { indexProblems, problemsAt } from '@/pages/host/hostAttention';
import { errorTone } from '@/lib/format/tone';
import { parseEpId, parsePodId, type Kind } from './model';

export type HealthState = 'open' | 'inherited' | 'none' | 'unknown';
export interface Health {
  state: HealthState; problems: Problem[];
  /** v0.10.2721 — açık Problem yokken sapma eşiğindeki hata oranı (yüzde): başlık "Kronik hata" der. */
  chronicPct?: number;
  /** Oran metrikten değil, servisin bütün span'lerinden: başlık bunu yazar. */
  chronicFromSpans?: boolean;
}

/** Hata oranı durumu değiştirmez (nokta yalnız Problem'den), yalnız metni: eşik errorTone 'err' (audit S8). */
export function withErrorRate(h: Health, pct: number | null | undefined, fromSpans = false): Health {
  return h.state === 'none' && pct != null && errorTone(pct) === 'err' ? { ...h, chronicPct: pct, ...(fromSpans ? { chronicFromSpans: true } : {}) } : h;
}

/** Üstlenilmiş (acknowledged) Problem de açıktır; yalnız çözülen sayılmaz (2026-12-31). */
const isOpen = (p: Problem) => p.status !== 'resolved';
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
    // Host'lar listesi ve node sayfasıyla aynı kural: servis Problem'i pod'u yazılıysa yalnız o pod'undur.
    const { own, inherited } = problemsAt(indexProblems(problems), { pods: [{ name, services }], services });
    if (own.length) return { state: 'open', problems: own };
    return { state: inherited.length ? 'inherited' : 'none', problems: inherited };
  }
  const svc = parseEpId(id)?.service ?? '';
  const inh = svcOpen([svc]);
  return { state: inh.length ? 'inherited' : 'none', problems: inh };
}

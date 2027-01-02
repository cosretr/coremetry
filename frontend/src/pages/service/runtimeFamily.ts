// runtimeFamily — 2026-11-21 (operatör: ".NET servis JVM metrikleri
// göstermemeli — Elastic APM bunu iyi yapıyor"). Servisin runtime ailesi TEK
// yerden: önce resource öznitelikleri (telemetry.sdk.language,
// process.runtime.name — Go runtimesig.DetectRuntime'ın ilk iki kademesinin
// ikizi), dil bilinmiyorsa sunucunun metrik kataloğundan tespiti
// (/runtime-signals profile.runtime). Her runtime'a özgü yüzey (JVM heap
// kartı, JMX, .NET paneli) bu aileye göre açılır.
import { useQuery } from '@tanstack/react-query';
import { useSearchParams } from 'react-router';
import { api } from '@/lib/api';
import { type ReadState, isUnread } from '@/lib/unreadParts';
import { useLastError } from '@/lib/useLastError';

export type RuntimeFamily = 'jvm' | 'dotnet' | 'go' | 'nodejs' | 'python';

/** SAF — dil / runtime adından aile; tanınmazsa null. */
export function familyFromResource(language?: string, runtimeName?: string): RuntimeFamily | null {
  switch ((language || '').trim().toLowerCase()) {
    case 'java': case 'kotlin': case 'scala': case 'jvm': return 'jvm';
    case 'dotnet': case 'csharp': case 'c#': case '.net': case 'fsharp': return 'dotnet';
    case 'go': case 'golang': return 'go';
    case 'nodejs': case 'javascript': case 'js': case 'typescript': return 'nodejs';
    case 'python': return 'python';
  }
  const rn = (runtimeName || '').toLowerCase();
  if (!rn) return null;
  if (rn.includes('.net') || rn.includes('dotnet') || rn.includes('coreclr')) return 'dotnet';
  if (rn.includes('java') || rn.includes('openjdk') || rn.includes('jdk') || rn.includes('jre')) return 'jvm';
  if (rn === 'go' || rn.startsWith('go1') || rn.includes('golang')) return 'go';
  if (rn.includes('node')) return 'nodejs';
  if (rn.includes('python')) return 'python';
  return null;
}

/** SAF — sunucu profil runtime'ı ('' = bilinmiyor) → aile. */
export function familyFromProfile(rt: string | undefined): RuntimeFamily | null {
  return rt === 'jvm' || rt === 'dotnet' || rt === 'go' || rt === 'nodejs' || rt === 'python' ? rt : null;
}

/** Follow-up 2026-11-21 — Topbar ?env= / ?cluster= kapsamı (URL kaynak-of-truth;
 *  tüm runtime yüzeyleri aynı anahtarı paylaşsın diye tek yerden). */
export function useRuntimeScope(): { env: string; cluster: string } {
  const [params] = useSearchParams();
  return { env: params.get('env') ?? '', cluster: params.get('cluster') ?? '' };
}

/** Runtime profili + sinyaller (sunucu 60 s önbellekli). Kapsam çözümü
 *  sunucuda: yanıtın scopeFilters'ı grafik sorgularına aynen eklenir. */
export function useRuntimeProfile(service: string, enabled = true) {
  const scope = useRuntimeScope();
  return useQuery({ ...runtimeProfileQuery(service, scope), enabled: !!service && enabled });
}

/** v0.10.2516 — profil sorgusunun anahtarı + çekicisi TEK yerden: Trace ›
 *  Metrics servis başına useQueries ile okur, önbelleği bu kancayla paylaşır. */
export function runtimeProfileQuery(service: string, scope: { env: string; cluster: string }) {
  return {
    queryKey: ['svc-runtime-signals', service, scope.env, scope.cluster] as const,
    queryFn: () => api.serviceRuntimeSignals(service, scope),
    staleTime: 60_000,
  };
}

/** Servisin runtime ailesi. Dil biliniyorsa profil isteği YOK. */
export function useRuntimeFamily(service: string): { family: RuntimeFamily | null; pending: boolean; language?: string; unread: ReadState | null } {
  const rtQ = useQuery({
    queryKey: ['svc-runtime', service],
    queryFn: () => api.serviceRuntime(service),
    enabled: !!service,
    staleTime: 300_000,
  });
  const fromRes = familyFromResource(rtQ.data?.language, rtQ.data?.runtimeName);
  const scope = useRuntimeScope();
  // Okunamayan sorgunun yeniden denenmesi "bekliyor" sayılmaz: çağıranın profil gözlemcisi
  // bu bite bağlıdır; her dönüşte kapanıp açılınca istekler durmuyordu.
  const rtError = useLastError(rtQ, service);
  const rtPending = rtQ.isPending && rtError === null;
  const needProfile = !!service && !rtPending && !fromRes;
  const profQ = useRuntimeProfile(service, needProfile);
  const profError = useLastError(profQ, `${service}|${scope.env}|${scope.cluster}`);
  const family = fromRes ?? familyFromProfile(profQ.data?.profile?.runtime);
  return {
    family, pending: rtPending || (needProfile && profQ.isPending && profError === null), language: rtQ.data?.language,
    // Dil okunamadıysa "runtime yok" denmez.
    unread: family ? null : [rtQ, profQ].find(isUnread) ?? null,
  };
}

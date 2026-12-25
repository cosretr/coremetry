import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { keys } from './keys';
import { LIVE_META } from '@/lib/autoRefresh';
import type { GoDuration } from '@/lib/utils';
import type { Service, ServiceMap, InfraMetricSeries, NeighborStat, ServiceRuntime, ServiceServers, TimeRange, Deploy, ServiceMetadata, OperationRoutesFor, OperationRoutesResult } from '@/lib/types';

// /api/services + related — the topology side of the app.
// `range` carries the time window so two pages with different
// ranges cache separately. Cached longer than problems (10 min
// stale) because the services list shifts on deploys, not
// minute-to-minute.

export function useServices(
  range: { from: number; to: number },
  opts?: { limit?: number; name?: string },
) {
  return useQuery<Service[]>({
    queryKey: keys.services.list(range, opts),
    queryFn: async ({ signal }) => (await api.services(range, opts?.limit, opts?.name, signal)) ?? [],
    staleTime: 60_000,
  });
}

// v0.10.865 (scale-audit) — useServiceNames(q?) SİLİNDİ: çağıranı yoktu ve q'suz
// çağrı tam kataloğu (200) 5 dk önbellekliyordu — yüklü tuzak. Picker'lar
// ServicePicker (sunucu aramalı) kullanır; ad tamamlama useNameCompletion'da.

export function useServiceMap(since: GoDuration, samples: number, diff?: string, topN = 0, win?: { from: number; to: number }) {
  // `diff` (e.g. "24h", "1h") asks the backend to also return a
  // baseline-vs-current topology delta. Empty string / undefined
  // means "current snapshot only". Encoded as part of the
  // queryKey so different diff windows don't collide in the
  // React Query cache.
  return useQuery<ServiceMap>({
    queryKey: keys.services.map(since, samples, diff, topN, win),
    queryFn: ({ signal }) => api.serviceMap(since, samples, diff, topN, signal, win), // v0.10.2585 — özel aralık mutlak
    // v0.10.1430 — kendi 30 s poll'u yerine global tik: anahtar `since`
    // (GoDuration) olduğu için pencere kaydırmasıyla değişmez; LIVE_META
    // etiketi tik'te invalidate ettirir (useAutoRefresh.ts). Tek saat.
    meta: LIVE_META,
    staleTime: 30_000,
  });
}

export function useServiceInfra(svc: string, since: GoDuration) {
  return useQuery<InfraMetricSeries[]>({
    queryKey: keys.services.infra(svc, since),
    queryFn: async () => (await api.serviceInfraMetrics(svc, since)) ?? [],
    enabled: !!svc,
    meta: LIVE_META, // v0.10.1430 — since anahtarlı; tik'te tazelenir
    staleTime: 30_000,
  });
}

// Servisin sunucuları ("Sunucu" sekmesi). Sayfa açılışında TEK küçük istek:
// göreli aralıkta `to` gönderilmez, tazeleme tik'i yeniden sormaz.
export function useServiceServers(svc: string, range: TimeRange) {
  const toNs = range.preset === 'custom' && range.toMs ? range.toMs * 1e6 : 0;
  return useQuery<ServiceServers>({
    queryKey: keys.services.servers(svc, toNs),
    queryFn: ({ signal }) => api.serviceServers(svc, toNs || undefined, signal),
    enabled: !!svc,
    staleTime: 60_000,
    retry: 1,
    // Aralık değişince sekme kaybolmasın; başka servisin cevabı taşınmaz.
    placeholderData: prev => (prev?.service === svc ? prev : undefined),
  });
}

export function useServiceRuntime(svc: string) {
  return useQuery<ServiceRuntime>({
    queryKey: keys.services.runtime(svc),
    queryFn: () => api.serviceRuntime(svc),
    enabled: !!svc,
    // Runtime fingerprint changes only on deploy. 5 min stale
    // matches the server cache; longer would mean a fresh
    // deploy takes a while to surface in the badge.
    staleTime: 5 * 60_000,
  });
}

// Batch variant — fetches every service's runtime in one
// request. Used by the /services listing to show a per-row
// badge without fanning out N requests.
export function useAllServiceRuntimes() {
  return useQuery<Record<string, ServiceRuntime>>({
    queryKey: ['services', 'runtimes', 'all'],
    queryFn: () => api.allServiceRuntimes(),
    staleTime: 5 * 60_000,
  });
}

// useServiceDeploys — distinct service.version timestamps in
// the time window, for the deploy-marker overlay on charts.
// 60s server cache so re-mounts don't hammer CH; 30s client
// stale so a fresh deploy surfaces within ~one chart refresh.
export function useServiceDeploys(svc: string, from: number, to: number) {
  return useQuery<Deploy[]>({
    queryKey: keys.deploys.forService(svc, from, to),
    queryFn: async () => (await api.serviceDeploys(svc, { from, to })) ?? [],
    enabled: !!svc && !!from && !!to,
    staleTime: 30_000,
  });
}

// useServiceRollouts7d — v0.9.360. The Details tab used to fetch the SAME
// rollouts endpoint three times per open: ServiceCharts (page window, deploy
// markers — removed with the Performance section in v0.10.2154, together
// with its page-window useServiceRollouts hook), DetailsPropsStrip (page
// window, private key) and
// DeployHistoryPanel (raw effect, 7-day window minted from Date.now() on
// every mount, so its ns-exact key never repeated). The strip and the panel
// now share THIS one 7-day read: one request, one React Query entry.
//
// The window is computed inside queryFn and SNAPPED to the 5-minute rollout
// grid, so the key needs no timestamps at all — staleTime is the freshness
// contract, and the server key (cacheBucket) collapses across viewers too.
// Side effect the low-severity finding asked for: the strip's Version chip
// now looks at 7 days, so it no longer vanishes at the default 30m range.
export function useServiceRollouts7d(svc: string) {
  return useQuery({
    queryKey: ['service-rollouts-7d', svc],
    queryFn: () => {
      const grid = 5 * 60_000;
      const toMs = Math.floor(Date.now() / grid) * grid;
      const to = toMs * 1e6;
      const from = to - 7 * 24 * 3600 * 1e9;
      return api.serviceRollouts(svc, { from, to });
    },
    enabled: !!svc,
    staleTime: 60_000,
  });
}

// useServiceOperationRoutes — v0.10.1023. Operatör bildirimi: "Operation
// kısmında POST GET neden detail gözükmüyor, sonra trace'e girince çıkıyor."
// Operations (Raw) tablosu çıplak fiil satırlarını bu yanıtın (fiil, rota)
// satırlarıyla değiştirir (pages/service/operationRoutes.ts). `forWin` =
// bundle'ın çekildiği (servis, pencere, env) — ızgara ancak birebir aynı
// pencereden eşleşir. Çağıran `enabled`'ı yalnız Raw kip + Operations sekmesi
// açık + ham satırlarda çıplak fiil var + env boş iken açar (fetch-on-open).
// staleTime 60 sn ≥ sunucu TTL'i (30 sn).
//
// placeholderData: undefined BİLİNÇLİ (inceleme R1): main.tsx küresel
// keepPreviousData koyuyor; anahtar değişince (aralık, zoom, servis) ya da
// sorgu kapalıyken `data` ÖNCEKİ anahtarın satırları olurdu ve tablo eski
// pencerenin / servisin rota satırlarını yeni bundle satırlarının yanına
// koyardı. Yanıt ayrıca istendiği üçlüyle damgalanır; kullanım yeri damgayı
// ve isPlaceholderData'yı da denetler (routeRowsForBundle).
export function useServiceOperationRoutes(forWin: OperationRoutesFor | null, enabled: boolean) {
  const svc = forWin?.svc ?? '';
  const range = { from: forWin?.from ?? 0, to: forWin?.to ?? 0 };
  const env = forWin?.env ?? '';
  return useQuery<OperationRoutesResult>({
    queryKey: keys.services.operationRoutes(svc, range, env),
    queryFn: async ({ signal }) => ({
      for: { svc, from: range.from, to: range.to, env },
      resp: await api.serviceOperationRoutes(svc, range, env, signal),
    }),
    enabled: enabled && !!forWin && !!svc && !env,
    staleTime: 60_000,
    placeholderData: undefined,
  });
}

// Service-catalog metadata — operator-curated owner / SRE team /
// runbook links, joined locally by the consumers. The endpoint is
// server-cached 60s; the matching client stale-time keeps repeat
// mounts within that window free.
export function useServicesMetadata() {
  return useQuery<Record<string, ServiceMetadata>>({
    queryKey: keys.services.metadata,
    queryFn: async () => (await api.servicesMetadata()) ?? {},
    staleTime: 60_000,
  });
}

// Inbound-callers backtrace — the Dynatrace-style consumer view on
// /service-backtrace. Keyed on (service, since/limit) so flipping
// the range preset caches per window.
export function useServiceBacktrace(
  svc: string,
  opts: { since?: string; from?: number; to?: number; limit?: number } = {},
) {
  return useQuery({
    queryKey: keys.services.backtrace(svc, opts),
    queryFn: () => api.serviceBacktrace(svc, opts),
    enabled: !!svc,
  });
}

// Cluster facet options (k8s / openshift cluster resource attr) —
// shared by the /services and /endpoints filter dropdowns. The
// response is cached server-side (60s) so flipping ranges quickly
// is free after the first hit.
export function useClusters(from: number, to: number) {
  return useQuery<string[]>({
    queryKey: ['clusters', from, to],
    queryFn: async ({ signal }) => (await api.clusters(from, to, signal))?.clusters ?? [],
    staleTime: 60_000,
  });
}

export function useServiceNeighbors(svc: string, since: GoDuration) {
  return useQuery({
    queryKey: keys.services.neighbors(svc, since),
    queryFn: () => api.serviceNeighbors(svc, since),
    enabled: !!svc,
    meta: LIVE_META, // v0.10.1430 — since anahtarlı; tik'te tazelenir
    staleTime: 60 * 60_000, // neighbours shift on deploys, not seconds
  });
}

// "Use this stat unless we've explicitly asked for a refresh" —
// some pages expose a refresh button that re-runs the query,
// matching the original `?refresh=1` behaviour. With React
// Query that's a `qc.invalidateQueries(...)` instead of a
// special URL param.
export type { NeighborStat };

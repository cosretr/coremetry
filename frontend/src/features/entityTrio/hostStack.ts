// hostStack — K8s dışı servis (Windows IIS / Windows servisi) için yığın ve
// özellik satırlarının saf çekirdeği. Fikstür bulgusu: örnekleri host.name ile
// anılan servis İlişkiler kartında "Cluster / Node / Workload bilinmiyor, 1 pod",
// Metrics › özelliklerde "Pods 1" gösteriyordu — o "pod" aslında host'tu.
//
// Host kimliği entity modelinden gelir (servis → host, /api/entity/neighbours);
// örnek / pod satırının adı (host_name kolonu) o kimlikle birebir karşılaştırılır,
// bulanık ad eşleştirmesi yok.

/** Örnek adlarından entity host'u OLMAYANLARIN sayısı (gerçek k8s pod'ları). */
export function k8sInstanceCount(instanceNames: readonly string[], hosts: readonly string[]): number {
  const hs = new Set(hosts);
  let n = 0;
  for (const name of instanceNames) if (!hs.has(name)) n++;
  return n;
}

export type HostStackMode = 'k8s' | 'host' | 'mixed';

/** Yığın kipi: host yoksa k8s; host var, k8s örneği yoksa host; ikisi → mixed. */
export function hostStackMode(instanceNames: readonly string[], hosts: readonly string[]): HostStackMode {
  if (hosts.length === 0) return 'k8s';
  return k8sInstanceCount(instanceNames, hosts) > 0 ? 'mixed' : 'host';
}

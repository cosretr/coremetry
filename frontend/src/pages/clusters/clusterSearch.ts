// clusterSearch — v0.10.928 (Y1). Genel görünümdeki cluster kartının
// hedef sorgu dizesi. Eskiden `openCluster` bunu `setParams` ile tık
// anında yazıyordu (kart bir `div onClick` idi, klavyeyle açılamıyordu);
// kart artık `CardLink` ve hedefi RENDER anında bilmek zorunda, yani
// mantık saf bir fonksiyona taşındı.
//
// v0.9.17 — önceki cluster'ın sekmesi/drawer kimlikleri yeni cluster'a
// taşınmaz (filtre çipleri görünür+temizlenebilir olduklarından deep-link
// niyetine dokunulmaz). Diğer her parametre (pencere, env…) korunur.
// Kapsama dilim 1: grup anahtarı / sayfa cluster'a bağlı (cvGroup = cid/…).
const STALE_ON_SWITCH = ['tab', 'section', 'pod', 'ns', 'nsq', 'cvGroup', 'cvPage'] as const;

/** v0.10.2691 — aramadan cluster detayının Namespace'ler görünümüne; `ns` ad ya da joker. */
export function clusterNamespaceHref(prev: URLSearchParams, cluster: string, ns: string): string {
  const next = new URLSearchParams(clusterSearch(prev, cluster));
  for (const k of ['q', 'service', 'deployment']) next.delete(k);
  next.set('section', 'namespaces');
  next.set('namespace', ns);
  return `/clusters?${next.toString()}`;
}

export function clusterSearch(prev: URLSearchParams, name: string): string {
  const next = new URLSearchParams(prev);
  next.set('cluster', name);
  for (const k of STALE_ON_SWITCH) next.delete(k);
  return `?${next.toString()}`;
}

// routeIdentity — sayfanın KONUSU (servis, pod, veritabanı…). AppShell rota sınırının
// anahtarı budur: konu değişince sayfa yeniden kurulur, böylece küresel keepPreviousData
// (main.tsx) bir servisin verisini başka servisin adresinde göstermez. Süzgeç, aralık,
// sekme ve sıralama konu DEĞİLDİR: onlar değişince sayfa ve eski veri yerinde kalır.
//
// /trace, /profile, /runbook* burada yok: kimlik değişimini kendi okumalarında temizliyorlar.
const SUBJECT_PARAMS: Record<string, readonly string[]> = {
  '/service': ['name|service'],
  '/service/backtrace': ['name'],
  '/endpoint': ['service', 'path'],
  '/pod': ['cluster', 'namespace', 'pod'],
  '/entity': ['id'],
  '/database': ['system', 'instance', 'name'],
  '/databases/statement': ['stmt'],
  '/messaging/topic': ['system', 'cluster', 'destination'],
  '/external/host': ['host'],
  '/external/group': ['group'],
  '/dashboard': ['id'],
};

/** SAF: yol + sorgu → rota sınırının anahtarı. */
export function routeIdentity(pathname: string, search: string): string {
  const keys = SUBJECT_PARAMS[pathname];
  if (!keys) return pathname;
  const sp = new URLSearchParams(search);
  const subject = keys.map(k => {
    const name = k.split('|').find(n => sp.get(n));
    return encodeURIComponent(name ? sp.get(name)! : '');
  });
  return `${pathname}?${subject.join('&')}`;
}

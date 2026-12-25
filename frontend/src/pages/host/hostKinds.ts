// hostKinds — /hosts "Tür" hücresi: SAF (operatör 2026-12-25: "Windows Jboss
// rhel ne işe o gözüksün"). Girdi yalnız BİLDİRİLEN değerdir (os.type,
// os.description, kube_node_info os_image, metrik ailesi, entity modeli);
// satırın ADINA bakılmaz. Çekirdek dizgisindeki ".el8" RHEL sayılmaz: CentOS,
// Rocky ve Oracle da aynı eki taşır.
import { t, type Lang } from '@/lib/i18n';
import type { HostAttention, HostKind } from '@/lib/types';

// Metnin BAŞINDA dağıtım adı arar: os-release "PRETTY_NAME", os_image ve
// Collector'ın "Redhat 8.9" yazımı. Sıra önemli (CoreOS, RHEL'den önce).
const DISTROS: readonly (readonly [RegExp, string])[] = [
  [/^centos/i, 'CentOS'],
  [/^rocky/i, 'Rocky Linux'],
  [/^alma/i, 'AlmaLinux'],
  [/^oracle/i, 'Oracle Linux'],
  [/^ubuntu/i, 'Ubuntu'],
  [/^debian/i, 'Debian'],
  [/^(suse|sles)/i, 'SUSE'],
  [/^opensuse/i, 'openSUSE'],
  [/^fedora coreos/i, 'Fedora CoreOS'],
  [/^fedora/i, 'Fedora'],
  [/^amazon/i, 'Amazon Linux'],
  [/^bottlerocket/i, 'Bottlerocket'],
  [/^alpine/i, 'Alpine'],
];

/** İşletim sisteminin kısa adı; bilinmiyorsa ''. */
export function osKind(osType: string | undefined, osText: string | undefined, lang: Lang): string {
  const type = (osType ?? '').trim().toLowerCase();
  const text = (osText ?? '').trim();
  if (type === 'windows' || /^(microsoft )?windows\b/i.test(text)) return t('hoststack.listKind.windows', lang);
  if (/^red ?hat\b/i.test(text)) return t(/coreos/i.test(text) ? 'hoststack.listKind.rhcos' : 'hoststack.listKind.rhel', lang);
  const distro = DISTROS.find(([re]) => re.test(text));
  if (distro) return distro[1];
  if (type === 'linux' || /^linux\b/i.test(text)) return t('hoststack.listKind.linux', lang);
  return (osType ?? '').trim();
}

export interface KindInput {
  attention?: HostAttention['kind'];
  kind?: HostKind;
  /** Satır bir Kubernetes node'u; osImage = kube_node_info os_image. */
  node?: { osImage?: string };
}

/** Satır bir pod: entity modelinde o adda pod var ya da metriği pod olduğunu bildirdi. */
export const isPod = (kind: HostKind | undefined): boolean =>
  (kind?.podMatches ?? 0) > 0 || kind?.podState === 'reported';

/** Satırın türleri, sabit sırada: Pod | Node, işletim sistemi, ara katman. Boş = bilinmiyor. */
export function rowKinds({ attention, kind, node }: KindInput, lang: Lang): string[] {
  const out: string[] = [];
  // Pod'un bildirdiği işletim sistemi node'un çekirdeğidir; node satırında durur.
  if (isPod(kind)) out.push(t('hoststack.listKind.pod', lang));
  else {
    if (node) out.push(t('hoststack.listKind.node', lang));
    // IIS ve Windows sayaçları yalnız Windows'ta vardır: kanıt metrik ailesi.
    const os = osKind(undefined, node?.osImage, lang) || osKind(kind?.osType, kind?.osText, lang)
      || (attention ? t('hoststack.listKind.windows', lang) : '');
    if (os) out.push(os);
  }
  if (attention === 'iis') out.push(t('hoststack.listKind.iis', lang));
  if (kind?.middleware?.includes('jboss')) out.push(t('hoststack.listKind.jboss', lang));
  return out;
}

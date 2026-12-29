// settings/tabIndex — Settings sekmelerinin YAPRAK dizini (v0.9.1272,
// Dynatrace-parite #3). Ayrı modül olmasının tek nedeni bundle:
// CommandPalette bu listeyi okur; Settings.tsx'ten okusaydı 23 sekme
// bileşeni palet chunk'ına sürüklenirdi. Settings.tsx TABS'ını BU
// dizinden türetir (tek kaynak); eşleme tamlığı settingsTabIndex
// vitest'inde kaynak-pin ile kilitli.
import { t, type Lang } from '@/lib/i18n';

/** label: kimlik adı (değişmez). alt: öteki dildeki adı; arama iki dilde de bulsun
 *  diye burada durur (tarayıcıda tek katalog yüklü olabilir). */
export interface SettingsTabRef { slug: string; label: string; alt?: string }

/** v0.10.2514 — admin olmayan rollerin de (salt-okunur) açabildiği sekmeler. */
export const SETTINGS_NON_ADMIN_SLUGS: ReadonlySet<string> = new Set(['business-codes', 'agents']);

export const SETTINGS_TAB_INDEX: SettingsTabRef[] = [
  { slug: 'smtp', label: 'SMTP' },
  { slug: 'channels', label: 'Notification channels', alt: 'Bildirim kanalları' },
  { slug: 'team-routing', label: 'Team routing', alt: 'Takım yönlendirme' },
  { slug: 'notify-policy', label: 'Bildirim politikası', alt: 'Notification policy' }, // v0.10.1533 (Problem standardı R5)
  { slug: 'api-tokens', label: 'API Tokens', alt: 'API anahtarları' },
  { slug: 'problem-engine', label: 'Problem motoru', alt: 'Problem engine' },
  { slug: 'maintenance', label: 'Maintenance windows', alt: 'Bakım pencereleri' },
  { slug: 'ai', label: 'CoSRE' },
  { slug: 'ai-sre', label: 'AI SRE' }, // v0.10.1286
  { slug: 'knowledge', label: 'Knowledge (RAG)', alt: 'Bilgi tabanı (RAG)' },
  { slug: 'tempo', label: 'Tempo backend', alt: 'Tempo backend’i' },
  { slug: 'metrics-backend', label: 'Metrik backend’i', alt: 'Metrics backend' },
  { slug: 'trace-facets', label: 'Trace facet’leri', alt: 'Trace facets' }, // v0.10.303
  { slug: 'business-codes', label: 'İş kodları sözlüğü', alt: 'Business code dictionary' }, // v0.10.2514 — viewer/editor salt-okunur görür
  { slug: 'external-links', label: 'Dış linkler', alt: 'External links' }, // v0.10.345
  { slug: 'clusters', label: 'Remote clusters', alt: 'Uzak cluster’lar' },
  { slug: 'agents', label: 'Agents', alt: 'Agent’lar' }, // OpAMP dilim 1d — viewer/editor listeyi salt-okunur görür
  { slug: 'argocd', label: 'Argo CD' }, // v0.10.974
  { slug: 'oracle', label: 'Oracle hata tablosu', alt: 'Oracle error table' }, // v0.10.580
  { slug: 'entities', label: 'K8s entity katmanı', alt: 'K8s entity layer' },
  { slug: 'elastic', label: 'Elasticsearch logs', alt: 'Elasticsearch logları' },
  { slug: 'kibana', label: 'Kibana link', alt: 'Kibana linki' },
  { slug: 'log-bridge', label: 'Log köprüsü', alt: 'Log bridge' },
  { slug: 'devops', label: 'Kod entegrasyonu', alt: 'Code integration' },
  { slug: 'mcp-servers', label: 'MCP sunucuları', alt: 'MCP servers' },
  { slug: 'ldap', label: 'LDAP / AD' },
  { slug: 'sso', label: 'SSO (OIDC)' },
  { slug: 'retention', label: 'Data retention', alt: 'Veri saklama' },
  { slug: 'anomaly', label: 'Anomaly promotion', alt: 'Anomali terfisi' },
  { slug: 'branding', label: 'Branding', alt: 'Marka' },
  { slug: 'roles', label: 'Custom roles', alt: 'Özel roller' },
  { slug: 'pipeline', label: 'Pipeline' },
  { slug: 'backup', label: 'Backup / Restore', alt: 'Yedekle / geri yükle' },
  { slug: 'danger', label: 'Danger zone', alt: 'Tehlikeli işlemler' },
];

/** Sekmenin arayüz dilindeki adı (menü, sayfa başlığı, arama); katalogda yoksa `label`. */
export function tabLabel(slug: string, lang: Lang): string {
  const key = `setNav.${slug}`;
  const s = t(key, lang);
  return s !== key ? s : SETTINGS_TAB_INDEX.find(tb => tb.slug === slug)?.label ?? slug;
}

/** Aramada eşleşecek adlar: slug + iki dildeki ad. */
export function tabSearchAliases(tb: SettingsTabRef): string[] {
  return tb.alt ? [tb.slug, tb.label, tb.alt] : [tb.slug, tb.label];
}

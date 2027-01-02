// lib/palette/pages — v0.10.1658 (etkileşim dilimi P2, plan §1.1). ⌘K sayfa
// kataloğu ve sonuç satırı tipi; components/CommandPalette.tsx'ten (v0.5.162 →
// v0.10.1653 gövdesi) AYNEN taşındı. Saf: bileşen importu yok.
import { SETTINGS_TAB_INDEX, tabSearchAliases } from '@/pages/settings/tabIndex';
import type { Action } from '@/lib/actions';
import type { LocalActionId } from './localActions';
import type { PaletteGroupId } from './groups';
import { incidentsNavVisible } from '@/lib/incidentsRetired';
import { uiT } from '@/lib/i18n'; // v0.10.1828

export type PaletteResult = {
  kind: 'page' | 'service' | 'trace' | 'action' | 'endpoint' | 'operation';
  // v0.10.1658 (P2) — grup başlığı ezmesi: kind'dan türeyen grubu taşımayan
  // satırlar (problem kimliği, kimlik araması, "tüm sonuçlar") için.
  group?: PaletteGroupId;
  label: string;
  // v0.9.1270 (B5#1) — sayfa adı sidebar'la TEK kaynaktan: navKey
  // varsa etiket t(navKey) ile çözülür (i18n + TR paritesi bedava);
  // aliases eski/alternatif adları aranabilir tutar (paletteScore).
  navKey?: string;
  aliases?: string[];
  // v0.9.1272 (#3/Q3) — admin-kapılı sayfalar palette rol-süzgeçli:
  // viewer'a gidemeyeceği Settings/System girişlerini önermek boş vaat.
  adminOnly?: boolean;
  hint?: string;
  // navigate target — set for page/service/trace; absent for actions
  // (selecting an action enters param-prompt mode, doesn't navigate).
  to?: string;
  // action payload — set when kind === 'action'.
  action?: Action;
  // v0.10.1665 (P3) — yerel eylem (sunucu durumu yazmaz; lib/palette/localActions).
  local?: LocalActionId;
  // wave 3 (lib/palette/navLayer) — gezinme katmanı eylemleri: zaman aralığı,
  // kısayol satırı (bilgi; seçim paleti kapatır), yazılan metinle CoSRE'ye sor.
  rangePreset?: string;
  shortcut?: boolean;
  askCosre?: string;
  // Son arama satırı: seçilince bu metin kutuya yazılır, palet açık kalır.
  searchText?: string;
  score?: number;
};

// v0.8.525 — güncel rotalara hizalandı. Önceki katalogda ölü hedefler
// vardı (Home /, Topology /topology, Errors /errors, Status /status —
// hepsi redirect/retired) ve tüm 'Admin · …' girişleri /admin/* idi;
// admin sayfaları v0.8.9'da /system/:tab altına taşındı. Eksik canlı
// sayfalar da eklendi (Inbox, Endpoints, Service Map, External, Hosts,
// Trace compare, Events, AI). Sidebar'dan gizli sayfalar (Monitors,
// Profiling, External, Hosts, Events) ⌘K'da BİLEREK kalır — keşif
// yüzeyi burasıdır.
export const PAGES: PaletteResult[] = [
  { kind: 'page', label: 'Right now',   navKey: 'nav.now', aliases: ['now', 'şu an', 'su an', 'home', 'broken'], get hint() { return uiT('ui.m.whatIsBrokenSinceWhenAnd'); }, to: '/now' },
  // Triage
  // v0.10.2486 dilim 2 — etiket nav.* (menüyle tek ad); eski adlar alias olarak aranabilir.
  { kind: 'page', label: 'Problems',    navKey: 'nav.inbox', aliases: ['inbox', 'problems', 'problemler', 'sorunlar'], get hint() { return uiT('ui.m.unifiedTriageQueue'); }, to: '/inbox' },
  { kind: 'page', label: 'Incidents',   navKey: 'nav.incidents', get hint() { return uiT('ui.m.manualIncidentLog'); }, to: '/incidents' },
  { kind: 'page', label: 'Errors',      navKey: 'nav.problems', aliases: ['exceptions', 'errors', 'hatalar'], get hint() { return uiT('ui.m.exceptionGroups'); }, to: '/problems' },
  // v0.10.2481 — Anomalies listesi Problems › Sinyaller sekmesi; "anomal…" araması da bulur.
  { kind: 'page', label: 'Signals',     navKey: 'inbox.tab.signals', aliases: ['anomalies', 'anomaliler', 'signals'], get hint() { return uiT('ui.m.problemsSignalsAnomaliesNotAttachedTo'); }, to: '/inbox?tab=signals' },
  // v0.10.201 — Inbox/Incidents/Problems/Anomalies'in navKey'siz KOPYA bloğu silindi
  // (⌘K aynı dört sayfayı iki kez listeliyordu, dedup yok); Deployment Report → Rollouts.
  // v0.10.984 (Rollouts v2 P2.3) — sayfa adı «Deployment/Rollouts»; "deployments" araması da bulur.
  { kind: 'page', label: 'Deploys', navKey: 'nav.rollouts', aliases: ['deploy', 'deploys', 'deployments', 'deployment report', 'rollout', 'rollouts', 'changes', 'değişiklikler'], get hint() { return uiT('ui.m.liveWorkloadRolloutsDeployStats'); }, to: '/rollouts' },
  // Services
  { kind: 'page', label: 'Services',    navKey: 'nav.services', get hint() { return uiT('ui.m.perServiceRedLatency'); }, to: '/services' },
  { kind: 'page', label: 'Endpoints',   navKey: 'nav.endpoints', get hint() { return uiT('ui.m.perRouteRed'); }, to: '/endpoints' },
  { kind: 'page', label: 'Topology',    navKey: 'nav.topology', aliases: ['service map', 'topology'], get hint() { return uiT('ui.m.topologyFlows'); }, to: '/service-map' },
  { kind: 'page', label: 'Databases',   navKey: 'nav.databases', get hint() { return uiT('ui.m.dbmStyleQueryCatalog'); }, to: '/databases' },
  { kind: 'page', label: 'Messaging',   navKey: 'nav.messaging', hint: 'Kafka / RabbitMQ / SQS', to: '/messaging' },
  { kind: 'page', label: 'External',    navKey: 'nav.external', get hint() { return uiT('ui.m.thirdPartyDependencies'); }, to: '/external' },
  { kind: 'page', label: 'Hosts',       navKey: 'nav.hosts', get hint() { return uiT('ui.m.infrastructureInventory'); }, to: '/hosts' },
  { kind: 'page', label: 'Install the Windows agent', navKey: 'agentGuide.title', aliases: ['agent', 'iis', 'windows', 'ajan', 'kurulum', 'install'], to: '/hosts/install' },
  // Signals
  { kind: 'page', label: 'Traces',      navKey: 'nav.traces', get hint() { return uiT('ui.m.searchRawTraces'); }, to: '/traces' },
  { kind: 'page', label: 'Metrics',     navKey: 'nav.metrics', get hint() { return uiT('ui.m.timeSeriesExplorer'); }, to: '/metrics' },
  { kind: 'page', label: 'Logs',        navKey: 'nav.logs', get hint() { return uiT('ui.m.elasticsearchLogs'); }, to: '/logs' },
  { kind: 'page', label: 'Profiling',   navKey: 'nav.profiling', get hint() { return uiT('ui.m.continuousProfiling'); }, to: '/profiling' },
  { kind: 'page', label: 'Trace compare', navKey: 'page.traceCompare', get hint() { return uiT('ui.m.diffTwoTraces'); }, to: '/trace/compare' },
  // Workspaces
  { kind: 'page', label: 'Explore',     navKey: 'nav.explore', get hint() { return uiT('ui.m.crossSignalAdHocQuery'); }, to: '/explore' },
  // v0.10.1335 — birleşik arama sayfası (GET /api/search).
  { kind: 'page', label: 'Search',      navKey: 'nav.search', aliases: ['search', 'arama', 'find'], get hint() { return uiT('ui.m.servicesEndpointsProblemsExceptionsTrace'); }, to: '/search' },
  { kind: 'page', label: 'Runbooks',    navKey: 'nav.runbooks', get hint() { return uiT('ui.m.operationalProcedures'); }, to: '/runbooks' },
  { kind: 'page', label: 'Dashboards',  navKey: 'nav.dashboards', get hint() { return uiT('ui.m.operatorCurated'); }, to: '/dashboards' },
  // Alerting
  { kind: 'page', label: 'Rules',       navKey: 'nav.alerts', aliases: ['alerts', 'alarmlar', 'alert rules'], get hint() { return uiT('ui.m.alertRulesNoisyReport'); }, to: '/alerts' },
  { kind: 'page', label: 'SLOs',        navKey: 'nav.slos', get hint() { return uiT('ui.m.serviceLevelObjectives'); }, to: '/slos' },
  { kind: 'page', label: 'Monitors',    navKey: 'nav.monitors', get hint() { return uiT('ui.m.syntheticProbes'); }, to: '/monitors' },
  { kind: 'page', label: 'Events',      navKey: 'nav.events', aliases: ['events', 'olaylar'], get hint() { return uiT('ui.m.deployConfigMarkers'); }, to: '/events' },
  // v0.9.952 (UX denetimi F1 / Ö17) — üç CANLI rota katalogda YOKTU:
  // /deploys, /clusters, /watchers. Son ikisi sidebar'da GÖRÜNÜR ama
  // palette'te aranamıyordu; klavyeyle gezinen operatör için "yok"
  // demekle aynı şey. (Üçüncüsü /deploys idi — v0.10.209'da sayfa
  // emekli edildi, rota /rollouts'a yönlendirir; ⌘K girdisi de gitti.)
  { kind: 'page', label: 'Clusters',    navKey: 'nav.clusters', get hint() { return uiT('ui.m.kubernetesOpenshiftInventory'); }, to: '/clusters' },
  { kind: 'page', label: 'Watchers',    navKey: 'nav.watchers', get hint() { return uiT('ui.m.logPatternWatchers'); }, to: '/watchers' },
  // System (v0.8.9 — /admin/* → /system/:tab)
  { kind: 'page', label: 'System · Overview', adminOnly: true,      get hint() { return uiT('ui.m.internalChCacheStats'); }, to: '/system/stats' },
  { kind: 'page', label: 'System · ClickHouse', adminOnly: true,    get hint() { return uiT('ui.m.chHealthMutations'); }, to: '/system/clickhouse' },
  { kind: 'page', label: 'System · Elasticsearch', adminOnly: true, get hint() { return uiT('ui.m.esBackendHealth'); }, to: '/system/elastic' },
  { kind: 'page', label: 'System · Cluster', adminOnly: true,       get hint() { return uiT('ui.m.clusterTopology'); }, to: '/system/cluster' },
  { kind: 'page', label: 'System · Cardinality', adminOnly: true,   get hint() { return uiT('ui.m.attributeCardinalityWatch'); }, to: '/system/cardinality' },
  { kind: 'page', label: 'System · Catalog', adminOnly: true,       get hint() { return uiT('ui.m.ownerRunbookOncallMetadata'); }, to: '/system/catalog' },
  { kind: 'page', label: 'System · Audit log', adminOnly: true,     get hint() { return uiT('ui.m.operatorActionHistory'); }, to: '/system/audit' },
  { kind: 'page', label: 'System · SQL', adminOnly: true,           get hint() { return uiT('ui.m.rawChQueryConsole'); }, to: '/system/sql' },
  { kind: 'page', label: 'System · Query', adminOnly: true,         get hint() { return uiT('ui.m.queryConsole'); }, to: '/system/query' },
  { kind: 'page', label: 'System · Status page', adminOnly: true,   get hint() { return uiT('ui.m.componentsSubscribers'); }, to: '/system/status-page' },
  { kind: 'page', label: 'AI observability', navKey: 'nav.ai', aliases: ['cosre', 'ai observability'], get hint() { return uiT('ui.m.cosreUsageCost'); }, to: '/ai' },
  // Meta
  { kind: 'page', label: 'Settings',    adminOnly: true, get hint() { return uiT('ui.m.aiSmtpRetentionTheme'); }, to: '/settings' },
  { kind: 'page', label: 'Users',       adminOnly: true, get hint() { return uiT('ui.m.roleTeamManagement'); }, to: '/users' },
  { kind: 'page', label: 'Public status',  get hint() { return uiT('ui.m.publicIncidentPage'); }, to: '/public-status' },
];

/** Rol süzgeçli + yerelleştirilmiş katalog (admin → + Settings sekmeleri). */
// v0.10.1828 — incidentsOn: Incidents emekliyken ⌘K "Incidents" sayfasını önermez.
export function localizePages(t: (key: string) => string, isAdmin: boolean, incidentsOn: boolean): PaletteResult[] {
  const base = PAGES
    .filter(pg => !pg.adminOnly || isAdmin)
    .filter(pg => !pg.to || incidentsNavVisible(pg.to, incidentsOn))
    .map(pg => (pg.navKey ? { ...pg, label: t(pg.navKey) } : pg));
  if (!isAdmin) return base;
  // v0.9.1272 (#3) — 23 Settings sekmesi aranabilir: "ayar ara…"
  // vaadi artık boş değil. Kaynak yaprak dizin (settings/tabIndex) —
  // bileşen import'u yok, bundle şişmez; alias = slug.
  const settings = SETTINGS_TAB_INDEX.map<PaletteResult>(tb => ({
    kind: 'page', label: `${t('user.settings')} · ${t(`setNav.${tb.slug}`)}`, aliases: tabSearchAliases(tb),
    hint: t('user.settings'), to: `/settings/${tb.slug}`, adminOnly: true,
  }));
  return [...base, ...settings];
}

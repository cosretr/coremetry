import { lazy, useEffect } from 'react';
import { Routes, Route, Navigate, useParams, useLocation } from 'react-router';
import { AuthProvider } from './components/AuthProvider';
import { ConfirmProvider } from './components/ui/ConfirmDialog';
import { ConfirmGate } from './components/coremetry/Confirm/ConfirmGate';
import { LoginSkyGate } from '@/components/coremetry/LoginSkyGate';
import { AppShell } from './components/AppShell';
import { ErrorBoundary } from './components/ErrorBoundary';
import { EntityViewGate } from './components/coremetry/EntityViewGate';
import { PerfMeter } from './components/perf/PerfMeter';
import { usePrefetchOnHover, prefetchRoute } from './lib/perf/routePrefetch';
import { INCIDENTS_RETIRED_HOME } from './lib/incidentsRetired'; // v0.10.1828
import { problemsRedirect } from './lib/problemsRedirect';
import { useDocumentLang } from './lib/i18n';
import { AnomaliesListRedirect } from './components/AnomaliesListRedirect'; // v0.10.2481

// All route components are code-split via React.lazy so the
// initial bundle stays small. The loader fallback is the
// existing Spinner — same UX as Next.js's automatic per-route
// chunking. Each `import('./pages/Foo')` becomes its own chunk
// in dist/assets/.
const Login             = lazy(() => import('./pages/Login'));
const Services          = lazy(() => import('./pages/Services'));
const Service           = lazy(() => import('./pages/Service'));
const ServiceBacktrace  = lazy(() => import('./pages/ServiceBacktrace'));
// v0.8.219 — /topology retired; /service-map is the single topology surface
// (it carries the focus deep-link via ?focus=). /topology redirects to it.
const ServiceMap        = lazy(() => import('./pages/ServiceMap'));
const Traces            = lazy(() => import('./pages/Traces'));
const Trace             = lazy(() => import('./pages/Trace'));
const TraceCompare      = lazy(() => import('./pages/TraceCompare'));
const Logs              = lazy(() => import('./pages/Logs'));
const Metrics           = lazy(() => import('./pages/Metrics'));
const Endpoints         = lazy(() => import('./pages/Endpoints'));
// v0.9.839 — full-page endpoint detail; the drawer + sparkline modal it
// replaces are gone. Old ?endpoint= / ?detail= deep links redirect here
// from /endpoints.
const EndpointDetail    = lazy(() => import('./pages/EndpointDetail'));
const Explore           = lazy(() => import('./pages/Explore'));
const Search            = lazy(() => import('./pages/Search')); // v0.10.1335 — birleşik arama
const Runbooks          = lazy(() => import('./pages/Runbooks'));
const Runbook           = lazy(() => import('./pages/Runbook'));
const RunbookExecution  = lazy(() => import('./pages/RunbookExecution'));
const Databases         = lazy(() => import('./pages/Databases'));
// v0.9.840 — full-page database detail; the inline row drawer it
// replaces is gone from /databases (it lives on for /messaging, which
// shares the table). Old ?row= deep links redirect here.
const DatabaseDetail    = lazy(() => import('./pages/DatabaseDetail'));
const External          = lazy(() => import('./pages/External'));
const ExternalGroupPaths = lazy(() => import('./pages/ExternalGroupPaths')); // v0.10.2689 — grubun ortak yol tablosu
const ExternalHostDetail = lazy(() => import('./pages/ExternalHostDetail')); // 2026-12-20 — dış host tam sayfası (çekmecenin yerine)
const Hosts             = lazy(() => import('./pages/Hosts'));
const AgentInstall      = lazy(() => import('./pages/AgentInstall'));
const Clusters          = lazy(() => import('./pages/Clusters'));
const Pod               = lazy(() => import('./pages/Pod'));
const EntityDetail      = lazy(() => import('./pages/EntityDetail')); // v0.10.135 — K8s entity (node/ns/workload) detay
const SlowQueries       = lazy(() => import('./pages/SlowQueries'));
const StatementDetail   = lazy(() => import('./pages/StatementDetail'));
const Messaging         = lazy(() => import('./pages/Messaging'));
// v0.10.575 — tek topic'in tam sayfa detayı. /messaging listesi ve onun
// satır çekmecesi AYNEN duruyor; bu rota çekmecedeki "Detay sayfası →"
// bağlantısından açılıyor (kimlik ?system=&cluster=&destination=).
const MessagingTopic    = lazy(() => import('./pages/MessagingTopic'));
const Dashboards        = lazy(() => import('./pages/Dashboards'));
const Dashboard         = lazy(() => import('./pages/Dashboard'));
const Events            = lazy(() => import('./pages/Events'));
// Problems page: assignable exception inbox at top, alert-rule
// firings beneath. /exceptions is kept as a silent redirect so
// older shared links don't 404. v0.10.2481 — /anomalies listesi Problems
// sayfasının Sinyaller sekmesi (/inbox?tab=signals); eski adres oraya yönlenir,
// detay sayfaları (/anomalies/:id, /anomalies/ml/:id) yerinde.
const Problems          = lazy(() => import('./features/anomalies'));
const AnomalyEventPage  = lazy(() => import('./features/anomalies/AnomalyEventPage'));
const MLReplayPage      = lazy(() => import('./components/coremetry/anomalies/MLReplayPage'));
const Rollouts          = lazy(() => import('./pages/Rollouts')); // v0.10.201 — Deployment Report → Rollouts
const Inbox             = lazy(() => import('./pages/Inbox'));
const Now               = lazy(() => import('./pages/Now'));
const Shift             = lazy(() => import('./pages/Shift'));
const Alerts            = lazy(() => import('./pages/Alerts'));
// v0.9.196 — dedicated surface for the imported ES watcher fleet
// (~300 in prod). The Alerts page keeps its Watcher chip; /watchers
// adds the summary list + per-watcher fire/notify/resolve history.
const Watchers          = lazy(() => import('./pages/Watchers'));
const Slos              = lazy(() => import('./pages/Slos'));
const Monitors          = lazy(() => import('./pages/Monitors'));
const Profiling         = lazy(() => import('./pages/Profiling'));
const AIObservability   = lazy(() => import('./pages/AIObservability'));
// v0.10.1125 — /cosre: bağımsız, kromsuz CoSRE sohbet sayfası (AppShell dalı: lib/cosrePage.ts).
const CoSRE             = lazy(() => import('./pages/CoSRE'));
// v0.10.1167 — paylaşılan sohbet, salt-okunur (kromlu normal sayfa).
const CoSREShared       = lazy(() => import('./pages/CoSREShared'));
// CoSRE Faz C2 — araştırma raporu (salt-okunur, yazdırılabilir; kromsuz kabuk dalı AppShell).
const SreReport         = lazy(() => import('./pages/sre/SreReport'));
const Profile           = lazy(() => import('./pages/Profile'));
const Settings          = lazy(() => import('./pages/Settings'));
const Users             = lazy(() => import('./pages/Users'));
const UserDetail        = lazy(() => import('./pages/settings/UserDetail')); // v0.10.1731
const PublicStatus      = lazy(() => import('./pages/PublicStatus'));
const PublicTrace       = lazy(() => import('./pages/PublicTrace'));
// v0.8.9 — the ten /admin/* pages are consolidated into one System area
// (lazy-loaded per-tab inside pages/System.tsx, not routed individually here).
const System            = lazy(() => import('./pages/System'));
// v0.10.919 — YALNIZ GELİŞTİRME: düğme ailesi kataloğu (/design). Kapı
// İÇE AKTARMA noktasında: `vite build` import.meta.env.DEV'i false yapar,
// üçlü null'a katlanır ve import('./pages/Design') ölü kod olur — parça
// ÜRETİLMEZ. Kapıyı sayfanın içine koymak yetmezdi (PerfMeter dersi: hook
// erken dönüşten önce koştuğu için üretimde kaldı). Sidebar / ⌘K /
// routePrefetch'e EKLENMEZ — prefetch girdisi parçayı üretime çekerdi.
const Design            = import.meta.env.DEV ? lazy(() => import('./pages/Design')) : null;

// Each lazy module's default export is the page component.
// React Router doesn't enforce any naming convention beyond
// "default export is a React component", so the convention is
// preserved verbatim from the Next.js app router structure —
// just the file paths changed.
// AdminRedirect bounces an old /admin/<slug> deep link to its new
// /system/<slug> home so nothing 404s after the v0.8.9 consolidation. The
// slug is 1:1 (clickhouse, stats, audit, status-page, …).
function AdminRedirect() {
  const { tab } = useParams<{ tab: string }>();
  return <Navigate to={`/system/${tab ?? 'stats'}`} replace />;
}

// v0.8.219 — /topology was retired in favour of /service-map. Redirect preserves
// the query string so /topology?focus=<svc> lands focused on the new surface.
function TopologyRedirect() {
  const loc = useLocation();
  return <Navigate to={`/service-map${loc.search}`} replace />;
}
// v0.10.1217 — emekli rotalar (/deploys, /exceptions, /errors) statik
// Navigate'le sorgu dizesini atıyordu; paylaşılan link filtresiz açılıyordu.
function QueryRedirect({ to }: { to: string }) {
  const loc = useLocation();
  return <Navigate to={`${to}${loc.search}`} replace />;
}
// 2026-12-31 — /problems?problem=<id> → /inbox?problem=<id> (lib/problemsRedirect).
function ProblemsRoute() {
  const to = problemsRedirect(useLocation().search);
  return to ? <Navigate to={to} replace /> : <Problems />;
}
// v0.10.201 — /deployment-report emekli: eski linkler (?since=&owner=&sre=)
// sorgu dizesiyle /rollouts'a iner (TopologyRedirect deseni; statik Navigate
// paylaşılan linki boş sayfaya düşürürdü).
function DeploymentReportRedirect() {
  // Eski paylaşılan linkin PENCERESİ korunur: ?since=<ns> → ?range=custom:<ms>-<ms>
  // (customRangeToken biçimi); owner/sre süzgeçlerinin karşılığı yok, ölü param taşınmaz.
  const loc = useLocation();
  const p = new URLSearchParams(loc.search);
  const since = Number(p.get('since'));
  for (const k of ['since', 'ownerTeam', 'sreTeam', 'owner', 'sre']) p.delete(k);
  if (Number.isFinite(since) && since > 0) p.set('range', `custom:${Math.floor(since / 1e6)}-${Date.now()}`);
  const q = p.toString();
  return <Navigate to={`/rollouts${q ? '?' + q : ''}`} replace />;
}

// v0.8.477 (perf dalga-2) — '/' açılışı: eski lazy Home chunk'ı 203
// bayt için 1 RTT'lik SERİ zincir ödetiyordu (entry → Home fetch →
// Navigate → Services chunk'ları). Statik redirect zinciri koparır;
// mount'ta Services chunk'ı idle'da ısıtılır ki yönlendirme anında
// koda çarpsın.
function HomeRedirect() {
  useEffect(() => { prefetchRoute('/services'); }, []);
  return <Navigate to="/services" replace />;
}

// <html lang> çizilen dili izler (Türkçe büyük harf, ekran okuyucu).
function DocumentLang() { useDocumentLang(); return null; }

export default function App() {
  // Intent-prefetch: warm a route's code-split chunk when the operator hovers
  // any internal link (one delegated listener; no nav markup touched). v0.8.6.
  usePrefetchOnHover();
  return (
    <ErrorBoundary>
    {/* ConfirmProvider (v0.9.1008, M6) — yıkıcı onay diyaloğunun TEK
        host'u. AuthProvider'ın DIŞINDA: /login ve public yüzeyler de
        aynı ağaçta ve bir gün onay isterlerse kırılmasınlar; provider
        kendisi hiçbir şey render etmiyor (yalnız bir context + açıkken
        bir Modal), yani bedeli sıfır.
        Faz 2 dilim 1 R3 — ConfirmGate (coremetry/Confirm) YANINDA: shadcn
        alert-dialog üstündeki halef; kapı Radix'siz, çizici ilk istekte
        tembel. Geçirilen sayfa coremetry useConfirm'ü, geçirilmemiş sayfa
        ui useConfirm'ü kullanır; son ui tüketicisi gidince eski kalkar. */}
    <ConfirmProvider>
    <ConfirmGate>
    <AuthProvider>
      <PerfMeter />
      <DocumentLang />
        <Routes>
          <Route element={<AppShell />}>
            <Route path="/"               element={<HomeRedirect />} />
            <Route path="/login"          element={<LoginSkyGate><Login /></LoginSkyGate>} />
            <Route path="/services"       element={<Services />} />
            {/* v0.10.2498 — /service, /endpoint, /pod: görünüm kapısı (kurulum anahtarı
                ui.entityView + tarayıcı tercihi). Anahtar kapalıyken kapı yalnız klasik
                sayfayı döndürür; yeni sayfa tembel parça (features/entityTrio). */}
            <Route path="/service"        element={<EntityViewGate kind="service"><Service /></EntityViewGate>} />
            <Route path="/service/backtrace" element={<ServiceBacktrace />} />
            <Route path="/service-map"    element={<ServiceMap />} />
            {/* v0.8.219 — /topology retired; redirect to the single /service-map
                surface, preserving ?focus= so deep-links land focused. */}
            <Route path="/topology"       element={<TopologyRedirect />} />
            <Route path="/traces"         element={<Traces />} />
            <Route path="/trace"          element={<Trace />} />
            <Route path="/trace/compare"  element={<TraceCompare />} />
            <Route path="/logs"           element={<Logs />} />
            <Route path="/metrics"        element={<Metrics />} />
            <Route path="/endpoints"      element={<Endpoints />} />
            <Route path="/endpoint"       element={<EntityViewGate kind="endpoint"><EndpointDetail /></EntityViewGate>} />
            <Route path="/explore"        element={<Explore />} />
            {/* v0.10.1335 — birleşik arama (GET /api/search); iskelet AppShell'deki Suspense'ten */}
            <Route path="/search"         element={<Search />} />
            <Route path="/runbooks"      element={<Runbooks />} />
            <Route path="/runbook"       element={<Runbook />} />
            <Route path="/runbook-exec"  element={<RunbookExecution />} />
            <Route path="/databases"      element={<Databases />} />
            <Route path="/database"       element={<DatabaseDetail />} />
            {/* v0.10.209 — /deploys emekli (Ö17 karar 11): filo geçmişi /rollouts */}
            <Route path="/deploys"        element={<QueryRedirect to="/rollouts" />} />
            <Route path="/databases/slow-queries" element={<SlowQueries />} />
            <Route path="/databases/statement" element={<StatementDetail />} />
            <Route path="/external"       element={<External />} />
            <Route path="/external/group" element={<ExternalGroupPaths />} />
            <Route path="/external/host"  element={<ExternalHostDetail />} />
            <Route path="/hosts"          element={<Hosts />} />
            <Route path="/hosts/install"  element={<AgentInstall />} />
            <Route path="/clusters"       element={<Clusters />} />
            <Route path="/pod"            element={<EntityViewGate kind="pod"><Pod /></EntityViewGate>} />
            <Route path="/entity"         element={<EntityDetail />} />
            <Route path="/messaging"      element={<Messaging />} />
            <Route path="/messaging/topic" element={<MessagingTopic />} />
            <Route path="/dashboards"     element={<Dashboards />} />
            <Route path="/dashboard"      element={<Dashboard />} />
            {/* Incidents emekli: liste ve arşiv detay sayfası silindi (Incidents ölü
                kod dilimi 2); eski yer imleri / bildirim linkleri Anomalies'e iner. */}
            <Route path="/incidents"      element={<Navigate to={INCIDENTS_RETIRED_HOME} replace />} />
            <Route path="/incident"       element={<Navigate to={INCIDENTS_RETIRED_HOME} replace />} />
            <Route path="/inbox"          element={<Inbox />} />
            <Route path="/now"            element={<Now />} />
            <Route path="/shift"          element={<Shift />} />
            <Route path="/problems"       element={<ProblemsRoute />} />
            <Route path="/anomalies"      element={<AnomaliesListRedirect />} />
            <Route path="/anomalies/ml/:id" element={<MLReplayPage />} />
            <Route path="/anomalies/:id"  element={<AnomalyEventPage />} />
            <Route path="/rollouts"          element={<Rollouts />} />
            <Route path="/deployment-report" element={<DeploymentReportRedirect />} />
            <Route path="/exceptions"     element={<QueryRedirect to="/problems" />} />
            <Route path="/alerts"         element={<Alerts />} />
            <Route path="/watchers"       element={<Watchers />} />
            <Route path="/slos"           element={<Slos />} />
            <Route path="/monitors"       element={<Monitors />} />
            <Route path="/events"         element={<Events />} />
            <Route path="/profiling"      element={<Profiling />} />
            <Route path="/ai"             element={<AIObservability />} />
            <Route path="/cosre"          element={<CoSRE />} />
            <Route path="/cosre/shared/:id" element={<CoSREShared />} />
            <Route path="/sre/report/:id" element={<SreReport />} />
            <Route path="/profile"        element={<Profile />} />
            {/* v0.8.13 — Settings decomposed into a /settings/:section area. */}
            <Route path="/settings"          element={<Navigate to="/settings/smtp" replace />} />
            <Route path="/settings/:section" element={<Settings />} />
            <Route path="/users"          element={<Users />} />
            <Route path="/users/:id"      element={<UserDetail />} />
            {/* v0.8.482 — /errors eski linkleri tek atlamada /problems'a iner
                (önceden 13 satırlık Spinner'lı redirect sayfası + ayrı chunk'tı;
                /status v457 emsali). */}
            <Route path="/errors"         element={<QueryRedirect to="/problems" />} />
            {/* v0.8.457 — eski /status yer imleri tek atlamada /system/stats'e
                iner (önceden Status.tsx → /admin/stats → AdminRedirect üç duraktı). */}
            <Route path="/status"         element={<Navigate to="/system/stats" replace />} />
            <Route path="/public-status"  element={<PublicStatus />} />
            <Route path="/public/trace"   element={<PublicTrace />} />
            {/* Consolidated System area (v0.8.9). Ten former /admin/*
                pages are now tabs inside <System>; old links redirect. */}
            <Route path="/system"      element={<Navigate to="/system/stats" replace />} />
            <Route path="/system/:tab" element={<System />} />
            <Route path="/admin/:tab"  element={<AdminRedirect />} />
            {/* Unknown path → bounce to Home so navigate() never
                hits a dead route. The AuthProvider gates whether
                the user actually sees Home or gets redirected to
                /login. */}
            {Design && <Route path="/design" element={<Design />} />}
            <Route path="*" element={<Navigate to="/" replace />} />
          </Route>
        </Routes>
    </AuthProvider>
    </ConfirmGate>
    </ConfirmProvider>
    </ErrorBoundary>
  );
}

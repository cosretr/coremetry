import { Fragment, useEffect, useMemo, useRef, useState } from 'react';
import { selectOnClick } from '@/lib/useTableNav';
import { stopRowClick } from '@/lib/a11y'; // v0.10.455 (dış denetim D3 dilim 3); v0.10.1414 satır linki
import { PriorityBadge } from '@/components/ui/PriorityBadge';
import { useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { Button, Chip, SearchField } from '@/components/ui';
import { HelpTip } from '@/components/coremetry/HelpTip'; // liste şablonu K29 — açıklama ⓘ
import { Link, useLocation, useNavigate, useSearchParams, Navigate } from 'react-router';
import { ProblemSourceBreakdownEntry } from '@/components/coremetry/problems/ProblemSourceBreakdown'; // v0.10.2478
import { anomalyEventHref } from '@/lib/anomalyHref';
import { useBackToList } from '@/lib/backToList'; // 2026-12-31 — tarayıcı Geri
import { useStripNotifySrc } from '@/lib/notifySrc';
import { Topbar } from '@/components/Topbar';
import { useInbox, useServicesMetadata, useProblemGraphSummary } from '@/lib/queries';
import { tsCompact, tsLong, fmtAgoNs, rowClickHandlers } from '@/lib/utils';
// v0.10.1084 — Exceptions listesiyle ortak başlık hücresi + satır metni (saf).
import { TriageTitleCell } from '@/features/anomalies/TriageTitleCell';
import { count as countText } from '@/lib/format/number';
import { inboxRowHeadline, inboxRowLabel, inboxKindLabel, inboxCountSentence, oldRowsSentence } from '@/lib/inboxRowText';
import { teamOptionsCI } from '@/lib/teamOptions';
import { parseSubjectLane } from '@/lib/problemSubject';
import { decodeCsvSet, encodeCsvSet, readInboxTeam, INBOX_TEAM_PARAM, INBOX_CAT_PARAM, INBOX_CAT_ALL, INBOX_CAT_LABEL, inboxMoreFiltersActive } from '@/lib/inboxUrl';
import { ListPage } from '@/components/coremetry/ListPage';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { FIELD_SURFACE } from '@/components/coremetry/Field/fieldSurface'; // v0.10.2143 — alan zemini (--field-bg)
import { cn } from 'cn';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableState, resolveInitialSort, type DataTableStateProps } from '@/components/ui/DataTable';
import { FacetMultiSelect } from '@/components/ui/FacetMultiSelect';
import { SavedViewsBar } from '@/components/SavedViewsBar';
import { ExportButton } from '@/components/coremetry/ExportButton';
// v0.10.1081 — triyaj çekmecesi (InboxTriageDrawer) KALDIRILDI: her satır tam
// sayfa detayına açılır; eski ?item= linkleri oraya yönlendirilir.
import {
  isInboxExcFamily, inboxRowOpen, inboxRowLink, inboxItemIdTarget, incidentBackState, readInboxDetail, withInboxDetail,
} from '@/lib/inboxHref';
// v0.9.837 (operator-reported) — "Alert rules" bölümü Exceptions
// sayfasından buraya taşındı: alert kuralları triage kuyruğunun
// parçası, exception kuyruğunun değil. Modül yolundan import (barrel
// değil): barrel AnomaliesPage'i de /inbox chunk'ına sürüklerdi.
import { AlertProblemHost } from '@/features/anomalies/ProblemsSection';
import { askAssignee } from '@/features/anomalies/askAssignee'; // v0.10.2125 (S5); K27 — Take it / yeniden ata satır ⋯ menüsünde
import { useAuth } from '@/components/AuthProvider';
import type { InboxItem, InboxKind } from '@/lib/types';
import { stripMarkdown } from '@/components/Markdown';
import { inboxItemWindow } from '@/lib/serviceHref';
import { spreadOf, spreadTitle, defaultFloorTitle, spreadOffFloorTitle } from '@/features/anomalies/spread'; // v0.10.949
import { isOracleGroup, isSyntheticOracleService, oracleInboxDetail } from '@/features/anomalies/oracleGroup'; // v0.10.1109
import { useBranding } from '@/lib/branding'; // v0.10.1109 — Oracle grubu görünen adı
import type { SubjectLane } from '@/lib/types';
import { ProblemVerdictPolicyBar } from '@/components/ProblemVerdictPolicyBar';
import { ProblemVerdictState } from '@/components/ProblemVerdictActions';
import { useVerdictRowContext, verdictInput } from '@/components/useVerdictRowContext'; // v0.10.1529 — satır Karar hücresi (D1); v0.10.1626 tek dizin
import type { NoiseReasonChoice } from '@/components/NoiseReasonButton'; // v0.10.1531 — toplu triyaj
import {
  stdSourceChip, stdSourceName, stdSamplingNote, stdSinceLine, stdDurationLine, prioReasonView, chronicLabel, stdContextView,
} from '@/lib/problemStandardView'; // v0.10.1529 — Problem standardı R2; v0.10.2299 EN anahtardan
import { OrigLang } from '@/features/anomalies/OrigLang'; // v0.10.2299 — çizilemeyen sunucu metni (EN)
import { problemTitle, problemSummary } from '@/features/anomalies/problemTitle'; // v0.10.2487 — liste + detay tek çift
import { ProblemTitleText } from '@/features/anomalies/ProblemTitleText';
import { verdictOf, countNoise, filterByVerdictView, parseVerdictView, inboxVerdictSubject, type VerdictView } from '@/lib/problemVerdict';
import { rowPassesKindFacet } from '@/lib/inboxBuckets'; // v0.10.1803 — Oracle P1 problem kovasında
import { useUrlParams } from '@/lib/urlSchema';
import { INBOX_TAB_SPEC, resolveInboxTab, type InboxTab } from '@/lib/inboxTabs'; // v0.10.2481 — Problemler / Sinyaller
import { InboxTabStrip, SignalsTab } from './inbox/InboxTabs';
import { ProblemSignalsRow, useRowExpand } from './inbox/ProblemSignals'; // v0.10.2481
import { InboxRowMenu } from '@/components/coremetry/problems/InboxRowMenu'; // liste şablonu K27
import { inboxRowActions, inboxRowServiceHref } from '@/components/coremetry/problems/inboxRowActions';
import { InboxBulkBar } from '@/components/coremetry/problems/InboxBulkBar'; // liste şablonu K24

// v0.10.2170 (Problems S10) — süzgeç sözlükleri/varsayılanları ve kolonlar +
// satır hücreleri kendi dosyalarında (davranış değişmez).
import {
  PRIO_ALL, PRIO_DEFAULT, SORT_DEFAULT, INBOX_SORT_IDS, KIND_ALL, KIND_DEFAULT, KIND_ALL_RETIRED, KIND_DEFAULT_RETIRED, KIND_DEFAULT_ENGINE,
  KIND_LABEL, KIND_LABEL_KEY, SUBJECT_LANES, SUBJECT_LABEL, SUBJECT_TITLE, STATUS_PIVOTS, STATUS_LABEL, INBOX_STATUS_CODEC, DEFAULT_MIN_OCC, type InboxStatus,
} from './inbox/inboxFilters';
import { inboxCols, capSortLabel, occLine } from './inbox/inboxColumns';
import { t as tl, tf, useLang, useT, uiT } from '@/lib/i18n'; // v0.10.2283 — Türkçe metinler lib/i18n inbox.* (TR aynı)
import { uiRich } from '@/lib/i18nRich';
import { StdOriginLine } from '@/features/anomalies/StdOriginLine';
import { TeamCell, AssigneePill, RowChips, DetailLine, GraphRowSub, GraphFrequentChip, GraphClusterMembers, ImpactCell, ConfidenceCell, EvidenceCell, ClosedWhen } from './inbox/InboxCells';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';


// exception ailesi — httperror satırları da exception payload'u taşır
// (aynı store, aynı fingerprint yolu); drawer/drill-in/toplu-ack ortak.
// v0.10.784 — exception-ailesi yüklemi ve "kaynağa git" adresleri
// lib/inboxHref'te (servis dikkat şeridiyle tek kaynak).
const isExcFamily = isInboxExcFamily;


// /inbox — unified triage view (v0.5.211). Merges Problems +
// Exception groups + Anomaly events server-side with a normalised
// P1/P2/P3 priority blend so operators get "everything needing a
// human" in one place instead of tab-hopping between three pages.
//
// A row click opens an in-place triage drawer (v0.8.292, Option B
// slice 3): root-cause ribbon + inline ack/assign/mute, without
// leaving /inbox. The drawer keeps an "Open source →" deep-link
// escape hatch to the per-source workspaces, which still exist.
// v0.10.1032 — bugün çekmece yalnız incident satırları ve eski ?item=
// linkleri için; exception / alarm kuralı / anomali satırı TAM SAYFA detay
// açar (karar lib/inboxHref inboxRowOpen'da, aşağıdaki openRow notu).
// v0.10.1081 — çekmece TAMAMEN kalktı: incident satırı da tam sayfaya
// (/incident?id=) gider; eski ?item= linki tam sayfaya yönlendirilir.


// v0.10.2481 (operatör: "yapalım, sade ve güzel") — Problems, Incidents ve
// Anomalies TEK sayfa, iki sekme: Problemler (varsayılan; bugünkü liste,
// aşağıdaki ProblemsTab) · Sinyaller (?tab=signals; eski /anomalies listesi).
// Yalnız etkin sekme mount edilir (pages/inbox/InboxTabs).
export default function InboxPage() {
  const [{ tab: rawTab }] = useUrlParams(INBOX_TAB_SPEC);
  const [sp] = useSearchParams();
  const tab = resolveInboxTab(rawTab);
  const strip = <InboxTabStrip tab={tab} />;
  // v0.10.2482 — ?problem= / ?anomaly= detayı iki sekmeden de açılır (detay
  // sahibi ProblemsTab); kapanınca param düşer, ?tab=signals Sinyaller'e döner.
  const detail = readInboxDetail(sp) != null;
  return tab === 'signals' && !detail ? <SignalsTab strip={strip} /> : <ProblemsTab tab={tab} />;
}

function ProblemsTab({ tab }: { tab: InboxTab }) {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const navigate = useNavigate();
  // v0.10.1827 — tür sözlüğü + varsayılan Incidents ana anahtarına bağlı
  // (kabuk bayrağı user.features.incidents; yoksa emekli).
  const { user } = useAuth();
  const lang = useLang();
  const incidentsOn = user?.features?.incidents === true;
  const kindAll = incidentsOn ? KIND_ALL : KIND_ALL_RETIRED;
  const kindDefault = user?.features?.problemEngine === true ? KIND_DEFAULT_ENGINE
    : incidentsOn ? KIND_DEFAULT : KIND_DEFAULT_RETIRED;
  const location = useLocation();
  const [searchParams, setSearchParams] = useSearchParams();
  useStripNotifySrc(); // bildirim bağlantısı /problems'ten buraya yönlenir; ?src=notify ölçümden sonra silinir
  // Arama kutusunun ref'i. `/` artık ListPage'in arama yuvasından (data-shortcut-search) gelir;
  // useDataTable'a ref verilmez (C3: tek sahip). Detay açıkken kuyruk gizli: GlobalShortcuts
  // görünmeyen kutuyu atlar, yani eski "detayda searchRef yok" kuralı aynen sağlanır.
  const searchInputRef = useRef<HTMLInputElement>(null);

  // URL = source of truth (v0.8.291, Option B Slice 2). Every facet/filter is
  // derived straight from the query string — no useState mirror, so the
  // one-way-read bug class (v0.8.256/265/267) can't exist here, and Copy link
  // reproduces the exact triage view. Defaults (P1+P2, all kinds) are the codec
  // fallback for an absent param, so a bare /inbox lands on the intended view.
  // v0.9.254 — 'ignored' pivotu eklendi. Susturulmuş exception grupları
  // BAŞKA hiçbir pivotta görünmüyordu (store varsayılanı da 'all' da onları
  // eliyor), ve bunları geri açan tek yüzey /problems'ın Ignored sekmesiydi.
  // O sayfa kalkarsa susturma kalıcı ve geri alınamaz hale gelirdi.
  // v0.10.2476 — 'closed' (Kapanan); codec inboxFilters INBOX_STATUS_CODEC.
  const statusFilter: InboxStatus = INBOX_STATUS_CODEC.decode(searchParams.get('status'));
  const closedView = statusFilter === 'closed';
  const chronicView = statusFilter === 'chronic'; // Kronik satırların hepsi P3; öncelik süzgeci burada yok
  const rawPrio = searchParams.get('prio');
  const rawKind = searchParams.get('kind');
  const rawCat = searchParams.get(INBOX_CAT_PARAM); // v0.10.706
  const catSet = useMemo(() => new Set(decodeCsvSet(rawCat, INBOX_CAT_ALL, INBOX_CAT_ALL)), [rawCat]);
  const prioSet = useMemo(() => new Set(chronicView ? PRIO_ALL : decodeCsvSet(rawPrio, PRIO_ALL, PRIO_DEFAULT)), [rawPrio, chronicView]);
  const kindSet = useMemo(
    () => new Set(decodeCsvSet(rawKind, kindAll, kindDefault) as InboxKind[]),
    [rawKind, kindAll, kindDefault]);
  const serviceFilter = searchParams.get('service') ?? '';
  // v0.9.251 — the search box drives `q` (service + title + source),
  // not `service`. `service` is still read so an older shared link
  // keeps narrowing exactly as it did; the two AND together
  // server-side.
  const searchFilter = searchParams.get('q') ?? '';
  // v0.9.252 — bulk triage selection. Deliberately NOT in the URL: a
  // shared link should reproduce the VIEW, not a half-finished
  // multi-select someone else is about to act on. Named `picked` to
  // stay clear of `selected`, which is the DRAWER's row (?item=).
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [bulkBusy, setBulkBusy] = useState(false);
  const [bulkNote, setBulkNote] = useState<string | null>(null);
  const qc = useQueryClient();
  const ownerFilter = searchParams.get('owner') ?? '';
  const sreFilter = searchParams.get('sre') ?? '';
  // v0.9.1246 (operatör: "takımımın exception'ları dediğinde o takım
  // filtreli exceptions açabilir") — TEK EKSENLİ takım süzgeci: takım
  // owner VEYA SRE olarak geçiyorsa satır kalır. owner/sre açılırlarından
  // FARKLI ve bilerek: onlar iki ayrı eksen (AND), bu birleşim.
  //
  // Kendi açılır menüsü YOK — kaynağı sohbetin derin linki ve paylaşılan
  // URL. Karşılığında GÖRÜNÜR bir çip basıyoruz (× ile temizlenir): bir
  // filtre görünmezse operatör eksik listeyi "sistem boş" diye okur.
  const teamFilter = readInboxTeam(searchParams);
  // v0.9.320 — occurrence floor, same semantics and same default as
  // /problems (v0.9.315) so the two surfaces can't disagree about what
  // counts as noise. URL-borne like every other facet here, so a saved view
  // and a shared link carry the threshold too.
  //
  // NOT silent: the strip below states the floor, says how many rows it hid
  // (the server counts them AFTER every other narrow, so the number is the
  // honest one), and "show all" is a single click. A rare exception that
  // fired once can still be the important one.
  // v0.9.417 (operatör kararı 2026-07-30, eski "1-2-3'lük grupları
  // gösterme" direktifini geri alır): varsayılan taban 0 — az sayıda
  // occurrence'lı gruplar da GÖRÜNÜR; öncelik formülü onları zaten
  // P3'e koyar ve priority-sıralı liste dibe iter. ?minOcc= isteyen
  // için aynen duruyor.
  // v0.10.740 (operatör: "1 tane geldiyse dahil etme") — varsayılan taban 2
  // (sunucu inboxDefaultMinOcc ile aynı): tek oluşumlu grup varsayılanda
  // yok, 2-3'lükler görünür. "show all" 0'ı URL'e YAZAR (silinirse
  // varsayılan geri gelir); paylaşılan link gördüğünü taşır.
  // v0.10.949 (operatör 2026-09-26: "tek servisten gelen 5'ten küçük
  // exception'ları göstermeyebiliriz") — varsayılan taban 5; aynı exception
  // aynı anda ≥2 serviste görülüyorsa 5'in altında da görünür. VARSAYILAN
  // KİP = URL'de param YOK: o hâlde istek tabanı göndermez, sunucu etkin
  // tabanı (min(5, P1 eşiği)) ve istisnayı kendisi uygular. Açık ?minOcc=N
  // (eski ?minOcc=5 linki ve 0 = hepsi dahil) istisnasız, bugünkü gibi.
  const floorDefault = searchParams.get('minOcc') === null;
  const minOcc = (() => {
    const raw = searchParams.get('minOcc');
    if (raw === null) return DEFAULT_MIN_OCC;
    const n = Number(raw);
    return Number.isFinite(n) && n >= 0 ? n : DEFAULT_MIN_OCC;
  })();
  const setMinOcc = (v: number) => setSearchParams(prev => {
    const next = new URLSearchParams(prev);
    if (v === DEFAULT_MIN_OCC) next.delete('minOcc'); else next.set('minOcc', String(v));
    return next;
  }, { replace: true });
  // v0.9.525 (operatör: "son 1 gün veya 2 saat seçebilmek isterim") —
  // İLK GÖRÜLME penceresi, URL'de ?since=. Sabit basamaklar (2h/24h/7d/
  // boş=hepsi): sunucu cache anahtarına girdiği için kardinalite sınırlı
  // olmalı (v0.8.270). SON görülme bilerek değil — 35 gündür yanan bir P1
  // "son 2 saat"te de görünürdü ve filtre hiçbir şeyi elemezdi; bu filtre
  // "bu pencerede ORTAYA ÇIKANLAR" sorusunu cevaplıyor.
  // v0.9.954 (UX denetimi F5 / Ö13) — en dar basamak 2h'ten 30m'e indi.
  // Inbox "ne oldu?"nun doğal girişi ama "şu 20 dakikada ortaya
  // çıkanlar" KURULAMIYORDU: bir olayın hemen ardından bakan operatör
  // en dar seçenekte bile 2 saatlik gürültüyü birlikte alıyordu.
  //
  // TAM CUSTOM PENCERE HÂLÂ YOK ve bu bilinçli — değer sunucu cache
  // anahtarına giriyor, serbest pencere kardinaliteyi patlatırdı
  // (v0.8.270). Sabit basamak sayısı 3'ten 5'e çıktı, sözleşme aynı.
  // Küme sunucunun normalizeInboxSince'iyle BİREBİR olmak zorunda:
  // burada var olup orada olmayan bir değer sessizce "hepsi" gibi
  // davranırdı.
  const SINCE_OPTS = [
    { v: '',    label: uiT('ui.m.firstSeenAny') },
    { v: '30m', label: uiT('ui.m.last30m') },
    { v: '1h',  label: uiT('ui.m.last1h') },
    { v: '2h',  label: uiT('ui.m.last2h') },
    { v: '24h', label: uiT('ui.m.last24h') },
    { v: '7d',  label: uiT('ui.m.last7d') },
  ] as const;
  const sinceFilter = (() => {
    const raw = searchParams.get('since') ?? '';
    return SINCE_OPTS.some(o => o.v === raw) ? raw : '';
  })();
  // v0.9.1342 — özne şeridi. Kapalı sözlük + varsayılan 'service':
  // sunucunun normalizeInboxSubject'iyle BİREBİR aynı sözleşme, yoksa
  // elle düzenlenmiş bir link burada bir şerit, orada başkasını açardı.
  const subjectLane: SubjectLane = parseSubjectLane(searchParams.get('subject'));
  // Dar ekranda katlanan süzgeçlerden varsayılan DIŞI olanların sayısı ("Filtreler (2 etkin)").
  const differs = (sel: ReadonlySet<string>, def: readonly string[]) => sel.size !== def.length || def.some(x => !sel.has(x));
  const pivotsActive = [
    statusFilter !== INBOX_STATUS_CODEC.decode(null), teamFilter, differs(prioSet, PRIO_DEFAULT),
    subjectLane === 'service' && differs(kindSet, kindDefault), serviceFilter,
  ].filter(Boolean).length;
  const showOldRows = searchParams.get('old') === '1';
  const setSubjectLane = (s: SubjectLane) =>
    setParam('subject', s === 'service' ? null : s);

  // v0.10.1081 — ?item=<inboxId> artık çekmece AÇMAZ (çekmece kalktı); eski
  // link (bildirim, kayıtlı görünüm, sohbet) aşağıdaki efektte satırın tam
  // sayfasına YÖNLENDİRİLİR (replace — geri tuşu yönlendirmeye takılmaz).
  const legacyItem = searchParams.get('item');
  // v0.9.837 — ?problem=<id> tam-sayfa host'u, /problems'takinin aynısı.
  // Alert-rules bölümünün satır tıkı bu parametreyi yazar, yani detay
  // AYNI sayfada açılır; liste + bölüm MOUNTED kalır (display:none) ki
  // facet/seçim state'i "← Problems"te yerinde dursun.
  // v0.10.1032 — ikinci tam sayfa: ?anomaly=<id> (AnomalyEventHost), aynı
  // desen. İkisi KARŞILIKLI DIŞLAYICI (lib/inboxHref readInboxDetail /
  // withInboxDetail): elle ikisi birden yazılmışsa problem okunur, biri
  // açılınca öteki silinir — iki tam sayfa üst üste çizilmez.
  const openDetailParam = readInboxDetail(searchParams);
  const problemParam = openDetailParam?.param === 'problem' ? openDetailParam.id : null;
  const anomalyParam = openDetailParam?.param === 'anomaly' ? openDetailParam.id : null;
  const isAdmin = user?.role === 'admin' || user?.role === 'editor';

  // Single URL writer — replace:true + copy prev so foreign params (a future
  // ?problem= drawer, range, etc.) survive. Empty/null deletes the key.
  const setParam = (k: string, v: string | null) => {
    setSearchParams(prev => {
      const p = new URLSearchParams(prev);
      if (v === null || v === '') p.delete(k); else p.set(k, v);
      return p;
    }, { replace: true });
  };
  const setStatusFilter = (s: InboxStatus) => setParam('status', INBOX_STATUS_CODEC.encode(s) || null);
  // v0.10.1015 — öğretme görünümü: ?verdict=noise yalnız "problem değil"
  // işaretli satırları gösterir; parametresiz (varsayılan) onları GİZLER.
  const verdictView = parseVerdictView(searchParams.get('verdict'));
  const setVerdictView = (v: VerdictView) => setParam('verdict', v === 'triage' ? null : v);
  // Multi-select toggles keep the min-1 invariant (can't deselect everything),
  // then serialise the set back to the URL (default selection → param removed).
  const togglePrio = (p: string) => {
    const next = new Set(prioSet);
    if (next.has(p)) { if (next.size === 1) return; next.delete(p); } else next.add(p);
    setParam('prio', encodeCsvSet(next, PRIO_ALL, PRIO_DEFAULT));
  };
  const toggleKind = (k: InboxKind) => {
    const next = new Set(kindSet);
    if (next.has(k)) { if (next.size === 1) return; next.delete(k); } else next.add(k);
    setParam('kind', encodeCsvSet(next, kindAll, kindDefault));
  };
  // v0.9.356 — "sadece" (1 tıkla izole; lejantların isolate jestiyle aynı)
  // ve grup başına "tümü". Solo, toggle'ın aksine tek değere İNER; tümü,
  // grubun tamamını seçer. İkisi de URL'e aynı codec'le yazar.
  const soloPrio = (p: string) => setParam('prio', encodeCsvSet(new Set([p]), PRIO_ALL, PRIO_DEFAULT));
  const allPrio = () => setParam('prio', encodeCsvSet(new Set(PRIO_ALL), PRIO_ALL, PRIO_DEFAULT));
  const soloKind = (k: InboxKind) => setParam('kind', encodeCsvSet(new Set([k]), kindAll, kindDefault));
  const allKind = () => setParam('kind', encodeCsvSet(new Set(kindAll), kindAll, kindDefault));
  // v0.10.706 — kategori çipi; varsayılan tümü (param silinir).
  const toggleCat = (c: string) => {
    const next = new Set(catSet);
    if (next.has(c)) { if (next.size === 1) return; next.delete(c); } else next.add(c);
    setParam(INBOX_CAT_PARAM, encodeCsvSet(next, INBOX_CAT_ALL, INBOX_CAT_ALL));
  };
  const soloCat = (c: string) => setParam(INBOX_CAT_PARAM, encodeCsvSet(new Set([c]), INBOX_CAT_ALL, INBOX_CAT_ALL));
  const allCat = () => setParam(INBOX_CAT_PARAM, null);
  const setServiceFilter = (v: string) => setParam('service', v || null);
  const setSearchFilter = (v: string) => setParam('q', v || null);
  const setOwnerFilter = (v: string) => setParam('owner', v || null);
  const setSreFilter = (v: string) => setParam('sre', v || null);
  // v0.9.1246 — param ADI tek yerden (INBOX_TEAM_PARAM): okuyan taraf
  // (readInboxTeam) ile yazan taraf aynı sabiti kullanmalı, yoksa çipin
  // × düğmesi filtreyi TEMİZLEMEZ ve operatör "kaldıramıyorum" der.
  const setTeamFilter = (v: string) => setParam(INBOX_TEAM_PARAM, v || null);
  // v0.9.341 — an EXCEPTION row opens its full detail page, not the drawer.
  //
  // Operator: "Eskiden occurrences görürdüm, şimdi göremiyorum exception'a
  // tıkladığımda. Ayrı sayfa açılıyordu, hatta onu istiyorum."
  //
  // This is a rejected pattern coming back by the side door. A drawer for
  // exception detail was tried in v0.9.508 and REVERTED in v0.9.510: the
  // standing decision is that exception detail is a FULL PAGE in the classic
  // v0.9.425 layout. The merged triage queue (v0.9.323) then routed every
  // row — exceptions included — through the in-place drawer, which shows a
  // count and three buttons. The occurrences-over-time chart, the stack trace
  // and the sample traces all live on the page, so clicking the row lost
  // exactly what the operator opens an exception to see.
  //
  // Other kinds keep the drawer: it exists so a Problem or an anomaly can be
  // acked without leaving the queue (v0.8.292), and neither has a richer
  // destination that the drawer is hiding.
  //
  // v0.10.1032 — the last sentence above STOPPED BEING TRUE and this is the
  // correction. Operator (prod): "Anomali ve alert rule'lara girdiğimde drawer
  // çıkıyor. Exception gibi detay gözükmüyor."
  //   • Alert-rule problems got a full page in v0.9.837 (AlertProblemHost →
  //     AlertProblemDetail: root cause, metric, offenders, timeline, blast
  //     radius, correlated signals, log evidence, notifications, runbook),
  //     hosted RIGHT HERE via ?problem=. The row click kept opening the 560px
  //     drawer, i.e. it hid an existing richer destination behind a title, a
  //     ribbon and three buttons — exactly the v0.9.341 exception story again.
  //   • Anomaly events had no page at all; now they do (AnomalyEventHost,
  //     ?anomaly=, same in-place pattern).
  // So both kinds open their full page in place, like exceptions do. This
  // supersedes the v0.8.292 / v0.9.341 "drawer for non-exception kinds" call
  // for these two kinds. Nothing the drawer could do is lost: Assign… and
  // "Gerçek problem / Problem değil" are on the alert page (Acknowledge was
  // already there), Mute… and the verdict on the anomaly page.
  // Incident rows and old ?item= links keep the drawer (out of scope).
  // The decision itself is a pure, table-tested helper (lib/inboxHref
  // inboxRowOpen); click and keyboard Enter/o both call openRow.
  //
  // v0.10.1081 (operatör: "Drawer çıkmasın, problem sayfasında direkt
  // içeriğine girebileyim, Exceptions sayfası gibi.") — the "incident rows
  // keep the drawer" exception above is GONE and so is the drawer: an incident
  // row navigates to its full page (/incident?id=, readable top since this
  // release), carrying the queue URL so its back link returns here. Bulk
  // checkboxes and keyboard j/k + Enter are unchanged.
  // Tam sayfa detaydan dönüş (2026-12-31): listeden açıldıysa bir adım geri
  // (lib/backToList), yoksa parametre silinir; yabancı parametreler (süzgeçler,
  // ?env=) korunur, ?item= ve diğer detay silinir.
  const backToList = useBackToList(problemParam,
    () => setSearchParams(prev => withInboxDetail(prev, 'problem', null), { replace: true }));
  // v0.10.1414 (tablo satırları gerçek link) — kararın BAĞLANTI hâli
  // (lib/inboxHref inboxRowLink): başlık hücresi <Link to replace state>,
  // satırın boş yeri rowClickHandlers, klavye Enter/o (onOpen) aynı hedef.
  // Adresler değişmedi: tam sayfa push (incident'te kuyruğa geri dönüş
  // durumu), yerinde detay withInboxDetail'in kuyruk adresi (2026-12-31: push).
  const rowLinkOf = (it: InboxItem) => inboxRowLink(inboxRowOpen(it), location.pathname, location.search);
  // v0.10.2481 — Problem satırının sinyalleri yerinde (kapalı başlar; ilk
  // açılışta yüklenir, kapatınca DOM'da gizli kalır → tekrar istek yok).
  const expand = useRowExpand();
  const signalsOf = (it: InboxItem) => it.kind === 'problem' && !!it.problem?.id && (it.eventCount ?? 0) > 0;
  const openRow = (it: InboxItem) => {
    const link = rowLinkOf(it);
    if (link) navigate(link.to, { replace: link.replace, state: link.state });
  };
  // Eski ?item= linki → satırın tam sayfası (çözülemeyen kimlikte yalnız
  // param silinir; kuyruk açık kalır). Yükü değil KİMLİĞİ okur: liste
  // yüklenmeden ve satır süzgeç dışında olsa da çalışır.
  // Elle yazılmış ?problem= / ?anomaly= zaten açıksa o kazanır: ?item= yalnız
  // silinir (iki hedef arasında sıçrama yok).
  const detailOpen = !!openDetailParam;
  useEffect(() => {
    if (!legacyItem) return;
    const o = detailOpen ? ({ to: 'none' } as const) : inboxItemIdTarget(legacyItem);
    if (o.to === 'detail') {
      setSearchParams(prev => withInboxDetail(prev, o.param, o.id), { replace: true });
    } else if (o.to === 'page') {
      navigate(o.href, {
        replace: true,
        state: o.href.startsWith('/incident?') ? incidentBackState('/inbox') : undefined,
      });
    } else {
      setSearchParams(prev => { const p = new URLSearchParams(prev); p.delete('item'); return p; }, { replace: true });
    }
  }, [legacyItem, detailOpen, navigate, setSearchParams]);

  // Global env picker (v0.8.387) — service-scoped: the server keeps
  // rows whose service ran in the env in the last hour (+ service-
  // less global alerts), same semantics as /problems. Hint chip in
  // the facet bar spells it out.
  const [env] = useUrlEnv();
  const oraLabel = useBranding().oracleGroupLabel; // v0.10.1109
  // v0.9.319 — the sort now runs on the SERVER, before the cap. Seeded from
  // the same precedence useDataTable restores with (resolveInitialSort), so
  // the first fetch and the header arrow agree at mount instead of the page
  // showing a lastSeen arrow over a priority-ranked response. onSortChange
  // below keeps them in step afterwards.
  // v0.10.1081 — varsayılan ilk görülme (SORT_DEFAULT), kişisel kayıt
  // okunmaz (persist=false) ve kimlik sunucu kümesine karşı doğrulanır —
  // useDataTable'ın kendi başlangıcıyla AYNI argümanlar, ilk istek ile başlık
  // oku montajda ayrışmasın. URL useSearchParams'tan (window.location değil).
  const [srvSort, setSrvSort] = useState(() =>
    resolveInitialSort('inbox', searchParams.get('s_inbox'), SORT_DEFAULT, undefined, false, INBOX_SORT_IDS));

  // v0.10.2692 — liste isteği ile CSV dışa aktarımı AYNI süzgeçleri taşır.
  const listFilter: Parameters<typeof useInbox>[0] = {
    status: statusFilter,
    service: serviceFilter || undefined,
    q: searchFilter || undefined,
    ownerTeam: ownerFilter || undefined,
    sreTeam: sreFilter || undefined,
    team: teamFilter || undefined,
    env: env || undefined,
    limit: 300,
    sort: srvSort.id ?? SORT_DEFAULT.id,
    dir: srvSort.dir,
    // v0.10.949 — param yoksa GÖNDERME (sunucu varsayılan kipi: taban +
    // çoklu-servis istisnası); açık değer (0 dahil) aynen gider.
    minOcc: searchParams.get('minOcc') === null ? undefined : minOcc,
    since: sinceFilter || undefined,
    // v0.9.330 — facets go to the SERVER now. As client-side filters they ran
    // over a page the server had already capped at 300 by priority; on prod
    // those 300 were all Incidents, so the exception-first default rendered
    // "Queue clear" over 2,144 real items.
    kind: [...kindSet].join(','),
    prio: [...prioSet].join(','),
    // v0.9.1342 — özne şeridi de SUNUCU filtresi (SQL'de, LIMIT'ten
    // önce). db şeridinde sunucu `kind`i ["problem"]e ZORLAR: db özneli
    // satır yalnız problems kaynağında var ve sayfanın tür varsayılanı
    // ['exception'] — zorlanmasaydı şerit boş açılırdı.
    subject: subjectLane,
    // Yeni motor devredeyken gizlenen eski satırlar (sunucu öteki kiplerde yok sayar).
    old: showOldRows ? '1' : undefined,
  };
  const inboxQ = useInbox(listFilter);

  // K24 — toplu eylem notu şeritte seçim boşaldıktan sonra da kalır; liste başka bir
  // kümeye döndüğünde (süzgeç, durum, takım, arama, ortam, görünüm) silinir — not artık
  // ekrandaki listeyi anlatmıyor. Sıralama ve yeniden yükleme notu silmez.
  const noteListKey = [statusFilter, serviceFilter, searchFilter, ownerFilter, sreFilter, teamFilter, env,
    searchParams.get('minOcc') ?? '', sinceFilter, [...kindSet].join(','), [...prioSet].join(','), subjectLane, verdictView, showOldRows]
    .join('\u0001');
  const noteListKeyRef = useRef(noteListKey);
  useEffect(() => {
    if (noteListKeyRef.current === noteListKey) return;
    noteListKeyRef.current = noteListKey;
    setBulkNote(null);
  }, [noteListKey]);

  // Şerit çipinin sayısı SUNUCUDAN gelir (tek COUNT, cap'ten ÖNCE).
  // Dönen sayfadan saymak "Exceptions 0" yalanının aynısı olurdu: servis
  // şeridindeyken db satırları o sayfada zaten YOK, yani sayfadan
  // türetilen her sayı 0 çıkardı. undefined = sunucu henüz cevap
  // vermedi; 0 = ölçüldü ve yok — ikisi farklı ve çip öyle gösteriyor.
  const dbLaneCount = inboxQ.data?.dbSubjectCount;
  const externalLaneCount = inboxQ.data?.externalSubjectCount; // v0.10.1017
  const data: InboxItem[] | null | undefined =
    inboxQ.isPending ? undefined : inboxQ.isError ? null : inboxQ.data?.items ?? [];
  // v0.9.221 — the server caps the queue; say so rather than letting 300 rows
  // pass for the whole thing. Sorted priority-desc, so what fell off is the
  // low-priority tail — exactly the part an operator would assume was empty.
  const capped = !inboxQ.isPending && !inboxQ.isError && inboxQ.data?.truncated
    ? { shown: inboxQ.data.items.length, total: inboxQ.data.total }
    : null;
  // v0.9.318 — the scan itself hit its ceiling, so the filters above ran over
  // a slice of the candidates rather than all of them. Worth saying ONLY when
  // a filter is actually active: unfiltered, the priority-ranked page is the
  // honest top of the queue and `capped` already covers it. Filtered, silence
  // would let "no results" mean "none exist".
  const anyFilter = !!(serviceFilter || searchFilter || ownerFilter || sreFilter || teamFilter || env);
  const scanCapped = !inboxQ.isPending && !inboxQ.isError
    && !!inboxQ.data?.scanCapped && anyFilter;
  const hiddenByMinOcc = inboxQ.data?.hiddenByMinOcc ?? 0;
  // v0.10.949 — varsayılan kipin sunucu değerleri: etkin taban (P1 eşiği 5'in
  // altına çekildiyse o), istisnayla tutulan satırlar ve "aynı anda" penceresi.
  // keepPreviousData: kip değişiminin hemen ardından data ÖNCEKİ (açık kip)
  // yanıtıdır — sunucu taban alanlarına yalnız yanıtın kendisi varsayılan
  // kipteyse güven; minOcc opsiyonel, yine sabite düş.
  const floorLive = inboxQ.data?.minOccDefault === true;
  const effFloor = floorLive ? (inboxQ.data?.minOcc ?? DEFAULT_MIN_OCC) : DEFAULT_MIN_OCC;
  const keptBySpread = floorLive ? (inboxQ.data?.keptBySpread ?? 0) : 0;
  // v0.10.949 (operatör kararı 2026-09-26) — regressed gruplar tabanın altında
  // ve tek serviste de olsa varsayılan kipte gösterilir; yayılımdan bağımsız.
  const keptRegressed = floorLive ? (inboxQ.data?.keptRegressed ?? 0) : 0;
  const spreadWin = inboxQ.data?.spreadWindowMin;
  // v0.10.949 — yayılım okunamadı (soft-fail): istisna uygulanmadı, gizli
  // sayı çoklu-servis gruplarını da içerir. undefined (eski gövde) = var.
  const spreadOff = inboxQ.data?.spreadAvailable === false;
  // v0.9.353 (operator-reported) — the rows on screen belong to the PREVIOUS
  // filter while the new one fetches. useInbox keeps previous data
  // (placeholderData: keepPreviousData) so a filter change doesn't blank the
  // page — but nothing SAID so. On prod the owner-filtered request was slow
  // enough that the old, unfiltered rows just sat there and the operator
  // reasonably concluded "the owner filter does not work". Stale data may be
  // shown; it may not masquerade as the answer.
  const showingStale = inboxQ.isPlaceholderData && inboxQ.isFetching;
  // v0.10.2122 (S2) — üst sayım cümlesi; "şimdi" yanıt geldiğinde sabitlenir
  // (render başına değişmez, yalnız metin — sorgu anahtarına girmez).
  const oldRowsText = oldRowsSentence(inboxQ.data, showOldRows, lang);
  const countSentence = useMemo(() => (inboxQ.isPending || inboxQ.isError ? null
    : chronicView ? (inboxQ.data?.chronicOn ? tf('inbox.count.chronic', lang, { n: countText(inboxQ.data.chronicCount ?? 0, lang) }) : null)
    : inboxCountSentence(inboxQ.data?.counts, inboxQ.data?.oldestFirstSeen, inboxQ.dataUpdatedAt * 1e6, lang)),
  [inboxQ.isPending, inboxQ.isError, inboxQ.data, inboxQ.dataUpdatedAt, lang, chronicView]);
  // Kronik pivotunun sayısı: yalnız open / chronic cevabı ve kural açıkken bilinir.
  const chronicCount = inboxQ.data?.chronicOn && (statusFilter === 'open' || chronicView) ? inboxQ.data.chronicCount : undefined;
  // v0.9.487 (operatör kararı) — v0.9.328/330 "bakmadığın türler" ve v0.9.424
  // "öncelik filtresi dışında" şeritleri KALDIRILDI: "kafa karıştırıyor".
  // Görünürlük sözleşmesi chip sayılarına devrolur (facet chip'leri seçili
  // OLMAYAN tür/önceliklerin sayısını her zaman gösterir); exception-dışı
  // türler sunucuda artık HEP P3 (inbox.go forceNonExceptionP3), yani
  // varsayılan P1 görünümüne hiçbir zaman karışmazlar.

  // v0.9.330 — the server already applied these (before the cap, which is the
  // whole point). Kept as a belt-and-braces pass so a stale cached page from a
  // pre-upgrade pod can't render rows the operator deselected — it must never
  // be the ONLY place the facet is applied again.
  // v0.10.1015 — öğretme kararları (imza → gerçek / problem değil). Kararlar
  // yüklenemezse dizin boş kalır: hiçbir satır gizlenmez (güvenli taraf).
  // v0.10.1626 (perf §10 i) — sorgu, dizin ve mutation BURADA bir kez; satır
  // hücreleri (ProblemVerdictRow) aynı bağlamdan yalnız bakar.
  const verdictCtx = useVerdictRowContext();
  const verdicts = verdictCtx.index;
  // v0.10.2279 (entity grafı S2) — "Ne bozuk" alt satırı (köken · varlık
  // sayısı); gölge özet, satırlar katlanmaz / sıralanmaz / süzülmez.
  const graphSum = useProblemGraphSummary();
  // Düz hesap (memo değil): satır başına bir harita bakışı; `data`ya bağlı bir
  // memo daha, bu dosyadaki "data conditional" lint sınıfını büyütürdü.
  const noiseCount = countNoise(Array.isArray(data) ? data : null, verdicts);
  const filtered = useMemo(() => {
    if (!data) return data;
    const facet = data.filter(it =>
      prioSet.has(it.priority) &&
      rowPassesKindFacet(it, kindSet) &&
      catSet.has(it.category ?? 'CUSTOM')); // v0.10.706
    return filterByVerdictView(facet, verdicts, verdictView);
  }, [data, prioSet, kindSet, catSet, verdicts, verdictView]);

  // Shared sortable + resizable table. Pre-sort by lastSeen desc so the
  // primitive's stable priority-desc sort reproduces the prior fixed
  // ordering (P1 first, newest within priority). Hook is unconditional.
  // onOpen wires the app-wide keyboard nav (j/k select,
  // Enter/o open the source surface, "/" focuses the filter).
  // v0.9.319 — the lastSeen pre-sort is GONE. It existed to make the
  // primitive's client-side stable sort reproduce "P1 first, newest within
  // priority"; the server now ranks the whole candidate set before capping,
  // so re-ordering here would corrupt the order the cap was applied in.
  const inboxRows = filtered ?? [];
  const cols = useMemo(() => inboxCols(lang, closedView), [lang, closedView]); // v0.10.2283; v0.10.2476 Kapanan
  const dt = useDataTable<InboxItem>({
    // v0.10.2121 — 'inbox2': eski kolon genişlikleri yeni düzene taşınmasın;
    // sıralama URL'i paylaşılan linkler için `s_inbox` kalır.
    storageKey: 'inbox2',
    sortUrlKey: 's_inbox',
    columns: cols,
    rows: inboxRows,
    // v0.10.1081 — varsayılan ilk görülme (en yeni önce); kişisel kayıt yok,
    // URL `s_inbox` kazanır, bayat kimlik varsayılana düşer.
    initialSort: SORT_DEFAULT,
    persistSort: false,
    sortIds: INBOX_SORT_IDS,
    // serverSort: the ORDER BY happens in the handler over the FULL candidate
    // set, so sortedRows is the response verbatim. Client-side sorting would
    // rank the page — the same lie the filters told before v0.9.318.
    serverSort: true,
    onSortChange: setSrvSort,
    // v0.10.1032 (inceleme) — tam sayfa detay açıkken GİZLİ kuyruğun klavye
    // gezinmesi KAPALI: yoksa detay sayfasında `j` + Enter görünmeyen bir
    // satırı açıyordu. onOpen yokken useDataTable gezinmeyi hiç kurmaz.
    onOpen: problemParam || anomalyParam ? undefined : openRow,
  });

  // Selection resolves against the rows actually on screen, so a row
  // that got resolved out from under the operator stops being counted
  // as acknowledgeable.
  const pickedRows = useMemo(
    () => (filtered ?? []).filter((r: InboxItem) => picked.has(r.id)),
    [filtered, picked]);
  const selCount = pickedRows.length;
  const ackProblemIds = pickedRows
    .filter((r: InboxItem) => r.kind === 'problem' && r.problem)
    .map((r: InboxItem) => r.problem!.id);
  const ackExceptionFps = pickedRows
    .filter((r: InboxItem) => isExcFamily(r))
    .map((r: InboxItem) => r.exception!.fingerprint);
  // v0.10.2075 — Incidents emekli: /api/incidents/* her metotta 410. Eski
  // incident satırı toplu onaylanmaz; sayaçta "atlanacak" olarak görünür.
  const ackable = ackProblemIds.length + ackExceptionFps.length;
  const allPickedOnScreen = (filtered?.length ?? 0) > 0
    && (filtered ?? []).every((r: InboxItem) => picked.has(r.id));

  // v0.10.967 — tablo standardı T12 (dilim 5): yükleniyor / hata / eşleşme
  // yok / boş tablonun İÇİNDE; başlık, taban şeridi, kırpma rozetleri yerinde.
  // `data` hata anında null (önbellekte bayat sayfa olsa da) → bayat satır
  // hatayla yan yana kalmaz. Eski "Queue clear" metni öncelik/tür süzgecine
  // göre dallanıyordu: o dal eşleşme-yok yüklemidir (varsayılan görünüm
  // P1+P2 Exception, yani dar). İsteğin taşıdığı diğer süzgeçler (arama,
  // servis, takım, ilk görülme) sunucuda daraltır → eşleşme yok. Kategori
  // yalnız istemcide süzülür (istekte yok): sunucu satır döndürüp kategori
  // hepsini elediyse `data.length > 0` zaten eşleşme-yok der; kaynak boşsa
  // kuyruk gerçekten boştur ("Kuyruk boş"), kategori onu daraltmadı.
  // Ortam seçicisi pencere gibi genel kapsamdır, süzgeç sayılmaz. Tek bir
  // "hepsini temizle" eylemi yok → onClearFilters yok. Karşılaştırma sözlük
  // BOYUTUNA karşı (v0.9.323: tür listesi büyürken `< 3` literali kalmıştı).
  const facetNarrowed = prioSet.size < PRIO_ALL.length || kindSet.size < kindAll.length;
  const otherNarrowed = !!(serviceFilter || searchFilter || ownerFilter || sreFilter || teamFilter || sinceFilter);
  const inboxState: Omit<DataTableStateProps<InboxItem>, 'dt'> =
    data === undefined ? { kind: 'loading' }
    : data === null ? { kind: 'error' }
    : verdictView === 'noise' ? { kind: 'no-match', message: tl('inbox.empty.noise', lang) } // v0.10.1015
    : chronicView && inboxQ.data?.chronicOn === false ? { kind: 'empty', message: tl('inbox.empty.chronicOff', lang) }
    : facetNarrowed ? { kind: 'no-match', message: tl('inbox.empty.facet', lang) }
    : otherNarrowed || data.length > 0 ? { kind: 'no-match' }
    : { kind: 'empty', message: tl(chronicView ? 'inbox.empty.chronic' : 'inbox.empty.none', lang) };

  const toggleRow = (id: string) => setPicked(prev => {
    const next = new Set(prev);
    if (next.has(id)) next.delete(id); else next.add(id);
    return next;
  });

  // v0.10.1777 — toplu kapat (editor+) / kalıcı sil (admin, onay + audit).
  const bulkIds = { ids: ackProblemIds, fingerprints: ackExceptionFps };
  const bulkCloseable = ackProblemIds.length + ackExceptionFps.length;
  const bulkResolve = async () => {
    setBulkBusy(true); setBulkNote(null);
    try {
      const r = await api.resolveProblemsBulk(bulkIds);
      setBulkNote(tf('inbox.note.resolved', lang, { c: r.resolvedProblems + r.resolvedExceptions }));
      setPicked(new Set());
      qc.invalidateQueries({ queryKey: ['inbox'] });
    } catch (e) {
      setBulkNote(e instanceof Error ? e.message : String(e));
    } finally {
      setBulkBusy(false);
    }
  };
  const bulkDelete = async () => {
    setBulkBusy(true); setBulkNote(null);
    try {
      const r = await api.deleteProblemsBulk(bulkIds);
      setBulkNote(tf('inbox.note.deleted', lang, { c: r.deletedProblems + r.deletedExceptions }));
      setPicked(new Set());
      qc.invalidateQueries({ queryKey: ['inbox'] });
    } catch (e) {
      setBulkNote(e instanceof Error ? e.message : String(e));
    } finally {
      setBulkBusy(false);
    }
  };

  const bulkAcknowledge = async () => {
    setBulkBusy(true); setBulkNote(null);
    // Both calls go out before either result is inspected: they hit
    // different stores, and a failure in one must not cancel the other
    // half of the operator's gesture.
    const [pRes, eRes] = await Promise.allSettled([
      ackProblemIds.length ? api.acknowledgeProblems(ackProblemIds) : Promise.resolve(null),
      ackExceptionFps.length ? api.setExceptionGroupStatesBulk(ackExceptionFps, 'acknowledged') : Promise.resolve(null),
    ]);
    const okProblems = pRes.status === 'fulfilled' ? ackProblemIds.length : 0;
    const okExceptions = eRes.status === 'fulfilled'
      ? ((eRes.value as { applied: number } | null)?.applied ?? 0)
      : 0;
    const errs = [pRes, eRes].filter(r => r.status === 'rejected').length;
    const ok = okProblems + okExceptions;
    setBulkNote(errs
      ? tf('inbox.note.ackErr', lang, { c: ok, e: errs })
      : tf('inbox.note.ack', lang, { c: ok }));
    setPicked(new Set());
    // The server already dropped the cached list + badge; refetch so
    // the rows leave the screen instead of lingering a poll cycle.
    qc.invalidateQueries({ queryKey: ['inbox'] });
    setBulkBusy(false);
  };

  // v0.10.1531 (Problem standardı R3, D1) — toplu triyaj: seçili satırların
  // imzalarına aynı karar. Toplu uç yok (karar imza başına tek satır,
  // saved_views); istekler birlikte gider, biri düşerse kalanlar yazılır.
  // İmzası olmayan satır (incident) sayılır ve atlanır. Son cevap tam liste
  // olduğundan önbellek doğrudan tazelenir.
  const verdictSubjects = pickedRows.map(inboxVerdictSubject).filter((x): x is NonNullable<typeof x> => !!x);
  const bulkVerdict = async (verdict: 'real' | 'noise', noise?: NoiseReasonChoice) => {
    setBulkBusy(true); setBulkNote(null);
    const res = await Promise.allSettled(verdictSubjects.map(subj => api.putProblemVerdict({
      signature: subj.signature, verdict, label: subj.label, kind: subj.kind, service: subj.service,
      priority: subj.priority, magnitude: subj.magnitude,
      ...(verdict === 'noise' && noise ? { reason: noise.reason, note: noise.note || undefined, permanent: noise.permanent || undefined } : {}),
    })));
    const ok = res.filter(r => r.status === 'fulfilled').length;
    const label = tl(verdict === 'real' ? 'inbox.verdict.real' : 'inbox.verdict.noise', lang);
    setBulkNote(ok === res.length ? tf('inbox.note.verdict', lang, { c: ok, label }) : tf('inbox.note.verdictErr', lang, { c: ok, e: res.length - ok }));
    setPicked(new Set());
    void qc.invalidateQueries({ queryKey: ['problem-verdicts'] });
    setBulkBusy(false);
  };

  // Liste şablonu K27 (a), 2026-12-18 — satır ⋯ menüsünün yazma eylemleri. Üstlen /
  // yeniden ata AssigneeCell'in yaptığının aynısı (PATCH /assignee, sunucu editor
  // kapılı, audit var; ardından liste tazelenir); karar satır bağlamının tek
  // mutation'ı (useVerdictRowContext, v0.10.1626).
  const [assigning, setAssigning] = useState<string | null>(null);
  const assignProblem = async (id: string, next: string, current: string) => {
    if (assigning || next === current) return;
    setAssigning(id);
    try { await api.setProblemAssignee(id, next); void qc.invalidateQueries({ queryKey: ['inbox'] }); }
    finally { setAssigning(null); }
  };
  const rowVerdict = (it: InboxItem, v: 'real' | 'noise', noise?: NoiseReasonChoice) => {
    const subj = inboxVerdictSubject(it);
    if (subj) verdictCtx.write(verdictInput(subj, v, noise));
  };

  // v0.9.330 — chips render SERVER counts, computed over the pre-facet,
  // pre-cap set. Counting the returned page is exactly how prod displayed
  // "Exceptions 0" on a queue that held thousands: the page was 300 incidents,
  // so every other chip read zero and the numbers argued the queue was empty.
  // Falls back to page-derived counts only while no server payload exists yet.
  // v0.10.706 — kategori sayıları sayfadan (kind/prio süzgeci sonrası değil,
  // ham veriden: çip "ne var"ı söylesin).
  // Memo'suz: ≤300 satır, her render'da ucuz; `data` koşullu olduğu için
  // useMemo bağımlılık uyarısı üretirdi (sayfadaki mevcut sınıf).
  const catCounts: Record<string, number> = {};
  for (const it of data ?? []) {
    const c = it.category ?? 'CUSTOM';
    catCounts[c] = (catCounts[c] ?? 0) + 1;
  }
  const counts = useMemo(() => {
    const fromServer = inboxQ.data?.counts;
    if (fromServer) return fromServer;
    const out: Record<string, number> = { P1: 0, P2: 0, P3: 0,
      problem: 0, exception: 0, httperror: 0, anomaly: 0, incident: 0 };
    for (const it of data ?? []) {
      out[it.priority] = (out[it.priority] ?? 0) + 1;
      out[it.kind] = (out[it.kind] ?? 0) + 1;
    }
    return out;
  }, [data, inboxQ.data]);

  // v0.9.355 (operator-reported) — dropdown options come from the CATALOG,
  // not from the filtered rows.
  //
  // They used to be derived from `data` — the response of a request that
  // already carried the team filter. Pick Looki and the response holds only
  // Looki's rows, so the dropdown collapsed to "all + Looki": switching to
  // another team meant going back to "all" first, waiting for the (big)
  // unfiltered list, then picking again. The old comment here claimed the
  // opposite ("opening the dropdown again still shows the remaining teams"),
  // which stopped being true the moment the filter moved server-side — and
  // v0.9.353's SQL narrow made the collapse total.
  //
  // useServicesMetadata is the same catalog read the /services and
  // exceptions pages feed their team dropdowns from (React Query dedups it,
  // 60s staleTime) — no new endpoint, and all three surfaces now agree on
  // what teams exist.
  const catalogQ = useServicesMetadata();
  const { ownerOptions, sreOptions } = useMemo(() => {
    const mds = Object.values(catalogQ.data ?? {}) as import('@/lib/types').ServiceMetadata[];
    return {
      // v0.8.330 — case-insensitive dedup, same rule everywhere.
      ownerOptions: teamOptionsCI(mds.map(md => md.ownerTeam)),
      sreOptions:   teamOptionsCI(mds.map(md => md.sreTeam)),
    };
  }, [catalogQ.data]);
  // v0.10.2124 (S4) — Ekip seçenekleri: owner ∪ SRE (team paramı ikisini de
  // eşler); seçili değer katalogda yoksa da listede.
  const teamOptions = useMemo(() => {
    const opts = teamOptionsCI([...ownerOptions, ...sreOptions]);
    return teamFilter && !opts.includes(teamFilter) ? [teamFilter, ...opts] : opts;
  }, [ownerOptions, sreOptions, teamFilter]);
  const moreActive = inboxMoreFiltersActive(searchParams);

  return (
    <>
      {/* v0.9.323 — triage merge: this page IS the queue now, so it carries
          the name. The route stays /inbox so saved views, notification deep
          links and dashboard markdown keep resolving — only the label moved. */}
      {/* v0.9.837 — ?problem= tam-sayfa detayı açıkken kuyruk GİZLENİR
          (unmount DEĞİL): facet/seçim/scroll state'i "← Problems"te
          yerinde duruyor. /problems'taki v0.8.426/428 deseninin aynısı. */}
      {/* v0.10.1032 — ?anomaly= tam sayfası da aynı kuralla (kendi Topbar'ı var). */}
      {!problemParam && !anomalyParam && <Topbar title={tn('nav.inbox')} showEnv envApplies />}
      {/* v0.9.981 (D3.1) — `id="content"` DEĞİL `.page-body`: detay açıkken
          bu kap gizli ama MOUNT'lu kalıyor, dolayısıyla id'li olsaydı aynı
          DOM'da iki `#content` bulunurdu (geçersiz HTML + `getElementById`
          gizli olanı döndürür). Stil `#content` ile birebir aynı. */}
      <div className="page-body" style={problemParam || anomalyParam ? { display: 'none' } : undefined}>
        {/* Liste şablonu FAZ 4 (list-page-audit §5.1): `shell={false}` — kap yukarıdaki `.page-body`
            (detay açıkken gizli ama mount'lu; ikinci `#content` olmasın). Sekmeler header'da (K7),
            açıklama sekmelerin yanında ⓘ (K29), arama + Durum/Ekip/Öncelik/Tür önde, ikinciller
            Diğer süzgeçler'de, kayıtlı görünüm compact sağ kümede, Alarm kuralları + Döküm ikincil
            eylem, ana düğme yok (K2), sayım cümlesi + bayat / kırpma rozetleri sonuç bilgisi (K8).
            Seçim varken toplu çubuk sonuç bilgisi şeridinin YERİNE geçer (K24); satır eylemleri
            satırın ⋯ menüsünde (K27); sayfa altı Closed · Ignored ve team çipi kalktı (K26). */}
        <ListPage shell={false}
        header={(
          // Liste şablonu K29 (a), 2026-12-18 — iki satırlık açıklama paragrafı sekmelerin
          // yanında ⓘ ipucu (HelpTip: metin düğmenin erişilebilir adı, odakta / üzerine gelince
          // açılır). v0.10.1081 — varsayılan metni sabitlerden türer (elle yazılmaz).
          <InboxTabStrip tab={tab} aside={
            <HelpTip testId="inbox-desc-tip" text={tf('inbox.desc', lang, {
              prio: PRIO_DEFAULT.length === PRIO_ALL.length ? tl('inbox.desc.allPrio', lang) : tf('inbox.desc.onlyPrio', lang, { p: PRIO_DEFAULT.join(' + ') }),
              kinds: kindDefault.map(k => (lang === 'en' ? KIND_LABEL[k] : tl(KIND_LABEL_KEY[k], lang))).join(' + '),
            })} />
          } />
        )}
        search={(
          <>
            {/* 2026-12-15 — arama kutusu çubuğun SOLUNDA (operatör: "Search solda
                olsa daha iyi"). v0.9.251 — one box, matched SERVER-side across service +
                title + source. Title was the gap: with thousands of open
                items an operator could narrow to a service but never to
                "timeout" or "OOMKilled". Client-side filtering wouldn't
                have worked either — the list is a server-capped top slice,
                so a term present only on row 900 would never arrive. */}
            <SearchField ref={searchInputRef} value={searchFilter}
              onChange={setSearchFilter}
              placeholder={uiT('ui.m.searchServiceTitleSource')}
              aria-label={uiT('ui.m.searchServiceTitleSource2')}
              hint="/"
              title={uiT('ui.m.caseInsensitiveSubstringMatchAcrossThe')}
              width={220} />
          </>
        )}
        filtersActive={pivotsActive}
        filters={(
          <>
            {/* Status pivot — single-select. v0.9.356: 'ignored' "All" diye
                etiketleniyordu (iki anlamı belirsiz "All"). v0.10.2476 (operatör:
                "problemler kapanınca ayrıca gözüksün aktifler arasında kalmasın")
                — Açık · Kapanan · Susturulan · Tümü, "Diğer süzgeçler"den ana
                çubuğa taşındı: kapanmış Problem'ler tek tıkla, ayrı görünümde. */}
            <span className="facet-grp" role="radiogroup" aria-label={tl('inbox.f.status', lang)}>
              <span className="gl">{tl('inbox.f.status', lang)}</span>
              {STATUS_PIVOTS.map(s => (
                <span key={s} role="radio" aria-checked={statusFilter === s} tabIndex={0}
                  onClick={() => setStatusFilter(s)}
                  onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); setStatusFilter(s); } }}
                  title={s === 'chronic' ? tl('inbox.st.chronic.title', lang) : undefined}
                  className={`facet${statusFilter === s ? ' on' : ''}`}>
                  {tl(STATUS_LABEL[s], lang)}{s === 'chronic' && chronicCount !== undefined && ` (${countText(chronicCount, lang)})`}
                </span>
              ))}
            </span>
            {/* v0.10.2124 (S4) — Ekip önde: `team` (owner VEYA SRE, v0.9.1246 /
                DECISIONS:12118 kararı değişmez). Eski çipin yerini alır: seçili
                takım açılırda GÖRÜNÜR; katalogda olmayan takım (sohbet derin
                linki) seçenek olarak eklenir, sessizce düşmez. */}
            <NativeSelect size="sm" value={teamFilter}
              onChange={e => setTeamFilter(e.target.value)}
              aria-label={tl('inbox.team.aria', lang)}
              title={tl('inbox.team.title', lang)}
              className={cn('ib-team-select', FIELD_SURFACE)}>
              <NativeSelectOption value="">{tl('inbox.team.all', lang)}</NativeSelectOption>
              {teamOptions.map(o => <NativeSelectOption key={o} value={o}>{o}</NativeSelectOption>)}
            </NativeSelect>
            {/* v0.9.357 (mockup C, operatör: "C daha uygun bizim kuruma") —
                çip grupları sayılı multi-select dropdown'lara döndü; Owner/SRE
                select'leriyle tek dil. v0.9.356'nın "sadece"/"tümü" jestleri
                panelin içinde yaşıyor; sayılar da orada — yoğunluk bir tık
                arkaya taşındı, kaybolmadı. */}
            {!chronicView && <FacetMultiSelect label={tl('inbox.f.priority', lang)}
              options={(['P1', 'P2', 'P3'] as const).map(pp => ({
                value: pp, label: pp, count: counts[pp] ?? 0 }))}
              selected={prioSet}
              onToggle={togglePrio} onSolo={soloPrio} onAll={allPrio} />}
            {/* v0.10.1081 — varsayılan yalnız P1; dışarıda kalan öncelikler TEK
                tıkla açılır (açılır menüye girmeden), sayılarıyla. */}
            {prioSet.size < PRIO_ALL.length && (
              <Button variant="ghost" size="sm" onClick={allPrio}
                title={tl('inbox.allPrio.title', lang)}>
                {tf('inbox.allPrio', lang, { c: PRIO_ALL.reduce((n, pp) => n + (counts[pp] ?? 0), 0) })}
              </Button>
            )}

            {/* v0.9.1342 — db şeridinde Tür facet'i GİZLİ ve bu bir
                gizleme değil dürüstlük: o şeritte sunucu `kind`i
                ["problem"]e zorluyor (db özneli satır yalnız problems
                kaynağında var). Açık bırakmak, tıklandığında hiçbir şey
                değiştirmeyen bir kontrol göstermek olurdu. */}
            {subjectLane === 'service' && (
              <FacetMultiSelect label={tl('inbox.f.kind', lang)}
                options={kindAll.map(k => ({
                  value: k, label: tl(KIND_LABEL_KEY[k], lang), count: counts[k] ?? 0 }))}
                selected={kindSet as Set<string>}
                onToggle={k => toggleKind(k as InboxKind)}
                onSolo={k => soloKind(k as InboxKind)} onAll={allKind} />
            )}

            {/* Env hint chip (v0.8.387) — non-interactive; the pick lives
                in the Topbar EnvPicker. Surfaces the service-scoped
                semantics so the operator doesn't read rows as per-env. */}
            {/* v0.10.922 (sade palet adım 1) — bilgi çipi üst veri: nötr. Env ve service
                çipleri süzgeçlerin hemen ardında (liste şablonu: sağa itme boşluğu kalktı, sağ küme
                kayıtlı görünüm + eylemlerin). Team çipi K26 (a), 2026-12-18 kalktı: Ekip açılırının
                kopyasıydı — seçili takım (katalogda olmayan derin link takımı dahil) açılırda görünür,
                "Ekip: hepsi" temizler. */}
            {env && (
              <span className="badge b-gray" style={{ cursor: 'help' }}
                title={uiT('ui.m.showingItemsOnServicesSeenIn', { a: env })}>
                {uiT('ui.m.env')} {env} {uiT('ui.m.serviceScoped')}
              </span>
            )}

            {serviceFilter && (
              <Chip onRemove={() => setServiceFilter('')}
                removeLabel={uiT('ui.m.removeTheServiceFilter', { a: serviceFilter })}
                title={uiT('ui.m.serviceFilterCarriedInTheUrl')}>
                {uiT('ui.m.service4')} {serviceFilter}
              </Chip>
            )}
          </>
        )}
        /* v0.10.2124 (S4) — ikincil süzgeçler kapalı bölümde; varsayılan-dışı
            bir değer etkinse açık gelir (inboxMoreFiltersActive). Hiçbir URL
            paramı silinmedi: Öğrenilen, Özne, Kategori, First seen, Owner/SRE
            ve occurrence tabanı burada (Durum v0.10.2476'dan beri önde, kayıtlı
            görünümler liste şablonu FAZ 4'ten beri sağ kümede). */
        moreFilters={{
          activeCount: moreActive.length,
          content: (
            <>
              <div className="facetbar">
                {/* v0.10.1015 (operatör: "hangisi gerçek problem hangisi değil zamanla
                    öğretelim") — öğretme görünümü. Tek-seçim, URL'de ?verdict=.
                    "Problem değil" işaretli imzalar varsayılanda gizlenir; sayısı
                    çipte hep görünür ve tek tıkla açılır (gizlenen şey saklanmaz). */}
                <span className="facet-grp">
                  <span className="gl">{tl('inbox.f.learned', lang)}</span>
                  <span onClick={() => setVerdictView('triage')} className={`facet${verdictView === 'triage' ? ' on' : ''}`}
                    title={tl('inbox.v.triage.title', lang)}>
                    Triage
                  </span>
                  <span onClick={() => setVerdictView('noise')} className={`facet${verdictView === 'noise' ? ' on' : ''}`}
                    title={tl('inbox.v.noise.title', lang)}>
                    {tf('inbox.v.noise', lang, { c: noiseCount })}
                  </span>
                </span>

                {/* v0.9.1342 (operatör kararı) — ÖZNE şeridi. Durum pivotuyla
                    aynı dil: tek-seçim çip grubu, URL'de ?subject=.

                    Neden ayrı bir ŞERİT ve bir facet DEĞİL: bir facet seçimi
                    satırları aynı listede birleştirir ve db problemleri servis
                    problemleriyle öncelik sırasında YARIŞIRDI. Operatörün
                    istemediği tam olarak bu.

                    Sayı yalnız Veritabanları çipinde: o şerit TEK kaynaklı
                    (problems), yani sayı TAM. Servis şeridi dört kaynaklı ve
                    tek bir COUNT ile dürüstçe ifade edilemez — sunucu onu
                    iddia etmiyor, ekran da uydurmuyor.

                    v0.10.1026 — varsayılan (Servisler) şeridi dış kaynak
                    satırlarını da içeriyor; Dış kaynaklar çipi onların
                    daraltılmış görünümü. İkisi de title ile söyleniyor. */}
                <span className="facet-grp">
                  <span className="gl">{tl('inbox.f.subject', lang)}</span>
                  {SUBJECT_LANES.map(l => (
                    <span key={l} onClick={() => setSubjectLane(l)}
                      title={SUBJECT_TITLE[l] ? tl(SUBJECT_TITLE[l], lang) : undefined}
                      className={`facet${subjectLane === l ? ' on' : ''}`}>
                      {tl(SUBJECT_LABEL[l], lang)}
                      {l === 'db' && dbLaneCount !== undefined && ` (${dbLaneCount})`}
                      {l === 'external' && externalLaneCount !== undefined && ` (${externalLaneCount})`}
                    </span>
                  ))}
                </span>
                {/* v0.10.706 — kategori (Davis sınıfı). Sayılar sayfadaki
                    satırlardan (sunucu sayımı yok; sözlük küçük, ucuz). */}
                <FacetMultiSelect label={tl('inbox.f.category', lang)}
                  options={INBOX_CAT_ALL.map(c => ({
                    value: c, label: INBOX_CAT_LABEL[c], count: catCounts[c] ?? 0 }))}
                  selected={catSet as Set<string>}
                  onToggle={toggleCat} onSolo={soloCat} onAll={allCat} />

                {/* v0.9.525 — first-seen penceresi. Küçük sabit küme → düz
                    <select> (frontend-design-system, eski frontend-conventions: ≤10 değer picker istemez). */}
                <select
                  value={sinceFilter}
                  onChange={e => setParam('since', e.target.value || null)}
                  title={tl(closedView ? 'inbox.closed.window.title' : 'inbox.since.title', lang)}
                  style={{
                    background: 'var(--field-bg)', color: 'var(--text)',
                    border: '1px solid var(--border)', borderRadius: 6,
                    fontSize: 12, padding: '4px 8px',
                  }}
                >
                  {SINCE_OPTS.map(o => <option key={o.v} value={o.v}>{closedView && o.v === '' ? tl('inbox.closed.window.default', lang) : o.label}</option>)}
                </select>
                {/* Team filters (v0.5.234). Distinct values come from
                    the current result set so an operator can stack
                    owner + SRE narrows without losing the option list.
                    Empty option = "all". Server-side filter (no client
                    re-fetch shaping) so the result count drops
                    accurately as the operator narrows. */}
                <select value={ownerFilter}
                  onChange={e => setOwnerFilter(e.target.value)}
                  title={uiT('ui.m.filterByServiceOwnerteam')}
                  style={{ fontSize: 12, padding: '4px 8px', minWidth: 130 }}>
                  <option value="">{uiT('ui.m.ownerAll')}</option>
                  {ownerOptions.map(o => <option key={o} value={o}>{o}</option>)}
                </select>
                <select value={sreFilter}
                  onChange={e => setSreFilter(e.target.value)}
                  title={uiT('ui.m.filterByServiceSreteam')}
                  style={{ fontSize: 12, padding: '4px 8px', minWidth: 130 }}>
                  <option value="">{uiT('ui.m.sreAll')}</option>
                  {sreOptions.map(o => <option key={o} value={o}>{o}</option>)}
                </select>
              </div>
              {!inboxQ.isPending && !inboxQ.isError && (
                <div style={{
                  display: 'flex', alignItems: 'center', gap: 8,
                  fontSize: 11.5, color: 'var(--text3)', marginBottom: 8,
                }}>
                  {minOcc > 0 && floorDefault ? (
                    // v0.10.949 — varsayılan kip: taban + çoklu-servis istisnası.
                    // Gizlenen = "tabanın altında, tek serviste"; istisnayla
                    // tutulanlar ayrıca sayılır (rastlantısal eşleşme görünür kalsın).
                    // Yayılım kapalıysa (spreadOff) düz taban dili: "Showing N+ groups · X hidden".
                    // v0.10.949 — regressed istisnası her iki dilde de (yayılımdan bağımsız).
                    <>
                      <span title={spreadOff ? spreadOffFloorTitle(effFloor, lang) : defaultFloorTitle(effFloor, spreadWin, lang)}>
                        {uiRich(spreadOff ? 'ui.m.floorPlain' : 'ui.m.floorSpread', {
                    a: <b style={{ color: 'var(--text2)' }}>{effFloor}+</b>,
                    b: spreadWin ? ` (±${spreadWin} ${uiT('ui.m.minUnit')})` : '',
                  })}
                  {floorLive && hiddenByMinOcc > 0 && <> · {uiRich(spreadOff ? 'ui.m.floorHidden' : 'ui.m.floorHiddenBelow', { a: <b style={{ color: 'var(--text2)' }}>{hiddenByMinOcc}</b>, b: effFloor })}</>}
                        {!spreadOff && keptBySpread > 0 && <> · {uiRich('ui.m.floorKeptSpread', { a: <b style={{ color: 'var(--text2)' }}>{keptBySpread}</b>, b: effFloor })}</>}
                        {keptRegressed > 0 && <> · {uiRich('ui.m.floorKeptRegressed', { a: <b style={{ color: 'var(--text2)' }}>{keptRegressed}</b>, b: effFloor })}</>}
                      </span>
                      <Button variant="ghost" size="sm" onClick={() => setMinOcc(0)}>{uiT('ui.m.showAll')}</Button>
                      <Button variant="ghost" size="sm" onClick={() => setMinOcc(10)}>10+</Button>
                    </>
                  ) : minOcc > 0 ? (
                    <>
                      <span title={tl('inbox.minOcc.title', lang)}>
                        {uiRich('ui.m.floorOcc', { a: <b style={{ color: 'var(--text2)' }}>{minOcc}+</b> })}
                        {hiddenByMinOcc > 0 && <> — {uiRich('ui.m.floorHidden', { a: <b style={{ color: 'var(--text2)' }}>{hiddenByMinOcc}</b> })}</>}
                      </span>
                      <Button variant="ghost" size="sm" onClick={() => setMinOcc(0)}>{uiT('ui.m.showAll')}</Button>
                      {minOcc !== 10 && (
                        <Button variant="ghost" size="sm" onClick={() => setMinOcc(10)}>10+</Button>
                      )}
                    </>
                  ) : (
                    <>
                      <span>{uiT('ui.m.floorAll')}</span>
                      <Button variant="ghost" size="sm" onClick={() => setMinOcc(DEFAULT_MIN_OCC)}>{tf('inbox.minOcc.default', lang, { n: DEFAULT_MIN_OCC })}</Button>
                    </>
                  )}
                  {/* v0.9.1332 — sürüklenmiş kolon genişliklerinin çıkmazı (operatör:
                      "neden sayfa yatayda kayıyor"). v0.10.939 (tablo standardı S8):
                      "Kolonları sıfırla" artık başlık satırının ⋯ menüsünde
                      (DataTableHead), sayfa başına düğme yok. */}
                </div>
              )}
            </>
          ),
        }}
        // v0.9.255 — kayıtlı görünümler (yalnız queryString saklar); FAZ 4'te Diğer süzgeçler'den sağ kümeye.
        saved={<SavedViewsBar page="inbox" variant="compact" />}
        // Sağ ikincil yuva (K26 (a), 2026-12-18): Alarm kuralları + Döküm burada kalır; sayfa altı
        // Closed · Ignored bağlantıları kalktı (Durum süzgecinin kopyası).
        actions={(
          <>
            <ExportButton full={user?.role === 'admin'} onExport={() => api.exportInboxCSV(listFilter)} />
            <ProblemSourceBreakdownEntry />{/* v0.10.2478 — kaynak dökümü (?view=breakdown) */}
            {/* 2026-12-31 — sayfadan çıkaran bağlantı sayfa içi eylemlerden sonra. */}
            <Link to="/alerts" className="sec">{tl('inbox.foot.rules', lang)}</Link>
          </>
        )}
        resultInfo={(
          <>
            {/* v0.9.487 — "bakmadığın türlerde" + "öncelik filtresi dışında"
                şeritleri operatör kararıyla kaldırıldı; sayılar facet
                chip'lerinde yaşıyor. */}
            {/* v0.10.2122 (S2) — üst sayım cümlesi: tek satır, akışta (yapışkan değil). */}
            {countSentence && <span className="ib-summary" data-testid="inbox-count-sentence">{countSentence}</span>}
            {oldRowsText && (
              <span className="ib-summary" data-testid="inbox-old-rows">
                {oldRowsText}{' '}
                <Button variant="ghost" size="sm" onClick={() => setParam('old', showOldRows ? null : '1')}>
                  {tl(showOldRows ? 'inbox.old.hide' : 'inbox.old.show', lang)}
                </Button>
              </span>
            )}
            {/* K24 — toplu eylemin sonucu: işlemden sonra seçim boşalır ve çubuk şeride döner;
                not burada kalır (eskiden çubukla birlikte kayboluyordu). */}
            {bulkNote && <span className="bulk-bar-meta" role="status">{bulkNote}</span>}
            {scanCapped && (
              <span className="badge b-warn"
                title={tl('inbox.scanCapped.title', lang)}>
                {tl('inbox.scanCapped', lang)}
              </span>
            )}
            {/* v0.10.1081 — kırpma SEÇİLİ sıralamaya göre (varsayılan ilk
                görülme); öncelik süzgeci tavandan önce uygulanır. */}
            {capped && (
              <span className="badge b-warn"
                title={uiT('ui.m.theServerFiltersByTheChosen')}>
                {tf('inbox.capped', lang, { total: capped.total, shown: capped.shown, sort: capSortLabel(srvSort.id, srvSort.dir, lang) })}
              </span>
            )}
            {/* Sonda ve gecikmeli: hızlı yanıtta sayım cümlesi yana kaymaz, rozet yanıp sönmez. */}
            {showingStale && <span className="badge b-warn wait-late">{tl('inbox.stale', lang)}</span>}
          </>
        )}
        // Liste şablonu K24 (a), 2026-12-18 — seçim varken toplu çubuk tablo üstü şeridinin
        // (sayım cümlesi + rozetler) YERİNE geçer; Onayla (N) tek dolu düğme, dar ekranda
        // Gerçek problem / Problem değil / Kalıcı sil "⋯" menüsünde (components/coremetry/problems/InboxBulkBar).
        // v0.9.252 — kapsam açık: onaylanamayan satırlar sayılır, sessizce düşmez.
        bulkBar={selCount > 0 && (
          <InboxBulkBar lang={lang} count={selCount} ackable={ackable} closeable={bulkCloseable}
            verdictable={verdictSubjects.length} busy={bulkBusy} note={bulkNote}
            canTriage={isAdmin} isAdmin={user?.role === 'admin'}
            onAck={() => { void bulkAcknowledge(); }}
            onVerdict={(v, c) => { void bulkVerdict(v, c); }}
            onResolve={() => { void bulkResolve(); }}
            onDelete={() => { void bulkDelete(); }}
            onClear={() => { setPicked(new Set()); setBulkNote(null); }} />
        )}>
        {/* v0.10.1016 — "Problem değil" görünümü: bu işaret bildirimi de
            susturuyor mu (durum herkese; anahtar yalnız admin). */}
        {verdictView === 'noise' && <ProblemVerdictPolicyBar />}
        {/* NOT VirtualTable: rows are variable-height (DetailLine renders a
            multi-line exception message + team chips), which breaks the
            VirtualTable uniform-row assumption. content-visibility keeps the
            >100-row paint cheap while letting each row size to its content. */}
        <div className="table-wrap soft-wait"
          aria-busy={showingStale}>
          <table {...dt.tableProps}>
            {/* leading={[34]} — the primitive owns the <colgroup>; a
                second one alongside it is invalid markup and the
                browser silently keeps only the first. */}
            <DataTableColgroup dt={dt} leading={[34]} />
            <DataTableHead dt={dt} leading={
              <th className="cell-ctl">
                {/* Select-all covers the rows CURRENTLY on screen, not the
                    whole server-side queue — the list is a capped top
                    slice, so "all" can only honestly mean what is
                    visible. */}
                <input type="checkbox" aria-label={tl('inbox.selectAll', lang)}
                  title={tl('inbox.selectAll', lang)}
                  checked={allPickedOnScreen}
                  disabled={(filtered?.length ?? 0) === 0}
                  ref={el => { if (el) el.indeterminate = selCount > 0 && !allPickedOnScreen; }}
                  onChange={() => setPicked(prev => {
                    if (allPickedOnScreen) return new Set();
                    const next = new Set(prev);
                    for (const r of (filtered ?? [])) next.add(r.id);
                    return next;
                  })} />
              </th>
            } />
            <tbody>
              {dt.sortedRows.length === 0 ? <DataTableState dt={dt} leading={[34]} {...inboxState} /> : dt.sortedRows.map((it, i) => {
                const rp = dt.rowProps(i);
                const link = rowLinkOf(it); // v0.10.1414 — null: satır açılmaz (işaret yok)
                const spread = spreadOf(it.exception); // v0.10.949
                // v0.10.1109 — Oracle hata tablosu grubu: Exceptions'taki etiket.
                const ora = isExcFamily(it) && isOracleGroup(it.exception!.fingerprint);
                const vSig = inboxVerdictSubject(it)?.signature ?? null; // K27 satır menüsü
                return (
                <Fragment key={it.id}>
                <tr
                  {...rp}
                  {...selectOnClick(dt.nav, i)}
                  {...(link
                    ? rowClickHandlers(link.to, () => navigate(link.to, { replace: link.replace, state: link.state }))
                    : { 'data-row-action': undefined })}
                  className={[rp.className, 'cv-row'].filter(Boolean).join(' ')}>
                  <td className="cell-ctl"
                    onClick={e => { e.stopPropagation(); }}>
                    {/* stopPropagation: the row itself opens the detail
                        page, and ticking a box must not also navigate. */}
                    <input type="checkbox" checked={picked.has(it.id)}
                      aria-label={tf('inbox.selectRow', lang, { t: it.title })}
                      onChange={() => toggleRow(it.id)} />
                  </td>
                  <td>
                    {/* v0.10.2300 (S3) — gerekçe EN'de anahtardan (TR aynen). */}
                    <PriorityBadge p={it.priority} reason={prioReasonView(it.priorityReason, it.priorityReasonMsg, lang).text} label={chronicLabel(it.priorityReasonMsg, lang)} />
                  </td>
                  <td>
                    {/* v0.10.1084 — Exceptions listesiyle ORTAK başlık hücresi
                        (TriageTitleCell). v0.10.1529 (Problem standardı R2) —
                        std varsa: 1. satır özne (mono) · standart manşet, 2. satır
                        kaynak çipi + kanıt cümlesi (exception ailesinde mesaj),
                        3. satır bağlam + takım çipleri + yayılım. std yoksa
                        v0.10.1084 biçimi aynen. */}
                    {(() => {
                      // v0.10.2487 (dilim 3) — başlık ve özet Problem detayıyla
                      // AYNI saf çiftten (problemTitle / problemSummary).
                      const pIn = { std: it.std, ruleName: it.title, service: it.service, description: it.description, ruleId: it.problem?.ruleId, metric: it.problem?.metric, value: it.problem?.value, threshold: it.problem?.threshold };
                      const head = it.std || it.kind === 'problem' ? problemTitle(pIn, lang) : null;
                      const evV = problemSummary(pIn, lang);
                      const titleText = head ? head.text : inboxRowHeadline(it);
                      const titleInner = head ? <ProblemTitleText title={head} /> : titleText;
                      const detail = it.std
                        ? <><span className="std-src" title={tf('inbox.srcTitle', lang, { name: stdSourceName(it.std.evidence.source, lang), note: stdSamplingNote(it.std, lang) })}>{stdSourceChip(it.std, lang)}</span>
                            {ora ? oracleInboxDetail(it.exception!.message, oraLabel)
                              : isExcFamily(it) ? <span className="mono">{it.exception?.message}</span>
                                : evV?.orig ? <OrigLang>{evV.text}</OrigLang> : evV?.text}</>
                        : ora ? oracleInboxDetail(it.exception!.message, oraLabel) : <DetailLine it={it} />;
                      return (
                        <TriageTitleCell
                          title={titleText}
                          titleNode={link
                            ? <Link to={link.to} replace={link.replace} state={link.state} onClick={stopRowClick} className="cell-link">{titleInner}</Link>
                            : (head ? titleInner : undefined)}
                          code={!it.std && isExcFamily(it)}
                          detail={detail}
                          detailMono={!it.std && isExcFamily(it)}
                          detailTitle={isExcFamily(it) ? it.exception?.message : (evV?.text ?? inboxRowLabel(it) ?? undefined)}
                          ai={it.aiSummary ? stripMarkdown(it.aiSummary) : undefined}
                          aiAge={it.aiSummaryAt ? fmtAgoNs(it.aiSummaryAt) : undefined} />
                      );
                    })()}
                    {it.problem && <GraphRowSub row={graphSum.data?.rows?.[it.problem.id]} folded={!!it.cluster} />}
                    {/* v0.10.2473 — "Köken: …" (görünüm kipi on; detay başlığıyla aynı çekirdek). */}
                    {it.problem && <StdOriginLine std={it.std} />}
                    {it.cluster && <GraphClusterMembers cluster={it.cluster} hrefOf={id => inboxRowLink({ to: 'detail', param: 'problem', id }, location.pathname, location.search)} />}
                    <div className="std-ctx">
                      {/* Rozetler alt satırda: başlık bütün genişliği kullanır (2026-12-29, S5). */}
                      <RowChips it={it} real={verdictOf(it, verdicts) === 'real'} oraLabel={ora ? oraLabel : undefined} frequentEnforce={graphSum.data?.frequentEnforce} />
                            {it.problem && <GraphFrequentChip row={graphSum.data?.rows?.[it.problem.id]} enforce={graphSum.data?.frequentEnforce} />}
                      {/* v0.10.2121 — özne Servis, ekip Ekip kolonunda; oluşum sayısı burada. */}
                      {occLine(it, lang) && <span className="ib-occ">{occLine(it, lang)}</span>}
                      {/* v0.10.2395 — v0.10.2380'in istek bölümlü etki kısa biçimi buradan Etki kolonuna taşındı. */}
                      {/* v0.10.2564 — sunucunun TR bağlam metni EN arayüzde anahtardan (detay sayfasıyla aynı stdContextView). */}
                      {it.std && (() => {
                        const cv = stdContextView(it.std, lang);
                        return cv.text ? <span>{cv.orig ? <OrigLang>{cv.text}</OrigLang> : cv.text}</span> : null;
                      })()}
                      {/* v0.10.949 — aynı exception aynı anda N serviste. */}
                      {spread && (
                        <span title={spreadTitle(spread.n, spread.partners, spreadWin, lang)}
                          style={{ display: 'inline-flex', alignItems: 'center', gap: 4, whiteSpace: 'nowrap' }}>
                          <span className="dot" aria-hidden="true"
                            style={{ width: 6, height: 6, borderRadius: '50%', background: 'currentColor', flex: 'none' }} />
                          {tf('inbox.spread', lang, { n: spread.n })}
                        </span>
                      )}
                    </div>
                  </td>
                  <td>
                    {ora && isSyntheticOracleService(it.service) ? (
                      <span className="mono cell-faint" title={tl('inbox.oraNoSvc', lang)}>{it.service}</span>
                    ) : (
                      <EntityLink to={{ kind: 'subject', service: it.service, subjectKind: it.subjectKind, opts: { range: inboxItemWindow(it) } }}
                        onClick={e => e.stopPropagation()}
                        emptyFallback={<span className="cell-faint">—</span>} />
                    )}
                  </td>
                  {/* v0.10.2395 — Etki · Güven · Kanıt (triage mockup liste dilimi). */}
                  <td><ImpactCell std={it.std} /></td>
                  <td><ConfidenceCell std={it.std} /></td>
                  {/* v0.10.2481 — Problem satırı sinyallerini yerinde açar (kapalı başlar). */}
                  {/* K27 — sinyal aç / kapa satırın ⋯ menüsünde; hücre yalnız sayıyı gösterir. */}
                  <td className="num"><EvidenceCell it={it} /></td>
                  <td>
                    <TeamCell it={it} />
                  </td>
                  <td>{inboxKindLabel(it, lang)}</td>
                  {/* v0.10.736 — 13 px mono damga sınıfta (ib-when). v0.10.1529 —
                      "Ne zamandan beri": başlangıç + süre · sürüyor; tam damga title'da. */}
                  <td className="ib-when" title={it.startedAt ? tsLong(it.startedAt) : undefined}>
                    {closedView && it.resolvedAt
                      ? <ClosedWhen startedAt={it.startedAt} resolvedAt={it.resolvedAt} lang={lang} />
                      : it.std && it.std.since.startedAt
                      ? <>
                          {stdSinceLine(it.std, Date.now(), lang)}
                          <div className="ib-when__ago">{stdDurationLine(it.std, lang)}</div>
                        </>
                      : it.startedAt
                        ? <>
                            <span className="mono">{tsCompact(it.startedAt)}</span>
                            <div className="ib-when__ago">{fmtAgoNs(it.startedAt)}</div>
                          </>
                        : <span style={{ color: 'var(--text3)' }}>—</span>}
                  </td>
                  <td>
                    <div className="ib-owner">
                      {/* Liste şablonu K27 (a), 2026-12-18 — yalnız gösterir: atanan (yoksa soluk
                          "—") + karar durumu. Üstlen / yeniden ata (v0.10.2125 S5, editor+) ve
                          Gerçek problem / Problem değil (v0.10.1529 D1) satırın ⋯ menüsünde. */}
                      {it.assignee ? <AssigneePill v={it.assignee} /> : <span className="cell-faint">—</span>}
                      <ProblemVerdictState item={it} ctx={verdictCtx} />
                    </div>
                  </td>
                  <td className="col-actions">
                    <InboxRowMenu label={tf('inbox.row.menu', lang, { t: it.title })} isAdmin={user?.role === 'admin'}
                      signalsControls={signalsOf(it) ? `ib-sig-${it.id}` : undefined} signalsOpen={expand.isOpen(it.id)}
                      actions={inboxRowActions({
                        it, lang, canTriage: isAdmin, userEmail: user?.email ?? '',
                        hasVerdictSubject: vSig !== null,
                        verdict: vSig ? verdicts.get(vSig)?.verdict : undefined,
                        verdictPending: vSig !== null && verdictCtx.pendingSig === vSig,
                        assignBusy: assigning !== null,
                        signalsOpen: signalsOf(it) ? expand.isOpen(it.id) : null,
                        teamFilter,
                        serviceHref: inboxRowServiceHref(it, { range: inboxItemWindow(it) }, ora && isSyntheticOracleService(it.service)),
                        on: {
                          take: id => { void assignProblem(id, user?.email ?? '', it.assignee ?? ''); },
                          reassign: (id, cur) => { const v = askAssignee(cur); if (v !== null) void assignProblem(id, v, cur); },
                          verdict: (v, c) => rowVerdict(it, v, c),
                          toggleSignals: () => expand.toggle(it.id),
                          setTeam: setTeamFilter,
                        },
                      })} />
                  </td>
                </tr>
                {signalsOf(it) && expand.wasOpened(it.id) && (
                  <ProblemSignalsRow id={`ib-sig-${it.id}`} open={expand.isOpen(it.id)} problemId={it.problem!.id}
                    service={it.service} href={link?.to ?? null} state={link?.state} colSpan={dt.shownColumns.length + 1} />
                )}
                </Fragment>
                );
              })}
            </tbody>
          </table>
        </div>

        {/* v0.10.2125 (S5) — alt "Alert rules" tablosu (v0.9.837) KALDIRILDI:
            aynı alarm problemleri yukarıdaki listede. "Take it" İlgilenen
            hücresinde; ROOT CAUSE rozeti ve "Ne oldu?" detayda (?problem=). */}
        {/* v0.10.2124 (S4) sayfa altı Closed · Ignored bağlantıları liste şablonu K26 (a),
            2026-12-18 ile kalktı: Durum süzgecinin (Açık · Kapanan · Susturulan · Tümü, ?status=)
            kopyasıydı; aynı URL durumu süzgeçten yazılır. */}
      </ListPage>
      </div>

      {/* v0.10.1081 — yerinde triyaj çekmecesi (v0.8.292) KALDIRILDI; her
          satır tam sayfa açar (openRow), eski ?item= yönlendirilir. */}
      {problemParam && (
        <>
          {/* Singular: this is ONE problem, reached from a notification deep
              link. Plural "Problems" is the merged queue (v0.9.323). v0.10.2170
              — Topbar host'tan buraya taşındı (görünüm aynı). */}
          <Topbar title={tn('page.problem')} showEnv envApplies />
          {/* v0.10.1032 (inceleme) — kimlikle anahtarlı: A'dan B'ye geçişte
              açılır bölümlerin ve triyajın meşgul/hata durumu taşınmaz. */}
          <AlertProblemHost
            key={problemParam}
            id={problemParam}
            isAdmin={isAdmin}
            backLabel={tn('nav.inbox')}
            onBack={backToList}
          />
        </>
      )}
      {anomalyParam && <Navigate to={anomalyEventHref(anomalyParam)} replace />}
    </>
  );
}

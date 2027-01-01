import { lazy, Suspense, useCallback, useEffect, useMemo, useState, type ReactElement } from 'react';
import { SafeHref } from '@/components/ui/SafeHref'; // v0.10.1315 — olay/katalog linki XSS kapısı
import { useEscLayer } from '@/lib/escLayer';
import { Link } from 'react-router';
import { rolloutEvidenceHref } from '@/lib/rolloutRow';
import { mlGroupProblemHref } from '@/lib/anomalyHref';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft } from 'lucide-react';
import { api } from '@/lib/api';
import { useAuth } from '@/components/AuthProvider'; // v0.10.2126 — "Ben ilgileniyorum" kimliği
import { ProblemCoSRESection } from './ProblemCoSRESection';
import { IncidentCaseCard } from './IncidentCaseCard';
import { RootCauseLabelCard } from './RootCauseLabelCard';
import { keys, useServicesMetadata, useProblemStandard } from '@/lib/queries';
import { fmtFixed, fmtNum, fmtMs, fmtPct } from '@/lib/utils';
import { Spinner, Empty } from '@/components/Spinner';
import { AIExplainButton } from '@/components/ai/AIExplainButton';
import { RenderedMarkdown } from '@/components/Markdown';
import { useAiEvidence } from '@/components/ai/aiEvents';
import { RootCausePanel } from '@/components/RootCausePanel';
import { AffectedEntitiesList } from '@/components/AffectedEntitiesList'; // v0.10.707
import { ProblemRunbookPanel } from '@/components/ProblemRunbookPanel';
import { ProblemNotifyPanel } from './ProblemNotifyPanel';
import { OrigLang } from './OrigLang'; // v0.10.2298 — LLM özeti EN arayüzde özgün dil etiketiyle
import { prioReasonView, detailPrioReasonMsg, problemTitleView } from '@/lib/problemStandardView'; // v0.10.2299 — manşet EN anahtardan; v0.10.2300 gerekçe + yerleşik kural adı
import { IconSparkles } from '@/components/icons';
import { TimeChart } from '@/components/charts/TimeChart';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import { OTEL_YELLOW } from '@/lib/statusColor';
import { fmtStartedTs } from './problemTime';
import { emptySamplesNote } from './exceptionSamples';
import { ExceptionPodsPanel } from './ExceptionPodsPanel';
import { fmtOccTick } from './occTick'; // v0.10.734
import { exceptionHeadline } from './exceptionHeadline'; // v0.10.1398
import { occBars, occMarks, occRawStep, occSpanText, occSummary } from './occBars'; // 2026-12-31
import { StackTrace } from '@/components/StackTrace'; // v0.10.735
import { useStackFrameLinks } from '@/lib/queries'; // v0.10.735
import { useAlertRuleSeries } from '@/lib/queries'; // v0.10.1091
import { useProblemEvents, useProblemSourceEvent } from '@/lib/queries/problems';
import { representativeStack, frameLinksRef } from './stackSource'; // v0.10.1048
import { ExternalEvidencePanel } from './ExternalEvidencePanel';
import { ProblemInsightStrip } from './ProblemInsightStrip'; // v0.10.562
import { ProblemEventTimeline, ProblemEventEvidence } from './ProblemEventTimeline'; // v0.10.2163 — birleşen olaylar
import { ProblemRequestsSection } from './ProblemRequestsSection'; // v0.10.2380 — başarılı / başarısız istek
import { breakdownCapable } from '@/lib/problemBreakdown'; // v0.10.2388 — "Hata nerede" yüklemi (bölüm tembel)
import { ProblemGraphSection, ProblemOriginLine, ProblemFrequentChip, ProblemRepeatSection } from './ProblemGraphSection'; // v0.10.2275 — entity grafı gölge bağları; v0.10.2279 köken satırı
import { historyChanges, splitHistory, useProblemHistory } from './problemHistory'; // 2026-12-31 — kısa geçmiş kendi okur
import { causeTarget } from './causeTarget';
import type { AnnotationItem, ExceptionGroup, ExceptionGroupState, Problem, ProblemStandard, RolloutEvidence } from '@/lib/types';
import { Button } from '@/components/ui/Button';
import { LinkButton } from '@/components/ui'; // v0.10.2529 — "tümü ▸" (ExceptionPodsPanel deseni)
import { DataTableState, type DataTableStateStaticProps } from '@/components/ui/DataTable'; // v0.10.977 (T12, P-2)
import { PriorityBadge } from '@/components/ui/PriorityBadge'; // v0.10.922 (sade palet adım 1)
import { TriageStatusBadge, ProblemStatusBadge } from './statusTone'; // v0.10.929 (K5) — hafif yaprak
import { PageShell } from '@/components/coremetry/PageShell';
import { ShareButton } from '@/components/ShareButton';
import { copyToClipboard } from '@/lib/clipboard';
import { QueryErrorInline } from '@/components/QueryError';
import { serviceHref, eventLifespanWindow } from '@/lib/serviceHref';
import { hostServiceProblem } from './hostServiceProblem';
import { problemDescription } from '@/lib/metricRuleProblem';
import { lagProblemLinks } from './lagLinks'; // v0.10.2475 — consumer lag "Ne yapılabilir"
import { logsHref } from '@/lib/logsUrl';
import { tracesPivotHref } from '@/lib/pivotHref';
import { latencyThresholdMs, slowTracesHref } from '@/features/anomalies/slowTracesHref';
import { problemWindowNs, topOffenders } from '@/features/anomalies/problemOffenders';
import { ProblemLogEvidence } from '@/features/anomalies/ProblemLogEvidence'; // v0.10.452 (C1)
import { operationTracesHref } from '@/lib/pivotHref';
import { ExceptionSampleRow } from './ExceptionSampleRow'; // v0.10.1104
import { openableFirst } from './sampleTrace';
import { PROMOTED_ANOMALY_RULE_PREFIX, subjectKind, derivedTeamTitle, isAnomalyProblem, isAnomalyDetectorRule, isEngineProblem } from '../../lib/problemSubject';
import { Sect, SignalLink, DeployBox, DetailTitle, DetailMeta, type DetailMetaItem } from './detailSections'; // v0.10.1032; başlık/üst veri v0.10.2126
import { exceptionOpenForLine, problemWhenLine } from './detailSummary';
import { problemDetailTitle } from './problemTitle'; // v0.10.2487 — liste + detay tek çift; v0.10.2510 detay kırpılmaz
import { ProblemTitleText } from './ProblemTitleText';
import { ProblemMeasureSection } from './ProblemMeasureSection'; // v0.10.2510
import { problemRedScope } from './problemRedScope'; // v0.10.2512
import { problemTraces, problemTracesScope, problemTracesWindow } from './problemTraces';
import { requestsCapable } from '@/components/coremetry/anomalies/mlRequests';
import { panelWindow } from '@/components/coremetry/anomalies/mlSourcePanel';
import { alertWhoText, alertCause, isMLAnomalyProblem, alertPlainWhat, plainWhen, alertDetailLines, alertWhatPlainText, alertWhoPlainText } from './alertDetailBoxes'; // v0.10.2127 (S7) // v0.10.1032; problemWhenLine v0.10.1054
import { ProblemCpuThrottleSection } from './ProblemCpuThrottleSection'; // CPU throttle dilim 3
import { AlertMetricChartSection } from './AlertMetricChartSection'; // v0.10.1064
import { PromotedLogPatternCount, PromotedPatternLogsLink } from './PromotedPatternSection'; // v0.10.1106
import { ProblemNewLogTemplates } from './ProblemNewLogTemplates'; // v0.10.1113
import { ProblemInvestigationPanel } from './ProblemInvestigationPanel'; // v0.10.1282
import { alertSeriesArgs, hasAlertMetricChart, isProblemLive } from './alertMetricSeries'; // v0.10.1064
import { dbHealthPivots } from './dbHealthPivots'; // v0.10.1073
import { isSvcSlowdownRule, svcSlowdownPivots } from './svcSlowdownPivots'; // v0.10.1091
import { Badge } from '@/components/ui/Badge';
// v0.10.1092 — Oracle hata tablosu grubu (`ora:`): stack yerine Oracle kırılımı.
import { OracleGroupPanel } from './OracleGroupPanel';
import { isOracleGroup, isSyntheticOracleService } from './oracleGroup';
import { useBranding } from '@/lib/branding'; // v0.10.1108 — Oracle grubu görünen adı
import { t as tl, tf, useLang, useT, stateText } from '@/lib/i18n'; // v0.10.1326 — "Ask CoSRE" etiketi; v0.10.2284 Problem detayı (pd.*)
// v0.10.1032 — triyaj eylemleri tam sayfaya taşındı (çekmece atlanınca
// "Gerçek problem / Problem değil" ve Assign… kaybolmasın).
import { ProblemVerdictActions } from '@/components/ProblemVerdictActions';
import { ProblemStandardHeader } from './ProblemStandardHeader'; // v0.10.1529
import { problemVerdictSubject, exceptionVerdictSubject } from '@/lib/problemVerdict';
import { AiGeneratedMark } from '@/components/ai/AiGeneratedMark'; // wave 3 — AI içeriği etiketi
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { fmtInt } from '@/lib/format/number';

// ProblemDetail — Variant B (Dynatrace problem feed) full-page details.
// Two surfaces share one skeleton: a top triage bar (badges + ID +
// started/duration + actions) over a 1.5fr/1fr grid — left column
// root-cause card → metric card → vertical timeline; right column
// blast radius → correlated signals → sample pre block. Exception
// groups (ProblemDetail) and firing alert problems (AlertProblemDetail,
// which replaced the v0.5.80 TriageDrawer) render through it.
//
// All colors ride globals.css tokens (.pb-* helpers) so dark / light /
// redhat themes drive them; deploy correlation renders ONLY when the
// row carries recentDeploy — no placeholder, no extra fetch.

// v0.10.2388 — "Hata nerede" bölümü ayrı yüklenir: yalnız hata oranı
// Problem'inin detayında gerekir (ProblemRequestsSection'ın grafiği emsali).
const ProblemBreakdownSection = lazy(() => import('./ProblemBreakdownSection'));
// v0.10.2512 — yan istek grafikleri (servis / uç nokta RED kancaları) ayrı parça.
const ProblemRedRow = lazy(() => import('./ProblemRedRow'));
// v0.10.2529 — "Sample traces" kartının "tümü ▸" çekmecesi (tam oluşum listesi) ayrı parça.
const ExceptionSamplesSheet = lazy(() => import('./ExceptionSamplesSheet'));

const STATE_LABEL: Record<ExceptionGroupState, string> = {
  // v0.10.922 (sade palet adım 1) — 'new' artık NEW basıyor. v0.8.382'nin
  // OPEN'ı, listedeki sarı "ilk görülme" çipiyle çakışmayı önlemek içindi;
  // o çip v0.9.314'te "<1h" oldu ve liste (StateBadge) NEW'e döndü — detay
  // geride kalmıştı. Tek ton sözlüğüyle "OPEN" iki ayrı tonda (exception
  // detayında amber, alarm detayında nötr) basılırdı.
  new: 'NEW', regressed: 'REGRESSED', acknowledged: 'ACK', resolved: 'RESOLVED', ignored: 'IGNORED',
};

// v0.10.922 (sade palet adım 1) — TEK durum → ton sözlüğü (operatör K5:
// normal/sağlıklı durum NÖTR, yeşil yalnız bir GEÇİŞ için). Dört yüzey
// (Inbox, Problems satırı, Exceptions listesi, bu detay) aynı durumu dört
// ayrı tonda basıyordu.
// v0.10.929 (K5) — sözlük + TriageStatusBadge + ProblemStatusBadge hafif
// yaprak modüle (./statusTone) taşındı: RootCausePanel, Incident, Incidents
// ve Watchers elle kopya kural yerine onu içe aktarır (ProblemDetail'in ağır
// zinciri o parçalara girmez). Buradaki yeniden dışa aktarım mevcut içe
// aktaranlar (Inbox, AnomaliesPage, ProblemsSection) kırılmasın diye.
export { TriageStatusBadge, ProblemStatusBadge } from './statusTone';

// ShareButton (shared, v0.8.540 — was a local copy here) copies the
// current address-bar URL. The URL is already the canonical shareable
// link: both detail views keep ?problem=<id> / ?exc=<fingerprint> in
// sync via problemLink.ts, so this is a one-click affordance on top of
// "copy from the address bar" for an operator pasting into Slack.

// Esc = back — same muscle memory the old drawer had.
function useEscBack(onBack: () => void) {
  // v0.9.950 (E2/Ö28) — Esc KATMAN. Detayın ÜSTÜNDE açılan bir modal
  // (exemplar, paylaşım) Esc'i önce alır; geri gitmek en alttaki iş.
  useEscLayer(true, onBack);
}

// v0.10.1032 — Sect / SignalLink / DeployBox ./detailSections'a taşındı
// (anomali olayının tam sayfası AnomalyEventDetail aynı parçaları kullanıyor).

// ProblemOffenders — v0.9.962 (UX denetimi G5 / Ö8). "Hangi endpoint
// yavaşlattı / hata verdi" sorusunun SAYFADAKİ cevabı.
//
// Alarm servis seviyesinde geliyor; sorumlusunu bulmak için operatör
// /service'e geçip pencereyi ELLE kurup Operations tablosunu sıralamak
// zorundaydı — denetimin "ideal yol farkının en büyük parçası" dediği
// adım. Veri zaten var ve zaten MV'den geliyor; YENİ BACKEND UCU YOK,
// yalnız problem penceresiyle soruluyor.
//
// PENCERE BASAMAKLI (problemOffenders.problemWindowNs): açık bir
// problemde üst uç `Date.now()`tur ve ham hâliyle sorgu anahtarına
// girerse her render yeni anahtar üretir — durmadan refetch, ve
// sunucudaki serveCached anahtarı sınırsız değere dağılır. v0.5.184'ün
// render'da now() tıklatan sınıfı.
function ProblemOffenders({ problem }: { problem: Problem }) {
  // now'u BİR KEZ oku: problem kimliği/çözülme anı değişmedikçe pencere
  // de sabit kalsın (basamak zaten dakikada bir ilerletiyor).
  const win = useMemo(
    () => problemWindowNs(problem.startedAt, problem.resolvedAt, Date.now()),
    [problem.startedAt, problem.resolvedAt],
  );
  const opsQ = useQuery({
    queryKey: ['problem-offenders', problem.service, win.fromNs, win.toNs],
    queryFn: () => api.serviceOperations(problem.service, { from: win.fromNs, to: win.toNs }),
    enabled: !!problem.service,
    staleTime: 60_000,
  });
  const rows = useMemo(() => topOffenders(opsQ.data ?? []), [opsQ.data]);
  const lang = useLang();
  return (
    <Sect title={tl('probD.off.title', lang)} sub={tl('probD.off.sub', lang)}>
      {opsQ.isPending && <Spinner />}
      {/* Hata dalı AYRI: boşa ezmek "bu pencerede operasyon yok" diye
          okunur ve operatör yanlış yerde arar (K6 sınıfı). */}
      {opsQ.isError && (
        <div style={{ fontSize: 12, color: 'var(--err)' }}>
          {tl('probD.off.err', lang)}
        </div>
      )}
      {opsQ.data && rows.length === 0 && (
        <Empty compact icon="◯" title={tl('probD.off.empty', lang)} />
      )}
      {/* v0.10.945 — statik tablo (T1): en ağır 5 operasyon (topOffenders), sabit sıra; sıralanmaz. */}
      {rows.length > 0 && (
        <table className="dt">
          <colgroup><col /><col style={{ width: 72 }} /><col style={{ width: 80 }} /><col style={{ width: 76 }} /></colgroup>
          <thead>
            <tr>
              <th style={{ textAlign: 'left' }}>{tl('probD.col.op', lang)}</th>
              <th className="num">{tl('probD.col.calls', lang)}</th>
              <th className="num">P99</th>
              <th className="num">{tl('probD.col.errPct', lang)}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map(o => (
              <tr key={o.name}>
                <td>
                  <Link
                    to={operationTracesHref({
                      window: { fromNs: win.fromNs, toNs: win.toNs },
                      operation: o.name, service: problem.service,
                    })}
                    className="mono"
                    style={{
                      display: 'block', overflow: 'hidden', textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap', textDecoration: 'none', color: 'var(--accent2)',
                    }}
                    title={o.name}>
                    {o.name}
                  </Link>
                </td>
                <td className="num">{fmtNum(o.spanCount)}</td>
                <td className="num">{fmtMs(o.p99DurationMs)}</td>
                <td className="num">
                  {/* v0.10.922 (sade palet adım 1, K5) — ≤%1 SAĞLIKLI, yeşil
                      değil nötr: yeşil yalnız bir geçişi (düzeldi) anlatır. */}
                  <span className={`badge ${o.errorRate > 5 ? 'b-err' : o.errorRate > 1 ? 'b-warn' : 'b-gray'}`}>
                    {fmtPct(o.errorRate, 1)}
                  </span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Sect>
  );
}

// ── Exception-group detail (classic, pre-v0.8.426 layout) ───────────────────
//
// v0.8.510 (operator decision): the Variant-B redesign detail (triage bar
// over a 1.5fr/1fr root-cause / blast-radius grid, v0.8.426) is reverted
// here to the classic layout the operator preferred — detail bar (state +
// occurrences + actions) → red exception header → meta chips → AI Analizi →
// full-width occurrences histogram → a 1.4fr/1fr grid (Stack trace LEFT —
// the v0.8.61 ratio fix — | Sample traces). ONLY this exception-group
// surface reverts; AlertProblemDetail (firing alert problems) keeps the
// Variant-B full page below, and AnomaliesPage still owns the ?exc= URL
// open/close flow untouched.
//
// Data access stays on today's code: occurrences are the real server-side
// gap-filled COUNT (v0.8.309), state actions go through
// api.setExceptionGroupState. Two deliberate carry-overs from Variant-B:
// occTimes/occSeries are memoized so a Copy/state re-render doesn't tear
// down the uPlot (v0.5.184 unstable-input class), and the detail bar keeps
// ShareButton + Esc-back as the affordances for the kept shareable link.

// v0.10.734 — stack katlama eşiği ve katlıyken görünen satır sayısı.
const STACK_FOLD_AT = 20;
const STACK_FOLD_SHOW = 12;
// v0.10.734 — Occurrences grafiğinde iki yanda pay (aralığın oranı).
const OCC_EDGE_PAD = 0.05;
const OCC_COUNT_BARS = { minPx: 3, maxPx: 36 };


// v0.9.740 (operatör) — ug/sy ekip rozetleri: service_metadata
// katalogundan (60s cache'li ortak sorgu; sayfayla aynı queryKey,
// RQ tekilleştirir — ek istek yok). Boşsa rozet çizilmez.
function useServiceTeams(service: string): { ug?: string; sy?: string } {
  const catalogQ = useServicesMetadata();
  const m = catalogQ.data?.[service];
  return { ug: m?.ownerTeam || undefined, sy: m?.sreTeam || undefined };
}

function TeamChips({ service }: { service: string }) {
  const { ug, sy } = useServiceTeams(service);
  if (!ug && !sy) return null;
  return (
    <>
      {/* i18n-exempt: team role codes (ug/sy) */}
      {ug && <span className="chip"><span className="k">ug-team</span><b className="mono">{ug}</b></span>}
      {/* i18n-exempt: team role codes (ug/sy) */}
      {sy && <span className="chip"><span className="k">sy-team</span><b className="mono">{sy}</b></span>}
    </>
  );
}

// ProblemTeamChips — bir PROBLEMİN ekip rozetleri (v0.9.1345).
//
// TeamChips'ten ayrı, çünkü kaynağı farklı ve o fark GÖRÜNÜR olmak
// zorunda. TeamChips kataloğu SERVİS ADIYLA sorar; bir db konusunun
// (`db:oracle@corebank-scan.prod`) kataloğda satırı yok, dolayısıyla o
// bileşen db problemlerinde SESSİZCE hiçbir şey çizmiyordu — ekibi olan
// bir alarm sahipsiz görünüyordu.
//
// Sıra bilinçli:
//  1. Problemin KENDİ alanları (sunucuda EnrichProblemsWithTeams
//     dolduruyor; db konularında türetilerek, servis konularında
//     doğrudan katalogdan). Tek sorgu, satırla birlikte gelmiş.
//  2. Yedek: katalog. Zenginleştirme geçici olarak düşerse servis
//     problemleri bugünkü davranışını korur.
//
// problem.teamsVia doluysa değer TÜRETİLMİŞTİR ve çekince hem GÖRÜNÜR
// (≈ öneki) hem de title'da yazılıdır — yalnız tooltip'e saklamak,
// üstüne gelmeyen operatör için kesin bir atıftan farksız olurdu.
function ProblemTeamChips({ problem }: { problem: Problem }) {
  const fallback = useServiceTeams(problem.service);
  const lang = useLang();
  const via = problem.teamsVia || '';
  const ug = problem.ownerTeam || (via ? '' : fallback.ug) || '';
  const sy = problem.sreTeam || (via ? '' : fallback.sy) || '';
  if (!ug && !sy) return null;
  const title = via ? derivedTeamTitle(via, problem.service, lang) : undefined;
  const mark = via ? '≈ ' : '';
  return (
    <>
      {ug && (
        <span className="pb-pill" title={title}>
          {/* i18n-exempt: team role code */}
          <span className="dot" /> ug <span className="mono">{mark}{ug}</span>
        </span>
      )}
      {sy && (
        <span className="pb-pill" title={title}>
          {/* i18n-exempt: team role code */}
          <span className="dot" /> sy <span className="mono">{mark}{sy}</span>
        </span>
      )}
    </>
  );
}

// TeamLink — v0.10.2126 (S6): ekip adı Problems listesinin `team=` süzgecine
// pivot (owner VEYA sre, DECISIONS:12118); türetilmiş ekip ≈ ile işaretli.
function TeamLink({ team, derived, title }: { team: string; derived: boolean; title?: string }) {
  return (
    <Link to={`/inbox?team=${encodeURIComponent(team)}`} className="mono" title={title}>
      {derived ? '≈ ' : ''}{team}
    </Link>
  );
}

// AlertProblemMeta — v0.10.2126 (Problems sadeleştirme S6). Başlığın altındaki
// tek satır: Servis · Ekip (owner; SRE farklıysa ayrı öğe) · Tür · Ne zamandır
// · İlgilenen. Ekip kaynağı ProblemTeamChips'inkiyle aynı (problemin kendi
// alanı önce, katalog yedek). Değer yoksa öğe çizilmez; İlgilenen boşsa
// "kimse" der (soluk).
function AlertProblemMeta({ problem, window: win, endNs }: {
  problem: Problem; window: { fromNs: number; toNs: number }; endNs: number;
}) {
  const fallback = useServiceTeams(problem.service);
  const lang = useLang(); // v0.10.2284 — üst veri etiketleri lib/i18n pd.meta.* (TR aynı)
  const via = problem.teamsVia || '';
  const owner = problem.ownerTeam || (via ? '' : fallback.ug) || '';
  const sre = problem.sreTeam || (via ? '' : fallback.sy) || '';
  const teamTitle = via ? derivedTeamTitle(via, problem.service, lang) : undefined;
  const items: DetailMetaItem[] = [];
  const hs = hostServiceProblem(problem, lang);
  if (hs?.host) items.push({ k: tl('pd.meta.host', lang), v: <Link to={hs.href} className="mono">{hs.host}</Link> });
  if (problem.service && !hs) {
    items.push({ k: tl('pd.meta.service', lang), v: (
      <EntityLink to={{ kind: 'subject', service: problem.service, subjectKind: problem.kind, opts: { range: win } }} className="mono" />
    ) });
  }
  if (owner) items.push({ k: tl('pd.meta.team', lang), v: <TeamLink team={owner} derived={!!via} title={teamTitle} /> });
  if (sre && sre !== owner) items.push({ k: tl(owner ? 'pd.meta.sre' : 'pd.meta.team', lang), v: <TeamLink team={sre} derived={!!via} title={teamTitle} /> });
  items.push({ k: tl('pd.meta.kind', lang), v: tl(isEngineProblem(problem.ruleId) ? 'pd.meta.engine' : isAnomalyProblem(problem.ruleId) ? 'pd.meta.anomaly' : 'pd.meta.alert', lang) });
  // v0.10.2564 — EN "Since started …" yerine "When: Started … · 5.2h · ongoing".
  items.push({ k: tl('pd.meta.when', lang), v: <span className="pd-meta__when">{problemWhenLine(problem, endNs, undefined, undefined, lang)}</span> });
  items.push({ k: tl('pd.meta.assignee', lang), v: problem.assignee
    ? <span className="mono">{problem.assignee}</span>
    : <span className="pd-meta__none">{tl('pd.meta.nobody', lang)}</span> });
  return <DetailMeta items={items} />;
}

// ExceptionMeta — v0.10.2129 (S9). Ekip katalogdan (TeamChips ile aynı
// sorgu); servisi çözülemeyen sentetik Oracle grubunda servis linki ve ekip
// yok. İlgilenen = grubun atananı (boşsa "kimse").
function ExceptionMeta({ group, state, oraLabel }: {
  group: ExceptionGroup; state: ExceptionGroupState; oraLabel?: string;
}) {
  const synthetic = !!oraLabel && isSyntheticOracleService(group.service);
  const { ug, sy } = useServiceTeams(synthetic ? '' : group.service);
  const lang = useLang(); // v0.10.2287 — etiketler pd.meta.* (alarm detayıyla aynı anahtarlar; TR aynı)
  const items: DetailMetaItem[] = [];
  if (group.service) {
    items.push({ k: tl('pd.meta.service', lang), v: synthetic
      ? <span className="mono">{group.service}</span>
      : <EntityLink to={{ kind: 'service', name: group.service, opts: { range: { fromNs: group.firstSeen, toNs: group.lastSeen } } }} className="mono">{group.service}</EntityLink> });
  }
  if (ug) items.push({ k: tl('pd.meta.team', lang), v: <TeamLink team={ug} derived={false} /> });
  if (sy && sy !== ug) items.push({ k: tl(ug ? 'pd.meta.sre' : 'pd.meta.team', lang), v: <TeamLink team={sy} derived={false} /> });
  items.push({ k: tl('pd.meta.kind', lang), v: oraLabel ? `Exception · ${oraLabel}` : 'Exception' });
  items.push({ k: tl('pd.meta.since', lang), v: exceptionOpenForLine({ state, firstSeen: group.firstSeen, resolvedAt: group.resolvedAt }, Date.now() * 1e6, undefined, lang) });
  items.push({ k: tl('pd.meta.assignee', lang), v: group.assignee
    ? <span className="mono">{group.assignee}</span>
    : <span className="pd-meta__none">{tl('pd.meta.nobody', lang)}</span> });
  return <DetailMeta items={items} />;
}

export function ProblemDetail({ group, isAdmin, onBack, onChanged }: {
  group: ExceptionGroup;
  isAdmin: boolean;
  onBack: () => void;
  onChanged: () => void;
}) {
  const [state, setState] = useState<ExceptionGroupState>(group.state);
  const [copied, setCopied] = useState(false);
  const ora = isOracleGroup(group); // v0.10.1092
  const oraLabel = useBranding().oracleGroupLabel; // v0.10.1108 — rozet "Teknik hata" (title Oracle'ı açıklar)
  const lang = useLang(); // v0.10.2287 — Türkçe kalan metinler lib/i18n exc.* (TR aynı)
  // v0.9.414 — Explain'in deterministik kanıt trace'leri: örnek-trace
  // satırları kutulanır (Explain trace'in waterfall kutulaması gibi).
  const [evTraces, setEvTraces] = useState<string[]>([]);
  useEffect(() => { setEvTraces([]); }, [group.fingerprint]);
  // v0.10.2529 (operatör: "İsterse tüm traceleri görebilmeli kullanıcı") —
  // kartın "tümü ▸" çekmecesi; kart 14 satırıyla aynen kalır.
  // allMounted: ilk açılıştan sonra bağlı kalır (kapanış animasyonu + parça bir kez).
  const [allOpen, setAllOpen] = useState(false);
  const [allMounted, setAllMounted] = useState(false);
  useEscBack(onBack);

  const samplesQ = useQuery({
    queryKey: ['exc-samples-detail', group.fingerprint],
    queryFn: () => api.exceptionGroupSamples(group.fingerprint, 100),
    staleTime: 30_000,
  });
  // v0.9.477 — kanıt trace'leri artık AI çekmecesinden window köprüsüyle
  // geliyor (eski onEvidenceTraces prop'unun yerine); v0.9.414 kutulama
  // sözleşmesi + bayat-liste tazeleme aynen korundu.
  useAiEvidence(d => {
    const ids = d.traceIds;
    if (!ids?.length) return;
    setEvTraces(ids);
    // Sıcak grupta backend en YENİ örneği kanıt seçer; mount'taki liste
    // bayatsa kutulanacak satır listede olmayabilir — kanıt listede yoksa
    // örnekleri tazele (v0.9.414 verify bulgusu).
    const have = new Set((samplesQ.data?.samples ?? []).map(sm => sm.traceId));
    if (ids.some(tid => !have.has(tid))) void samplesQ.refetch();
  });
  // (Kanıt satırına tıklanınca kaydırma tarafı DOM üzerinden çalışıyor —
  // aşağıdaki satırların `data-trace-id`'si + aiEvents.scrollToAttr; bu
  // bileşenin ek bir dinleyiciye ihtiyacı yok.)
  const samples = samplesQ.data?.samples ?? [];
  // v0.9.463 (dürüstlük A11) — sahte-boş ayrımı: liste boş kalabilir ama bu
  // "örnek yok" demek değildir. v0.9.795: tarama partili, üç ayrı son var
  // (tavan / pencere bitti / gerçekten yok) ve üçü ayrı cümle.
  const emptyNote = emptySamplesNote(samplesQ.data, 'No sample traces.', lang);
  // v0.10.977 — statik tablo durumu (T12, P-2): örnek tablosunun elle yazılmış
  // yükleniyor / boş satırları tek `<DataTableState colSpan>`; yüklem eskisiyle
  // aynı (isLoading → iskelet, boşken emptyNote). Tarama tavanı (warn)
  // hata türüyle sunulur ki uyarı tonu ve ⚠ kalsın — glifi QueryErrorInline
  // kendisi bastığı için metnin öndeki '⚠ ' eki düşer. Yeniden deneme
  // eskiden de yoktu. Başlık kutusundaki (stack kartı) kopya olduğu gibi.
  const samplesState: Omit<DataTableStateStaticProps, 'colSpan'> = samplesQ.isLoading
    ? { kind: 'loading' }
    : emptyNote.warn
      ? { kind: 'error', message: emptyNote.text.replace(/^⚠\s*/, '') }
      : { kind: 'empty', message: emptyNote.text };

  // Occurrences-over-time is a real server-side, gap-filled COUNT over the
  // group's whole window (v0.8.309) — NOT bucketed from the sampled
  // timestamps, which clustered near last_seen and mis-rendered any busy
  // group as a single right-edge spike.
  const occQ = useQuery({
    queryKey: ['exc-occ-detail', group.fingerprint],
    queryFn: () => api.exceptionGroupOccurrences(group.fingerprint),
    staleTime: 30_000,
  });
  const occRaw = occQ.data ?? [];
  // v0.9.488 (operatör: "occurrences sağında solunda zaman boşluğu olursa ne
  // zaman başladı bitti ya da devam ediyor mu daha net anlaşılır") — sunucu
  // serisi first→last occurrence aralığını doldurur; grafik veri aralığına
  // kırpılınca "burada BAŞLADI mı yoksa pencere mi burada başlıyor" ve
  // "bitti mi / hâlâ akıyor mu" okunamıyordu. İki taraf sıfırla dolar:
  //   • sol: 3 sessiz bucket — ilk bar'ın öncesi görünür ("burada başladı").
  //   • sağ: ŞİMDİye kadar sıfır dolgu (300 bucket tavanı — çok eski bir grup
  //     yine uzun boş kuyrukla "bitti" okunur, uPlot'a 40k nokta basılmaz).
  //     Bar'lar sağ kenara dayanıyorsa grup hâlâ ateşliyor demektir.
  const occAll = useMemo(() => {
    if (occRaw.length === 0) return occRaw;
    const step = occRaw.length >= 2
      ? Math.max(1, occRaw[1].time - occRaw[0].time)
      : 60e9;
    const out = [...occRaw];
    for (let i = 1; i <= 3; i++) out.unshift({ time: occRaw[0].time - i * step, count: 0 });
    const nowNs = Date.now() * 1e6;
    let t = occRaw[occRaw.length - 1].time + step;
    for (let n = 0; t <= nowNs && n < 300; t += step, n++) out.push({ time: t, count: 0 });
    return out;
  }, [occRaw]);
  // Madde 4 sweep — histogram üstünde drag-brush = YEREL zoom penceresi
  // (M3 regions'ın devamı). Occurrences ucu range parametresi almaz (grubun
  // tüm penceresi tek fetch'te gelir) → sayfa range'i yok; zoom, gelen
  // bucket'ların istemci tarafında pencereye kırpılmasıdır. Çift-tık tam
  // aralığa döner; grup değişince pencere sıfırlanır. 2'den az bucket
  // bırakan aşırı dar brush yok sayılır (chart ≥2 x-noktası ister).
  const [zoomMs, setZoomMs] = useState<{ from: number; to: number } | null>(null);
  useEffect(() => { setZoomMs(null); }, [group.fingerprint]);
  const occ = useMemo(() => {
    if (!zoomMs) return occAll;
    const f = zoomMs.from * 1e6, t = zoomMs.to * 1e6; // ms → ns
    const v = occAll.filter(p => p.time >= f && p.time <= t);
    return v.length >= 2 ? v : occAll;
  }, [occAll, zoomMs]);
  // Memoize the TimeChart inputs on occQ.data: the effect deps include
  // times/series, so per-render arrays would tear down and rebuild the
  // uPlot on EVERY state change (e.g. the Copy button's `copied` flip) —
  // the v0.5.184 unstable-input class. x ticks use TimeChart's default
  // house day-boundary formatter (v0.8.402 fix), same as classic.
  // 2026-12-31 (operatör, "Öneri A") — en çok 60 çubuk: komşu dilimler toplanır,
  // yakınlaşınca ince dilim geri gelir (occBars, saf). x = çubuğun ORTASI.
  const bars = useMemo(() => occBars(occ), [occ]);
  const occTimes = useMemo(() => bars.starts.map(s => s + bars.step / 2), [bars]);
  // v0.10.734 (operatör: "başladığı bitti net gözükebilir, sağdan soldan
  // bir margin kalabilir") — x ekseni veri aralığına DEĞİL, iki yanda payla
  // mıhlanır: ilk ve son bar kenara yapışmaz, "burada başladı / burada bitti"
  // okunur. Pay = aralığın %5'i, en az 2 bucket; zoom'da da geçerli.
  const occXRange = useMemo(() => {
    if (occTimes.length < 2) return null;
    const from = occTimes[0], to = occTimes[occTimes.length - 1];
    const pad = Math.max((to - from) * OCC_EDGE_PAD, (occTimes[1] - occTimes[0]) * 2);
    return { from: from - pad, to: to + pad };
  }, [occTimes]);
  // v0.10.1066 (operatör: "Barlar eskiden sarı renkteydi, OpenTelemetry
  // sarısında yine öyle olsun") — renk tema uyarısı (--warn, açık temada
  // koyu zeytin) DEĞİL, sabit OTel sarısı; sayım bir durum rengi değildir.
  const occSeries = useMemo(() => [{
    key: 'occ', label: 'occurrences', data: bars.counts,
    color: OTEL_YELLOW, type: 'bar' as const,
  }], [bars]);
  // 2026-12-31 — kırmızı bant yerine nötr işaretler: ilk / son görülme, çözülme.
  // Durum başlıktaki rozette; cümle "sürüyor"u söyler.
  const occState = useMemo(() => ({
    firstSeenNs: group.firstSeen, lastSeenNs: group.lastSeen, resolvedAtNs: group.resolvedAt || undefined,
    rawStep: occRawStep(occAll), nowSec: Date.now() / 1000, lang,
  }), [occAll, group.firstSeen, group.lastSeen, group.resolvedAt, lang]);
  const occXMarks = useMemo(() => occMarks(occState), [occState]);

  // Representative stack = the first sample that carries one.
  // v0.10.1048 (operatör: "Exception sayfasındaki dosya bağlantıları hâlâ
  // daldan açılıyor; kod incelemesi artık sürümden okuyor. İkisi aynı yere
  // baksın.") — sürüm AYNI örnekten (representativeStack): kod incelemesi gibi
  // stack'i veren olayın çalışan sürümü; yoksa '' → bugünkü dal ucu.
  const { stack, version: stackVersion } = representativeStack(samples);
  // v0.10.735 — KANONİK metin (CRLF → LF, sondaki boşluk kırpık): ekrana
  // çizilen dizgi ile /api/devops/stack-frames'e giden dizgi AYNI olmak
  // zorunda (SpanDetail formatStack sözleşmesi: sunucu frame'leri satır
  // indeksiyle işaretler). Copy HAM stack'i kopyalar.
  const stackNorm = useMemo(() => stack.replace(/\r\n/g, '\n').trimEnd(), [stack]);
  const stackLines = stackNorm ? stackNorm.split('\n') : [];
  // v0.10.735 (operatör "go") — uygulama frame'i koyu + DevOps linki,
  // kütüphane frame'i soluk: SpanDetail'in v0.10.581 makinesi. Fetch-on-open:
  // yalnız bu detay açıkken, stack varsa; DevOps ayarlı değilse
  // (configured:false) düz metin, uyarı yok.
  const frameLinks = useStackFrameLinks({ service: group.service, stack: stackNorm, version: stackVersion, enabled: !!stackNorm });
  const framed = frameLinks.data?.configured ? frameLinks.data : undefined;
  // v0.10.1048 — linklerin gittiği ref, AI panelinin "Kaynak:" kelimeleriyle;
  // başlıktaki alt yazının sonuna kısa ek (düzen aynı).
  const linkRef = frameLinksRef(framed);
  // v0.10.734 (operatör onaylı mockup a42a0b31: "stack trace çok uzunsa
  // collapsed gösterelim, sayfa çok aşağı gidiyor") — 20 satırdan uzun
  // stack ilk 12 satırla açılır (mesaj + en üst frame'ler), "▾ N satır
  // daha" yerinde açar. Copy HER ZAMAN tamamını kopyalar (stack). Sayfa
  // yüklemesi başına, kalıcı değil.
  const [stackOpen, setStackOpen] = useState(false);
  const tr = useT(); // v0.10.1326
  const stackFolded = !stackOpen && stackLines.length > STACK_FOLD_AT;
  const shownStackLines = stackFolded ? stackLines.slice(0, STACK_FOLD_SHOW) : stackLines;
  // v0.10.1398 — başlık mesajı kısaltılır (exceptionHeadline); "Tamamı" yerinde açar.
  const headline = useMemo(() => exceptionHeadline(group.message), [group.message]);
  const [msgOpen, setMsgOpen] = useState(false);

  // v0.9.882 (Dalga 2, W2.2) — bu dört buton bugüne dek HİÇBİR çift-tık
  // koruması taşımıyordu: ikinci tık ikinci PUT ve backend tarafında ikinci
  // audit girdisi üretiyordu. `acting` hangi aksiyonun uçtuğunu tutuyor —
  // yalnız ona basılan buton dönerken diğerleri de kilitleniyor, çünkü
  // dördü de AYNI durumu yazıyor ve yarış hâlinde son yanıt kazanırdı.
  const [acting, setActing] = useState<ExceptionGroupState | null>(null);
  const act = async (next: ExceptionGroupState) => {
    if (acting) return;
    setActing(next);
    setState(next);
    try {
      await api.setExceptionGroupState(group.fingerprint, next);
      onChanged();
    } catch (err) {
      alert(err instanceof Error ? err.message : String(err));
      setState(group.state);
    } finally {
      setActing(null);
    }
  };
  // v0.8.548 — was `navigator.clipboard?.writeText(stack).then(…)`: the
  // optional chain guards the CALL but not the `.then`, so on a plain-HTTP
  // install (no secure context → clipboard undefined) this threw a
  // TypeError instead of copying. Now it routes through the shared helper,
  // which falls back to a textarea, and only flashes if the copy landed.
  const copyStack = async () => {
    if (!stack) return;
    if (await copyToClipboard(stack)) {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    }
  };

  return (
    <PageShell>
      {/* Detail bar */}
      <div className="rb-bar">
        <Button variant="secondary" onClick={onBack} leftIcon={<ArrowLeft size={14} strokeWidth={1.75} />}>
          {tl('nav.problems', lang)}
        </Button>
        <TriageStatusBadge s={state} label={stateText(STATE_LABEL[state], true)} />
        {ora && <Badge tone="info" title={tl('exc.ora.title', lang)}>{oraLabel}</Badge>}
        <span className="badge b-gray">{tf('probD.occurrences', lang, { n: fmtInt(group.occurrences) })}</span>
        <span className="spacer" />
        <ShareButton copiedLabel={tl('exc.trace.copied', lang)} />
        {isAdmin && (state === 'new' || state === 'regressed' || state === 'acknowledged') && (
          <>
            {state !== 'acknowledged' && <Button variant="secondary" onClick={() => act('acknowledged')}
              loading={acting === 'acknowledged'} disabled={acting !== null}>{tl('probD.ack', lang)}</Button>}
            {/* v0.10.1323 — Exceptions tablosunun satır eylem kolonu kalktı; oradaki
                acknowledged → new "Reopen" (ack'i geri al) yalnız satırdaydı, artık burada. */}
            {state === 'acknowledged' && <Button variant="secondary" onClick={() => act('new')}
              loading={acting === 'new'} disabled={acting !== null}>{tl('probD.reopen', lang)}</Button>}
            <Button variant="secondary" onClick={() => act('ignored')}
              loading={acting === 'ignored'} disabled={acting !== null}>{tl('probD.ignore', lang)}</Button>
            <Button variant="primary" onClick={() => act('resolved')}
              loading={acting === 'resolved'} disabled={acting !== null}>{tl('probD.resolve', lang)}</Button>
          </>
        )}
        {isAdmin && (state === 'resolved' || state === 'ignored') && (
          <Button variant="secondary" onClick={() => act('new')}
            loading={acting === 'new'} disabled={acting !== null}>{tl('probD.reopen', lang)}</Button>
        )}
      </div>

      {/* v0.10.2129 (Problems sadeleştirme S9; operatör kararı 2026-11-13:
          exception detayı KLASİK kalır) — yalnız üstüne alarm/anomali
          detayıyla aynı tek satır üst veri (Servis · Ekip · SRE · Tür · Ne
          zamandır · İlgilenen). Altındaki klasik düzen (tip + mesaj, standart
          kartlar, servis/ekip çipleri, sıklık grafiği, stack) dokunulmadı. */}
      <ExceptionMeta group={group} state={state} oraLabel={ora ? oraLabel : undefined} />

      {/* Exception header (no card) */}
      <div className="mono" style={{ fontSize: 13.5, fontWeight: 700, color: 'var(--err)', marginBottom: 4, wordBreak: 'break-all' }}>
        {group.type}
      </div>
      {/* v0.10.1398 (operatör: "Çok uzun bir exception geldiğinde tüm sayfayı
          kaplıyor") — mesaj gömülü yığından önce + 320 karakterde kesilir; tam
          metin title'da ve "Tamamı" ile; yığın zaten aşağıdaki Stack trace kartında. */}
      <div className="mono" title={headline.cut ? group.message : undefined}
        style={{ color: 'var(--text2)', fontSize: 13, marginBottom: 16, wordBreak: 'break-word', whiteSpace: msgOpen ? 'pre-wrap' : undefined }}>
        {msgOpen ? group.message : (headline.text || '—')}
        {headline.cut && (
          <Button variant="ghost" size="xs" onClick={() => setMsgOpen(o => !o)} style={{ marginLeft: 6 }}>
            {tl(msgOpen ? 'exc.msg.less' : 'exc.msg.more', lang)}
          </Button>
        )}
      </div>

      {/* v0.10.1529 (Problem standardı R2) — standart kartlar + neden/bağlam/
          sonraki adım; başlık exception tipi olarak yukarıda kalır (showTitle=false). */}
      <ProblemStandardHeader stdRef={`exception:${group.fingerprint}`} showTitle={false} />

      {/* Meta chips */}
      <div className="meta-row" style={{ marginBottom: 18 }}>
        {/* v0.9.740 (operatör): servis adı TIKLANABİLİR + ug/sy rozetleri. */}
        {/* v0.9.860 (UX denetimi K1) — grubun kendi penceresi (ilk→son
            görülme) linke biner: aksi hâlde servis sayfası "şimdi" ile
            açılır ve exception'ın izi görünmez. */}
        {ora && isSyntheticOracleService(group.service) ? (
          // v0.10.1092 — servisi çözülemeyen Oracle grubu: sentetik ad, link yok.
          <span className="chip" title={tl('exc.svc.unresolved', lang)}>
            <span className="k">{tl('probD.chip.service', lang)}</span><b className="mono">{group.service}</b>
          </span>
        ) : (
          <EntityLink to={{ kind: 'service', name: group.service, opts: { range: { fromNs: group.firstSeen, toNs: group.lastSeen } } }}
            className="chip" style={{ textDecoration: 'none' }}
            title={tl('exc.svc.open', lang)}>
            <span className="k">{tl('probD.chip.service', lang)}</span><b className="mono" style={{ color: 'var(--accent2)' }}>{group.service}</b>
          </EntityLink>
        )}
        {ora && group.message && (
          <span className="chip" title={tl('exc.ora.op.title', lang)}><span className="k">{tl('exc.ora.op', lang)}</span><b className="mono">{group.message}</b></span>
        )}
        {!(ora && isSyntheticOracleService(group.service)) && <TeamChips service={group.service} />}
        {/* v0.10.734 (operatör: "pencere boyu yazmasına gerek var mı, open/closed
            yeter") — first seen / last seen çipleri KALKTI; durum rozeti şeritte,
            pencerenin kendisi Occurrences grafiğinde ve servis linkinde yaşıyor. */}
      </div>

      {/* v0.9.415 — arka plan ExceptionExplainer'ın proaktif kök-sebep
          özeti (P1 gruplara otomatik dolar; problems'taki ai_summary
          bloğunun ikizi). Explain butonu yine durur — taze soruşturma. */}
      {group.aiSummary && (
        <div style={{
          fontSize: 12, color: 'var(--text2)', marginBottom: 12,
          padding: '8px 10px', borderRadius: 'var(--radius-sm)',
          background: 'var(--accent-soft)',
          borderLeft: '2px solid var(--accent)',
        }}>
          {/* v0.9.696 — pre-wrap KALKTI: RenderedMarkdown zaten <p>/<ul>
              üretiyor, ikisi birlikte satır aralarını ikiye katlıyor
              (v0.9.641'de CopilotExplain'de öğrenildi). */}
          <AiGeneratedMark /> <OrigLang block><RenderedMarkdown text={group.aiSummary} /></OrigLang>
        </div>
      )}

      {/* v0.9.414 (operatör istegi) — exception kök-sebep: backend örnek
          trace + trace loglarını + deploy penceresini otomatik toplar;
          kanıt trace'leri sağdaki örnek satırlarını kutular. */}
      {/* v0.9.477 — cevap tek sağ AI çekmecesinde (?ai=exception:<fp>);
          kanıt trace'leri window köprüsüyle gelip örnek satırlarını
          kutulamaya devam ediyor. */}
      <div style={{ marginBottom: 16 }}>
        {/* v0.10.1326 (operatör) — görünen ad "Ask CoSRE" / "CoSRE’ye sor"
            (Trace'teki düğmeyle aynı i18n anahtarı); davranış aynı:
            ?ai=exception:<fp>.
            v0.10.593 (operatör) — Trace'teki "Explain this trace" ile AYNI:
            sayfanın tek ana eylemi, dolu aksan (emphasis strong). İki yüzeyde
            iki farklı ağırlık, aynı işi yapan düğmeyi iki ayrı şey gibi
            gösteriyordu. */}
        <AIExplainButton subject={{ kind: 'exception', id: group.fingerprint }} emphasis="strong"
          label={<><IconSparkles /> <span style={{ marginLeft: 6 }}>{tr('ai.askCosre')}</span></>} />
      </div>
      {/* CoSRE öğrenme Faz 3 — çözülmüş grubun vaka kaydı (taslak → tek tık onay). */}
      <IncidentCaseCard source="exception" sourceId={group.fingerprint} />

      {/* v0.9.432 (operatör kararı) — AIAnalysisPanel bu sayfadan
          KALDIRILDI: "Explain root cause" (v0.9.414, exception'a özgü
          trace+log soruşturmalı) ile yan yana iki AI affordance'ı kafa
          karıştırıyordu; servis-bağlamlı genel analiz Service
          sayfasında yaşamaya devam ediyor. */}

      {/* Occurrences over time — real server-side, gap-filled COUNT over the
          group's whole window (v0.8.309). */}
      <div className="card" style={{ marginBottom: 16 }}>
        <div className="ov-card-h">
          <h3>{tl('probD.occ.title', lang)}</h3>
          <span className="ov-sub">{occAll.length ? occSummary(group.occurrences, occAll, occState) : tf('probD.occ.total', lang, { n: fmtInt(group.occurrences) })}</span>
        </div>
        <div className="ov-card-b">
          {occ.length === 0 ? (
            /* v0.9.858 (UX denetimi K6) — hata "No occurrences to chart."
               oluyordu: sorgu düştüğünde grup hiç patlamamış gibi
               okunuyordu. */
            occQ.isError ? (
              <QueryErrorInline
                text={tf('probD.occ.err', lang, { detail: occQ.error instanceof Error ? ` — ${occQ.error.message}` : '' })}
                onRetry={() => occQ.refetch()} />
            ) : (
              <div style={{ color: 'var(--text3)', fontSize: 12 }}>
                {occQ.isLoading ? tl('probD.loading', lang) : tl('probD.occ.empty', lang)}
              </div>
            )
          ) : (
            /* v0.10.734 (operatör: "histogramda da zaman olsun, zaman çizelgesi
               yok gibi") — 110 → 140 px: x ekseni etiketlerine yer; her tik
               tarih+saat (fmtOccTick), gün sınırı beklemez. */
            <TimeChart times={occTimes} series={occSeries} height={160} xMarks={occXMarks}
              countBars={OCC_COUNT_BARS} yAxisLeft hideLegend
              xRange={occXRange} fmtX={fmtOccTick} leftInteger
              fmtTipX={sec => occSpanText(sec - bars.step / 2, bars.step)}
              onBrush={(fromMs, toMs) => setZoomMs({ from: fromMs, to: toMs })}
              onZoomReset={() => setZoomMs(null)} />
          )}
        </div>
      </div>

      {/* Stack trace (left) · Sample traces (right). minWidth:0 on the columns
          so the long Java stack frames don't force the left column past 1.4fr
          (the v0.8.61 ratio fix — stack trace forced into the left column;
          v0.10.1079: oran 1.4fr/1fr → eşit, operatör isteği). */}
      {/* v0.9.983 (D5.2 / A1) — oran satır içiydi ve satır-içi stili
          `@media` YENEMEZ, dolayısıyla 366px'lik telefonda bu ızgara
          210px + 140px iki kolona çöküyordu (stack trace 210px'lik bir
          kolonda monospace). Değerler AYNEN sınıfa taşındı; masaüstü
          görünümü bit bit aynı, yalnız <640px'te tek kolona iniyor. */}
      <div className="pd-cols pd-cols-11">
        {/* Stack trace — v0.10.1092: Oracle grubunda Oracle kırılımı (satır stack taşımaz). */}
        {ora ? <OracleGroupPanel group={group} samples={samples} /> : (
        <div className="card" style={{ minWidth: 0 }}>
          <div className="ov-card-h">
            <h3>{tl('probD.stack', lang)}</h3>
            <span className="ov-sub">{tl('probD.stack.sub', lang)}{stackLines.length > 0 ? ` · ${tf('exc.stack.lines', lang, { n: stackLines.length })}` : ''}{linkRef}</span>
            <span className="ov-right">
              <Button variant="secondary" size="sm" onClick={copyStack} disabled={!stack}>
                {copied ? tl('exc.trace.copied', lang) : tl('probD.copy', lang)}
              </Button>
            </span>
          </div>
          <div className="ov-card-b" style={{ background: 'var(--bg2)', borderRadius: '0 0 8px 8px' }}>
            {stackLines.length === 0 ? (
              // v0.9.795 — stack kutusu örneklerden beslenir, o yüzden
              // örnek YOKKEN "No stack trace on the sampled occurrences"
              // demek yanlış-boş: taranmış örnek yoktu ki. Örnek varken
              // (hepsinin stack'i boşsa) eski dürüst mesaj kalır.
              /* v0.9.858 (UX denetimi K6) — örnek sorgusunun hatası
                 "No sample traces." olarak sunuluyordu. */
              samplesQ.isError ? (
                <QueryErrorInline
                  text={tf('probD.samples.err', lang, { detail: samplesQ.error instanceof Error ? ` — ${samplesQ.error.message}` : '' })}
                  onRetry={() => samplesQ.refetch()} />
              ) : (
                <div style={{ color: samples.length === 0 && emptyNote.warn ? 'var(--warn)' : 'var(--text3)', fontSize: 12 }}>
                  {samplesQ.isLoading ? tl('probD.loading', lang)
                    : samples.length === 0 ? emptyNote.text
                    : tl('probD.stack.none', lang)}
                </div>
              )
            ) : (
              /* v0.10.735 — katlı altküme (ilk N satır) aynı indeksleri taşır;
                 frame künyesi tam metinden, süs yalnız görünen satırlara. */
              <StackTrace stack={shownStackLines.join('\n')}
                frames={framed?.frames}
                warning={framed?.revisionWarning}
                verified={framed?.revision?.verified === true}
                headClass="ex-head-line" />
            )}
          </div>
          {stackLines.length > STACK_FOLD_AT && (
            <div className="ex-fold">
              <Button variant="secondary" size="sm" onClick={() => setStackOpen(o => !o)}
                aria-expanded={!stackFolded}
                title={tl(stackFolded ? 'exc.fold.open.title' : 'exc.fold.close.title', lang)}>
                {stackFolded ? `▾ ${tf('exc.fold.more', lang, { n: stackLines.length - STACK_FOLD_SHOW })}` : `▴ ${tl('exc.fold.less', lang)}`}
              </Button>
              <span className="ex-fold__note">{stackFolded ? tf('exc.fold.first', lang, { n: STACK_FOLD_SHOW }) : tf('exc.stack.lines', lang, { n: stackLines.length })}{tl('exc.fold.copy', lang)}</span>
            </div>
          )}
        </div>
        )}

        {/* v0.10.734 (operatör onaylı mockup a42a0b31: "pod ismi üste,
            occurrences ile stack trace adasına gelebilir") — sağ kolon: Pods ·
            nodes ÜSTTE, Sample traces altında. v0.10.173 paneli en alta almıştı
            (12 pod'luk tablo sayfayı itiyordu); o kaygı panelde korunuyor:
            ilk 8 pod + "tümü (N) ▸", iç kaydırma yok. */}
        {/* v0.10.737 (operatör: "biraz kayma var") — sağ kolon flex sütun, gap
            ızgarayla aynı (14); kartların üstü Stack trace kartıyla aynı hizada. */}
        <div style={{ minWidth: 0, display: 'flex', flexDirection: 'column', gap: 14 }}>
        {!ora && <ExceptionPodsPanel fingerprint={group.fingerprint} service={group.service} groupOccurrences={group.occurrences} />}
        {/* Sample traces */}
        <div className="card" style={{ minWidth: 0 }}>
          <div className="ov-card-h"><h3>{tl('probD.samples', lang)}</h3>{samples.length > 0 && <span className="ov-sub">{Math.min(samples.length, 14)}{samples.length > 14 ? ` / ${samples.length}` : ''}</span>}
            <span className="ov-right"><LinkButton onClick={() => { setAllMounted(true); setAllOpen(true); }} title={tl('excAll.openTitle', lang)}>{tl('excAll.open', lang)}</LinkButton></span>
          </div>
          {allMounted && (
            <Suspense fallback={null}>
              <ExceptionSamplesSheet fingerprint={group.fingerprint} open={allOpen} onOpenChange={setAllOpen} />
            </Suspense>
          )}
          <div className="table-wrap">
            {/* v0.10.945 — statik tablo (T1): başlıksız kompakt örnek listesi, en çok 14 satır,
                sıra sunucunun; DataTable'a göç başlık satırı ekler (görsel), bu dilimde değil.
                v0.10.977 — statik tablo durumu (T12, P-2): yükleniyor / boş / tavan
                uyarısı tek DataTableState; colSpan = satırdaki 3 hücre (başlık yok). */}
            <table>
              <tbody>
                {(samplesQ.isLoading || samples.length === 0) && <DataTableState colSpan={3} {...samplesState} />}
                {/* v0.10.1104 (operatör: "traceidler mouse orta clickle yeni sekmede
                    açmıyor") — satır ExceptionSampleRow'a taşındı: trace id gerçek
                    <a href> (orta/Ctrl/⌘-tık), Coremetry'de olmayan Oracle trace'i
                    linksiz + "Coremetry'de yok". */}
                {(ora ? openableFirst(samples) : samples).slice(0, 14).map((s, i) => (
                  <ExceptionSampleRow key={i} s={s} isEv={!!s.traceId && evTraces.includes(s.traceId)} />
                ))}
              </tbody>
            </table>
          </div>
        </div>
        {/* v0.10.1032 (operatör: "Anomali ve alert rule'lara girdiğimde drawer
            çıkıyor. Exception gibi detay gözükmüyor.") — öğretme düğmeleri
            exception detayında da. Exception satırı hiçbir zaman çekmeceye
            açılmadığı için v0.10.1015'ten beri bir exception arayüzden "problem
            değil" diye İŞARETLENEMİYORDU. Klasik düzen değişmez: sağ kolonun
            dibinde küçük bir kart. "Problem değil" satırı varsayılan kuyruktan
            çıkarır → listeye dönülür (çekmecenin kendini kapatmasının ikizi).
            Kompakt biçim (inceleme: tek satır, tek kısa cümle). */}
        <div className="card" style={{ minWidth: 0 }}>
          <div className="ov-card-h"><h3>{tl('exc.triage', lang)}</h3></div>
          <div className="ov-card-b">
            <ProblemVerdictActions subject={exceptionVerdictSubject(group)} compact
              onDone={next => { if (next === 'noise') onBack(); }} />
          </div>
        </div>
        </div>
      </div>
    </PageShell>
  );
}

// ProblemTriage — v0.10.1032 (operatör: "Anomali ve alert rule'lara girdiğimde
// drawer çıkıyor. Exception gibi detay gözükmüyor."). Alarm kuralı satırı artık
// çekmece yerine bu tam sayfayı açıyor; çekmecenin triyaj eylemleri buraya
// taşındı ki hiçbir yetenek kaybolmasın. Yazan düğmeler editor/admin'e; viewer
// atananı ve kararı SALT OKUNUR görür (değişmez #7).
// v0.10.1032 (inceleme: "Triyaj bloğu çok büyük") — kutu ve paragraf YOK.
//
// v0.10.2126 (Problems sadeleştirme S6; operatör kararı 2026-11-13) — eylemler
// "Ben ilgileniyorum" · "Problem değil". "Ben ilgileniyorum" = onayla (açıksa
// POST /acknowledge) + kendine ata (PATCH /assignee kendi kimliğinle); üst
// şeritteki ayrı "Acknowledge" kalktı (bunu kapsıyor). Alarm probleminde
// "Çözüldü" YOK: yaşam döngüsü kural motorunda. Sunucu kapısı değişmedi: iki
// uç da bugün editor+ (auth.RequireAnyRole(editorRoles)), ikisi de audit yazar
// (problem.acknowledge, problem.assign). Başkasına atama "Başkasına ata…"
// (prompt; boş = atamayı kaldır) bugünkü kapısıyla kalır. Atanan kişi artık
// üst veri satırında (İlgilenen), burada tekrar basılmaz.
function ProblemTriage({ problem, isAdmin, onBack, onChanged }: {
  problem: Problem;
  isAdmin: boolean;
  onBack: () => void;
  onChanged: () => void;
}) {
  const qc = useQueryClient();
  const { user } = useAuth();
  const lang = useLang(); // v0.10.2284
  const tr = useT();
  const [busy, setBusy] = useState<'claim' | 'assign' | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const assignee = problem.assignee ?? '';
  const me = claimIdentity(user);
  const claimed = !!me && assignee === me && problem.status !== 'open';
  const canClaim = isAdmin && !!me && problem.status !== 'resolved' && !claimed;
  const run = async (kind: 'claim' | 'assign', fn: () => Promise<unknown>) => { // i18n-exempt: type parameter, not text
    setBusy(kind); setErr(null);
    try {
      await fn();
      onChanged();
      // Kuyruğun İlgilenen kolonu ve sayaç da tazelensin.
      void qc.invalidateQueries({ queryKey: keys.inbox.all });
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(null);
    }
  };
  const onClaim = () => run('claim', async () => {
    if (problem.status === 'open') await api.acknowledgeProblems([problem.id]);
    if (assignee !== me) await api.setProblemAssignee(problem.id, me);
  });
  const onAssign = () => {
    const v = window.prompt(tl('pd.triage.prompt', lang), assignee);
    if (v === null) return;
    const next = v.trim();
    if (next === assignee) return;
    void run('assign', () => api.setProblemAssignee(problem.id, next));
  };
  return (
    <div className="pd-triage" role="group" aria-label={tl('pd.triage.aria', lang)}>
      {/* Operatör, 2026-12-31: CoSRE'ye sor başlığın hemen altında, ilk sırada. */}
      <AIExplainButton subject={{ kind: 'problem', id: problem.id }} emphasis="strong" title={tr('ai.askCosre')}
        label={<><IconSparkles /> <span>{tr('ai.askCosre')}</span></>} />
      {canClaim && (
        <Button variant="secondary" size="sm" loading={busy === 'claim'} disabled={busy !== null}
          onClick={() => { void onClaim(); }}>
          {tl('pd.triage.claim', lang)}
        </Button>
      )}
      {claimed && <span className="pd-triage__k">{tl('pd.triage.mine', lang)}</span>}
      {isAdmin && (
        <Button variant="secondary" size="sm" loading={busy === 'assign'} disabled={busy !== null}
          onClick={onAssign}>
          {tl('pd.triage.assign', lang)}
        </Button>
      )}
      {err && <span role="alert" className="field-error">{tf('pd.triage.err', lang, { err })}</span>}
      <span className="pd-triage__sep" aria-hidden="true">·</span>
      <ProblemVerdictActions subject={problemVerdictSubject(problem)} compact
        onDone={next => { if (next === 'noise') onBack(); }} />
    </div>
  );
}

/** "Ben ilgileniyorum"un yazdığı kimlik: e-posta, yoksa kullanıcı adı (Inbox
 *  AssigneeCell e-posta yazar; e-postasız LDAP hesabı da üstlenebilsin). */
function claimIdentity(user: { email?: string; username?: string } | null | undefined): string {
  return (user?.email || user?.username || '').trim();
}

// ProblemTimelineList — v0.10.2127 (S7): "Problem timeline" satırları tek
// yerde; sağ sütunun "Kısa geçmiş"i ilk `limit` satırı (en çok 5), Teknik
// kanıttaki tam liste hepsini çizer. Tam listenin rollout satırları kök neden
// panelinin okumasından gelir (panel de Teknik kanıtta).
// 2026-12-31 — kısa liste değişiklikleri KENDİSİ okur (`changes`,
// ./problemHistory); sınır yalnız değişiklik satırlarını keser, "Tespit edildi"
// ve "Çözüldü" hep durur.
function ProblemTimelineList({ problem, rollouts = [], changes, limit, kind }: {
  problem: Problem; rollouts?: RolloutEvidence[]; changes?: AnnotationItem[] | null; limit?: number;
  /** v0.10.2300 (S3) — std.kind: yerleşik kural adının EN görünümü. */
  kind?: string;
}) {
  const lang = useLang(); // v0.10.2284
  const titleV = problemTitleView(problem, kind, lang);
  const resolved = problem.status === 'resolved' && !!problem.resolvedAt;
  const own = problem.recentDeploy ?? problem.priorDeploy;
  const fixed = 1 + (resolved ? 1 : 0) + (own ? 1 : 0);
  const changeText = (a: AnnotationItem) => a.title.replace(/^(rollout ↻|deploy) /, '');
  const change = (a: AnnotationItem) => (
    <li key={`${a.kind}-${a.ts}-${a.version ?? ''}`} data-change={a.kind}>
      <b>{tl(a.kind === 'rollout' ? 'probD.tl.rollout' : 'probD.tl.deploy', lang)}</b>{' '}
      {a.version && <code className="mono">{a.version}</code>}
      {!a.version && changeText(a)}
      <span className="mono pd-tl-ts">{fmtStartedTs(a.ts)}</span>
    </li>
  );
  const { early, late, after } = splitHistory(historyChanges(changes, problem, (limit ?? Infinity) - fixed), problem);
  const items: ReactElement[] = [
    ...early.map(change),
    ...rollouts.map(ev => (
      <li key={`${ev.clusterId}/${ev.namespace}/${ev.workload}@${ev.revision}`} className={ev.band === 'high' ? 'warn' : ''}>
        <b>{tl('probD.tl.rollout', lang)}</b>{' '}
        <Link to={rolloutEvidenceHref(ev)} className="mono" title={ev.reason}>
          {ev.namespace}/{ev.workload}{ev.imageTag ? ` → ${ev.imageTag}` : ''}
        </Link>
        {/* v0.10.922 (sade palet adım 1) — POD bir eşleşme TÜRÜ (kategori),
            sapma değil: nötr. Satırın önemi zaten li.warn noktasında. */}
        {ev.matchedBy === 'pod' && <span className="badge b-gray pd-tl-tag">{tl('probD.tl.pod', lang)}</span>}
        <span className="mono pd-tl-ts">{fmtStartedTs(ev.startedAtNs)}</span>
      </li>
    )),
  ];
  if (problem.recentDeploy) {
    items.push(
      <li key="deploy" className="warn">
        <b>{tl('probD.tl.deploy', lang)}</b>{problem.recentDeploy.version && <> <code className="mono">{problem.recentDeploy.version}</code></>}
        <span className="mono pd-tl-ts">{fmtStartedTs(problem.startedAt - problem.recentDeploy.ageSeconds * 1e9)}</span>
      </li>,
    );
  } else if (problem.priorDeploy) {
    // v0.10.1054 — yinelenen kuralın "olası neden" saymadığı deploy NÖTR kalır.
    items.push(
      <li key="prior-deploy" data-prior-deploy title={tl('pd.tl.priorDeploy', lang)}>
        <b>{tl('probD.tl.deploy', lang)}</b>{problem.priorDeploy.version && <> <code className="mono">{problem.priorDeploy.version}</code></>}
        <span className="mono pd-tl-ts">{fmtStartedTs(problem.startedAt - problem.priorDeploy.ageSeconds * 1e9)}</span>
      </li>,
    );
  }
  items.push(...late.map(change));
  items.push(
    <li key="detected" className="err">
      <b>{tl('probD.tl.detected', lang)}</b> — {titleV.orig ? <OrigLang>{titleV.text}</OrigLang> : titleV.text}
      <span className="mono pd-tl-ts">{fmtStartedTs(problem.startedAt)}</span>
    </li>,
  );
  items.push(...after.map(change));
  if (resolved) {
    items.push(
      <li key="resolved" className="ok">
        <b>{tl('probD.tl.resolved', lang)}</b>
        <span className="mono pd-tl-ts">{fmtStartedTs(problem.resolvedAt!)}</span>
      </li>,
    );
  }
  return <ul className="pb-tl">{items}</ul>;
}

/** "Kısa geçmiş": en çok 5 satır; okuma sürerken ve başarısızken bunu söyler. */
function ProblemRecentHistory({ problem, kind }: { problem: Problem; kind?: string }) {
  const lang = useLang();
  const h = useProblemHistory(problem, !hostServiceProblem(problem, lang));
  return (
    <>
      <ProblemTimelineList problem={problem} changes={h.items} limit={5} kind={kind} />
      {h.loading && <div className="pd-pivot-note" role="status">{tl('pd.recent.loading', lang)}</div>}
      {h.failed && (
        <div className="pd-pivot-note" role="status">
          {tl('pd.recent.failed', lang)}{' '}
          <Button variant="secondary" size="sm" onClick={h.retry}>{tl('pd.host.retry', lang)}</Button>
        </div>
      )}
    </>
  );
}

// AlertDetailBoxes — v0.10.2127 (Problems sadeleştirme S7). Dört kısa kutu;
// metinler ./alertDetailBoxes (SAF, deterministik, tablo testli). "Olası
// neden" hipotez yoksa / güven %50 altındaysa HİÇ çizilmez; "Kimi etkiliyor"
// öznesiz problemde çizilmez. "CoSRE'ye sor" mevcut AIExplainButton yolu
// (s.copilotExplain; model kapalıyken düğme kendini gizler) — yeni AI yüzeyi
// yok. Bağlantılar bugünkü "Correlated signals" üreticilerinin aynısı.
function AlertDetailBoxes({ problem, std, window: win, dbHealthLinks, svcSlowLinks }: {
  problem: Problem;
  std?: ProblemStandard | null;
  window: { fromNs: number; toNs: number };
  dbHealthLinks: ReturnType<typeof dbHealthPivots>;
  svcSlowLinks: ReturnType<typeof svcSlowdownPivots>;
}) {
  const tr = useT();
  const lang = useLang(); // v0.10.2284 — kutu metinleri lib/i18n pd.box.* / pd.text.* (TR aynı)
  // v0.10.2510 — "Ne oluyor" tek düz cümle + başlangıç / süre; dedektör sözlüğü
  // (ML kural adı, ham metrik, değer / eşik, kanıt, öncelik gerekçesi) altındaki
  // KAPALI "Ayrıntılar"da. ML Problem'inde "Kimi etkiliyor" sayı tekrarlamaz.
  const hs = hostServiceProblem(problem, lang);
  const plain = alertPlainWhat(problem, std, lang);
  const nameV = problemTitleView(problem, std?.kind, lang).text;
  const details = hs ? [] : alertDetailLines(problem, std, nameV, plain, lang);
  const who = hs ? hs.who : plain ? alertWhoPlainText(problem, std, lang) : alertWhoText(problem, std, lang);
  const cause = alertCause(problem, lang);
  // Şüphelinin kendi sayfası (problem penceresiyle); öznesi sunucu olan Problem'in kendisi servis sayfası taşımaz.
  const self = cause?.suspect === problem.service;
  const suspect = cause && !(hs && self) ? causeTarget(cause.suspect, win) : null;
  const kind = subjectKind(problem.service, problem.kind);
  const thr = latencyThresholdMs(problem);
  const lag = std?.lag && problem.service ? lagProblemLinks(problem.service, std.lag, win) : null;
  return (
    <>
      <Sect title={tl('pd.box.what', lang)}>
        <p className="pd-box-text" data-testid="box-what">{hs ? `${hs.what} ${plainWhen(problem, std, lang)}`.trim() : alertWhatPlainText(problem, std, plain, lang, Date.now(), nameV)}</p>
        {details.length > 0 && (
          <details data-testid="box-what-details" className="pd-pivot-note">
            <summary>{tl('pd.plain.details', lang)}</summary>
            {details.map((d, i) => <div key={i}>{d}</div>)}
          </details>
        )}
        {/* v0.10.2163 (Davis tarzı tek Problem D4) — bu Problem'e birleşen
            olayların kısa çizelgesi (≤5 satır); üyesi yoksa hiçbir şey çizmez. */}
        <ProblemEventTimeline problemId={problem.id} />
      </Sect>
      {who && (
        <Sect title={tl('pd.box.who', lang)}>
          <p className="pd-box-text" data-testid="box-who">{who}</p>
        </Sect>
      )}
      {cause && (
        <Sect title={tl('pd.box.cause', lang)} sub={cause.confidence}>
          <p className="pd-box-text" data-testid="box-cause">
            {cause.before}{suspect && <EntityLink to={suspect.to}>{cause.label}</EntityLink>}{!suspect && cause.label}{cause.after}
          </p>
        </Sect>
      )}
      <Sect title={tl('pd.box.do', lang)}>
        {cause && suspect && !self && (
          <SignalLink to={suspect.href} label={tf('pd.box.suspectPage', lang, { s: cause.label })} sub={tl('pd.box.svcPage.sub', lang)} />
        )}
        {hs ? (
          <SignalLink to={hs.href} label={tl(hs.host ? 'pd.box.hostPage' : 'pd.box.hostList', lang)} sub={tl(hs.host ? 'pd.box.hostPage.sub' : 'pd.box.hostList.sub', lang)} />
        ) /* i18n-exempt: ternary chain, not text */ : dbHealthLinks ? (<>
          <SignalLink to={dbHealthLinks.databaseHref} label={tl('pd.box.dbPage', lang)} sub={tl('pd.box.window', lang)} />
          <SignalLink to={dbHealthLinks.errorTracesHref} label={tl('pd.box.dbErrTraces', lang)} sub={tl('pd.box.dbErrTraces.sub', lang)} />
        </>) /* i18n-exempt: ternary chain, not text */ : lag ? (<>
          <SignalLink to={lag.messagingHref} label={tl('pd.box.messaging', lang)}
            sub={std?.lag?.topic ? tf('pd.box.messaging.sub', lang, { t: std.lag.topic }) : tl('pd.box.window', lang)} />
          {lag.chartHref && <SignalLink to={lag.chartHref} label={tl('pd.box.lagChart', lang)} sub={tl('pd.box.lagChart.sub', lang)} />}
          <SignalLink to={serviceHref(problem.service, { range: win })} label={tl('pd.box.svcPage', lang)} sub={tl('pd.box.svcPage.sub', lang)} />
        </>) /* i18n-exempt: ternary chain, not text */ : kind === 'service' ? (<>
          {svcSlowLinks
            ? <SignalLink to={svcSlowLinks.slowTracesHref} label={tl('pd.box.slow', lang)} sub={tf('pd.box.slow.sub', lang, { ms: Math.round(svcSlowLinks.slowMinMs) })} />
            : thr !== null
              ? <SignalLink to={slowTracesHref(problem.service, thr, win)} label={tl('pd.box.slow', lang)} sub={tf('pd.box.slowThr.sub', lang, { ms: Math.round(thr) })} />
              : <SignalLink to={tracesPivotHref({ window: win, service: problem.service, hasError: true, rootOnly: false })}
                  label={tl('pd.box.errTraces', lang)} sub={tl('pd.box.svcWindow', lang)} />}
          <SignalLink to={logsHref({ window: win, service: problem.service, severity: 17 })}
            label={tl('pd.box.logsErr', lang)} sub={tl('pd.box.svcWindow', lang)} />
          <SignalLink to={serviceHref(problem.service, { range: win })} label={tl('pd.box.svcPage', lang)} sub={tl('pd.box.svcPage.sub', lang)} />
        </>) : (
          <div className="pd-pivot-note">
            {tl(kind === 'external' ? 'pd.box.extNote' : 'pd.box.dbNote', lang)}
          </div>
        )}
        {problem.runbookUrl && (
          <SafeHref href={problem.runbookUrl} className="pd-act-link">{tl('probD.runbookLink', lang)}</SafeHref>
        )}
      </Sect>
    </>
  );
}

// ── Firing alert-problem detail (ex-TriageDrawer, now full page) ────────────

export function AlertProblemDetail({ problem, isAdmin, onBack, onChanged }: {
  problem: Problem;
  isAdmin: boolean;
  onBack: () => void;
  onChanged: () => void;
}) {
  useEscBack(onBack);
  const lang = useLang(); // v0.10.2284 — Türkçe metinler lib/i18n pd.* (TR aynı)
  // v0.10.1055 (operatör: "Okdir") — terfi ("anomaly-auto:") ve küme
  // ("anomaly-cluster:") Problem'leri de ANOMALY rozeti taşır; tek yüklem.
  const isAnomaly = isAnomalyProblem(problem.ruleId);
  const mlGroupHref = mlGroupProblemHref(problem.ruleId); // v0.10.2053 (D4)
  const endNs = problem.resolvedAt || Date.now() * 1e6;
  // v0.10.2126 (S6) — başlık cümlesi; ProblemStandardHeader ile AYNI anahtar.
  const std = useProblemStandard(`problem:${problem.id}`).data;
  // v0.10.2300 (S3) — öncelik gerekçesi ve yerleşik kural adı EN'de anahtardan / std.kind'dan (TR aynen).
  const prV = prioReasonView(problem.priorityReason, detailPrioReasonMsg(problem.priorityReason, std), lang);
  const titleV = problemTitleView(problem, std?.kind, lang);

  // v0.9.860 (UX denetimi K1) — problem penceresi, servis/pod pivotları için
  // (logs/traces linkleriyle AYNI sınırlar; ns cinsinden).
  //
  // v0.9.966 — sınırlar lib/serviceHref.eventLifespanWindow'a çıkarıldı:
  // /problems listesi, /anomalies akışı ve /incident aynı pencereyi
  // kuruyordu ve dördü elle senkron tutuluyordu. Detay ile listenin farklı
  // saate bakması, tam da bu ailenin önlemek için var olduğu hata.
  // A row with no usable startedAt is broken, not zero-length — the helper
  // returns undefined rather than pinning a window at the epoch, and the
  // page falls back to the same shape anchored on the end it does know.
  // v0.10.243 — Problem↔Rollout D3: RootCausePanel'in /rootcause yanıtından
  // rollout kanıtı; zaman çizgisine "Rollout" işareti (ikinci istek yok).
  const [rcRollouts, setRcRollouts] = useState<RolloutEvidence[]>([]);
  useEffect(() => { setRcRollouts([]); }, [problem.id]);
  // v0.10.2510 — ölçüm grafiğindeki soluk bölge: Problem'in KENDİ penceresi (başlangıç → bitiş / şimdi).
  const chartWindow = useMemo(() => ({ fromNs: problem.startedAt, toNs: problem.resolvedAt || Date.now() * 1e6 }),
    [problem.startedAt, problem.resolvedAt]);
  // v0.10.2512 — düz cümle (istatistik + saklı normal) ve yan satırın kapsamı / penceresi (canlı panelle aynı kural).
  const plainTop = alertPlainWhat(problem, std, lang);
  const hs = hostServiceProblem(problem, lang); // öznesi sunucu: istek grafiği, log ve trace bağlantısı çizilmez
  const redBase = hs ? null : problemRedScope(problem, std, plainTop);
  // ML Problem'inde ana grafik aralığını bildirene dek (ya da grafik yok diyene dek) satır beklenir: tek istek.
  // Aralık Problem kimliğine bağlı tutulur (başka Problem'e geçişte eski aralık kullanılmaz;
  // sıfırlama effect'i çocuğun bildiriminden SONRA koşup onu silerdi).
  const [mainRangeOf, setMainRangeOf] = useState<{ id: string; r: { fromNs: number; toNs: number } | null } | null>(null);
  const setMainRange = useCallback((r: { fromNs: number; toNs: number } | null) => setMainRangeOf({ id: problem.id, r }), [problem.id]);
  const mainRange = mainRangeOf && mainRangeOf.id === problem.id ? mainRangeOf.r : undefined;
  // v0.10.2515 — alarm kuralı grafiği de kendi aralığını bildirir (yan satır aynı aralığı çizer).
  const waitMain = (isMLAnomalyProblem(problem.ruleId) || hasAlertMetricChart(problem)) && mainRange === undefined;
  // Yan satır yalnız ana grafik GERÇEKTEN çizildiyse o sinyali atlar: ana grafiği
  // olmayan türde (eski dedektör, yeni motor, uç nokta kuralı, silinmiş kural)
  // Problem'in kendi sinyali hiçbir yerde görünmüyordu.
  const eventsQ = useProblemEvents(problem.id); // istek grafiğiyle aynı anahtar, ek istek yok
  const requestsDrawn = eventsQ.data?.items?.some(it => requestsCapable(it.record)) ?? false;
  const redScope = redBase && { ...redBase, main: mainRange ? redBase.main : requestsDrawn ? 'errors' as const : null };
  const waitRow = waitMain || (!!redBase?.main && eventsQ.isPending);
  const liveNow = isProblemLive(problem);
  const redWindow = useMemo(() => mainRange ?? panelWindow(chartWindow.fromNs, chartWindow.toNs, liveNow, Date.now() * 1e6),
    [mainRange, chartWindow.fromNs, chartWindow.toNs, liveNow]);
  const probWindow = eventLifespanWindow(problem)
    ?? { fromNs: endNs - 60 * 60 * 1e9, toNs: endNs + 10 * 60 * 1e9 };
  // v0.9.1348 — el-yapımı log linki logsHref üreticisine indi; v0.9.1356 —
  // el-yapımı /traces linki de tracesPivotHref'e indi. Aradaki `logsFrom` /
  // `logsTo` (ms) ara değişkenleri BUNUNLA BİRLİKTE SİLİNDİ: ikisi de
  // Math.round'du ve yuvarlama pencereyi İKİ UÇTAN daraltabiliyordu, yani
  // problemin ilk/son milisaniyesindeki log ya da trace pivottan düşerdi.
  // Her iki üretici de probWindow'u DOĞRUDAN alıp floor/ceil uyguluyor,
  // dolayısıyla ms'e önceden çevrilmiş bir ara değere hiç ihtiyaç yok —
  // o değişkenlerin varlığı kusurun kendisiydi.
  //
  // v0.9.1381 — `service=` (yapısal kolon filtresi), `q=` DEĞİL.
  //
  // Buradaki eski şerh "q= bilinçli, v0.8.521 gerekçesi logsUrl.ts'te"
  // diyordu ve o gerekçe YANLIŞ GENELLEŞTİRİLMİŞTİ. v0.8.521 TRACE
  // ID'leriyle ilgiliydi: sunucunun id-şekilli bir `q`yi kolonla DA
  // eşlediği doğru (CH tarafında `isBareHexID` dalı, çıplak 32/16-hex
  // iğneyi trace_id/span_id kolonuna yükseltir). SERVİS ADI için o dalın
  // karşılığı YOK — `q` yalnız gövdede arar.
  //
  // Ölçüldü (lokal CH, 6h): `q=service.name:"x"` → 0 satır (HTTP 200,
  // hata yok); `service=x` → 535. Yani bu link sessizce boş dönüyordu ve
  // operatör "log yok" okuyordu. ClickHouse VARSAYILAN arka uç.
  const logsLink = logsHref({ window: probWindow, service: problem.service });
  // v0.10.419 (log arama denetimi C2) — hata pivotu: trace linki hasError
  // taşırken log linki seviye süzgeci taşımıyordu. EK link; mevcut "tüm
  // loglar" linki olduğu gibi kalır (davranış değişmez). 17 = ERROR+
  // (OTel severity-number tabanı, copilot_followup ile aynı sözleşme).
  const logsErrorLink = logsHref({ window: probWindow, service: problem.service, severity: 17 });
  // v0.10.449 (log arama denetimi C8 üretici yarısı) — desen pivotu: aynı
  // pencere/servis, Desenler paneli açık iner (?panel=patterns). EK link;
  // ilk iki link pinli ve dokunulmadı.
  const logsPatternsLink = logsHref({ window: probWindow, service: problem.service, panel: 'patterns' });
  const isExternal = subjectKind(problem.service, problem.kind) === 'external';
  // v0.10.1073 — db-health problemi: Databases detayı + trace pivotları (null = başka tür).
  const dbHealthLinks = dbHealthPivots(problem.ruleId, probWindow);
  // v0.10.1091 — yaygın yavaşlama: servis sayfası + Operations + yavaş trace'ler (null = başka tür).
  // Yavaş trace süzgeci ayardaki minP99Ms: grafikle AYNI dizi sorgusunun
  // cevabından (aynı anahtar → ek istek yok); Problem'in threshold'u değil.
  const svcSlowSeries = useAlertRuleSeries(
    isSvcSlowdownRule(problem.ruleId) && hasAlertMetricChart(problem) ? alertSeriesArgs(problem) : null,
    { live: isProblemLive(problem) });
  const svcSlowLinks = svcSlowdownPivots(problem, probWindow, svcSlowSeries.data?.threshold);
  // Terfi Problem'inin kaynak olayı operasyonu adlandırır (desen grafiğiyle aynı sorgu).
  const sourceEvent = useProblemSourceEvent(problem.id, (problem.ruleId ?? '').startsWith(PROMOTED_ANOMALY_RULE_PREFIX)).data?.sourceEvent;
  const traces = problemTraces(problem, problemTracesWindow(problem, probWindow),
    { std, plain: plainTop, source: sourceEvent, slowMinMs: svcSlowLinks?.slowMinMs });
  // v0.10.898 — dış SERİ Problem'i özne melezken (kind=service, gerçek servis) de
  // dış kanıt panelini alır (ruleID öneki tip sistemi; sentezleyici bu anchor'ı atlar).
  const isExtSeries = isExternal || (problem.ruleId ?? '').startsWith('anomaly:ext:');

  return (
    <PageShell>
      <div className="rb-bar">
        <Button variant="secondary" onClick={onBack} leftIcon={<ArrowLeft size={14} strokeWidth={1.75} />}>
          {tl('nav.inbox', lang)}
        </Button>
        {/* v0.10.922 (sade palet adım 1) — şiddet nötr kelime, durum tek ton
            sözlüğünden (TriageStatusBadge). v0.10.2126 (S6) — öncelik
            şeritten BAŞLIĞA taşındı ("P1 · düz cümle"); iki kez basılmaz. */}
        <span className="badge b-gray">{stateText(problem.severity, true)}</span>
        <ProblemStatusBadge status={problem.status} />
        {/* v0.10.1032 (inceleme) — görüntü kimliği (P-xxxxx) çekmecede vardı;
            satır tıkı çekmeceyi atlayınca kayboluyordu. Tıkla-kopyala, palete
            yazınca bu problem açılır. */}
        {problem.displayId && (
          <span className="badge b-gray mono" style={{ cursor: 'copy' }}
            title={tl('pd.displayId.title', lang)}
            onClick={() => { void copyToClipboard(problem.displayId!); }}>
            {problem.displayId}
          </span>
        )}
        <span className="badge b-gray mono">{problem.id.slice(0, 12)}</span>
        <span className="spacer" />
        <ShareButton copiedLabel={tl('exc.trace.copied', lang)} />
      </div>

      {/* v0.10.2126 (Problems sadeleştirme S6; mockup onayı 2026-11-13) —
          şeridin altındaki İLK şey "P1 · düz cümle" başlığı, altında tek satır
          üst veri (Servis · Ekip · Tür · Ne zamandır · İlgilenen), sonra iki
          eylem. Cümle Problems listesinin "Ne bozuk" hücresiyle AYNI sunucu
          standardından (GET /api/problem-standard, aynı sorgu anahtarı — ek
          istek yok); yüklenene ya da bulunamayana dek deterministik
          alertProblemSummary. LLM yok. Eski "ne zaman" satırı (v0.10.1054
          yineleme eki dahil) bayt bayt "Ne zamandır" öğesinde. */}
      <DetailTitle prefix={problem.priority
        ? <PriorityBadge p={problem.priority} reason={prV.text} />
        : undefined}>
        {/* v0.10.2487 (dilim 3) — liste satırıyla AYNI saf çift (problemTitle);
            EN'de manşet anahtardan, serbest metin özgün dil işaretiyle. */}
        {/* v0.10.2510 — detay başlığı kırpılmaz (iki satıra sarar); liste satırı problemTitle + tek satır ellipsis. */}
        <ProblemTitleText title={problemDetailTitle({ ...problem, std }, lang, plainTop?.sentence)} />
        {/* v0.10.2281 (S3) — nötr "sık tekrar eden" gölge çipi; sık değilse yok. */}
        <ProblemFrequentChip problemId={problem.id} />
      </DetailTitle>
      {/* v0.10.2279 (entity grafı S2) — olası köken satırı (gölge önizleme);
          bağlı küme yoksa hiçbir şey çizmez. "Olası neden" kutusu ayrı kalır. */}
      <ProblemOriginLine problemId={problem.id} />
      <AlertProblemMeta problem={problem} window={probWindow} endNs={endNs} />
      <ProblemTriage problem={problem} isAdmin={isAdmin} onBack={onBack} onChanged={onChanged} />

      {/* v0.10.2127 (Problems sadeleştirme S7; operatör kararı 2026-11-13) —
          sade detay: solda dört kısa kutu (Ne oluyor · Kimi etkiliyor · Olası
          neden · Ne yapılabilir; metin ./alertDetailBoxes, deterministik, alan
          yoksa kutu yok), sağda sıklık çizgisi + kısa geçmiş. Geri kalan HER
          bölüm (kural tanımı, eşik/ölçüm, kök neden paneli, ROOT CAUSE / insight
          şeridi, araştırma, blast radius, ilişkili sinyaller, log kanıtı,
          bildirim, runbook, açıklama, AI özeti) aşağıdaki KAPALI "Teknik
          kanıt"ta; kapalıyken mount edilmez — sayfa açılışı kök neden
          demetini (/rootcause/core + bubbleup) artık çekmez. Hiçbir bölüm
          silinmedi. */}
      {/* v0.10.2510 (operatör: "grafiksiz ve çok karışık") — ölçüm grafiği
          sayfa gövdesinin İLK bloğu, "Ne oluyor"un üstünde; grafiği olan her
          Problem türü aynı yerde okur: alarm kuralının serisi (v0.10.1064),
          başarılı / başarısız istek (v0.10.2380), terfi Problem'inin log deseni
          sayısı (v0.10.1106) ve ML Problem'inin öncü olay grafiği (yeni). Türe
          uymayan bölüm hiçbir şey çizmez. */}
      {hasAlertMetricChart(problem) && <AlertMetricChartSection problem={problem} onRange={setMainRange} />}
      <ProblemRequestsSection problemId={problem.id} problem={problem} />
      <PromotedLogPatternCount problem={problem} />
      <ProblemMeasureSection problem={problem} window={chartWindow} live={isProblemLive(problem)} stat={plainTop?.stat} normalMs={plainTop?.normalMs} onRange={setMainRange} />
      <ProblemCpuThrottleSection problem={problem} />
      {traces && (
        <div data-testid="pd-traces">
          <Link to={traces.href} className="pd-act-link">{tl(`pd.traces.${traces.kind}`, lang)} →</Link>{' '}
          <span className="pd-pivot-note">{problemTracesScope(traces, lang)}</span>
        </div>
      )}
      {/* v0.10.2512 — yan satır: servisin (ya da uç noktanın) yanıt süresi · hata oranı ·
          istek hızı; ana grafiğin sinyali tekrar çizilmez. Öznesi servis olmayan
          Problem'de mount edilmez (istek yok). */}
      {redScope && !waitRow && (
        <Suspense fallback={null}>
          <ProblemRedRow scope={redScope} window={redWindow} problemFromNs={chartWindow.fromNs} problemToNs={chartWindow.toNs} std={std} />
        </Suspense>
      )}

      <div className="pd-cols pd-cols-15">
        <div className="pd-col">
          <AlertDetailBoxes problem={problem} std={std} window={probWindow}
            dbHealthLinks={dbHealthLinks} svcSlowLinks={svcSlowLinks} />
          {/* v0.10.2388 — "Hata nerede": hata oranı Problem'inin deterministik
              kırılımları (endpoint · sürüm · exception · bağımlılık). Yalnız
              servis özneli hata oranı Problem'inde mount edilir; başka türde
              ne paket ne istek. Blok yoksa bölüm çizilmez. */}
          {breakdownCapable(problem, Date.now()) && (
            <Suspense fallback={null}>
              <ProblemBreakdownSection problem={problem} />
            </Suspense>
          )}
        </div>
        <div className="pd-col">
          <Sect title={tl('pd.recent', lang)}>
            <ProblemRecentHistory problem={problem} kind={std?.kind} />
          </Sect>
        </div>
      </div>

      {/* v0.10.2275 (entity grafı S1) — "Neden tek Problem" (gölge önizleme):
          bağ ya da bağlanmayan yoksa hiçbir şey çizmez. */}
      <ProblemGraphSection problemId={problem.id} />
      {/* v0.10.2281 (S3) — "Tekrar" (gölge; bildirim değişmedi). */}
      <ProblemRepeatSection problemId={problem.id} startedAt={problem.startedAt}
        pattern={std?.lag?.pattern && std.lag.patternDays ? { days: std.lag.patternDays, text: std.lag.pattern } : undefined} />
      {/* "Kök neden" etiketi (CoSRE doğruluk ölçümünün doğruluk
          kaynağı). Problem'in "Vaka kaydı" kartının yerini alır (aynı onaylı
          incident_cases vakası); dört kutunun (S7) altında, Teknik kanıttaki
          araştırmanın üstünde görünür kalır — boşken ekibi çözümden sonra
          doldurmaya çağırır. */}
      <RootCauseLabelCard problemId={problem.id} />

      <Sect title={tl('pd.tech', lang)} collapsible>
        {/* v0.10.1529 — standart kartlar (Etki · Ne zamandan beri · Güven ·
            Kaynak + neden/bağlam/sonraki adım); başlık yukarıda. */}
        <ProblemStandardHeader stdRef={`problem:${problem.id}`} showTitle={false} />
        {/* v0.10.562 — deterministik insight şeridi (şüpheli · ilk anomali · rollout). */}
        <ProblemInsightStrip problemId={problem.id} />
        <ProblemCoSRESection problemId={problem.id} />
        {/* v0.10.2163 — birleşen olayların tam listesi + ham değerler (üyesi yoksa bölüm yok). */}
        <ProblemEventEvidence problemId={problem.id} />
        {/* v0.10.2487 (dilim 3, denetim §1.4) — kural kimliği ve iç adlar
            kullanıcıya dönük cümlelerde değil, yalnız bu kapalı başlayan
            "Ayrıntılar" alanında (kimlik mono). */}
        <Sect title={tl('pd.details', lang)} collapsible>
          <dl className="pd-rule">
            <dt>{tl('pd.rule.name', lang)}</dt><dd>{titleV.text ? (titleV.orig ? <OrigLang>{titleV.text}</OrigLang> : titleV.text) : '—'}</dd>
            <dt>{tl('pd.rule.id', lang)}</dt><dd className="mono">{problem.ruleId || '—'}</dd>
            <dt>{tl('pd.rule.severity', lang)}</dt><dd>{stateText(problem.severity)}</dd>
          </dl>
        </Sect>
        <div className="pd-cols pd-cols-15">
          <div className="pd-col">
              <Sect title={tl('probD.rca', lang)} accent>
                {/* v0.10.1032 (inceleme) — kural adı satırı KALKTI: hemen üstteki
                    özet cümlesi kural adıyla başlıyor (ad boşsa metrikle), yani
                    satır ekranın üstünde saf bir tekrardı. ANOMALY tür etiketi
                    tekrar değil, kalır. */}
                {isAnomaly && (
                  <div style={{ fontSize: 13, marginBottom: 8 }}>
                    {/* v0.10.922 (sade palet adım 1) — ANOMALY bir tür etiketi
                        (üst veri), mavi değil nötr. */}
                    <span className="badge b-gray">{tl('probD.anomaly', lang)}</span>
                    {/* v0.10.2053 (D4) — ML grubunun açtığı Problem: gruba geri bağlantı. */}
                    {mlGroupHref && (
                      <Link to={mlGroupHref} style={{ marginLeft: 8 }} data-testid="pd-ml-group">{tl('pd.mlGroup', lang)}</Link>
                    )}
                  </div>
                )}
                {/* v0.10.230 (Influx D5) — dış kaynak öznesinde topoloji/servis
                    tabanlı analiz yok; kanıt zinciri (metrik şeridi, trace'ler,
                    pod'lar, log imzaları) D4'ün yazdığı hipotezden çizilir. */}
                {isExtSeries
                  ? <ExternalEvidencePanel problem={problem} window={probWindow} />
                  : (
                    // v0.10.1288 — AI SRE kartlarındaki "Kök neden paneline git" kaydırma hedefi
                    // (panelin kendisi değişmez; ROOT_CAUSE_ANCHOR hypothesisView.ts).
                    <div id="problem-root-cause">
                      <RootCausePanel problemId={problem.id} service={problem.service} window={probWindow}
                        onLoaded={rc => setRcRollouts(rc?.hypothesis?.deep?.rollouts ?? [])} />
                    </div>
                  )}
                {/* Background problemExplainer's persisted first-look blurb —
                    full prose here (the feed card only tooltips it). */}
                {problem.aiSummary && (
                  <div style={{
                    fontSize: 12, color: 'var(--text2)', marginTop: 10,
                    padding: '8px 10px', borderRadius: 'var(--radius-sm)',
                    background: 'var(--accent-soft)',
                    borderLeft: '2px solid var(--accent)',
                  }}>
                    {/* v0.9.696 — exception ikiziyle aynı: markdown basılıyor. */}
                    <AiGeneratedMark /> <OrigLang block><RenderedMarkdown text={problem.aiSummary} /></OrigLang>
                  </div>
                )}
                {problem.recentDeploy && (
                  <DeployBox version={problem.recentDeploy.version} ageSeconds={problem.recentDeploy.ageSeconds} />
                )}
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginTop: 10 }}>
                  {/* v0.9.477 — iki AI affordance'ı da tek sağ çekmeceye açılır;
                      ikisi aynı anda satır-içi açıldığında kart iki uzun metin
                      bloğuyla şişiyordu. */}
                  {/* v0.10.2127 (S7) — "CoSRE'ye sor" yukarıdaki "Ne yapılabilir" kutusunda. */}
                  <AIExplainButton subject={{ kind: 'runbook', id: problem.id }}
                    label={<><IconSparkles /> <span>{tl('probD.runbookAi', lang)}</span></>} />
                </div>
              </Sect>

              {/* v0.10.1282 — AI SRE araştırması (kuyruk / sonuç / Yeniden araştır). */}
              <ProblemInvestigationPanel problemId={problem.id} />

              {/* v0.10.1113 — kök neden kanıtı: başlangıç çevresinde (−10 dk … +5 dk)
                  özne / RCA şüphelisi servislerde doğan YENİ log şablonları. Her
                  Problem türünde tek istek; boşsa bölüm hiç çizilmez. */}
              <ProblemNewLogTemplates problem={problem} window={probWindow} />

              {/* v0.10.1032 (inceleme) — kapalı gelir: özet cümlesi değeri ve
                  eşiği zaten söylüyor; açınca öncelik gerekçesiyle aynı blok. */}
              <Sect title={tl('probD.metric', lang)} collapsible sub={<span className="mono">{problem.metric}</span>}>
                <div style={{ display: 'flex', alignItems: 'baseline', gap: 10 }}>
                  <span className="pb-headline" style={{ fontSize: 24 }}>{fmtFixed(problem.value, 2)}</span>
                  <span className="mono" style={{ color: 'var(--text3)', fontSize: 13 }}>
                    {tf('probD.threshold', lang, { v: fmtFixed(problem.threshold, 2) })}
                  </span>
                </div>
                {problem.priorityReason && (
                  <div style={{ fontSize: 12, color: 'var(--text2)', marginTop: 6 }}>{prV.orig ? <OrigLang>{prV.text}</OrigLang> : prV.text}</div>
                )}
              </Sect>

              {/* Top offenders operation_summary_5m'i SERVİS adıyla sorar; dış
                  öznede boş tablo "suçlu yok" diye okunurdu. */}
              {!isExternal && <ProblemOffenders problem={problem} />}

              {/* v0.10.1032 — ikincil: kapalı gelir (istek atmaz — rollout
                  işaretleri RootCausePanel'in zaten yaptığı okumadan gelir). */}
              <Sect title={tl('probD.timeline', lang)} collapsible>
                <ProblemTimelineList problem={problem} rollouts={rcRollouts} kind={std?.kind} />
              </Sect>
          </div>
          <div className="pd-col">
              <Sect title={tl('probD.blast', lang)}>
                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                  {/* v0.9.860 (UX denetimi K1) — triage yolculuğunun BELKEMİĞİ.
                      Gece 03:14 alarmının "Blast radius" pill'i servis sayfasını
                      sticky "şimdi" penceresiyle açıyordu: alarm anının izi yok,
                      "sorun geçmiş" yanılgısı. Pencere AYNI bileşende
                      (probWindow) zaten hesaplı, yalnız logs/traces
                      linklerine konuyordu. */}
                  <EntityLink to={{ kind: 'subject', service: problem.service, subjectKind: problem.kind, opts: { range: probWindow } }}
                    className={`pb-pill${problem.status === 'open' ? ' err' : ''}`}
                    style={{ textDecoration: 'none', color: 'var(--accent2)' }} />
                  {/* v0.9.740 (operatör): ug/sy ekip rozetleri problem
                      detayında da.
                      v0.9.1345 — kaynak DEĞİŞTİ. Eskiden tek kaynak katalogdu
                      ("Problem.ownerTeam boş kalabiliyor" gerekçesiyle), ama
                      katalog SERVİS ADIYLA anahtarlı: db konularının orada
                      satırı yok, dolayısıyla db alarmları sahipsiz görünüyordu.
                      Artık problemin kendi alanı önce (sunucuda türetiliyor),
                      katalog yalnız yedek. Türetilmiş değer ≈ ile işaretli. */}
                  <ProblemTeamChips problem={problem} />
                  {/* v0.9.401 (operator-reported) — runtime pod problemleri artık
                      gerçek servis adı taşıyor; pod kimliği deterministik ID'nin
                      son segmentinde (runtime:<check>:<svc>:<pod> — evaluator
                      runtimeProblemID). Tek yerde çözülür, yapısal `pod` kolonu
                      ayrı dilim. Link Pods sekmesine ?jpod= ile gider —
                      v0.9.533'ten beri ilgili pod SATIRI otomatik açılıp
                      görünüme kaydırılır (eski JMX-bölümü daraltması
                      kaldırıldı; satır genişletmesi aynı JMX'i veriyor). */}
                  {(() => {
                    // v0.9.403 — yapısal alan öncelikli; ID-parse yalnız 401
                    // öncesi ESKİ satırlar için köprü (pod kolonu boş gelir).
                    let pod = problem.pod ?? '';
                    if (!pod && problem.id?.startsWith('runtime:')) {
                      const segs = problem.id.split(':');
                      pod = segs.length >= 4 ? segs[segs.length - 1] : '';
                    }
                    if (!pod || pod === problem.service) return null;
                    return (
                      <EntityLink to={{ kind: 'service', name: problem.service, opts: { range: probWindow, tab: 'infra', params: { jpod: pod } } }}
                        className="pb-pill"
                        style={{ textDecoration: 'none', color: 'var(--accent2)' }}
                        title={tl('pd.pod.title', lang)}>
                        {/* i18n-exempt: entity kind term (pod) */}
                        <span className="dot" /> pod <span className="mono">{pod}</span> →
                      </EntityLink>
                    );
                  })()}
                  {(problem.clusters ?? []).map(c => (
                    <span key={c} className="pb-pill"><span className="dot" /> <span className="mono">{c}</span></span>
                  ))}
                </div>
                          {/* v0.10.707 — etkilenen varlıklar: çağıranlar ∪ hipotez pod'ları ∪ cluster'lar. */}
                <div style={{ marginTop: 10 }}>
                  <AffectedEntitiesList problemId={problem.id} service={problem.service} window={probWindow} />
                </div>
              </Sect>

              <Sect title={tl('probD.corr', lang)}>
                {/* v0.10.1106 — terfi Problem'inin log deseni kaynağı: desene uyan
                    satırlarla /logs (olay detayının "Logları aç"ı; özne dalından
                    bağımsız — servissiz desen olayında da). Diğerlerinde null. */}
                <PromotedPatternLogsLink problem={problem} />
                {/* v0.9.1339 (entity-model Faz 4b) — bu bölümün TAMAMI bir
                    SERVİS ADI varsayıyor: /logs `service.name:"…"`, /traces
                    `?service=`, /service-map `?focus=`. Özne bir veritabanı
                    örneğiyse (db-capacity alarmları) üçü de BOŞ açılır ve
                    operatör bunu "olay yok" diye okur — v0.9.1331'in
                    "boş liste yanlış cevaptır" dersinin aynısı.
                    Ölçüldü 2026-08-24: receiver instance'ı hiçbir
                    spans.service_name ile eşleşmiyor (kesişim 0 satır).
                    Çalışmayan dört link yerine NEDEN olmadığını söyleyen tek
                    satır. */}
                {/* v0.10.1073 — db-health kural id'si veritabanı ÜÇLÜSÜNÜ taşır:
                    Databases detayı ve o veritabanının trace'leri boş açılmaz
                    (dbHealthPivots.ts). Diğer db öznelerinde aşağıdaki cümle sürer. */}
                {hs ? (
                  <SignalLink to={hs.href} label={tl(hs.host ? 'pd.box.hostPage' : 'pd.box.hostList', lang)} sub={tl(hs.host ? 'pd.box.hostPage.sub' : 'pd.box.hostList.sub', lang)} />
                ) /* i18n-exempt: ternary chain, not text */ : dbHealthLinks ? (<>
                  <SignalLink to={dbHealthLinks.databaseHref} label={tl('pd.sig.dbPage', lang)} sub={tl('pd.sig.dbPage.sub', lang)} />
                  <SignalLink to={dbHealthLinks.tracesHref} label={tl('pd.sig.dbTraces', lang)} sub={tl('pd.sig.dbTraces.sub', lang)} />
                  <SignalLink to={dbHealthLinks.errorTracesHref} label={tl('pd.sig.dbErrTraces', lang)} sub={tl('pd.sig.dbErrTraces.sub', lang)} />
                  {/* v0.10.1083 — hata sayısı kolu (ORA patlaması): hangi hata kodu,
                      hangi çağıran — Databases detayının hata kartı. */}
                  <SignalLink to={dbHealthLinks.errorsHref} label={tl('pd.sig.dbErrors', lang)} sub={tl('pd.sig.dbErrors.sub', lang)} />
                </>) /* i18n-exempt: ternary chain, not text */ : subjectKind(problem.service, problem.kind) !== 'service' ? (
                  <div style={{ fontSize: 12, color: 'var(--text3)' }}>
                    {tl(isExternal ? 'pd.sig.extNote' : 'pd.sig.dbNote', lang)}
                  </div>
                ) : (<>
                {/* v0.10.1091 — yaygın yavaşlama (svc-slowdown): önce hangi
                    operasyonların yavaşladığı ve yavaş trace'ler (svcSlowdownPivots.ts). */}
                {svcSlowLinks && (<>
                  <SignalLink to={svcSlowLinks.serviceHref} label={tl('pd.sig.svcPage', lang)} sub={tl('pd.sig.svcPage.sub', lang)} />
                  <SignalLink to={svcSlowLinks.operationsHref} label={tl('pd.sig.ops', lang)} sub={tl('pd.sig.ops.sub', lang)} />
                  <SignalLink to={svcSlowLinks.slowTracesHref} label={tl('pd.sig.slow', lang)}
                    sub={tf('pd.sig.slow.sub', lang, { ms: Math.round(svcSlowLinks.slowMinMs) })} />
                </>)}
                <SignalLink to={logsLink} label={tl('probD.sig.logs', lang)} sub={tl('pd.box.svcWindow', lang)} />
                <SignalLink to={logsErrorLink} label={tl('pd.sig.logsErr', lang)} sub={tl('probD.sig.logsErr.sub', lang)} />
                <SignalLink to={logsPatternsLink} label={tl('pd.sig.logsPat', lang)} sub={tl('pd.sig.logsPat.sub', lang)} />
                {/* v0.8.512 (perf raporu #12) — pivot problem penceresini
                    taşır: logs ile aynı custom range, yoksa /traces global
                    range'iyle açılıp problemle ilgisiz trace gösteriyordu. */}
                {/* v0.8.585 — Operator-reported: rootOnly default'u TRUE
                    olduğundan hata izleri (çoğu non-root span) boş
                    listeleniyordu; hasError linki root filtresini kapatır. */}
                {/* v0.9.1356 — el-yapımı `custom:` dizesi aile üreticisine indi.
                    Pencere PROBLEMİN penceresi (probWindow), yani bu sayfanın
                    öznesinin penceresi — kardeş üç link (Logs / Slow traces /
                    Service) zaten aynısını taşıyor. Yan etkisi bir kusuru da
                    kapattı: elle kurulan hâl logsFrom/logsTo'yu Math.round ile
                    üretiyordu ve yuvarlama pencereyi İKİ UÇTAN yarım ms
                    daraltabiliyordu; üretici floor/ceil uyguluyor. */}
                <SignalLink to={tracesPivotHref({
                  window: probWindow, service: problem.service,
                  hasError: true, rootOnly: false,
                })} label={tl('pd.sig.dbErrTraces', lang)} sub={tl('pd.box.svcWindow', lang)} />
                {/* v0.9.961 (UX denetimi G4/Ö7) — GECİKME alarmının kendi
                    pivotu. Tek trace linki `hasError=true` sabitliydi ve bir
                    p99-eşik alarmında yavaşlık çoğu zaman HATASIZ span'lerde
                    olur: operatör boş bir "Error traces" listesi görüp yavaş
                    trace'i servis→endpoint→traces turuyla arıyordu.
                    Link yalnız birimi ADINDA beyan eden (`*_ms`) metriklerde
                    çizilir — yanlış birimle kıstırılmış bir liste "yavaş
                    trace yok" diye okunurdu (v0.6.36 sınıfı). */}
                {(() => {
                  const thr = latencyThresholdMs(problem);
                  // v0.10.1091 — yaygın yavaşlamada yavaş trace linki yukarıda.
                  if (thr === null || svcSlowLinks) return null;
                  return (
                    // v0.9.1331 — probWindow DOĞRUDAN geçiyor (gerçek ns). Önce
                    // logsFrom/logsTo (ms) geçiliyordu ve imza fromNs diyordu:
                    // çalışıyordu ama ad yalan söylüyordu.
                    <SignalLink
                      to={slowTracesHref(problem.service, thr, probWindow)}
                      label={tl('pd.sig.slow', lang)}
                      sub={tf('pd.sig.slowThr.sub', lang, { ms: Math.round(thr) })} />
                  );
                })()}
                <SignalLink to={`/service-map?focus=${encodeURIComponent(problem.service)}`}
                  label={tl('probD.sig.map', lang)} sub={tl('probD.sig.map.sub', lang)} />
                </>)}
              </Sect>

              {/* v0.10.452 (log arama denetimi C1) — log kanıtı: yalnız servis
                  özneli problemde (db/dış öznenin logu yok — yukarıdaki kapı),
                  varsayılan kapalı, açılınca tek istek (ES maliyeti).
                  v0.10.1032 — Sect BİLEREK açılır-kapanır yapılmadı: gövdesi zaten
                  tek satırlık kapalı bir disclosure ve isteği o açılınca atıyor;
                  üstüne ikinci bir kapak, kanıta ulaşmayı iki tıka çıkarırdı. */}
              {!hs && subjectKind(problem.service, problem.kind) === 'service' && (
                <Sect title={tl('pd.logEvidence', lang)} sub={tl('pd.logEvidence.sub', lang)}>
                  <ProblemLogEvidence service={problem.service} startedAt={problem.startedAt} resolvedAt={problem.resolvedAt} linkWindow={probWindow} />
                </Sect>
              )}

              {/* v0.9.1344 — "bu problemden kimin haberi var?" Triyaj eden
                  operatörün bu soruyu soracağı yer burası; cevabı bugüne
                  kadar YALNIZ /events'te, elle pencere daraltarak
                  bulunabiliyordu — yani pratikte hiç bulunamıyordu. */}
              {/* v0.10.1032 — ikincil, KAPALI gelir. Panel kendi sorgusunu mount
                  anında atıyor (yoklama yok); kapalı Sect gövdeyi mount etmediği
                  için bildirim geçmişi artık ancak bölüm açılınca çekilir. */}
              <Sect title={tl('pd.notify', lang)} collapsible>
                <ProblemNotifyPanel problemId={problem.id} />
              </Sect>

              {/* v0.10.1032 — ikincil, KAPALI gelir; runbook koşuları
                  (useRunbookExecutions) bölüm açılınca çekilir. */}
              <Sect title={tl('probD.runbook', lang)} collapsible
                sub={problem.runbookUrl ? tl('pd.runbook.sub', lang) : undefined}>
                {problem.runbookUrl && (
                  <SafeHref href={problem.runbookUrl}
                    style={{
                      display: 'inline-block', marginBottom: 8,
                      fontSize: 12, padding: '4px 12px', borderRadius: 'var(--radius-sm)',
                      background: 'var(--accent-soft)', border: '1px solid var(--accent)',
                      color: 'var(--accent2)', textDecoration: 'none',
                    }}>
                    {tl('probD.runbookLink', lang)}
                  </SafeHref>
                )}
                {/* Problem→Runbook bridge: run an operational runbook against this
                    fire (tagged with problemId) + the runs already attached. */}
                <ProblemRunbookPanel problemId={problem.id} />
              </Sect>

              {/* v0.10.1055 — gizleme rozetle (isAnomaly) DEĞİL, yalnız "anomaly:"
                  dedektör ailesiyle: terfi Problem'inin açıklaması (tür / desen /
                  tepe oranı / sayı) ve kümenin üye listesi sayfadaki tek insan-okur
                  metin — rozet gelince kaybolmamalı. */}
              {problem.description && !isAnomalyDetectorRule(problem.ruleId) && (
                <Sect title={tl('probD.desc', lang)} collapsible>
                  <pre className="mono" style={{
                    margin: 0, fontSize: 11.5, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere',
                    color: 'var(--text2)', background: 'var(--bg2)',
                    borderRadius: 'var(--radius-sm)', padding: '8px 10px',
                  }}>{problemDescription(problem, lang)}</pre>
                </Sect>
              )}
          </div>
        </div>
      </Sect>
    </PageShell>
  );
}

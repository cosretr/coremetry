// Anomaly stream sections — shared between the Problems page (which
// historically had them inline) and the standalone /anomalies page.
// Live early-warning signals: log-pattern spikes, trace-op error
// spikes, service-level metric z-score deviations, plus the
// silences strip and the 24h detection history.
//
// These render as compact cards rather than tables because they're
// volatile (a row can disappear within a minute when the underlying
// signal clears) — the operator scans them rather than triages
// them. For triage, see the assignable exception inbox on /problems.

import { Fragment, useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link, useSearchParams, useNavigate } from 'react-router';
import { ArrowDownToLine } from 'lucide-react';
import { Badge, Button, Card, DisclosureButton, Row, useConfirm } from '@/components/ui';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableState, type ColumnDef, type DataTableStateProps } from '@/components/ui/DataTable';
import { ClusterChips } from '@/components/ClusterChips';
import { AIExplainButton } from '@/components/ai/AIExplainButton';
import { t as tl, tf, useLang, useT, uiT, stateText } from '@/lib/i18n'; // v0.10.1338; v0.10.2282 useLang
// v0.9.1137 (AI Faz 2.4) — log deseni kartının yuvası (ızgara varyantı).
import { useInsightRow, InsightRowChip, InsightGridSlot } from '@/components/ai/insightRow';
import { RootCauseRibbon } from '@/components/RootCauseRibbon';
import { useAuth } from '@/components/AuthProvider';
import { api } from '@/lib/api';
import {
  useLogPatternAnomalies, useMetricAnomalies,
  useAnomalyEvents, useAnomalySilences,
  useCreateAnomalySilence, useDeleteAnomalySilence,
  useBulkDeleteAnomalySilences,
} from '@/lib/queries';
import { fmtNum, tsCompact, tsLong, fmtFixed, fmtMs } from '@/lib/utils';
import { logsLinkForPattern } from './patternLogsLink'; // v0.10.1071 — saf modüle taşındı
import { anomalyEventHref } from '@/lib/anomalyHref';
import { anomalyPlainHeadline } from '@/lib/anomalyNarrative';
import { durationLabel } from '@/components/coremetry/anomalies/MLTab';
import { silenceLeftText } from './silenceLeft';
import { RecurringMarker } from './RecurringMarker'; // v0.10.1049
import { SnoozeButton } from './SnoozeButton';
import { serviceHref, inboxItemWindow, pointEventWindow, eventLifespanWindow } from '@/lib/serviceHref';
import type {
  LogPatternAnomaly, Problem, AnomalyEvent,
  AnomalySilence,
} from '@/lib/types';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { QueryErrorInline } from '@/components/QueryError';
import { unreadParts } from '@/lib/unreadParts';

// AnomalyStreams renders all five anomaly sections in their canonical
// order. Each section is independently driven by its own React
// Query hook (mute/unmute mutations invalidate the matching cache).
// Returns a single render block — the consumer wraps it in a Topbar
// + #content if used as a top-level page.
// v0.10.2027 — withHistory=false: /anomalies tek sayfasının kapalı "Dedektör
// durumu" bölümü; olay geçmişi tablosu orada çizilmez (tek liste UnifiedAnomalies).
export function AnomalyStreams({ withHistory = true }: { withHistory?: boolean } = {}) {
  const confirm = useConfirm();
  const { user } = useAuth();
  const lang = useLang(); // v0.10.2282 — Türkçe metinler lib/i18n anomalyStreams.* (TR aynı)
  // Editor+ can mute/unmute; viewers see the silence chips and
  // anomaly cards read-only (invariant #7). The backend enforces
  // the same gate on POST/DELETE /api/anomalies/silences — hiding
  // the buttons here keeps viewers from clicking into a 403.
  const canEdit = user?.role === 'admin' || user?.role === 'editor';
  const logPatternsQ = useLogPatternAnomalies();
  const metricsQ    = useMetricAnomalies();
  const logPatterns = logPatternsQ.data;
  const metrics     = metricsQ.data;
  const historyQ    = useAnomalyEvents();
  const history     = historyQ.data?.items;
  const historyMeta = historyQ.data;
  const silencesQ   = useAnomalySilences();
  const silences    = silencesQ.data;
  const unread = unreadParts([[tl('unread.logPatterns', lang), logPatternsQ], [uiT('ui.m.metricAnomalies'), metricsQ], [tl('svc.unread.silences', lang), silencesQ],
    [tl('unread.mlEvents', lang), { isError: withHistory && !!historyMeta?.failed?.includes('ml'), refetch: historyQ.refetch }]], lang);
  const createSilence = useCreateAnomalySilence();
  const deleteSilence = useDeleteAnomalySilence();
  const bulkDeleteSilences = useBulkDeleteAnomalySilences();

  const onMute = async (kind: string, pattern: string, service: string, durationSec: number) => {
    await createSilence.mutateAsync({
      fingerprint: `${kind}|${pattern}|${service}`,
      kind, pattern, service, durationSec,
    });
  };
  // v0.9.1010 (C4) — ONAY BURADA, butonun içinde DEĞİL.
  //
  // İlk taslakta onay çağrı noktasındaydı (chip'in ×'i) ve kaynak
  // kapısı bunu yakaladı: `onUnmute` prop olarak geçtiği için yıkıcı
  // çağrı ile onay AYRI GÖVDELERDE kalıyordu. Bu yalnız bir kapı
  // detayı değil, gerçek bir kırılganlık: ikinci bir çağıran eklendiği
  // gün onaysız bir yol doğardı. Onay eylemin YANINDA duruyor.
  const onUnmute = async (id: string, label: string, service?: string) => {
    if (!await confirm({
      title: tl('anomalyStreams.unmute.title', lang),
      body: <><code>{label}</code>{service ? <> @ <code>{service}</code></> : null}
        {' '}{tl('anomalyStreams.unmute.body', lang)}</>,
      confirmLabel: tl('anomalyStreams.unmute.confirm', lang),
      danger: true,
    })) return;
    await deleteSilence.mutateAsync(id);
  };
  const onUnmuteAll = async (ids: string[]) => {
    if (!await confirm({
      title: tl('anomalyStreams.unmuteAll.title', lang),
      body: <>{tl('anomalyStreams.unmuteAll.pre', lang)}<b>{ids.length}</b>{tl('anomalyStreams.unmuteAll.post', lang)}</>,
      confirmLabel: tf('anomalyStreams.unmuteAll.confirm', lang, { c: ids.length }),
      danger: true,
    })) return;
    await bulkDeleteSilences.mutateAsync(ids);
  };

  return (
    <>
      {unread && <QueryErrorInline {...unread} />}
      <SilencesSection items={silences} onUnmute={onUnmute} onUnmuteAll={onUnmuteAll} canEdit={canEdit} />
      <LogPatternsSection items={logPatterns} onMute={onMute} canEdit={canEdit} />
      <MetricSection      items={metrics} />
      {withHistory && <HistorySection items={history} meta={historyMeta} error={historyQ.isError} />}
    </>
  );
}

// AnomalyShell standardises the look across the live sections.
// Renders nothing when count==0 OR items===undefined (still loading)
// — keeps the page from reflowing as feeds load asynchronously.
// v0.10.967 — `error`: okuma hatası boş bölüm DEĞİL; bölüm sayıdan
// bağımsız çizilir ve hatayı tablosunun içinde söyler (HistorySection).
function AnomalyShell({ title, hint, count, error, children }: {
  title: string; hint: string; count: number; error?: boolean; children: React.ReactNode;
}) {
  if (count === 0 && !error) return null;
  return (
    <Card style={{ marginBottom: 16 }}>
      <Row gap={3} style={{ alignItems: 'baseline', marginBottom: 10 }}>
        <span style={{ fontSize: 13, fontWeight: 700 }}>{title}</span>
        <span style={{ fontSize: 11, color: 'var(--text3)' }}>{hint}</span>
      </Row>
      {children}
    </Card>
  );
}

function MetricSection({ items }: { items: Problem[] | undefined }) {
  if (items === undefined) return null;
  return (
    <AnomalyShell
      title={uiT('ui.m.metricAnomalies')}
      hint={uiT('ui.m.serviceLevelZScoreDeviationOpen', { a: items.length, b: items.length === 1 ? '' : 's' })}
      count={items.length}>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(360px, 1fr))', gap: 10 }}>
        {items.map(p => (
          <Card key={p.id}>
            <Row gap={2} style={{ marginBottom: 4 }}>
              <Badge tone={p.severity === 'critical' ? 'danger' : 'warning'} style={{ fontSize: 10 }}>
                {stateText(p.severity, true)}
              </Badge>
              <span style={{ fontWeight: 600, fontSize: 12 }}>{p.metric}</span>
              <span style={{ flex: 1 }} />
              <EntityLink to={{ kind: 'subject', service: p.service, subjectKind: p.kind, opts: { range: eventLifespanWindow(p) } }}
                style={{ fontSize: 11, color: 'var(--accent2)' }} />
            </Row>
            <div style={{ fontSize: 11, color: 'var(--text2)' }}>
              {p.description || <>{uiT('ui.m.value2')} <span className="mono">{fmtFixed(p.value, 2)}</span> {uiT('ui.m.vsThreshold')} <span className="mono">{fmtFixed(p.threshold, 2)}</span></>}
            </div>
          </Card>
        ))}
      </div>
    </AnomalyShell>
  );
}

function SilencesSection({ items, onUnmute, onUnmuteAll, canEdit }: {
  items: AnomalySilence[] | undefined;
  onUnmute: (id: string, label: string, service?: string) => void;
  onUnmuteAll: (ids: string[]) => void;
  canEdit: boolean;
}) {
  const confirm = useConfirm();
  const lang = useLang();
  if (!items || items.length === 0) return null;
  return (
    <div style={{
      background: 'var(--bg2)', border: '1px solid var(--border)',
      borderRadius: 8, padding: '10px 12px', marginTop: 4, marginBottom: 16,
      display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap',
    }}>
      <span style={{ fontSize: 11, color: 'var(--text2)', fontWeight: 700,
                     textTransform: 'uppercase', letterSpacing: '.06em' }}>
        {uiT('ui.m.muted')}
        <span className="mono" style={{ marginLeft: 6, color: 'var(--text3)', fontWeight: 600 }}>
          {items.length}
        </span>
      </span>
      {canEdit && items.length > 1 && (
        <Button variant="ghost-danger" size="sm"
          onClick={() => void onUnmuteAll(items.map(s => s.id))}
          title={uiT('ui.m.unmuteEveryActiveSilence')}>
          {uiT('ui.m.unmuteAll')}
        </Button>
      )}
      {items.map(s => {
        const remaining = Math.max(0, s.untilAt / 1e6 - Date.now());
        const remainStr = silenceLeftText(remaining, lang);
        return (
          <span key={s.id} className="badge b-gray mono" style={{ fontWeight: 600 }}>
            <span title={`${s.kind} · ${s.pattern}`}>
              {s.pattern}
              {s.service && <span style={{ color: 'var(--text3)' }}> @ {s.service}</span>}
            </span>
            <span style={{ color: 'var(--text3)' }}>{remainStr} {uiT('ui.m.left')}</span>
            {/* v0.9.1010 (C4 + O10) — burası atom BAYPASIYDI: çıplak
                `<button className="btn-chip-x">`, onaysız, ve
                `api.deleteAnomalySilence` çağırıyor (susturma kaydı
                silinir, uyarı akışı geri açılır). */}
            {canEdit && (
              <Button variant="ghost-danger" size="xs"
                title={uiT('ui.m.unmuteNow')} aria-label={uiT('ui.m.unmute', { a: s.pattern })}
                onClick={() => void onUnmute(s.id, s.pattern, s.service)}>
                <span aria-hidden="true">×</span>
              </Button>
            )}
          </span>
        );
      })}
    </div>
  );
}

function HistorySection({ items, meta, error = false }: {
  items: AnomalyEvent[] | undefined;
  // v0.9.465 (dürüstlük A9) — SQL sayımları + kırpma bayrağı; yoksa
  // sayfa-türevi sayımlara düşülür.
  meta?: { activeTotal: number; clearedTotal: number; truncated: boolean; failed?: string[] };
  /** v0.10.967 — geçmiş sorgusu hatada (önbellekte bayat satır olsa da). */
  error?: boolean;
}) {
  const [searchParams, setSearchParams] = useSearchParams();
  const lang = useLang();
  // ?event=<id> deep-link target. We scroll + flash the matching
  // row when it appears so inbox navigation lands the operator
  // on the right row visually, not just at the top of the list.
  const highlight = searchParams.get('event') ?? '';
  const rowRefs = useRef<Record<string, HTMLTableRowElement | null>>({});
  useEffect(() => {
    if (!highlight) return;
    const el = rowRefs.current[highlight];
    if (el) {
      el.scrollIntoView({ block: 'center', behavior: 'smooth' });
    }
  }, [highlight, items]);

  // Detail drawer (v0.8.267, operator-requested "problems gibi").
  // Row click ↔ ?event= move together (the v0.8.256 URL-param
  // class) so a copied link opens the same drawer; the existing
  // scroll+flash deep-link now also opens the detail.
  // v0.10.1773 (operatör mockup A): Active/Cleared iki tablo yerine TEK tablo;
  // Durum sütunu sıralı (aktif önce), sunucu sırası korunur. Drawer yok (C1).
  if (!error && (items === undefined || items.length === 0)) return null;
  const live = error ? [] : (items ?? []);
  const activeN = live.filter(e => e.status === 'active').length;
  const noCounts = !!meta?.failed?.includes('counts'); // okunamayan toplam 0 değildir
  const state: Omit<DataTableStateProps<AnomalyEvent>, 'dt' | 'leading' | 'trailing'> = error
    ? { kind: 'error' }
    : { kind: 'empty', message: tl('anomalyStreams.history.empty', lang) };
  return (
    <AnomalyShell
      title={uiT('ui.m.anomalyHistoryLast24h')}
      hint={error ? '' : uiT('ui.m.activeCleared', { a: noCounts ? '—' : meta?.activeTotal ?? activeN, b: noCounts ? '—' : meta?.clearedTotal ?? live.length - activeN, c: meta?.truncated ? ` · ${tf('anomalyStreams.history.loaded', lang, { c: live.length })}` : '' })}
      count={live.length} error={error}>
      <AnomalyTable rows={live}
        storageKey="anomaly-history"
        rowRefs={rowRefs} highlight={highlight}
        state={state} />
    </AnomalyShell>
  );
}

// anomalyKindLabel — the Kind hücresinin bastığı rozet metni. Hem hücre
// hem de sıralama accessor'ı buradan okur: kolon GÖRÜNENE göre sıralansın
// (ham `log_template_new` alfabetik olarak "NEW SHAPE"ten farklı yere düşer
// ve operatör başlığa tıklayınca beklemediği bir düzen görür).
function anomalyKindLabel(kind: AnomalyEvent['kind']): string {
  return kind === 'log_pattern' ? 'LOG'
    : kind === 'elastic_ml' ? 'ELASTIC ML'
    : kind === 'log_template_new' ? 'NEW SHAPE'
    // v0.9.936 — davranış motoru. Bu satır OLMADAN behavior_change
    // rozeti "TRACE OP" basardı (fallback dalı): yanlış etiket, yanlış
    // sıralama, ve operatör iz anomalisi sanıp trace arardı.
    : kind === 'behavior_change' ? 'BEHAVIOR'
    : kind === 'calendar_traffic_drop' ? 'CALENDAR DROP' // v0.10.1483
    : 'TRACE OP';
}

// v0.9.877 (tutarlılık denetimi BT2) — elle yazılmış <colgroup> + <thead>
// paylaşılan primitife taşındı. Kolon kümesi, sıra, etiketler ve hücre
// içerikleri AYNEN korundu; kazanılan tek şey sıralama + yeniden
// boyutlandırma + kalıcı genişlik. Pattern kolonu '24%' yerine flex:true —
// yüzde bir px genişliğe çevrilseydi geniş desenler kırpılırdı.
// v0.10.1068 (operatör: "Kolonlar kayıyor, sığmıyor") — okunurluk tabanları +
// öncelik ("+N sütun"); damgalar yılsız (tsCompact, tam damga title'da) —
// 168 px'lik tam damga (173 px isteyen) her genişlikte 5 px kesiliyordu.
const ANOMALY_HISTORY_COLS: ColumnDef<AnomalyEvent>[] = [
  { id: 'status',   label: 'Status',      sortValue: e => e.status,                 naturalDir: 'asc', width: 80, minWidth: 76, priority: 1 },
  { id: 'pattern',  label: 'Pattern',     sortValue: e => e.pattern,                naturalDir: 'asc', flex: true, minWidth: 200, priority: 1 },
  { id: 'service',  label: 'Service',     sortValue: e => e.service,                naturalDir: 'asc', width: 240, minWidth: 140, priority: 1 },
  { id: 'kind',     label: 'Kind',        sortValue: e => anomalyKindLabel(e.kind), naturalDir: 'asc', width: 80, minWidth: 72, priority: 2 },
  // Etiketteki boşluk SERT boşluk (U+00A0) — eski markup'taki &nbsp;'in
  // aynısı, "Peak" ile "×" iki satıra bölünmesin.
  { id: 'peak',     label: 'Peak ×', sortValue: e => e.peakRatio,              numeric: true, width: 76, minWidth: 76, priority: 2 },
  // Zaman kolonları sola hizalı mono kalıyor (numeric:true başlığı sağa
  // iterdi) — yalnız sıralanabilirlik ekleniyor.
  { id: 'started',  label: 'Started',     sortValue: e => e.startedAt,              width: 136, minWidth: 136, priority: 3 }, // v0.10.739 — 13 px damga
  { id: 'lastSeen', label: 'Last seen',   sortValue: e => e.lastSeen,               width: 136, minWidth: 136, priority: 3 },
];

// AnomalyTable — extracted from HistorySection so the active +
// cleared groups share one render path (v0.5.279). Same
// columns / styling as before; only the title row above the
// table is optional now.
function AnomalyTable({ rows, storageKey, rowRefs, highlight, title, state }: {
  rows: AnomalyEvent[];
  // İKİ örnek render ediliyor (Active + Cleared). Ayrı anahtarlar şart:
  // tek anahtar iki tablonun sırasını ve sürüklenen genişliklerini
  // birbirine bağlar, üstelik ikisi de aynı `s_<key>` URL paramına yazar.
  storageKey: string;
  rowRefs: React.MutableRefObject<Record<string, HTMLTableRowElement | null>>;
  highlight: string;
  title?: string;
  /** v0.10.967 (T12) — satır yokken tablonun içindeki durum; verilmezse düz boş. */
  state?: Omit<DataTableStateProps<AnomalyEvent>, 'dt' | 'leading' | 'trailing'>;
}) {
  // Varsayılan sıra sunucununkiyle birebir: handler `status = 'active' DESC,
  // last_seen DESC` döndürüyor ve sayfa zaten active/cleared olarak ayırıyor.
  const navigate = useNavigate(); // C1: drawer yerine /anomalies/:id
  const tr = useT(); // v0.10.1338
  const lang = useLang();
  const askCosreName = `${tr('ai.askCosre')} · anomaly`;
  const dt = useDataTable<AnomalyEvent>({
    storageKey, columns: ANOMALY_HISTORY_COLS, rows,
    initialSort: { id: 'lastSeen', dir: 'desc' },
  });
  return (
    <div>
      {title && (
        // v0.10.967 — kırmızı yalnız satır varken (aktif anomali = sapma);
        // "Active (0)" ya da hata anında başlık nötr (T9).
        <div style={{
          fontSize: 11, fontWeight: 700, color: rows.length > 0 ? 'var(--err)' : 'var(--text3)',
          textTransform: 'uppercase', letterSpacing: '.06em',
          marginBottom: 6,
        }}>{title}</div>
      )}
      <div className="table-wrap">
        {/* table-layout:fixed + colgroup keeps the 8-column history table
            inside the card (no horizontal scroll) while letting Pattern /
            Service flex; numerics + timestamps get fixed-width columns. */}
        {/* v0.10.945 — AI sütunu `trailing` kalır (kind:'actions' değil): Explain
            düğmesinin yeri ve "AI" başlığı bu dilimde değişmez. */}
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} trailing={[44]} />
          <DataTableHead dt={dt} trailing={<th>AI</th>} />
          <tbody>
            {dt.sortedRows.length === 0 ? <DataTableState dt={dt} trailing={[44]} {...(state ?? { kind: 'empty' })} /> : dt.sortedRows.map(e => (
              <tr key={e.id}
                ref={el => { rowRefs.current[e.id] = el; }}
                // v0.10.933 (tablo standardı T2) — elle onClick: imleç + hover bu işaretle (globals.css)
                data-row-action
                onClick={ev => {
                  // Interactive children keep their own behaviour —
                  // only a plain row click opens the drawer.
                  if ((ev.target as HTMLElement).closest('a,button')) return;
                  navigate(anomalyEventHref(e.id));
                }}
                // content-visibility skips off-screen rows on paint (.cv-row) —
                // the 24h history can run long. Not virtualized: the ?event=<id>
                // deep-link scrolls a specific row into view, which needs the
                // target row's DOM node mounted (a windowed table wouldn't
                // have it).
                className="cv-row"
                style={highlight === e.id ? {
                  background: 'var(--accent-soft)',
                  outline: '1px solid var(--accent2)',
                } : undefined}>
                <td>
                  {/* v0.10.929 (K5) — aktif nötr; bitti geçiş, yeşil kalır. */}
                  <span className={`badge ${e.status === 'active' ? 'b-gray' : 'b-ok'}`}>
                    {tl(e.status === 'active' ? 'anomalies.state.active' : 'anomalies.state.cleared', lang)}
                  </span>
                </td>
                <td className="num cell-faint">{durationLabel(e.lastSeen - e.startedAt, lang)}</td>
                <td className="cell-strong" title={e.pattern}>
                  {/* gerçek link: orta tık / yeni sekme / klavye çalışır (C1) */}
                  <Link to={anomalyEventHref(e.id)} data-testid="anomaly-row-link">{anomalyPlainHeadline(e, lang)}</Link>
                </td>
                <td>
                  {/* v0.9.966 — anomalinin gözlem aralığı. CLEARED bir
                      satırda pencere GEÇMİŞTE kalıyor; onsuz link "şimdi"yi
                      açıp "sorun yok" yanılgısı üretiyordu. */}
                  <EntityLink to={{ kind: 'service', name: e.service, opts: { range: inboxItemWindow(e) } }}
                        className="mono" style={{ fontSize: 11.5 }}
                        title={e.service || '—'}>
                    {e.service || '—'}
                  </EntityLink>
                  <ClusterChips clusters={e.clusters} />
                  {e.recentDeploy && (
                    <DeployChip d={e.recentDeploy} service={e.service} />
                  )}
                  {/* rc #3 — in-page root-cause ribbon. Collapsed chip renders
                      from the row's persisted summary (e.rootCause, joined by
                      the events handler — no fetch); expand reads the full
                      /anomalies/{id}/rootcause fan-out. */}
                  <RootCauseRibbon anchor="anomaly" id={e.id} summary={e.rootCause} />
                </td>
                <td>
                  <span className="badge b-gray" style={{ fontSize: 10 }}>
                    {anomalyKindLabel(e.kind)}
                  </span>
                </td>
                <td className="num">{e.currentCount}</td>
                {/* v0.10.739 — tarih damgası 13 px (.ib-when). */}
                <td className="mono ib-when cell-faint" title={tsLong(e.startedAt)}>
                  {tsCompact(e.startedAt)}
                  {/* v0.10.1049 — Started bu bölümün başlangıcı; yinelenen
                      olayda altında nötr işaret, ilk görülme ipucunda. */}
                  <RecurringMarker episodeCount={e.episodeCount} firstStartedAt={e.firstStartedAt} priorDeploy={e.priorDeploy} line />
                </td>
                <td className="mono ib-when cell-faint" title={tsLong(e.lastSeen)}>{tsCompact(e.lastSeen)}</td>
                <td>
                  {/* v0.9.477 — satır-içi panel bir tablo hücresinde
                      satırı şişiriyordu; cevap artık sağ AI çekmecesinde. */}
                  {/* v0.10.1338 (operatör) — görünür metin kompakt "AI" kalır;
                      erişilebilir ad + ipucu "Ask CoSRE · anomaly". */}
                  <AIExplainButton subject={{ kind: 'anomaly', id: e.id }} emphasis="row" title={askCosreName}
                    label={<><span aria-hidden="true">AI</span><span className="sr-only">{askCosreName}</span></>} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

// LogPatternsSection — v0.9.1137 (AI Faz 2.4) itibarıyla üçüncü insight
// yuvası: her desen kartı "▸ Ne oldu?" çipi taşıyor ve kart TAM GENİŞLİKTE
// hemen altına açılıyor (InsightGridSlot — bu bölüm bir tablo değil, kart
// ızgarası; gerekçe insightRow.tsx).
//
// TASARIM DOKÜMANI /logs DİYORDU, YUVA BURADA. Dokümanın 2.4 satırı "log
// paneli" diyor ama /logs'ta desen LİSTESİ YOK: LogPatternStrip v0.8.35'te
// operatör kararıyla KALDIRILDI (declutter + ES maliyeti) ve o sayfada
// bugün yalnız panel-düzeyi "✨ Logları açıkla" (S16; eski "Desenleri anlat") var — o anlatım
// YERİNDE KALIYOR (kaldırmak kararı geri almak olurdu). Desen SATIRLARI
// bu sayfada yaşıyor, dolayısıyla satır-kartı da burada.
//
// Ek kazanç: liste ZATEN çekilmiş (useLogPatternAnomalies, 60s poll), yani
// çipin bedeli kapalıyken SIFIR ve kart açılınca sunucu aynı detektör
// okumasını 5dk penceresiyle tekrar ediyor — satırla AYNI pencere.
function LogPatternsSection({ items, onMute, canEdit }: {
  items: LogPatternAnomaly[] | undefined;
  onMute: (kind: string, pattern: string, service: string, durationSec: number) => void;
  canEdit: boolean;
}) {
  // Kanca KOŞULSUZ çağrılıyor (hooks kuralı): erken dönüşler aşağıda.
  const insight = useInsightRow('log-pattern');
  const lang = useLang();
  if (items === undefined) return null;
  if (items.length === 0) return null;
  return (
    <Card style={{ marginBottom: 16 }}>
      <Row gap={3} style={{ alignItems: 'baseline', marginBottom: 10 }}>
        <span style={{ fontSize: 13, fontWeight: 700 }}>
          {uiT('ui.m.logPatternAnomalies')}
        </span>
        <span style={{ fontSize: 11, color: 'var(--text3)' }}>
          {uiT('ui.m.patternsChanged', { n: items.length })}
        </span>
      </Row>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(380px, 1fr))', gap: 10 }}>
        {items.map(a => (
          // v0.9.1137 — key artık DİZİN DEĞİL, desen ADI. Liste her
          // pollde orana göre YENİDEN SIRALANIYOR (DetectLogPatterns sort'u);
          // dizin key'i ile açık kart sıralama değişince BAŞKA bir desenin
          // altında kalırdı (MT4 sınıfı, v0.9.869). Ad küratörlü listede
          // tekil, yani kararlı bir kimlik.
          <Fragment key={a.pattern}>
          <Card
                style={{ display: 'flex', flexDirection: 'column', gap: 4, minWidth: 0 }}>
            <Row gap={2} style={{ minWidth: 0 }}>
              {a.kind === 'new'
                ? <Badge tone="warning" style={{ fontSize: 10, flexShrink: 0 }}>{uiT('ui.m.new')}</Badge>
                : <Badge tone="danger"  style={{ fontSize: 10, flexShrink: 0 }}>{uiT('ui.m.spike')}{fmtFixed(a.ratio, 1)}</Badge>}
              <span style={{
                fontWeight: 600, fontSize: 12,
                flex: 1, minWidth: 0,
                overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
              }} title={a.pattern}>
                {a.pattern}
              </span>
              {/* v0.5.306 — link narrows to the pattern, not just the
                  service. v0.10.1071: via `pattern=<name>` — the server
                  applies the detector's own predicate (no token→query
                  translation), so /logs lists what the detector counted. */}
              <Link to={logsLinkForPattern(a)}
                    style={{ fontSize: 11, color: 'var(--accent2)', flexShrink: 0 }}
                    title={uiT('ui.m.openLogsFilteredToThisPattern')}>
                {uiT('ui.m.logs4')}
              </Link>
              {/* v0.9.1137 (Faz 2.4) — insight çipi kartın BAŞLIK satırında,
                  mevcut affordance'ların yanında: kendi şeridinde durması
                  her desen kartına bir satır yükseklik eklerdi ve bu bölüm
                  ızgarada yoğun duruyor. Çip KENDİ tık hedefi (çipin
                  stopPropagation'ı InsightRowChip'te). */}
              <InsightRowChip open={insight.openId === a.pattern}
                onToggle={() => insight.toggle(a.pattern)}
                title={tl('anomalyStreams.insightTitle', lang)} />
              {canEdit && <SnoozeButton onMute={d => onMute('log_pattern', a.pattern, a.service, d)} />}
            </Row>
            <div style={{ fontSize: 11, color: 'var(--text2)' }}>
              <span className="mono">{a.service || uiT('ui.m.unknown')}</span>
              {' · '}
              <span className="mono">{fmtNum(a.currentCount)}</span> {uiT('ui.m.now')}
              {a.baselineCount > 0 && <> · <span className="mono">{fmtNum(a.baselineCount)}</span> {uiT('ui.m.prev2')}</>}
            </div>
            {a.sample && (
              <div style={{
                fontSize: 11, color: 'var(--text3)',
                fontFamily: 'var(--font-mono)',
                whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis',
              }} title={a.sample}>
                {a.sample}
              </div>
            )}
          </Card>
          {/* Kart KOŞULLU: kapalı desen SIFIR istek (mount = tek üretim).
              Izgara çocuğu olarak tam genişlik alıyor, yani tıklanan
              kartın hemen ALTINDA açılıyor. */}
          {insight.openId === a.pattern && (
            <InsightGridSlot kind="log-pattern" id={a.pattern}
              onClose={insight.close} />
          )}
          </Fragment>
        ))}
      </div>
    </Card>
  );
}

// DeployChip — v0.5.286. Inline chip on the anomaly row when a
// service deploy landed within 30 min before the anomaly fired.
// Hot tint (red) for deploys ≤ 5 min before — the post-deploy
// smoking-gun window the Problem priority logic also uses
// (chstore/problem.go computeProblemPriority).
function DeployChip({ d, service }: {
  d: { version: string; ageSeconds: number; timeUnixNs: number };
  service: string;
}) {
  const ageMin = Math.max(1, Math.round(d.ageSeconds / 60));
  const ageLabel = ageMin >= 60
    ? uiT('ui.m.ageBefore', { a: fmtMs(Math.round(ageMin / 60) * 3_600_000) })
    : uiT('ui.m.ageBefore', { a: fmtMs(ageMin * 60_000) });
  const hot = d.ageSeconds <= 5 * 60;
  const palette = hot
    ? {
        bg: 'color-mix(in srgb, var(--err) 14%, transparent)',
        border: 'color-mix(in srgb, var(--err) 50%, transparent)',
        color: 'var(--err)',
      }
    : {
        bg: 'color-mix(in srgb, var(--warn) 12%, transparent)',
        border: 'color-mix(in srgb, var(--warn) 38%, transparent)',
        color: 'var(--warn)',
      };
  return (
    <EntityLink to={{ kind: 'service', name: service, opts: { range: pointEventWindow(d.timeUnixNs), hash: 'deploys' } }}
      title={uiT('ui.m.serviceDeployedVAtLikelyCause', { a: service, b: d.version, c: tsLong(d.timeUnixNs), d: ageLabel })}
      style={{
        display: 'inline-flex', alignItems: 'center', gap: 4,
        marginLeft: 8, marginTop: 2,
        padding: '1px 7px', borderRadius: 10, fontSize: 10,
        background: palette.bg, border: `1px solid ${palette.border}`,
        color: palette.color, textDecoration: 'none',
        fontFamily: 'var(--font-mono)',
        verticalAlign: 'middle',
      }}>
      <ArrowDownToLine size={10} strokeWidth={2} />
      <span style={{ fontWeight: 700 }}>deploy</span>
      <span>{d.version}</span>
      <span style={{ opacity: 0.75 }}>· {ageLabel}</span>
    </EntityLink>
  );
}

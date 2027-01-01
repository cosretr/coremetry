import { apiErrorText } from '@/lib/apiErrorText';
import { useEffect, useMemo, useRef, useState, type CSSProperties } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { rowActivation } from '@/lib/a11y';
import { timeRangeToNs, tsCompact, tsLong, fmtNum } from '@/lib/utils';
import { count } from '@/lib/format/number';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import type { AIExchange, AIExchangeCall, AIExchangeFeedbackFilter, TimeRange } from '@/lib/types';
import { SegmentedControl } from '@/components/ui';
import { DetailSheet, SheetSection, useSheetParam } from '@/components/coremetry/DetailSheet';
import { Button } from '@/components/shadcn/button';
import { Pager } from '@/components/Pager';
import { PageControls } from '@/components/coremetry/PageControls';
import { Input } from '@/components/shadcn/input';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { FIELD_SURFACE } from '@/components/coremetry/Field/fieldSurface'; // v0.10.2143 — alan zemini (--field-bg)
import { cn } from 'cn';
import { KeyValue } from '@/components/coremetry/KeyValue';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState,
  type ColumnDef, type DataTableStateProps,
} from '@/components/ui/DataTable';
import {
  noLlmLabel, exchangeFeedbackFilters, exchangeTierOptions, EXCHANGES_CSV_MAX_ROWS, EXCHANGES_MAX_OFFSET, EXCHANGES_PAGE_SIZE,
  aiExchangesCSVParams, aiExchangesQueryKey, aiExchangesRequestParams,
  exchangeCallsSummary, exchangeLoopTiming, exchangeTokensKey, exchangeConversationHref, exchangeFeedbackCounts, exchangeFeedbackLabel,
  exchangeModelLabel, exchangeStatusBadge, exchangeTierLabel, exchangeTokensLabel, exchangeUsedLLM,
  exchangesQueryParams, exchangesUrlSig, readExchangesUrlState, writeExchangesUrlState,
  type ExchangesUrlState,
  exchangeSubjectLabel, exchangeSubjectRef,
} from './exchangeView';
import { ExchangeUserPicker } from './ExchangeUserPicker';
import { CopyButton } from '@/components/CopyButton';
import { traceHref } from '@/lib/traceHref';

// ExchangesPanel — v0.10.1153 (operatör, prod: "/ai her CoSRE etkileşimini
// göstermiyor"). Çağrı tablosu MODEL ÇAĞRISI başına bir satırdı: LLM'siz
// cevaplar (/help, "bunu mu demek istedin", "Wikide bulunamadı", guided
// şablonları) hiç görünmüyor, bir turun anlatım + seçim + sınıflandırıcı
// çağrıları ilişkisiz satırlar olarak dağılıyordu. Bu panel KULLANICI TURU
// başına bir satır (GET /api/ai/exchanges): soru, kademe/rota, Derin, model,
// süre, token (LLM kullanıldıysa), sonuç, 👍/👎. Satır → çekmece: cevap ve
// turun alt çağrıları; alt çağrı → mevcut çağrı çekmecesi (onOpenCall).
//
// Çekmece seçimi URL'de (?exchange=, useSheetParam — v0.10.1673 S3: açılış
// geçmişe girer, Geri kapatır; değişim / kapanış replace) — liste pencere değişince
// yeniden okunur, seçili tur sayfada yoksa çekmece kapanır.
//
// v0.10.1280 (CoSRE adım 8) — 👍/👎 süzgeci (`?fb=down` = operatörün inceleme
// kuyruğu; sunucu tarafında, LIMIT'ten önce), görünen satırların 👍/👎 sayımı,
// 👎'nin hazır nedeni, oyun bağlandığı alt çağrı ve konuşma arşivi bağı.
// Sorgu anahtarı isteğin TÜM girdilerinden (aiExchangesQueryKey).
//
// v0.10.1646 (operatör onaylı) — pencerenin TÜM soruları: eski LIMIT 200
// eski turları gizliyordu. Sunucu sayfası (Pager offset, kesin toplam) +
// soru metninde arama (300 ms debounce, sunucu) + kullanıcı (sunucu
// taraflı seçici) ve kademe süzgeci + süzgeçli CSV (sunucu, 50.000 satır
// tavanı). Hepsi URL'de (fb/xq/xuser/xtier/xpage, replace; içe alma
// imzalı). Sıra sunucuda sabit (en yeni önce) → tablo YALNIZ boyutlanır
// (sunucu sayfalı tablo kuralı: bir sayfanın içini istemcide sıralamak
// yanıltır). Kolonlar ve çekmece aynı.

// Örnek blokları — çağrı çekmecesinin (CallDrawer) <pre> görünümüyle aynı.
const SAMPLE_STYLE: CSSProperties = {
  margin: 0, fontSize: 12, whiteSpace: 'pre-wrap', wordBreak: 'break-word',
  maxHeight: 280, overflowY: 'auto', background: 'var(--bg2)', padding: 10,
  borderRadius: 4, border: '1px solid var(--border)',
};

// v0.10.1646 — sortValue YOK: sıra sunucuda (created_at ↓), tablo resize-only.
const exchangeCols = (lang: Lang): ColumnDef<AIExchange>[] => [
  { id: 'time', label: t('aiObs.col.time', lang), width: 120, minWidth: 96, priority: 3, tone: () => 'muted' },
  { id: 'question', label: t('aiObs.gapCol.question', lang), flex: true, priority: 1 },
  { id: 'tier', label: t('loopH.f.tier', lang), width: 190, minWidth: 120, priority: 1 },
  { id: 'model', label: 'Model', width: 170, minWidth: 100, priority: 2,
    tone: x => (exchangeUsedLLM(x) ? undefined : 'faint') },
  { id: 'duration', label: t('aiObs.col.duration', lang), numeric: true, width: 90, minWidth: 70, priority: 2 },
  { id: 'tokens', label: t('ui.ai.x.tokens', lang), numeric: true, width: 130, minWidth: 90, priority: 2, tone: () => 'faint' },
  { id: 'status', label: t('chatB.col.result', lang), width: 85, minWidth: 70, priority: 1 },
  { id: 'feedback', label: t('ui.ai.x.vote', lang), numeric: true, width: 100, minWidth: 60, priority: 2 },
  { id: 'user', label: t('aiObs.col.user', lang), width: 170, minWidth: 100, priority: 3, tone: () => 'faint' },
];

const callCols = (lang: Lang): ColumnDef<AIExchangeCall>[] => [
  { id: 'surface', label: t('aiObs.col.surface', lang), sortValue: c => c.surface, naturalDir: 'asc', flex: true, mono: true, priority: 1 },
  { id: 'model', label: 'Model', sortValue: c => c.model, naturalDir: 'asc', width: 140, minWidth: 90, priority: 2, tone: () => 'muted' },
  { id: 'duration', label: t('aiObs.col.duration', lang), sortValue: c => c.durationMs, numeric: true, width: 80, minWidth: 64, priority: 2 },
  { id: 'tokens', label: t('ui.ai.x.col.token', lang), sortValue: c => c.inputTokens + c.outputTokens, numeric: true, width: 100, minWidth: 80, priority: 2, tone: () => 'faint' },
  { id: 'status', label: t('aiObs.col.status', lang), sortValue: c => c.status, naturalDir: 'asc', width: 80, minWidth: 64, priority: 1 },
];

const SEARCH_DEBOUNCE_MS = 300;
// CSV tavanı tam sayıyla (fmtNum kısaltır: "50.0K" bir tavan beyanı için belirsiz).
const csvCapLabel = (lang: Lang) => count(EXCHANGES_CSV_MAX_ROWS, lang);

export function ExchangesPanel({ range, onOpenCall }: { range: TimeRange; onOpenCall: (id: string) => void }) {
  const lang = useLang();
  const cols = useMemo(() => exchangeCols(lang), [lang]);
  const [searchParams, setSearchParams] = useSearchParams();
  const [sheetId, setSelected] = useSheetParam('exchange');
  const selectedId = sheetId ?? '';
  const st = readExchangesUrlState(searchParams);
  // v0.10.1280 / v0.10.1646 — panelin tüm seçimleri URL'de (paylaşılan link
  // aynı görünümü açar); süzgeç değişince sayfa başa döner.
  const setUrl = (patch: Partial<ExchangesUrlState>) =>
    setSearchParams(prev => writeExchangesUrlState(prev, patch), { replace: true });
  const setFeedback = (v: AIExchangeFeedbackFilter) => setUrl({ feedback: v });

  // Arama + kullanıcı taslakları: yazarken yerel, URL'e debounce / seçimle.
  // URL→taslak içe alma İMZALI (v0.8.253): yalnız panelin parametreleri
  // değişince — aralık ya da çekmece yazımı yazılmakta olan metni ezmez.
  const [qText, setQText] = useState(st.q);
  const [userText, setUserText] = useState(st.user);
  const sig = exchangesUrlSig(searchParams);
  const lastSigRef = useRef(sig);
  useEffect(() => {
    if (sig === lastSigRef.current) return;
    lastSigRef.current = sig;
    const cur = readExchangesUrlState(searchParams);
    setQText(cur.q);
    setUserText(cur.user);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sig]);
  const qTimer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(qTimer.current), []);
  const onSearch = (v: string) => {
    setQText(v);
    window.clearTimeout(qTimer.current);
    qTimer.current = window.setTimeout(() => setUrl({ q: v.trim() }), SEARCH_DEBOUNCE_MS);
  };
  const clearFilters = () => {
    window.clearTimeout(qTimer.current);
    setQText('');
    setUserText('');
    setUrl({ q: '', user: '', tier: '', feedback: '' });
  };

  // timeRangeToNs yalnız memo içinde (v0.5.184): pencere değişmedikçe sabit.
  const win = useMemo(() => timeRangeToNs(range), [range]);
  const params = useMemo(
    () => exchangesQueryParams(win, { feedback: st.feedback, q: st.q, user: st.user, tier: st.tier, page: st.page }),
    [win, st.feedback, st.q, st.user, st.tier, st.page]);
  const q = useQuery({
    queryKey: aiExchangesQueryKey(params),
    queryFn: () => api.aiExchanges(aiExchangesRequestParams(params)),
    staleTime: 15_000,
  });
  const rows: AIExchange[] | null | undefined = useMemo(
    () => (q.isPending ? undefined : q.isError ? null : q.data?.rows ?? []),
    [q.isPending, q.isError, q.data]);
  const total = q.data?.total ?? 0;
  const hasMore = q.data?.hasMore ?? false;
  const filtered = !!(st.feedback || st.q || st.user || st.tier);

  const dt = useDataTable<AIExchange>({ storageKey: 'ai-exchanges', columns: cols, rows: rows ?? [] });
  const state: Omit<DataTableStateProps<AIExchange>, 'dt'> =
    rows === undefined ? { kind: 'loading' }
    : rows === null ? { kind: 'error' }
    : st.page > 0 && total > 0
      ? { kind: 'empty', message: t('ui.ai.x.pageEmpty', lang) }
    : filtered
      ? { kind: 'empty', message: t('ui.ai.x.filteredEmpty', lang) }
      : { kind: 'empty', message: t('ui.ai.x.empty', lang) };
  const noLLM = useMemo(() => (rows ?? []).filter(x => !exchangeUsedLLM(x)).length, [rows]);
  const votes = useMemo(() => exchangeFeedbackCounts(rows ?? []), [rows]);
  const selected = selectedId ? (rows ?? []).find(x => x.exchangeId === selectedId) : undefined;
  // Son sayfa yalnız KESİN ve sunucu ofset tavanı içinde ulaşılabilirken (Pager sözleşmesi).
  const lastPageRaw = total > 0 ? Math.ceil(total / EXCHANGES_PAGE_SIZE) - 1 : -1;
  const lastPage = lastPageRaw >= 0 && lastPageRaw * EXCHANGES_PAGE_SIZE <= EXCHANGES_MAX_OFFSET ? lastPageRaw : undefined;

  const [csvBusy, setCsvBusy] = useState(false);
  const [csvErr, setCsvErr] = useState<string | null>(null);
  const downloadCSV = () => {
    setCsvBusy(true);
    setCsvErr(null);
    api.aiExchangesCSV(aiExchangesCSVParams(params))
      .catch((e: unknown) => setCsvErr(apiErrorText(e)))
      .finally(() => setCsvBusy(false));
  };

  return (
    <div className="card" style={{ marginTop: 16 }}>
      <div className="ov-card-h">
        <h3>{t('ui.ai.x.title', lang)}</h3>
        <span className="ov-sub">
          {t('ui.ai.x.sub', lang)}
        </span>
        <span style={{ marginLeft: 'auto', display: 'inline-flex', gap: 10, alignItems: 'center' }}>
          {rows && rows.length > 0 && (
            <span style={{ fontSize: 11, color: 'var(--text3)' }}
              title={t('ui.ai.x.countsTitle', lang)}>
              {tf('ui.ai.x.counts', lang, { a: fmtNum(total), b: fmtNum(noLLM), c: fmtNum(votes.up), d: fmtNum(votes.down) })}
            </span>
          )}
        </span>
      </div>
      <div className="ov-card-b">
        <PageControls className="ai-exch-controls" actions={
          <>
            {csvErr && <span className="ai-exch-csv-err" title={csvErr}>{t('ui.ai.x.csvFail', lang)}</span>}
            <Button variant="secondary" size="sm" onClick={downloadCSV} loading={csvBusy}
              disabled={!rows || total === 0}
              title={tf('ui.ai.x.csvTitle', lang, { m: csvCapLabel(lang) })}>
              {tf('ui.ai.x.csv', lang, { m: csvCapLabel(lang) })}
            </Button>
          </>
        }>
          <Input type="search" className={cn('ai-exch-search', FIELD_SURFACE)} value={qText} onChange={e => onSearch(e.target.value)}
            placeholder={t('ui.ai.x.searchPh', lang)} aria-label={t('ui.ai.x.search', lang)} />
          <ExchangeUserPicker value={userText} onChange={setUserText}
            onCommit={v => setUrl({ user: v })} from={win.from} to={win.to} />
          {/* Kapalı küme (aisurface kademeleri, ~15) — katalog değil, sunucu araması gerekmez. */}
          <NativeSelect size="sm" className={cn('ai-exch-tier', FIELD_SURFACE)} value={st.tier} onChange={e => setUrl({ tier: e.target.value })}
            aria-label={t('ui.ai.x.tierAria', lang)}>
            {exchangeTierOptions(lang).map(o => <NativeSelectOption key={o.value} value={o.value}>{o.label}</NativeSelectOption>)}
          </NativeSelect>
          <SegmentedControl size="sm" aria-label={t('ui.ai.x.fbAria', lang)}
            value={st.feedback} onChange={setFeedback} options={exchangeFeedbackFilters(lang)} />
          {filtered && (
            <Button variant="secondary" size="sm" onClick={clearFilters}>{t('aiObs.clear', lang)}</Button>
          )}
        </PageControls>
        <div className="table-wrap">
          <table {...dt.tableProps}>
            <DataTableColgroup dt={dt} />
            <DataTableHead dt={dt} />
            <tbody>
              {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...state} /> : dt.sortedRows.map(x => (
                <tr key={x.exchangeId} className="cv-row" {...rowActivation(() => setSelected(x.exchangeId))}>
                  <DataTableCell dt={dt} col="time" row={x} value={tsCompact(x.createdAt)} title={tsLong(x.createdAt)} />
                  {/* v0.10.1645 — satır kompakt kalır; title açıklanan öznenin TAM kimliğini taşır */}
                  <DataTableCell dt={dt} col="question" row={x} value={x.question || null} title={exchangeSubjectRef(x)?.question || x.question || undefined} />
                  <DataTableCell dt={dt} col="tier" row={x}>
                    {exchangeTierLabel(x, lang)}{x.deep && <span className="badge b-info" style={{ marginLeft: 6 }}>{t('ui.ai.x.deepBadge', lang)}</span>}
                  </DataTableCell>
                  <DataTableCell dt={dt} col="model" row={x} value={exchangeModelLabel(x, lang)} />
                  <DataTableCell dt={dt} col="duration" row={x} value={`${fmtNum(x.durationMs)} ms`} />
                  <DataTableCell dt={dt} col="tokens" row={x} value={exchangeTokensLabel(x)} />
                  <DataTableCell dt={dt} col="status" row={x}>
                    <StatusBadge ex={x} />
                  </DataTableCell>
                  <DataTableCell dt={dt} col="feedback" row={x} value={exchangeFeedbackLabel(x)} />
                  <DataTableCell dt={dt} col="user" row={x} value={x.userEmail || x.userId || null} />
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {(st.page > 0 || hasMore) && (
          <Pager mode="offset" count="exact" total={total} page={st.page} pageSize={EXCHANGES_PAGE_SIZE}
            hasMore={hasMore} onPage={p => setUrl({ page: p })} lastReachablePage={lastPage} />
        )}
      </div>
      {selected && <ExchangeDrawer ex={selected} onClose={() => setSelected('')} onOpenCall={onOpenCall} />}
    </div>
  );
}

function StatusBadge({ ex }: { ex: AIExchange }) {
  const b = exchangeStatusBadge(ex, useLang());
  return <span className={`badge ${b.cls}`} title={ex.errorMsg || undefined}>{b.label}</span>;
}

function ExchangeDrawer({ ex, onClose, onOpenCall }: { ex: AIExchange; onClose: () => void; onOpenCall: (id: string) => void }) {
  const lang = useLang();
  const cols = useMemo(() => callCols(lang), [lang]);
  const callDt = useDataTable<AIExchangeCall>({ storageKey: 'ai-exchange-calls', columns: cols, rows: ex.calls ?? [] });
  const convHref = exchangeConversationHref(ex);
  // v0.10.1645 — açıklanan öznenin tam kimliği (eski satırda bağlam kimliğinden).
  const subj = exchangeSubjectRef(ex);
  const loopTiming = exchangeLoopTiming(ex, lang); // v0.10.2318
  return (
    <DetailSheet open onOpenChange={o => { if (!o) onClose(); }} width={680} resizeKey="coremetry-ai-exchange-drawer-w"
      title={exchangeTierLabel(ex, lang)}
      badges={
        <>
          <StatusBadge ex={ex} />
          {!exchangeUsedLLM(ex) && <span className="badge b-gray">{noLlmLabel(lang)}</span>}
        </>
      }>
      <div style={{ paddingTop: 10, display: 'flex', flexDirection: 'column', gap: 16 }}>
        <KeyValue items={[
          { k: t('aiObs.col.time', lang), v: tsLong(ex.createdAt) },
          { k: t('loopH.f.tier', lang), v: exchangeTierLabel(ex, lang) },
          { k: t('ui.ai.x.deep', lang), v: ex.deep ? t('aiGeneralQ.on', lang) : t('aiGeneralQ.off', lang) },
          { k: 'Model', v: exchangeModelLabel(ex, lang) },
          { k: t('aiObs.col.duration', lang), v: `${fmtNum(ex.durationMs)} ms` },
          // v0.10.2318 — döngü kırılımı yalnız biliniyorsa (eski satır: satır yok).
          ...(loopTiming ? [{ k: t('ui.ai.x.loopTimes', lang), v: loopTiming }] : []),
          { k: exchangeTokensKey(ex, lang), v: exchangeTokensLabel(ex) },
          { k: t('anomalyWindow.col.feedback', lang), v: ex.feedbackComment ? `${exchangeFeedbackLabel(ex)} — ${ex.feedbackComment}` : exchangeFeedbackLabel(ex) },
          // v0.10.1280 — oyun bağlandığı ai_calls satırı (boş = exchange düzeyinde oy).
          { k: t('ui.ai.x.ratedCall', lang), v: ex.feedbackCallId || null, mono: true },
          { k: t('aiObs.col.user', lang), v: ex.userEmail || ex.userId || null },
          {
            k: t('ui.ai.x.conv', lang),
            v: convHref
              ? <Link to={convHref} title={t('ui.ai.conv.ownerOnly', lang)}>{ex.turn ? tf('ui.ai.conv.turnOpen', lang, { t: ex.turn }) : t('ui.ai.conv.open', lang)}</Link>
              : null,
          },
          { k: 'Exchange', v: ex.exchangeId, mono: true },
          ...(subj ? [{
            k: exchangeSubjectLabel(subj.kind, lang),
            v: !subj.full
              ? <span title={t('ui.ai.x.shortId', lang)}>{subj.id}</span>
              : subj.kind === 'trace'
                ? <Link to={traceHref(subj.id)} title={t('ui.ai.x.openTrace', lang)}>{subj.id}</Link>
                : subj.id,
            mono: true,
            actions: subj.full ? <CopyButton value={subj.id} title={t('ui.ai.x.copyId', lang)} /> : undefined,
          }] : []),
        ]} />
        {ex.errorMsg && (
          <SheetSection title={t('aiObs.drawer.error', lang)}>
            <pre style={{ ...SAMPLE_STYLE, color: 'var(--err)' }}>{ex.errorMsg}</pre>
          </SheetSection>
        )}
        <SheetSection title={t('aiObs.gapCol.question', lang)}>
          <pre style={SAMPLE_STYLE}>{subj?.question || ex.question || t('aiObs.drawer.empty', lang)}</pre>
        </SheetSection>
        <SheetSection title={t('ui.ai.x.answer', lang)}>
          <pre style={SAMPLE_STYLE}>{ex.answer || t('aiObs.drawer.empty', lang)}</pre>
        </SheetSection>
        <SheetSection title={tf('ui.ai.x.subCalls', lang, { x: exchangeCallsSummary(ex, lang) })}>
          <div className="table-wrap">
            <table {...callDt.tableProps}>
              <DataTableColgroup dt={callDt} />
              <DataTableHead dt={callDt} />
              <tbody>
                {callDt.sortedRows.length === 0
                  ? <DataTableState dt={callDt} kind="empty" message={t('ui.ai.x.noCalls', lang)} />
                  : callDt.sortedRows.map(c => (
                    <tr key={c.id} className="cv-row" {...rowActivation(() => onOpenCall(c.id))}>
                      <DataTableCell dt={callDt} col="surface" row={c}>
                        {c.llm ? c.surface : tf('ui.ai.x.marker', lang, { x: c.surface })}
                        {/* v0.10.1280 — oyun bağlandığı çağrı (cevabı üreten satır) */}
                        {ex.feedbackCallId === c.id && ex.feedback && (
                          <span className={`badge ${ex.feedback === -1 ? 'b-err' : 'b-ok'}`} style={{ marginLeft: 6 }}
                            title={t('ui.ai.x.fbHere', lang)}>{exchangeFeedbackLabel(ex)}</span>
                        )}
                      </DataTableCell>
                      <DataTableCell dt={callDt} col="model" row={c} value={c.model || null} />
                      <DataTableCell dt={callDt} col="duration" row={c} value={`${fmtNum(c.durationMs)} ms`} />
                      <DataTableCell dt={callDt} col="tokens" row={c} value={c.llm ? `${c.inputTokens} / ${c.outputTokens}` : '—'} />
                      <DataTableCell dt={callDt} col="status" row={c}>
                        {c.status === 'error' ? <span className="badge b-err">error</span> : <span className="badge b-gray">{c.status || 'ok'}</span>}
                      </DataTableCell>
                    </tr>
                  ))}
              </tbody>
            </table>
          </div>
        </SheetSection>
      </div>
    </DetailSheet>
  );
}

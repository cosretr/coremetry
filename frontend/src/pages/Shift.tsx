import { apiErrorText } from '@/lib/apiErrorText';
import { enTerms } from '@/lib/enTerms';
import { windowText } from '@/lib/format/duration';
import { useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { Button } from '@/components/ui/Button';
import { SegmentedControl } from '@/components/ui'; // v0.10.914 dilim 2 (buton bütünlüğü)
import { IconSparkles } from '@/components/icons';
import { useDataTable, DataTableColgroup, DataTableHead, DataTableState, type ColumnDef, type DataTableStateProps } from '@/components/ui/DataTable';
import { api } from '@/lib/api';
import { tsLong, fmtFixed, fmtPct, fmtMs } from '@/lib/utils';
import { serviceHref, eventLifespanWindow, exceptionGroupWindow } from '@/lib/serviceHref';
import { SHIFT_WINDOWS, normalizeShiftWindow, shiftWindowNs } from './shift/shiftWindow';
import type { Problem, ChangedService, ExceptionGroup } from '@/lib/types';
import { PageShell } from '@/components/coremetry/PageShell';
import { RenderedMarkdown } from '@/components/Markdown';
import { t, tf, useLang, useT, type Lang, uiT, stateText } from '@/lib/i18n';
import { AiGeneratedMark } from '@/components/ai/AiGeneratedMark'; // wave 3 — AI içeriği etiketi
import { EntityLink } from '@/components/coremetry/entity/EntityLink';

// Shift.tsx — /shift vardiya özeti (v0.9.1072, Faz 3.2; mockup
// operatör-onaylı). Vardiya devri bugüne dek 4 sayfa gezilerek
// yapılıyordu; burada üç tablo + tek ✨: pencerede açılan/çözülen
// problemler, en çok kötüleşen servisler, pencerede doğan exception
// imzaları. Liste-üstü KPI/grafik bloğu BİLİNÇLİ yok (v0.9.834-835
// operatör kararı — tablo+yoğunluk dili).
//
// Pencere ?w= URL'de (rung'lu — sunucu tek otorite; SavedViewsBar yok,
// paylaşılabilir link yeter). AI anlatımı inline panelde (SlowQueries
// emsali) — tek-atış sonuç, çekmece sohbeti değil.

const problemCols = (lang: Lang): ColumnDef<Problem>[] => [
  { id: 'prio', label: t('inbox.f.priority', lang), sortValue: p => p.priority ?? 'P9', width: 80, keepWidth: true },
  { id: 'service', label: t('search.facet.service', lang), sortValue: p => p.service, width: 180 },
  { id: 'rule', label: t('inbox.kind.problem', lang), sortValue: p => p.ruleName, width: 240 },
  { id: 'opened', label: t('ui.g.opened', lang), sortValue: p => p.startedAt, numeric: true, width: 164 },
  { id: 'state', label: t('ui.f.hcState', lang), sortValue: p => (p.resolvedAt ? 1 : 0), width: 216, keepWidth: true },
  { id: 'rc', label: t('case.f.cause', lang), sortValue: p => p.rootCause?.topSuspect ?? '', width: 220 },
];

const worseCols = (lang: Lang): ColumnDef<ChangedService>[] => [
  { id: 'service', label: t('search.facet.service', lang), sortValue: c => c.service, width: 200 },
  { id: 'err', label: t('aiObs.kpi.errorRate', lang), sortValue: c => c.errDeltaPct, numeric: true, width: 230 },
  { id: 'p99', label: 'P99', sortValue: c => c.p99DeltaPct, numeric: true, width: 220 },
  { id: 'rate', label: 'Rate', sortValue: c => c.rateDeltaPct, numeric: true, width: 210 },
  { id: 'score', label: 'Skor', sortValue: c => c.score, numeric: true, width: 80 },
];

const excCols = (lang: Lang): ColumnDef<ExceptionGroup>[] => [
  { id: 'type', label: t('ui.g.type', lang), sortValue: g => g.type, width: 320 },
  { id: 'service', label: t('search.facet.service', lang), sortValue: g => g.service, width: 180 },
  { id: 'first', label: t('ui.g.firstSeen', lang), sortValue: g => g.firstSeen, numeric: true, width: 164 },
  { id: 'occ', label: t('dbErr.col.count', lang), sortValue: g => g.occurrences, numeric: true, width: 90 },
];

export default function ShiftPage() {
  const lang = useLang();
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const [searchParams, setSearchParams] = useSearchParams();
  const w = normalizeShiftWindow(searchParams.get('w'));
  const setW = (next: string) => {
    setSearchParams(prev => {
      const p = new URLSearchParams(prev);
      if (next === '12h') p.delete('w'); else p.set('w', next);
      return p;
    }, { replace: true });
  };

  const q = useQuery({
    queryKey: ['shift', w],
    queryFn: () => api.shiftSummary(w),
    staleTime: 55_000, // sunucu cache TTL'i 60s — çift fetch yok
  });

  // ✨ tek-atış anlatım — inline panel (SlowQueries emsali). Fetch yalnız
  // tıkla (ES/LLM maliyet disiplini: hiçbir şey önceden istenmez).
  const [ai, setAi] = useState<{ busy: boolean; text: string | null; err: string | null }>({ busy: false, text: null, err: null });
  const explain = async () => {
    setAi({ busy: true, text: null, err: null });
    try {
      const r = await api.explainShift(w);
      setAi({ busy: false, text: r.explanation, err: null });
    } catch (e) {
      setAi({ busy: false, text: null, err: apiErrorText(e, t('ui.g.theNarrativeCouldNotBe', lang)) });
    }
  };

  const problems = useMemo(() => q.data?.problems ?? [], [q.data]);
  const worsened = useMemo(() => q.data?.worsened ?? [], [q.data]);
  // v0.10.1090 — sunucu yöne göre gruplar (shiftChangeGroups): iyileşen
  // servis artık "kötüleşen" başlığı altında değil.
  const lost = useMemo(() => q.data?.lost ?? [], [q.data]);
  const improved = useMemo(() => q.data?.improved ?? [], [q.data]);
  const excs = useMemo(() => q.data?.newExceptions ?? [], [q.data]);

  // v0.9.1322 (§3.1 K3) — "en çok kötüleşen" satırının kendi zaman damgası
  // YOK (ChangedService iki pencerenin kıyası), dürüst penceresi sayfanın
  // baktığı aralık. Date.now() render'da çağrılmaz — useMemo veri her
  // tazelendiğinde (dataUpdatedAt) yeniden hesaplar; çıplak bir now()
  // her render'da yeni href üretirdi (v0.5.184 sınıfının akrabası).
  const lostRead = (k: string) => !!q.data?.failed?.includes(k);
  const rowsState = (k: string, message: string): Omit<DataTableStateProps<never>, 'dt'> =>
    lostRead(k) ? { kind: 'error', onRetry: () => { void q.refetch(); } } : { kind: 'empty', message };
  const pageWindow = useMemo(() => shiftWindowNs(w), [w, q.dataUpdatedAt]);

  const probCols = useMemo(() => problemCols(lang), [lang]);
  const changeCols = useMemo(() => worseCols(lang), [lang]);
  const excColumns = useMemo(() => excCols(lang), [lang]);
  const probT = useDataTable({ rows: problems, columns: probCols, storageKey: 'shift-problems', initialSort: { id: 'opened', dir: 'desc' } });
  const worseT = useDataTable({ rows: worsened, columns: changeCols, storageKey: 'shift-worsened', initialSort: { id: 'score', dir: 'desc' } });
  const lostT = useDataTable({ rows: lost, columns: changeCols, storageKey: 'shift-lost', initialSort: { id: 'score', dir: 'desc' } });
  const betterT = useDataTable({ rows: improved, columns: changeCols, storageKey: 'shift-improved', initialSort: { id: 'score', dir: 'desc' } });
  const excT = useDataTable({ rows: excs, columns: excColumns, storageKey: 'shift-exceptions', initialSort: { id: 'occ', dir: 'desc' } });

  return (
    <>
    <Topbar title={tn('nav.shift')} />
    <PageShell>
      <div style={{ display: 'flex', alignItems: 'center', gap: 10, margin: '10px 0 16px' }}>
        <SegmentedControl size="sm" aria-label={t('ui.g.shiftWindow', lang)} value={w} onChange={setW}
          options={SHIFT_WINDOWS.map(win => ({ value: win, label: tf('ui.g.last', lang, { a: windowText(win) }) }))} />
        <Button variant="secondary" size="sm" onClick={explain} disabled={ai.busy}
          title={t('ui.t.aiNarratesPreparedEvidence', lang)}>
          <IconSparkles /> {t('ui.t.narrateShift', lang)}
        </Button>
      </div>

      {/* Faz 0.5 — model markdown üretiyor; burası ham basıyordu, yani
          "kalın" işaretleri ekranda yıldızlarıyla görünüyordu: v0.9.641'in
          CopilotExplain'de düzelttiği kusurun aynısı, üç yüzey daha.
          pre-wrap KALKTI — RenderedMarkdown kendi p/ul bloklarını kuruyor,
          ikisi birlikte satır aralarını ikiye katlıyor. */}
      {(ai.busy || ai.text || ai.err) && (
        <div style={{
          padding: '12px 14px', marginBottom: 16, borderRadius: 6,
          background: 'var(--bg2)', border: '1px solid var(--border)',
          fontSize: 12.5, lineHeight: 1.55,
        }}>
          <div style={{ fontSize: 10.5, fontWeight: 700, letterSpacing: 0.4, color: 'var(--text2)', marginBottom: 6 }}>
            {t('ui.t.aiShiftNarrative', lang)} {ai.text && <AiGeneratedMark style={{ marginLeft: 6 }} />}
          </div>
          {ai.busy && <Spinner />}
          {ai.err && <span style={{ color: 'var(--err)' }}>{ai.err}</span>}
          {ai.text && <RenderedMarkdown text={ai.text} />}
        </div>
      )}

      {q.isPending && <Spinner />}
      {q.isError && (
        <Empty icon="✗" title={t('ui.t.shiftSummaryCouldNot', lang)}>
          {t('ui.t.apiShiftRequestFailed', lang)}
        </Empty>
      )}
      {q.data && (
        <>
          <Section title={tf('ui.g.problemsOpenedInTheWindow', lang, { a: lostRead('problems') ? '—' : q.data.problemsTotal })}
            sub={q.data.problemsTotal > problems.length
              ? tf('ui.g.showingTheNewestClosedOnes', lang, { a: problems.length })
              : t('ui.g.closedOnesAreDimmedWhat', lang)}>
            {/* v0.10.954 — tablo standardı T12: üç bölümün boş hâli tablonun
                İÇİNDE, başlık durur (özet düzeyi yükleniyor / hata yukarıda). */}
            <div className="dt-box">
            <table {...probT.tableProps}>
              <DataTableColgroup dt={probT} />
              <DataTableHead dt={probT} />
              <tbody>
                {problems.length === 0 ? <DataTableState dt={probT} {...rowsState('problems', t('ui.t.noProblemsOpenedWindow', lang))} /> : probT.sortedRows.map((p: Problem) => (
                  <tr key={p.id} style={p.resolvedAt ? { opacity: 0.45 } : undefined}>
                    <td>{p.priority && <span className={`badge ${p.priority === 'P1' ? 'b-err' : p.priority === 'P2' ? 'b-warn' : 'b-info'}`}>{p.priority}</span>}</td>
                    <td><EntityLink to={{ kind: 'subject', service: p.service, subjectKind: p.kind, opts: { range: eventLifespanWindow(p) } }} /></td>
                    <td><Link to={`/problems?problem=${encodeURIComponent(p.id)}`}>{p.ruleName}</Link></td>
                    <td className="mono">{tsLong(p.startedAt)}</td>
                    <td>{p.resolvedAt ? tf('ui.g.closed', lang, { a: tsLong(p.resolvedAt) }) : stateText(p.status)}</td>
                    <td title={p.rootCause?.topSuspect ?? ''}>
                      {p.rootCause?.topSuspect
                        ? `${p.rootCause.topSuspect} (%${Math.round((p.rootCause.confidence ?? 0) * 100)})`
                        : p.recentDeploy ? uiT('ui.m.deploy3', { a: p.recentDeploy.version ? ` ${p.recentDeploy.version}` : '' }) : '—'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            </div>
          </Section>

          <Section title={t('ui.t.servicesThatGotWorse', lang)}
            sub={t('ui.t.windowVsPreviousWindow', lang)}>
            <div className="dt-box">
            <table {...worseT.tableProps}>
              <DataTableColgroup dt={worseT} />
              <DataTableHead dt={worseT} />
              <tbody>
                {worsened.length === 0 ? <DataTableState dt={worseT} {...rowsState('changes', t('ui.t.nothingNotableNoService', lang))} /> : worseT.sortedRows.map((c: ChangedService) => changeRow(c, pageWindow))}
              </tbody>
            </table>
            </div>
          </Section>

          <Section title={t('ui.t.servicesThatLostTraffic', lang)}
            sub={t('ui.t.trafficDropped90Neither', lang)}>
            <div className="dt-box">
            <table {...lostT.tableProps}>
              <DataTableColgroup dt={lostT} />
              <DataTableHead dt={lostT} />
              <tbody>
                {lost.length === 0 ? <DataTableState dt={lostT} {...rowsState('changes', t('ui.t.noServiceLostIts', lang))} /> : lostT.sortedRows.map((c: ChangedService) => changeRow(c, pageWindow))}
              </tbody>
            </table>
            </div>
          </Section>

          <Section title={t('ui.t.servicesThatImproved', lang)}
            sub={t('ui.t.errorsP99DroppedOr', lang)}>
            <div className="dt-box">
            <table {...betterT.tableProps}>
              <DataTableColgroup dt={betterT} />
              <DataTableHead dt={betterT} />
              <tbody>
                {improved.length === 0 ? <DataTableState dt={betterT} {...rowsState('changes', t('ui.t.noServiceImproved', lang))} /> : betterT.sortedRows.map((c: ChangedService) => changeRow(c, pageWindow))}
              </tbody>
            </table>
            </div>
          </Section>

          <Section title={tf('ui.g.newExceptionSignatures', lang, { a: lostRead('exceptions') ? '—' : q.data.newExceptionsTotal })}
            sub={q.data.newExceptionsTotal > excs.length
              ? tf('ui.g.firstSeenInThisWindow', lang, { a: excs.length })
              : t('ui.g.firstSeenInThisWindow2', lang)}>
            <div className="dt-box">
            <table {...excT.tableProps}>
              <DataTableColgroup dt={excT} />
              <DataTableHead dt={excT} />
              <tbody>
                {excs.length === 0 ? <DataTableState dt={excT} {...rowsState('exceptions', t('ui.t.noNewSignatureNo', lang))} /> : excT.sortedRows.map((g: ExceptionGroup) => (
                  <tr key={g.fingerprint}>
                    <td className="mono" title={g.type}>
                      <Link to={`/problems?exc=${encodeURIComponent(g.fingerprint)}`}>{g.type}</Link>
                    </td>
                    <td><EntityLink to={{ kind: 'service', name: g.service, opts: { range: exceptionGroupWindow(g) } }}>{g.service}</EntityLink></td>
                    <td className="mono">{tsLong(g.firstSeen)}</td>
                    <td className="num">{g.occurrences}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            </div>
          </Section>
        </>
      )}
    </PageShell>
    </>
  );
}

function Section({ title, sub, children }: { title: string; sub?: string; children: React.ReactNode }) {
  return (
    <div style={{ marginBottom: 22 }}>
      <div style={{ display: 'flex', alignItems: 'baseline', gap: 8, marginBottom: 8 }}>
        <span style={{ fontSize: 11, fontWeight: 700, letterSpacing: 0.4, textTransform: 'uppercase', color: 'var(--text2)' }}>{enTerms(title)}</span>
        {sub && <span style={{ fontSize: 10.5, color: 'var(--text3)' }}>{sub}</span>}
      </div>
      {children}
    </div>
  );
}

// changeRow — üç değişim tablosunun (kötüleşen / trafiği kesilen /
// iyileşen) ortak satırı; sütunlar WORSE_COLS.
function changeRow(c: ChangedService, pageWindow: { fromNs: number; toNs: number }) {
  return (
    <tr key={c.service}>
      <td><EntityLink to={{ kind: 'service', name: c.service, opts: { range: pageWindow } }}>{c.service}</EntityLink></td>
      <td className="num">{deltaCell(c.baselineErrorRate * 100, c.currentErrorRate * 100, '%', c.errDeltaPct)}</td>
      <td className="num">{deltaCell(c.baselineP99Ms, c.currentP99Ms, 'ms', c.p99DeltaPct)}</td>
      <td className="num">{deltaCell(c.baselineRate, c.currentRate, '/s', c.rateDeltaPct)}</td>
      <td className="num">{fmtFixed(c.score, 1)}</td>
    </tr>
  );
}

function deltaCell(base: number, cur: number, unit: string, deltaPct: number) {
  if (base === 0 && cur === 0) return <span style={{ color: 'var(--text3)' }}>—</span>;
  // v0.10.929 (K5) — iyileşme nötr (--text2), kötüleşme kırmızı kalır;
  // eşit değer (cur === base) nötr ve ok işaretsiz (eskiden yeşil '↓').
  const worse = cur > base;
  const val = (v: number) => (unit === 'ms' ? fmtMs(v) : unit === '%' ? fmtPct(v, 1) : `${fmtFixed(v, 1)}${unit}`);
  const arrow = cur > base ? ' ↑' : cur < base ? ' ↓' : '';
  return (
    <span style={{ color: worse ? 'var(--err)' : 'var(--text2)' }}>
      {val(base)} → {val(cur)} ({deltaPct > 0 ? '+' : ''}{fmtPct(deltaPct, 0)}){arrow}
    </span>
  );
}

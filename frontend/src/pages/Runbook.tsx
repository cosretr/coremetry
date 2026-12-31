import { Suspense, useEffect, useMemo, useState } from 'react';
import { TabStrip as UiTabStrip } from '@/components/ui/TabStrip'; // v0.10.456 (D5) — sayfanın yerel TabStrip sarmalayıcısıyla ad çakışmasın
import { useNavigate, useSearchParams } from 'react-router';
import {
  Hand, Search, Globe, Code, SquareTerminal, Play, GripVertical, X,
  TriangleAlert, ListChecks, type LucideIcon,
} from 'lucide-react';
import { useConfirm } from '@/components/ui/ConfirmDialog';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { useAuth } from '@/components/AuthProvider';
import { RenderedMarkdown } from '@/components/Markdown';
import { Button } from '@/components/ui/Button';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef, type DataTableStateProps } from '@/components/ui/DataTable';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { useRunbook, useUpdateRunbook, useDeleteRunbook, useRunbookExecutions, useExecuteRunbook } from '@/lib/queries';
import { IconSparkles } from '@/components/icons';
import { aiErrorHint } from '@/lib/aiErrors';
import { tsLong, fmtMs } from '@/lib/utils';
import type { AuditEntry, Runbook, RunbookStep, RunbookStepKind, RunbookExecution } from '@/lib/types';
import { ActionRow } from '@/components/coremetry/ActionRow';
import { PageShell } from '@/components/coremetry/PageShell';
import { useT, useLang, tf, t as tl, type Lang, uiT } from '@/lib/i18n';
import { AiGeneratedMark } from '@/components/ai/AiGeneratedMark'; // wave 3 — AI içeriği etiketi

// Bağlamsal vurgu (durum anahtarı değil): satırda tek dolu düğme, sıradaki iş.
const ACTION_EMPHASIS = {
  dirty: { save: 'primary', run: 'secondary' },
  clean: { save: 'secondary', run: 'primary' },
} as const;

// Runbook detail (v0.7.0) — Overview + the Steps editor (the OneUptime
// "Runbook Steps" surface: kind cards to add, drag-to-reorder, per-step
// kind-specific fields). Executions + the runner + Audit Logs tabs land
// in increment 4b. Editor+ authors; viewers see everything read-only.

// Step-kind glyphs are lucide components (rendered via <Icon size strokeWidth/>,
// colour inherits currentColor) — same convention as the sidebar nav icons.
const KIND_META: { kind: RunbookStepKind; icon: LucideIcon; label: string; desc: string }[] = [
  // label / desc: i18n anahtarları (runbookP.kind.*), çizimde çevrilir.
  { kind: 'manual',     icon: Hand,          label: 'runbookP.kind.manual',     desc: 'runbookP.kind.manual.desc' },
  { kind: 'query',      icon: Search,        label: 'runbookP.kind.query',      desc: 'runbookP.kind.query.desc' },
  { kind: 'http',       icon: Globe,         label: 'runbookP.kind.http',       desc: 'runbookP.kind.http.desc' },
  { kind: 'javascript', icon: Code,          label: 'runbookP.kind.javascript', desc: 'runbookP.kind.javascript.desc' },
  { kind: 'bash',       icon: SquareTerminal, label: 'runbookP.kind.bash',      desc: 'runbookP.kind.bash.desc' },
];

const EXEC_BADGE: Record<string, string> = {
  running: 'b-info', waiting_for_user: 'b-warn', completed: 'b-ok', failed: 'b-err', cancelled: 'b-gray',
};
const STEP_TERMINAL = ['completed', 'skipped', 'failed'];
function fmtDur(ns: number): string {
  const s = Math.max(0, Math.round(ns / 1e9));
  return fmtMs(s * 1000);
}

type Tab = 'overview' | 'steps' | 'executions' | 'audit';

export default function RunbookDetailPage() {
  return <Suspense fallback={<Spinner />}><Inner /></Suspense>;
}

function Inner() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const lang = useLang();
  const [sp, setSp] = useSearchParams();
  const navigate = useNavigate();
  const { user } = useAuth();
  const canEdit = user?.role === 'admin' || user?.role === 'editor';
  const id = sp.get('id') ?? '';
  // v0.10.1293 — AI SRE önerisinden gelen "Runbook'u aç": çalıştırma bu
  // probleme bağlanır (POST execute {problemId}; mevcut runbook.execute
  // audit'i). Çalıştırmayı yine İNSAN başlatır — sayfa kendiliğinden koşmaz.
  const problemId = (sp.get('problemId') ?? '').trim();

  const rbQ = useRunbook(id);
  const updateRb = useUpdateRunbook();
  const deleteRb = useDeleteRunbook();
  const executeRb = useExecuteRunbook();
  const confirm = useConfirm();

  // Local editable draft, hydrated from the loaded runbook. While dirty
  // we don't re-hydrate so a background refetch can't clobber edits.
  const [draft, setDraft] = useState<Runbook | null>(null);
  const [dirty, setDirty] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    if (rbQ.data && !dirty) setDraft(structuredClone(rbQ.data));
  }, [rbQ.data, dirty]);

  const tp = sp.get('tab');
  const tab: Tab = tp === 'steps' || tp === 'executions' || tp === 'audit' ? tp : 'overview';
  const setTab = (t: Tab) => setSp(prev => {
    const p = new URLSearchParams(prev);
    if (t === 'overview') p.delete('tab'); else p.set('tab', t);
    return p;
  }, { replace: true });

  if (!id || rbQ.isError) {
    return (
      <>
        <Topbar title={tn('page.runbook')} />
        <PageShell>
          <div className="controls" style={{ marginBottom: 12 }}>
            <Button variant="secondary" size="sm" onClick={() => navigate('/runbooks')}>{tn('runbookP.back')}</Button>
          </div>
          {!id
            ? <Empty icon={<TriangleAlert size={28} strokeWidth={1.5} />} title={tn('runbookP.none.title')}>{tn('runbookP.none.body')}</Empty>
            : <Empty icon={<TriangleAlert size={28} strokeWidth={1.5} />} title={tn('runbookP.notFound.title')}>{tn('runbookP.notFound.body')}</Empty>}
        </PageShell>
      </>
    );
  }
  if (!draft) return <Spinner />;

  const patch = (p: Partial<Runbook>) => { setDraft({ ...draft, ...p }); setDirty(true); };
  // save renumbers step order to array position (the backend re-derives this
  // too, but keep the draft consistent) then persists. Throws on failure so
  // run() can abort; the Save button catches into the error banner.
  const save = async () => {
    const normalized = { ...draft, steps: draft.steps.map((s, k) => ({ ...s, order: k })) };
    await updateRb.mutateAsync({ id, patch: normalized });
    setDraft(normalized);
    setDirty(false);
  };
  const remove = async () => {
    if (!await confirm({
      title: tn('runbookP.del.title'),
      body: <><b>{draft.title}</b> {tn('runbookP.del.body')}</>,
      confirmLabel: tn('runbookP.del.confirm'),
      danger: true,
    })) return;
    try { await deleteRb.mutateAsync(id); navigate('/runbooks'); }
    catch (e) { setErr(tf('runbookP.err.delete', lang, { msg: e instanceof Error ? e.message : String(e) })); }
  };
  const run = async () => {
    setErr(null);
    try {
      if (dirty) await save(); // the run snapshots the latest steps, so persist first
      const ex = await executeRb.mutateAsync({ id, problemId: problemId || undefined });
      if (ex?.id) navigate(`/runbook-exec?id=${encodeURIComponent(ex.id)}`);
    } catch (e) { setErr(tf('runbookP.err.run', lang, { msg: e instanceof Error ? e.message : String(e) })); }
  };

  const addStep = (kind: RunbookStepKind) => {
    const step: RunbookStep = {
      id: 'st-' + Math.random().toString(36).slice(2, 10),
      order: draft.steps.length, kind, title: '', instructions: '',
      ...(kind === 'http' ? { method: 'GET' } : {}),
    };
    patch({ steps: [...draft.steps, step] });
  };
  const updateStep = (i: number, p: Partial<RunbookStep>) =>
    patch({ steps: draft.steps.map((s, k) => (k === i ? { ...s, ...p } : s)) });
  const removeStep = (i: number) => patch({ steps: draft.steps.filter((_, k) => k !== i) });
  const moveStep = (from: number, to: number) => {
    if (from === to || from < 0 || to < 0) return;
    const steps = [...draft.steps];
    const [m] = steps.splice(from, 1);
    steps.splice(to, 0, m);
    patch({ steps });
  };

  const emphasis = ACTION_EMPHASIS[dirty ? 'dirty' : 'clean'];

  return (
    <>
      <Topbar title={draft.title || tn('page.runbook')} />
      <PageShell>
        {err && (
          <div style={{ background: 'var(--bg1)', border: '1px solid var(--err)', color: 'var(--err)', borderRadius: 6, padding: '8px 12px', marginBottom: 10, fontSize: 13 }}>
            {err} <Button variant="secondary" size="sm" style={{ marginLeft: 8 }} onClick={() => setErr(null)}>{tn('runbookP.dismiss')}</Button>
          </div>
        )}
        {problemId && (
          <div className="cm-callout" style={{ marginBottom: 10 }}>
            {tn('runbookP.link.pre')} <span className="mono">{problemId}</span> {tn('runbookP.link.post')}
            {' '}{tn('runbookP.link.agent')} <b>{tn('runbookP.run')}</b> {tn('runbookP.link.start')}
          </div>
        )}
        <div className="row" style={{ alignItems: 'center', gap: 12, marginBottom: 10 }}>
          <Button variant="secondary" size="sm" onClick={() => navigate('/runbooks')}>{tn('runbookP.back')}</Button>
          {/* v0.10.929 (K5) — açık/kapalı ayar durumu; kelime taşır, renk yok. */}
          <span className="badge b-gray">
            {draft.enabled ? tn('runbookP.enabled') : tn('runbookP.disabled')}
          </span>
          {draft.createdBy && (
            <span style={{ color: 'var(--text3)', fontSize: 12 }}>{tf('runbookP.by', lang, { who: draft.createdBy })}</span>
          )}
          {/* Yerler sabit: Sil · boşluk · Kaydet · Çalıştır. Kaydet hep görünür
              (değişiklik yokken pasif); dolu düğme tek: değişiklik varken
              Kaydet, yokken Çalıştır (v0.9.1006 M4/O6 kuralı). */}
          {canEdit && (
            <span style={{ marginLeft: 'auto' }}>
              <ActionRow inline
                destructive={
                  <Button variant="ghost-danger" size="sm" loading={deleteRb.isPending} style={{ marginRight: 16 }}
                    onClick={() => void remove()}>{tn('runbookP.delete')}</Button>
                }
                secondary={
                  <Button variant={emphasis.save} size="sm" disabled={!dirty} loading={updateRb.isPending}
                    onClick={() => { setErr(null); save().catch(e => setErr(tf('runbookP.err.save', lang, { msg: e instanceof Error ? e.message : String(e) }))); }}>
                    {tn('runbookP.save')}
                  </Button>
                }
                confirm={
                  <Button variant={emphasis.run} size="sm" onClick={run} disabled={executeRb.isPending || draft.steps.length === 0 || !draft.enabled}
                    leftIcon={<Play size={14} strokeWidth={1.75} />}
                    title={!draft.enabled ? tn('runbookP.run.disabledHint') : draft.steps.length === 0 ? tn('runbookP.run.noSteps') : tn('runbookP.run.start')}>
                    {tn('runbookP.run')}
                  </Button>
                } />
            </span>
          )}
        </div>

        <TabStrip tab={tab} onChange={setTab} stepCount={draft.steps.length} />

        {tab === 'overview' && <Overview draft={draft} canEdit={canEdit} patch={patch} />}
        {tab === 'steps' && (
          <StepsEditor
            steps={draft.steps} canEdit={canEdit}
            onAdd={addStep} onUpdate={updateStep} onRemove={removeStep} onMove={moveStep}
          />
        )}
        {tab === 'executions' && <ExecutionsTab runbookId={draft.id} />}
        {tab === 'audit' && <AuditTab runbookId={draft.id} isAdmin={user?.role === 'admin'} />}
      </PageShell>
    </>
  );
}

// v0.10.945 (tablo standardı dilim 3) — ikincil hücreler renkle (S3),
// sayılar arayüz fontunda (S2); eylemler `kind: 'actions'` kolonu.
const EXEC_COLS = (lang: Lang): ColumnDef<RunbookExecution>[] => [
  { id: 'id',        label: tl('runbookP.col.run', lang),        sortValue: e => e.id,                  naturalDir: 'asc', width: 150 },
  { id: 'status',    label: tl('runbookP.col.status', lang),     sortValue: e => e.status,              naturalDir: 'asc', width: 130, keepWidth: true },
  { id: 'startedAt', label: tl('runbookP.col.started', lang),    sortValue: e => e.startedAt,           numeric: true, width: 180 },
  { id: 'steps',     label: tl('runbookP.col.steps', lang),      sortValue: e => e.stepStates.length,   numeric: true, width: 90 },
  { id: 'duration',  label: tl('runbookP.col.duration', lang),   sortValue: e => (e.completedAt ? e.completedAt - e.startedAt : 0), numeric: true, width: 110, tone: () => 'muted' },
  { id: 'startedBy', label: tl('runbookP.col.triggeredBy', lang), sortValue: e => e.startedBy ?? '',   naturalDir: 'asc', width: 200, mono: true, tone: () => 'muted' },
  // v0.10.945 — boyutlanmaz eylem kolonu: Öneri + Open ≈117px içerik + 24px dolgu.
  { id: 'open',      label: tl('runbookP.col.actions', lang),    kind: 'actions',                       width: 140, minWidth: 140 },
];

function ExecutionsTab({ runbookId }: { runbookId: string }) {
  const navigate = useNavigate();
  const lang = useLang();
  const tn = useT();
  const execCols = useMemo(() => EXEC_COLS(lang), [lang]);
  const q = useRunbookExecutions({ runbookId });
  // v0.9.1198 (Faz 5.5) — probleme bağlı tamamlanmış koşudan güncelleme
  // önerisi. Tek açık öneri (kanıt bakışı, veri sayfası değil); tıkla-getir,
  // liste prefetch'i yok. Öneri saklanmaz — uygulamak runbook'u düzenlemek.
  const [sugg, setSugg] = useState<{ execId: string; busy: boolean; text: string; err: string | null } | null>(null);
  const suggest = async (e: RunbookExecution) => {
    if (sugg?.busy) return;
    setSugg({ execId: e.id, busy: true, text: '', err: null });
    try {
      const r = await api.runbookUpdateSuggestion(e.id);
      setSugg({ execId: e.id, busy: false, text: r.explanation, err: null });
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setSugg({ execId: e.id, busy: false, text: '', err: aiErrorHint(msg) ?? msg });
    }
  };
  // v0.9.865 (tutarlılık denetimi MT1) — `?? []` okuma hatasını "No runs yet"e
  // çeviriyordu: koşmuş bir runbook hiç koşmamış gibi okunuyordu.
  const execs = q.isLoading ? undefined : q.isError ? null : q.data ?? [];
  const dt = useDataTable<RunbookExecution>({
    storageKey: 'runbook-executions', columns: execCols, rows: execs ?? [],
    initialSort: { id: 'startedAt', dir: 'desc' },
  });
  // v0.10.954 — tablo standardı T12: erken dönüşler (Spinner / QueryError /
  // Empty) kalktı; yükleniyor / hata / boş tablonun İÇİNDE, başlık durur.
  // Sıra ve tri-state aynı (v0.9.865: hata ≠ hiç koşulmamış); ↻ aynı refetch.
  const execState: Omit<DataTableStateProps<RunbookExecution>, 'dt'> =
    execs === undefined ? { kind: 'loading' }
    : execs === null ? {
      kind: 'error', onRetry: () => void q.refetch(),
      message: tn('runbookP.exec.error'),
    }
    : { kind: 'empty', message: tn('runbookP.exec.empty') };
  return (
    <div className="table-wrap">
      <table {...dt.tableProps}>
        <DataTableColgroup dt={dt} />
        <DataTableHead dt={dt} />
        <tbody>
          {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...execState} /> : dt.sortedRows.map((e: RunbookExecution) => {
            const done = e.stepStates.filter(s => STEP_TERMINAL.includes(s.status)).length;
            return (
              <tr key={e.id}>
                {/* v0.10.945 — accent2 kimlik rengi için hücre sınıfı yok: satır içi kalır. */}
                <td className="mono" style={{ color: 'var(--accent2)' }}>{e.id}</td>
                <td><span className={`badge ${EXEC_BADGE[e.status] ?? 'b-gray'}`}>{e.status.replace(/_/g, ' ')}</span></td>
                {/* Zaman damgası mono ve sola yaslı kalır (S2 yalnız sayı hücresi). */}
                <td className="mono cell-muted">{tsLong(e.startedAt)}</td>
                <DataTableCell dt={dt} col="steps" row={e} value={`${done}/${e.stepStates.length}`} />
                <DataTableCell dt={dt} col="duration" row={e} value={e.completedAt ? fmtDur(e.completedAt - e.startedAt) : '—'} />
                <DataTableCell dt={dt} col="startedBy" row={e} value={e.startedBy || '—'} />
                {/* v0.10.945 — ButtonGroup DEĞİL: grup sarar (flex-wrap), 140px
                    kolonda iki düğme alt satıra düşerdi; td tabanı nowrap tutar. */}
                <DataTableCell dt={dt} col="open" row={e}>
                  {!!e.problemId && !!e.completedAt && (
                    <Button variant="secondary" size="sm" onClick={() => suggest(e)}
                      loading={sugg?.busy === true && sugg.execId === e.id} style={{ marginRight: 6 }}
                      title={tn('runbookP.suggest.title')}>
                      <IconSparkles /> {tn('runbookP.suggest')}
                    </Button>
                  )}
                  <Button variant="secondary" size="sm" onClick={() => navigate(`/runbook-exec?id=${encodeURIComponent(e.id)}`)}>{tn('runbookP.open')}</Button>
                </DataTableCell>
              </tr>
            );
          })}
        </tbody>
      </table>
      {sugg && !sugg.busy && (
        <div className="card" style={{ marginTop: 10 }}>
          <div className="ov-card-h">
            <h3><IconSparkles /> {tn('runbookP.suggest.head')} <span className="mono" style={{ fontSize: 12 }}>{sugg.execId}</span></h3>
          </div>
          <div className="ov-card-b">
            {sugg.err ? (
              <div style={{ color: 'var(--err)', fontSize: 12 }}>{sugg.err}</div>
            ) : (
              <>
                <AiGeneratedMark style={{ marginBottom: 4 }} />
                <RenderedMarkdown text={sugg.text} />
              </>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

// v0.9.877 (tutarlılık denetimi BT4) — elle yazılmış <thead> paylaşılan
// primitife taşındı (kardeş ExecutionsTab zaten öyleydi; bu sekme tek
// istisnaydı). Kolon kümesi, sıra, etiketler ve hücre içerikleri AYNEN
// korundu; kazanılan sıralama + yeniden boyutlandırma + kalıcı genişlik.
const AUDIT_COLS = (lang: Lang): ColumnDef<AuditEntry>[] => [
  // Zaman mono ve SOLA hizalı kalıyor (numeric:true başlığı sağa iterdi) —
  // yalnız sıralanabilirlik ekleniyor.
  { id: 'time',    label: tl('runbookP.col.time', lang),    sortValue: a => a.time,                width: 170, keepWidth: true },
  { id: 'actor',   label: tl('runbookP.col.actor', lang),   sortValue: a => a.actorEmail ?? '',    naturalDir: 'asc', width: 220 },
  { id: 'action',  label: tl('runbookP.col.action', lang),  sortValue: a => a.action,              naturalDir: 'asc', width: 180 },
  { id: 'details', label: tl('runbookP.col.details', lang), sortValue: a => a.details ?? '',       naturalDir: 'asc', flex: true, mono: true, tone: () => 'faint' },
];

function AuditTab({ runbookId, isAdmin }: { runbookId: string; isAdmin: boolean }) {
  const lang = useLang();
  const tn = useT();
  const auditCols = useMemo(() => AUDIT_COLS(lang), [lang]);
  const q = useQuery({
    queryKey: ['runbook-audit', runbookId],
    queryFn: () => api.auditLog('720h', { targetId: runbookId }),
    enabled: isAdmin,
    staleTime: 30_000,
  });
  // Koşulsuz hook — her erken dönüşün (yasak / hata / boş) ÜSTÜNDE kalmalı.
  // Varsayılan sıra sunucununkiyle birebir: ListAuditLog `ORDER BY time DESC`.
  const dt = useDataTable<AuditEntry>({
    storageKey: 'runbook-audit', columns: auditCols, rows: q.data ?? [],
    initialSort: { id: 'time', dir: 'desc' },
  });
  if (!isAdmin) {
    return <Empty icon="🔒" title={tn('runbookP.audit.adminOnly')}>{tn('runbookP.audit.adminOnly.body')}</Empty>;
  }
  // v0.9.865 (tutarlılık denetimi MT1) — yasak ≠ hatalı ≠ boş. `!isAdmin`
  // yukarıda kendi dalında; burada `?? []` okuma hatasını "No audit entries"e
  // eziyordu (denetim kaydının kaybolması en pahalı yanlış-boş).
  const rows = q.isLoading ? undefined : q.isError ? null : q.data ?? [];
  // v0.10.954 — tablo standardı T12: durumlar tablonun İÇİNDE, başlık durur;
  // "Admin only" kapısı yukarıda kalır (tablo henüz anlamlı değil).
  const auditState: Omit<DataTableStateProps<AuditEntry>, 'dt'> =
    rows === undefined ? { kind: 'loading' }
    : rows === null ? { kind: 'error', onRetry: () => void q.refetch() }
    : { kind: 'empty', message: tn('runbookP.audit.empty') };
  return (
    <div className="table-wrap">
      <table {...dt.tableProps}>
        <DataTableColgroup dt={dt} />
        <DataTableHead dt={dt} />
        <tbody>
          {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...auditState} /> : dt.sortedRows.map(a => (
            <tr key={a.id}>
              <td className="mono cell-muted">{tsLong(a.time)}</td>
              <td className="mono">{a.actorEmail || '—'}</td>
              <td><span className="badge b-gray">{a.action}</span></td>
              {/* v0.10.945 — maxWidth sabit düzende etkisizdi (genişlik colgroup'ta). */}
              <DataTableCell dt={dt} col="details" row={a} value={a.details || '—'} title={a.details} />
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function TabStrip({ tab, onChange, stepCount }: {
  tab: Tab; onChange: (t: Tab) => void; stepCount: number;
}) {
  const tn = useT();
  const items: { key: Tab; label: string; hint?: string }[] = [
    { key: 'overview', label: tn('runbookP.tab.overview') },
    { key: 'steps', label: tn('runbookP.tab.steps'), hint: stepCount > 0 ? String(stepCount) : undefined },
    { key: 'executions', label: tn('runbookP.tab.executions') },
    { key: 'audit', label: tn('runbookP.tab.audit') },
  ];
  return (
    <UiTabStrip ariaLabel={tn('runbookP.tabs.aria')} value={tab} onChange={onChange} style={{ marginBottom: 16 }}
      tabs={items.map(it => ({
        key: it.key,
        label: <>{it.label}{it.hint && <span className="badge b-gray" style={{ marginLeft: 6, padding: '0 6px' }}>{it.hint}</span>}</>,
      }))} />
  );
}

// Selectable runbook-completion notification channel TYPES (v0.7.22). Mirrors
// the backend sendOne() switch (mattermost rides the slack type). The operator
// picks which of their configured channels of each type fire on completion.
const RUNBOOK_NOTIFY_TYPES: { type: string; label: string }[] = [
  { type: 'email', get label() { return uiT('ui.m.email2'); } },
  { type: 'slack', label: 'Slack' },
  { type: 'mattermost', label: 'Mattermost' }, // distinct .Type from slack — must be selectable or its channels get filtered out
  { type: 'teams', label: 'Teams' },
  { type: 'zoomchat', label: 'Zoom' },
  { type: 'webhook', label: 'Webhook' },
  { type: 'whatsapp', label: 'WhatsApp' },
];

function Overview({ draft, canEdit, patch }: {
  draft: Runbook; canEdit: boolean; patch: (p: Partial<Runbook>) => void;
}) {
  const tn = useT();
  const lang = useLang();
  const labelsText = (draft.labels ?? []).join(', ');
  return (
    <div className="grid-2" style={{ display: 'grid', gap: 16, maxWidth: 1100 }}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        <Field label={tn('runbookP.f.title')}>
          <input value={draft.title} disabled={!canEdit}
            onChange={e => patch({ title: e.target.value })} placeholder={tn('runbookP.f.title.ph')} />
        </Field>
        <Field label={tn('runbookP.f.desc')}>
          <textarea value={draft.description ?? ''} disabled={!canEdit}
            onChange={e => patch({ description: e.target.value })}
            placeholder={tn('runbookP.f.desc.ph')}
            spellCheck={false}
            style={{ minHeight: 180, fontFamily: 'var(--font-mono)', fontSize: 13, resize: 'vertical' }} />
        </Field>
        <Field label={tn('runbookP.f.labels')}>
          <input value={labelsText} disabled={!canEdit}
            onChange={e => patch({ labels: e.target.value.split(',').map(s => s.trim()).filter(Boolean) })}
            /* i18n-exempt: example label values */
            placeholder="payments, sev1, db" />
          {(draft.labels ?? []).length > 0 && (
            <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginTop: 6 }}>
              {(draft.labels ?? []).map(l => (
                <span key={l} className="badge b-gray">{l}</span>
              ))}
            </div>
          )}
        </Field>
        {canEdit && (
          <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 13 }}>
            <input type="checkbox" checked={draft.enabled}
              onChange={e => patch({ enabled: e.target.checked })} />
            {tn('runbookP.f.enabled')}
          </label>
        )}
        {canEdit && (
          <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 13 }}>
            <input type="checkbox" checked={!!draft.notifyOnComplete}
              onChange={e => patch({
                notifyOnComplete: e.target.checked,
                // Materialise the email default so the channel picker reflects
                // what will fire (the backend treats an empty selection as email).
                notifyChannels: e.target.checked && !(draft.notifyChannels && draft.notifyChannels.length)
                  ? ['email'] : draft.notifyChannels,
              })} />
            {tn('runbookP.f.notify')}
          </label>
        )}
        {canEdit && draft.notifyOnComplete && (
          <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap', fontSize: 13, paddingLeft: 24 }}>
            <span style={{ color: 'var(--text3)' }}>{tn('runbookP.f.channels')}</span>
            {RUNBOOK_NOTIFY_TYPES.map(({ type, label }) => (
              <label key={type} style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
                <input type="checkbox" checked={!!draft.notifyChannels?.includes(type)}
                  onChange={e => {
                    const cur = draft.notifyChannels ?? [];
                    patch({ notifyChannels: e.target.checked
                      ? Array.from(new Set([...cur, type]))
                      : cur.filter(x => x !== type) });
                  }} />
                {type === 'email' ? tn('runbookP.ch.email') : label}
              </label>
            ))}
            <span style={{ color: 'var(--text3)', fontSize: 11 }}>{tn('runbookP.f.channels.hint')}</span>
          </div>
        )}
        <div style={{ fontSize: 11, color: 'var(--text3)' }}>
          {tf('runbookP.f.stamps', lang, { updated: tsLong(draft.updatedAt), created: tsLong(draft.createdAt) })}
        </div>
      </div>
      <div>
        <div style={{ fontSize: 11, color: 'var(--text2)', fontWeight: 600, letterSpacing: '0.5px', textTransform: 'uppercase', marginBottom: 6 }}>
          {tn('runbookP.preview')}
        </div>
        <div style={{
          minHeight: 180, padding: 12, fontSize: 13, lineHeight: 1.55,
          background: 'var(--bg1)', border: '1px solid var(--border)', borderRadius: 8, overflowWrap: 'break-word',
        }}>
          {(draft.description ?? '').trim() === ''
            ? <span style={{ color: 'var(--text3)', fontStyle: 'italic' }}>{tn('runbookP.preview.empty')}</span>
            : <RenderedMarkdown text={draft.description ?? ''} />}
        </div>
      </div>
    </div>
  );
}

function StepsEditor({ steps, canEdit, onAdd, onUpdate, onRemove, onMove }: {
  steps: RunbookStep[]; canEdit: boolean;
  onAdd: (k: RunbookStepKind) => void;
  onUpdate: (i: number, p: Partial<RunbookStep>) => void;
  onRemove: (i: number) => void;
  onMove: (from: number, to: number) => void;
}) {
  const tn = useT();
  const [dragIdx, setDragIdx] = useState<number | null>(null);
  return (
    <div>
      <p style={{ color: 'var(--text2)', fontSize: 12, marginBottom: 12, maxWidth: 760 }}>
        {tn('runbookP.steps.intro')}
      </p>

      {steps.length === 0 ? (
        <KindCards canEdit={canEdit} onAdd={onAdd} hero />
      ) : (
        <>
          {steps.map((s, i) => (
            <StepRow key={s.id} step={s} index={i} canEdit={canEdit}
              isDragging={dragIdx === i}
              onDragStart={() => setDragIdx(i)}
              onDragEnd={() => setDragIdx(null)}
              onDropOn={() => { if (dragIdx !== null) onMove(dragIdx, i); setDragIdx(null); }}
              onChange={p => onUpdate(i, p)} onRemove={() => onRemove(i)} />
          ))}
          {canEdit && (
            <div style={{ marginTop: 16 }}>
              <div style={{ fontSize: 11, color: 'var(--text2)', fontWeight: 600, letterSpacing: '0.5px', textTransform: 'uppercase', marginBottom: 8 }}>
                {tn('runbookP.steps.add')}
              </div>
              <KindCards canEdit={canEdit} onAdd={onAdd} />
            </div>
          )}
        </>
      )}
    </div>
  );
}

function KindCards({ canEdit, onAdd, hero }: {
  canEdit: boolean; onAdd: (k: RunbookStepKind) => void; hero?: boolean;
}) {
  const tn = useT();
  if (!canEdit) {
    return hero ? <Empty icon="▤" title={tn('runbookP.steps.none')}>{tn('runbookP.steps.none.body')}</Empty> : null;
  }
  return (
    <div style={hero ? {
      border: '1px dashed var(--border)', borderRadius: 10, padding: 24,
    } : undefined}>
      {hero && (
        <div style={{ textAlign: 'center', marginBottom: 18, color: 'var(--text2)' }}>
          <ListChecks size={28} strokeWidth={1.5} />
          <h3 style={{ margin: '8px 0 2px', color: 'var(--text)' }}>{tn('runbookP.steps.hero')}</h3>
          <p style={{ color: 'var(--text2)', fontSize: 13, margin: 0 }}>
            {tn('runbookP.steps.hero.body')}
          </p>
        </div>
      )}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(190px, 1fr))', gap: 10 }}>
        {KIND_META.map(k => {
          const Glyph = k.icon;
          return (
            // v0.10.924 — buton bütünlüğü Faz 2: `all: unset` + JS hover
            // kutusu → secondary Button (odak halkası + CSS hover). Atom
            // çocukları yatay `.row`a sarar; dikey kart düzeni tek sütun span'de.
            <Button key={k.kind} variant="secondary" onClick={() => onAdd(k.kind)}
              style={{ padding: 12, textAlign: 'left' }}>
              <span style={{ display: 'flex', flexDirection: 'column', alignItems: 'flex-start' }}>
                <span style={{ color: 'var(--text2)', display: 'inline-flex' }}><Glyph size={20} strokeWidth={1.75} /></span>
                <span style={{ fontWeight: 700, marginTop: 8 }}>{tn(k.label)}</span>
                <span style={{ fontSize: 11, color: 'var(--text2)', marginTop: 4, lineHeight: 1.4 }}>{tn(k.desc)}</span>
              </span>
            </Button>
          );
        })}
      </div>
    </div>
  );
}

function StepRow({ step, index, canEdit, isDragging, onDragStart, onDragEnd, onDropOn, onChange, onRemove }: {
  step: RunbookStep; index: number; canEdit: boolean; isDragging: boolean;
  onDragStart: () => void; onDragEnd: () => void; onDropOn: () => void;
  onChange: (p: Partial<RunbookStep>) => void; onRemove: () => void;
}) {
  const tn = useT();
  const meta = KIND_META.find(k => k.kind === step.kind);
  const Glyph = meta?.icon;
  return (
    <div
      draggable={canEdit}
      onDragStart={canEdit ? onDragStart : undefined}
      onDragEnd={canEdit ? onDragEnd : undefined}
      onDragOver={canEdit ? e => e.preventDefault() : undefined}
      onDrop={canEdit ? e => { e.preventDefault(); onDropOn(); } : undefined}
      style={{
        border: '1px solid var(--border)', borderRadius: 8, padding: 12, marginBottom: 10,
        background: 'var(--bg1)', opacity: isDragging ? 0.5 : 1, cursor: canEdit ? 'grab' : 'default',
      }}>
      <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
        {canEdit && (
          <span style={{ color: 'var(--text3)', cursor: 'grab', display: 'inline-flex' }} title={tn('runbookP.step.drag')}>
            <GripVertical size={16} strokeWidth={1.75} />
          </span>
        )}
        <span className="badge b-info" style={{ whiteSpace: 'nowrap' }}>
          {Glyph && <Glyph size={12} strokeWidth={2} />}{meta ? tn(meta.label) : step.kind}
        </span>
        <input value={step.title} disabled={!canEdit}
          onChange={e => onChange({ title: e.target.value })}
          placeholder={tn('runbookP.step.title.ph')} style={{ flex: 1 }} />
        <span style={{ color: 'var(--text3)', fontSize: 11, fontFamily: 'var(--font-mono)' }}>#{index + 1}</span>
        {canEdit && (
          <Button variant="ghost-danger" size="sm" onClick={onRemove} title={tn('runbookP.step.remove')}
            aria-label={tn('runbookP.step.remove')}>
            <X size={14} strokeWidth={2} />
          </Button>
        )}
      </div>

      <textarea value={step.instructions ?? ''} disabled={!canEdit}
        onChange={e => onChange({ instructions: e.target.value })}
        placeholder={tn('runbookP.step.instr.ph')}
        spellCheck={false}
        style={{ width: '100%', marginTop: 8, minHeight: 64, fontSize: 13, resize: 'vertical' }} />

      {step.kind === 'manual' && (
        <Field label={tn('runbookP.step.expected')}>
          <input value={step.expected ?? ''} disabled={!canEdit}
            onChange={e => onChange({ expected: e.target.value })} placeholder={tn('runbookP.step.expected.ph')} />
        </Field>
      )}
      {step.kind === 'query' && (
        <Field label={tn('runbookP.step.query')}>
          <textarea value={step.query ?? ''} disabled={!canEdit}
            onChange={e => onChange({ query: e.target.value })}
            placeholder="error_rate by service where service = 'api-gateway'"
            spellCheck={false}
            className="mono" style={{ minHeight: 56, resize: 'vertical' }} />
        </Field>
      )}
      {step.kind === 'http' && (
        <div style={{ display: 'grid', gridTemplateColumns: '110px 1fr', gap: 8, marginTop: 6 }}>
          <Field label={tn('runbookP.step.method')}>
            <select value={step.method ?? 'GET'} disabled={!canEdit}
              onChange={e => onChange({ method: e.target.value })}>
              {['GET', 'POST', 'PUT', 'PATCH', 'DELETE'].map(m => <option key={m} value={m}>{m}</option>)}
            </select>
          </Field>
          {/* i18n-exempt: protocol term */}
          <Field label="URL">
            <input value={step.url ?? ''} disabled={!canEdit}
              /* i18n-exempt: example URL */
              onChange={e => onChange({ url: e.target.value })} placeholder="https://events.pagerduty.com/v2/enqueue" />
          </Field>
          <Field label={tn('runbookP.step.headers')}>
            <textarea value={headersToText(step.headers)} disabled={!canEdit}
              onChange={e => onChange({ headers: textToHeaders(e.target.value) })}
              placeholder={'Authorization: Token abc\nContent-Type: application/json'}
              spellCheck={false}
              className="mono" style={{ minHeight: 48, resize: 'vertical' }} />
          </Field>
          <Field label={tn('runbookP.step.body')}>
            <textarea value={step.body ?? ''} disabled={!canEdit}
              onChange={e => onChange({ body: e.target.value })} spellCheck={false}
              className="mono" style={{ minHeight: 48, resize: 'vertical' }} />
          </Field>
          <Field label={tn('runbookP.step.timeout')}>
            <input type="number" value={step.timeoutMs ?? ''} disabled={!canEdit}
              onChange={e => onChange({ timeoutMs: e.target.value ? Number(e.target.value) : undefined })} placeholder="10000" />
          </Field>
        </div>
      )}
      {step.kind === 'javascript' && (
        <Field label={tn('runbookP.step.script')}>
          <textarea value={step.script ?? ''} disabled={!canEdit}
            onChange={e => onChange({ script: e.target.value })}
            /* i18n-exempt: code example */
            placeholder="// return a value or call out via fetch-like API\nreturn 1 + 1;"
            spellCheck={false}
            className="mono" style={{ minHeight: 72, resize: 'vertical' }} />
        </Field>
      )}
      {step.kind === 'bash' && (
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 110px', gap: 8, marginTop: 6 }}>
          <Field label={tn('runbookP.step.command')}>
            <input value={step.command ?? ''} disabled={!canEdit}
              onChange={e => onChange({ command: e.target.value })}
              /* i18n-exempt: command example */
              placeholder="kubectl rollout restart deploy/api -n prod" style={{ fontFamily: 'var(--font-mono)' }} />
          </Field>
          <Field label={tn('runbookP.step.timeout')}>
            <input type="number" value={step.timeoutMs ?? ''} disabled={!canEdit}
              onChange={e => onChange({ timeoutMs: e.target.value ? Number(e.target.value) : undefined })} placeholder="30000" />
          </Field>
        </div>
      )}
    </div>
  );
}

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11, color: 'var(--text2)', marginTop: 6 }}>
      {label}
      {children}
    </label>
  );
}

function headersToText(h?: Record<string, string>): string {
  if (!h) return '';
  return Object.entries(h).map(([k, v]) => `${k}: ${v}`).join('\n');
}
function textToHeaders(t: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of t.split('\n')) {
    const idx = line.indexOf(':');
    if (idx > 0) {
      const k = line.slice(0, idx).trim();
      if (k) out[k] = line.slice(idx + 1).trim();
    }
  }
  return out;
}

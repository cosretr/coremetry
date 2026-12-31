import { Suspense, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { useAuth } from '@/components/AuthProvider';
import { RenderedMarkdown } from '@/components/Markdown';
import { useRunbookExecution, useRunbookStepAction, useCancelRunbookExecution } from '@/lib/queries';
import { tsLong } from '@/lib/utils';
import { Button } from '@/components/ui/Button';
import { PageShell } from '@/components/coremetry/PageShell';
import { useConfirm } from '@/components/ui/ConfirmDialog';
import { useT, t, useLang, uiT, stateText } from '@/lib/i18n';

// Runbook execution runner (v0.7.0) — step through a live run. Manual steps
// are ticked here (Done / Skip / Fail + note); automated steps
// (http/javascript/bash) run on the coremetry-agent (a later increment) and
// show a pending-agent affordance with a Skip escape hatch until then. Once
// the run is terminal this same view is the frozen, read-only audit trail.

const KIND_ICON: Record<string, string> = { manual: '☑', query: '◷', http: '⤴', javascript: '⟨⟩', bash: '▣' };
const STEP_BADGE: Record<string, string> = {
  pending: 'b-gray', running: 'b-info', waiting_for_user: 'b-warn',
  completed: 'b-ok', skipped: 'b-gray', failed: 'b-err',
};
const EXEC_BADGE: Record<string, string> = {
  running: 'b-info', waiting_for_user: 'b-warn', completed: 'b-ok', failed: 'b-err', cancelled: 'b-gray',
};
const TERMINAL = ['completed', 'failed', 'cancelled'];
const STEP_TERMINAL = ['completed', 'skipped', 'failed'];
const AGENT_KINDS = new Set(['http', 'javascript', 'bash']);

export default function RunbookExecutionPage() {
  return <Suspense fallback={<Spinner />}><Inner /></Suspense>;
}

function Inner() {
  const lang = useLang();
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const confirm = useConfirm();
  const [sp] = useSearchParams();
  const navigate = useNavigate();
  const { user } = useAuth();
  const canEdit = user?.role === 'admin' || user?.role === 'editor';
  const execId = sp.get('id') ?? '';

  const execQ = useRunbookExecution(execId);
  const exec = execQ.data;
  const stepAction = useRunbookStepAction();
  const cancelExec = useCancelRunbookExecution();
  const [notes, setNotes] = useState<Record<string, string>>({});
  const [err, setErr] = useState<string | null>(null);

  if (!execId || execQ.isError) {
    return (
      <>
        <Topbar title={tn('page.execution')} />
        <PageShell>
          <div className="controls" style={{ marginBottom: 12 }}>
            <Button variant="secondary" size="sm" onClick={() => navigate('/runbooks')}>{uiT('ui.m.runbooks2')}</Button>
          </div>
          {!execId
            ? <Empty icon="⚠" title={uiT('ui.m.noExecutionSelected')}>{uiT('ui.m.openARunFromARunbooks')}</Empty>
            : <Empty icon="⚠" title={uiT('ui.m.executionNotFound')}>{uiT('ui.m.thisExecutionMayHaveBeenRemoved')}</Empty>}
        </PageShell>
      </>
    );
  }
  if (!exec) return <Spinner />;

  const terminal = TERMINAL.includes(exec.status);
  const currentIdx = exec.stepStates.findIndex(s => !STEP_TERMINAL.includes(s.status));
  const done = exec.stepStates.filter(s => STEP_TERMINAL.includes(s.status)).length;

  const act = (stepId: string, action: 'complete' | 'skip' | 'fail') => {
    setErr(null);
    stepAction.mutateAsync({ execId, stepId, action, note: notes[stepId] || undefined })
      // a 409 means the run finished out from under us (concurrent responder /
      // poll race) — surface it and refetch so the now-terminal run renders.
      .catch(e => { setErr(e instanceof Error ? e.message : String(e)); execQ.refetch(); });
  };

  return (
    <>
      <Topbar title={exec.titleSnapshot || tn('page.execution')} />
      <PageShell>
        {err && (
          <div style={{ background: 'var(--bg1)', border: '1px solid var(--err)', color: 'var(--err)', borderRadius: 6, padding: '8px 12px', marginBottom: 10, fontSize: 13 }}>
            {err} <Button variant="secondary" size="sm" style={{ marginLeft: 8 }} onClick={() => setErr(null)}>{uiT('ui.m.dismiss')}</Button>
          </div>
        )}
        <div className="controls" style={{ marginBottom: 12, alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
          <Button variant="secondary" size="sm" onClick={() => navigate(`/runbook?id=${encodeURIComponent(exec.runbookId)}`)}>← Runbook</Button>
          <span className={`badge ${EXEC_BADGE[exec.status] ?? 'b-gray'}`}>{stateText(exec.status.replace(/_/g, ' '))}</span>
          <span style={{ color: 'var(--text3)', fontSize: 11 }}>
            {done}/{exec.stepStates.length} {uiT('ui.m.steps')}
            {exec.startedBy && <> {uiT('ui.m.by')} {exec.startedBy}</>}
            {' '}{uiT('ui.m.startedAt', { a: tsLong(exec.startedAt) })}
            {exec.completedAt ? <> {uiT('ui.m.endedAt', { a: tsLong(exec.completedAt) })}</> : null}
          </span>
          {exec.problemId && (
            <a href={`/problems`} onClick={e => { e.preventDefault(); navigate('/problems'); }}
              style={{ fontSize: 11, color: 'var(--accent2)' }}>{uiT('ui.m.problem2')} {exec.problemId}</a>
          )}
          {canEdit && !terminal && (
            <Button variant="ghost-danger" size="sm" style={{ marginLeft: 'auto' }}
              onClick={async () => {
                if (!await confirm({
                  title: t('ui.g.abortThisRun', lang),
                  body: t('ui.f.runAbort', lang),
                  confirmLabel: t('ui.g.abortRun', lang),
                  danger: true,
                })) return;
                cancelExec.mutateAsync(execId).catch(e => setErr(e instanceof Error ? e.message : String(e)));
              }}>
              {uiT('ui.m.cancelRun')}
            </Button>
          )}
        </div>

        {exec.stepStates.length === 0 && <Empty icon="▤" title={uiT('ui.m.thisRunbookHadNoSteps')} />}

        {exec.stepStates.map((s, i) => {
          const isCurrent = i === currentIdx && !terminal;
          const isAgent = AGENT_KINDS.has(s.kind);
          return (
            <div key={s.stepId} style={{
              border: isCurrent ? '1px solid var(--accent2)' : '1px solid var(--border)',
              borderRadius: 8, padding: 12, marginBottom: 10, background: 'var(--bg1)',
            }}>
              <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                <span style={{ color: 'var(--text3)', fontFamily: 'var(--font-mono)', fontSize: 11 }}>#{i + 1}</span>
                <span className="badge b-info" style={{ whiteSpace: 'nowrap' }}>{KIND_ICON[s.kind] ?? ''} {t(`runbookP.kind.${s.kind}`, lang)}</span>
                <b style={{ flex: 1 }}>{s.title || uiT('ui.m.untitledStep')}</b>
                <span className={`badge ${STEP_BADGE[s.status] ?? 'b-gray'}`}>{stateText(s.status.replace(/_/g, ' '))}</span>
              </div>

              {s.instructions && (
                <div style={{ marginTop: 8, fontSize: 13, lineHeight: 1.5 }}>
                  <RenderedMarkdown text={s.instructions} />
                </div>
              )}

              {s.output && (
                <pre style={{
                  marginTop: 8, padding: 8, background: 'var(--bg)', borderRadius: 4,
                  fontSize: 12, overflowX: 'auto',
                }}>{s.output}</pre>
              )}
              {s.error && (
                <pre style={{
                  marginTop: 8, padding: 8, background: 'var(--bg)', borderRadius: 4,
                  fontSize: 12, overflowX: 'auto', color: 'var(--err)',
                }}>{s.error}</pre>
              )}

              {(s.by || s.endedAt || s.note) && (
                <div style={{ fontSize: 11, color: 'var(--text3)', marginTop: 6 }}>
                  {s.by && <>{uiT('ui.m.by2')} {s.by} </>}
                  {s.endedAt ? <>· {tsLong(s.endedAt)} </> : null}
                  {s.note ? <>· “{s.note}”</> : null}
                </div>
              )}

              {isCurrent && canEdit && (
                isAgent ? (
                  <div style={{ marginTop: 10, fontSize: 12, color: 'var(--text2)' }}>
                    {/* v0.10.929 (K5) — adımın agent'ta olması normal akış, uyarı değil: nötr. */}
                    <span className="badge b-gray">{uiT('ui.m.agent')}</span>{' '}
                    {uiT('ui.m.agentStep', { a: s.kind })}
                    <div style={{ marginTop: 6 }}>
                      <Button variant="secondary" size="sm" onClick={() => act(s.stepId, 'skip')} disabled={stepAction.isPending}>{uiT('ui.m.skip')}</Button>
                    </div>
                  </div>
                ) : (
                  <div style={{ marginTop: 10, display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
                    <input placeholder={uiT('ui.m.noteOptional')} aria-label={uiT('ui.m.stepNoteOptional')} value={notes[s.stepId] ?? ''}
                      onChange={e => setNotes({ ...notes, [s.stepId]: e.target.value })}
                      style={{ flex: '1 1 220px' }} />
                    <Button variant="primary" size="sm" onClick={() => act(s.stepId, 'complete')} disabled={stepAction.isPending}>{uiT('ui.m.done')}</Button>
                    <Button variant="secondary" size="sm" onClick={() => act(s.stepId, 'skip')} disabled={stepAction.isPending}>{uiT('ui.m.skip')}</Button>
                    {/* v0.9.1006 (M4/O6) — Runbook.tsx ile aynı desen:
                        şeridin iki ucu dolu, ortadaki Skip eziliyordu.
                        Onay istemediği için Skip'ten belirgin boşlukla ayrı. */}
                    <Button variant="ghost-danger" size="sm" style={{ marginLeft: 24 }}
                      onClick={() => act(s.stepId, 'fail')} disabled={stepAction.isPending}>{uiT('ui.m.fail')}</Button>
                  </div>
                )
              )}
            </div>
          );
        })}
      </PageShell>
    </>
  );
}

import { useState, FormEvent } from 'react';
import { api } from '@/lib/api';
import { Modal } from '@/components/ui/Modal';
import { Field } from '@/components/ui/Field';
import { Button } from '@/components/ui/Button';
import { Stack } from '@/components/ui/Stack';
import { uiT } from '@/lib/i18n';

// Refactored to lean on the new ui/ primitives — Modal handles
// focus-trap + ESC + backdrop, Field carries label/hint/error
// wiring, Button surfaces the loading state. Ten lines of
// inline-style chrome went away; only the form logic remains.
export function ChangePasswordModal({ onClose }: { onClose: () => void }) {
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [confirmPw, setConfirmPw] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (next !== confirmPw) { setError(uiT('ui.m.passwordsDoNotMatch')); return; }
    setBusy(true); setError(null);
    try {
      await api.changeOwnPassword(current, next);
      setDone(true);
      setTimeout(onClose, 1200);
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      const body = msg.replace(/^HTTP \d+:\s*/, '');
      try {
        const j = JSON.parse(body);
        setError(j?.error ?? body);
      } catch { setError(body); }
    } finally {
      setBusy(false);
    }
  };

  if (done) {
    return (
      <Modal open={true} onClose={onClose} title={uiT('ui.m.changePassword')} size="sm">
        <div style={{ color: 'var(--ok)', fontSize: 13 }}>
          {uiT('ui.m.passwordUpdated')}
        </div>
      </Modal>
    );
  }

  return (
    <Modal
      open={true}
      onClose={onClose}
      title={uiT('ui.m.changePassword')}
      size="sm"
      initialFocus="input[type=password]"
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>{uiT('ui.m.cancel')}</Button>
          <Button variant="primary" type="submit" form="change-pw-form" loading={busy}>{uiT('ui.m.update')}</Button>
        </>
      }>
      <form id="change-pw-form" onSubmit={submit}>
        <Stack gap={3}>
          <Field
            label={uiT('ui.m.currentPassword')}
            type="password" required value={current}
            onChange={e => setCurrent(e.target.value)} />
          <Field
            label={uiT('ui.m.newPassword')}
            hint={uiT('ui.m.atLeast6Characters')}
            type="password" required minLength={6} value={next}
            onChange={e => setNext(e.target.value)} />
          <Field
            label={uiT('ui.m.confirmNewPassword')}
            type="password" required minLength={6} value={confirmPw}
            onChange={e => setConfirmPw(e.target.value)} />
          {error && (
            <div style={{
              color: 'var(--err)', fontSize: 12,
              padding: '6px 10px', background: 'rgba(220,38,38,0.08)',
              border: '1px solid rgba(220,38,38,0.3)', borderRadius: 4,
            }}>
              {error}
            </div>
          )}
        </Stack>
      </form>
    </Modal>
  );
}

import { useEffect, useMemo, useState } from 'react';
import { Field, SelectField, CheckboxField } from '@/components/coremetry/Field';
import { api, apiErrorText, type MaintenanceOccurrence, type MaintenanceRecurrence } from '@/lib/api';
import { WEEKDAYS, endNote, isWallClock, occurrenceText, ruleFromDraft, type RepeatDraft } from './maintenanceRecurrence';

// Tekrarlayan bakım penceresinin form alanları + "Next three openings".
// Tek seferlik formun Starts at / Ends at satırının yerine gelir.

const PREVIEW_DELAY_MS = 300;
const NOTE = 'text-[length:var(--fs-xs)] leading-snug text-(--text3)';

export function MaintenanceRepeatFields({ draft, onChange }: {
  draft: RepeatDraft;
  onChange: (d: RepeatDraft) => void;
}) {
  const set = (patch: Partial<RepeatDraft>) => onChange({ ...draft, ...patch });
  const rule = useMemo(() => ruleFromDraft(draft), [draft]);
  return (
    <>
      {draft.freq === 'weekly' && (
        <div role="group" aria-label="Days of the week" className="flex flex-wrap gap-3">
          {WEEKDAYS.map((name, i) => (
            <CheckboxField key={name} label={name} checked={draft.days.includes(i + 1)}
              onCheckedChange={on => set({ days: on ? [...draft.days, i + 1] : draft.days.filter(d => d !== i + 1) })} />
          ))}
        </div>
      )}
      {draft.freq === 'monthly' && (
        <SelectField label="Day of the month" value={String(draft.day)}
          hint={typeof draft.day === 'number' && draft.day > 28 ? 'Shorter months use their last day' : undefined}
          onChange={e => set({ day: e.target.value === 'last' ? 'last' : Number(e.target.value) })}>
          {Array.from({ length: 31 }, (_, i) => <option key={i + 1} value={i + 1}>{i + 1}</option>)}
          <option value="last">Last day</option>
        </SelectField>
      )}
      <div className="flex gap-3">
        <Field label="From" className="flex-1" controlClassName="font-mono" required value={draft.from}
          spellCheck={false} placeholder="02:00" aria-invalid={!isWallClock(draft.from)}
          onChange={e => set({ from: e.target.value })} />
        <Field label="To" className="flex-1" controlClassName="font-mono" required value={draft.to}
          spellCheck={false} placeholder="04:00" aria-invalid={!isWallClock(draft.to)}
          hint={endNote(draft.from, draft.to)}
          onChange={e => set({ to: e.target.value })} />
      </div>
      <Field label="Time zone (IANA)" required value={draft.tz} spellCheck={false} placeholder="Europe/Istanbul"
        onChange={e => set({ tz: e.target.value })} />
      <div className="flex gap-3">
        <Field label="First day" className="flex-1" type="date" required value={draft.since}
          onChange={e => set({ since: e.target.value })} />
        <Field label="Last day (optional)" className="flex-1" type="date" value={draft.until} min={draft.since}
          hint={draft.until ? undefined : 'No end date: repeats until you delete it'}
          onChange={e => set({ until: e.target.value })} />
      </div>
      <NextOpenings rule={rule} />
    </>
  );
}

type Preview = { key: string; rows?: MaintenanceOccurrence[]; error?: string };

function NextOpenings({ rule }: { rule: MaintenanceRecurrence | string }) {
  const key = typeof rule === 'string' ? '' : JSON.stringify(rule);
  const [preview, setPreview] = useState<Preview | null>(null);
  useEffect(() => {
    if (!key) return;
    const ctl = new AbortController();
    const timer = setTimeout(() => {
      api.previewMaintenanceWindow(JSON.parse(key) as MaintenanceRecurrence, ctl.signal)
        .then(r => { if (!ctl.signal.aborted) setPreview({ key, rows: r.occurrences }); })
        .catch(e => { if (!ctl.signal.aborted) setPreview({ key, error: apiErrorText(e, 'Preview failed') }); });
    }, PREVIEW_DELAY_MS);
    return () => { clearTimeout(timer); ctl.abort(); };
  }, [key]);

  // Başka bir kuralın sonucu gösterilmez: anahtar tutmuyorsa hâlâ hesaplanıyor.
  const cur = preview?.key === key ? preview : null;
  return (
    <div role="status" className="rounded-sm border border-(--border) p-2 text-[length:var(--fs-sm)]">
      <div className="text-(--text2)">Next three openings</div>
      {typeof rule === 'string' ? <div className={NOTE}>{rule}</div>
        : !cur ? <div className={NOTE}>Calculating…</div>
        : cur.error ? <div className="text-(--err)">{cur.error}</div>
        : !cur.rows?.length ? <div className={NOTE}>No opening left: this rule would never silence anything.</div>
        : cur.rows.map(o => {
          const text = occurrenceText(o);
          return (
            <div key={o.startAt}>
              <span className="font-mono">{text.rule}</span>
              {text.viewer && <span className={NOTE}> your time: {text.viewer}</span>}
            </div>
          );
        })}
    </div>
  );
}

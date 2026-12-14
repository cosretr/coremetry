import type { PurgeResult, PurgeStatus } from '@/lib/types';
import { tsDateTime } from '@/lib/format/time';

// v0.10.2628 — operator-reported: "Purge telemetry data" answered
// "Cannot read properties of null (reading 'length')". When not a single
// table truncated (every one failed or was absent) the server sent
// `tablesPurged: null`, the summary threw on `.length`, and the per-table
// errors the operator needed were never shown. Every list is read null-safe.
export function purgeSummary(res: PurgeResult | null | undefined): { kind: 'ok' | 'err'; text: string } {
  const purged = res?.tablesPurged ?? [];
  const skipped = res?.skipped ?? [];
  const errors = res?.errors ?? [];
  const notAttempted = res?.notAttempted ?? [];
  const aborted = res?.aborted ?? '';
  const parts = [`Purged ${purged.length} table(s)`];
  if (skipped.length) parts.push(`${skipped.length} skipped (absent on this install)`);
  if (errors.length) parts.push(`${errors.length} error(s): ${groupPurgeErrors(errors).join('; ')}`);
  if (aborted) {
    const rest = notAttempted.length ? ` ${notAttempted.length} table(s) were not attempted.` : '';
    parts.push(`Purge stopped: ${aborted}${rest}`);
  }
  return { kind: errors.length || aborted ? 'err' : 'ok', text: parts.join(' · ') };
}

const PURGE_ERROR_TABLES_SHOWN = 5;

// v0.10.2631 — operator-reported: one ClickHouse fault came back once per
// table (72 times), so the cause was buried. Errors arrive as
// "<table>: <cause>"; tables that share a cause are listed once, in first-seen
// order: "a, b, c (+N more): <cause>". An entry without a table prefix stays
// as it is.
export function groupPurgeErrors(errors: readonly string[]): string[] {
  const order: string[] = [];
  const tables = new Map<string, string[]>();
  for (const e of errors) {
    const i = e.indexOf(': ');
    const table = i > 0 ? e.slice(0, i) : '';
    const cause = i > 0 ? e.slice(i + 2) : e;
    let list = tables.get(cause);
    if (!list) {
      list = [];
      tables.set(cause, list);
      order.push(cause);
    }
    if (table) list.push(table);
  }
  return order.map((cause) => {
    const list = tables.get(cause) ?? [];
    if (!list.length) return cause;
    const shown = list.slice(0, PURGE_ERROR_TABLES_SHOWN).join(', ');
    const more = list.length > PURGE_ERROR_TABLES_SHOWN ? ` (+${list.length - PURGE_ERROR_TABLES_SHOWN} more)` : '';
    return `${shown}${more}: ${cause}`;
  });
}

// v0.10.2632 — operator-reported: the purge answered "gateway timeout". It
// now runs detached from the request and the Danger zone reads a status:
// one line for a run in flight (with progress), the summary of the last
// finished run (so a result is never lost with the request), or a plain
// statement that the run was cut short. `null` = nothing to show.
export function purgeStatusMessage(
  st: PurgeStatus | null | undefined,
  fmt: (ns: number) => string = tsDateTime,
): { kind: 'ok' | 'err'; text: string } | null {
  if (!st) return null;
  if (st.state === 'running') {
    const progress = st.total > 0 ? ` — ${st.done} / ${st.total} tables` : '';
    const started = st.startedAt ? `started ${fmt(st.startedAt)}` : 'started';
    const who = st.by ? ` by ${st.by}` : '';
    return { kind: 'ok', text: `Purge running${progress} (${started}${who}). It continues if you leave this page.` };
  }
  if (st.state === 'interrupted') {
    return {
      kind: 'err',
      text: `The last purge stopped before it finished (the server running it restarted) after ${st.done} / ${st.total} tables. Start it again to purge the rest.`,
    };
  }
  if (st.state === 'done') {
    const sum = purgeSummary(st.result);
    const when = st.finishedAt ? `Last purge finished ${fmt(st.finishedAt)} — ` : '';
    return { kind: sum.kind, text: when + sum.text };
  }
  return null;
}

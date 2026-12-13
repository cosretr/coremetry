import type { PurgeResult } from '@/lib/types';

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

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
  const parts = [`Purged ${purged.length} table(s)`];
  if (skipped.length) parts.push(`${skipped.length} skipped (absent on this install)`);
  if (errors.length) parts.push(`${errors.length} error(s): ${errors.join('; ')}`);
  return { kind: errors.length ? 'err' : 'ok', text: parts.join(' · ') };
}

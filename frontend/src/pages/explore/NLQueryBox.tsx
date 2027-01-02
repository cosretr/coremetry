import { apiErrorText } from '@/lib/apiErrorText';
import { useState } from 'react';
import { api } from '@/lib/api';
import { Button } from '@/components/ui/Button';
import { nlRange } from './nlRange';
import type { TimeRange } from '@/lib/types';
import { t as tl, tf, useLang } from '@/lib/i18n';

// NLQueryBox — v0.5.255 natural-language search input.
// Operator types a plain-English description; the Copilot returns
// a strict-JSON filter set + time range the parent applies.
// Hidden when copilot isn't configured (the endpoint returns 503
// → silent failure mode rather than a misleading "AI failed" toast).
//
// Phase-1 extraction (explore-v2): moved verbatim out of Explore.tsx
// into pages/explore/. Self-contained — owns its own prompt/busy/
// state; parent passes an onApply callback. No behaviour change.
export function NLQueryBox({
  onApply,
}: {
  onApply: (filters: { k: string; op: string; v: string[] }[], range: TimeRange) => void;
}) {
  const lang = useLang();
  const [prompt, setPrompt] = useState('');
  const [busy, setBusy] = useState(false);
  const [state, setState] = useState<
    | { kind: 'idle' }
    | { kind: 'ok'; explain: string; preset: string; filterCount: number }
    | { kind: 'warn'; msg: string; raw?: string }
    | { kind: 'err'; msg: string }
    | { kind: 'unavailable' }
  >({ kind: 'idle' });

  const run = async () => {
    const trimmed = prompt.trim();
    if (!trimmed) return;
    setBusy(true);
    try {
      const r = await api.copilotNLToQuery(trimmed);
      if (r.warning) {
        setState({ kind: 'warn', msg: r.warning, raw: r.raw });
        return;
      }
      if (!r.filters || r.filters.length === 0) {
        setState({ kind: 'warn', msg: tl('exploreP.ask.none', lang) });
        return;
      }
      onApply(r.filters, nlRange(r.range));
      setState({
        kind: 'ok',
        explain: r.explain,
        preset: r.range.label || r.range.preset,
        filterCount: r.filters.length,
      });
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      // 503 = Copilot not wired; hide the box rather than nag.
      if (msg.toLowerCase().includes('not configured')) {
        setState({ kind: 'unavailable' });
      } else {
        setState({ kind: 'err', msg: apiErrorText(e) });
      }
    } finally {
      setBusy(false);
    }
  };

  if (state.kind === 'unavailable') return null;

  return (
    <div className="stack gap-1 row-grow">
      <div className="row gap-2">
        <input className="row-grow"
          value={prompt}
          aria-label={tl('exploreP.ask.aria', lang)}
          onChange={e => setPrompt(e.target.value)}
          onKeyDown={e => e.key === 'Enter' && !busy && run()}
          placeholder={tl('exploreP.ask.ph', lang)}
          disabled={busy} autoFocus />
        <Button variant="primary" onClick={run} disabled={!prompt.trim()} loading={busy}>
          {tl('exploreP.ask.apply', lang)}
        </Button>
      </div>
      {state.kind === 'ok' && (
        <div className="xp-note">
          ✓ {tf('exploreP.ask.done', lang, { n: state.filterCount, range: state.preset })}
          {state.explain && <span className="cell-faint"> · {state.explain}</span>}
        </div>
      )}
      {state.kind === 'warn' && (
        <div className="xp-note is-warn">
          ⚠ {state.msg}
          {state.raw && <pre>{state.raw}</pre>}
        </div>
      )}
      {state.kind === 'err' && <div className="xp-note is-err">✗ {state.msg}</div>}
    </div>
  );
}

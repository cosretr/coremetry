// TraceOtherCalls — "Ne oldu" çizgisinde bir durağın ana yolda olmayan çağrıları (operatör onayı 2027-01-02,
// docs/DECISIONS.md "CoSRE: dallanan çağrılar"). Tek satır; tamamı düğmedir, açılınca adlar listeye iner.
// Sıra sunucudan uzundan kısaya gelir.
import { useId, useState, type ReactNode } from 'react';
import { ChevronDown } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { fmtTraceMs } from '@/lib/traceNarrative';
import type { TraceEvidenceOthers, TraceEvidenceTarget, TraceEvidenceView } from '@/lib/types';

type Fill = (k: string, v: Record<string, string | number>) => string;
const K = 'ai.tc.flow.others.';
const NAMES_MAX = 3; // daha çok hedefte en uzun ikisi ve kalan çağrı sayısı
const CODES_MAX = 2;
// Düğme satır metni gibi durur: sarar, sola yaslı, çevresinin yazısı.
const ROW = 'block h-auto min-h-6 rounded-sm p-0 py-0.5 text-left text-[length:inherit] leading-5 font-normal whitespace-normal text-inherit hover:text-(--text) hover:no-underline has-[>svg]:px-0';
const sum = (ts: readonly TraceEvidenceTarget[]) => ts.reduce((n, t) => n + t.count, 0);

function Fold({ label, targets, rest, fill, bad }: {
  label: (open: boolean) => ReactNode; targets: readonly TraceEvidenceTarget[]; rest: number; fill: Fill; bad?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const id = useId();
  return (
    <div className="tcc-others" data-tc-others="">
      <Button variant="link" size="xs" className={ROW} aria-expanded={open} aria-controls={open ? id : undefined} onClick={() => setOpen(o => !o)}>
        {label(open)}{'\u00a0'}<ChevronDown className="tcc-chev size-3" aria-hidden="true" />
      </Button>
      {open && (
        <ul id={id}>
          {targets.map((t, i) => (
            <li key={i}>
              <span className="tcc-others__n"><Name to={t.to} count={t.count} /> <span className="mono">{t.op}</span></span>
              <span className={`tcc-others__r${bad ? ' tcc-bad' : ''}`}>
                {t.result} · {t.count > 1 ? fill(`${K}longest`, { d: fmtTraceMs(t.maxMs) }) : fmtTraceMs(t.maxMs)}
              </span>
            </li>
          ))}
          {rest > 0 && <li>{fill(`${K}more`, { n: rest })}</li>}
        </ul>
      )}
    </div>
  );
}

const Name = ({ to, count }: { to: string; count: number }) => <><b>{to}</b>{count > 1 && ` ×${count}`}</>;

/** ": a, b +9 çağrı daha". `total` bu bölümün çağrı sayısı; aynı ad bir kez yazılır. */
function Names({ targets, total, fill }: { targets: readonly TraceEvidenceTarget[]; total: number; fill: Fill }) {
  const by = new Map<string, number>();
  for (const t of targets) by.set(t.to, (by.get(t.to) ?? 0) + t.count);
  const all = [...by];
  const shown = all.length > NAMES_MAX ? all.slice(0, NAMES_MAX - 1) : all;
  const rest = total - shown.reduce((n, [, c]) => n + c, 0);
  return (
    <>
      {': '}{shown.map(([to, n], i) => <span key={to}>{i > 0 && ', '}<Name to={to} count={n} /></span>)}
      {rest > 0 && <> <span className="tcc-more">{fill(`${K}more`, { n: rest })}</span></>}
    </>
  );
}

export function OtherCalls({ o, slow, partial, fill }: { o: TraceEvidenceOthers; slow: boolean; partial: boolean; fill: Fill }) {
  const targets = o.targets ?? [];
  const ok = targets.filter(t => t.ok);
  const coded = targets.filter(t => !t.ok);
  const codes = [...new Set(coded.map(t => t.result))];
  const client = o.client ?? 0, failed = o.failed ?? 0;
  const least = (n: number) => (partial ? fill(`${K}atLeast`, { n }) : n);
  // Hatalı kol da varsa ve başarılı hedef çoksa adlar yazılmaz; liste açılınca görünür.
  const nameOk = ok.length > 0 && !(failed && (new Set(ok.map(t => t.to)).size > NAMES_MAX || sum(ok) < o.calls));

  const label = (open: boolean) => {
    const parts: ReactNode[] = [];
    if (o.calls) {
      const d = slow && o.maxMs !== undefined ? fmtTraceMs(o.maxMs) : '';
      parts.push(<span key="ok">{fill(`${K}ok`, { n: least(o.calls) })}{d && `, ${o.calls > 1 ? fill(`${K}longest`, { d }) : d}`}
        {!open && nameOk && <Names targets={ok} total={o.calls} fill={fill} />}</span>);
    }
    const perCode = codes.length <= CODES_MAX && sum(coded) === client;
    for (const code of client ? (perCode ? codes : ['']) : []) {
      const ts = coded.filter(t => t.result === code), first = !parts.length;
      const k = `${code ? 'code' : 'coded'}${first ? 'First' : ''}`;
      parts.push(<span key={code || 'coded'}>{!first && '; '}{fill(`${K}${k}`, { n: code ? sum(ts) : client, code })}
        {!open && code && <Names targets={ts} total={sum(ts)} fill={fill} />}</span>);
    }
    if (failed) {
      const first = !parts.length;
      parts.push(<span key="bad">{!first && ' · '}<span className="tcc-bad">
        {fill(`${K}${first ? 'failedFirst' : 'failed'}`, { n: least(failed), to: o.failedTo ? `: ${o.failedTo}` : '' })}</span></span>);
    }
    return parts;
  };
  if (!targets.length) return <div className="tcc-others" data-tc-others="">{label(false)}</div>;
  return <Fold label={label} targets={targets} rest={o.more ?? 0} fill={fill} />;
}

/** Kol olarak çizilmeyen hatalı çağrılar. */
export function MoreFailedCalls({ more, fill }: { more: NonNullable<TraceEvidenceView['flowArmsMore']>; fill: Fill }) {
  return (
    <Fold bad targets={more.targets} rest={more.calls - sum(more.targets)} fill={fill}
      label={() => <span className="tcc-bad">{fill('ai.tc.flow.armsMore', { n: more.calls })}</span>} />
  );
}

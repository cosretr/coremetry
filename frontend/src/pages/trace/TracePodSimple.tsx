// TracePodSimple — 2026-12-30 (onaylı mockup legacy-grafik-trace): Metrikler sekmesinin sade
// görünümü. Yalnız hatası ya da eşiği aşan metriği olan pod'lar; kalanı tek satırda sayılır,
// istenince açılır. Sıra trace ilgisi (metrik gelince değişmez). İç dikey kaydırma yok.
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { DataTable, MiddleEllipsis, type ColumnDef } from '@/components/coremetry/DataTable';
import { Button } from '@/components/shadcn/button';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { fmtDurNs } from './traceMetricsFmt';
import { restText, splitSimpleRows, type SimplePodRow } from './tracePodSignals';

/** Açılınca bir kerede çizilen "diğer" pod sayısı; fazlası ayrıntılı tabloda. */
const REST_MAX = 50;

const cols = (lang: Lang): ColumnDef<SimplePodRow>[] => [
  { id: 'pod', label: 'Pod', flex: true, minWidth: 220, sortValue: r => r.pod.pod },
  { id: 'note', label: t('trm.simple.col', lang), width: 340, minWidth: 200, sortValue: r => r.sig.over.length },
  { id: 'errors', label: t('trm.col.errors', lang), width: 72, numeric: true, sortValue: r => r.pod.errors },
  { id: 'self', label: t('trm.col.self', lang), width: 96, numeric: true, sortValue: r => r.pod.maxSelfNs },
];

function Note({ r, lang }: { r: SimplePodRow; lang: Lang }) {
  const { over, read } = r.sig;
  if (over.length === 0) {
    return <span className="cell-faint">{t(read === 'read' ? 'trm.simple.normal' : read === 'pending' ? 'dataTable.state.loading' : 'trm.simple.noMetric', lang)}</span>;
  }
  const text = over.map(s => `${s.label} ${s.text}`).join(' · ');
  return (
    <span title={text}>
      {over.slice(0, 3).map((s, i) => (
        <span key={s.id}>{i > 0 && ' · '}{s.label} <span className={s.level === 'err' ? 'cell-err cell-strong' : 'cell-warn cell-strong'}>{s.text}</span></span>
      ))}
      {over.length > 3 && <span className="cell-faint"> · +{over.length - 3}</span>}
    </span>
  );
}

export function TracePodSimple({ rows, selected, selfKnown, onSelectPod, detail, onDetailed }: {
  rows: SimplePodRow[];
  selected: string;
  selfKnown: boolean;
  onSelectPod: (pod: string) => void;
  detail: ReactNode;
  onDetailed: () => void;
}) {
  const lang = useLang();
  const columns = useMemo(() => cols(lang), [lang]);
  const [open, setOpen] = useState(false);
  const { main, rest } = useMemo(() => splitSimpleRows(rows, selected), [rows, selected]);
  const shown = open ? [...main, ...rest.slice(0, REST_MAX)] : main;
  // Ayrıntı kapanınca yitmiş odak pod'un satırına döner (ayrıntılı tablo ile aynı kural).
  const box = useRef<HTMLDivElement>(null);
  const prev = useRef(selected);
  useEffect(() => {
    const was = prev.current;
    prev.current = selected;
    if (selected || !was || document.activeElement !== document.body) return;
    const cell = [...(box.current?.querySelectorAll<HTMLElement>('tbody [title]') ?? [])].find(e => e.title === was);
    cell?.closest('tr')?.focus({ preventScroll: true });
  }, [selected]);
  return (
    <div ref={box} className="tpm-simple">
      <DataTable<SimplePodRow> storageKey="trace-metrics-simple" columns={columns} rows={shown} ariaLabel={t('trm.simple.aria', lang)}
        state={{ kind: 'empty', detail: t('trm.simple.empty', lang) }}
        getRowKey={r => r.pod.pod} contentVisibility={shown.length > 100}
        openRow={{ isOpen: r => r.pod.pod === selected, onActivate: r => onSelectPod(r.pod.pod) }}
        detail={{ isOpen: r => detail !== null && r.pod.pod === selected, render: () => detail, cellClassName: () => 'row-detail' }}
        renderCell={(r, c) => {
          switch (c.id) {
            case 'pod': return (
              <span className="tpm-podcell">
                <MiddleEllipsis text={r.pod.pod} title={r.pod.pod} className="tpm-pod-name" />
                {r.pod.rootCause && <span className="badge b-err">{t('ui.t.rootError', lang)}</span>}
              </span>
            );
            case 'note': return <Note r={r} lang={lang} />;
            case 'errors': return r.pod.errors > 0 ? <span className="cell-err">{r.pod.errors}</span> : <span className="cell-faint">0</span>;
            default: return selfKnown ? fmtDurNs(r.pod.maxSelfNs, lang) : '—';
          }
        }} />
      {rest.length > 0 && (
        <div>
          <Button variant="ghost" size="sm" aria-expanded={open} onClick={() => setOpen(o => !o)}>{open ? '▾' : '▸'} {restText(rest, lang)}</Button>
          {open && rest.length > REST_MAX && (
            <Button variant="link" size="sm" onClick={onDetailed}>{tf('trm.simple.restMore', lang, { n: rest.length - REST_MAX })}</Button>
          )}
        </div>
      )}
    </div>
  );
}

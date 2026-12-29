// codeOrigin.ts — SAF: span'in kod yeri, OTel `code.*` özniteliklerinden.
//
// Yeni ad önce (code.function.name / code.file.path / code.line.number), sonra
// eski ad (code.function + code.namespace / code.filepath / code.lineno). Stack
// izi BURADA ayrıştırılmaz: tek ayrıştırıcı sunucuda (internal/stackparse).
import type { SpanRow } from '@/lib/types';

export interface CodeLocation {
  /** Tam nitelikli sınıf ya da modül; bilinmiyorsa ''. */
  class: string;
  method: string;
  /** Dosya adı ya da derleme makinesindeki tam yol. */
  file: string;
  /** 0 = bilinmiyor. */
  line: number;
}

// CICS Transaction Gateway istemcisi: bu span'de code.* ana bilgisayar
// çağrısının sürücü sınıfını söyler (internal/otlp/mainframe.go çağrıyı ondan
// tanır), servisin kendi kodunu değil. "Kod yeri" diye gösterilmez.
const CTG_PREFIX = 'com.ibm.ctg.';

type Attrs = Record<string, unknown> | null | undefined;
const text = (a: Attrs, ...keys: string[]): string => {
  for (const k of keys) {
    const v = String(a?.[k] ?? '').trim();
    if (v) return v;
  }
  return '';
};

export function codeLocationFromAttrs(a: Attrs): CodeLocation | null {
  const ns = text(a, 'code.namespace');
  const fn = text(a, 'code.function.name', 'code.function');
  const full = (ns && !fn.startsWith(ns) ? [ns, fn].filter(Boolean).join('.') : fn)
    .replace(/\$\$Lambda\/[^.]+/, ''); // Java lambda: Main$$Lambda/0x….metot
  if (full.startsWith(CTG_PREFIX)) return null;
  const file = text(a, 'code.file.path', 'code.filepath');
  if (!full && !file) return null;
  const n = Number(text(a, 'code.line.number', 'code.lineno'));
  const line = Number.isInteger(n) && n > 0 ? n : 0;
  if (!fn) return { class: ns, method: '', file, line };
  const m = /^(.*?)(?:::|\.)+([^.:]+)$/.exec(full);
  return m ? { class: m[1], method: m[2], file, line } : { class: '', method: full, file, line };
}

/** "Sinif.metot() · Dosya.java:130" */
export function codeLocationLabel(l: CodeLocation): string {
  const simple = l.class.split(/[./\\]|::/).filter(Boolean).pop() ?? '';
  const name = l.method ? `${[simple, l.method].filter(Boolean).join('.')}()` : simple;
  const base = l.file.split(/[/\\]/).pop() ?? '';
  const place = base && l.line ? `${base}:${l.line}` : base;
  return [name, place].filter(Boolean).join(' · ');
}

/** Kırpılmamış hâl (ipucu). */
export function codeLocationTitle(l: CodeLocation): string {
  const name = [l.class, l.method].filter(Boolean).join('.');
  return [name, l.file && l.line ? `${l.file}:${l.line}` : l.file].filter(Boolean).join(' · ');
}

/** Span'in SON exception stack izi (yeniden denemelerde sonucu belirleyen odur); yoksa ''. */
export function spanStack(span: Pick<SpanRow, 'events' | 'attributes'>): string {
  const evs = (span.events ?? []).filter(e => e.name === 'exception');
  for (let i = evs.length - 1; i >= 0; i--) {
    const s = String(evs[i].attributes?.['exception.stacktrace'] ?? '').trim();
    if (s) return s;
  }
  return text(span.attributes, 'exception.stacktrace', 'error.stack');
}

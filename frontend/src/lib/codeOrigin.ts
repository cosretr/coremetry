// codeOrigin.ts — SAF: span'in kod yeri, OTel `code.*` özniteliklerinden.
//
// Yeni ad önce (code.function.name / code.file.path / code.line.number), sonra
// eski ad (code.function + code.namespace / code.filepath / code.lineno). Stack
// izi BURADA ayrıştırılmaz: tek ayrıştırıcı sunucuda (internal/stackparse).
import type { SpanRow } from '@/lib/types';
import { isLibraryClass } from '@/lib/libraryPrefixes';

export interface CodeLocation {
  /** Tam nitelikli sınıf ya da modül; bilinmiyorsa ''. */
  class: string;
  method: string;
  /** Dosya adı ya da derleme makinesindeki tam yol. */
  file: string;
  /** 0 = bilinmiyor. */
  line: number;
}

type Attrs = Record<string, unknown> | null | undefined;
const text = (a: Attrs, ...keys: string[]): string => {
  for (const k of keys) {
    const v = String(a?.[k] ?? '').trim();
    if (v) return v;
  }
  return '';
};

// Tam nitelikli ad. Yeni ad zaten tamdır: eski code.namespace yalnız adda hiç
// ayraç yoksa eklenir. Eski ad, ad alanını ancak ardından ayraç geliyorsa taşır.
function qualifiedName(a: Attrs, ns: string): string {
  const name = text(a, 'code.function.name');
  const fn = name || text(a, 'code.function');
  if (!ns || !fn) return ns || fn;
  const qualified = name ? /[.:\\/]/.test(name) : fn.startsWith(ns) && /^(\.|::|\\)/.test(fn.slice(ns.length));
  return qualified ? fn : `${ns}.${fn}`;
}

/** Kod yeri; kitaplık sınıfıysa null (sürücü ya da çerçeve, servisin kodu değil). */
export function codeLocationFromAttrs(a: Attrs): CodeLocation | null {
  const ns = text(a, 'code.namespace');
  const fn = text(a, 'code.function.name', 'code.function');
  const full = qualifiedName(a, ns).replace(/\$\$Lambda\/[^.]+/, ''); // Java lambda: Main$$Lambda/0x….metot
  if (isLibraryClass(full)) return null;
  const file = text(a, 'code.file.path', 'code.filepath');
  if (!full && !file) return null;
  const n = Number(text(a, 'code.line.number', 'code.lineno'));
  const line = Number.isInteger(n) && n > 0 ? n : 0;
  if (!fn) return { class: ns, method: '', file, line };
  const m = /^(.*?)(?:::|\.)+([^.:]+)$/.exec(full);
  return m ? { class: m[1], method: m[2], file, line } : { class: '', method: full, file, line };
}

// Derleyicinin ürettiği adın okunur hâli; ham hâli ipucunda kalır.
//   A$$SpringCGLIB$$0 → A · W.<>c__DisplayClass5_0 → W · Repo`1 → Repo
//   <Run>b__0, lambda$run$0 → run'ın adı (async lambda'da ad sınıftadır)
function readableNames(l: CodeLocation): { cls: string; method: string } {
  const cls = l.class.replace(/\$\$.*$/, '').replace(/[.+]<.*$/, '').replace(/`\d+/g, '');
  const inner = /<+(\w+)>/.exec(l.method === 'MoveNext' ? l.class : l.method)?.[1];
  const method = l.method === '<init>' ? 'ctor' : inner ?? /^lambda\$(.+)\$\d+$/.exec(l.method)?.[1] ?? l.method;
  return { cls: cls.split(/[./\\]|::/).filter(Boolean).pop() ?? '', method };
}

/** "Sinif.metot() · Dosya.java:130" */
export function codeLocationLabel(l: CodeLocation): string {
  const { cls, method } = readableNames(l);
  const name = !method ? cls : method === 'ctor' && cls ? `new ${cls}()` : `${[cls, method].filter(Boolean).join('.')}()`;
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

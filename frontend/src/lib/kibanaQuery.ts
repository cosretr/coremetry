// kibanaQuery — Logs süzgecinin Kibana Discover'a taşınan sorgusu (2026-12-31).
//
// Coremetry haplarını Lucene yazımıyla derler (`_exists_:alan`, `alan:>="5"`;
// logFilters.compileSearch) ve sunucu bunu ES query_string'e verir. Kibana'da
// aynı metin KQL kipinde çalışmaz: KQL'de varlık `alan:*`, aralık `alan >= "5"`
// yazılır. Bu dosya bağlantı için AYRI yazıcıdır; Coremetry'nin kendi sorgusu
// değişmez.
//   • Olağan yol: KQL (`language: kuery`).
//   • Lucene zorlanmışsa ya da serbest metin yalnız Lucene'de anlamlıysa
//     (fuzzy, regex, `?` jokeri …): bütün sorgu Lucene (`language: lucene`).
// Kısa adlar (`level:`, `service:`, `trace:` …) iki kipte de sunucunun yaptığı
// gibi aday alanlara açılır (elasticsearch.go expandShorthand): Kibana kısa adı
// bilmez, aynı sorgu boş dönerdi.
import { compileSearch, phraseQuote, type LogFilter } from './logFilters';
import {
  LEVEL_FIELDS, SERVICE_FIELDS, SHORT_FIELDS, SPAN_FIELDS, TRACE_FIELDS, kqlAnyField, kqlEscape, serviceValues,
} from './logFieldAliases';
import { CLUSTER_FIELDS, clusterEntryOfLog } from './logCluster';
import { POD_FIELDS, podEntryOfLog } from './logPod';
import { buildKQLFromFilter, levelsAtLeast } from './kibanaLink';

export type KibanaLanguage = 'kuery' | 'lucene';
export interface KibanaQuery { language: KibanaLanguage; query: string }

const BODY_FIELDS = ['message', 'body', 'Body', 'log.message'] as const;
const fieldsOf = (key: string): readonly string[] =>
  (Object.hasOwn(SHORT_FIELDS, key.toLowerCase()) ? SHORT_FIELDS[key.toLowerCase()] : [key]);

/** `(a or b)`; tek parça parantezsiz. */
const group = (parts: string[], op: 'or' | 'OR' | 'and') => (parts.length === 1 ? parts[0] : `(${parts.join(` ${op} `)})`);
const kqlField = (key: string) => key.replace(/[\\():<>"*{}\s]/g, c => `\\${c}`);
const kqlQuote = (v: string) => `"${kqlEscape(v)}"`;

// ── Haplar → KQL ───────────────────────────────────────────────────────
function pillToKQL(f: LogFilter): string {
  const neg = f.negated ? 'not ' : '';
  const any = (body: (field: string) => string) => neg + group(fieldsOf(f.key).map(k => body(kqlField(k))), 'or');
  if (f.exists) return any(k => `${k}:*`);
  if (f.op) return any(k => `${k} ${f.op === 'gte' ? '>=' : '<='} ${kqlQuote(f.value)}`);
  const values = f.values && f.values.length > 1 ? f.values : [f.values?.[0] ?? f.value];
  return any(k => `${k}:${group(values.map(kqlQuote), 'or')}`);
}

// ── Serbest metin → KQL ────────────────────────────────────────────────
type Tok =
  | { k: '(' | ')' | 'and' | 'or' | 'not' }
  | { k: 'field'; v: string }
  | { k: 'cmp'; v: string }
  | { k: 'range'; lo: string; hi: string; loOp: string; hiOp: string }
  | { k: 'val'; v: string }; // KQL'e yazılmaya hazır değer

const FIELD = /^([A-Za-z_][\w.@-]*):(?![\s/]|$)/;
// `alan: değer` yalnız açıkça alan adıysa (logql.go kqlSpacedFieldLen); `ERROR: boom` düz metindir.
const SPACED_FIELD = /^([A-Za-z_][\w.@-]*):\s+(?!(?:and|or|not|to)(?:[\s(]|$))(?=\S)/i;
// Boşluklu yazımı kabul edilen noktasız adlar (logql.go kqlShorthandKeys).
const SPACED_NAMES = /[._@]|^(?:level|severity|service|trace|span|message|body|pod|container|deployment|namespace|cluster|host|env|status)$/i;
const SPACED_CMP = /^([A-Za-z_][\w.@-]*)\s*(>=|<=|>|<)/;
const RANGE = /^([[{])\s*("(?:[^"\\]|\\.)*"|\S+)\s+TO\s+("(?:[^"\\]|\\.)*"|[^\s\]}]+)\s*([\]}])/i;
const PHRASE = /^"((?:[^"\\]|\\.)*)"/;
const WORD = /^(?:\\.|[^\s()"\\])+/;
const unescape = (s: string) => s.replace(/\\(.)/g, '$1');

/** Tırnaksız terim. null = KQL'de karşılığı yok (Lucene'e düşülür). */
function termToKQL(raw: string): string | null {
  const bare = raw.replace(/\\./g, '');
  if (/[~^?[\]{}]/.test(bare) || /^[+/]|:\/(?!\/)/.test(bare)) return null;
  if (bare.includes('*')) {
    // Joker yalnız tırnaksız çalışır: kalan özel karakterler kaçırılır.
    return raw.replace(/\\(.)|([\\():<>"{}])/g, (_, esc: string | undefined, sp: string | undefined) => {
      const c = esc ?? sp ?? '';
      return /[\\():<>"*{}\s]/.test(c) ? `\\${c}` : c;
    });
  }
  const v = unescape(raw);
  // Noktalama içeren terim tırnaklı: tırnaksız KQL onu parçalarına ayırıp herhangi birini arar.
  return /^[\p{L}\p{N}_]+$/u.test(v) ? v : kqlQuote(v);
}

function lex(q: string): Tok[] | null {
  const out: Tok[] = [];
  let s = q;
  while ((s = s.trimStart())) {
    const afterField = out.at(-1)?.k === 'field';
    let m: RegExpExecArray | null;
    if (s[0] === '(' || s[0] === ')') { out.push({ k: s[0] }); s = s.slice(1); continue; }
    if ((m = PHRASE.exec(s))) { out.push({ k: 'val', v: kqlQuote(unescape(m[1])) }); s = s.slice(m[0].length); continue; }
    if (s[0] === '"') return null;
    if ((m = /^(>=|<=|>|<)/.exec(s))) {
      if (!afterField) return null;
      out.push({ k: 'cmp', v: m[1] }); s = s.slice(m[0].length); continue;
    }
    if (afterField && (m = RANGE.exec(s))) {
      const [, open, lo, hi, close] = m;
      out.push({ k: 'range', lo, hi, loOp: open === '[' ? '>=' : '>', hiOp: close === ']' ? '<=' : '<' });
      s = s.slice(m[0].length); continue;
    }
    if (!afterField) {
      if ((m = /^(and|or|not)(?=[\s()]|$)/i.exec(s))) { out.push({ k: m[1].toLowerCase() as 'and' | 'or' | 'not' }); s = s.slice(m[0].length); continue; }
      if (s.startsWith('&&')) { out.push({ k: 'and' }); s = s.slice(2); continue; }
      if (s.startsWith('||')) { out.push({ k: 'or' }); s = s.slice(2); continue; }
      if (/^[-!][^\s]/.test(s)) { out.push({ k: 'not' }); s = s.slice(1); continue; }
      m = FIELD.exec(s);
      if (!m && (m = SPACED_FIELD.exec(s)) && !SPACED_NAMES.test(m[1])) m = null;
      if (m) { out.push({ k: 'field', v: m[1] }); s = s.slice(m[0].length); continue; }
      if ((m = SPACED_CMP.exec(s))) { out.push({ k: 'field', v: m[1] }, { k: 'cmp', v: m[2] }); s = s.slice(m[0].length); continue; }
    }
    m = WORD.exec(s);
    if (!m) return null;
    const v = termToKQL(m[0]);
    if (v === null) return null;
    out.push({ k: 'val', v }); s = s.slice(m[0].length);
  }
  return out;
}

/** Aralık ucu → KQL değeri; '*' = sınır yok. */
const bound = (raw: string): string | null => (raw === '*' ? null : kqlQuote(unescape(raw.replace(/^"|"$/g, ''))));

/**
 * Serbest metin (Coremetry'nin kabul ettiği KQL ya da Lucene yazımı) → Kibana
 * KQL'i. null = KQL ile ifade edilemez, bağlantı Lucene gider. SAF.
 */
export function searchToKQL(search: string): string | null {
  const toks = lex(search);
  if (!toks) return null;
  let out = '';
  let depth = 0;
  let operand = false; // son yazılan parça bir ifade mi (bitişik ifadeler = and)
  const put = (s: string, isOperand: boolean) => {
    if (operand) out += ' and ';
    out += s;
    operand = isOperand;
  };
  for (let i = 0; i < toks.length; i++) {
    const t = toks[i];
    if (t.k === '(') { put('(', false); depth++; continue; }
    if (t.k === ')') { if (!operand || --depth < 0) return null; out += ')'; continue; }
    if (t.k === 'and' || t.k === 'or') { if (!operand) return null; out += ` ${t.k} `; operand = false; continue; }
    if (t.k === 'not') { put('not ', false); continue; }
    if (t.k === 'val') { put(t.v, true); continue; }
    if (t.k !== 'field') return null;
    const n = toks[++i];
    if (!n) return null;
    if (t.v === '_exists_') {
      if (n.k !== 'val') return null;
      const key = n.v.replace(/^"|"$/g, '');
      put(group(fieldsOf(key).map(f => `${kqlField(f)}:*`), 'or'), true);
      continue;
    }
    if (n.k === '(') { put(`${kqlField(t.v)}:(`, false); depth++; continue; }
    const fields = fieldsOf(t.v).map(kqlField);
    if (n.k === 'val') { put(group(fields.map(f => `${f}:${n.v}`), 'or'), true); continue; }
    if (n.k === 'cmp') {
      const val = toks[++i];
      if (val?.k !== 'val') return null;
      put(group(fields.map(f => `${f} ${n.v} ${val.v}`), 'or'), true);
      continue;
    }
    if (n.k !== 'range') return null;
    const [lo, hi] = [bound(n.lo), bound(n.hi)];
    put(group(fields.map(f => group([
      ...(lo ? [`${f} ${n.loOp} ${lo}`] : []), ...(hi ? [`${f} ${n.hiOp} ${hi}`] : []),
      ...(!lo && !hi ? [`${f}:*`] : []),
    ], 'and')), 'or'), true);
  }
  return depth === 0 && (operand || out === '') ? out : null;
}

// ── Lucene ─────────────────────────────────────────────────────────────
const LUCENE_SHORTHAND = new RegExp(
  `"(?:[^"\\\\]|\\\\.)*"|(^|[\\s(])(${Object.keys(SHORT_FIELDS).join('|')}):("(?:[^"\\\\]|\\\\.)*"|[^\\s()"[{<>]+)`, 'gi');

const LUCENE_EXISTS = /"(?:[^"\\]|\\.)*"|(^|[\s(])_exists_:([^\s()"]+)/g;

function expandLuceneShorthand(q: string): string {
  return q.replace(LUCENE_SHORTHAND, (all, pre: string | undefined, key: string | undefined, val: string) =>
    (key === undefined ? all : `${pre ?? ''}${group(fieldsOf(key).map(f => `${f}:${val}`), 'OR')}`))
    .replace(LUCENE_EXISTS, (all, pre: string | undefined, key: string | undefined) => {
      const fields = key === undefined ? [] : fieldsOf(key);
      return fields.length > 1 ? `${pre ?? ''}${group(fields.map(f => `_exists_:${f}`), 'OR')}` : all;
    });
}

/**
 * Sunucu bitişik terimleri AND sayar (default_operator), Kibana'nın Lucene kipi
 * OR. Metin, OR varsayılanında AYNI kaydı bulacak biçimde yeniden yazılır:
 * hepsi zorunluysa ` AND `, hepsi seçenekse ` OR `, karışıksa `+` / `-`.
 * Zorunluluk Lucene ayrıştırıcısının AND varsayılanı kuralıdır (OR'un iki yanı
 * seçenek, AND'in iki yanı zorunlu). Ayrıştırılamayan metin aynen kalır. SAF.
 */
export function luceneWithAnd(q: string): string {
  let s = q;
  const take = (re: RegExp): string => {
    const m = re.exec(s)?.[0] ?? '';
    s = s.slice(m.length);
    return m;
  };
  const clauses = (nested: boolean): string | null => {
    const out: { text: string; occur: '+' | '-' | '' }[] = [];
    for (;;) {
      take(/^\s+/);
      if (s === '' || s[0] === ')') break;
      const conj = take(/^(?:AND(?=[\s(])|OR(?=[\s(])|&&|\|\|)\s*/).trim();
      if (conj && out.length === 0) return null;
      const mod = take(/^(?:NOT(?=[\s(])|[-+!])\s*/).trim();
      let text = take(/^(?:\\.|[^\s()"[\]{}:/\\])+:\s*(?:[<>]=?\s*)?/);
      if (s[0] === '(') {
        s = s.slice(1);
        const inner = clauses(true);
        if (inner === null) return null;
        text += `(${inner})${take(/^\^[\d.]+/)}`;
      } else {
        const val = take(/^"(?:[^"\\]|\\.)*"(?:~[\d.]*)?(?:\^[\d.]+)?/) || take(/^\/(?:[^/\\]|\\.)*\//)
          || take(/^[[{](?:"(?:[^"\\]|\\.)*"|[^\]}"])*[\]}]/) || take(/^(?:\\.|[^\s()"[\]{}:\\])+/);
        if (!val) return null;
        text += val;
      }
      const prev = out.at(-1);
      if (prev && conj && prev.occur !== '-') prev.occur = conj === 'OR' || conj === '||' ? '' : '+';
      const optional = conj === 'OR' || conj === '||';
      out.push({ text, occur: mod === 'NOT' || mod === '-' || mod === '!' ? '-' : optional ? '' : '+' });
    }
    if (out.length === 0 || nested !== (s[0] === ')')) return null;
    if (nested) s = s.slice(1);
    if (out.every(c => c.occur === '')) return out.map(c => c.text).join(' OR ');
    if (out.every(c => c.occur !== '')) return out.map(c => (c.occur === '-' ? `NOT ${c.text}` : c.text)).join(' AND ');
    return out.map(c => c.occur + c.text).join(' ');
  };
  return clauses(false) ?? q;
}
const luceneAny = (fields: readonly string[], values: readonly string[]) =>
  group(fields.flatMap(f => values.map(v => `${f}:${phraseQuote(v)}`)), 'OR');

export interface KibanaFilterInput {
  service: string; cluster?: string; severity: number; traceId: string; spanId: string; hasTrace?: boolean;
  /** Uygulanan haplar (kapalı olanlar burada düşer). */
  pills: LogFilter[];
  /** Uygulanan serbest metin (haplar HARİÇ). */
  search: string;
  /** `?lang=lucene` — zorla Lucene. */
  lucene: boolean;
}

/** Uygulanan süzgeç → Kibana `query` nesnesi. SAF. */
export function buildKibanaQuery(p: KibanaFilterInput): KibanaQuery {
  const pills = p.pills.filter(f => !f.disabled);
  const kqlSearch = p.lucene ? null : searchToKQL(p.search);
  if (kqlSearch !== null) {
    const scope = buildKQLFromFilter({ ...p, search: '' });
    const parts = [
      ...(scope ? [scope] : []),
      ...(p.cluster ? [kqlAnyField(CLUSTER_FIELDS, [p.cluster])] : []),
      ...pills.map(pillToKQL),
    ];
    if (kqlSearch) parts.push(parts.length > 0 && / or /.test(kqlSearch) ? `(${kqlSearch})` : kqlSearch);
    return { language: 'kuery', query: parts.join(' AND ') };
  }
  const parts: string[] = [];
  if (p.service) parts.push(luceneAny(SERVICE_FIELDS, serviceValues(p.service)));
  if (p.traceId) parts.push(luceneAny(TRACE_FIELDS, [p.traceId]));
  if (p.hasTrace && !p.traceId) parts.push(group(TRACE_FIELDS.map(f => `_exists_:${f}`), 'OR'));
  if (p.spanId) parts.push(luceneAny(SPAN_FIELDS, [p.spanId]));
  const levels = levelsAtLeast(p.severity);
  if (levels.length > 0) parts.push(luceneAny(LEVEL_FIELDS, levels));
  if (p.cluster) parts.push(luceneAny(CLUSTER_FIELDS, [p.cluster]));
  if (pills.length > 0) parts.push(expandLuceneShorthand(compileSearch(pills, '')));
  const text = luceneWithAnd(expandLuceneShorthand(p.search.trim()));
  // Parantez kalan koşulları zorunlu tutar.
  if (text) parts.push(parts.length > 0 && /\s/.test(text) ? `(${text})` : text);
  return { language: 'lucene', query: parts.join(' AND ') };
}

// ── Sütunlar ───────────────────────────────────────────────────────────
type FieldBag = { attributes?: Record<string, string> | null; resourceAttributes?: Record<string, string> | null };

/**
 * Tablodaki sütunlar → indeksteki alan adları. Kısa sütunların (Cluster, Pod …)
 * gerçek alanı önce yüklü satırlardan, sonra eşleme listesinden bulunur;
 * ikisinde de yoksa ilk aday yazılır. SAF, istek yok.
 */
export function kibanaColumns(cols: readonly string[], rows: readonly FieldBag[], fields: readonly string[]): string[] {
  const known = new Set(fields);
  const pick = (cands: readonly string[], carried?: string) => carried ?? cands.find(c => known.has(c)) ?? cands[0];
  const firstKey = (entry: (r: FieldBag) => { key: string } | null) => {
    for (const r of rows) { const e = entry(r); if (e) return e.key; }
    return undefined;
  };
  const out = cols.map(id => {
    switch (id) {
      case 'message': return pick(BODY_FIELDS);
      case 'level': return pick(LEVEL_FIELDS);
      case 'service': return pick(SERVICE_FIELDS);
      case 'cluster': return pick(CLUSTER_FIELDS, firstKey(clusterEntryOfLog));
      case 'pod': return pick(POD_FIELDS, firstKey(podEntryOfLog));
      default: return id;
    }
  });
  return [...new Set(out)];
}

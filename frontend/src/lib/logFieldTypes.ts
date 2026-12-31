// logFieldTypes.ts — v0.10.280 (log-search audit Dilim 1b): alan paneli tip
// rozeti. Backend /api/logs/fields `types` haritasında ES mapping tipini
// (keyword/text/long/date/boolean/ip…) ya da CH sabit şemasını döner; burada
// tek harfli glif + okunur etiket'e indirgenir. Saf — tablo-testli.

export interface LogFieldGlyph { glyph: string; label: string }

/** Düz metin tipi mi (üst değeri sayılamaz; ES keyword alt alanı yoksa). */
export function isTextFieldType(type: string | undefined): boolean {
  return type === 'text' || type === 'match_only_text' || type === 'annotated_text'
    || type === 'search_as_you_type' || type === 'semantic_text';
}

export function logFieldGlyph(type: string | undefined): LogFieldGlyph | null {
  switch (type) {
    case 'keyword': case 'ip': case 'constant_keyword': case 'wildcard': case 'version':
      return { glyph: 'k', label: 'keyword' };
    case 'text': case 'match_only_text':
      return { glyph: 't', label: 'text' };
    case 'long': case 'integer': case 'short': case 'byte': case 'double': case 'float':
    case 'half_float': case 'scaled_float': case 'unsigned_long':
      return { glyph: '#', label: 'number' };
    case 'date': case 'date_nanos':
      return { glyph: '◷', label: 'date' };
    case 'boolean':
      return { glyph: '◐', label: 'boolean' };
  }
  return type ? { glyph: '·', label: type } : null;
}

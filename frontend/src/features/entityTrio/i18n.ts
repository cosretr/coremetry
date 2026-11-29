// entityTrio/i18n — yeni görünümün metinleri repo kataloglarında (lib/i18n.tr.ts /
// lib/i18n.en.ts, `trio.*` öneki; v0.10.2498'de buradaki özel sözlükten taşındı).
// useS yalnız öneki ekleyen ince sarmal: `s('col.req')` → `tf('trio.col.req', lang)`,
// {ad} yer tutucuları tf ile. Anahtarların iki katalogda da bulunduğunu
// i18n.keys.test.ts kaynak taramasıyla pinler (derleme zamanı birleşim tipi yerine).
import { tf, useLang, type Lang } from '@/lib/i18n';

export type TrioKey = string;
type Vars = Record<string, string | number>;

export function trioText(key: TrioKey, lang: Lang, vars: Vars = {}): string {
  return tf(`trio.${key}`, lang, vars);
}
export function useS(): (key: TrioKey, vars?: Vars) => string {
  const lang = useLang();
  return (key, vars) => tf(`trio.${key}`, lang, vars);
}

import type { FlameNode, ProfileUnit } from './types';
import type { Lang } from './i18n';
import { durationNs } from './format/duration';
import { bytes } from './format/bytes';
import { count } from './format/number';
import { isLibraryClass } from './libraryPrefixes';

/** Profil değerini birimiyle yazar: süre, bayt ya da örnek sayısı. */
export function profileValue(v: number, unit: ProfileUnit | '', lang: Lang): string {
  if (unit === 'nanoseconds') return durationNs(v, lang);
  if (unit === 'bytes') return bytes(v, lang);
  return count(v, lang);
}

/**
 * "com/ornek/Hesap.topla" → { pkg: "com.ornek", method: "Hesap.topla" }.
 * Java (eğik çizgi ya da nokta) ve Go adlarını ayırır; paket yoksa pkg boş.
 */
export function splitMethod(name: string): { pkg: string; method: string } {
  const slash = name.lastIndexOf('/');
  if (slash >= 0 && /^[a-z_][\w$]*(\/[\w$]+)*$/.test(name.slice(0, slash)) && /^[A-Z]/.test(name.slice(slash + 1))) {
    return { pkg: name.slice(0, slash).replaceAll('/', '.'), method: name.slice(slash + 1) };
  }
  const dotted = /^((?:[a-z_][\w$]*\.)+)([A-Z].*)$/.exec(name);
  if (dotted) return { pkg: dotted[1].slice(0, -1), method: dotted[2] };
  const dot = name.indexOf('.', slash + 1);
  if (dot > 0) return { pkg: name.slice(0, dot), method: name.slice(dot + 1) };
  return { pkg: '', method: name };
}

/** Paketler, kendi süresine göre; ilk iki parçada toplanır (org.springframework). */
export function packageShares(rows: { name: string; self: number }[]): { pkg: string; self: number }[] {
  const acc = new Map<string, number>();
  for (const r of rows) {
    const key = packageGroup(r.name);
    if (key) acc.set(key, (acc.get(key) ?? 0) + r.self);
  }
  return [...acc].map(([pkg, self]) => ({ pkg, self })).sort((a, b) => b.self - a.self);
}

export function packageGroup(name: string): string {
  const { pkg } = splitMethod(name);
  return pkg.includes('/') ? pkg : pkg.split('.').slice(0, 2).join('.');
}

export interface CallerNode { name: string; value: number; children: CallerNode[] }

/**
 * Ters çağrı ağacı: metodu kim, ne kadar süreyle çağırıyor. Değer metodun
 * kendi süresidir; kendi süresi yoksa (yalnız başkasını çağırıyor) toplamı.
 * Özyinelemede yalnız en dıştaki çağrı sayılır.
 */
export function callerTree(root: FlameNode, method: string): CallerNode {
  const out: CallerNode = { name: method, value: 0, children: [] };
  const add = (stack: string[], v: number) => {
    out.value += v;
    let cur = out;
    for (let i = stack.length - 1; i >= 0; i--) {
      let next = cur.children.find(c => c.name === stack[i]);
      if (!next) cur.children.push(next = { name: stack[i], value: 0, children: [] });
      next.value += v;
      cur = next;
    }
  };
  const walk = (n: FlameNode, stack: string[], inside: boolean, pick: (n: FlameNode) => number) => {
    const hit = n.name === method;
    if (hit && (pick === self || !inside)) { const v = pick(n); if (v > 0) add(stack, v); }
    const next = n === root ? stack : [...stack, n.name];
    for (const c of n.children ?? []) walk(c, next, inside || hit, pick);
  };
  const self = (n: FlameNode) => n.self ?? 0;
  walk(root, [], false, self);
  if (out.value === 0) walk(root, [], false, n => n.value);
  const sort = (n: CallerNode) => { n.children.sort((a, b) => b.value - a.value); n.children.forEach(sort); };
  sort(out);
  return out;
}

export interface CallerLine { name: string; value: number; depth: number }

/** Ağaç → satırlar: metoda en yakın `maxDepth` çağıran, en çok `max` satır. */
export function callerLines(root: CallerNode, max = 40, maxDepth = 10): CallerLine[] {
  const out: CallerLine[] = [];
  const walk = (n: CallerNode, depth: number) => {
    if (depth >= maxDepth) return;
    for (const c of n.children) {
      if (out.length >= max || c.value < root.value * 0.01) return;
      out.push({ name: c.name, value: c.value, depth });
      walk(c, depth + 1);
    }
  };
  walk(root, 0);
  return out;
}

export type FrameOrigin = 'app' | 'library' | 'runtime';

const JVM_CLR = /^(?:java|javax|jdk|sun|com\.sun|kotlin|scala|System|Microsoft|Interop|Internal)\./;
const GO_STD = /^(?:runtime|sync|syscall|os|io|bufio|net|encoding|reflect|time|strings|bytes|fmt|crypto|compress|sort|strconv|context|math|database|hash|errors|log|regexp|path|unicode|internal|slices|maps)[./]/;
const GO_LIB = /^(?:golang\.org|google\.golang\.org|gopkg\.in|go\.[a-z.]+)\//;

/**
 * Çerçeve kimin kodu: uygulamanın, bir kitaplığın ya da çalışma zamanının (JVM,
 * .NET, Go, işletim sistemi). Paketi olmayan ad (kök, yerel işlev) çalışma zamanıdır.
 */
export function frameOrigin(name: string): FrameOrigin {
  const { pkg, method } = splitMethod(name);
  if (!pkg) return 'runtime';
  const full = pkg.includes('/') ? name : `${pkg}.${method}`;
  if (JVM_CLR.test(full) || GO_STD.test(full)) return 'runtime';
  return GO_LIB.test(full) || isLibraryClass(full) ? 'library' : 'app';
}

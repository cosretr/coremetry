// problemPlain — Problem satırının düz cümlesi, SAF. Problemler listesi ile Problem
// detayı aynı cümleyi buradan alır (operatör 2027-01-01: "Problemler basit anlaşılır
// olsun"). Girdi: yeni motorun başlığı (`pm:` kuralları, Go problemcore/title.go) ya da
// sunucunun manşet anahtarı (std.headlineMsg). Dedektör adı, kural kimliği ve ham metrik
// adı cümleye girmez; bilinmeyen değer, neden ya da etki yazılmaz.
import { t, tf, type Lang } from '@/lib/i18n';
import { count, multiplier, upTo } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { isEngineProblem, parseDbHealthRuleId, parseDbSubject, parseExternalSubject, subjectLabel } from '@/lib/problemSubject';
import { trPossNum } from '@/lib/trSuffix';
import { rowSentence } from '@/lib/inboxRowText';
import type { InboxItem, PriorDeploy, ProblemStandard, StdMsgArg } from '@/lib/types';

export interface PlainInput {
  service?: string;
  ruleId?: string;
  ruleName?: string;
  description?: string;
  metric?: string;
  value?: number;
  threshold?: number;
  startedAt?: number;
  resolved?: boolean;
  recentDeploy?: PriorDeploy | null;
  causeUnread?: boolean;
  std?: ProblemStandard | null;
  exception?: InboxItem['exception'];
  incident?: InboxItem['incident'];
}

/** Problem'in ana ölçüsünün ailesi (cümle, "neden" satırı ve detay grafiği bunu izler). */
export type PlainFamily = 'errors' | 'slow' | 'traffic' | 'lag' | 'disk' | 'exception' | 'other';

export interface PlainProblem {
  title: string;
  /** Soluk satırın birinci yarısı: normal değer / sınır. Bilinmiyorsa ''. */
  normal: string;
  /** İkinci yarısı: başlangıcı açıklayan yeni sürüm ya da kök aday. Bilinmiyorsa ''. */
  cause: string;
  family: PlainFamily;
  /** Cümle kurulamadı, metin sunucudan geldi (EN arayüzde TR kalabilir). */
  orig: boolean;
  /** Hata oranının normali (yüzde) ya da yanıt süresinin normali (ms); bilinmiyorsa yok. */
  base?: number;
}

type Vars = Record<string, string | number>;
type Body = Pick<PlainProblem, 'title' | 'normal' | 'family' | 'base'> & { orig?: boolean; unknownCause?: boolean };

const ok = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v);

/** SAF: cümle sayısı — 10 ve üstü tam, altı bir, 0,1 altı iki ondalık. */
function num(v: number, lang: Lang): string {
  const a = Math.abs(v);
  if (a >= 10 && !(a > 99 && a < 100)) return count(v, lang);
  return upTo(v, a > 0 && a < 0.1 ? 2 : 1, lang);
}
const pct = (v: number, lang: Lang) => (lang === 'tr' ? `%${num(v, lang)}` : `${num(v, lang)}%`);
/** "%23'ü" / "23%". */
const pctOf = (v: number, lang: Lang) => (lang === 'tr' ? `%${trPossNum(num(v, lang))}` : pct(v, lang));

/** SAF: cümle içi süre — "800 ms", "2,9 saniye", "3 dakika". */
export function plainMs(ms: number, lang: Lang): string {
  if (ms < 1000) return tf('pp.ms', lang, { n: num(ms, lang) });
  const s = ms / 1000;
  return s < 120 ? tf('pp.sec', lang, { n: num(s, lang) }) : plainDuration(s, lang);
}

/** SAF: geçen süre, tek birim — "27 dakika", "5 saat", "3 gün". */
export function plainDuration(sec: number, lang: Lang): string {
  const s = Math.max(0, sec);
  if (s < 60) return tf('pp.sec', lang, { n: Math.round(s) });
  if (s < 3600) return tf('pp.min', lang, { n: Math.floor(s / 60) });
  if (s < 86400) return tf('pp.hour', lang, { n: Math.floor(s / 3600) });
  return tf('pp.day', lang, { n: Math.floor(s / 86400) });
}

/** SAF: Problem'in özne adı (ham `db:` / `ext:` kimliği değil). */
export function plainSubject(service: string | undefined, ruleId?: string): string {
  const h = parseDbHealthRuleId(ruleId);
  if (h) return h.dbName && h.dbName !== 'unknown' ? h.dbName : h.instance;
  const s = service ?? '';
  const db = parseDbSubject(s);
  if (db) return db.instance;
  const ext = parseExternalSubject(s);
  if (ext) return ext.values.length ? ext.values.join(' ') : ext.source;
  return s ? subjectLabel(s) : '';
}

/** Cümle üretici: kapanmış Problem'de `<anahtar>.p` (geçmiş zaman) varsa o kullanılır. */
function speaker(lang: Lang, past: boolean) {
  return (key: string, vars: Vars = {}): string => {
    const k = `pp.${key}`;
    return tf(past && t(`${k}.p`, lang) !== `${k}.p` ? `${k}.p` : k, lang, vars);
  };
}
type Say = ReturnType<typeof speaker>;

function errorBody(say: Say, lang: Lang, s: string, op: string, v: number | undefined, n: number | undefined, affected = 0): Body {
  const title = ok(v) && v > 0 ? say(op ? 'errOp' : 'err', { s, op, v: pctOf(v, lang) }) : say(op ? 'errOpNoV' : 'errNoV', { s, op });
  return { title: title + (affected ? say('affects', { n: affected }) : ''), normal: ok(n) && n > 0 ? say('normal', { n: pct(n, lang) }) : '', family: 'errors', unknownCause: true, base: ok(n) && n >= 0 ? n : undefined };
}

function slowBody(say: Say, lang: Lang, s: string, op: string, v: number | undefined, n: number | undefined, o: { tail?: boolean; affected?: number } = {}): Body {
  const a = o.affected ?? 0;
  const normal = !ok(v) || v <= 0 ? ''
    : ok(n) && n > 0 ? say(o.tail ? 'respTail' : 'resp', { v: plainMs(v, lang), n: plainMs(n, lang) })
      : say(o.tail ? 'respTailNoN' : 'respNoN', { v: plainMs(v, lang) });
  return { title: say(op ? 'slowOp' : 'slow', { s, op }) + (a ? say('affects', { n: a }) : ''), normal, family: 'slow', unknownCause: true, base: ok(n) && n > 0 ? n : undefined };
}

// ── Yeni motor satırı (`pm:`) ───────────────────────────────────────────────
const PLACE = /^(.+?) (servisinde|pod'unda|iş yükünde|node'unda|sunucusunda|veritabanında|kuyruğunda|dış bağımlılığında) (.+)$/;
const SHARED = /^(Ortak )?(veritabanı|dış bağımlılık|kuyruk|servis) (.+) (hata veriyor|yavaşladı)$/i;
const PLACE_KEY: Record<string, string> = {
  servisinde: 'service', "pod'unda": 'pod', 'iş yükünde': 'workload', "node'unda": 'node', sunucusunda: 'host',
  'veritabanında': 'db', 'kuyruğunda': 'queue', 'dış bağımlılığında': 'ext',
};
const SHARED_KEY: Record<string, string> = { 'veritabanı': 'db', 'dış bağımlılık': 'ext', kuyruk: 'queue', servis: 'service' };
/** Yerinden bağımsız sabit belirtiler (Go sentence). */
const SYMPTOM: [RegExp, string, PlainFamily][] = [
  [/^hazır pod yok$/, 'noPod', 'other'],
  [/^bir bağımlılığın adını çözemiyor$/, 'nameErr', 'other'],
  [/^servis durdu$/, 'hostSvc', 'other'],
  [/^pod'lar bellek yetersizliğinden yeniden başlıyor$/, 'oomLoop', 'other'],
  [/^bir pod bellek yetersizliğinden kapandı$/, 'oomOne', 'other'],
  [/^çökme tekrarlanıyor$/, 'crash', 'other'],
  [/^disk dolmak üzere$/, 'disk', 'disk'],
  [/^bekleyen kayıt birikiyor$/, 'lag', 'lag'],
  [/^tüketici ölçümü kesildi, kayıt bekliyor$/, 'lagCut', 'lag'],
];
const THRESH_KEY: Record<string, string> = {
  'node CPU baskısı': 'cpu', 'node bellek baskısı': 'mem', 'CPU kısma': 'throttle', 'GC duraklaması': 'gc',
  'heap doluluğu': 'heap', 'bağlantı havuzu doluluğu': 'pool', 'thread doluluğu': 'threads',
};

interface EngineTitle { core: string; cluster: string; affected: number; deploy: boolean }

/** SAF: motor başlığının sonundaki ekler (Go Title'daki sırayla). */
export function splitEngineTitle(raw: string): EngineTitle {
  let core = raw.trim();
  const deploy = core.endsWith(', deploy sonrası');
  if (deploy) core = core.slice(0, -', deploy sonrası'.length);
  const a = /, (\d+) servis(?: daha)? etkileniyor$/.exec(core);
  if (a) core = core.slice(0, a.index);
  const c = / \(([^()]+)\)$/.exec(core);
  if (c) core = core.slice(0, c.index);
  return { core, cluster: c?.[1] ?? '', affected: a ? Number(a[1]) : 0, deploy };
}

/** Go change(): "%0,3'ten %23'e " / "120 ms'den 2,1 sn'ye " — ilk sayıda ayrılma eki varsa taban biliniyor. */
const HAS_BASE = /^%?[\d.,]+(?: ms| sn)?'[dt][ea]n /;

function engineBody(p: PlainInput, say: Say, lang: Lang): Body {
  const e = splitEngineTitle(p.ruleName ?? '');
  const core = e.core;
  const aff = e.affected;
  const affects = aff ? say('affects', { n: aff }) : '';
  const v = p.value, n = ok(p.threshold) && p.threshold > 0 ? p.threshold : undefined;
  let m = /^İzleme kesildi: (.+)$/.exec(core);
  if (m) return { title: say('sourceCut', { s: m[1] }), normal: say('sourceCutSub'), family: 'other' };
  m = /^(.+) node'u hazır değil$/.exec(core);
  if (m) return { title: say('nodeNotReady', { s: m[1] }) + affects, normal: '', family: 'other' };
  m = /^(.+) erişilemiyor$/.exec(core);
  if (m) return { title: say('unreachable', { s: m[1] }) + affects, normal: '', family: 'other', unknownCause: true };
  m = /^(.+) veritabanında olmayan bir nesneyi sorguluyor$/.exec(core);
  if (m) return { title: say('dbMissing.any', { s: m[1] }) + affects, normal: '', family: 'exception' };
  m = /^(.+) uygulamasının belleği bitti$/.exec(core);
  if (m) return { title: say('appOom', { s: m[1] }) + affects, normal: '', family: 'exception' };
  m = SHARED.exec(core);
  if (m) {
    const s = say(`place.${SHARED_KEY[m[2].toLocaleLowerCase('tr')]}`, { s: m[3] });
    const errs = m[4] === 'hata veriyor';
    return { title: say(errs ? 'errNoV' : 'slow', { s }) + affects, normal: '', family: errs ? 'errors' : 'slow', unknownCause: true };
  }
  m = PLACE.exec(core);
  if (!m) {
    const d = /^(.+) çağrıları (hata veriyor|yavaşladı)$/.exec(core);
    if (d) {
      const errs = d[2] === 'hata veriyor';
      return { title: say(errs ? 'callsErr' : 'callsSlow', { s: d[1] }) + affects, normal: '', family: errs ? 'errors' : 'slow', unknownCause: true };
    }
    return { title: core + affects, normal: '', family: 'other', orig: true };
  }
  const [, name, placeTR, rest] = m;
  const kind = PLACE_KEY[placeTR];
  const place = kind === 'service' ? name : say(`place.${kind}`, { s: name });
  // threshold, taban bilinmiyorsa sabit eşiktir (Go row.go): "normali" yalnız başlık tabanı söylüyorsa.
  let r = /^(?:(.+) )?hata oranı (.*)çıktı$/.exec(rest);
  if (r) return errorBody(say, lang, place, r[1] ?? '', v, HAS_BASE.test(r[2]) ? n : undefined, aff);
  r = /^(?:(.+) )?yanıt süresi (.*)çıktı$/.exec(rest);
  if (r) return slowBody(say, lang, place, r[1] ?? '', v, HAS_BASE.test(r[2]) ? n : undefined, { tail: p.metric === 'p90_ms', affected: aff });
  r = /^(.+) çağrıları (hata veriyor|yavaşladı)$/.exec(rest);
  if (r) {
    const errs = r[2] === 'hata veriyor';
    return { title: say(errs ? 'depErr' : 'depSlow', { s: name, d: r[1] }) + affects, normal: '', family: errs ? 'errors' : 'slow', unknownCause: true };
  }
  for (const [re, key, family] of SYMPTOM) {
    if (!re.test(rest)) continue;
    let normal = '';
    if (key === 'disk' && ok(v) && v > 0) normal = say('diskSub', { v: percent(v <= 1 ? v * 100 : v, lang, { from: 'pct', digits: 0 }) });
    if (key === 'lag' && ok(v) && v > 0) normal = say('lagSub', { v: count(v, lang) });
    return { title: say(kind === 'queue' && key === 'lag' ? 'queueLag' : `sym.${key}`, { s: key === 'lag' || key === 'lagCut' || key === 'disk' ? name : place }) + affects, normal, family };
  }
  r = /^(.+) eşiği aştı$/.exec(rest);
  const tk = r ? THRESH_KEY[r[1]] : undefined;
  if (tk) return { title: say(`thr.${tk}`, { s: place }) + affects, normal: '', family: 'other' };
  return { title: core + affects, normal: '', family: 'other', orig: true };
}

// "Kök neden: <ad>[ (güven zayıf)| (belirsiz)][: gerekçe]" (Go problemengine/row.go).
const ROOT = /^Kök neden: (.+?)( \(güven zayıf\)| \(belirsiz\))?(?:: (.*))?$/m;

/** SAF: motorun kök adayı; yoksa null. `sure`: motor güveni zayıf demedi. */
export function engineRoot(description: string | undefined): { name: string; sure: boolean } | null {
  const m = ROOT.exec(description ?? '');
  if (!m || m[2] === ' (belirsiz)') return null;
  return { name: m[1].trim(), sure: !m[2] };
}

// ── Bugünkü satırlar: sunucunun manşet anahtarı ─────────────────────────────
function headlineBody(p: PlainInput, say: Say, lang: Lang): Body | null {
  const k = p.std?.headlineMsg?.k ?? '';
  const a: Record<string, StdMsgArg | undefined> = p.std?.headlineMsg?.a ?? {};
  const str = (x: unknown) => (typeof x === 'string' ? x : '');
  const n = (x: unknown): number | undefined => {
    if (ok(x)) return x;
    const m = /^\s*(-?[0-9][0-9,]*(?:\.[0-9]+)?)/.exec(str(x));
    return m ? Number(m[1].replace(/,/g, '')) : undefined;
  };
  const sub = plainSubject(p.service, p.ruleId) || str(a.sp).replace(/:\s*$/, '');
  const svc = str(a.svc) || sub;
  const op = str(a.op) || p.std?.operation || '';

  const er = /^h\.ml(?:Ep)?Err(Peak)?(?:Flat|Zero)?$/.exec(k);
  if (er) {
    const peak = er[1] ? n(a.p) : undefined;
    if (peak === undefined) return errorBody(say, lang, svc, op, n(a.v), n(a.n));
    const now = n(a.v), base = n(a.n);
    const parts = [!p.resolved && ok(now) ? say('now', { v: pct(now, lang) }) : '', ok(base) && base > 0 ? say('normal', { n: pct(base, lang) }) : ''];
    return { title: say(op ? 'errPeakOp' : 'errPeak', { s: svc, op, v: pctOf(peak, lang) }), normal: parts.filter(Boolean).join(' '), family: 'errors', unknownCause: true, base };
  }
  const rt = /^h\.ml(?:Ep)?Rt(Med|Slow)(?:Flat)?$/.exec(k);
  if (rt) return slowBody(say, lang, svc, op, n(a.v), n(a.n), { tail: rt[1] === 'Slow' });

  switch (k) {
    case 'h.errUp': case 'h.errRamp': return errorBody(say, lang, sub, op, n(a.vPct), n(a.nPct));
    case 'h.p99Up': case 'h.slowdown': return slowBody(say, lang, sub, op, n(a.vMs), n(a.nMs), { tail: true });
    case 'h.collapse': return { ...slowBody(say, lang, sub, '', n(a.vMs), undefined, { tail: true }), title: say('collapse', { s: sub }) };
    case 'h.rateDropPct': case 'h.rateDrop': {
      const v = n(a.vNum), b = n(a.nNum);
      return { title: say('trafficDown', { s: sub }), family: 'traffic', normal: !ok(v) ? '' : ok(b) ? say('rateSubN', { v: num(v, lang), n: num(b, lang) }) : say('rateSub', { v: num(v, lang) }) };
    }
    case 'h.rateUp': {
      const v = n(a.vNum), b = n(a.nNum);
      return { title: say('trafficUp', { s: sub }), family: 'traffic', normal: ok(v) && ok(b) ? say('rateSubN', { v: num(v, lang), n: num(b, lang) }) : '' };
    }
    case 'h.silent': return { title: say('silent', { s: sub }), normal: '', family: 'traffic' };
    case 'h.ext': {
      const v = n(a.vNum), b = n(a.nNum);
      return { title: say('ext', { s: sub }), normal: ok(v) && ok(b) ? say('extSub', { v: num(v, lang), n: num(b, lang) }) : '', family: 'other' };
    }
    case 'h.extDown': return { title: say('extDown', { s: sub }), normal: say('extDownSub'), family: 'other' };
    case 'h.extCap': return { title: say('extCap', { s: sub }), normal: '', family: 'other' };
    case 'h.extCluster': case 'h.cluster': return { title: say('cluster', { s: sub, n: n(a.cNum) ?? 0 }), normal: '', family: 'other' };
    case 'h.dbErr': {
      const v = n(a.vPct);
      return { title: ok(v) ? say('dbErr', { s: sub, v: pctOf(v, lang) }) : say('errNoV', { s: sub }), normal: limit(p.threshold, x => pct(x, lang), say), family: 'errors', unknownCause: true };
    }
    case 'h.dbP99': return { ...slowBody(say, lang, say('place.db', { s: sub }), '', n(a.vMs), undefined, { tail: true }) };
    case 'h.dbCount': return { title: say('errNoV', { s: say('place.db', { s: sub }) }), normal: ok(n(a.cNum)) ? say('dbCountSub', { n: count(n(a.cNum), lang) }) : '', family: 'errors', unknownCause: true };
    case 'h.dbCap': {
      const v = n(a.vPct);
      return { title: say('dbCap', { s: sub }), normal: ok(v) ? say('fullSub', { v: pct(v, lang) }) : '', family: 'other' };
    }
    case 'h.slowStmt': return { title: say('slowStmt', { s: sub }), normal: ok(n(a.vMs)) ? say('slowStmtSub', { v: plainMs(n(a.vMs)!, lang) }) : '', family: 'slow' };
    case 'h.gcPause': return { title: say('gc', { s: sub }), normal: ok(n(a.vMs)) ? say('gcPauseSub', { v: plainMs(n(a.vMs)!, lang) }) : '', family: 'other' };
    case 'h.gcPct': return { title: say('gc', { s: sub }), normal: ok(n(a.vPct)) ? say('gcPctSub', { v: pctOf(n(a.vPct)!, lang) }) : '', family: 'other' };
    case 'h.hostServices': return { title: say('hostSvcs', { name: str(a.name), n: n(a.cNum) ?? 0 }), normal: '', family: 'other' };
    case 'h.hostService': return { title: say('hostSvc1', { s: str(a.sp).replace(/:\s*$/, ''), name: str(a.name) }), normal: '', family: 'other' };
    case 'h.iisPools': return { title: say('iisPools', { name: str(a.name), n: n(a.cNum) ?? 0 }), normal: '', family: 'other' };
    case 'h.iisPool': case 'h.iisPoolCrashes': {
      const host = str(a.sp).replace(/:\s*$/, '');
      return { title: say(k === 'h.iisPool' ? 'iisPool' : 'iisPoolCrash', { s: host || sub, name: str(a.name) }), normal: '', family: 'other' };
    }
    case 'h.monitor': return { title: say('monitor', { s: str(a.sp).replace(/:\s*$/, '') || sub }), normal: '', family: 'other' };
    case 'h.storm': return { title: say('storm', { n: n(a.cNum) ?? 0 }), normal: '', family: 'exception' };
    case 'h.shared': return { title: say('shared', { s: sub, n: n(a.cNum) ?? 0 }), normal: '', family: 'exception' };
    case 'h.fatal': return { title: say('fatal', { s: sub }), normal: '', family: 'exception' };
    case 'h.dbMissing': case 'h.dbMissingObj':
      return { title: say(str(a.kindK).replace('dbk.', 'dbMissing.'), { s: svc }), family: 'exception',
        normal: say(k === 'h.dbMissingObj' ? 'dbMissingSub' : 'dbMissingSubAny', { o: str(a.obj), c: str(a.code), win: str(a.win), n: str(a.n) }) };
    case 'h.dbMissingShort': return { title: say('dbMissing.any', { s: svc }), normal: '', family: 'exception' };
    case 'h.appOom': case 'h.appOomPods': case 'h.appOomHosts': {
      const key = k === 'h.appOom' ? 'appOomSub' : k === 'h.appOomPods' ? 'appOomPods' : 'appOomHosts';
      return { title: say('appOom', { s: svc }), family: 'exception',
        normal: say(key, { k: say(str(a.kindK)), n: str(a.n), win: str(a.win), p: str(a.pods), names: str(a.names) }) };
    }
    case 'h.appOomShort': return { title: say('appOom', { s: svc }), normal: '', family: 'exception' };
    case 'h.slo': return { title: say('slo', { s: sub }), normal: ok(n(a.rX)) ? say('sloSub', { x: multiplier(n(a.rX)!, lang) }) : '', family: 'errors' };
    case 'h.mlLag': case 'h.mlLagT': case 'h.mlLagTM': {
      const v = p.std?.lag?.observed ?? n(a.v), b = p.std?.lag?.baseline ?? n(a.n);
      const tp = p.std?.lag?.topic || str(a.t);
      const key = `${tp ? 'lagTopic' : 'lagSub'}${ok(b) && b >= 1 ? 'N' : ''}`;
      return { title: say('sym.lag', { s: svc }), normal: ok(v) ? say(key, { t: tp, v: count(v, lang), n: ok(b) ? count(b, lang) : '' }) : '', family: 'lag' };
    }
    case 'h.mlOom': case 'h.mlOomNoLim': {
      const kills = n(a.m), win = n(a.win);
      return { title: say('sym.oomLoop', { s: str(a.wl) || sub }), normal: ok(kills) && ok(win) ? say('oomSub', { k: count(kills, lang), n: win }) : '', family: 'other' };
    }
    case 'h.mlMemLeak': case 'h.mlMemLeakFull': case 'h.mlMemLeakNoLim': {
      const eta = n(a.etaSec), used = n(a.usedPct);
      return { title: say('memLeak', { s: str(a.wl) || sub }), family: 'other',
        normal: k === 'h.mlMemLeak' && ok(eta) && !p.resolved ? say('memLeakEta', { d: plainDuration(eta, lang) }) : ok(used) ? say('memLeakFull', { v: pct(used, lang) }) : '' };
    }
    case 'h.mlCPUThrottle': case 'h.mlCPUThrottleAtLeast':
      return { title: say('thr.throttle', { s: str(a.pod) || sub }), normal: ok(n(a.ratioPct)) ? say('throttleSub', { v: pctOf(n(a.ratioPct)!, lang) }) : '', family: 'other' };
    case 'h.rule': return ruleBody(p, say, lang, str(a.sp).replace(/:\s*$/, '') || sub);
  }
  if (k.startsWith('h.self.') && k !== 'h.self.other') return { title: say(`self.${k.slice('h.self.'.length)}`), normal: '', family: 'other' };
  const ex = /^h\.ex\.(generic|oracle|tech|http)(\.reg)?$/.exec(k);
  if (ex) return exceptionBody(p, say, sub, str(a.t), ex[1] === 'oracle', !!ex[2]);
  return null;
}

const limit = (v: number | undefined, f: (x: number) => string, say: Say) => (ok(v) && v > 0 ? say('limit', { n: f(v) }) : '');

function exceptionBody(p: PlainInput, say: Say, svc: string, type: string, oracle: boolean, reg: boolean): Body {
  const ty = (type || p.exception?.type || '').trim();
  return {
    title: !ty ? say('errNoV', { s: svc }) : say(oracle ? 'exOracle' : 'ex', { s: svc, t: ty }),
    normal: reg ? say('exReg') : '', family: 'exception',
  };
}

// Kullanıcının kuralı: cümle ölçüden, kuralın adı soluk satırda. Ürünün kendi
// kurallarının adı (host diski, .NET) görünmez.
const LAT = /(?:^|_)(p50|p90|p95|p99|avg)_ms$/;

/** Manşet anahtarı yoksa cümle ölçüden kurulur; eşik "normal" diye sunulmaz. */
function metricBody(p: PlainInput, say: Say, lang: Lang): Body | null {
  const s = plainSubject(p.service, p.ruleId), m = p.metric ?? '', v = p.value;
  if (!s) return null;
  if (m === 'error_rate') return errorBody(say, lang, s, '', v, undefined);
  if (LAT.test(m)) return slowBody(say, lang, s, '', v, undefined);
  if (/kafka_lag/.test(m)) return { title: say('sym.lag', { s }), normal: ok(v) && v > 0 ? say('lagSub', { v: count(v, lang) }) : '', family: 'lag' };
  // Dedektörün iç adı ("ML · …") başlık olmaz.
  return /^(ML ·|Anomali olayı)/.test(p.ruleName ?? '') ? { title: say('odd', { s }), normal: '', family: 'other' } : null;
}

function ruleBody(p: PlainInput, say: Say, lang: Lang, s: string): Body {
  const name = (p.ruleName ?? '').trim();
  const rule = p.std?.kind === 'rule.user' && name ? say('rule', { name }) : '';
  const m = (p.metric ?? '').trim(), v = p.value, th = p.threshold;
  const join = (...xs: string[]) => xs.filter(Boolean).join(' ');
  if ((p.ruleId ?? '').startsWith('host-disk')) {
    const d = /(\S+) diski %/.exec((p.description ?? '').replace(/`/g, ''))?.[1];
    const host = /· sunucu (\S+)/.exec(p.description ?? '')?.[1] ?? s;
    return { title: say(d ? 'diskNamed' : 'sym.disk', { s: host, d: d ?? '' }), normal: ok(v) ? say('diskSub', { v: pct(v, lang) }) : '', family: 'disk' };
  }
  if (ok(v)) {
    if (m === 'error_rate' || m === 'kafka_producer_error_rate') return { ...errorBody(say, lang, s, '', v, undefined), normal: join(limit(th, x => pct(x, lang), say), rule) };
    if (LAT.test(m)) return { title: say(m.startsWith('db_stmt_') ? 'slowStmt' : 'slow', { s }), normal: join(say('respNoN', { v: plainMs(v, lang) }), limit(th, x => plainMs(x, lang), say), rule), family: 'slow', unknownCause: true };
    if (m === 'request_rate') return { title: say('rateIs', { s, v: num(v, lang) }), normal: join(limit(th, x => num(x, lang), say), rule), family: 'traffic' };
    if (m === 'error_count') return { title: say('errCount', { s, v: count(v, lang) }), normal: join(limit(th, x => count(x, lang), say), rule), family: 'errors' };
    if (m === 'kafka_lag_max') return { title: say('sym.lag', { s }), normal: join(say('lagSub', { v: count(v, lang) }), limit(th, x => count(x, lang), say), rule), family: 'lag' };
  }
  const title = s ? `${s}: ${name}` : name;
  return { title, normal: ok(v) ? join(say('measured', { v: num(v, lang) }), limit(th, x => num(x, lang), say)) : '', family: 'other' };
}

/** SAF: kapanan iç dedektör sözcükleri ve "kural ihlali" öneki sunucu metninden düşer. */
function stripped(s: string): string {
  return s.replace(/kural ihlali — /g, '').replace(/^(Anomali olayı|Anomaly event)\s*[·:—-]\s*/i, '').trim();
}

/** SAF: "4.19.0 sürümünden 6 dakika sonra başladı." — deploy Problem'den sonraysa ''. */
export function plainDeploy(d: PriorDeploy | null | undefined, startedAt: number | undefined, lang: Lang): string {
  if (!d?.timeUnixNs || !startedAt || d.timeUnixNs > startedAt) return '';
  const sec = (startedAt - d.timeUnixNs) / 1e9;
  const key = `pp.deploy${d.version ? 'V' : ''}${sec < 60 ? 'Now' : ''}`;
  return tf(key, lang, { v: d.version ?? '', d: plainDuration(sec, lang) });
}

/** SAF: bilinen neden cümlesi; bilinmiyorsa ''. */
export function plainCause(p: PlainInput, lang: Lang, title = ''): string {
  const dep = plainDeploy(p.recentDeploy, p.startedAt, lang);
  if (dep) return dep;
  const engine = isEngineProblem(p.ruleId);
  const root = engine ? engineRoot(p.description) : null;
  const name = root?.name ?? (!engine ? p.std?.origin?.name : undefined);
  if (!name || name === p.service || title.includes(name)) return '';
  return tf(root?.sure ? 'pp.causeSure' : 'pp.causeMaybe', lang, { s: name });
}

/** SAF: satır → düz cümle. */
export function plainProblem(p: PlainInput, lang: Lang): PlainProblem {
  const say = speaker(lang, !!p.resolved);
  let b: Body | null;
  if (isEngineProblem(p.ruleId)) b = engineBody(p, say, lang);
  else if (p.incident) b = { title: rowSentence(p.description) || stripped(p.ruleName || p.std?.headline || ''), normal: '', family: 'other', orig: true };
  else b = headlineBody(p, say, lang);
  if (!b && p.exception) b = exceptionBody(p, say, plainSubject(p.service), '', false, false);
  if (!b?.title.trim() && !p.std?.headline && !isEngineProblem(p.ruleId) && !p.incident) b = metricBody(p, say, lang);
  // Öznesiz ölçü cümlesi ("yavaşladı") kurulmaz.
  if (!b || !b.title.trim()) {
    b = { title: stripped(p.std?.headline || p.ruleName || ''), normal: '', family: 'other', orig: true };
  }
  const known = plainCause(p, lang, b.title);
  return { title: b.title, normal: b.normal, family: b.family, orig: !!b.orig, base: b.base, cause: known || (b.unknownCause && !p.resolved ? t(p.causeUnread ? 'pp.d.causeUnread' : 'pp.causeUnknown', lang) : '') };
}

/** SAF: inbox satırı → düz cümle girdisi. */
export function inboxPlainInput(it: InboxItem): PlainInput {
  return {
    service: it.service, ruleId: it.problem?.ruleId, ruleName: it.title, description: it.description, metric: it.problem?.metric,
    value: it.problem?.value, threshold: it.problem?.threshold, startedAt: it.startedAt, resolved: !!it.resolvedAt || it.status === 'resolved',
    recentDeploy: it.recentDeploy, std: it.std, exception: it.exception, incident: it.incident,
  };
}

/** Satırın süresi, tek birim ("27 dakika"); başlangıç bilinmiyorsa ''. */
export function rowSince(it: InboxItem, lang: Lang, nowNs = Date.now() * 1e6): string {
  const from = it.std?.since.startedAt || it.startedAt;
  if (!from) return '';
  return plainDuration(((it.resolvedAt && it.resolvedAt > from ? it.resolvedAt : nowNs) - from) / 1e9, lang);
}

/** SAF: Etki hücresi — ölçülmüş tek büyüklük; ölçülmemişse ''. */
export function plainImpact(it: InboxItem, lang: Lang): string {
  return plainImpactOf({ std: it.std, ruleId: it.problem?.ruleId, title: it.title, exception: it.exception }, lang);
}

/** SAF: aynı etki, satır türünden bağımsız (detay Problem'den kurar). */
export function plainImpactOf(it: Pick<PlainInput, 'std' | 'ruleId' | 'exception'> & { title: string }, lang: Lang): string {
  const std = it.std, s = std?.impactSummary;
  const say = speaker(lang, false);
  const n = (v: number) => (v < 1 ? '<1' : count(Math.round(v), lang));
  const affected = isEngineProblem(it.ruleId) ? splitEngineTitle(it.title).affected : 0;
  const failed = s?.kind === 'errors' ? s.perMin : std?.impact.failedPerMin;
  if (ok(failed) && failed > 0) return say('imp.failed', { n: n(failed) });
  if (s?.kind === 'lag' && ok(s.backlog)) return say('imp.lag', { n: n(s.backlog) });
  if (std?.lag && std.lag.observed > 0) return say('imp.lag', { n: n(std.lag.observed) });
  if (s?.kind === 'oom' && s.pods) return say('imp.pods', { n: s.killed ?? 0, all: s.pods });
  if (affected > 0) return say('imp.services', { n: affected });
  if (it.exception) {
    const k = it.exception.spread ?? 0;
    if (k >= 2) return say('imp.services', { n: k });
    return it.exception.occurrences > 0 ? say('imp.seen', { n: count(it.exception.occurrences, lang) }) : '';
  }
  const k = std?.headlineMsg?.k, c = std?.headlineMsg?.a?.cNum;
  if ((k === 'h.storm' || k === 'h.shared') && ok(c)) return say('imp.services', { n: c });
  if ((k === 'h.hostServices' || k === 'h.iisPools') && ok(c)) return say('imp.hosts', { n: c });
  const callers = std?.impact.callers?.length ?? 0;
  if (callers > 0) return say('imp.services', { n: callers });
  if (s?.kind === 'latency' && ok(s.perMin) && s.perMin > 0) return say('imp.requests', { n: n(s.perMin) });
  if ((it.ruleId ?? '').startsWith('host-disk') || k === 'h.hostService' || k === 'h.iisPool' || k === 'h.iisPoolCrashes') return say('imp.hosts', { n: 1 });
  return '';
}

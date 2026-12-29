// fmtEta.ts — v0.10.901 (Dynatrace paritesi #6, dilim 2): "kaç gün kaldı"
// rozeti yardımcıları.
//
// fmtEtaDays: backend fmtDays'in (internal/evaluator/selfhealth.go) TR ikizi
// — aynı sayı rozet ve tooltip'te (Go'nun yazdığı diskReason cümlesi) iki
// farklı şekilde yazılmasın. Bir günün altında saat, bir saatin altında
// dakika: "0.4 gün" hiçbir şey söylemez, "9 saat" acil olduğunu söyler.
// Go %.Nf tam ikili "yarım"larda ÇİFTE yuvarlar (10.5 → 10), JS toFixed
// yukarı (→ 11); fixedHalfEven bu tek farkı kapatır (inceleme turu 901:
// 0.4375 gün rozet "11 saat", tooltip "10 saat" yazıyordu). Tam yarım
// ancak x·2^(d+1) tek tamsayıysa mümkündür (ikili kesir); o zaman
// x·10^d = (tek·5^d)/2 kesin yarımdır — çarpma ikinin kuvvetiyle olduğundan
// sınama kayıpsız. (v0.6.36 birim-karışımı dersi: değer+birim taşıyan her
// şablon HER birimiyle tablo-testli — fmtEta.test.ts.)
import { currentLang, t, tf, type Lang } from '@/lib/i18n';

export function fixedHalfEven(x: number, d: number): string {
  const t = x * 2 ** (d + 1);
  if (Number.isInteger(t) && Math.abs(t) % 2 === 1) {
    const lower = (t * 5 ** d - 1) / 2; // x·10^d'nin altındaki tamsayı
    const n = lower % 2 === 0 ? lower : lower + 1;
    return (n / 10 ** d).toFixed(d);
  }
  return x.toFixed(d);
}

export function fmtEtaDays(days: number, lang: Lang = currentLang()): string {
  if (!Number.isFinite(days) || days < 0) return '—';
  if (days < 1) {
    const h = days * 24;
    if (h < 1) return tf('ui.g.min', lang, { a: Math.floor(h * 60 + 0.5) });
    return tf('ui.g.h', lang, { a: fixedHalfEven(h, 0) });
  }
  if (days < 10) return tf('ui.g.days', lang, { a: fixedHalfEven(days, 1) });
  return tf('ui.g.days', lang, { a: fixedHalfEven(days, 0) });
}

// etaChipLabel — rozet metni. 0 gün = regresyon doğrusu ZATEN tavanda
// (forecast.StatusAtLimit → diskETADays 0): "≈ 0 dakika kaldı" bitmiş bir
// geri sayım gibi okunur, oysa anlam "projeksiyon dolu" — SLO rozetinin
// 'breached' emsali.
export function etaChipLabel(days: number, lang: Lang = currentLang()): string {
  if (Number.isFinite(days) && days <= 0) return t('ui.g.fullProjectionAtTheCeiling', lang);
  return tf('ui.g.left', lang, { d: fmtEtaDays(days, lang) });
}

// diskHistoryChip — v0.10.911 (parite #6 dilim 4): problem YOKKEN 7 günlük
// kalıcı tarihçe tahmininin rozeti. Ton sayıdan: <2 gün kırmızı, <7 gün sarı
// (açık problem eşiğiyle aynı sınır), üstü gri; geniş bandda "N+"; tahmin
// yoksa rozet değil soluk "⏳ yok · sebep".
export interface DiskHistoryFc {
  days: number; critical: boolean; status?: string; reason?: string; r2?: number;
  loDays?: number; hiDays?: number; hiOpen?: boolean; wide?: boolean; points?: number; windowDays?: number;
}
export function diskHistoryChip(f: DiskHistoryFc, source?: string, horizonDays = 30, lang: Lang = currentLang()): { text: string; tone: 'b-err' | 'b-warn' | 'b-gray'; badge: boolean; title: string } {
  const base = tf('ui.g.linearTrendOfTheLast', lang, { d: f.windowDays || 7, p: f.points ?? 0, s: source ?? t('ui.g.persistentDiskSeries', lang) });
  if (f.status === 'at_limit') return { text: t('ui.g.fullTrendAtTheCeiling', lang), tone: 'b-err', badge: true, title: base };
  if (f.status !== 'ok') {
    return { text: tf('ui.g.none', lang, { r: f.reason || t('ui.g.noForecastCouldBeBuilt', lang) }), tone: 'b-gray', badge: false,
      title: tf('ui.g.theForecastIsShownOnly', lang, { a: base, b: horizonDays }) };
  }
  const tone = f.days < 2 ? 'b-err' : f.days < 7 ? 'b-warn' : 'b-gray';
  const r2 = f.r2 !== undefined ? ` · R² ${f.r2.toFixed(2)}` : '';
  const range = f.loDays !== undefined && f.loDays > 0
    ? tf('ui.g.range', lang, { a: fmtEtaDays(f.loDays, lang), b: f.hiOpen ? t('ui.g.noUpperBound', lang) : fmtEtaDays(f.hiDays ?? f.days, lang) }) : '';
  const text = f.wide ? `⏳ ${fmtEtaDays(f.loDays ?? f.days, lang)}+` : `⏳ ≈ ${fmtEtaDays(f.days, lang)}`;
  return { text: text + r2, tone, badge: true, title: base + range };
}

// clusterCapacityChip — v0.10.912: Clusters KPI kartı; disk rozetiyle aynı dil.
export function clusterCapacityChip(f: {
  status: string; days?: number; loDays?: number; hiDays?: number; hiOpen?: boolean; wide?: boolean;
  r2?: number; points: number; stepMin?: number; windowDays: number; reason?: string;
} | undefined, lang: Lang = currentLang()) {
  if (!f) return null;
  const step = f.stepMin ? tf('ui.g.minStep', lang, { m: f.stepMin }) : '';
  return diskHistoryChip({ ...f, days: f.days ?? 0, critical: (f.days ?? 0) < 2 }, tf('ui.g.thanosClusterTotalCapacityAllocatable', lang, { s: step }), 30, lang);
}

// evaluatorQuietLabel — rozetin sayısı değerlendiricinin son tikinden
// gelir; değerlendirici susarsa satır (ve rozet) donar. Kalp atışı
// (/api/problems/evaluator, v0.9.550) ok değilse rozet soluklaşır ve bu
// ek yazılır. 'unknown' = ölçemedik; asla "iyi" sayılmaz.
export function evaluatorQuietLabel(h: { status: string; ageSec: number } | undefined, lang: Lang = currentLang()): string {
  if (!h || h.status === 'ok') return '';
  if (h.status === 'stale') {
    const min = h.ageSec >= 0 ? Math.round(h.ageSec / 60) : 0;
    return min > 0 ? tf('ui.g.evaluatorSilentForMin', lang, { a: min }) : t('ui.g.evaluatorSilent', lang);
  }
  if (h.status === 'failing') return t('ui.g.evaluatorReportsErrors', lang);
  return t('ui.g.evaluatorStateUnknown', lang);
}

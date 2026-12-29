// units — v0.10.506 (dış skill denetimi D9): dashboard panellerinin birim
// alanı serbest metindi ve karo (formatStatValue) ile eksen (DashChart →
// fmtSmart) iki ayrı yoldan okuyordu: "msec" yazan operatörün karosu çıplak
// sayı basıyor, "percent" ekseni yüzde bilmiyordu. Tek sözlük: fmtSmart'ın
// tanıdığı kanonik yazımlar + sık takma adlar; bilinmeyen değer OLDUĞU GİBİ
// kalır (kayıtlı dashboard'lardaki özel ek — "req/dk" gibi — kaybolmaz,
// fmtSmart onu düz ek olarak basar).

import { currentLang, t } from '@/lib/i18n';

/** Etiket okunduğu anda arayüz dilinde çözülür. */
const unit = (value: string, labelKey: string): { value: string; readonly label: string } =>
  ({ value, get label() { return t(labelKey, currentLang()); } });

export const PANEL_UNITS: ReadonlyArray<{ value: string; readonly label: string }> = [
  unit('', 'ui.g.none4'),
  unit('ms', 'ui.g.msMilliseconds'),
  unit('s', 'ui.g.sSeconds'),
  unit('%', 'ui.g.percent'),
  { value: 'bytes', label: 'bytes (B/KiB/MiB…)' },
  unit('rps', 'ui.g.rpsRequestsS'),
];

const ALIASES: Record<string, string> = {
  ms: 'ms', msec: 'ms', millis: 'ms', millisecond: 'ms', milliseconds: 'ms', milisaniye: 'ms',
  s: 's', sec: 's', secs: 's', second: 's', seconds: 's', saniye: 's',
  '%': '%', pct: '%', percent: '%', yüzde: '%', yuzde: '%',
  b: 'bytes', byte: 'bytes', bytes: 'bytes', bayt: 'bytes',
  rps: 'rps', 'req/s': 'rps', 'r/s': 'rps', 'requests/s': 'rps', 'istek/sn': 'rps',
};

// normalizeUnit — SAF: kanonik yazım ya da (bilinmeyen) kırpılmış ham değer.
export function normalizeUnit(raw: string | undefined | null): string {
  const t = (raw ?? '').trim();
  if (!t) return '';
  return ALIASES[t.toLowerCase()] ?? t;
}

// isKnownUnit — seçici listede var mı (özel değer → "diğer" metin kutusu).
export function isKnownUnit(u: string): boolean {
  return PANEL_UNITS.some(p => p.value === u);
}

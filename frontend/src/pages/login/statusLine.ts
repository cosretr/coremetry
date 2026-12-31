// statusLine — v0.10.1994 (operatör: "login sayfasında silüet yazı vardı; orada izlenen servis sayısı,
// ClickHouse toplam sıkıştırılmamış terabayt bilgisi ve All operational yazabilir"). SAF: sol alt satır.
// Parça yoksa atlanır; hiçbiri yoksa null (satır çizilmez).
import type { LoginSummary } from '@/lib/types';
import { uiT, currentLang } from '@/lib/i18n';
import { fixed } from '@/lib/format/number';

/** Ondalık (SI) birim: 12.4 TB, 980 GB — operatörün "terabayt"ı. */
export function fmtStorage(bytes: number): string {
  const units: [number, string][] = [[1e15, 'PB'], [1e12, 'TB'], [1e9, 'GB'], [1e6, 'MB']];
  for (const [d, u] of units) {
    if (bytes >= d) {
      const v = bytes / d;
      return `${fixed(v, v < 10 ? 1 : 0, currentLang())} ${u}`;
    }
  }
  return `${Math.round(bytes / 1e3)} KB`;
}

/** Büyük sayı, birimi yazıyla: 70 milyar, 4,2 milyar, 340 milyon (operatör 2026-12-31). */
export function fmtLong(n: number): string {
  // Yuvarlama bir üst birime taşarsa (999,9 milyon) o birim yazılır.
  const units: [number, string][] = [[1e12, 'ui.m.numTrillion'], [1e9, 'ui.m.numBillion'], [1e6, 'ui.m.numMillion']];
  for (const [d, k] of units) {
    if (n >= d * 0.9995) {
      const v = n / d;
      return uiT(k, { a: fixed(v, v < 9.95 ? 1 : 0, currentLang()) });
    }
  }
  return int(n);
}
const int = (n: number) => n.toLocaleString(currentLang() === 'tr' ? 'tr-TR' : 'en-US');

export function loginStatusLine(s: LoginSummary | undefined | null, topoServices: number): string | null {
  const parts: string[] = [];
  const n = s?.services_monitored ?? topoServices;
  if (n > 0) parts.push(uiT('ui.m.loginServices', { a: int(n) }));
  const h = s?.components?.hosts_monitored;
  if (h && h > 0) parts.push(uiT('ui.m.loginHosts', { a: int(h) }));
  // v0.10.2152 (operatör: "sol altta total span sayısı da yazsın servisler ile birlikte").
  // v0.10.2165 (operatör, 2026-11-14: "bugünkü span mı kalsın, saklama süresinin toplamı mı" → "toplamı") —
  // saklanan toplam span (`components.spans_stored`, Sistem sayfasıyla aynı sayı). Alan yoksa parça ATLANIR;
  // bugünkü sayıya geri düşülmez (iki farklı anlam aynı yerde görünmesin). Sağdaki KPI `spans_today` olarak kalır.
  const sp = s?.components?.spans_stored;
  if (sp && sp > 0) parts.push(uiT('ui.m.loginSpans', { a: fmtLong(sp) }));
  const b = s?.components?.clickhouse_uncompressed_bytes;
  if (b && b > 0) parts.push(uiT('ui.m.loginStorage', { a: fmtStorage(b) }));
  const st = s?.components?.state;
  if (st === 'ok') parts.push(uiT('ui.m.loginAllOk'));
  else if (st) parts.push(uiT('ui.m.loginDegraded'));
  return parts.length ? parts.join(' · ') : null;
}

/**
 * notifyKinds — kanal başına olay türü süzgeci (v0.10.747; operatör:
 * "anomali, incident ve problems ayrı ayrı gelsin").
 *
 * Gramer Inbox'ın `InboxKind` gramerinin aynısı (problem | anomaly |
 * incident) — sunucu chstore.NotifyKindsAll ile birebir. Boş liste =
 * süzgeç yok (mevcut kanallar aynen). "incident" seçeneği v0.10.748 ile
 * (incident açılış/çözüm bildirimi üreticisi) açıldı.
 */
import type { NotifyKind } from './types';
import { currentLang, t } from '@/lib/i18n';

export interface NotifyKindOption {
  value: NotifyKind;
  readonly label: string;
  readonly hint: string;
}

/** Metin okunduğu anda arayüz dilinde çözülür. */
const kindOption = (value: NotifyKind, labelKey: string, hintKey: string): NotifyKindOption =>
  ({ value, get label() { return t(labelKey, currentLang()); }, get hint() { return t(hintKey, currentLang()); } });

/** UI'daki seçenekler, sırayla. */
export const NOTIFY_KIND_OPTIONS: NotifyKindOption[] = [
  kindOption('problem', 'search.type.problem', 'ui.g.operatorRulesAlertRuleBuiltin'),
  kindOption('anomaly', 'anomalyWindow.anomaly', 'ui.g.anomalyEngineMetricAnomalyService'),
  kindOption('incident', 'inbox.bd.fam.incident', 'ui.g.incidentOpenedAndResolvedAutomatic'),
  // v0.10.782 — OPT-IN: boş süzgeç bu türü KAPSAMAZ (8.5K gruplu kurulumda sel olurdu); kanal açıkça seçer.
  kindOption('exception', 'ui.g.exceptionHTTPError', 'ui.g.newExceptionAndHTTPError'),
];

/** v0.10.1828 — seçicide görünen türler: Incidents emekliyken `incident`
 *  seçeneği yok (incident bildirimi üretilmez). Kayıtlı değer KORUNUR:
 *  normalizeKinds/toggleKind KNOWN'u kullanır, sunucu da kabul eder. */
export function notifyKindOptionsFor(incidentsOn: boolean): NotifyKindOption[] {
  return incidentsOn ? NOTIFY_KIND_OPTIONS : NOTIFY_KIND_OPTIONS.filter(o => o.value !== 'incident');
}

const KNOWN: NotifyKind[] = ['problem', 'anomaly', 'incident', 'exception'];
const LABEL: Record<NotifyKind, string> = { problem: 'Problem', anomaly: 'Anomali', incident: 'Incident', exception: 'Exception' };

export function isNotifyKind(v: string): v is NotifyKind {
  return (KNOWN as string[]).includes(v);
}

/** Kırp + küçült + tekrar at + bilinmeyeni DÜŞÜR (sunucu reddeder; UI eski bir değeri sessizce taşımasın). Sıra korunur. */
export function normalizeKinds(input: readonly string[] | undefined | null): NotifyKind[] {
  const out: NotifyKind[] = [];
  for (const raw of input ?? []) {
    const k = String(raw).trim().toLowerCase();
    if (!isNotifyKind(k) || out.includes(k)) continue;
    out.push(k);
  }
  return out;
}

/** Onay kutusu: varsa çıkar, yoksa ekle; sıra KNOWN sırasına oturur (JSON diff'i kararlı). */
export function toggleKind(current: readonly NotifyKind[], k: NotifyKind): NotifyKind[] {
  const set = new Set(current);
  if (set.has(k)) set.delete(k); else set.add(k);
  return KNOWN.filter(x => set.has(x));
}

/** Tablo hücresi: boş → "Hepsi"; dolu → etiketler " · " ile. */
export function kindsSummary(kinds: readonly string[] | undefined | null): string {
  const ks = normalizeKinds(kinds);
  if (ks.length === 0) return 'Hepsi';
  return ks.map(k => LABEL[k]).join(' · ');
}

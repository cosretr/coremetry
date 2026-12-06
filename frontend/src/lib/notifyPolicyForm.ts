// notifyPolicyForm — v0.10.1533 (Problem standardı R5). Bildirim politikası
// ekranının SAF yardımcıları: enforce'a geçiş kapısının metni (D8: 7 günlük
// gölge + "Gerçek problem" işaretleri ve onaylı vakalarda %100 recall), tutma
// kodlarının Türkçe adları ve özet saatlerinin doğrulaması.
import type { NotifyReplayBurnDefault, NotifyReplayOpenHold, NotifyReplayReport } from './types';
import { percent } from './format/percent';

/** Tutma kodu → okunur ad (Go chstore NotifyHold*; gate:Gx dahil). */
export function holdLabel(code: string): string {
  const fixed: Record<string, string> = {
    'p3:digest': 'P3 → özet', 'p3:off': 'P3 kapalı', hidden: 'kalıcı gizli', noise: '“problem değil” (süreli)',
    dedupe: 'tekrar penceresi', quiet_hours: 'sessiz saat', 'impact:error': 'etki tabanı (hata)',
    'impact:latency': 'etki tabanı (gecikme)', 'impact:traffic': 'etki tabanı (trafik)', 'gate:low': 'düşük güven',
  };
  if (fixed[code]) return fixed[code];
  const g = /^gate:(G\d)$/.exec(code);
  if (g) return `düşük güven (${g[1]})`;
  return code;
}

/** D8 kapısı: enforce'a geçiş için replay recall'u temiz mi + uyarı metni. */
export function enforceReadiness(r: NotifyReplayReport | null | undefined): { ok: boolean; text: string } {
  if (!r) return { ok: false, text: 'Replay sonucu yok — önce 14 günlük replay’i çalıştırın.' };
  const { checked, held, pass } = r.recall;
  if (checked === 0) {
    return { ok: false, text: 'Recall ölçülemedi: son günlerde “Gerçek problem” işareti ya da onaylı vaka yok. Enforce’a geçmeden önce birkaç gerçek olayı işaretleyin (D8).' };
  }
  if (!pass) {
    return { ok: false, text: `Recall %${Math.round(((checked - held) / checked) * 100)} — ${held} gerçek olay yeni bar tarafından TUTULURDU. Enforce önerilmez (D8: %100).` };
  }
  return { ok: true, text: `Recall %100 — ${checked} gerçek olayın hepsi yeni barla da bildirilirdi.` };
}

/** "HH:MM" listesini ayrıştır + doğrula (en çok 6, tekrar yok, sıralı). */
export function parseDigestTimes(raw: string): { times: string[]; error?: string } {
  const parts = raw.split(/[,\s]+/).map(s => s.trim()).filter(Boolean);
  const bad = parts.find(p => !/^([01]\d|2[0-3]):[0-5]\d$/.test(p));
  if (bad) return { times: [], error: `“${bad}” SS:DD biçiminde değil` };
  const uniq = [...new Set(parts)].sort();
  if (uniq.length > 6) return { times: [], error: 'En çok 6 özet saati' };
  return { times: uniq };
}

/** Aile başına "önce → sonra" azalma yüzdesi (gönderilen açılış başına). */
export function reductionPct(before: number, after: number): number | null {
  if (before <= 0) return null;
  return Math.round(((before - after) / before) * 100);
}

/** v0.10.2540 — soru kanalı linki (Go chstore.ValidateQuestionChannelURL aynası):
 *  boş geçer; aksi halde http(s) şemalı mutlak URL, ≤ 512 karakter, boşluk ve
 *  <>"`{}|\^ yok. Sunucu yine doğrular; bu yalnız anında ipucu. */
export function questionUrlError(raw: string): string | undefined {
  const s = raw.trim();
  if (!s) return undefined;
  if (s.length > 512) return 'En çok 512 karakter';
  const ctrl = [...s].some(c => c.charCodeAt(0) < 0x20 || c.charCodeAt(0) === 0x7f);
  if (ctrl || /[\s<>"`{}|\\^]/.test(s)) return 'Geçersiz karakter';
  if (!/^https?:\/\/[^/?#]+/i.test(s)) return 'http:// ya da https:// ile başlayan tam adres olmalı';
  return undefined;
}

/** Açılış bekletmesi replay özeti: "Açılış bekletmesi: son N günde … N açılış düşerdi · P2 a · P3 b · P1 muaf k · sonra yeniden açılan r · yükselen e · gerçek işaretli g". */
export function openHoldSummary(oh: NotifyReplayOpenHold | null | undefined, days: number): string {
  if (!oh) return '';
  if (!oh.holdSec) return 'Açılış bekletmesi süresi 0 — ölçülmedi.';
  const prios = Object.entries(oh.byPriority ?? {}).sort((a, b) => a[0].localeCompare(b[0])).map(([p, n]) => `${p} ${n}`);
  const parts = [
    `Açılış bekletmesi: son ${days} günde ${oh.holdSec} sn bekletme ${oh.eligible} açılıştan ${oh.wouldDrop} bildirimi düşürürdü`,
    ...(prios.length ? [prios.join(' · ')] : []),
    `P1 muaf (bekletmede kapandı, yine gider) ${oh.p1Exempt}`,
    `sonra 24 sa içinde yeniden açılan ${oh.reopened}`,
    `yükselen ${oh.escalated}`,
    `“Gerçek problem” / onaylı vaka ${oh.real}`,
  ];
  return parts.join(' · ');
}

/** v0.10.2579 — varsayılan SLO burn gölgesinin tek satırlık özeti. Kaynak
 *  her zaman "varsayılan" yazılır (açık SLO'lu servisler sayılmaz). */
export function burnDefaultSummary(b: NotifyReplayBurnDefault | null | undefined, days: number): string {
  if (!b) return '';
  const target = `${b.sloSource} SLO ${percent(b.availabilityTarget, 'tr', { from: 'ratio' })} / ${b.windowDays} gün`;
  if (!b.evaluated) return `Burn ölçütü (${target}): hesaplanamadı${b.error ? ` — ${b.error}` : ''}.`;
  const prios = Object.entries(b.fewerByPriority ?? {}).sort((x, y) => x[0].localeCompare(y[0])).map(([p, n]) => `${p} ${n}`);
  const parts = [
    `Burn ölçütü (${target}, gölge): son ${days} günde SLO’suz ${b.servicesMeasured} serviste ${b.episodes} ihlal bölümü`,
    `tetikleyici olsaydı +${b.extra} bildirim (bugün gitmeyen bölüm)`,
    `kapı olsaydı −${b.fewer} / ${b.sentMeasured} bildirim${prios.length ? ` (${prios.join(' · ')})` : ''}`,
    `ölçülemeyen ${b.sentUnmeasured}`,
    `kendi SLO’su olan ${b.servicesExplicit} servis dışarıda`,
    ...(b.truncated ? ['okuma tavana dayandı'] : []),
  ];
  return parts.join(' · ');
}

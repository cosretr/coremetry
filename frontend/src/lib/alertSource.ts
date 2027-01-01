import type { AlertSourceInfo } from '@/lib/types';
import { currentLang, t, type Lang } from '@/lib/i18n';

// alertSource.ts — v0.10.1489: kural önizlemesi / taban önerisinin SAF
// yardımcıları. Kaynak rozeti metni değerlendiricinin kanıt satırıyla aynı
// anlamı taşır (Problem açıklaması: "kaynak: VictoriaMetrics (örneklenmemiş)"
// ya da "kaynak: span (örneklenmiş) — VM kullanılmadı: <neden>").

// alertSourceLabel — rozetin kısa metni.
export function alertSourceLabel(s: AlertSourceInfo, lang: Lang = currentLang()): string {
  if (s.vm) return t('ui.g.sourceVictoriaMetricsUnsampled', lang) + (s.family ? ` · ${s.family}` : '');
  return t('ui.g.sourceSpanSampled', lang);
}

// VM_NOT_CONFIGURED_REASON — Go anomaly.redReasonNotConfigured ile aynı metin.
export const VM_NOT_CONFIGURED_REASON = 'VictoriaMetrics yapılandırılmamış';

// alertSourceReason — rozetin yanında yazan gerekçe (operatör 2026-10-24): VM
// HİÇ yapılandırılmamışsa gürültü → null; VM yapılandırılmış ama kullanılamamışsa
// (okunamadı, seri yok, aile yok …) gerekçe görünür. Sunucu da bu gerekçeyi
// boşaltır (AlertSource.ShownReason); burası savunma katmanı.
export function alertSourceReason(s: AlertSourceInfo): string | null {
  if (s.vm || !s.reason || s.reason === VM_NOT_CONFIGURED_REASON) return null;
  return s.reason;
}

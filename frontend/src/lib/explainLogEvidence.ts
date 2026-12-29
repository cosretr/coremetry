// explainLogEvidence — v0.10.1742 (operatör onayı): trace açıklamasının Kanıt
// satırındaki log parçası. Sunucu traceLogEvidenceTR ile AYNI metin
// (internal/api/explain_trace_log_outcome.go); okunamama "log yok" değildir.
import type { TraceLogOutcome } from './types';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';

const REASON_KEY: Record<string, string> = { timeout: 'ai.tn.logs.reason.timeout', nostore: 'ui.g.noLogStore' };

export function traceLogEvidence(o: TraceLogOutcome | undefined, lang: Lang = currentLang()): string {
  if (!o) return '';
  switch (o.state) {
    case 'rows': {
      if ((o.rows ?? 0) <= 0) return '';
      // v0.10.2456 — requestId ek araması satır kattıysa kaynağı görünür.
      const via = o.via === 'request_id' && (o.reqIdRows ?? 0) > 0 ? tf('ui.g.byRequestId', lang, { n: o.reqIdRows ?? 0 }) : '';
      return tf('ui.g.logLines', lang, { a: o.rows ?? 0, b: via });
    }
    case 'none': return t('ui.g.noLogs', lang);
    case 'failed': return tf('ui.g.logsCouldNotBeRead', lang, { r: t(REASON_KEY[o.reason ?? ''] ?? 'entityD.err', lang) });
    default: return '';
  }
}

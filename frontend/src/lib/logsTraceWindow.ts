import type { TimeRange } from './types';
import { timeRangeToNs } from './utils';

// logsUseTimeRange — v0.10.690 (operatör, prod: kiosk'ta trace logları var,
// Logs sayfasında "log backend yavaş"). Logs sayfası traceId seçiliyken
// pencereyi hiç göndermiyordu (tüm saklama süresi; yapıştırılan eski trace
// için doğru, ama ES'te 3 sn pivot bütçesini aşıyor). Kural:
//   - traceId yok → sayfanın aralığı (eskisi gibi);
//   - traceId + MUTLAK (custom) aralık → gönderilir: trace/kiosk derin bağlantısı
//     span'lere çapalı pencereyi zaten taşıyor (logsRangeParam), sorgu sınırlı;
//   - traceId + GÖRELİ aralık → from/to gönderilmez: sunucu trace'in kendi
//     penceresini trace_summary_5m'den çözer (/api/logs/search v0.10.690);
//     bulamazsa (örneklenmiş trace) göreli aralık uygulanır (logsRequestWindow).
export function logsUseTimeRange(traceId: string, range: TimeRange): boolean {
  if (!traceId) return true;
  return range.preset === 'custom' && !!range.fromMs && !!range.toMs;
}

export interface LogsRequestWindow {
  from?: number;
  to?: number;
  fallbackFrom?: number;
  fallbackTo?: number;
}

// logsRequestWindow — karar 11 (docs/logs/log-search-v2-audit.md §4): istek
// penceresi (ns). traceId + göreli aralıkta sayfanın aralığı from/to yerine
// fallbackFrom/fallbackTo olarak gider; sunucu onu yalnız trace'in penceresi
// çözülemezse uygular — ES araması zaman süzgeçsiz (tüm saklama) gitmez.
// timeRangeToNs çağırır: yalnız useMemo içinden (v0.5.184).
export function logsRequestWindow(traceId: string, range: TimeRange): LogsRequestWindow {
  const w = timeRangeToNs(range);
  if (logsUseTimeRange(traceId, range)) return { from: w.from, to: w.to };
  return { fallbackFrom: w.from, fallbackTo: w.to };
}

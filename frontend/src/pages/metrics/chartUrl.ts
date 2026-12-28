// pages/metrics/chartUrl — grafiğin kıyas ve ayar parametreleri. Sorgu modeli
// (`?mx=`) dışında: panoya giden panelin sorgusunu değiştirmezler.
import { boolParam, type ParamSpec } from '@/lib/urlParams';
import { parseCompareParam } from '@/lib/chart/compareParam';
import type { MxCompare } from '@/lib/metricsExplorer/compare';

export interface ChartUrl {
  compare: MxCompare;
  mlog: boolean;
  /** Eşik çizgisi, metriğin kendi biriminde. */
  mthr: number | null;
  mdep: boolean;
}

export const CHART_URL: ParamSpec<ChartUrl> = {
  compare: {
    decode: raw => { const m = parseCompareParam(raw); return m === '24h' || m === '7d' ? m : 'off'; },
    encode: v => (v === 'off' ? '' : v),
  },
  mlog: boolParam(false),
  mthr: {
    decode: raw => { const n = Number(raw); return raw?.trim() && Number.isFinite(n) ? n : null; },
    encode: v => (v === null || !Number.isFinite(v) ? '' : String(v)),
  },
  mdep: boolParam(false),
};

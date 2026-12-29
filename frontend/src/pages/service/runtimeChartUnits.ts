// runtimeChartUnits — Runtime kartlarının ortak tipleri ve birim eşlemesi.
import type { PodPoint } from './runtimePodReduce';

/** Pod'a bağlı olmayan çizgi (sınır, tavan, servis ortalaması …). `ceiling`: değer buna
 *  dayanınca kırmızı yazılır. `band`: alt / üst bant kenarı. */
export interface RuntimeExtraLine { label: string; points: PodPoint[]; color?: string; dashed?: boolean; ceiling?: boolean; band?: 'lo' | 'hi' }
/** Sağ eksen bindirmesi (ör. servis p99'u) — kendi birimi, kesikli. */
export interface RuntimeRightLine { label: string; unit: string; points: PodPoint[] }

/** Kart başlığındaki birim yazımı → CorePanel (Grafana) birim kimliği. */
export function runtimeUnitId(unit: string | undefined): string | undefined {
  switch ((unit ?? '').trim()) {
    case 'MB': return 'mbytes';
    case 'ms': return 'ms';
    case '%': return 'percent';
    case '/min': return 'cpm';
    case '/s': return 'cps';
    case 'MB/s': return 'MiBs';
    case '': return 'short';
    default: return undefined;
  }
}

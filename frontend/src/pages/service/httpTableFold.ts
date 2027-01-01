// httpTableFold — HTTP/GRPC sekmesinin uç ve downstream tabloları: ilk 10 satır + sapan her satır.
// "Sapan" iki ölçütün birleşimi: listenin ortancasına göre (lib/normalFold) ve hücrenin kendi
// eşiğine göre (uyarı / hata rengi alan satır hiçbir zaman katlanmaz). SAF.
import { foldNormalRows } from '@/lib/normalFold';
import { errorRatioTone, latencyTone } from '@/lib/httpMetrics';

export const HTTP_ROWS = 10;
type Row = Record<string, string | number | null>;

export function foldHttpRows(rows: Row[], prefix: 't' | 'dt'): Row[] {
  const num = (k: string) => (r: Row) => { const v = r[prefix + k]; return typeof v === 'number' ? v : null; };
  const keep = new Set(foldNormalRows(rows, ['P95', 'P99', 'Err5', 'Err4'].map(num), HTTP_ROWS).shown);
  const off = (t: string | undefined) => t === 'warn' || t === 'err';
  return rows.filter(r => keep.has(r) || ['P95', 'P99'].some(k => off(latencyTone(r[prefix + k])))
    || ['Err5', 'Err4'].some(k => off(errorRatioTone(r[prefix + k]))));
}

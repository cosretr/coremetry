import { HTTP_SERIES_TOKENS } from '@/lib/httpMetrics';

// RED kartlarının ortak çizim kuralları (2026-12-21, operatör: "endpoint,
// database … chartları service overview'daki chartlarla benzer olsun").
// Endpoint, database, external ve yeni görünümün RED şeridi buradan okur.

/** Çizim yüksekliği — Service Overview'ın ölçüsü. */
export const RED_CHART_HEIGHT = 200;

/**
 * Sabit seri rengi (CSS token adı → `var(...)`); bilinmeyen ad → undefined
 * (panelin kendi paleti). Paletin ada göre seçtiği renk Çağrı/s'i hata gibi
 * kırmızı, Avg ile P50'yi ayırt edilemez çizebiliyordu. Yüzdelikler HTTP
 * Metrics sekmesiyle aynı tablodan (p50 / p95 / p99).
 */
const RED_TOKENS: Readonly<Record<string, string>> = {
  calls: '--series-1', avg: '--info', 'ort.': '--info',
  p50: HTTP_SERIES_TOKENS.p50, p95: HTTP_SERIES_TOKENS.p95, p99: HTTP_SERIES_TOKENS.p99,
};

export function redSeriesColor(name: string | undefined): string | undefined {
  // "En yüksek 5 dk p99" p99'un rengini taşır.
  const token = RED_TOKENS[(name ?? '').toLowerCase().replace(/ ms$/, '').replace(/^.* p99$/, 'p99')];
  return token ? `var(${token})` : undefined;
}

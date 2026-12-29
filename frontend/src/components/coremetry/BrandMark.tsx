// BrandMark — sade kabukta marka: klasikteki "Coremetry" yazısı (Wordmark, kırmızı + metin rengi) aynen,
// yanında OpenTelemetry işareti tek renk: açık zeminde siyah, koyu zeminde beyaz (operatör, 2026-12-29).
import { Wordmark } from '@/components/Wordmark';

export function BrandMark({ label = true }: { label?: boolean }) {
  return (
    <span className="brand-mark">
      {/* i18n-exempt: ürün adı */}
      <span className="brand-mark__otel" role="img" aria-label="OpenTelemetry" title="OpenTelemetry" />
      {label && <span className="brand-mark__name"><Wordmark /></span>}
    </span>
  );
}

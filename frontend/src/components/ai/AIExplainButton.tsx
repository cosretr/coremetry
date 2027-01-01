import type { ReactNode } from 'react';
import type { AISubject } from '@/lib/aiSubject';
import { AskCosreButton } from './AskCosreButton';
import { useAiSubject } from './useAiSubject';
import { useCopilotEnabled } from './useCopilotEnabled';

// AIExplainButton — TEK "✨ Explain" affordance'ı (v0.9.477, onaylı
// AI-drawer mockup'ı). Eskiden her yüzey kendi satır-içi açıklama panelini
// gömüyor, cevap butonun ALTINDA açılıyordu: aynı içerik sekiz farklı
// genişlikte, sayfayı iterek. Artık buton yalnız adrese `?ai=<kind>:<id>`
// yazar; CoSRE sohbeti (CopilotChat) onu tek seferlik niyet olarak tüketip
// açıklamayı bir sohbet turu olarak gönderir (v0.10.1400–1407).
//
// Korunanlar:
//   • copilot kapalıysa buton HİÇ görünmez (eski self-hide davranışı),
//   • ilk kullanıma dek hale (v0.9.409, operatör isteği) ve görünüm: AskCosreButton.

export function AIExplainButton({ subject, label, emphasis = 'normal', title, className, onAsk }: {
  subject: AISubject;
  label?: ReactNode;
  /** row = tablo satırı: küçük ve nötr. normal ile strong aynı görünür (operatör, 2027-01-01: her sayfada tek düğme). */
  emphasis?: 'normal' | 'strong' | 'row';
  title?: string;
  className?: string;
  // v0.10.1435 — özne yazılmadan HEMEN önce (panel açıklaması: panelin
  // sorgusunu stageMetricPanelAsk ile bırakır; kodek konum taşır, sorgu değil).
  onAsk?: () => void;
}) {
  const enabled = useCopilotEnabled();
  const [, setAi] = useAiSubject();
  if (enabled !== true) return null;
  // v0.10.1405 — tık HER ZAMAN özneyi yazar: düğme bir çekmeceyi açıp kapatmaz,
  // sohbete bir tur gönderir. Adres replace:true (useAiSubject).
  return (
    <AskCosreButton row={emphasis === 'row'} title={title ?? 'CoSRE sohbetinde açıkla'} className={className}
      onClick={() => { onAsk?.(); setAi(subject); }}>
      {label}
    </AskCosreButton>
  );
}

import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useLocation, useSearchParams } from 'react-router';
import { Button } from '@/components/shadcn/button';
import { STORAGE_KEYS, getRaw, getSessionRaw, setRaw, setSessionRaw } from '@/lib/storage';
import { useCopilotEnabled } from './useCopilotEnabled';
import { useAiSubject } from './useAiSubject';
import { shouldNudgeExplain } from './traceNudge';

// TraceExplainNudge — v0.10.432 (D8); 2026-12-30: FAB üstündeki baloncuk yerine trace
// başlığında "CoSRE'ye sor" düğmesinin yanında tek satır; sayfanın hiçbir yerini örtmez.
// Copilot kapalıyken ve /public/trace'te yok. Karar traceNudge.ts'te. "Evet" → sohbet bu
// trace için, src=nudge ile (sunucu yüzeyi explain-trace:nudge); "Bir daha sorma" → kalıcı
// ret. Gösterildiği an sekme oturumuna "soruldu" yazılır: cevapsız kalırsa bir daha sorulmaz.
export function TraceExplainNudge() {
  const enabled = useCopilotEnabled() === true;
  const { pathname } = useLocation();
  const [searchParams] = useSearchParams();
  const [subject, setAi] = useAiSubject();
  const traceId = pathname === '/trace' ? (searchParams.get('id') ?? '') : '';
  const spanOpen = searchParams.has('span'); // v0.10.445 — span paneli (z-nav) baloncuğun altında kalıyordu
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    const show = enabled && shouldNudgeExplain({
      pathname, traceId, aiOpen: subject !== null, spanOpen,
      declined: getRaw(STORAGE_KEYS.aiTraceNudgeDeclined) === '1',
      askedThisTab: getSessionRaw(STORAGE_KEYS.aiTraceNudgeAsked) === '1',
    });
    if (show) setSessionRaw(STORAGE_KEYS.aiTraceNudgeAsked, '1');
    setVisible(show);
  }, [enabled, pathname, traceId, subject, spanOpen]);

  // Eylem satırı tek satıra sığmıyorsa soru düğmelerin ALTINA iner: düğmelerin yeri değişmez.
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    const row = el?.parentElement;
    if (!visible || !el || !row || typeof ResizeObserver === 'undefined') return;
    const place = () => {
      el.classList.remove('is-below');
      const mid = [...row.children].map(c => (c as HTMLElement).offsetTop + (c as HTMLElement).offsetHeight / 2);
      if (Math.max(...mid) - Math.min(...mid) > 8) el.classList.add('is-below');
    };
    place();
    let w = row.clientWidth;
    const ro = new ResizeObserver(() => { if (row.clientWidth !== w) { w = row.clientWidth; place(); } });
    const mo = new MutationObserver(place); // dış link düğmeleri sonradan gelir
    ro.observe(row);
    mo.observe(row, { childList: true });
    return () => { ro.disconnect(); mo.disconnect(); };
  }, [visible]);

  if (!visible) return null;
  const accept = () => { setVisible(false); setAi({ kind: 'trace', id: traceId }, 'nudge'); };
  const decline = () => { setVisible(false); setRaw(STORAGE_KEYS.aiTraceNudgeDeclined, '1'); };
  return (
    <div ref={ref} className="cm-ai-nudge" role="region" aria-label="CoSRE önerisi">
      <span>Açıklayayım mı?</span>
      <Button variant="link" size="xs" onClick={accept} title="CoSRE bu trace'i açıklasın (explain-trace)">Evet, açıkla</Button>
      <Button variant="ghost" size="xs" onClick={decline} title="Bu sekmede ve sonraki açılışlarda bir daha sorulmaz (tarayıcıda saklanır)">Bir daha sorma</Button>
    </div>
  );
}

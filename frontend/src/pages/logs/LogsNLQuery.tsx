// LogsNLQuery — Log Search Faz 6 dilim 6.6 (audit §7 "Doğal dilden sorgu"; §8
// kabul: "Sorgu gösterilir; kullanıcı Ara'ya basmadan çalışmaz").
// Sorgu çubuğunun altında, açılıp kapanan TEK satır (yüzen / yapışkan değil):
// cümle → POST /api/copilot/logs-nl-query → üretilen KQL + seviye + aralık
// önerisi GÖSTERİLİR. "Sorgu kutusuna koy" yalnız TASLAĞI değiştirir; arama
// kullanıcı Search / Enter'a basınca gider. Uç sorgu çalıştırmaz (ES isteği
// yok); alan adları sayfanın zaten yüklediği listeden.
import { apiErrorText } from '@/lib/apiErrorText';
import { useEffect, useRef, useState } from 'react';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { Toggle } from '@/components/shadcn/toggle';
import { Spinner } from '@/components/Spinner';
import { IconSparkles } from '@/components/icons';
import { useCopilotEnabled } from '@/components/ai/useCopilotEnabled';
import { api } from '@/lib/api';
import { nlSeverityLabel } from '@/lib/logsNLQuery';
import type { LogsNLQueryResponse } from '@/lib/types';
import { t, tf, useLang } from '@/lib/i18n';

export function LogsNLToggle({ open, onOpenChange }: { open: boolean; onOpenChange(v: boolean): void }) {
  const lang = useLang();
  const enabled = useCopilotEnabled();
  if (enabled !== true) return null;
  return (
    <Toggle variant="outline" size="sm" pressed={open} onPressedChange={onOpenChange} className="px-3"
      data-testid="logs-nl-toggle" title={t('logs.x.nl.title', lang)}>
      <IconSparkles /> {t('logs.x.nl.toggle', lang)}
    </Toggle>
  );
}

export interface LogsNLQueryRowProps {
  fields: readonly string[];
  /** Önerilen sorguyu (ve seviye tabanını) TASLAĞA koyar; çalıştırmaz. */
  onUse(query: string, severityMin: number): void;
  onClose(): void;
}

type St = { status: 'idle' } | { status: 'loading' } | { status: 'error'; message: string } | { status: 'done'; res: LogsNLQueryResponse };

export function LogsNLQueryRow({ fields, onUse, onClose }: LogsNLQueryRowProps) {
  const lang = useLang();
  const [text, setText] = useState('');
  const [st, setSt] = useState<St>({ status: 'idle' });
  const [used, setUsed] = useState(false);
  const ctl = useRef<AbortController | null>(null);
  useEffect(() => () => ctl.current?.abort(), []);
  const run = () => {
    const prompt = text.trim();
    if (!prompt) return;
    ctl.current?.abort();
    const ac = new AbortController();
    ctl.current = ac;
    setSt({ status: 'loading' });
    setUsed(false);
    api.logsNLQuery(prompt, fields.slice(0, 80), ac.signal)
      .then(res => { if (!ac.signal.aborted) setSt({ status: 'done', res }); })
      .catch((e: unknown) => {
        if (!ac.signal.aborted) setSt({ status: 'error', message: apiErrorText(e, 'CoSRE cevap veremedi.') });
      });
  };
  const res = st.status === 'done' ? st.res : null;
  const sev = res ? nlSeverityLabel(res.severityMin) : '';
  return (
    <section aria-label={t('logs.x.nl.aria', lang)} className="grid gap-2 rounded-md border bg-(--bg2) px-3 py-2.5" data-testid="logs-nl-row">
      <div className="flex flex-wrap items-center gap-2">
        <Input className="h-8 min-w-[18rem] flex-1 bg-field dark:bg-field" value={text} onChange={e => setText(e.target.value)} maxLength={1024}
          aria-label={t('logs.x.nl.what', lang)} placeholder={t('logs.x.nl.ph', lang)}
          onKeyDown={e => { if (e.key === 'Enter') { e.preventDefault(); run(); } }} />
        <Button variant="secondary" size="sm" onClick={run} disabled={!text.trim() || st.status === 'loading'}>{t('logs.x.nl.suggest', lang)}</Button>
        <Button variant="ghost" size="sm" onClick={onClose}>{t('logs.x.nl.close', lang)}</Button>
      </div>
      {st.status === 'loading' && <Spinner label={t('logs.x.nl.writing', lang)} />}
      {st.status === 'error' && <p className="m-0 text-[length:var(--fs-xs)] text-status-critical" role="alert">{st.message}</p>}
      {res && (
        <div className="grid gap-1.5" data-testid="logs-nl-result">
          {res.query && <code className="block rounded-sm border bg-(--bg1) px-2 py-1 font-mono text-[length:var(--fs-xs)] break-all">{res.query}</code>}
          <p className="m-0 text-[length:var(--fs-xs)] text-(--text2)">
            {[res.explain, sev && tf('logs.x.nl.sev', lang, { sev }), res.range && tf('logs.x.nl.range', lang, { range: res.range })].filter(Boolean).join(' · ')}
          </p>
          {!res.valid && <p className="m-0 text-[length:var(--fs-xs)] text-status-warn" role="status">{res.error || t('logs.x.nl.unusable', lang)}</p>}
          {res.valid && (
            <div className="flex flex-wrap items-center gap-2">
              <Button variant="outline" size="sm" onClick={() => { onUse(res.query, res.severityMin); setUsed(true); }}>{t('logs.x.nl.use', lang)}</Button>
              <span className="text-[length:var(--fs-xs)] text-(--text3)" role="status">
                {used ? t('logs.x.nl.used', lang) : t('logs.x.nl.notRun', lang)}
              </span>
            </div>
          )}
        </div>
      )}
    </section>
  );
}

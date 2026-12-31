// coremetry/logs/LogsExplainControl — 2026-12-19 (AI girişleri denetimi S16,
// onaylı mockup docs/frontend/mockups/logs-ai-explain.html). Dört log AI
// girişinin (Logs "Bu logları açıkla", Desenler "Desenleri anlat", Servis →
// Logs "Log özeti", içgörü kartının "Sohbette sor"u) yerine TEK denetim:
// "✨ Logları açıkla ▾" → kapsam seçimi (uygun olmayan soluk) + giden bağlam
// çipleri (gitmeyen süzgeç üstü çizili + not) → CoSRE sohbet turu
// (emitExplainTurn; cevap ayrı panel değil). Kural ve yük lib/logsExplainScope.
// İstek YALNIZ "Sohbette açıkla" tıkıyla (sayfa açılışına ES işi eklenmez).
import { useState } from 'react';
import { Button } from '@/components/shadcn/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/coremetry/overlay';
import { IconSparkles } from '@/components/icons';
import { useCopilotEnabled } from '@/components/ai/useCopilotEnabled';
import { emitExplainTurn } from '@/components/ai/aiEvents';
import { t, useLang } from '@/lib/i18n';
import {
  defaultLogsScope, hasPatternFocus, LOGS_EXPLAIN_SCOPES, logsExplainChips, logsExplainIntent, logsScopeAvailable, logsScopeLabel,
  type LogsExplainContext, type LogsExplainSurface,
} from '@/lib/logsExplainScope';
import type { LogsExplainScope } from '@/lib/types';

// Çip görünümü mockup'tan (.chip / .chip.off): token renkleri, yeni CSS kuralı yok.
const CHIP = 'inline-flex items-center whitespace-nowrap rounded-full border bg-[var(--bg2)] px-2 text-xs text-[var(--text2)]';

const HINT: Record<LogsExplainScope, string> = {
  rows: 'logs.ai.scope.rowsHint', pattern: 'logs.ai.scope.patternHint',
  query: 'logs.ai.scope.queryHint', service: 'logs.ai.scope.serviceHint',
};
const OFF: Partial<Record<LogsExplainScope, string>> = {
  rows: 'logs.ai.scope.rowsOff', pattern: 'logs.ai.scope.patternOff', service: 'logs.ai.scope.serviceOff',
};

export function LogsExplainControl({ ctx, surface, scopes = LOGS_EXPLAIN_SCOPES, disabled, slim }: {
  ctx: LogsExplainContext;
  surface: LogsExplainSurface;
  /** sunulan kapsamlar (servis sekmesi: sorgu + servis — mockup) */
  scopes?: readonly LogsExplainScope[];
  disabled?: boolean;
  /** /logs tablo araçları: dar ekranda yalnız "Açıkla" yazar (pages/logs/logsPage.css). */
  slim?: boolean;
}) {
  const enabled = useCopilotEnabled();
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const [scope, setScope] = useState<LogsExplainScope>('query');
  if (enabled !== true) return null;
  const onOpenChange = (o: boolean) => {
    if (o) setScope(defaultLogsScope(ctx, surface, scopes)); // her açılışta onaylı varsayılan
    setOpen(o);
  };
  // Açıkken seçim uygunluğunu yitirdiyse (satır kapandı) varsayılana dön.
  const active = logsScopeAvailable(scope, ctx, surface) && scopes.includes(scope) ? scope : defaultLogsScope(ctx, surface, scopes);
  const chips = logsExplainChips(active, ctx, lang);
  const send = () => {
    const x = logsExplainIntent(active, ctx, lang);
    emitExplainTurn(x.userText, x.explainAsk);
    setOpen(false);
  };
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger asChild>
        <Button variant="secondary" size="sm" disabled={disabled} data-testid="logs-explain" aria-haspopup="dialog"
          aria-label={slim ? t('logs.ai.explain', lang) : undefined}>
          <IconSparkles /> {slim ? <><span className="ld-wide">{t('logs.ai.explain', lang)}</span><span className="ld-slim">{t('logs.ai.explainShort', lang)}</span></> : t('logs.ai.explain', lang)} <span aria-hidden="true">▾</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[24rem] max-w-[calc(100vw-2rem)] p-2" data-testid="logs-explain-pop">
        <div className="px-1.5 pb-1 text-xs font-semibold text-muted-foreground">{t('logs.ai.title', lang)}</div>
        <div role="radiogroup" aria-label={t('logs.ai.title', lang)}>
          {scopes.map(s => {
            const ok = logsScopeAvailable(s, ctx, surface);
            const scopeWide = s === 'pattern' && !hasPatternFocus(ctx); // A11: "Bu kapsamdaki desenler"
            const n = s === 'rows' ? (ctx.rows?.length ?? 0) : 0;
            return (
              <label key={s} data-testid={`logs-explain-scope-${s}`} aria-disabled={!ok}
                className={`flex items-start gap-2 rounded-sm p-1.5 ${ok ? 'cursor-pointer hover:bg-accent' : 'cursor-not-allowed opacity-55'} ${active === s ? 'bg-accent' : ''}`}>
                <input type="radio" name="logs-explain-scope" className="mt-1" value={s} checked={active === s} disabled={!ok}
                  onChange={() => setScope(s)} />
                <span className="min-w-0">
                  <span className="block text-sm font-medium">{logsScopeLabel(s, lang, ctx)}{n > 0 ? ` (${n})` : ''}</span>
                  <span className="block text-xs text-muted-foreground">{t(ok ? (scopeWide ? 'logs.ai.scope.patternScopeHint' : HINT[s]) : (OFF[s] ?? HINT[s]), lang)}</span>
                </span>
              </label>
            );
          })}
        </div>
        <div className="mt-2 border-t px-1.5 pt-2" data-testid="logs-explain-context">
          <div className="mb-1 text-xs text-muted-foreground">{t('logs.ai.ctx.title', lang)}</div>
          <div className="flex flex-wrap gap-1">
            {chips.on.map(c => <span key={`on:${c}`} className={CHIP}>{c}</span>)}
            {chips.off.map(c => <span key={`off:${c}`} className={`${CHIP} border-dashed text-[var(--text-faint)] line-through`} data-testid="logs-explain-off">{c}</span>)}
          </div>
          {active === 'service' && chips.off.length > 0 && (
            <div className="mt-1.5 rounded-xs bg-[var(--warn-bg)] px-2 py-1 text-xs text-[var(--warn)]" role="note" data-testid="logs-explain-note">{t('logs.ai.ctx.notCarried', lang)}</div>
          )}
        </div>
        <div className="mt-2 flex justify-end gap-2">
          <Button variant="ghost" size="sm" onClick={() => setOpen(false)}>{t('logs.ai.cancel', lang)}</Button>
          <Button size="sm" onClick={send} data-testid="logs-explain-send">{t('logs.ai.send', lang)}</Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}

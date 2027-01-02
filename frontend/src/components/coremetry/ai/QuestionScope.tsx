// QuestionScope — CoSRE panelinde yazma kutusunun ilk satırı (operatör onayı 2027-01-02,
// docs/frontend/mockups/cosre-panel-once-sonra.html "Sonra"). Kutunun altındaki bağlam çiplerinin yerine tek
// düğme: kapsamı yazar; tıklayınca aynı öğeler (çıkar, aralık / ortam seç, ekle, sayfayı sabitle) listede açılır.
// Kurallar chatContextScope'ta; buradaki liste ChatContextBar ile aynı veriyi ve aynı çağrıları kullanır.
import { useRef, useState, type ReactNode } from 'react';
import { Check, ChevronDown, Pin, Plus, X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/coremetry/overlay';
import { COSRE_LANG, tCosre } from '@/components/ai/capabilityHints';
import { CHAT_RANGE_PRESETS, contextAddKeys, rangePresetChecked, rangePresetLabel, scopeSummary, type ContextBarItem, type ContextKey } from '@/components/ai/chatContextScope';
import type { ContextBarPicker } from '@/components/ai/ChatContextBar';
import { count } from '@/lib/format/number';
import { t, tf } from '@/lib/i18n';
import { hasPinnableContext, pinLabelTR } from '@/lib/pinnedContext';
import type { PageContext } from '@/lib/types';
import { cn } from '@/lib/cn';

export interface QuestionScopeProps {
  items: readonly ContextBarItem[];
  onRemove: (key: ContextKey) => void;
  picker: ContextBarPicker;
  /** Cevabı yazılan açıklamanın etiketi (scopeSummary `pending`). */
  pending?: string;
  pin?: { pinned: PageContext | null; page: PageContext; setPinned: (p: PageContext | null) => void };
}

type Menu = 'range' | 'env';
const say = (k: string, x: string) => tCosre(`cosre.scope.${k}`).replace('{x}', x);
/** Kısa açıklaması olan öğeler; ipucu (title) her öğede kendi uzun metnidir. */
const HINT: Record<ContextKey, string> = {
  explain: 'cosre.scope.explain.hint', trace: 'cosre.scope.trace.hint', range: 'cosre.scope.range.hint',
  service: 'cosre.scope.service.hint', env: 'cosre.scope.env.hint', conv: 'cosre.scope.conv.hint',
  convScope: 'cosre.scope.convScope.hint', problem: 'cosre.scope.problem.hint',
};
const ROW = 'h-auto min-w-0 flex-1 justify-start gap-2 px-2 has-[>svg]:px-2 py-1 text-left font-normal';

function Lines({ main, hint }: { main: ReactNode; hint?: string }) {
  return (
    <span className="min-w-0 flex-1">
      <span className="block truncate text-sm font-medium">{main}</span>
      {hint && <span className="block text-xs whitespace-normal text-muted-foreground">{hint}</span>}
    </span>
  );
}

export function QuestionScope({ items, onRemove, picker, pending, pin }: QuestionScopeProps) {
  const [open, setOpen] = useState(false);
  const [menu, setMenu] = useState<Menu | null>(null);
  const list = useRef<HTMLDivElement>(null);
  const adds = contextAddKeys(items, picker.envOptions.length);
  const pinned = pin?.pinned ?? null;
  const canPin = !!pin && !pinned && hasPinnableContext(pin.page);
  if (!items.length && !adds.length && !pinned && !canPin) return null;
  const text = [pinned && say('pinnedShort', pinLabelTR(pinned)), scopeSummary(items, pending)].filter(Boolean).join(' · ') || tCosre('cosre.scope.none');
  // Çıkarılan satırla odak da gider; Escape'in çalışması için listede tutulur.
  const act = (fn: () => void) => { setMenu(null); fn(); list.current?.focus({ preventScroll: true }); };

  const options = (kind: Menu) => (
    <div role="radiogroup" aria-label={tCosre(kind === 'range' ? 'cosre.ctx.rangeMenu' : 'cosre.ctx.envMenu')}
      className="max-h-48 overflow-y-auto pl-2">
      {(kind === 'range' ? CHAT_RANGE_PRESETS : picker.envOptions).map(v => {
        const on = kind === 'range' ? rangePresetChecked(picker.current, v) : picker.current.env === v;
        return (
          <Button key={v} variant="ghost" size="xs" type="button" role="radio" aria-checked={on} className="w-full justify-start font-normal"
            data-range={kind === 'range' ? v : undefined} data-env={kind === 'env' ? v : undefined}
            onClick={() => act(() => (kind === 'range' ? picker.onPickRange(v) : picker.onPickEnv(v)))}>
            <Check className={cn('size-4', !on && 'opacity-0')} aria-hidden="true" />{kind === 'range' ? rangePresetLabel(v) : v}
          </Button>
        );
      })}
      {kind === 'env' && (picker.envTruncated ?? 0) > 0 && (
        <div className="px-2 py-1 text-xs text-muted-foreground">{tCosre('cosre.ctx.envMore').replace('{n}', count(picker.envTruncated, COSRE_LANG))}</div>
      )}
    </div>
  );
  const pick = (kind: Menu, title: string, body: ReactNode, add?: boolean, stale?: boolean) => (
    <Button variant="ghost" size="sm" type="button" className={ROW} title={title} aria-expanded={menu === kind}
      data-ctx-pick={kind} data-ctx-add={add ? '' : undefined} data-ctx-stale={stale ? '' : undefined}
      onClick={() => setMenu(m => (m === kind ? null : kind))}>
      {body}<ChevronDown className={cn('size-4', menu === kind && 'rotate-180')} aria-hidden="true" />
    </Button>
  );
  const drop = (label: string, fn: () => void) => (
    <Button variant="ghost" size="icon-xs" type="button" aria-label={label} title={label} onClick={() => act(fn)}><X className="size-4" aria-hidden="true" /></Button>
  );

  return (
    <Popover open={open} onOpenChange={o => { setOpen(o); if (!o) setMenu(null); }}>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="xs" type="button" data-question-scope="" className="mb-1 -ml-2 max-w-full min-w-0 self-start font-normal has-[>svg]:px-2"
          title={`${tCosre('cosre.scope.hint')}: ${text}`}>
          <span className="shrink-0 text-muted-foreground">{tCosre('cosre.scope.title')}</span>
          <span className="min-w-0 truncate">{text}</span>
          <ChevronDown className="size-4" aria-hidden="true" />
        </Button>
      </PopoverTrigger>
      <PopoverContent ref={list} align="start" side="top" aria-label={tCosre('cosre.scope.title')} data-question-scope-list=""
        className="w-80 max-w-full border-border p-1.5 [--fs-xs:var(--fs-sm)]">
        {pinned && (
          <div className="flex items-center gap-1" data-ctx-key="pin" title={say('pinnedTitle', pinLabelTR(pinned))}>
            <span className="flex min-w-0 flex-1 px-2 py-1"><Lines main={pinLabelTR(pinned)} hint={tCosre('cosre.scope.pinned')} /></span>
            {drop(tCosre('cosre.scope.unpin'), () => pin!.setPinned(null))}
          </div>
        )}
        {items.map(it => {
          const kind: Menu | null = it.key === 'range' || it.key === 'problem' ? 'range'
            : it.key === 'env' && picker.envOptions.length > 1 ? 'env' : null;
          const label = it.label.replace(/^✨\s*/u, '');
          const main = it.key === 'explain' ? `${tCosre('cosre.scope.explain')} · ${label}` : label;
          const body = <Lines main={main} hint={it.stale ? tCosre('cosre.ctx.screenStale') : tCosre(HINT[it.key])} />;
          return (
            <div key={it.key}>
              <div className="flex items-center gap-1" data-ctx-key={it.key}>
                {kind ? pick(kind, `${it.title} — ${tCosre(kind === 'range' ? 'cosre.ctx.changeRange' : 'cosre.ctx.changeEnv')}`, body, false, it.stale)
                  : <span className="flex min-w-0 flex-1 px-2 py-1" title={it.title}>{body}</span>}
                {!it.fixed && drop(say('remove', label), () => onRemove(it.key))}
              </div>
              {kind && menu === kind && options(kind)}
            </div>
          );
        })}
        {adds.map(k => {
          const label = <span className="flex flex-1 items-center gap-2"><Plus className="size-4" aria-hidden="true" />{tCosre(k === 'range' ? 'cosre.scope.addRange' : 'cosre.scope.addEnv')}</span>;
          const title = tCosre(k === 'range' ? 'cosre.ctx.addRangeTitle' : 'cosre.ctx.addEnvTitle');
          return (
            <div key={`add-${k}`}>
              <div className="flex">
                {k === 'env' && picker.envOptions.length === 1
                  ? <Button variant="ghost" size="sm" type="button" className={ROW} title={title} data-ctx-add="" data-ctx-pick="env"
                    onClick={() => act(() => picker.onPickEnv(picker.envOptions[0]))}>{label}</Button>
                  : pick(k, title, label, true)}
              </div>
              {menu === k && options(k)}
            </div>
          );
        })}
        {picker.envFailed && <div role="alert" className="px-2 py-1 text-xs text-muted-foreground">{tf('readErr.short', COSRE_LANG, { name: t('unread.envList', COSRE_LANG) })}</div>}
        {canPin && (
          <div className="flex">
            <Button variant="ghost" size="sm" type="button" className={ROW} data-ctx-pin=""
              title={say('pinTitle', pinLabelTR(pin!.page))} onClick={() => act(() => pin!.setPinned(pin!.page))}>
              <Pin className="size-4" aria-hidden="true" />{tCosre('cosre.scope.pin')}
            </Button>
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
}

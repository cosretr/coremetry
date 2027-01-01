// coremetry/FilterBar/FilterFieldPicker — filtre çubuğu FAZ 3. "+ Süzgeç" ve
// "Alanı değiştir…" içeriği: gruplu alan listesi (Sık kullanılan / Span /
// Kaynak), gözlem sayısı ve tür etiketiyle. Sıra bugünkü rankKeys (tam >
// önek > içerik; eşitlikte gözlem sayısı), en çok `limit` sonuç.
//
// Klavye (karar 3): Enter ve Tab İLK eşleşmeye tamamlar (`http` →
// `http.route`); okla seçilen varsa o. Listede olmayan ad için "“q” alanıyla
// devam" SON öğe. Fareyle üzerine gelmek seçim değil (karar 1 ile aynı kip).
//
// Satır içi ifade (`http.status_code=500`, `k in a,b`, `k > 499`): ilk öğe
// "İfadeyi ekle"; `>` / `<` kayıpsız çevrildiyse "şuna çevrildi" satırı,
// çevrilemiyorsa role=alert hata ve öğe YOK (karar 7 — sessiz dönüşüm yok).
import { useEffect, useRef, useState, type KeyboardEvent } from 'react';
import { Command, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/shadcn/command';
import { rankKeys } from '@/lib/filterQuery';
import { chipValues, type ExpressionParse, type FieldType, type FilterPartChip } from '@/lib/filterChipExpr';
import { fmtNum } from '@/lib/utils';
import { t as tl, tf, useLang } from '@/lib/i18n';
import { ENTER_KEY, opShort, typeName, type FieldOption } from './fbParts';

export interface FilterFieldPickerProps {
  fields: FieldOption[];
  /** Alan okuması düştü: liste eksik olabilir, "eşleşme yok" denmez. */
  failed?: boolean;
  commonKeys?: readonly string[];
  typeOf(key: string): FieldType;
  limit?: number;
  parse?(text: string): ExpressionParse | null;
  onPick(key: string): void;
  onExpression?(chip: FilterPartChip): void;
  /** Açık / kapalı (çağıran anahtar keşfini yalnız açıkken çalıştırır). */
  onActive?(active: boolean): void;
}

type Group = 'common' | 'span' | 'resource';
const GROUP_ORDER: Group[] = ['common', 'span', 'resource'];

export function FilterFieldPicker({ fields, failed, commonKeys = [], typeOf, limit = 12, parse, onPick, onExpression, onActive }: FilterFieldPickerProps) {
  const lang = useLang();
  const activeRef = useRef(onActive);
  activeRef.current = onActive;
  useEffect(() => {
    activeRef.current?.(true);
    return () => activeRef.current?.(false);
  }, []);
  const [q, setQ] = useState('');
  const counts: Record<string, number> = {};
  for (const f of fields) if (f.count) counts[f.key] = f.count;
  const expr = q.trim() ? parse?.(q) ?? null : null;
  const ranked = expr ? [] : rankKeys(fields.map(f => f.key), q, counts, limit);
  const groupOf = (k: string): Group => (commonKeys.includes(k) ? 'common' : k.startsWith('resource.') ? 'resource' : 'span');
  const typed = q.trim();
  // Yazarken grup sırası sıralamayı izler: İLK öğe en iyi eşleşme (karar 3 — Enter onu tamamlar).
  const groupOrder = typed
    ? [...new Set(ranked.map(groupOf))]
    : GROUP_ORDER;
  const showTyped = !expr && !!typed && !ranked.some(k => k === typed);
  const chipText = (c: FilterPartChip) => `${c.key} ${opShort(c.op, lang)} ${chipValues(c).join(', ')}`.trim();

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    // ⌘Enter / Ctrl+Enter çubuğun Ara'sıdır: alan seçilmez, olay çubuğa gider.
    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) { e.preventDefault(); return; }
    // Tab tamamlar (karar 3): seçili öğe (okla seçilen ya da ilk eşleşme).
    if (e.key === 'Tab' && !e.shiftKey && typed) {
      const sel = e.currentTarget.querySelector<HTMLElement>('[cmdk-item][data-selected="true"]');
      if (sel) { e.preventDefault(); sel.click(); }
    }
  };

  return (
    <div className="grid text-sm" data-testid="fb-field">
      {/* Alan adımında seçili öğe hep görünür: Enter / Tab onu tamamlar (karar 3). */}
      <Command shouldFilter={false} disablePointerSelection onKeyDown={onKeyDown} className="rounded-none bg-transparent">
        <CommandInput value={q} onValueChange={setQ}
          placeholder={tl('fb.field.ph', lang)} aria-label={tl('fb.field.aria', lang)} />
        <CommandList aria-label={tl('fb.field.list', lang)}>
          {failed && <div role="alert" className="px-3 py-2 text-xs text-status-warn">{tl('unread.fields', lang)}</div>}
          {expr?.kind === 'error' && (
            <div role="alert" className="px-3 py-2 text-xs text-status-critical">
              {expr.reason === 'NOT_CONVERTIBLE_CMP'
                ? tf('fb.field.cmpError', lang, { op: expr.op })
                : tf('fb.field.badExpr', lang, { reason: tl(`fb.reason.${expr.reason}`, lang) })}
            </div>
          )}
          {expr && expr.kind !== 'error' && (
            <CommandGroup heading={tl('fb.group.expr', lang)}>
              <CommandItem value={`expr:${q}`} onSelect={() => onExpression?.(expr.chip)}>
                <span>{tl('fb.field.expr', lang)}</span>
                <span className="truncate font-mono">{chipText(expr.chip)}</span>
                <span className="ml-auto text-xs text-muted-foreground">{ENTER_KEY}</span>
              </CommandItem>
              {expr.kind === 'converted' && (
                <div role="status" className="px-2 pb-1 text-xs text-muted-foreground">
                  {tf('fb.field.converted', lang, { to: chipText(expr.chip) })}
                </div>
              )}
            </CommandGroup>
          )}
          {groupOrder.map(g => {
            const items = ranked.filter(k => groupOf(k) === g);
            if (!items.length) return null;
            return (
              <CommandGroup key={g} heading={tl(`fb.group.${g}`, lang)}>
                {items.map(k => (
                  <CommandItem key={k} value={`key:${k}`} onSelect={() => onPick(k)}>
                    <span className="truncate font-mono">{k}</span>
                    <span className="text-xs text-muted-foreground">{typeName(typeOf(k), lang)}</span>
                    {counts[k] ? <span className="ml-auto text-xs text-muted-foreground tabular-nums">{tf('fb.field.spans', lang, { n: fmtNum(counts[k]) })}</span> : null}
                  </CommandItem>
                ))}
              </CommandGroup>
            );
          })}
          {showTyped && (
            <CommandGroup heading={ranked.length || failed ? undefined : tl('fb.group.none', lang)}>
              <CommandItem value={`typed:${typed}`} onSelect={() => onPick(typed)}>
                <span className="truncate">{tf('fb.field.typed', lang, { q: typed })}</span>
                <span className="ml-auto text-xs text-muted-foreground">{typeName(typeOf(typed), lang)}</span>
              </CommandItem>
            </CommandGroup>
          )}
        </CommandList>
      </Command>
      <div className="flex items-center gap-2 border-t px-3 py-1.5 text-xs text-muted-foreground">
        <span>{tl('fb.field.foot', lang)}</span>
        <span className="ml-auto">{tl('fb.field.then', lang)}</span>
      </div>
    </div>
  );
}

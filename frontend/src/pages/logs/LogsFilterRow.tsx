// LogsFilterRow — v0.10.1498 (/logs Kibana-Discover yeniden tasarımı, dilim 1;
// operatör onaylı taslak 2026-10-24).
//
// Etkin süzgeçlerin TEK satırı: trace kilidi, desen, takım, with-trace çipleri,
// alan hapları, derlenmiş sorgu (KQL ⓘ). Her çip eylemi oto-uygular (state +
// sayfalama + URL Logs.tsx'te).
//
// v0.10.1854 (Log Search Faz 2 dilim 2.3; audit §6 "Filtre hapları", mockup
// görünüm 1 `.pill`) — haplar coremetry/FilterBar FilterChipRow'da: sabit (⊙) /
// ters (DEĞİL) / kapalı haplar, ✎ çip düzenleyici (FilterChipEditor; değer
// önerisi sunucu `_terms_enum`, gecikmeli + iptalli). Sabit hap servis / sorgu
// değişince, "Tümünü temizle"de ve ⋯ Sıfırla'da KALIR; URL'de ayrı `pins`.
// Satır shadcn'e geçti: ui/ importu ve satır içi stil yok.
//
// Filtre çubuğu FAZ 4 — alan hapları FilterBar ailesinin üç parçalı çipinde
// (FilterChipParts: alan | işleç | değer, düz dil işleç, odaktaki çipte
// Backspace / Delete, × sonrası "Geri al"). Çip düzenlemeleri TASLAKTA bekler
// (Search / ⌘Enter ile uygulanır, uygulanmayan çip "uygulanmadı" işaretli);
// taslak Logs.tsx'te (`onPills` güncelleyici alır). Trace kilidi, desen, takım,
// with-trace ve kapsam çipleri bugünkü gibi anında uygular.
import { useEffect, useMemo, useRef, useState } from 'react';
import { Button } from '@/components/shadcn/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/coremetry/overlay';
import { FilterChipParts, FilterUndo, useApplyShortcut, useFilterUndo } from '@/components/coremetry/FilterBar';
import { CopyButton } from '@/components/CopyButton';
import { TeamPicker } from '@/components/TeamPicker';
import { compileSearch, keepPinned, type LogFilter } from '@/lib/logFilters';
import type { LogsUrlFilter } from '@/lib/logsUrl';
import { isSameTeam } from '@/lib/logsTeam';
import { t as tl, tf, useLang, useT, uiTIn } from '@/lib/i18n';
import { logFilterToPart, logsChipSource, partToLogFilter } from './logsChips';

export interface LogsFilterRowProps {
  filter: LogsUrlFilter;
  onClearTrace: () => void;
  onClearPattern: () => void;
  onToggleHasTrace: () => void;
  // Takım
  myTeamName: string;
  teamGate: boolean;
  teamPickerOpen: boolean;
  teamDraft: string;
  onTeamDraft: (v: string) => void;
  onToggleTeamPicker: () => void;
  onSetTeam: (team: string) => void;
  onClearTeam: () => void;
  /** Alan hapları — TASLAK (sabitler dahil). */
  filters: LogFilter[];
  /** Taslaktaki her hap için "uygulanmadı" işareti. */
  pending: boolean[];
  /** Taslakta uygulanmamış değişiklik var (silinen çip dahil): "uygulanmadı" işareti. */
  unapplied?: boolean;
  /** Hap satırının her eylemi taslağa: güncelleyici (sıra korunur). */
  onPills: (update: (cur: LogFilter[]) => LogFilter[]) => void;
  /** Search ile aynı yol (⌘Enter / Ctrl+Enter). */
  onApply: () => void;
  /** Alan seçici (Alanı değiştir…) ve tür başlığı — /api/logs/fields durumu. */
  fields: string[];
  types: Record<string, string>;
  fieldsFailed?: boolean;
  since?: string;
  /** Backend'e giden `search=` cümlesi (pill'ler + serbest metin). */
  compiledSearch: string;
  /** KQL kutusunda çıplak trace id varsa o id ('' = öneri yok). */
  traceHint: string;
  onUseTraceHint: () => void;
  /** v0.10.1855 — kapsam çipi: Servislerim (N) ⇄ tüm servisler. */
  scope?: { mode: 'mine' | 'all'; count: number; team?: string; onMine: () => void; onAll: () => void };
}

const CHIP = 'trace-lock';

const clause = (f: LogFilter) => compileSearch([{ ...f, disabled: false }], '');

export function LogsFilterRow(p: LogsFilterRowProps) {
  'use memo'; // React Compiler pilotu (annotation modu, vite.config.ts)
  const tr = useT();
  const lang = useLang();
  const { filter, filters, compiledSearch, since } = p;
  const [kqlOpen, setKqlOpen] = useState(false);
  const undo = useFilterUndo();
  const onKeyDown = useApplyShortcut(p.onApply);
  const groupRef = useRef<HTMLDivElement>(null);
  const focusAfterRemove = useRef<number | null>(null);
  // Değer önerisi: mevcut `_terms_enum` ucu (pencereyle sınırlı, sunucuda 30 sn
  // önbellek) — seçici gecikme + iptal sinyaliyle çağırır.
  const source = useMemo(() => logsChipSource(p.fields, p.types, since, tl('fb.value.hint', lang), p.fieldsFailed), [p.fields, p.types, since, lang, p.fieldsFailed]);
  useEffect(() => {
    const i = focusAfterRemove.current;
    if (i === null) return;
    focusAfterRemove.current = null;
    groupRef.current?.querySelector<HTMLElement>(`[data-chip-index="${i}"] [data-part="x"]`)?.focus();
  }, [filters.length]);
  const suggestTeam = !filter.team && !!p.myTeamName && !p.teamGate;
  const unpinned = filters.filter(f => !f.pinned).length;
  const any = !!p.scope || !!filter.traceId || !!filter.pattern || !!filter.team || filter.hasTrace
    || filters.length > 0 || suggestTeam || !!p.traceHint || !!compiledSearch || !!p.unapplied;
  const removeAt = (i: number) => {
    const gone = filters[i];
    if (!gone) return;
    p.onPills(cur => cur.filter((_, j) => j !== i));
    focusAfterRemove.current = i;
    undo.show({
      message: tl('fb.undo.removed', lang), text: clause(gone),
      undo: () => p.onPills(cur => [...cur.slice(0, i), gone, ...cur.slice(i)]),
    });
  };
  const copy = (f: LogFilter) => {
    const text = clause(f);
    void navigator.clipboard?.writeText(text).catch(() => undefined);
    undo.show({ message: tl('fb.undo.copied', lang), text });
  };
  // Tümünü temizle — sabit haplar kalır (taslağa).
  const clearAll = () => p.onPills(cur => keepPinned(cur));
  return (
    <>
    {any && (
    <div ref={groupRef} role="group" aria-label={tl('logs.x.activeFilters', lang)} className="ld-frow" onKeyDown={onKeyDown}>
        <>
          {p.scope && (
            <span className={CHIP} data-testid="logs-scope-chip"
              title={p.scope.team ? tf('ui.g.usersTeamServicesOwnedIn', lang, { a: p.scope.team }) : tl('ui.g.servicesOwnedInTheCatalog', lang)}>
              {p.scope.mode === 'mine' ? (
                <>
                  <span>{tf('logs.x.scopeMineN', lang, { n: p.scope.count })}</span>
                  <Button variant="ghost" size="xs" data-testid="logs-scope-all" onClick={p.scope.onAll}
                    title={tl('logs.x.scopeAllTitle', lang)}>{tl('logs.x.allSvcs', lang)}</Button>
                </>
              ) : (
                <>
                  <span>{tl('logs.x.scopeAll', lang)}</span>
                  <Button variant="ghost" size="xs" data-testid="logs-scope-mine" onClick={p.scope.onMine}
                    title={tl('logs.x.onlyMine', lang)}>{tf('logs.x.myServicesN', lang, { n: p.scope.count })}</Button>
                </>
              )}
            </span>
          )}
          {filter.traceId && (
            <span className={CHIP}>
              <span>{uiTIn(lang, 'ui.m.filteredToTrace')}</span>
              <code>{filter.traceId}</code>
              {filter.spanId && (<>
                <span>· span</span>
                <code>{filter.spanId}</code>
              </>)}
              <Button variant="outline" size="xs" onClick={p.onClearTrace}>{uiTIn(lang, 'ui.m.clear2')}</Button>
            </span>
          )}
          {/* v0.10.1071 — desen süzgeci ÇİP: sunucu dedektörün yüklemini uygular. */}
          {filter.pattern && (
            <span className={CHIP} data-testid="logs-pattern-chip">
              <span>{tl('logs.x.patternChip', lang)}</span>
              <code title={tl('logs.x.patternTitle', lang)}>{filter.pattern}</code>
              <Button variant="ghost" size="xs" onClick={p.onClearPattern}
                aria-label={tf('logs.x.patternRemoveN', lang, { p: filter.pattern })}
                title={tl('logs.x.patternRemove', lang)}>×</Button>
            </span>
          )}
          {/* v0.10.1477 — takım süzgeci ÇİP: "Değiştir" TeamPicker'ı açar. */}
          {filter.team && (
            <span className={CHIP} data-testid="logs-team-chip">
              <span>{p.myTeamName && isSameTeam(filter.team, p.myTeamName) ? tr('logs.team.mine') : tr('logs.team.label')}:</span>
              <code title={tr('logs.team.chipTitle')}>{filter.team}</code>
              <Button variant="ghost" size="xs" data-testid="logs-team-change"
                onClick={p.onToggleTeamPicker}>{tr('logs.team.change')}</Button>
              {p.teamPickerOpen && (
                <TeamPicker value={p.teamDraft} onChange={p.onTeamDraft} width={190}
                  placeholder={tr('logs.team.pick')}
                  onEnter={v => { const t = (v ?? p.teamDraft).trim(); if (t) p.onSetTeam(t); }} />
              )}
              <Button variant="ghost" size="xs" onClick={p.onClearTeam}
                aria-label={`${tr('logs.team.remove')}: ${filter.team}`}
                title={tr('logs.team.removeTitle')}>×</Button>
            </span>
          )}
          {filter.hasTrace && (
            <span className={CHIP} data-testid="logs-hastrace-chip">
              <span>◆ {tr('logs.dv.withTrace')}</span>
              <Button variant="ghost" size="xs" onClick={p.onToggleHasTrace}
                aria-label={tr('logs.dv.withTraceRemove')} title={tr('logs.dv.withTraceRemove')}>×</Button>
            </span>
          )}
        </>
      {filters.map((f, i) => {
        const part = logFilterToPart(f);
        return (
          <FilterChipParts key={`${i}:${f.key}`} index={i} chip={part.chip} source={source} pending={p.pending[i]} canPin
            raw={part.raw ? { ...part.raw, reason: tr('logs.chip.rawReason') } : undefined}
            onChange={c => p.onPills(cur => cur.map((x, j) => (j === i ? partToLogFilter(c, x) : x)))}
            onRemove={() => removeAt(i)} onCopy={() => copy(f)} />
        );
      })}
        <>
          {p.unapplied && (
            <span role="status" className="text-xs whitespace-nowrap text-(--warn)" title={tl('fb.pendingTip', lang)}>{tl('fb.pending', lang)}</span>
          )}
          {unpinned > 0 && (
            <Button variant="ghost" size="xs" onClick={clearAll}
              title={tl('logs.x.clearTitle', lang)}>
              {tl('logs.x.clearAll', lang)}
            </Button>
          )}
          {suggestTeam && (
            <Button variant="ghost" size="xs" data-testid="logs-team-apply"
              title={tr('logs.team.applyTitle')}
              onClick={() => p.onSetTeam(p.myTeamName)}>{tr('logs.team.mine')}: {p.myTeamName}</Button>
          )}
          {p.traceHint && (
            <Button variant="ghost" size="xs" data-testid="logs-trace-hint" onClick={p.onUseTraceHint}
              title={tr('logs.dv.asTraceTitle')}>
              ⌗ {tr('logs.dv.asTrace')}
            </Button>
          )}
          {/* v0.10.418 (B7) — UYGULANAN arama cümlesi (backend'e giden `search=`). */}
          {compiledSearch && (
            <Popover open={kqlOpen} onOpenChange={setKqlOpen}>
              <PopoverTrigger asChild>
                <Button variant="ghost" size="xs" className="ld-kql-btn" aria-haspopup="dialog"
                  title={tr('logs.dv.appliedSearch')}>KQL ⓘ</Button>
              </PopoverTrigger>
              <PopoverContent align="end" aria-label={tr('logs.dv.appliedSearch')} className="grid w-[420px] gap-1.5 break-all">
                <div className="ld-kql-head">
                  <span>{tr('logs.dv.appliedSearch')}</span>
                  <CopyButton value={compiledSearch} title={tl('logs.x.copySearch', lang)} />
                </div>
                <code title={compiledSearch}>{compiledSearch}</code>
              </PopoverContent>
            </Popover>
          )}
        </>
    </div>
    )}
    <FilterUndo entry={undo.entry} onDismiss={undo.dismiss} />
    </>
  );
}

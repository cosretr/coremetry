import { apiErrorText } from '@/lib/apiErrorText';
import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { useT, uiT } from '@/lib/i18n';
import { navHref } from '@/lib/navHref';
import { serviceHref } from '@/lib/serviceHref';
import { getRecentServices, getPinnedServices, isServicePinned, toggleServicePin } from '@/lib/recentServices';
import { applyTheme, currentTheme } from '@/lib/theme';
import { applyDensity, currentDensity } from '@/lib/density';
import { copyToClipboard } from '@/lib/clipboard';
import { openShortcutsHelp } from '@/lib/shortcutsHelp';
import { emitAiPrefill } from '@/components/ai/aiEvents';
import { useCopilotConfig } from '@/components/ai/useCopilotEnabled';
import {
  filterLocalActions, runLocalAction, serviceFromLocation,
  type LocalActionCtx, type LocalActionEffects, type LocalActionId,
} from '@/lib/palette/localActions';
import { useAuth } from '@/components/AuthProvider';
import type { Action, ParamValues, SuggestItem } from '@/lib/actions';
import { toast } from '@/lib/toast';
import { localizePages, type PaletteResult } from '@/lib/palette/pages';
import { buildPaletteResults, pivotServiceRows } from '@/lib/palette/results';
import { groupPaletteResults } from '@/lib/palette/groups';
import { usePaletteServices } from '@/lib/palette/usePaletteServices';
import { usePaletteEndpoints, usePaletteOracleOps, usePaletteExternalHosts } from '@/lib/palette/usePaletteEndpoints';
import { promptModel, type PromptPick } from '@/lib/palette/prompt';
// wave 3 — gezinme katmanı: kayıtlı görünümler, pod araması, zaman aralığı, kısayollar, CoSRE'ye sor.
import { askRow, podRows, rangeRows, savedViewRows, shortcutRows } from '@/lib/palette/navLayer';
import { usePalettePods, usePaletteViews } from '@/lib/palette/usePaletteNav';
import { listShortcuts } from '@/lib/keyboard';
import { useUrlRange } from '@/lib/useUrlRange';
import { getRecentSearches, recentSearchRows, recordRecentSearch } from '@/lib/palette/recentSearches';
import { CommandPaletteView } from './CommandPaletteView';
import { GROUP_ICONS } from './groupIcons';
import type { CommandPaletteGroup } from './CommandPalette';

// CommandPalette gövdesi — global Cmd-K / Ctrl-K spotlight (v0.5.162).
// v0.10.1653 (P1): tembel chunk; kısayol + açıcı + açık/kapalı kapıda
// (components/CommandPalette.tsx).
// v0.10.1658 (P2, plan §1.1-§1.2): cmdk üstünde, GRUPLU (Q1). Bu dosya yalnız
// durum + veri kablosu: sonuç listesi saf `buildPaletteResults` (sıra AYNEN,
// v0.10.126 varlıklar önce), gruplar saf `groupPaletteResults` (ardışık tür →
// başlık, yeniden sıralama yok), sunucu aramaları lib/palette hook'ları
// (200 ms debounce + stale guard, eager katalog YOK), eylem parametre kipi saf
// `promptModel` (ACTIONS 1:1, Q12). Çizim dondurulmuş `CommandPaletteProps`
// üstünden `CommandPaletteView` (cmdk + coremetry/overlay/Dialog). Esc:
// sonuç listesinde paleti kapatır (tek Esc yığını, escBridge); eylem kipinde
// listeye döner, ikinci Esc kapatır (Q3).

// v0.10.1665 (P3) — yerel eylemlerin yan etkileri; hepsi mevcut tek yollar.
const LOCAL_EFFECTS: LocalActionEffects = {
  copy: copyToClipboard,
  prefill: question => emitAiPrefill({ question }),
  theme: applyTheme,
  density: applyDensity,
  shortcutsHelp: openShortcutsHelp,
  togglePin: toggleServicePin,
  toast: (kind, msg) => (kind === 'success' ? toast.success(msg) : toast.error(msg)),
};

export interface CommandPaletteBodyProps {
  open: boolean;
  onOpenChange(open: boolean): void;
  /** Her açılış (⌘K / görünür kapı) artar → geçici durum sıfırlanır. */
  openSeq: number;
  /** İlk mount: kapının tuş tamponunu boşaltır (gövde canlı) ve yazılanı döndürür. */
  takeBufferedQuery(): string;
}

export function CommandPaletteBody({ open, onOpenChange, openSeq, takeBufferedQuery }: CommandPaletteBodyProps) {
  const navigate = useNavigate();
  const t = useT();
  // v0.9.855 — pivot href'leri operatörün BAKTIĞI pencereyi taşısın diye
  // sayfanın aralığı (useUrlRange önceliğiyle) buradan çözülür.
  const { search: locationSearch, pathname, hash } = useLocation();
  const { user } = useAuth();
  // v0.10.1665 (P3) — yerel eylemlerin bağlamı; her açılışta tazelenir
  // (tema / yoğunluk / sabitleme DOM + depodan okunur). Copilot yapılandırması
  // modül önbelleğinden (kapı zaten yüklüyor) — kapalı kurulumda "Ask CoSRE" yok.
  const copilot = useCopilotConfig(open);
  const localCtx = useMemo<LocalActionCtx>(() => {
    const service = serviceFromLocation(pathname, locationSearch);
    return {
      href: '', nowMs: 0, service,
      servicePinned: service ? isServicePinned(service) : false,
      copilotEnabled: !!copilot?.enabled,
      theme: currentTheme(), density: currentDensity(),
    };
    // openSeq: her açılışta tema/yoğunluk/★ yeniden okunur.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pathname, locationSearch, copilot?.enabled, openSeq]);
  const [query, setQuery] = useState('');
  const { services, searching, failed } = usePaletteServices(query, open);
  const { rows: endpoints, failed: endpointsFailed } = usePaletteEndpoints(query, open, locationSearch);
  const { rows: oracleOps, failed: oracleFailed } = usePaletteOracleOps(query, open, locationSearch);
  const { rows: extHosts, failed: hostsFailed } = usePaletteExternalHosts(query, open, locationSearch); // v0.10.2671
  const savedViews = usePaletteViews(open, openSeq);
  const { pods, failed: podsFailed } = usePalettePods(query, open);
  const [, setRange] = useUrlRange();
  // v0.7.89 — pinned + recently-viewed services, refreshed each open.
  const [pivotSvcs, setPivotSvcs] = useState<PaletteResult[]>([]);
  const [searches, setSearches] = useState<string[]>([]);
  // Param-prompt sub-mode (v0.5.457).
  const [activeAction, setActiveAction] = useState<Action | null>(null);
  const [paramIdx, setParamIdx] = useState(0);
  const [paramValues, setParamValues] = useState<ParamValues>({});
  const [running, setRunning] = useState(false);
  // id-suggest / duration süzme alt durumu (v0.5.459).
  const [suggestQuery, setSuggestQuery] = useState('');
  const [suggestResults, setSuggestResults] = useState<SuggestItem[]>([]);
  const [suggestLoading, setSuggestLoading] = useState(false);
  const [suggestFailed, setSuggestFailed] = useState(false);

  const backToList = () => {
    setActiveAction(null);
    setParamIdx(0);
    setParamValues({});
    setRunning(false);
    setSuggestQuery('');
    setSuggestResults([]);
    setSuggestLoading(false);
    setSuggestFailed(false);
  };
  // Reset all transient state on every open so re-opening doesn't
  // resume mid-action from a previous session.
  const resetState = () => { setQuery(''); backToList(); };

  // Debounced id-suggest fetch (200ms + cancellation, v0.5.459).
  useEffect(() => {
    if (!activeAction) return;
    const cur = activeAction.params[paramIdx];
    if (!cur || cur.kind !== 'id-suggest' || !cur.suggest) return;
    const q = suggestQuery;
    let cancelled = false;
    setSuggestLoading(true);
    setSuggestFailed(false);
    const tm = window.setTimeout(async () => {
      try {
        const rows = await cur.suggest!(q);
        if (!cancelled) setSuggestResults(rows);
      } catch {
        if (!cancelled) { setSuggestResults([]); setSuggestFailed(true); }
      } finally {
        if (!cancelled) setSuggestLoading(false);
      }
    }, 200);
    return () => { cancelled = true; clearTimeout(tm); };
  }, [activeAction, paramIdx, suggestQuery]);

  // Kapı her açılışta openSeq'i artırır → geçici durum sıfırlanır; ilk
  // açılışta kapının tuş tamponu (gövde yüklenirken yazılanlar) sorguya düşer.
  const firstOpen = useRef(true);
  useEffect(() => {
    if (!open) return;
    resetState();
    if (firstOpen.current) {
      firstOpen.current = false;
      const q = takeBufferedQuery();
      if (q) setQuery(q);
    }
    // v0.7.89 — pivot rotasyonu her açılışta: ★ önce, sonra son bakılanlar.
    // PENCERESİZ, bilerek (v0.9.967/968): pencere katmanı navHref'te.
    setSearches(getRecentSearches());
    setPivotSvcs(pivotServiceRows(getPinnedServices(), getRecentServices(), serviceHref));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- resetState yalnız setState çağırır (kimliği önemsiz)
  }, [open, openSeq, takeBufferedQuery]);

  // v0.9.1270 (B5#1) sayfa adı sidebar'la tek kaynaktan; v0.9.1272 rol süzgeci.
  const isAdmin = user?.role === 'admin';
  const incidentsOn = user?.features?.incidents === true; // v0.10.1828 — kabuk bayrağı
  const localizedPages = useMemo(() => localizePages(t, isAdmin, incidentsOn), [t, isAdmin, incidentsOn]);
  const results = useMemo(() => {
    const base = buildPaletteResults({
      query, pages: localizedPages, services, endpoints, oracleOps: [...oracleOps, ...extHosts], pivotSvcs,
      role: user?.role, seeAllLabel: t('search.seeAll'),
      localActions: filterLocalActions(localCtx, query), searching,
    });
    // wave 3 — trace kimliği en üstte kalır; ardından aralık + görünümler, sonra
    // mevcut sonuçlar, pod'lar, kısayollar, en sonda "CoSRE'ye sor".
    const head = base.length > 0 && base[0].kind === 'trace' && base[0].score === 999 ? [base[0]] : [];
    return [
      ...recentSearchRows(searches, query),
      ...head,
      ...rangeRows(query, t),
      ...savedViewRows(savedViews, query, t),
      ...base.slice(head.length),
      ...podRows(pods, t),
      ...shortcutRows(listShortcuts(), query),
      ...askRow(query, localCtx.copilotEnabled, t),
    ];
  }, [query, services, searching, endpoints, oracleOps, extHosts, pivotSvcs, user?.role, localizedPages, t, localCtx, savedViews, pods, searches]);

  const runLocal = (id: LocalActionId) => {
    // Pencere TIK anında dondurulur; URL o anki adres çubuğu (origin dahil).
    const ctx = { ...localCtx, href: window.location.href, nowMs: Date.now() };
    onOpenChange(false);
    void runLocalAction(id, ctx, LOCAL_EFFECTS);
  };

  const enterAction = (a: Action) => {
    setActiveAction(a);
    setParamIdx(0);
    setParamValues({});
    setSuggestQuery('');
    setSuggestResults([]);
  };

  const pick = (r: PaletteResult) => {
    if (r.searchText) { setQuery(r.searchText); return; }
    // wave 3 — gezinme katmanı eylemleri.
    if (r.rangePreset) { setRange({ preset: r.rangePreset }); onOpenChange(false); return; }
    if (r.askCosre) {
      onOpenChange(false);
      window.dispatchEvent(new CustomEvent('coremetry:ai-ask', { detail: { question: r.askCosre } }));
      return;
    }
    if (r.shortcut) { onOpenChange(false); return; }
    if (r.kind === 'action' && r.local) { runLocal(r.local); return; }
    if (r.kind === 'action' && r.action) { enterAction(r.action); return; }
    if (r.to) {
      navigate(navHref(r.to, locationSearch));
      recordRecentSearch(query);
      onOpenChange(false);
    }
  };

  // runActionWithValues — değerleri açıkça okur (state flush beklemez).
  const runActionWithValues = async (values: ParamValues) => {
    if (!activeAction || running) return;
    setRunning(true);
    try {
      const msg = await activeAction.run(values);
      toast.success(msg);
      onOpenChange(false);
      resetState();
    } catch (e) {
      toast.error(uiT('ui.m.failed', { a: activeAction.label, b: apiErrorText(e) }));
      setRunning(false);
    }
  };

  // advanceParam — değeri sakla, sonraki parametreye geç ya da çalıştır.
  const advanceParam = (paramName: string, value: string | SuggestItem | number) => {
    if (!activeAction) return;
    const next = { ...paramValues, [paramName]: value };
    setParamValues(next);
    if (paramIdx + 1 < activeAction.params.length) {
      setParamIdx(paramIdx + 1);
      setSuggestQuery('');
      setSuggestResults([]);
    } else {
      void runActionWithValues(next);
    }
  };

  const onPromptPick = (p: PromptPick) => {
    const cur = activeAction?.params[paramIdx];
    if (!cur || running) return;
    if (p.type === 'suggest') advanceParam(cur.name, p.item);
    else if (p.type === 'duration') advanceParam(cur.name, p.seconds);
    else {
      const raw = paramValues[cur.name];
      const val = typeof raw === 'string' ? raw.trim() : '';
      if (cur.required && !val) return;
      advanceParam(cur.name, val);
    }
  };

  // Q3 — eylem kipinde Esc listeye döner. Olay portal içinden React ağacında
  // buraya kabarır; preventDefault = "öğe Esc'i harcadı" → keyboard.ts yığına
  // dokunmaz (escBridge sözleşmesi), palet açık kalır.
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key !== 'Escape' || !activeAction || running) return;
    e.preventDefault();
    backToList();
  };

  let groups: CommandPaletteGroup[];
  let queryProp: { value: string; onChange(v: string): void; placeholder?: string };
  let loading = false;
  let empty: string | undefined;
  if (activeAction) {
    const m = promptModel({ action: activeAction, paramIdx, paramValues, suggestQuery, suggestResults, suggestLoading, suggestFailed, running });
    const cur = activeAction.params[paramIdx];
    groups = [{ id: 'prompt', label: m.heading, items: m.rows.map(r => ({ id: r.id, label: r.label, hint: r.hint, run: () => onPromptPick(r.pick) })) }];
    queryProp = {
      value: m.inputValue,
      placeholder: m.placeholder,
      onChange: v => {
        if (cur?.kind === 'text') setParamValues({ ...paramValues, [cur.name]: v });
        else setSuggestQuery(v);
      },
    };
    loading = m.loading;
    // Satırsız kip (öneri yok / çalışıyor): başlık kaybolmasın diye boş iletide.
    empty = m.empty ? `${m.heading} · ${m.empty}` : undefined;
  } else {
    // Satır kimliği konumdan bağımsız: geç gelen sonuç araya girince seçili
    // satır aynı satır kalır. Aynı hedefin ikinci satırı sıra eki alır.
    const seen = new Map<string, number>();
    const rowId = (r: PaletteResult) => {
      const base = `${r.kind}:${r.to ?? r.action?.id ?? r.local ?? r.rangePreset ?? r.askCosre ?? r.label}`.trim();
      const n = (seen.get(base) ?? 0) + 1;
      seen.set(base, n);
      return n === 1 ? base : `${base}#${n}`;
    };
    groups = groupPaletteResults(results).map(g => ({
      id: g.id,
      label: t(`palette.group.${g.group}`),
      items: g.rows.map(r => ({
        id: rowId(r),
        label: r.label,
        hint: r.hint,
        icon: GROUP_ICONS[g.group],
        href: r.to,
        run: () => pick(r),
      })),
    }));
    queryProp = { value: query, onChange: setQuery, placeholder: t('palette.placeholder') };
    empty = t(failed || endpointsFailed || oracleFailed || hostsFailed || podsFailed ? 'unread.search' : 'palette.empty');
  }

  return (
    <div className="contents" onKeyDown={onKeyDown}>
      <CommandPaletteView open={open} onOpenChange={onOpenChange} groups={groups}
        query={queryProp} loading={loading} empty={empty} />
    </div>
  );
}

import { apiErrorText } from '@/lib/apiErrorText';
import { useCallback, useEffect, useState } from 'react';
import { Button, useConfirm } from '@/components/ui';
import { Spinner } from '@/components/Spinner';
import { IconSparkles } from '@/components/icons';
import { DataTableState } from '@/components/ui/DataTable';
import { isMetricRule } from '@/components/coremetry/alerts/metricRule';
import { useMediaQuery, WIDE_QUERY } from '@/lib/useMediaQuery';
import { useUpdateAlertRule, useDisableAlertRule } from '@/lib/queries';
import { api } from '@/lib/api';
import { tsLong, tsCompact, fmtFixed, fmtMs } from '@/lib/utils';
import type { AlertRule, NoisyRule } from '@/lib/types';
import { RenderedMarkdown } from '@/components/Markdown';
import { AiGeneratedMark } from '@/components/ai/AiGeneratedMark';
import { t, useLang, tf, uiT } from '@/lib/i18n'; // wave 3 — AI içeriği etiketi

// NoisyRulesPanel — surfaces rules that have opened problems most
// often in the last 24h with a one-click "Apply" affordance that
// pre-fills the edit form with the suggested dampening values, plus
// a bulk-apply / bulk-disable selection path. Hidden when no rule has
// a suggestion (the report fetches the top N and we filter to those
// with a non-empty suggestion).
//
// Split out of the Alerts.tsx monolith (v0.8.252 refactor). Owns its
// own noisy/selected/bulk state + the two mutation hooks; the single
// cross-cutting concern — opening the parent's edit form pre-filled —
// rides the onEditFromSuggestion callback so behaviour is unchanged.
export function NoisyRulesPanel({ rules, onEditFromSuggestion }: {
  // The (kind-filtered) rules list — used to look up the base rule a
  // suggestion targets. Passed through verbatim so the base-lookup
  // scope matches the pre-refactor behaviour (a rule filtered out of
  // the view can't be found → the suggestion silently no-ops).
  rules: AlertRule[] | undefined;
  onEditFromSuggestion: (draft: Partial<AlertRule>, ruleId: string) => void;
}) {
  const lang = useLang();
  const confirm = useConfirm();
  // Dar ekranda ad, öneri ve saat sarar; yine de sığmayan tabloda Uygula sağda sabit kalır.
  const wide = useMediaQuery(WIDE_QUERY);
  const wrapCls = wide ? '' : ' cell-wrap';
  const actionCls = wide ? undefined : 'sticky-right';
  // Noisy-rules report (v0.5.131). 24h window by default; server
  // caches the heavy GROUP BY for 5 min so a fleet of operators
  // hitting /alerts at the same time shares one round-trip.
  // v0.9.866 (tutarlılık denetimi MT1) — durum şekli değişti: başlangıç
  // `null` idi, `.catch` de `null` yazıyordu. Yani "henüz yüklenmedi" ile
  // "rapor alınamadı" AYNI DEĞERDİ ve ikisi de `return null` ile sessizce
  // gizleniyordu. Gürültülü kural raporu 500'lediğinde operatör panelin hiç
  // olmadığını sanıyordu. Tri-state: undefined = yükleniyor, null = hata.
  const [noisyRaw, setNoisy] = useState<NoisyRule[] | null | undefined>(undefined);
  // v0.10.1069 — devre dışı kural "sıkılabilir gürültü" değildir: artık
  // açılmaz. Yerleşikler varsayılan kapandığında 24 saatlik rapor onları hâlâ
  // en gürültülü sayar (sunucu da düşer — alert_tuning.go dropDisabledNoisy —
  // ama yanıt 5 dk önbellekte). Burada da düşülür ki her şey kapalıyken panel
  // zaten kapalı kurala "Disable" önermesin, kendini gizlesin. Liste dışı
  // (tür çipiyle elenmiş) kural bilinmiyor → satır kalır.
  const offIds = new Set((rules ?? []).filter(r => !r.enabled).map(r => r.id));
  const noisy = noisyRaw == null ? noisyRaw : noisyRaw.filter(n => !offIds.has(n.ruleId));
  // Bulk-apply selection set (v0.5.151). One operator complaint we
  // kept hitting: 5+ rules need the same flap-suppression treatment
  // and clicking Apply → save → close for each one is annoying.
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [bulkBusy, setBulkBusy] = useState(false);
  // v0.9.1080 (F3.3) — ✨ tek-atış gürültü anlatımı. Fetch yalnız
  // tıklamayla (LLM maliyet disiplini); panel Shift emsali.
  const [ai, setAi] = useState<{ busy: boolean; text: string | null; err: string | null }>({ busy: false, text: null, err: null });
  const explainNoise = async () => {
    setAi({ busy: true, text: null, err: null });
    try {
      const r = await api.explainAlertNoise();
      setAi({ busy: false, text: r.explanation, err: null });
    } catch (e) {
      setAi({ busy: false, text: null, err: apiErrorText(e, t('ui.g.theNarrativeCouldNotBe', lang)) });
    }
  };
  const updateRule = useUpdateAlertRule();
  const disableRule = useDisableAlertRule();
  // Tek okuma yolu — hem ilk yükleme hem Retry buradan geçer, böylece hata
  // dalı iki yerde ayrı ayrı yazılmak zorunda kalmıyor (MT1'i mümkün kılan
  // şey guard'ın elle çoğaltılmasıydı).
  // v0.10.967 — toplu Apply / Disable sonrası tazeleme de BURADAN geçer.
  // Eskiden orada `.catch(() => {})` vardı: tazeleme düşünce eski öneri
  // listesi (az önce sıkılan kurallar dahil) sessizce ekranda kalıyordu —
  // tam da bu yolun kapattığı MT1 sınıfı. Artık düşen tazeleme tablonun
  // içinde hata satırı olur (satırlar tazeleme sürerken yerinde kalır).
  const fetchNoisy = useCallback(() => {
    api.alertTuningNoisyRules('24h', 10)
      .then(r => setNoisy((r?.rules ?? []).filter(n => n.suggestion !== '')))
      .catch(() => setNoisy(null));
  }, []);
  const load = useCallback(() => {
    setNoisy(undefined);
    fetchNoisy();
  }, [fetchNoisy]);
  useEffect(load, [load]);
  const applySuggestion = (n: NoisyRule) => {
    const base = (rules ?? []).find(r => r.id === n.ruleId);
    if (!base) return;
    onEditFromSuggestion({
      ...base,
      forSec:      n.suggestedForSec      ?? base.forSec      ?? 0,
      minSamples:  isMetricRule(base) ? 0 : n.suggestedMinSamples ?? base.minSamples ?? 0,
      cooldownSec: n.suggestedCooldownSec ?? base.cooldownSec ?? 0,
    }, n.ruleId);
  };
  // Toggle one row in / out of the bulk selection. Two actions
  // operate on this set: Apply (only rules with concrete knob
  // suggestions are touched) and Disable (every selected rule is
  // flipped off, regardless of suggestion shape). v0.5.154 widened
  // the checkbox eligibility so threshold-only hints can still be
  // bulk-disabled.
  const toggleSelected = (id: string) => {
    setSelected(prev => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id); else next.add(id);
      return next;
    });
  };
  // Rules that have ≥1 concrete dampening value to apply — the
  // "tighten threshold" suggestion sets nothing actionable but the
  // row is still selectable for bulk-disable.
  const actionable = (noisy ?? []).filter(
    n => (n.suggestedForSec ?? 0) > 0
      || (n.suggestedMinSamples ?? 0) > 0
      || (n.suggestedCooldownSec ?? 0) > 0,
  );
  const actionableSelectedCount = actionable.filter(n => selected.has(n.ruleId)).length;
  const allNoisyIDs = (noisy ?? []).map(n => n.ruleId);
  const allSelected = allNoisyIDs.length > 0
    && allNoisyIDs.every(id => selected.has(id));
  const toggleAll = () => {
    setSelected(allSelected ? new Set() : new Set(allNoisyIDs));
  };
  // Bulk-apply path. Builds a patch per rule that ONLY touches the
  // knob the suggestion targets, preserving any operator-set value
  // the suggestion doesn't address. Patches run in parallel since
  // each rule is independent — the React Query mutation invalidates
  // the list eagerly so the table refreshes once all settle.
  const applySelected = async () => {
    if (actionableSelectedCount === 0 || !rules) return;
    setBulkBusy(true);
    try {
      const patches: Promise<unknown>[] = [];
      for (const n of actionable) {
        if (!selected.has(n.ruleId)) continue;
        const base = rules.find(r => r.id === n.ruleId);
        if (!base) continue;
        // PUT bütün satırı yazar: taban kural taşınmazsa ad, metrik ve hedef silinir.
        const patch: Partial<AlertRule> = {
          ...base,
          forSec:      (n.suggestedForSec      ?? 0) || base.forSec      || 0,
          minSamples:  isMetricRule(base) ? 0 : (n.suggestedMinSamples ?? 0) || base.minSamples || 0,
          cooldownSec: (n.suggestedCooldownSec ?? 0) || base.cooldownSec || 0,
        };
        patches.push(updateRule.mutateAsync({ id: n.ruleId, patch }));
      }
      await Promise.allSettled(patches);
      // Drop the selection set + refetch the noisy-rules report
      // (a freshly-tightened rule should drop off the list within
      // the server cache window, but a refetch makes the UI feel
      // responsive in the meantime).
      setSelected(new Set());
      fetchNoisy();
    } finally {
      setBulkBusy(false);
    }
  };
  // Bulk-disable (v0.5.154) — flips `enabled` to false on every
  // selected rule. Reuses deleteAlertRule which is already wired as
  // a soft-disable (SetAlertRuleEnabled false), so re-enabling from
  // the main table works as it did before. One-step confirm because
  // the action affects N rules at once and an operator's misclick
  // would silence everything.
  const disableSelected = async () => {
    if (selected.size === 0) return;
    const ids = Array.from(selected);
    if (!await confirm({
      title: t('ui.g.disableTheSelectedRules', lang),
      body: <>{tf('ui.f.rulesOff', lang, { c: ids.length })}</>,
      confirmLabel: tf('ui.g.disableRules', lang, { a: ids.length }),
      danger: true,
    })) {
      return;
    }
    setBulkBusy(true);
    try {
      await Promise.allSettled(ids.map(id => disableRule.mutateAsync(id)));
      setSelected(new Set());
      fetchNoisy();
    } finally {
      setBulkBusy(false);
    }
  };

  // İlk boyamada hata banner'ı ÇAKMAMALI: yükleniyorken panel sessiz kalır
  // (bu bir öneri paneli, sayfanın gövdesi değil). Hata dalı QueryErrorInline
  // — <Empty> değil, çünkü boş-durum anlatısı tam da kaçınmaya çalıştığımız
  // yanlış mesaj. Gerçekten öneri yoksa panel eskisi gibi kendini gizler.
  // v0.10.967 — tablo standardı dilim 5 (P-2): hata erken dönüşü kalktı;
  // QueryErrorInline (aynı metin anlamı + aynı Retry = load) artık panelin
  // tablosunun İÇİNDE, başlık durur. Yükleniyor ve boş self-hide AYNEN.
  // Satırdan türeyen başlık parçaları (sayı, "Gürültüyü anlat") hata hâlinde
  // yok — eskiden de hata hâlinde panel yoktu; "0 rules" demesin.
  if (noisy === undefined) return null;
  if (noisy !== null && noisy.length === 0) return null;
  const failed = noisy === null;
  const list = noisy ?? [];

  return (
    <div style={{
      background: 'var(--bg1)', border: '1px solid var(--border)',
      borderRadius: 8, padding: 14, marginBottom: 14,
    }}>
      <div style={{ display: 'flex', alignItems: 'baseline', gap: 8, marginBottom: 8 }}>
        <span style={{ fontSize: 13, fontWeight: 700 }}>{uiT('ui.m.noisyRulesLast24h')}</span>
        {!failed && (
          <>
            <span style={{ fontSize: 11, color: 'var(--text3)' }}>
              {uiT('ui.m.rulesTighten', { n: list.length })}
            </span>
            <Button variant="secondary" size="sm" onClick={explainNoise} disabled={ai.busy}
              title={t('ui.t.aiNarratesLast24', lang)}>
              <IconSparkles /> {t('ui.t.narrateNoise', lang)}
            </Button>
          </>
        )}
        {selected.size > 0 && (
          <span style={{ marginLeft: 'auto', display: 'inline-flex', gap: 6 }}>
            <Button variant="primary" size="sm" onClick={applySelected}
              disabled={bulkBusy || actionableSelectedCount === 0}
              title={actionableSelectedCount === 0
                ? uiT('ui.m.noneOfTheSelectedRowsShip')
                : uiT('ui.m.applyTheSuggestedDampeningValuesTo', { a: actionableSelectedCount, b: actionableSelectedCount === 1 ? '' : 's' })}>
              {bulkBusy
                ? uiT('ui.m.working')
                : uiT('ui.m.applySuggestion', { a: actionableSelectedCount, b: actionableSelectedCount === 1 ? '' : 's' })}
            </Button>
            {/* v0.9.1006 (M4/O6) — toplu-eylem şeridinde dolu accent
                "Apply N"in yanında ikinci dolgu vardı. */}
            <Button variant="ghost-danger" size="sm" onClick={disableSelected}
              disabled={bulkBusy}
              title={uiT('ui.m.disableSoftDeleteEverySelectedRule')}>
              {uiT('ui.m.disableRulesN', { n: selected.size })}
            </Button>
          </span>
        )}
      </div>
      {/* Faz 0.5 — ham metin yerine markdown. Bkz. Shift.tsx'teki aynı
          düzeltme; pre-wrap kalkıyor çünkü RenderedMarkdown kendi blok
          düzenini kuruyor. */}
      {(ai.busy || ai.text || ai.err) && (
        <div style={{
          padding: '10px 12px', marginBottom: 10, borderRadius: 6,
          background: 'var(--bg2)', border: '1px solid var(--border)',
          fontSize: 12.5, lineHeight: 1.55,
        }}>
          <div style={{ fontSize: 10.5, fontWeight: 700, letterSpacing: 0.4, color: 'var(--text2)', marginBottom: 6 }}>
            {t('ui.t.aiNoiseNarrative', lang)} {ai.text && <AiGeneratedMark style={{ marginLeft: 6 }} />}
          </div>
          {ai.busy && <Spinner />}
          {ai.err && <span style={{ color: 'var(--err)' }}>{ai.err}</span>}
          {ai.text && <RenderedMarkdown text={ai.text} />}
        </div>
      )}
      {/* v0.10.947 — statik tablo: en çok 10 satırlık seçimli öneri listesi
          (rapor top-10 çeker, sıralanmaz), kayıt listesi değil (T1). */}
      <div className="table-wrap">
        <table>
          <thead><tr>
            <th style={{ width: 28 }}>
              {(noisy ?? []).length > 0 && (
                <input type="checkbox"
                  checked={allSelected}
                  onChange={toggleAll}
                  title={allSelected ? uiT('ui.m.clearSelection') : uiT('ui.m.selectAll')} />
              )}
            </th>
            <th>{uiT('ui.m.rule2')}</th>
            <th className="num">{uiT('ui.m.fires24h')}</th>
            <th className="num">{uiT('ui.m.medianDur')}</th>
            <th>{uiT('ui.m.lastFired')}</th>
            <th>{uiT('ui.m.suggestion')}</th>
            <th className={actionCls}></th>
          </tr></thead>
          <tbody>
            {/* v0.10.967 (P-2) — statik tablonun durum satırı; colSpan = thead'deki 7 <th>. */}
            {failed ? (
              <DataTableState colSpan={7} kind="error"
                message={t('ui.t.noisyRulesReportCould', lang)}
                onRetry={load} />
            ) : list.map(n => {
              const hasKnob = (n.suggestedForSec ?? 0) > 0
                || (n.suggestedMinSamples ?? 0) > 0
                || (n.suggestedCooldownSec ?? 0) > 0;
              return (
              <tr key={n.ruleId}>
                <td>
                  <input type="checkbox"
                    checked={selected.has(n.ruleId)}
                    onChange={() => toggleSelected(n.ruleId)}
                    title={hasKnob
                      ? uiT('ui.m.includeInBulkApplyOrBulk')
                      : uiT('ui.m.thresholdOnlyHintApplyHasNothing')} />
                </td>
                <td className={wrapCls}><div className="wrap-words"><b>{n.ruleName}</b></div></td>
                <td className="num">{n.openCount}</td>
                <td className="num">
                  {fmtMs(n.medianDurSec * 1000)}
                </td>
                <td className={'mono cell-faint' + wrapCls} title={tsLong(n.lastFiredNs)}>
                  <div style={{ overflowWrap: 'break-word' }}>{tsCompact(n.lastFiredNs)}</div>
                </td>
                <td className={'cell-muted' + wrapCls}><div className="wrap-words">{n.suggestion}</div></td>
                <td className={actionCls}>
                  <Button variant="secondary" size="sm"
                    onClick={() => applySuggestion(n)}
                    title={uiT('ui.m.openEditFormWithTheSuggested')}>
                    {uiT('ui.m.apply')}
                  </Button>
                </td>
              </tr>
            );})}
          </tbody>
        </table>
      </div>
    </div>
  );
}

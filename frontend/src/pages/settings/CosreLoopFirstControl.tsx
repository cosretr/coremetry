import { apiErrorText } from '@/lib/apiErrorText';
import { useState } from 'react';
import { uiT } from '@/lib/i18n';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { TextareaField } from '@/components/coremetry/Field';
import { Button } from '@/components/shadcn/button';
import { api } from '@/lib/api';
import type { CosreConversationSettings } from '@/lib/types';

// v0.10.2497 (docs/cosre/loop-first-audit.md dilim 3) — döngü-önce tur kipinin
// kitlesi: off | admin | team | all (varsayılan all, v0.10.2497). CosreConversationLine'daki konuşma
// anahtarlarının yanında; aynı blob ve sorgu anahtarı (`cosre_conversation`).
// Yönetim ekranı (çevrilmez). Audit sunucuda. `team` kitlesinde takım listesi
// buradan düzenlenir (satır başına bir takım kimliği = kullanıcının takım
// alanı; doğrulama sunucuda: en çok 32 takım, kimlik başına 128 bayt).
const KEY = ['ai', 'cosre-conversation'] as const;

type Mode = NonNullable<CosreConversationSettings['loopFirst']>;
const OPTIONS: ReadonlyArray<{ value: Mode; label: string }> = [
  { value: 'off', label: 'Kapalı' },
  { value: 'admin', label: 'Yöneticiler' },
  { value: 'team', label: 'Takım' },
  { value: 'all', label: 'Herkes' },
];
export const LOOP_FIRST_TITLE = 'Döngü-önce tur (soru önce araç döngüsüne)';
export const LOOP_FIRST_HINT =
  'Açık olan kitlede soru sözcük yönlendiricisine uğramadan araç döngüsüne gider ve model 12 araçlık kataloğu görür; '
  + 'kaynak sorusu, wiki, satır arama ve doküman kademeleri önde kalır. Yalnız yeni sohbet (v2) ve konuşma durumu açıkken uygulanır; '
  + 'Derin kip, kod turu ve panel takipleri önceki gibi çalışır. Kapalı: soru önce sözcük yönlendiricisine gider. Varsayılan açık; gerçek bir modelle henüz ölçülmedi.';
export const LOOP_FIRST_TEAMS_LABEL = 'Döngü-önce takımları';
export const LOOP_FIRST_TEAMS_HINT = 'Satır başına bir takım kimliği (kullanıcının takım alanı). Boş liste: bu kitlede kimse kapsamda değil.';

const SAVE_ERR = 'Kaydedilemedi';
const TEAMS_PLACEHOLDER = 'platform'; // örnek takım kimliği (nötr ad)

// parseLoopFirstTeams — SAF: satır ya da virgülle ayrılmış kimlikler; kırpılır,
// boşlar atılır, büyük-küçük harf ayırmadan tekilleşir (sunucudaki kural).
export function parseLoopFirstTeams(text: string): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  for (const raw of text.split(/[\n,]/)) {
    const t = raw.trim();
    if (t === '' || seen.has(t.toLowerCase())) continue;
    seen.add(t.toLowerCase());
    out.push(t);
  }
  return out;
}

function TeamsEditor({ saved, canEdit }: { saved: string[]; canEdit: boolean }) {
  const qc = useQueryClient();
  const [draft, setDraft] = useState<string | null>(null); // null = düzenlenmedi (sunucu değeri)
  const text = draft ?? saved.join('\n');
  const list = parseLoopFirstTeams(text);
  const m = useMutation({
    mutationFn: (teams: string[]) => api.putCosreConversationLoopFirstTeams(teams),
    onSuccess: (d: CosreConversationSettings) => { qc.setQueryData(KEY, d); setDraft(null); },
  });
  const saveErr = m.error instanceof Error && m.error.message ? `${SAVE_ERR}: ${apiErrorText(m.error)}` : m.isError ? SAVE_ERR : undefined;
  return (
    <div className="flex w-full max-w-[520px] flex-col gap-1" data-testid="cosre-loop-first-teams">
      <TextareaField
        label={LOOP_FIRST_TEAMS_LABEL}
        hint={LOOP_FIRST_TEAMS_HINT}
        error={saveErr}
        rows={3}
        value={text}
        placeholder={TEAMS_PLACEHOLDER}
        disabled={!canEdit || m.isPending}
        onChange={e => setDraft(e.target.value)} />
      {canEdit && (
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" disabled={draft === null || m.isPending} onClick={() => m.mutate(list)}>
            {uiT('ui.m.save')}
          </Button>
          <span className="field-hint" data-testid="cosre-loop-first-teams-count">{list.length} takım</span>
        </div>
      )}
    </div>
  );
}

export function CosreLoopFirstControl({ canEdit }: { canEdit: boolean }) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: KEY, queryFn: () => api.cosreConversationSettings(), staleTime: 30_000 });
  const m = useMutation({
    mutationFn: (v: Mode) => api.putCosreConversationLoopFirst(v),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  if (!q.data) return null;
  const value: Mode = m.isPending && m.variables ? m.variables : (q.data.loopFirst ?? 'all');
  return (
    <div className="flex flex-col gap-1" data-testid="cosre-loop-first" title={LOOP_FIRST_HINT}>
      <span className="text-[length:var(--fs-sm)] leading-tight text-(--text2)">{LOOP_FIRST_TITLE}</span>
      <SegmentedControl
        aria-label={LOOP_FIRST_TITLE}
        size="sm"
        activation="manual"
        value={value}
        options={OPTIONS.map(o => ({ ...o, disabled: !canEdit || m.isPending }))}
        onChange={v => { if (v !== value) m.mutate(v); }} />
      <span className="field-hint">{LOOP_FIRST_HINT}</span>
      {value === 'team' && <TeamsEditor saved={q.data.loopFirstTeams ?? []} canEdit={canEdit} />}
      {m.isError && (
        <span role="alert" className="text-[length:var(--fs-sm)] text-(--err)">
          {SAVE_ERR}{m.error instanceof Error && m.error.message ? `: ${apiErrorText(m.error)}` : ''}
        </span>
      )}
    </div>
  );
}

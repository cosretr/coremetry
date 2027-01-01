import { apiErrorText } from '@/lib/apiErrorText';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { api } from '@/lib/api';
import type { CosreConversationSettings } from '@/lib/types';

// v0.10.2501 (docs/cosre/loop-first-spec.md Bölüm 1) — döngü-önce turun skill
// kipi: off | server | model. Araç evreni büyür (her skill kendi alanının uzman
// salt-okur araçlarını getirir), model tur başına en çok 16 aracı görür.
// CosreLoopPromptControl ile aynı blob ve sorgu anahtarı (`cosre_conversation`).
// Yönetim ekranı (çevrilmez). Audit sunucuda.
const KEY = ['ai', 'cosre-conversation'] as const;

type Mode = NonNullable<CosreConversationSettings['skillMode']>;
export const SKILL_MODE_DEFAULT: Mode = 'server'; // v0.10.2501 — varsayılan açık
const OPTIONS: ReadonlyArray<{ value: Mode; label: string }> = [
  { value: 'off', label: 'Kapalı' },
  { value: 'server', label: 'Sunucu seçer' },
  { value: 'model', label: 'Model seçer' },
];
export const SKILL_MODE_TITLE = 'Skill kipi (araç kutusu)';
export const SKILL_MODE_HINT =
  'Sekiz skill (sağlık, trace, log, metrik, değişiklik, topoloji, problem, bilgi) kendi alanının uzman salt-okur araçlarını açar; '
  + 'model tur başına 12 temel aracı, odak skill\'in uzman araçlarını ve yardımcıları görür (en çok 24 araç). '
  + 'Sunucu seçer: skill sorudan ve konuşma durumundan seçilir, model load_skill ile başka skill açabilir. '
  + 'Model seçer: yalnız load_skill. Kapalı: 12 araçlık katalog. Yalnız döngü-önce turda geçerlidir. '
  + 'Varsayılan açık; gerçek bir modelle henüz ölçülmedi.';

const SAVE_ERR = 'Kaydedilemedi';

export function CosreSkillModeControl({ canEdit }: { canEdit: boolean }) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: KEY, queryFn: () => api.cosreConversationSettings(), staleTime: 30_000 });
  const m = useMutation({
    mutationFn: (v: Mode) => api.putCosreConversationSkillMode(v),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  if (!q.data) return null;
  const value: Mode = m.isPending && m.variables ? m.variables : (q.data.skillMode ?? SKILL_MODE_DEFAULT);
  return (
    <div className="flex flex-col gap-1" data-testid="cosre-skill-mode" title={SKILL_MODE_HINT}>
      <span className="text-[length:var(--fs-sm)] leading-tight text-(--text2)">{SKILL_MODE_TITLE}</span>
      <SegmentedControl
        aria-label={SKILL_MODE_TITLE}
        size="sm"
        activation="manual"
        value={value}
        options={OPTIONS.map(o => ({ ...o, disabled: !canEdit || m.isPending }))}
        onChange={v => { if (v !== value) m.mutate(v); }} />
      <span className="field-hint">{SKILL_MODE_HINT}</span>
      {m.isError && (
        <span role="alert" className="text-[length:var(--fs-sm)] text-(--err)">
          {SAVE_ERR}{m.error instanceof Error && m.error.message ? `: ${apiErrorText(m.error)}` : ''}
        </span>
      )}
    </div>
  );
}

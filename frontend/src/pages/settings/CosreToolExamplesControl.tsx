import { apiErrorText } from '@/lib/apiErrorText';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { api } from '@/lib/api';
import type { CosreConversationSettings } from '@/lib/types';

// Araç dizisi örnekleri (docs/cosre/tool-sequence-examples-spec.md dilim 1):
// off | shadow | on, varsayılan off. Gölgede getirim koşar, sonuç yalnız
// döngü sağlığı künyesine yazılır; istem değişmez. Açık kip dilim 2'ye kadar
// gölge gibi davranır. CosreSkillModeControl ile aynı blob ve sorgu anahtarı.
// Yönetim ekranı (çevrilmez). Audit sunucuda.
const KEY = ['ai', 'cosre-conversation'] as const;

type Mode = NonNullable<CosreConversationSettings['toolExamples']>;
export const TOOL_EXAMPLES_DEFAULT: Mode = 'off';
const OPTIONS: ReadonlyArray<{ value: Mode; label: string }> = [
  { value: 'off', label: 'Kapalı' },
  { value: 'shadow', label: 'Gölge' },
  { value: 'on', label: 'Açık' },
];
export const TOOL_EXAMPLES_TITLE = 'Araç dizisi örnekleri';
export const TOOL_EXAMPLES_HINT =
  'Benzer sorularda işe yarayan araç sırası, aynı takımın son 30 gününün başarılı döngü-önce turlarından seçilir (en çok 2). '
  + 'Gölge: yalnız ölçülür (döngü sağlığında ex / exsim), istem değişmez. Açık: istem bloğu henüz yok, gölge gibi davranır. '
  + 'Havuz gecede bir kurulur; Değerlendirme sekmesinde görünür ve satır gizlenebilir.';

const SAVE_ERR = 'Kaydedilemedi';

export function CosreToolExamplesControl({ canEdit }: { canEdit: boolean }) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: KEY, queryFn: () => api.cosreConversationSettings(), staleTime: 30_000 });
  const m = useMutation({
    mutationFn: (v: Mode) => api.putCosreConversationToolExamples(v),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  if (!q.data) return null;
  const value: Mode = m.isPending && m.variables ? m.variables : (q.data.toolExamples ?? TOOL_EXAMPLES_DEFAULT);
  return (
    <div className="flex flex-col gap-1" data-testid="cosre-tool-examples" title={TOOL_EXAMPLES_HINT}>
      <span className="text-[length:var(--fs-sm)] leading-tight text-(--text2)">{TOOL_EXAMPLES_TITLE}</span>
      <SegmentedControl
        aria-label={TOOL_EXAMPLES_TITLE}
        size="sm"
        activation="manual"
        value={value}
        options={OPTIONS.map(o => ({ ...o, disabled: !canEdit || m.isPending }))}
        onChange={v => { if (v !== value) m.mutate(v); }} />
      <span className="field-hint">{TOOL_EXAMPLES_HINT}</span>
      {m.isError && (
        <span role="alert" className="text-[length:var(--fs-sm)] text-(--err)">
          {SAVE_ERR}{m.error instanceof Error && m.error.message ? `: ${apiErrorText(m.error)}` : ''}
        </span>
      )}
    </div>
  );
}

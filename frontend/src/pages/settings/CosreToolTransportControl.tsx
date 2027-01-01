import { apiErrorText } from '@/lib/apiErrorText';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { api } from '@/lib/api';
import type { CosreConversationSettings } from '@/lib/types';

// v0.10.2495 (docs/cosre/loop-first-audit.md dilim 1) — araç taşıma kipi:
// v1 | v2 (varsayılan, v0.10.2497). CosreConversationLine'daki konuşma anahtarlarının
// yanında; aynı blob ve sorgu anahtarı (`cosre_conversation`). Yönetim
// ekranı (çevrilmez). Audit sunucuda.
const KEY = ['ai', 'cosre-conversation'] as const;

type Mode = NonNullable<CosreConversationSettings['toolTransport']>;
const OPTIONS: ReadonlyArray<{ value: Mode; label: string }> = [
  { value: 'v1', label: 'v1' },
  { value: 'v2', label: 'v2' },
];
export const TOOL_TRANSPORT_TITLE = 'Araç taşıma (kesik / boş model turu)';
export const TOOL_TRANSPORT_HINT =
  'v2: uzunluk sınırında kesilen araç çağrısı yürütülmez ve model bir kez yeniden ister; boş cevap bir kez yeniden denenir, '
  + 'yine boşsa kısa bir açıklama gösterilir; kesik cevap notla işaretlenir; araç sunulan turda cevap uzunluk tavanı uygulanmaz '
  + '(v1 = önceki davranış). Varsayılan açık; gerçek bir modelle henüz ölçülmedi.';

const SAVE_ERR = 'Kaydedilemedi';

export function CosreToolTransportControl({ canEdit }: { canEdit: boolean }) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: KEY, queryFn: () => api.cosreConversationSettings(), staleTime: 30_000 });
  const m = useMutation({
    mutationFn: (v: Mode) => api.putCosreConversationToolTransport(v),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  if (!q.data) return null;
  const value: Mode = m.isPending && m.variables ? m.variables : (q.data.toolTransport ?? 'v2');
  return (
    <div className="flex flex-col gap-1" data-testid="cosre-tool-transport" title={TOOL_TRANSPORT_HINT}>
      <span className="text-[length:var(--fs-sm)] leading-tight text-(--text2)">{TOOL_TRANSPORT_TITLE}</span>
      <SegmentedControl
        aria-label={TOOL_TRANSPORT_TITLE}
        size="sm"
        activation="manual"
        value={value}
        options={OPTIONS.map(o => ({ ...o, disabled: !canEdit || m.isPending }))}
        onChange={v => { if (v !== value) m.mutate(v); }} />
      <span className="field-hint">{TOOL_TRANSPORT_HINT}</span>
      {m.isError && (
        <span role="alert" className="text-[length:var(--fs-sm)] text-(--err)">
          {SAVE_ERR}{m.error instanceof Error && m.error.message ? `: ${apiErrorText(m.error)}` : ''}
        </span>
      )}
    </div>
  );
}

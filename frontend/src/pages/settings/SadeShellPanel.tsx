// SadeShellPanel — sade tema dilim 1. Ayarlar › Branding: yeni temaların kurulum
// bayrağı (system_settings ui.sadeShell; varsayılan AÇIK) + "yalnız bu tarayıcıda dene".
// Kurulum kutusu admin + audit (sunucu kapısı esas); deneme kutusu her rolde, sunucuya
// yazmaz (lib/theme.ts setSadeTry). Bayrak oturum gövdesinden gelir: açık sekmeler
// yenilenince geçerli olur.
import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckboxField } from '@/components/coremetry/Field';
import { useAuthRole } from '@/components/AuthProvider';
import { api } from '@/lib/api';
import { sadeTryOn, setSadeTry, syncSadeFlag } from '@/lib/theme';
import { toast } from '@/lib/toast';
import { fmtDateTime } from '@/lib/utils';
import type { SadeShellSettings } from '@/lib/types';
import { SectionTitle, humanize } from './shared';

const KEY = ['settings', 'sade-shell'] as const;

export function SadeShellPanel() {
  const canEdit = useAuthRole() === 'admin';
  const qc = useQueryClient();
  const q = useQuery({ queryKey: KEY, queryFn: ({ signal }) => api.sadeShellSettings(signal), staleTime: 30_000 });
  const data = q.data ?? null;
  const [busy, setBusy] = useState(false);
  const [tryOn, setTryOn] = useState(sadeTryOn);

  const toggle = async (enabled: boolean) => {
    setBusy(true);
    try {
      const next = await api.putSadeShellSettings(enabled);
      qc.setQueryData<SadeShellSettings>(KEY, next);
      syncSadeFlag(next.enabled);
      toast.success(`Yeni temalar ${next.enabled ? 'açıldı' : 'kapatıldı'} — açık sekmelerde sayfa yenilenince geçerli olur`);
    } catch (e) {
      toast.error(`Kaydedilemedi: ${humanize(e)}`);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div data-testid="sade-shell-panel" className="mt-[18px] max-w-[640px] rounded-lg border border-(--border) bg-(--bg2) p-4">
      <SectionTitle>Yeni temalar</SectionTitle>
      {q.isError && <p className="field-hint" role="alert">Ayar okunamadı: {humanize(q.error)}</p>}
      <CheckboxField id="sade-shell-enabled" label="Yeni temaları herkese aç"
        hint="Yeni görünüm ve Coremetry, Legacy, Mavi, Orman, Gece temaları. Kapatınca klasik görünüme dönülür, kimsenin seçimi silinmez."
        checked={data?.enabled ?? false} disabled={!data || !canEdit || busy}
        onCheckedChange={v => { void toggle(v); }} />
      <CheckboxField id="sade-shell-try" label="Yalnız bu tarayıcıda dene"
        hint="Diğer kullanıcıları etkilemez."
        checked={tryOn} onCheckedChange={v => { setSadeTry(v); setTryOn(v); }} />
      {!canEdit && <p className="field-hint">Herkese açmayı yalnız yönetici yapabilir.</p>}
      {data?.updatedBy && data.updatedAt && (
        <p className="field-hint">Son değişiklik: {data.updatedBy} · {fmtDateTime(new Date(data.updatedAt))}</p>
      )}
    </div>
  );
}

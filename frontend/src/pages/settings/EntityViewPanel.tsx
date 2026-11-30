// EntityViewPanel.tsx — v0.10.2498. Ayarlar › Branding: servis / endpoint / pod
// sayfalarının "yeni görünüm" kurulum anahtarı (system_settings ui.entityView).
// GET /api/settings/entity-view her rol (viewer salt-okunur GÖRÜR), PUT admin +
// audit (sunucu kapısı esas — canEdit yalnız kutuyu kilitler). Varsayılan AÇIK
// (v0.10.2503; değer sunucudan gelir, kutu kapatınca klasik sayfalar çizilir).
// Kutu tıklanınca hemen kaydeder (AiGeneralQuestionsPanel duruşu); okuma React Query, polling yok.
// Kabuk bayrağı oturum gövdesinden okur: değişiklik açık sekmelerde sayfa
// yenilenince geçerli olur (panel bunu söyler).
import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckboxField } from '@/components/coremetry/Field';
import { useAuthRole } from '@/components/AuthProvider';
import { api } from '@/lib/api';
import { toast } from '@/lib/toast';
import { fmtDateTime } from '@/lib/utils';
import type { EntityViewSettings } from '@/lib/types';
import { SectionTitle, humanize } from './shared';

const KEY = ['settings', 'entity-view'] as const;

export function EntityViewPanel() {
  const canEdit = useAuthRole() === 'admin';
  const qc = useQueryClient();
  const q = useQuery({ queryKey: KEY, queryFn: ({ signal }) => api.entityViewSettings(signal), staleTime: 30_000 });
  const data = q.data ?? null;
  const err = q.isError ? humanize(q.error) : null;
  const [busy, setBusy] = useState(false);

  const toggle = async (newView: boolean) => {
    setBusy(true);
    try {
      const next = await api.putEntityViewSettings(newView);
      qc.setQueryData<EntityViewSettings>(KEY, next);
      toast.success(`Yeni görünüm ${next.newView ? 'açıldı' : 'kapatıldı'} — açık sekmelerde sayfa yenilenince geçerli olur`);
    } catch (e) {
      toast.error(`Kaydedilemedi: ${humanize(e)}`);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div data-testid="entity-view-panel" className="mt-[18px] max-w-[640px] rounded-lg border border-(--border) bg-(--bg2) p-4">
      <SectionTitle>Servis · Endpoint · Pod sayfaları</SectionTitle>
      {err && <p className="field-hint" role="alert">Ayar okunamadı: {err}</p>}
      <CheckboxField id="entity-view-new" label="Yeni görünümü aç"
        hint="Açıkken /service, /endpoint ve /pod yeni sayfaları çizer; her kullanıcı sayfadaki “Klasik görünüm” bağlantısıyla kendi tarayıcısında klasik sayfaya dönebilir. Kapalıyken klasik sayfalar değişmeden kalır."
        checked={data?.newView ?? false} disabled={!data || !canEdit || busy}
        onCheckedChange={v => { void toggle(v); }} />
      {!canEdit && <p className="field-hint">Bu ayarı yalnız yönetici değiştirebilir.</p>}
      {data?.updatedBy && data.updatedAt && (
        <p className="field-hint">Son değişiklik: {data.updatedBy} · {fmtDateTime(new Date(data.updatedAt))}</p>
      )}
    </div>
  );
}

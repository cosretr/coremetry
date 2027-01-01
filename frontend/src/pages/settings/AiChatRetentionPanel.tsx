// AiChatRetentionPanel.tsx — v0.10.561 (CoSRE Faz 5c). Sohbet arşivi
// (saved_views page='ai-chat') saklama süresi; AiBudgetPanel kalıbı: kendi
// GET/PUT'u, kutu boş = varsayılan 90, 0 = süpürme kapalı. Worker saatte bir
// süpürür (leader kilidi), silinen sayı sunucu logunda.
import { useState, type FormEvent } from 'react';
import { uiT } from '@/lib/i18n';
import { Button } from '@/components/shadcn/button';
import { Field } from '@/components/coremetry/Field';
import { ActionRow } from '@/components/coremetry/ActionRow';
import { api } from '@/lib/api';
import { FlashBox, SectionTitle, SettingsLoadError, humanize, useSettingsLoad } from './shared';
import { retentionSummaryTR, retentionToForm, retentionToWire } from './aiChatRetention';


// Kart (D3: bg2 + border + 8px köşe + 16px dolgu, aynı ölçüler; yalnız token utility).
const CARD = 'mt-[18px] max-w-[640px] rounded-lg border border-(--border) bg-(--bg2) p-4';
const INTRO = 'mb-2.5 text-[length:var(--fs-sm)] text-(--text2)';

export function AiChatRetentionPanel() {
  const [form, setForm] = useState('');
  const [busy, setBusy] = useState(false);
  const [flash, setFlash] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);

  // Okunamayan ayar formu AÇMAZ: eskiden hata "yüklendi" sayılıyor, Kaydet boş
  // değerleri kayıtlı ayarın üstüne yazabiliyordu.
  const { loaded, error: loadErr, retry } = useSettingsLoad(() => api.aiChatRetention(), c => setForm(retentionToForm(c)));

  const save = async (e: FormEvent) => {
    e.preventDefault();
    const wire = retentionToWire(form);
    if (typeof wire === 'string') { setFlash({ kind: 'err', text: wire }); return; }
    setBusy(true); setFlash(null);
    try {
      const saved = await api.putAIChatRetention(wire);
      setForm(retentionToForm(saved));
      setFlash({ kind: 'ok', text: retentionSummaryTR(saved) });
    } catch (err) {
      setFlash({ kind: 'err', text: humanize(err) });
    } finally {
      setBusy(false);
    }
  };

  if (loadErr) return <div className={CARD}><SettingsLoadError error={loadErr} onRetry={retry} /></div>;

  return (
    <form onSubmit={save} className={CARD}>
      <SectionTitle>Sohbet arşivi</SectionTitle>
      <div className={INTRO}>
        CoSRE sohbetleri son yazımlarından bu kadar gün sonra silinir; boş = 90 (varsayılan), 0 = süpürme kapalı. Silme geri alınamaz.
      </div>
      <Field label="Saklama (gün)" small hint="0 = kapalı · en fazla 3650"
        inputMode="numeric" value={form} onChange={e => setForm(e.target.value)} disabled={!loaded || busy} placeholder="90" />
      <div className="mt-3">
        <ActionRow confirm={<Button type="submit" loading={busy} disabled={!loaded}>{uiT('ui.m.save')}</Button>} />
      </div>
      {flash && <FlashBox kind={flash.kind}>{flash.text}</FlashBox>}
    </form>
  );
}

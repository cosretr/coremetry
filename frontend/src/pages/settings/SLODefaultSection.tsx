import { useState } from 'react';
import { uiT } from '@/lib/i18n';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/shadcn/button';
import { Field, SelectField } from '@/components/coremetry/Field';
import { ActionRow } from '@/components/coremetry/ActionRow';
import { api } from '@/lib/api';
import type { SLODefaultSetting } from '@/lib/types';
import { tsCompact } from '@/lib/utils';
import { FlashBox, SettingsSection, humanize, useSettingsLoad, SettingsLoadError } from './shared';

// ── Varsayılan SLO (v0.10.2579) ─────────────────────────────────────────────
// GET/PUT /api/admin/slo-default. SLO'su olmayan servisler için VARSAYILAN
// hedef; yalnız replay'in burn gölgesi okur. Bildirim, Problem, öncelik ve
// SLO ekranları DEĞİŞMEZ. Hedefler yüzde girilir, kesir saklanır.
// Admin ekranı: yalnız Türkçe.

const pct = (r: number) => Math.round(r * 10000) / 100;

export function SLODefaultSection() {
  const [cfg, setCfg] = useState<SLODefaultSetting | null>(null);
  const [form, setForm] = useState<SLODefaultSetting | null>(null);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);
  const { loaded, error, retry } = useSettingsLoad(() => api.sloDefault(), c => { setCfg(c); setForm(c); });

  if (error) return <SettingsLoadError error={error} onRetry={retry} />;
  if (!loaded || !cfg || !form) return <Spinner />;

  const save = async () => {
    setBusy(true); setMsg(null);
    try {
      const saved = await api.putSLODefault({ mode: form.mode, availabilityTarget: form.availabilityTarget,
        latencyTarget: form.latencyTarget, latencyBaselineFactor: form.latencyBaselineFactor });
      setCfg(saved); setForm(saved);
      setMsg({ kind: 'ok', text: 'Kaydedildi — yalnız replay gölgesini etkiler; bildirimler değişmez.' });
    } catch (e) {
      setMsg({ kind: 'err', text: humanize(e) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <SettingsSection title="Varsayılan SLO (gölge)"
      description="Kendi SLO’su olmayan servisler için varsayılan hedef. Yalnız replay’deki burn ölçütü gölgesi kullanır; bildirim, Problem önceliği ve SLO ekranları değişmez.">
      <div className="grid grid-cols-[repeat(auto-fill,minmax(240px,1fr))] gap-x-4 gap-y-3">
        <SelectField label="Kip" value={form.mode} data-testid="slo-default-mode"
          onChange={e => setForm({ ...form, mode: e.target.value as SLODefaultSetting['mode'] })}>
          <option value="shadow">shadow — replay’de ölç (varsayılan)</option>
          <option value="off">off — ölçme</option>
        </SelectField>
        <Field label="Erişilebilirlik hedefi (%)" type="number" step={0.1} min={90} max={99.99}
          value={pct(form.availabilityTarget)} hint="30 günlük pencere; burn eşikleri buna göre."
          onChange={e => setForm({ ...form, availabilityTarget: Number(e.target.value) / 100 })} />
        <Field label="Gecikme hedefi (%)" type="number" step={0.1} min={90} max={99.99}
          value={pct(form.latencyTarget)} hint="Henüz hesaplanmıyor; karar için saklanır."
          onChange={e => setForm({ ...form, latencyTarget: Number(e.target.value) / 100 })} />
        <Field label="Gecikme eşiği (× kendi p95)" type="number" step={0.5} min={1} max={10}
          value={form.latencyBaselineFactor} hint="Servisin önceki 7 gün p95’inin katı. Henüz hesaplanmıyor."
          onChange={e => setForm({ ...form, latencyBaselineFactor: Number(e.target.value) })} />
      </div>
      {cfg.updatedBy && <div className="field-hint mt-3">Son değişiklik: {cfg.updatedBy}{cfg.updatedAt ? ` · ${tsCompact(cfg.updatedAt)}` : ''}</div>}
      {msg && <FlashBox kind={msg.kind}>{msg.text}</FlashBox>}
      <ActionRow confirm={<Button onClick={() => { void save(); }} loading={busy}>{uiT('ui.m.save')}</Button>} />
    </SettingsSection>
  );
}

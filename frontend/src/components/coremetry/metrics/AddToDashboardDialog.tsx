// coremetry/metrics/AddToDashboardDialog — v0.10.1863 (Metrics Explorer Faz
// 2 dilim 2.3; mockup "Dashboard'a ekle"). MQE'nin aynı akışı: yeni pano ya
// da var olan panoya panel ekle, sonra panoya git. Pano listesi açılınca
// okunur (önden çekilmez). Yazma editor+ (sunucu kapısı); düğme viewer'da
// gerekçesiyle kapalı.
import { apiErrorText } from '@/lib/apiErrorText';
import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/coremetry/overlay';
import { api } from '@/lib/api';
import { toast } from '@/lib/toast';
import type { DashboardSummary, Panel } from '@/lib/types';
import { t, tf, useLang, uiT } from '@/lib/i18n';
import { QueryErrorInline } from '@/components/QueryError';

export interface AddToDashboardDialogProps {
  open: boolean;
  onOpenChange(open: boolean): void;
  /** Açılış anında kurulan paneller (çağıran derler). */
  buildPanels(): Panel[];
}

export function AddToDashboardDialog({ open, onOpenChange, buildPanels }: AddToDashboardDialogProps) {
  const lang = useLang();
  const navigate = useNavigate();
  const [list, setList] = useState<DashboardSummary[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [target, setTarget] = useState('new');
  const [name, setName] = useState('');
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    if (!open) return;
    let live = true;
    setList(null); setFailed(false); setTarget('new'); setName('');
    api.listDashboards().then(d => { if (live) setList(d ?? []); }).catch(() => { if (live) { setList([]); setFailed(true); } });
    return () => { live = false; };
  }, [open]);

  const save = async () => {
    const panels = buildPanels();
    if (!panels.length) { toast.error(t('mx.x.nothingToAdd', lang)); return; }
    setSaving(true);
    try {
      let id: string;
      if (target === 'new') {
        id = (await api.createDashboard({ name: name.trim() || t('mx.x.newDash', lang), description: '', panels, variables: [] })).id;
      } else {
        const d = await api.getDashboard(target);
        await api.updateDashboard(target, { name: d.name, description: d.description, panels: [...(d.panels ?? []), ...panels], variables: d.variables ?? [], tags: d.tags });
        id = target;
      }
      toast.success(`${panels.length} panel panoya eklendi`);
      onOpenChange(false);
      navigate(`/dashboard?id=${encodeURIComponent(id)}`);
    } catch (e) {
      toast.error(`Kaydedilemedi: ${apiErrorText(e)}`);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{uiT('ui.m.addToDashboard')}</DialogTitle>
          <DialogDescription>{t('mx.x.addDesc', lang)}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-3">
          <label className="flex flex-col gap-1 text-sm">
            {t('mx.x.dash', lang)}
            <NativeSelect value={target} onChange={e => setTarget(e.target.value)} disabled={list === null} aria-label={t('mx.x.targetDash', lang)} className="w-full bg-field dark:bg-field">
              <NativeSelectOption value="new">{t('mx.x.plusDash', lang)}</NativeSelectOption>
              {(list ?? []).map(d => <NativeSelectOption key={d.id} value={d.id}>{d.name}</NativeSelectOption>)}
            </NativeSelect>
          </label>
          {failed && <QueryErrorInline text={tf('readErr.parts', lang, { list: t('unread.dashboards', lang) })} />}
          {target === 'new' && (
            <label className="flex flex-col gap-1 text-sm">
              {t('mx.x.newDashName', lang)}
              <Input className="bg-field dark:bg-field" value={name} onChange={e => setName(e.target.value)} placeholder={t('mx.x.newDash', lang)} aria-label={t('mx.x.newDashName', lang)} />
            </label>
          )}
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>{t('mx.x.cancel', lang)}</Button>
          <Button type="button" onClick={() => { void save(); }} loading={saving} disabled={list === null}>{t('mx.x.add', lang)}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
